package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lingeringdawn/pan-fetcher/indexer"
	"github.com/lingeringdawn/pan-fetcher/jackett"
)

const (
	// maxSearchJobs bounds how many interactive searches can be kept in memory
	// at once. Each finished job may hold an unlimited result set until its TTL
	// expires, so an unbounded map would let repeated searches accumulate them.
	maxSearchJobs = 16
	// searchJobTTL is how long a finished job stays available for polling.
	searchJobTTL = 3 * time.Minute
)

var errSearchJobsBusy = errors.New("too many running search jobs")

type searchTarget struct {
	ID   string
	Name string
}

// searchProgressEntry is the browser-facing state of one indexer in a job.
type searchProgressEntry struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	State     string `json:"state"` // pending, running, done, failed
	Count     int    `json:"count,omitempty"`
	Error     string `json:"error,omitempty"`
	ElapsedMs int64  `json:"elapsed_ms,omitempty"`
}

type searchJob struct {
	mu         sync.Mutex
	id         string
	state      string // running, done, error
	total      int
	done       int
	succeeded  int
	failed     int
	results    int
	entries    []searchProgressEntry
	entryIndex map[string]int
	errors     map[string]string
	payload    searchPayload
	finalCount int
	msg        string
	startedAt  time.Time
	finishedAt time.Time
}

// searchJobView is the JSON document returned by /search/progress. Payload is
// only present after the job finishes successfully.
type searchJobView struct {
	OK           bool                  `json:"ok"`
	ID           string                `json:"id"`
	State        string                `json:"state"`
	Done         int                   `json:"done"`
	Total        int                   `json:"total"`
	Succeeded    int                   `json:"succeeded"`
	Failed       int                   `json:"failed"`
	Results      int                   `json:"results"`
	FinalResults int                   `json:"final_results"`
	ElapsedMs    int64                 `json:"elapsed_ms"`
	Entries      []searchProgressEntry `json:"entries"`
	Errors       map[string]string     `json:"errors,omitempty"`
	Payload      *searchPayload        `json:"payload,omitempty"`
	Msg          string                `json:"msg,omitempty"`
}

func normalizeSearchIndexerID(id string) string {
	id = strings.TrimSpace(id)
	id = strings.TrimPrefix(id, "jackett:")
	return strings.ToLower(strings.TrimSpace(id))
}

func (j *searchJob) entryIndexLocked(id string) (int, bool) {
	key := normalizeSearchIndexerID(id)
	if idx, ok := j.entryIndex[key]; ok {
		return idx, true
	}
	// The aggregate endpoint reports under the sentinel "jackett". Interactive
	// searches always fan out per indexer, but keep the single-entry fallback
	// for the helper's aggregate branch.
	if len(j.entries) == 1 && (key == "" || key == "jackett") {
		return 0, true
	}
	return 0, false
}

func (j *searchJob) markRunning(id string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state != "running" {
		return
	}
	if idx, ok := j.entryIndexLocked(id); ok {
		j.entries[idx].State = "running"
	}
}

func (j *searchJob) markFinished(id string, count int, err error, elapsed time.Duration) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state != "running" {
		return
	}
	idx, ok := j.entryIndexLocked(id)
	if !ok {
		return
	}
	e := &j.entries[idx]
	if e.State == "done" || e.State == "failed" {
		return // ignore duplicate callbacks so counters never double-count
	}
	e.ElapsedMs = elapsed.Milliseconds()
	if err != nil {
		e.State = "failed"
		e.Error = err.Error()
		j.done++
		j.failed++
		j.errors[e.ID] = fmt.Sprintf("%s: %v", e.ID, err)
		return
	}
	e.State = "done"
	e.Count = count
	j.done++
	j.succeeded++
	j.results += count
}

func (j *searchJob) finish(payload searchPayload, errs map[string]string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state != "running" {
		return
	}
	finalErrors := make(map[string]string, len(errs))
	for id, msg := range errs {
		finalErrors[id] = msg
	}
	j.state = "done"
	j.errors = finalErrors
	j.payload = payload
	j.finalCount = len(payload.Results)
	j.finishedAt = time.Now()
	// A worker panic before its callback would otherwise leave done below total;
	// finish is only reached after the fan-out returned, so all work has ended.
	if j.done < j.total {
		j.done = j.total
	}
}

func (j *searchJob) fail(msg string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.state != "running" {
		return
	}
	j.state = "error"
	j.msg = msg
	j.finishedAt = time.Now()
}

func (j *searchJob) snapshot(now time.Time) searchJobView {
	j.mu.Lock()
	defer j.mu.Unlock()
	end := j.finishedAt
	if end.IsZero() {
		end = now
	}
	elapsed := end.Sub(j.startedAt).Milliseconds()
	if elapsed < 0 {
		elapsed = 0
	}
	v := searchJobView{
		OK:           true,
		ID:           j.id,
		State:        j.state,
		Done:         j.done,
		Total:        j.total,
		Succeeded:    j.succeeded,
		Failed:       j.failed,
		Results:      j.results,
		FinalResults: j.finalCount,
		ElapsedMs:    elapsed,
		Entries:      append([]searchProgressEntry(nil), j.entries...),
		Msg:          j.msg,
	}
	if len(j.errors) > 0 {
		v.Errors = make(map[string]string, len(j.errors))
		for id, msg := range j.errors {
			v.Errors[id] = msg
		}
	}
	if j.state == "done" {
		p := j.payload
		v.Payload = &p
	}
	return v
}

// addSearchJob registers a fresh job and returns its random id. Expired
// finished jobs are dropped first; if the table is still full, the oldest
// finished job is evicted. A table full of running searches is rejected.
func (s *Server) addSearchJob(job *searchJob) (string, error) {
	s.searchJobsMu.Lock()
	defer s.searchJobsMu.Unlock()
	if s.searchJobs == nil {
		s.searchJobs = make(map[string]*searchJob)
	}
	now := time.Now()
	oldestID := ""
	var oldest time.Time
	for id, j := range s.searchJobs {
		j.mu.Lock()
		finished := !j.finishedAt.IsZero()
		finishedAt := j.finishedAt
		j.mu.Unlock()
		if finished && now.Sub(finishedAt) > searchJobTTL {
			delete(s.searchJobs, id)
			continue
		}
		if finished && (oldestID == "" || finishedAt.Before(oldest)) {
			oldestID = id
			oldest = finishedAt
		}
	}
	if len(s.searchJobs) >= maxSearchJobs {
		if oldestID == "" {
			return "", errSearchJobsBusy
		}
		delete(s.searchJobs, oldestID)
	}
	id := randomToken(16)
	job.mu.Lock()
	job.id = id
	job.mu.Unlock()
	s.searchJobs[id] = job
	return id, nil
}

// getSearchJob returns the job for id after dropping expired finished jobs.
func (s *Server) getSearchJob(id string) *searchJob {
	if id == "" {
		return nil
	}
	s.searchJobsMu.Lock()
	defer s.searchJobsMu.Unlock()
	now := time.Now()
	for jid, j := range s.searchJobs {
		j.mu.Lock()
		expired := !j.finishedAt.IsZero() && now.Sub(j.finishedAt) > searchJobTTL
		j.mu.Unlock()
		if expired {
			delete(s.searchJobs, jid)
		}
	}
	return s.searchJobs[id]
}

func writeSearchJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeSearchJSONError(w http.ResponseWriter, status int, msg string) {
	writeSearchJSON(w, status, map[string]interface{}{"ok": false, "msg": msg})
}

// resolveSearchTargets decides which indexers an interactive search queries.
// An explicit selection is kept in the order the form supplied. With no
// selection every activated indexer is queried directly, which lets the
// progress panel report each one independently (and avoids waiting for
// configured-but-disabled indexers on the aggregate endpoint).
func (s *Server) resolveSearchTargets(selected []string) ([]searchTarget, map[string]bool) {
	s.jackettActiveMu.Lock()
	s.loadJackettEnabled()
	activeSet := make(map[string]bool, len(s.jackettActive))
	for id := range s.jackettActive {
		if key := normalizeSearchIndexerID(id); key != "" {
			activeSet[key] = true
		}
	}
	s.jackettActiveMu.Unlock()

	s.jackettCacheMu.Lock()
	library := append([]jackett.IndexerInfo(nil), s.jackettCache...)
	s.jackettCacheMu.Unlock()

	names := make(map[string]string, len(library))
	orderedIDs := make([]string, 0, len(library))
	seenLib := make(map[string]bool, len(library))
	for _, jk := range library {
		key := normalizeSearchIndexerID(jk.ID)
		if key == "" {
			continue
		}
		if !seenLib[key] {
			seenLib[key] = true
			orderedIDs = append(orderedIDs, key)
		}
		if name := strings.TrimSpace(jk.Name); name != "" {
			names[key] = name
		}
	}
	nameFor := func(id string) string {
		if name := names[id]; name != "" {
			return name
		}
		return id
	}

	if len(selected) > 0 {
		targets := make([]searchTarget, 0, len(selected))
		seen := make(map[string]bool, len(selected))
		for _, raw := range selected {
			key := normalizeSearchIndexerID(raw)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			targets = append(targets, searchTarget{ID: key, Name: nameFor(key)})
		}
		return targets, activeSet
	}

	targets := make([]searchTarget, 0, len(activeSet))
	added := make(map[string]bool, len(activeSet))
	for _, key := range orderedIDs {
		if !activeSet[key] || added[key] {
			continue
		}
		added[key] = true
		targets = append(targets, searchTarget{ID: key, Name: nameFor(key)})
	}
	var rest []string
	for key := range activeSet {
		if !added[key] {
			rest = append(rest, key)
		}
	}
	sort.Strings(rest)
	for _, key := range rest {
		targets = append(targets, searchTarget{ID: key, Name: nameFor(key)})
	}
	return targets, activeSet
}

// handleSearchStart creates an interactive search job and starts it in the
// background. The browser then polls /search/progress until the job finishes.
func (s *Server) handleSearchStart(w http.ResponseWriter, r *http.Request) {
	lang := s.langFromAgent()
	if r.Method != http.MethodPost {
		writeSearchJSONError(w, http.StatusMethodNotAllowed, "POST required")
		return
	}
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			writeSearchJSONError(w, http.StatusBadRequest, tr(lang, "search_start_bad_form"))
			return
		}
	} else if err := r.ParseForm(); err != nil {
		writeSearchJSONError(w, http.StatusBadRequest, tr(lang, "search_start_bad_form"))
		return
	}
	q := strings.TrimSpace(r.FormValue("q"))
	if q == "" {
		writeSearchJSONError(w, http.StatusBadRequest, tr(lang, "enter_search_kw"))
		return
	}
	if !s.jackettConfigured() {
		writeSearchJSONError(w, http.StatusServiceUnavailable, tr(lang, "err_jackett_not_configured"))
		return
	}
	ws := s.loadWebSettings()
	pageSize := ws.PageSize
	if pageSize <= 0 {
		pageSize = 50
	}
	sortBy, sortDir := parseSearchSort(r)
	keyword := strings.TrimSpace(r.FormValue("keyword"))
	indexersRaw := append([]string(nil), r.Form["indexer"]...)
	selected := make([]string, 0, len(indexersRaw))
	for _, raw := range indexersRaw {
		if id := normalizeSearchIndexerID(raw); id != "" {
			selected = append(selected, id)
		}
	}
	targets, activeSet := s.resolveSearchTargets(selected)
	if len(targets) == 0 {
		writeSearchJSONError(w, http.StatusBadRequest, tr(lang, "search_no_indexers"))
		return
	}
	entries := make([]searchProgressEntry, len(targets))
	entryIndex := make(map[string]int, len(targets))
	for i, t := range targets {
		entries[i] = searchProgressEntry{ID: t.ID, Name: t.Name, State: "pending"}
		entryIndex[t.ID] = i
	}
	job := &searchJob{
		state:      "running",
		total:      len(targets),
		entries:    entries,
		entryIndex: entryIndex,
		errors:     make(map[string]string),
		startedAt:  time.Now(),
	}
	id, err := s.addSearchJob(job)
	if err != nil {
		writeSearchJSONError(w, http.StatusTooManyRequests, tr(lang, "search_too_many_jobs"))
		return
	}
	go s.runSearchJob(job, targets, q, keyword, sortBy, sortDir, pageSize, ws.filterSearchTitle(), indexersRaw, selected, activeSet)
	writeSearchJSON(w, http.StatusOK, map[string]interface{}{"ok": true, "id": id})
}

func (s *Server) runSearchJob(job *searchJob, targets []searchTarget, q, keyword, sortBy, sortDir string, pageSize int, filterTitle bool, indexersRaw, selected []string, activeSet map[string]bool) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[search] job %s panicked: %v\n", job.id, rec)
			job.fail("internal search error")
		}
	}()
	ids := make([]string, len(targets))
	for i, t := range targets {
		ids[i] = t.ID
	}
	var selectedLower map[string]bool
	if len(selected) > 0 {
		selectedLower = make(map[string]bool, len(selected))
		for _, id := range selected {
			selectedLower[id] = true
		}
	}
	outcome := s.searchJackettSelectedWithProgress(ids, q, 0, func(ev jackettSearchProgress) {
		switch ev.State {
		case "running":
			job.markRunning(ev.ID)
		case "done", "failed":
			job.markFinished(ev.ID, ev.Count, ev.Err, ev.Elapsed)
		}
	})
	payload, errs := buildSearchPayloadFromOutcome(q, keyword, sortBy, sortDir, pageSize, indexersRaw, selectedLower, activeSet, outcome, filterTitle)
	job.finish(payload, errs)
}

func (s *Server) handleSearchProgress(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeSearchJSONError(w, http.StatusMethodNotAllowed, "GET required")
		return
	}
	lang := s.langFromAgent()
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeSearchJSONError(w, http.StatusBadRequest, tr(lang, "search_job_missing"))
		return
	}
	job := s.getSearchJob(id)
	if job == nil {
		writeSearchJSONError(w, http.StatusNotFound, tr(lang, "search_job_missing"))
		return
	}
	writeSearchJSON(w, http.StatusOK, job.snapshot(time.Now()))
}

// buildSearchPayloadFromOutcome converts a Jackett search outcome into the
// browser payload shared by the synchronous /search handler and async jobs.
// It filters by the selected/activated indexers, applies the optional title
// filter, deduplicates and derives the group and facet metadata.
func buildSearchPayloadFromOutcome(q, keyword, sortBy, sortDir string, pageSize int, indexersRaw []string, selectedLower, activeSet map[string]bool, outcome jackettSearchOutcome, filterTitle bool) (searchPayload, map[string]string) {
	searchErrors := make(map[string]string, len(outcome.Errors))
	for id, msg := range outcome.Errors {
		searchErrors[id] = msg
	}
	se := indexer.SearchAllErrors{Errors: searchErrors}
	for _, r := range outcome.Results {
		trackerLower := strings.ToLower(r.Tracker)
		// With no explicit selection, only activated indexers are used.
		if len(selectedLower) == 0 {
			if !activeSet[trackerLower] {
				continue
			}
		} else if !selectedLower[trackerLower] {
			continue
		}
		pubDate, parsedDate := parseJackettDate(r.PublishDate)
		dateFmt := ""
		if parsedDate {
			dateFmt = pubDate.Format("2006-01-02 15:04")
		} else {
			dateFmt = formatJackettDate(r.PublishDate)
		}
		se.Results = append(se.Results, indexer.SearchResult{
			Title:       r.Title,
			MagnetURL:   r.MagnetURI,
			PageURL:     r.Link,
			Size:        r.Size,
			SizeFmt:     formatSize(r.Size),
			DateFmt:     dateFmt,
			Seeders:     r.Seeders,
			Leechers:    r.Peers,
			IndexerID:   r.Tracker,
			IndexerName: r.TrackerName,
			PublishDate: pubDate,
		})
	}

	// Drop results whose title does not contain the query before anything
	// else looks at them, so paging, counts and tags all describe the same
	// set the user sees.
	if filterTitle {
		before := len(se.Results)
		se.Results = applyTitleFilter(se.Results, q)
		if dropped := before - len(se.Results); dropped > 0 {
			log.Printf("[search] title filter dropped %d/%d results for %q", dropped, before, q)
		}
	}

	// Deduplicate and derive the group once. Everything after this — column
	// sorting, keyword filtering, paging — is done by the browser on the
	// complete result set (see search_payload.go), so there is no shared
	// server-side cache and no global lock to contend on.
	results := dedupSlice(se.Results)
	for i := range results {
		if results[i].Group == "" {
			if raw, ok := firstBracketContent(results[i].Title); ok {
				g := strings.TrimSpace(raw)
				if isValidGroup(g) {
					results[i].Group = g
				}
			}
		}
	}
	allTags, allGroups := collectSearchFacets(results)
	return searchPayload{
		Query:     q,
		Keyword:   keyword,
		Sort:      sortBy,
		SortDir:   sortDir,
		PageSize:  pageSize,
		Indexers:  indexersRaw,
		AllTags:   allTags,
		AllGroups: allGroups,
		Results:   searchItems(results),
	}, searchErrors
}
