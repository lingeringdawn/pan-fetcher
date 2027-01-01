package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lingeringdawn/pan-fetcher/indexer"
	"github.com/lingeringdawn/pan-fetcher/notify"
)

// ---------- helpers ----------

// resetRuntimeIssues clears the global issue store for a test and restores it.
func resetRuntimeIssues(t *testing.T) {
	t.Helper()
	saved := runtimeIssues.path
	runtimeIssues.SetPath("")
	runtimeIssues.Reset()
	t.Cleanup(func() {
		runtimeIssues.SetPath(saved)
		runtimeIssues.Reset()
	})
}

// resetIndexerHealth clears the global indexer stats for a test.
func resetIndexerHealth(t *testing.T) {
	t.Helper()
	saved := indexerHealth.path
	indexerHealth.SetPath("")
	indexerHealth.mu.Lock()
	indexerHealth.items = make(map[string]*indexerStat)
	indexerHealth.mu.Unlock()
	t.Cleanup(func() { indexerHealth.SetPath(saved) })
}

// sampleTorznabRSS builds a Torznab search response for one indexer.
func sampleTorznabRSS(indexerID, indexerName, title string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>` +
		`<item><title>` + title + `</title>` +
		`<guid>magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&amp;dn=item</guid>` +
		`<link>https://example.test/view/` + indexerID + `</link>` +
		`<comments>https://example.test/view/` + indexerID + `</comments>` +
		`<jackettindexer id="` + indexerID + `">` + indexerName + `</jackettindexer>` +
		`<enclosure url="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567" type="application/x-bittorrent"/>` +
		`<torznab:attr name="seeders" value="5"/>` +
		`<torznab:attr name="peers" value="2"/>` +
		`</item></channel></rss>`
}

type fakeJackett struct {
	srv   *httptest.Server
	mu    sync.Mutex
	paths []string
}

func newFakeJackett(t *testing.T) *fakeJackett {
	t.Helper()
	h := &fakeJackett{}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.paths = append(h.paths, r.URL.Path)
		h.mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml")
		switch {
		case strings.Contains(r.URL.Path, "/indexers/all/"):
			w.Write([]byte(sampleTorznabRSS("allidx", "All", "[all] aggregate item")))
		case strings.Contains(r.URL.Path, "/indexers/good1/"):
			w.Write([]byte(sampleTorznabRSS("good1", "Good One", "[good1] item")))
		case strings.Contains(r.URL.Path, "/indexers/bad1/"):
			w.WriteHeader(http.StatusInternalServerError)
			w.Write([]byte("upstream exploded"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *fakeJackett) seenPaths() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.paths...)
}

// ---------- issue store ----------

func TestIssueStoreRaiseResolveAndPersist(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/issues.json"
	st := &issueStore{items: make(map[string]*runtimeIssue)}
	st.SetPath(path)

	if !st.Raise("indexer:mikan", IssueWarning, "indexer", "mikan", "timeout") {
		t.Fatal("first Raise should report the entry as new")
	}
	if st.Raise("indexer:mikan", IssueWarning, "indexer", "mikan", "timeout again") {
		t.Fatal("a repeat of the same key must not be reported as new")
	}
	st.Raise("sub:番剧 A", IssueError, "sub", "番剧 A", "fetch RSS failed")
	st.Flush()

	list := st.List()
	if len(list) != 2 {
		t.Fatalf("want 2 issues, got %d", len(list))
	}
	// Errors sort before warnings regardless of insertion order.
	if list[0].Key != "sub:番剧 A" || list[1].Key != "indexer:mikan" {
		t.Errorf("wrong order: %q then %q", list[0].Key, list[1].Key)
	}
	if list[1].Count != 2 {
		t.Errorf("repeat count = %d, want 2", list[1].Count)
	}

	// Reload from disk: the panel must survive a restart.
	st2 := &issueStore{items: make(map[string]*runtimeIssue)}
	st2.SetPath(path)
	t.Cleanup(st2.Flush)
	st2.Load()
	if len(st2.List()) != 2 {
		t.Fatalf("reloaded issues = %d, want 2", len(st2.List()))
	}
	if got := st2.List()[1].Count; got != 2 {
		t.Errorf("reloaded count = %d, want 2", got)
	}

	if !st2.Resolve("indexer:mikan") {
		t.Error("Resolve should report that the issue was present")
	}
	if st2.Resolve("indexer:mikan") {
		t.Error("resolving twice should report false the second time")
	}
	if len(st2.List()) != 1 {
		t.Errorf("after resolve want 1 issue, got %d", len(st2.List()))
	}
}

func TestDismissHidesIssueButKeepsFailureStreak(t *testing.T) {
	resetRuntimeIssues(t)
	if !runtimeIssues.Raise("sub:番剧 A", IssueError, "sub", "番剧 A", "first") {
		t.Fatal("first Raise should be new")
	}
	runtimeIssues.Dismiss("sub:番剧 A")
	if got := runtimeIssues.List(); len(got) != 0 {
		t.Errorf("dismissed issue is still visible: %+v", got)
	}
	// Another failure of the same streak re-shows the entry but is not "new":
	// Raise must return false so sub.failed is not sent again.
	if runtimeIssues.Raise("sub:番剧 A", IssueError, "sub", "番剧 A", "second") {
		t.Error("a failure after dismissal must not count as a new failure streak")
	}
	got := runtimeIssues.List()
	if len(got) != 1 || got[0].Count != 2 {
		t.Errorf("re-raised issue = %+v, want visible with count 2", got)
	}
	// Clear hides everything but still leaves the streak for the recovery check.
	runtimeIssues.Clear()
	if len(runtimeIssues.List()) != 0 {
		t.Error("Clear should hide all visible issues")
	}
	if !runtimeIssues.Resolve("sub:番剧 A") {
		t.Error("the cleared entry should still resolve, so the recovery event fires")
	}
}

func TestIssueViewsLocalizeTitles(t *testing.T) {
	zh := issueTitle("zh", runtimeIssue{Kind: "sub", Subject: "番剧 A"})
	if !strings.Contains(zh, "番剧 A") {
		t.Errorf("zh title should include the subscription name: %q", zh)
	}
	en := issueTitle("en", runtimeIssue{Kind: "indexer", Subject: "mikan"})
	if !strings.Contains(en, "mikan") {
		t.Errorf("en title should include the indexer id: %q", en)
	}
	if issueTitle("zh", runtimeIssue{Kind: "auth"}) == issueTitle("en", runtimeIssue{Kind: "auth"}) {
		t.Error("auth titles should be localized")
	}
}

// ---------- indexer status ----------

func TestIndexerStatusClassification(t *testing.T) {
	cases := []struct {
		name string
		stat indexerStat
		want string
	}{
		{"never queried", indexerStat{}, "unknown"},
		{"successful and fast", indexerStat{LastAttempt: time.Now(), LastOK: true, LastLatency: 200}, "ok"},
		{"successful but slow", indexerStat{LastAttempt: time.Now(), LastOK: true, LastLatency: 5000}, "slow"},
		{"failed", indexerStat{LastAttempt: time.Now(), LastOK: false, LastLatency: 100}, "failed"},
	}
	for _, c := range cases {
		if got := indexerStatusOf(c.stat); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestFillIndexerHealth(t *testing.T) {
	resetIndexerHealth(t)
	indexerHealth.Record("good1", 120*time.Millisecond, nil)
	info := indexer.IndexerInfo{ID: "good1"}
	fillIndexerHealth(&info)
	if info.Status != "ok" || !info.Healthy || info.LastLatencyMs != 120 {
		t.Errorf("good1 status not filled: %+v", info)
	}
	if info.LastTest == "" || info.LastSuccess == "" {
		t.Errorf("times should be filled: %+v", info)
	}

	info2 := indexer.IndexerInfo{ID: "never-seen1"}
	fillIndexerHealth(&info2)
	if info2.Status != "unknown" {
		t.Errorf("unseen indexer status = %q, want unknown", info2.Status)
	}
}

func TestIndexerHealthPersists(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/indexer-health.json"
	st := &indexerHealthStore{items: make(map[string]*indexerStat)}
	st.SetPath(path)
	st.Record("mikan", 2*time.Second, nil)
	st.Record("acgrip", time.Second, errors.New("timeout"))
	st.Flush()

	st2 := &indexerHealthStore{items: make(map[string]*indexerStat)}
	st2.SetPath(path)
	st2.Load()
	got, ok := st2.Get("mikan")
	if !ok || !got.LastOK || got.LastLatency != 2000 {
		t.Errorf("reloaded mikan = %+v ok=%v", got, ok)
	}
	bad, ok := st2.Get("acgrip")
	if !ok || bad.LastOK || bad.LastError != "timeout" {
		t.Errorf("reloaded acgrip = %+v ok=%v", bad, ok)
	}
}

// ---------- direct indexer search ----------

func TestSearchJackettSelectedQueriesOnlyChosenIndexers(t *testing.T) {
	resetRuntimeIssues(t)
	resetIndexerHealth(t)
	h := newFakeJackett(t)
	s := &Server{JackettURL: h.srv.URL, JackettAPIKey: "key"}

	out := s.searchJackettSelected([]string{"good1", "bad1"}, "query", 0)

	if out.Succeeded != 1 {
		t.Errorf("Succeeded = %d, want 1 (bad1 failed)", out.Succeeded)
	}
	if len(out.Results) != 1 || out.Results[0].Tracker != "good1" {
		t.Errorf("unexpected results: %+v", out.Results)
	}
	if _, ok := out.Errors["bad1"]; !ok {
		t.Errorf("missing error for bad1: %v", out.Errors)
	}
	if _, ok := out.Errors["good1"]; ok {
		t.Errorf("good1 should not have an error: %v", out.Errors)
	}

	for _, p := range h.seenPaths() {
		if strings.Contains(p, "/indexers/all/") {
			t.Errorf("aggregate endpoint was called: %s", p)
		}
	}
	if len(h.seenPaths()) != 2 {
		t.Errorf("want 2 indexer calls, saw %v", h.seenPaths())
	}

	if st, ok := indexerHealth.Get("good1"); !ok || !st.LastOK || st.LastLatency < 0 {
		t.Errorf("good1 health not recorded: %+v ok=%v", st, ok)
	}
	if st, ok := indexerHealth.Get("bad1"); !ok || st.LastOK || st.LastError == "" {
		t.Errorf("bad1 health not recorded: %+v ok=%v", st, ok)
	}
	foundBad := false
	for _, it := range runtimeIssues.List() {
		if it.Key == "indexer:bad1" {
			foundBad = true
			if it.Severity != IssueWarning {
				t.Errorf("indexer issue severity = %q, want warning", it.Severity)
			}
		}
	}
	if !foundBad {
		t.Error("indexer:bad1 should be raised as a runtime issue")
	}
}

func TestSearchJackettSelectedAggregateFallback(t *testing.T) {
	resetRuntimeIssues(t)
	resetIndexerHealth(t)
	h := newFakeJackett(t)
	s := &Server{JackettURL: h.srv.URL, JackettAPIKey: "key"}

	out := s.searchJackettSelected(nil, "query", 0)
	if out.Succeeded != 1 || len(out.Results) != 1 {
		t.Errorf("aggregate result: succeeded=%d results=%d", out.Succeeded, len(out.Results))
	}
	calledAll := false
	for _, p := range h.seenPaths() {
		if strings.Contains(p, "/indexers/all/") {
			calledAll = true
		}
	}
	if !calledAll {
		t.Errorf("expected aggregate endpoint, saw %v", h.seenPaths())
	}
	if len(out.Results) > 0 && out.Results[0].Tracker != "allidx" {
		t.Errorf("unexpected tracker %q", out.Results[0].Tracker)
	}
}

func TestSearchJackettSelectedAggregateFailureRaisesIssue(t *testing.T) {
	resetRuntimeIssues(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	s := &Server{JackettURL: srv.URL, JackettAPIKey: "key"}

	out := s.searchJackettSelected(nil, "query", 0)
	if out.Succeeded != 0 || len(out.Errors) == 0 {
		t.Errorf("expected aggregate failure, got %+v", out)
	}
	found := false
	for _, it := range runtimeIssues.List() {
		if it.Key == "jackett:search" {
			found = true
		}
	}
	if !found {
		t.Error("jackett:search issue should be raised on an aggregate failure")
	}
}

// TestHandleRssSearchFailsWhenAllIndexersFail verifies an empty feed is not
// returned when every requested indexer failed.
//
// Writing an empty RSS document would make a subscription look like a quiet
// success ("no items") while every source was unreachable; an error response
// makes it a failure that the scheduler retries and the dashboard reports.
func TestHandleRssSearchFailsWhenAllIndexersFail(t *testing.T) {
	resetRuntimeIssues(t)
	h := newFakeJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: h.srv.URL, JackettAPIKey: "key", Port: 8115}

	req := httptest.NewRequest("GET", "/rss/search?q=foo&indexers=jackett:bad1", nil)
	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Errorf("status = %d, want 502; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "jackett search failed") {
		t.Errorf("body should explain the failure: %s", rec.Body.String())
	}
}

func TestHandleRssSearchPartialSuccessStillServesFeed(t *testing.T) {
	resetRuntimeIssues(t)
	h := newFakeJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: h.srv.URL, JackettAPIKey: "key", Port: 8115}

	req := httptest.NewRequest("GET", "/rss/search?q=item&indexers=jackett:good1,jackett:bad1", nil)
	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "<title>[good1] item</title>") {
		t.Errorf("feed should include the successful indexer's item")
	}
}

func TestHandleRssSearchChosenIndexerOnly(t *testing.T) {
	resetRuntimeIssues(t)
	h := newFakeJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: h.srv.URL, JackettAPIKey: "key", Port: 8115}

	req := httptest.NewRequest("GET", "/rss/search?q=foo&indexers=jackett:good1", nil)
	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	for _, p := range h.seenPaths() {
		if strings.Contains(p, "/indexers/all/") {
			t.Errorf("a named indexer must not trigger the aggregate endpoint: %s", p)
		}
	}
}

// ---------- indexer test handler ----------

func TestHandleJKTestIndexerRecordsHealth(t *testing.T) {
	resetRuntimeIssues(t)
	resetIndexerHealth(t)
	h := newFakeJackett(t)
	s := &Server{JackettURL: h.srv.URL, JackettAPIKey: "key"}

	req := httptest.NewRequest("POST", "/indexers", nil)
	rec := httptest.NewRecorder()
	s.handleJKTestIndexer(rec, req, "good1")

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v (body %s)", err, rec.Body.String())
	}
	if resp["ok"] != true || resp["status"] != "ok" {
		t.Errorf("unexpected response: %v", resp)
	}
	if st, ok := indexerHealth.Get("good1"); !ok || !st.LastOK {
		t.Errorf("health not recorded after manual test: %+v", st)
	}
}

func TestHandleJKTestIndexerFailureReportsError(t *testing.T) {
	resetRuntimeIssues(t)
	resetIndexerHealth(t)
	h := newFakeJackett(t)
	s := &Server{JackettURL: h.srv.URL, JackettAPIKey: "key"}

	req := httptest.NewRequest("POST", "/indexers", nil)
	rec := httptest.NewRecorder()
	s.handleJKTestIndexer(rec, req, "bad1")

	var resp map[string]interface{}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp["ok"] != false || resp["status"] != "failed" {
		t.Errorf("unexpected response: %v", resp)
	}
	if _, ok := resp["msg"]; !ok {
		t.Errorf("failure response should carry a message: %v", resp)
	}
	if _, ok := indexerHealth.Get("bad1"); !ok {
		t.Error("failed attempt should be recorded")
	}
}

func TestHandleIndexersPostJkTestIsWired(t *testing.T) {
	src := readSource(t, "server.go")
	if !strings.Contains(src, `case "jk_test":`) {
		t.Error("the indexer page's test action is not handled")
	}
	if !strings.Contains(src, "func (s *Server) handleJKTestIndexer(") {
		t.Error("handleJKTestIndexer missing")
	}
}

// ---------- subscription failure/recovery notifications ----------

// scriptedAgent returns a configurable error from ProcessRSSFeed.
type scriptedAgent struct {
	*fakeServerAgent
	mu  sync.Mutex
	err error
}

func (a *scriptedAgent) ProcessRSSFeed(url, cid, savepath, subKey string) ([]string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return nil, a.err
}

func (a *scriptedAgent) setErr(err error) {
	a.mu.Lock()
	a.err = err
	a.mu.Unlock()
}

// captureChannel records every event delivered to it.
type captureChannel struct {
	mu     sync.Mutex
	events []notify.Event
}

func (c *captureChannel) Name() string               { return "capture" }
func (c *captureChannel) Events() []notify.EventType { return nil }
func (c *captureChannel) Send(ev notify.Event) error {
	c.mu.Lock()
	c.events = append(c.events, ev)
	c.mu.Unlock()
	return nil
}

func (c *captureChannel) snapshot() []notify.Event {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]notify.Event(nil), c.events...)
}

func waitForEvents(t *testing.T, c *captureChannel, n int) []notify.Event {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if got := c.snapshot(); len(got) >= n {
			return got
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := c.snapshot()
	t.Fatalf("timed out waiting for %d events, got %d: %v", n, len(got), got)
	return nil
}

func TestSubscriptionNotifiesOnlyFirstFailureAndRecovery(t *testing.T) {
	resetRuntimeIssues(t)
	savedSubs := subsRunning
	subsRunning = make(map[string]bool)
	t.Cleanup(func() { subsRunning = savedSubs })

	ch := &captureChannel{}
	notify.SetChannels([]notify.Channel{ch})
	t.Cleanup(func() { notify.SetChannels(nil) })

	agent := &scriptedAgent{fakeServerAgent: &fakeServerAgent{}, err: errors.New("fetch RSS failed: x")}
	srv := &Server{Agent: agent}

	// First failure raises the issue and sends one event.
	if _, err := srv.runSubscription("番剧 A", "/feed", "1", "", ""); err == nil {
		t.Fatal("expected the run to fail")
	}
	evs := waitForEvents(t, ch, 1)
	if evs[0].Type != notify.EventSubFailed {
		t.Errorf("event type = %q, want %q", evs[0].Type, notify.EventSubFailed)
	}
	if evs[0].Data["sub"] != "番剧 A" {
		t.Errorf("event data missing sub: %v", evs[0].Data)
	}

	// A retry that fails the same way must not send another event.
	if _, err := srv.runSubscription("番剧 A", "/feed", "1", "", ""); err == nil {
		t.Fatal("expected the retry to fail")
	}
	time.Sleep(80 * time.Millisecond)
	if got := len(ch.snapshot()); got != 1 {
		t.Errorf("repeated failure sent %d events, want 1", got)
	}
	for _, it := range runtimeIssues.List() {
		if it.Key == "sub:番剧 A" && it.Count != 2 {
			t.Errorf("issue count = %d, want 2", it.Count)
		}
	}

	// Success recovers: one recovered event, issue gone.
	agent.setErr(nil)
	if _, err := srv.runSubscription("番剧 A", "/feed", "1", "", ""); err != nil {
		t.Fatalf("recovery run failed: %v", err)
	}
	evs = waitForEvents(t, ch, 2)
	if evs[1].Type != notify.EventSubRecovered {
		t.Errorf("event type = %q, want %q", evs[1].Type, notify.EventSubRecovered)
	}
	if len(runtimeIssues.List()) != 0 {
		t.Errorf("issue should be resolved after recovery: %+v", runtimeIssues.List())
	}

	// A later success must not emit another recovered event.
	if _, err := srv.runSubscription("番剧 A", "/feed", "1", "", ""); err != nil {
		t.Fatalf("stable run failed: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	if got := len(ch.snapshot()); got != 2 {
		t.Errorf("a stable success sent an extra event; total %d", got)
	}
}

func TestSubscriptionAuthErrorRaisesLoginIssue(t *testing.T) {
	resetRuntimeIssues(t)
	savedSubs := subsRunning
	subsRunning = make(map[string]bool)
	t.Cleanup(func() { subsRunning = savedSubs })

	agent := &scriptedAgent{
		fakeServerAgent: &fakeServerAgent{},
		err:             errors.New("115 授权失败，请重新登录"),
	}
	srv := &Server{Agent: agent}
	if _, err := srv.runSubscription("番剧 A", "/feed", "1", "", ""); err == nil {
		t.Fatal("expected failure")
	}
	found := false
	for _, it := range runtimeIssues.List() {
		if it.Key == "auth:115" {
			found = true
			if it.Kind != "auth" || it.Severity != IssueError {
				t.Errorf("auth issue fields wrong: %+v", it)
			}
		}
	}
	if !found {
		t.Errorf("a 115 auth error should raise auth:115: %+v", runtimeIssues.List())
	}
}

func TestIsP115AuthError(t *testing.T) {
	yes := []string{"115 未登录", "115 授权失败，请重新登录", "登录已失效"}
	for _, msg := range yes {
		if !isP115AuthError(errors.New(msg)) {
			t.Errorf("%q should be recognised as an auth error", msg)
		}
	}
	no := []string{"fetch RSS failed: x", "115 响应异常", "connection refused"}
	for _, msg := range no {
		if isP115AuthError(errors.New(msg)) {
			t.Errorf("%q should not be treated as an auth error", msg)
		}
	}
	if isP115AuthError(nil) {
		t.Error("nil is not an auth error")
	}
}

// ---------- template / UI wiring ----------

func TestDashboardHasIssuePanel(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`id="runtime-issues"`,
		`issue_panel_title`,
		`action="/issues/dismiss"`,
		`name="all"`,
		`issue_panel_dismiss`,
		`issue_panel_times`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("dashboard issue panel missing %q", want)
		}
	}
}

func TestDashboardRendersRaisedIssue(t *testing.T) {
	resetRuntimeIssues(t)
	runtimeIssues.Raise("sub:测试番剧", IssueError, "sub", "测试番剧", "fetch RSS failed: http://example.test/feed")
	_, _, mux := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	body := rec.Body.String()
	if !strings.Contains(body, "runtime-issues") {
		t.Error("dashboard did not render the issue panel")
	}
	if !strings.Contains(body, "测试番剧") {
		t.Error("dashboard did not show the failing subscription")
	}
	if !strings.Contains(body, "fetch RSS failed") {
		t.Error("dashboard did not show the issue detail")
	}
}

func TestIndexerPageShowsStatusAndTestButton(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`idx-health-`,
		`idx_status_ok`,
		`idx_status_slow`,
		`idx_status_failed`,
		`idx_status_unknown`,
		`jkTestIndexer(`,
		`onclick="jkTestIndexer('{{.ID}}',this)"`,
		`function jkTestIndexer(id, btn)`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("indexer page missing %q", want)
		}
	}
}

func TestIndexerHealthSidecarResolved(t *testing.T) {
	dir := t.TempDir()
	savedDir, savedIssues, savedHealth := dataDir, issuesPath, indexerHealthPath
	t.Cleanup(func() { dataDir, issuesPath, indexerHealthPath = savedDir, savedIssues, savedHealth })

	InitDataDir(dir + "/db.sqlite")
	for name, p := range map[string]string{"issuesPath": issuesPath, "indexerHealthPath": indexerHealthPath} {
		if !strings.HasPrefix(p, dir) {
			t.Errorf("%s = %q, want it under %q", name, p, dir)
		}
	}
	if _, err := os.Stat(issuesPath); err == nil {
		t.Error("issues.json should not exist yet")
	}
}

// Ensure the notify package's new event types are among the choices a channel
// can subscribe to.
func TestNewEventsSelectableInNotify(t *testing.T) {
	for _, want := range []notify.EventType{notify.EventSubFailed, notify.EventSubRecovered} {
		if !want.Valid() {
			t.Errorf("%q should be valid", want)
		}
		found := false
		for _, have := range notify.AllEventTypes() {
			if have == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%q missing from AllEventTypes", want)
		}
	}
}

// check url values helper for manual test endpoint
var _ = url.Values{}
