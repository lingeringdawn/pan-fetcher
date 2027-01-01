package server

import (
	"encoding/json"
	"log"
	"os"
	"sort"
	"sync"
	"time"

	"github.com/lingeringdawn/pan-fetcher/internal/atomicfile"
)

// observabilityFlushDelay batches the frequent health/issue updates produced by
// a search into one disk write instead of rewriting the file per indexer.
const observabilityFlushDelay = 400 * time.Millisecond

// Severity values shown in the dashboard's runtime-issues panel.
const (
	IssueError   = "error"
	IssueWarning = "warning"
)

// runtimeIssue is one unresolved runtime problem shown on the dashboard.
//
// Issues are keyed by a stable id so a repeating problem updates one entry (and
// bumps Count) instead of piling up copies. Kind and Subject let the title be
// rendered in the current UI language at display time; Detail carries the raw
// error text.
type runtimeIssue struct {
	Key       string    `json:"key"`
	Severity  string    `json:"severity"`
	Kind      string    `json:"kind,omitempty"`
	Subject   string    `json:"subject,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	Count     int       `json:"count"`
	FirstSeen time.Time `json:"first_seen"`
	LastSeen  time.Time `json:"last_seen"`
	// Dismissed hides the entry from the dashboard without ending the failure
	// streak: a dismissed subscription that fails again updates this entry
	// instead of looking like a brand-new failure (which would send another
	// sub.failed notification on every retry after a dismissal).
	Dismissed bool `json:"dismissed,omitempty"`
}

// issueView is a runtimeIssue with a localized title for the template.
type issueView struct {
	runtimeIssue
	Title        string
	LastSeenText string
}

// issueStore keeps unresolved runtime problems so they survive a restart.
//
// Persistence matters here: the problems this panel reports — a dead upstream
// indexer, an expired login, a webhook that rejects every message — outlive the
// process. Keeping them only in memory would empty the panel just when the
// operator restarted to look at it.
type issueStore struct {
	mu    sync.Mutex
	path  string
	items map[string]*runtimeIssue
	// dirty marks in-memory changes not yet written; timer is the pending
	// debounced flush. saveMu serialises writers so an older snapshot cannot
	// overwrite a newer one.
	dirty  bool
	timer  *time.Timer
	saveMu sync.Mutex
	// generation increments on every in-memory change; lastWritten is the
	// newest generation persisted. A delayed older flush therefore cannot
	// overwrite a newer snapshot.
	generation  uint64
	lastWritten uint64
}

var runtimeIssues = &issueStore{items: make(map[string]*runtimeIssue)}

func (st *issueStore) SetPath(p string) {
	st.mu.Lock()
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	st.path = p
	st.dirty = false
	st.mu.Unlock()
}

// Load reads persisted issues. A missing file is normal on first run.
func (st *issueStore) Load() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.path == "" {
		return
	}
	data, err := os.ReadFile(st.path)
	if err != nil {
		return
	}
	var list []runtimeIssue
	if err := json.Unmarshal(data, &list); err != nil {
		log.Printf("[issues] 读取 %s 失败: %v", st.path, err)
		return
	}
	st.items = make(map[string]*runtimeIssue, len(list))
	for i := range list {
		it := list[i]
		if it.Key == "" {
			continue
		}
		st.items[it.Key] = &it
	}
}

func (st *issueStore) markDirtyLocked() {
	st.dirty = true
	st.generation++
	if st.path == "" || st.timer != nil {
		return
	}
	st.timer = time.AfterFunc(observabilityFlushDelay, st.Flush)
}

// Flush writes pending changes now. It is called by the debounce timer, on
// shutdown, and by tests that reload from disk immediately.
func (st *issueStore) Flush() {
	st.mu.Lock()
	if st.timer != nil {
		st.timer.Stop()
		st.timer = nil
	}
	if !st.dirty || st.path == "" {
		st.mu.Unlock()
		return
	}
	st.dirty = false
	gen := st.generation
	path := st.path
	list := make([]runtimeIssue, 0, len(st.items))
	for _, it := range st.items {
		list = append(list, *it)
	}
	st.mu.Unlock()

	st.saveMu.Lock()
	defer st.saveMu.Unlock()
	if gen <= st.lastWritten {
		return
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	if err := atomicfile.WriteFile(path, data, 0600); err != nil {
		log.Printf("[issues] 保存失败: %v", err)
		return
	}
	st.lastWritten = gen
}

// Raise records a problem and returns true only when the entry is new.
//
// The return value is what lets a caller notify on the transition into failure,
// rather than on every scheduled retry of the same failing subscription.
func (st *issueStore) Raise(key, severity, kind, subject, detail string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	now := time.Now()
	if it, ok := st.items[key]; ok {
		it.Severity = severity
		it.Kind = kind
		it.Subject = subject
		it.Detail = detail
		it.Count++
		it.LastSeen = now
		it.Dismissed = false
		st.markDirtyLocked()
		return false
	}
	st.items[key] = &runtimeIssue{
		Key: key, Severity: severity, Kind: kind, Subject: subject, Detail: detail,
		Count: 1, FirstSeen: now, LastSeen: now,
	}
	st.markDirtyLocked()
	return true
}

// Resolve removes an issue and reports whether it was present.
func (st *issueStore) Resolve(key string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if _, ok := st.items[key]; !ok {
		return false
	}
	delete(st.items, key)
	st.markDirtyLocked()
	return true
}

// Dismiss hides an issue until it happens again, without ending its failure
// streak. The entry stays in memory/on disk so that a still-failing
// subscription does not look like a brand-new failure (and notify again) after
// the operator clears the panel.
func (st *issueStore) Dismiss(key string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if it, ok := st.items[key]; ok {
		it.Dismissed = true
		st.markDirtyLocked()
	}
}

// Clear dismisses every currently visible issue. It deliberately keeps the
// entries (see Dismiss) so notification streaks survive "clear all".
func (st *issueStore) Clear() {
	st.mu.Lock()
	defer st.mu.Unlock()
	for _, it := range st.items {
		it.Dismissed = true
	}
	st.markDirtyLocked()
}

// Reset truly empties the store. Used by tests; the UI uses Clear.
func (st *issueStore) Reset() {
	st.mu.Lock()
	st.items = make(map[string]*runtimeIssue)
	st.mu.Unlock()
}

// List returns the visible issues: errors before warnings, newest first.
func (st *issueStore) List() []runtimeIssue {
	st.mu.Lock()
	defer st.mu.Unlock()
	out := make([]runtimeIssue, 0, len(st.items))
	for _, it := range st.items {
		if it.Dismissed {
			continue
		}
		out = append(out, *it)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Severity != out[j].Severity {
			return out[i].Severity == IssueError
		}
		return out[i].LastSeen.After(out[j].LastSeen)
	})
	return out
}

// issueViews returns the issues with titles localized for lang and the last
// seen time rendered in the configured timezone.
func issueViews(lang, tz string) []issueView {
	items := runtimeIssues.List()
	out := make([]issueView, 0, len(items))
	for _, it := range items {
		out = append(out, issueView{
			runtimeIssue: it,
			Title:        issueTitle(lang, it),
			LastSeenText: formatIssueTime(it.LastSeen, tz),
		})
	}
	return out
}

func formatIssueTime(t time.Time, tz string) string {
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return t.In(loc).Format("01-02 15:04")
		}
	}
	return t.Format("01-02 15:04")
}

func issueTitle(lang string, it runtimeIssue) string {
	switch it.Kind {
	case "sub":
		return trf(lang, "issue_sub_title", it.Subject)
	case "auth":
		return tr(lang, "issue_auth_title")
	case "jackett":
		return tr(lang, "issue_jackett_title")
	case "indexer":
		return trf(lang, "issue_indexer_title", it.Subject)
	case "notify":
		return trf(lang, "issue_notify_title", it.Subject)
	case "config":
		return tr(lang, "issue_config_title")
	}
	if it.Subject != "" {
		return it.Subject
	}
	return it.Key
}
