package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lingeringdawn/pan-fetcher/jackett"
)

// searchTestJackett serves Torznab feeds for a set of indexers. It records every
// request path and whether the caller sent a limit query parameter.
type searchTestJackett struct {
	mu     sync.Mutex
	paths  []string
	limits []string
	items  map[string]int
	delay  time.Duration
	fail   map[string]bool
}

func (h *searchTestJackett) handler(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	delay := h.delay
	h.paths = append(h.paths, r.URL.Path)
	h.limits = append(h.limits, r.URL.Query().Get("limit"))
	h.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	tracker := "allidx"
	name := "All"
	limitKey := ""
	if i := strings.Index(r.URL.Path, "/indexers/"); i >= 0 {
		rest := r.URL.Path[i+len("/indexers/"):]
		if j := strings.Index(rest, "/"); j > 0 {
			limitKey = rest[:j]
			if limitKey != "all" {
				tracker = limitKey
				name = strings.ToUpper(limitKey[:1]) + limitKey[1:]
			}
		}
	}
	h.mu.Lock()
	failed := h.fail[limitKey]
	n := h.items[limitKey]
	if n == 0 {
		n = h.items[tracker]
	}
	h.mu.Unlock()
	if failed {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("upstream exploded"))
		return
	}
	w.Header().Set("Content-Type", "application/rss+xml")
	w.Write([]byte(testTorznabFeed(tracker, name, "test", n)))
}

func (h *searchTestJackett) seen() (paths, limits []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.paths...), append([]string(nil), h.limits...)
}

func testTorznabFeed(tracker, name, titlePrefix string, n int) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>`)
	for i := 0; i < n; i++ {
		// Different trackers must not share an info hash, or dedup would drop
		// legitimate results from the second one.
		prefix := strings.ToLower(tracker)
		var seed uint64
		for j := 0; j < len(prefix); j++ {
			seed = seed*31 + uint64(prefix[j])
		}
		hash := fmt.Sprintf("%016x%024x", seed, i+1)
		fmt.Fprintf(&sb, `<item><title>%s %s %03d</title><guid>magnet:?xt=urn:btih:%s&amp;dn=test</guid><link>https://example.test/%s/%d</link><pubDate>Mon, 05 Jan 2026 10:00:00 +0800</pubDate><size>%d</size><jackettindexer id="%s">%s</jackettindexer><torznab:attr name="seeders" value="%d"/><torznab:attr name="peers" value="5"/></item>`,
			titlePrefix, tracker, i+1, hash, tracker, i, 1500000000+i, tracker, name, 10+i%50)
	}
	sb.WriteString(`</channel></rss>`)
	return sb.String()
}

func newSearchTestServer(t *testing.T, h *searchTestJackett) *Server {
	t.Helper()
	oldDir := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = oldDir })
	resetRuntimeIssues(t)
	resetIndexerHealth(t)
	ts := httptest.NewServer(http.HandlerFunc(h.handler))
	t.Cleanup(ts.Close)
	s := &Server{
		JackettURL:    ts.URL,
		JackettAPIKey: "test-key",
		Port:          8115,
		startTime:     time.Now(),
		jackettActive: map[string]bool{"good1": true, "bad1": true},
		jackettCache: []jackett.IndexerInfo{
			{ID: "good1", Name: "Good One"},
			{ID: "bad1", Name: "Bad One"},
		},
	}
	return s
}

func postSearchStart(t *testing.T, s *Server, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/search/start", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.handleSearchStart(rec, req)
	return rec
}

func getSearchProgress(s *Server, id string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/search/progress?id="+url.QueryEscape(id), nil)
	rec := httptest.NewRecorder()
	s.handleSearchProgress(rec, req)
	return rec
}

func waitSearchJob(t *testing.T, s *Server, id string, timeout time.Duration) (searchJobView, int) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	sawRunning := 0
	for {
		rec := getSearchProgress(s, id)
		if rec.Code != http.StatusOK {
			t.Fatalf("progress status = %d body=%s", rec.Code, rec.Body.String())
		}
		var v searchJobView
		if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
			t.Fatalf("decode progress: %v", err)
		}
		if !v.OK {
			t.Fatalf("progress not ok: %+v", v)
		}
		if v.State == "running" {
			sawRunning++
		}
		if v.State == "done" || v.State == "error" {
			return v, sawRunning
		}
		if time.Now().After(deadline) {
			t.Fatalf("search job did not finish: %+v", v)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestJackettSearchOmitsLimitAndReturnsAllResults(t *testing.T) {
	h := &searchTestJackett{items: map[string]int{"all": 130, "good1": 120}}
	s := newSearchTestServer(t, h)

	agg, err := jackett.Search(s.jackettConfig(), "test", nil, 0)
	if err != nil {
		t.Fatalf("aggregate Search: %v", err)
	}
	if len(agg) != 130 {
		t.Errorf("aggregate results = %d, want 130 (no 100 cap)", len(agg))
	}
	one, err := jackett.SearchIndexer(s.jackettConfig(), "good1", "test", nil, 0)
	if err != nil {
		t.Fatalf("SearchIndexer: %v", err)
	}
	if len(one) != 120 {
		t.Errorf("indexer results = %d, want 120", len(one))
	}
	paths, limits := h.seen()
	if len(paths) != 2 {
		t.Fatalf("requests = %v", paths)
	}
	for i, lim := range limits {
		if lim != "" {
			t.Errorf("request %s sent limit=%q, want omitted", paths[i], lim)
		}
	}
	// The legacy/aggregate helper is used by RSS too: it must stay uncapped.
	out := s.searchJackettSelected(nil, "test", 0)
	if len(out.Results) != 130 {
		t.Errorf("searchJackettSelected aggregate results = %d, want 130", len(out.Results))
	}
}

func TestSearchProgressCallbackReportsPerIndexer(t *testing.T) {
	h := &searchTestJackett{
		items: map[string]int{"good1": 3, "bad1": 2},
		fail:  map[string]bool{"bad1": true},
	}
	s := newSearchTestServer(t, h)

	var mu sync.Mutex
	events := make(map[string][]string)
	counts := make(map[string]int)
	var errs = make(map[string]error)
	out := s.searchJackettSelectedWithProgress([]string{"good1", "bad1"}, "test", 0, func(ev jackettSearchProgress) {
		mu.Lock()
		defer mu.Unlock()
		events[ev.ID] = append(events[ev.ID], ev.State)
		if ev.State == "done" {
			counts[ev.ID] = ev.Count
			if ev.Elapsed < 0 {
				t.Errorf("negative elapsed for %s", ev.ID)
			}
		}
		if ev.State == "failed" {
			errs[ev.ID] = ev.Err
		}
	})
	if out.Succeeded != 1 || len(out.Results) != 3 {
		t.Errorf("outcome succeeded=%d results=%d, want 1/3", out.Succeeded, len(out.Results))
	}
	if _, ok := out.Errors["bad1"]; !ok {
		t.Errorf("missing bad1 error: %v", out.Errors)
	}
	if got := strings.Join(events["good1"], ","); got != "running,done" {
		t.Errorf("good1 events = %q", got)
	}
	if got := strings.Join(events["bad1"], ","); got != "running,failed" {
		t.Errorf("bad1 events = %q", got)
	}
	if counts["good1"] != 3 {
		t.Errorf("good1 count = %d, want 3", counts["good1"])
	}
	if errs["bad1"] == nil {
		t.Error("bad1 failed event missing error")
	}
}

func TestSearchStartAndProgress(t *testing.T) {
	h := &searchTestJackett{
		items: map[string]int{"good1": 120, "bad1": 2},
		fail:  map[string]bool{"bad1": true},
		delay: 35 * time.Millisecond,
	}
	s := newSearchTestServer(t, h)

	rec := postSearchStart(t, s, url.Values{
		"q":         {"test"},
		"sort":      {"size"},
		"sortdir":   {"desc"},
		"keyword":   {""},
		"indexer":   {"jackett:good1", "jackett:bad1"},
		"page_size": {"25"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("start status = %d body=%s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("start content type = %q", ct)
	}
	var started struct {
		OK bool   `json:"ok"`
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || !started.OK || started.ID == "" {
		t.Fatalf("start response = %s err=%v", rec.Body.String(), err)
	}
	v, sawRunning := waitSearchJob(t, s, started.ID, 10*time.Second)
	if v.State != "done" {
		t.Fatalf("final state = %q msg=%q", v.State, v.Msg)
	}
	if sawRunning == 0 {
		t.Error("expected to observe the job while running")
	}
	if v.Total != 2 || v.Done != 2 || v.Succeeded != 1 || v.Failed != 1 {
		t.Errorf("counters = total %d done %d succeeded %d failed %d", v.Total, v.Done, v.Succeeded, v.Failed)
	}
	if v.Results != 120 {
		t.Errorf("live results = %d, want 120 (uncapped)", v.Results)
	}
	if v.FinalResults != 120 || v.Payload == nil || len(v.Payload.Results) != 120 {
		t.Fatalf("final payload = %+v", v.Payload)
	}
	if v.Payload.Query != "test" || v.Payload.Sort != "size" || v.Payload.SortDir != "desc" || v.Payload.PageSize != 50 {
		t.Errorf("payload metadata = %+v", v.Payload)
	}
	if len(v.Payload.Indexers) != 2 || v.Payload.Indexers[0] != "jackett:good1" || v.Payload.Indexers[1] != "jackett:bad1" {
		t.Errorf("payload indexers = %v", v.Payload.Indexers)
	}
	if _, ok := v.Errors["bad1"]; !ok {
		t.Errorf("missing bad1 error in progress: %v", v.Errors)
	}
	if len(v.Entries) != 2 {
		t.Fatalf("entries = %+v", v.Entries)
	}
	for _, e := range v.Entries {
		switch e.ID {
		case "good1":
			if e.State != "done" || e.Count != 120 || e.Name != "Good One" {
				t.Errorf("good1 entry = %+v", e)
			}
		case "bad1":
			if e.State != "failed" || e.Error == "" || e.Name != "Bad One" {
				t.Errorf("bad1 entry = %+v", e)
			}
		default:
			t.Errorf("unexpected entry %+v", e)
		}
	}
	// Errors must not leak the Jackett API key.
	for _, msg := range append(errorMessages(v.Errors), v.Entries[1].Error) {
		if strings.Contains(msg, "test-key") {
			t.Errorf("error leaks API key: %q", msg)
		}
	}
	_, limits := h.seen()
	for _, lim := range limits {
		if lim != "" {
			t.Errorf("job sent limit=%q, want omitted", lim)
		}
	}
}

func TestSearchStartWithoutSelectionUsesActiveIndexers(t *testing.T) {
	h := &searchTestJackett{items: map[string]int{"good1": 2, "bad1": 1}, delay: 10 * time.Millisecond}
	s := newSearchTestServer(t, h)

	rec := postSearchStart(t, s, url.Values{"q": {"test"}})
	if rec.Code != http.StatusOK {
		t.Fatalf("start status = %d body=%s", rec.Code, rec.Body.String())
	}
	var started struct {
		OK bool   `json:"ok"`
		ID string `json:"id"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil || !started.OK {
		t.Fatalf("start response = %s err=%v", rec.Body.String(), err)
	}
	v, _ := waitSearchJob(t, s, started.ID, 10*time.Second)
	if v.State != "done" || v.Total != 2 || v.FinalResults != 3 {
		t.Fatalf("final view = %+v", v)
	}
	paths, _ := h.seen()
	if len(paths) != 2 {
		t.Fatalf("requests = %v", paths)
	}
	for _, p := range paths {
		if strings.Contains(p, "/indexers/all/") {
			t.Errorf("interactive search used aggregate endpoint: %v", paths)
		}
	}
	if v.Payload == nil || len(v.Payload.Indexers) != 0 {
		t.Errorf("payload indexers = %+v", v.Payload)
	}
}

func TestSearchStartValidation(t *testing.T) {
	h := &searchTestJackett{items: map[string]int{"good1": 1}}
	s := newSearchTestServer(t, h)

	// Non-POST.
	rec := httptest.NewRecorder()
	s.handleSearchStart(rec, httptest.NewRequest(http.MethodGet, "/search/start", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET start status = %d, want 405", rec.Code)
	}
	// Empty q.
	rec = postSearchStart(t, s, url.Values{"q": {"   "}})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("empty q status = %d, want 400", rec.Code)
	}
	// Jackett not configured.
	bare := &Server{}
	rec = postSearchStart(t, bare, url.Values{"q": {"test"}})
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("unconfigured status = %d, want 503", rec.Code)
	}
	// No active indexer and no explicit selection.
	noActive := newSearchTestServer(t, h)
	noActive.jackettActive = map[string]bool{}
	rec = postSearchStart(t, noActive, url.Values{"q": {"test"}})
	if rec.Code != http.StatusBadRequest {
		t.Errorf("no indexer status = %d, want 400", rec.Code)
	}
	var bad struct {
		OK  bool   `json:"ok"`
		Msg string `json:"msg"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &bad); err != nil || bad.OK || bad.Msg == "" {
		t.Errorf("no indexer response = %s err=%v", rec.Body.String(), err)
	}

	// Progress endpoint validation.
	rec = getSearchProgress(s, "")
	if rec.Code != http.StatusBadRequest {
		t.Errorf("missing id status = %d, want 400", rec.Code)
	}
	rec = getSearchProgress(s, "does-not-exist")
	if rec.Code != http.StatusNotFound {
		t.Errorf("unknown id status = %d, want 404", rec.Code)
	}
	rec = httptest.NewRecorder()
	s.handleSearchProgress(rec, httptest.NewRequest(http.MethodPost, "/search/progress?id=x", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST progress status = %d, want 405", rec.Code)
	}
}

func TestSearchRoutesRegistered(t *testing.T) {
	// Unconfigured server: reaching the handler yields 503, while a missing
	// route would be 404.
	_, _, mux := newTestServer()
	req := httptest.NewRequest(http.MethodPost, "/search/start", strings.NewReader("q=test"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("POST /search/start status = %d, want 503 (route missing?)", rec.Code)
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/search/progress?id=nope", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("GET /search/progress status = %d, want 404", rec.Code)
	}
}

func TestSearchRoutesRequireAuth(t *testing.T) {
	old := currentWebPassword()
	setWebPasswordValue("pbkdf2-sha256$test-placeholder")
	t.Cleanup(func() { setWebPasswordValue(old) })
	mux := http.NewServeMux()
	(&Server{}).registerRoutes(mux)
	for _, tc := range []struct{ method, target, body string }{
		{http.MethodPost, "/search/start", "q=test"},
		{http.MethodGet, "/search/progress?id=abc", ""},
	} {
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(tc.body))
		if tc.method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Errorf("%s %s = %d location %q, want 303 /login", tc.method, tc.target, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestSearchPageAcceptsPrefilledQuery(t *testing.T) {
	_, _, mux := newTestServer()
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/search?q=hello%20world&autostart=1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /search status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `value="hello world"`) {
		t.Error("search query from the URL was not prefilled into #search-q")
	}
}

func TestSearchJobExpiryAndCapacity(t *testing.T) {
	s := &Server{}
	base := time.Now().Add(-2 * time.Minute)
	ids := make([]string, 0, maxSearchJobs)
	for i := 0; i < maxSearchJobs; i++ {
		job := &searchJob{
			state:      "done",
			finishedAt: base.Add(time.Duration(i) * time.Second),
			startedAt:  base,
		}
		id, err := s.addSearchJob(job)
		if err != nil {
			t.Fatalf("add job %d: %v", i, err)
		}
		ids = append(ids, id)
	}
	// Adding one more evicts the oldest finished job.
	extra := &searchJob{state: "done", finishedAt: time.Now(), startedAt: time.Now()}
	if _, err := s.addSearchJob(extra); err != nil {
		t.Fatalf("add over capacity: %v", err)
	}
	if s.getSearchJob(ids[0]) != nil {
		t.Error("oldest finished job was not evicted")
	}
	if s.getSearchJob(ids[len(ids)-1]) == nil {
		t.Error("newest finished job unexpectedly dropped")
	}
	if len(s.searchJobs) != maxSearchJobs {
		t.Errorf("job table size = %d, want %d", len(s.searchJobs), maxSearchJobs)
	}

	// Expired finished jobs are swept by getSearchJob.
	s.searchJobsMu.Lock()
	s.searchJobs["expired"] = &searchJob{state: "done", finishedAt: time.Now().Add(-searchJobTTL - time.Second)}
	s.searchJobsMu.Unlock()
	if s.getSearchJob("expired") != nil {
		t.Error("expired job returned")
	}
	if _, ok := s.searchJobs["expired"]; ok {
		t.Error("expired job was not removed")
	}

	// A full table of running jobs is rejected instead of growing without bound.
	full := &Server{}
	for i := 0; i < maxSearchJobs; i++ {
		if _, err := full.addSearchJob(&searchJob{state: "running"}); err != nil {
			t.Fatalf("add running job %d: %v", i, err)
		}
	}
	if _, err := full.addSearchJob(&searchJob{state: "running"}); err == nil {
		t.Error("expected an error when every job slot is running")
	}
}

func TestSearchJobFinishIsIdempotent(t *testing.T) {
	job := &searchJob{
		state:      "running",
		total:      2,
		entries:    []searchProgressEntry{{ID: "a", State: "pending"}, {ID: "b", State: "pending"}},
		entryIndex: map[string]int{"a": 0, "b": 1},
		errors:     map[string]string{},
		startedAt:  time.Now(),
	}
	// Duplicate callbacks must not double-count.
	job.markFinished("a", 3, nil, 10*time.Millisecond)
	job.markFinished("a", 3, nil, 10*time.Millisecond)
	job.markFinished("b", 0, fmt.Errorf("boom"), 5*time.Millisecond)
	job.markFinished("b", 0, fmt.Errorf("boom"), 5*time.Millisecond)
	v := job.snapshot(time.Now())
	if v.Done != 2 || v.Succeeded != 1 || v.Failed != 1 || v.Results != 3 {
		t.Errorf("counters after duplicate callbacks = %+v", v)
	}
	if _, ok := v.Errors["b"]; !ok {
		t.Errorf("errors = %v", v.Errors)
	}
	// finish is idempotent too.
	job.finish(searchPayload{Query: "q"}, map[string]string{"b": "b: boom"})
	job.finish(searchPayload{Query: "other"}, nil)
	v = job.snapshot(time.Now())
	if v.State != "done" || v.Payload == nil || v.Payload.Query != "q" {
		t.Errorf("finish not idempotent: %+v", v)
	}

	// A panic path marks the job failed instead of leaving it running forever.
	bad := &searchJob{
		state: "running", total: 1,
		entries:    []searchProgressEntry{{ID: "a", State: "pending"}},
		entryIndex: map[string]int{"a": 0}, errors: map[string]string{},
		startedAt: time.Now(),
	}
	bad.fail("internal")
	v = bad.snapshot(time.Now())
	if v.State != "error" || v.Msg != "internal" {
		t.Errorf("failed job snapshot = %+v", v)
	}
}

func TestSearchProgressPageWiring(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`id="search-progress"`,
		`id="search-progress-text"`,
		`id="search-progress-meta"`,
		`id="search-progress-bar"`,
		`id="search-progress-list"`,
		`id="search-errors"`,
		`function startAsyncSearch(`,
		`function pollSearchJob(`,
		`function updateSearchProgress(`,
		`function renderSearchErrors(`,
		`fetch('/search/start'`,
		`'/search/progress?id='`,
		`class="search-replay-form"`,
		`function goSearch(query,subscribe)`,
		`autostart=1`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("search page is missing progress wiring %q", want)
		}
	}
	// Progress/error text is written with textContent or DOM nodes, never by
	// concatenating indexer names into HTML.
	start := strings.Index(src, "function updateSearchProgress(")
	end := strings.Index(src, "function applyAsyncPayload(")
	if start < 0 || end <= start {
		t.Fatal("progress rendering block not found")
	}
	block := src[start:end]
	if strings.Contains(block, "innerHTML") {
		t.Error("progress renderer must not use innerHTML")
	}
	if !strings.Contains(block, "textContent") {
		t.Error("progress renderer should set text via textContent")
	}
}

func TestSearchProgressTranslationsPresent(t *testing.T) {
	for _, key := range []string{
		"search_progress_starting", "search_progress_running", "search_progress_finalizing",
		"search_progress_done", "search_progress_error", "search_progress_results",
		"search_progress_elapsed", "search_progress_waiting", "search_progress_working",
		"search_progress_done_state", "search_progress_failed", "search_progress_count",
		"search_no_indexers", "search_job_missing", "search_too_many_jobs",
		"search_start_bad_form", "search_save_failed",
	} {
		for _, lang := range []string{"zh", "en"} {
			got := tr(lang, key)
			if got == "" || got == key {
				t.Errorf("missing %s translation for %q", lang, key)
			}
		}
	}
}
