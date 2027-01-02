package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lingeringdawn/pan-fetcher/internal/atomicfile"

	"github.com/lingeringdawn/pan-fetcher/indexer"
)

// dedupKey is a struct rather than a concatenated string so deduplicating a
// full result set does not allocate one key string per item. The kind field
// keeps the InfoHash > MagnetURL > Title+Size priority and prevents collisions
// between the three identifier spaces.
type searchDedupKey struct {
	kind byte
	text string
	size int64
}

func dedupKey(r indexer.SearchResult) searchDedupKey {
	if r.InfoHash != "" {
		return searchDedupKey{kind: 'h', text: r.InfoHash}
	}
	if r.MagnetURL != "" {
		return searchDedupKey{kind: 'm', text: r.MagnetURL}
	}
	return searchDedupKey{kind: 't', text: r.Title, size: r.Size}
}

// dedupSlice removes duplicates from a slice, optionally using and updating
// an existing seen map for cross-batch dedup.  Pass nil to create a fresh set.
// Keeps the first occurrence of each key (stable ordering).
func dedupSlice(results []indexer.SearchResult) []indexer.SearchResult {
	if len(results) == 0 {
		return results
	}
	seen := make(map[searchDedupKey]bool, len(results))
	out := results[:0]
	for i := range results {
		key := dedupKey(results[i])
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, results[i])
	}
	return out
}

// savedSearch represents a user-saved search query.
type savedSearch struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Query     string `json:"query"`
	Sort      string `json:"sort"`
	CreatedAt string `json:"created_at"`
}

func (s *Server) loadSavedSearches() []savedSearch {
	data, err := os.ReadFile(s.dataFile("saved-searches.json"))
	if err != nil {
		return nil
	}
	var searches []savedSearch
	json.Unmarshal(data, &searches)
	return searches
}

func (s *Server) saveSearches(searches []savedSearch) {
	data, _ := json.MarshalIndent(searches, "", "  ")
	_ = atomicfile.WriteFile(s.dataFile("saved-searches.json"), data, 0600)
}

func (s *Server) handleSearchSubscribe(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	q := strings.TrimSpace(r.FormValue("query"))
	name := strings.TrimSpace(r.FormValue("name"))
	rssURL := strings.TrimSpace(r.FormValue("url"))
	filter := strings.TrimSpace(r.FormValue("filter"))
	cid := strings.TrimSpace(r.FormValue("cid"))
	savepath := strings.TrimSpace(r.FormValue("savepath"))

	if rssURL == "" && q != "" {
		// Auto-build local aggregated RSS URL
		rssURL = buildRssURL(s.Port, q, nil)
	}
	if rssURL == "" {
		data := s.pageData("", tr(s.langFromAgent(), "please_fill_rss"))
		data.SearchQuery = q
		dashboardTemplate.Execute(w, data)
		return
	}

	// Derive a name when the form left it blank.
	//
	// The name doubles as the deduplication key, so an empty one would make every
	// unnamed subscription share a cache bucket and silently suppress each
	// other's releases. Falling back to the feed's host keeps them distinct and
	// still recognisable.
	if name == "" {
		name = q
	}
	if name == "" {
		if u, err := url.Parse(rssURL); err == nil && u.Host != "" {
			name = u.Host
		} else {
			name = "RSS " + time.Now().Format("0102-1504")
		}
	}

	// Save to rss.json
	if err := addRSSFeed(rssURL, name, filter, cid, savepath); err != nil {
		data := s.pageData("", tr(s.langFromAgent(), "saving_failed")+err.Error())
		data.SearchQuery = q
		dashboardTemplate.Execute(w, data)
		return
	}
	log.Printf("[search] subscribed: name=%s url=%s", name, rssURL)
	http.Redirect(w, r, "/subs?subscribed=1", http.StatusSeeOther)
}

// effectiveFilter returns the filter that will actually be applied to a
// subscription.
//
// The keyword lives in the URL's keyword parameter, because that is where
// ProcessRSSFeed reads it from; the separate filter field only exists for
// subscriptions created before that was the case. Reading only the field left
// the edit form blank for every subscription whose filter had been written into
// the URL — which is all of them once the subscription has been run or edited
// at least once.
//
// The URL wins when it carries a keyword, matching ensureKeywordParam and the
// auto-run behaviour.
func effectiveFilter(rawURL, filter string) string {
	if u, err := url.Parse(rawURL); err == nil {
		if k := strings.TrimSpace(u.Query().Get("keyword")); k != "" {
			return k
		}
	}
	return strings.TrimSpace(filter)
}

// setURLKeyword returns rawURL with its keyword parameter set to keyword, or
// with the parameter removed when keyword is blank.
//
// Unlike ensureKeywordParam this always overwrites: it is used when the user
// explicitly edits the filter, where an existing value must be replaceable
// (including being cleared).
func setURLKeyword(rawURL, keyword string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		q.Del("keyword")
	} else {
		q.Set("keyword", keyword)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// ensureKeywordParam returns rawURL carrying the keyword query parameter.
//
// The keyword must live in the URL (not only in the filter field) because
// ProcessRSSFeed reads it from there, and the local /rss/search endpoint applies
// its own keyword filter based on the same parameter.
//
// An existing keyword parameter already present in the URL always wins, so a
// subscription whose URL was built with a filter is never silently overridden;
// the separate filter field only fills the gap for older subscriptions. This
// matches the long-standing auto-run behaviour.
//
// Returns rawURL unchanged when keyword is blank or the URL cannot be parsed.
func ensureKeywordParam(rawURL, keyword string) string {
	keyword = strings.TrimSpace(keyword)
	if keyword == "" {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	q := u.Query()
	if strings.TrimSpace(q.Get("keyword")) != "" {
		return rawURL
	}
	q.Set("keyword", keyword)
	u.RawQuery = q.Encode()
	return u.String()
}

// buildRssURL constructs a local aggregated RSS feed URL from search parameters.
func buildRssURL(port int, query string, indexers []string) string {
	v := url.Values{}
	v.Set("q", query)
	if len(indexers) > 0 {
		v.Set("indexers", strings.Join(indexers, ","))
	}
	v.Set("sort", "date")
	return fmt.Sprintf("http://127.0.0.1:%d/rss/search?%s", port, v.Encode())
}

// rssFeedsMu serialises read-modify-write cycles on rss.json. Several
// subscription handlers and the scheduler touch the file concurrently; without
// it, toggling one subscription could overwrite a subscription added at the
// same time.
var rssFeedsMu sync.Mutex

// subscriptionDedupKeyForID returns the internal cache key for a subscription.
// Names are user-facing labels and may repeat, so dedup and scheduler state must
// never be keyed by them.
func subscriptionDedupKeyForID(id int64) string {
	return fmt.Sprintf("sub:%d", id)
}

// runKey returns the unique key used for dedup, run locking and runtime issues.
func (e rssFeedEntry) runKey() string {
	if key := strings.TrimSpace(e.DedupKey); key != "" {
		return key
	}
	if e.ID > 0 {
		return subscriptionDedupKeyForID(e.ID)
	}
	return e.Name
}

// displayLabel includes the numeric id so two subscriptions with the same name
// are still distinguishable in notifications and logs.
func (e rssFeedEntry) displayLabel() string {
	name := strings.TrimSpace(e.Name)
	if e.ID > 0 {
		if name != "" {
			return fmt.Sprintf("%s (#%d)", name, e.ID)
		}
		return fmt.Sprintf("#%d", e.ID)
	}
	if name != "" {
		return name
	}
	return e.URL
}

type rssFeedMigration struct {
	From string
	To   string
}

func uniqueSubscriptionDedupKey(id int64, used map[string]bool) string {
	base := subscriptionDedupKeyForID(id)
	if !used[base] {
		return base
	}
	for i := 2; ; i++ {
		key := fmt.Sprintf("%s-%d", base, i)
		if !used[key] {
			return key
		}
	}
}

// normalizeRssFeeds upgrades legacy subscription entries in place.
//
// Every entry gets a unique numeric id. Dedup keys are then made unique:
// existing keys are kept when possible, and a legacy entry without a key keeps
// its old name-based key only if no earlier entry claimed it. Additional
// entries with the same name receive a stable "sub:<id>" key, which is what
// makes a newly added same-name subscription independent from the old one.
// Migrations copy the old name bucket for duplicated legacy names so those
// existing subscriptions do not immediately re-download their whole history.
func normalizeRssFeeds(feeds map[string][]rssFeedEntry) (bool, []rssFeedMigration) {
	sites := make([]string, 0, len(feeds))
	for site := range feeds {
		sites = append(sites, site)
	}
	sort.Strings(sites)

	changed := false
	var maxID int64
	for _, site := range sites {
		for _, e := range feeds[site] {
			if e.ID > maxID {
				maxID = e.ID
			}
		}
	}
	assignedIDs := make(map[int64]bool)
	for _, site := range sites {
		entries := feeds[site]
		for i := range entries {
			e := &entries[i]
			if e.ID > 0 && !assignedIDs[e.ID] {
				assignedIDs[e.ID] = true
				continue
			}
			maxID++
			e.ID = maxID
			assignedIDs[maxID] = true
			changed = true
		}
		feeds[site] = entries
	}

	usedKeys := make(map[string]bool)
	var migrations []rssFeedMigration
	for _, site := range sites {
		entries := feeds[site]
		for i := range entries {
			e := &entries[i]
			key := strings.TrimSpace(e.DedupKey)
			if key != e.DedupKey {
				e.DedupKey = key
				changed = true
			}
			name := strings.TrimSpace(e.Name)
			if key != "" {
				if usedKeys[key] {
					old := key
					newKey := uniqueSubscriptionDedupKey(e.ID, usedKeys)
					e.DedupKey = newKey
					usedKeys[newKey] = true
					changed = true
					migrations = append(migrations, rssFeedMigration{From: old, To: newKey})
					continue
				}
				usedKeys[key] = true
				continue
			}
			candidate := ""
			if name != "" && !usedKeys[name] {
				candidate = name
			} else {
				candidate = uniqueSubscriptionDedupKey(e.ID, usedKeys)
			}
			if candidate == "" || usedKeys[candidate] {
				candidate = uniqueSubscriptionDedupKey(e.ID, usedKeys)
			}
			e.DedupKey = candidate
			usedKeys[candidate] = true
			changed = true
			if name != "" && candidate != name {
				migrations = append(migrations, rssFeedMigration{From: name, To: candidate})
			}
		}
		feeds[site] = entries
	}
	return changed, migrations
}

func applyRssFeedMigrations(migrations []rssFeedMigration) {
	for _, m := range migrations {
		globalDedup.CopySub(m.From, m.To)
	}
}

// loadRssFeedsLocked reads and normalises rss.json. rssFeedsMu must be held.
func loadRssFeedsLocked() (map[string][]rssFeedEntry, bool, error) {
	feeds := make(map[string][]rssFeedEntry)
	data, err := os.ReadFile(rssJsonPath)
	if err != nil {
		if os.IsNotExist(err) {
			return feeds, false, nil
		}
		return feeds, false, fmt.Errorf("read %s: %w", rssJsonPath, err)
	}
	if err := json.Unmarshal(data, &feeds); err != nil {
		return make(map[string][]rssFeedEntry), false, fmt.Errorf("parse %s: %w", rssJsonPath, err)
	}
	changed, migrations := normalizeRssFeeds(feeds)
	applyRssFeedMigrations(migrations)
	return feeds, changed, nil
}

// saveRssFeedsLocked writes rss.json atomically. rssFeedsMu must be held.
func saveRssFeedsLocked(feeds map[string][]rssFeedEntry) error {
	data, err := json.MarshalIndent(feeds, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.WriteFile(rssJsonPath, data, 0600)
}

// findRssSubEntry locates a subscription by id, falling back to site+name for
// legacy forms and tests that predate ids. New UI actions always send the id,
// so equal names are never ambiguous.
func findRssSubEntry(feeds map[string][]rssFeedEntry, id int64, site, name string) (string, int, bool) {
	if id > 0 {
		for s, entries := range feeds {
			for i, e := range entries {
				if e.ID == id {
					return s, i, true
				}
			}
		}
		return "", 0, false
	}
	if entries, ok := feeds[site]; ok {
		for i, e := range entries {
			if e.Name == name {
				return site, i, true
			}
		}
	}
	// An empty or moved site in an old form should not make the action a no-op.
	sites := make([]string, 0, len(feeds))
	for s := range feeds {
		if s != site {
			sites = append(sites, s)
		}
	}
	sort.Strings(sites)
	for _, s := range sites {
		for i, e := range feeds[s] {
			if e.Name == name {
				return s, i, true
			}
		}
	}
	return "", 0, false
}

// formatSubscriptionTime renders a stored RFC3339 timestamp in the user's
// timezone for the management list. Unknown legacy timestamps show a dash.
func formatSubscriptionTime(raw, tz string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "—"
	}
	t, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return raw
	}
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			t = t.In(loc)
		}
	}
	return t.Format("2006-01-02 15:04")
}

// touchRssSubLastRun records the latest execution time for the stored
// subscription identified by its unique run key. Quick-grab runs that do not
// correspond to a saved subscription are ignored.
func (s *Server) touchRssSubLastRun(subKey string, at time.Time) {
	if subKey == "" {
		return
	}
	rssFeedsMu.Lock()
	defer rssFeedsMu.Unlock()
	feeds, changed, err := loadRssFeedsLocked()
	if err != nil {
		log.Printf("[subs] update last run: %v", err)
		return
	}
	found := false
search:
	for site, entries := range feeds {
		for i := range entries {
			if entries[i].runKey() != subKey {
				continue
			}
			entries[i].LastRunAt = at.UTC().Format(time.RFC3339)
			feeds[site] = entries
			found = true
			break search
		}
	}
	if !found && !changed {
		return
	}
	if err := saveRssFeedsLocked(feeds); err != nil {
		log.Printf("[subs] save last run: %v", err)
	}
}

// addRSSFeed appends an RSS feed entry to rss.json.
func addRSSFeed(rssURL, name, filter, cid, savepath string) error {
	// Determine site from URL
	site := "pan-fetcher"
	if u, err := url.Parse(rssURL); err == nil && u.Host != "" {
		site = u.Host
		if strings.Contains(site, "mikanani") || strings.Contains(site, "mikanime") {
			site = "mikanani.me"
		}
		if strings.Contains(site, "dmhy") {
			site = "share.dmhy.org"
		}
	}

	rssFeedsMu.Lock()
	defer rssFeedsMu.Unlock()

	feeds, _, err := loadRssFeedsLocked()
	if err != nil {
		return err
	}
	var maxID int64
	for _, entries := range feeds {
		for _, e := range entries {
			if e.ID > maxID {
				maxID = e.ID
			}
		}
	}
	id := maxID + 1

	entry := rssFeedEntry{
		ID:        id,
		DedupKey:  subscriptionDedupKeyForID(id),
		Name:      name,
		URL:       rssURL,
		Filter:    filter,
		Cid:       cid,
		SavePath:  savepath,
		Enabled:   false, // disabled by default, user must enable in subs page
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	feeds[site] = append(feeds[site], entry)

	return saveRssFeedsLocked(feeds)
}

type rssFeedEntry struct {
	ID        int64  `json:"id,omitempty"`
	DedupKey  string `json:"dedup_key,omitempty"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Filter    string `json:"filter,omitempty"`
	Cid       string `json:"cid,omitempty"`
	SavePath  string `json:"savepath,omitempty"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at,omitempty"`
	LastRunAt string `json:"last_run_at,omitempty"`
}

// UnmarshalJSON treats a missing "enabled" field as enabled.
//
// The field used to be a *bool read through IsEnabled(), where nil meant true, so
// subscription files written before the flag existed kept running. Switching to a
// plain bool silently changed that: the zero value is false, so every legacy
// entry — and every entry copied from rss.example.json, which omits the flag in
// two of its three examples — became "disabled" after an upgrade and was skipped
// by the scheduler with no visible reason.
//
// An explicit false is still honoured; only an absent key defaults to true.
func (r *rssFeedEntry) UnmarshalJSON(data []byte) error {
	// The shadow type has the same fields but none of the methods, so decoding
	// into it cannot recurse back here.
	type shadow rssFeedEntry
	aux := struct {
		*shadow
		Enabled *bool `json:"enabled"`
	}{shadow: (*shadow)(r)}

	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	r.Enabled = aux.Enabled == nil || *aux.Enabled
	return nil
}

func (s *Server) handleSearchUnsubscribe(w http.ResponseWriter, r *http.Request) {
	id := r.FormValue("id")
	searches := s.loadSavedSearches()
	filtered := searches[:0]
	for _, ss := range searches {
		if ss.ID != id {
			filtered = append(filtered, ss)
		}
	}
	s.saveSearches(filtered)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
