package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/deadblue/elevengo"
)

// writeRawSubs writes a legacy-shaped rss.json for migration/action tests.
func writeRawSubs(t *testing.T, feeds map[string][]rssFeedEntry) {
	t.Helper()
	data, err := json.MarshalIndent(feeds, "", "  ")
	if err != nil {
		t.Fatalf("marshal feeds: %v", err)
	}
	if err := os.WriteFile(rssJsonPath, data, 0o600); err != nil {
		t.Fatalf("write feeds: %v", err)
	}
}

func readFeedMap(t *testing.T) map[string][]rssFeedEntry {
	t.Helper()
	data, err := os.ReadFile(rssJsonPath)
	if err != nil {
		t.Fatalf("read feeds: %v", err)
	}
	var feeds map[string][]rssFeedEntry
	if err := json.Unmarshal(data, &feeds); err != nil {
		t.Fatalf("unmarshal feeds: %v", err)
	}
	return feeds
}

func TestSameNameSubscriptionsGetIndependentIdentity(t *testing.T) {
	withTempSubs(t)
	srv := &Server{Port: 8115}
	for i := 0; i < 2; i++ {
		rec := postSubscribe(t, srv, url.Values{
			"name": {"同名订阅"},
			"url":  {fmt.Sprintf("https://example.com/feed%d", i)},
			"cid":  {"123"},
		})
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("subscribe %d status = %d body=%s", i, rec.Code, rec.Body.String())
		}
	}
	subs := readSubs(t)
	if len(subs) != 2 {
		t.Fatalf("want 2 subscriptions with the same name, got %d", len(subs))
	}
	if subs[0].Name != "同名订阅" || subs[1].Name != "同名订阅" {
		t.Fatalf("names changed: %+v", subs)
	}
	if subs[0].ID <= 0 || subs[1].ID <= 0 || subs[0].ID == subs[1].ID {
		t.Fatalf("ids must be positive and distinct: %d, %d", subs[0].ID, subs[1].ID)
	}
	if subs[0].DedupKey == "" || subs[1].DedupKey == "" || subs[0].DedupKey == subs[1].DedupKey {
		t.Fatalf("dedup keys must be distinct: %q, %q", subs[0].DedupKey, subs[1].DedupKey)
	}
	for _, e := range subs {
		if e.CreatedAt == "" {
			t.Errorf("subscription #%d has no created_at", e.ID)
		} else if _, err := time.Parse(time.RFC3339, e.CreatedAt); err != nil {
			t.Errorf("subscription #%d created_at = %q: %v", e.ID, e.CreatedAt, err)
		}
		if e.DedupKey == e.Name {
			t.Errorf("new subscription #%d must not use the shared display name as its dedup key", e.ID)
		}
	}
}

func TestLegacyDuplicateNamesMigrateToDistinctKeys(t *testing.T) {
	feeds := map[string][]rssFeedEntry{
		"example.com": {
			{Name: "同名", URL: "/rss/search?q=a", Enabled: true},
			{Name: "同名", URL: "/rss/search?q=b", Enabled: true},
			{Name: "其他", URL: "/rss/search?q=c", Enabled: true},
		},
	}
	changed, migrations := normalizeRssFeeds(feeds)
	if !changed {
		t.Fatal("legacy entries should be marked changed")
	}
	entries := feeds["example.com"]
	if entries[0].ID != 1 || entries[1].ID != 2 || entries[2].ID != 3 {
		t.Fatalf("assigned ids = %d,%d,%d", entries[0].ID, entries[1].ID, entries[2].ID)
	}
	if entries[0].DedupKey != "同名" {
		t.Errorf("first legacy entry should keep the name-based bucket, got %q", entries[0].DedupKey)
	}
	if entries[1].DedupKey != "sub:2" {
		t.Errorf("duplicate legacy entry key = %q, want sub:2", entries[1].DedupKey)
	}
	if entries[2].DedupKey != "其他" {
		t.Errorf("unrelated legacy entry key = %q", entries[2].DedupKey)
	}
	if len(migrations) != 1 || migrations[0].From != "同名" || migrations[0].To != "sub:2" {
		t.Fatalf("migrations = %+v", migrations)
	}

	// Running the migration again must be a no-op.
	if again, more := normalizeRssFeeds(feeds); again || len(more) != 0 {
		t.Fatalf("normalization is not idempotent: changed=%v migrations=%+v", again, more)
	}
}

func TestReadRssFeedsPersistsLegacyIdentity(t *testing.T) {
	withTempSubs(t)
	writeRawSubs(t, map[string][]rssFeedEntry{
		"example.com": {
			{Name: "旧订阅", URL: "/rss/search?q=x", Cid: "1", Enabled: true},
		},
	})
	feeds, err := (&Server{}).readRssFeedsErr()
	if err != nil {
		t.Fatalf("readRssFeedsErr: %v", err)
	}
	e := feeds["example.com"][0]
	if e.ID != 1 || e.DedupKey != "旧订阅" {
		t.Fatalf("migrated entry = %+v", e)
	}
	// The migration was written back to disk, so the next process does not
	// reassign another id or lose the key.
	persisted := readSubs(t)
	if len(persisted) != 1 || persisted[0].ID != 1 || persisted[0].DedupKey != "旧订阅" {
		t.Fatalf("persisted entry = %+v", persisted)
	}
}

func TestDedupCopySubKeepsOldHistoryAndAllowsIndependentGrowth(t *testing.T) {
	d := newTestDedup()
	const (
		first  = "magnet:?xt=urn:btih:1111111111111111111111111111111111111111&dn=first"
		second = "magnet:?xt=urn:btih:2222222222222222222222222222222222222222&dn=second"
	)
	d.Add("old-name", first)
	d.CopySub("old-name", "sub:2")
	if !d.Has("sub:2", first) {
		t.Fatal("migrated subscription lost the already-seen release")
	}
	if !d.Has("old-name", first) {
		t.Fatal("original subscription lost its cache after copying")
	}
	if d.SubCount("old-name") != 1 || d.SubCount("sub:2") != 1 {
		t.Fatalf("counts old=%d new=%d, want 1/1", d.SubCount("old-name"), d.SubCount("sub:2"))
	}
	d.Add("sub:2", second)
	if d.Has("old-name", second) {
		t.Error("adding to the new subscription leaked into the old bucket")
	}
	if !d.Has("sub:2", second) {
		t.Error("new subscription did not record its own release")
	}
}

func TestSubscriptionActionsTargetIDAmongDuplicateNames(t *testing.T) {
	withTempSubs(t)
	writeRawSubs(t, map[string][]rssFeedEntry{
		"example.com": {
			{ID: 1, DedupKey: "同名", Name: "同名", URL: "/rss/search?q=old", Cid: "old-cid", SavePath: "old-path", Filter: "old-filter", Enabled: true, CreatedAt: "2027-01-01T00:00:00Z"},
			{ID: 2, DedupKey: "sub:2", Name: "同名", URL: "/rss/search?q=new", Cid: "new-cid", SavePath: "new-path", Filter: "new-filter", Enabled: false, CreatedAt: "2027-01-02T00:00:00Z"},
		},
	})
	_, mux := newRecordingServer(t)

	// Toggle only #2.
	rec := postForm(mux, "/subs", url.Values{
		"action": {"toggle"}, "id": {"2"}, "site": {"example.com"}, "name": {"同名"},
	}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("toggle status = %d", rec.Code)
	}
	entries := readFeedMap(t)["example.com"]
	if len(entries) != 2 || !entries[0].Enabled || !entries[1].Enabled {
		t.Fatalf("toggle touched the wrong subscription: %+v", entries)
	}
	if entries[0].ID != 1 || entries[1].ID != 2 {
		t.Fatalf("ids changed: %+v", entries)
	}

	// Edit only #2; #1 must keep all its fields.
	rec = postForm(mux, "/subs", url.Values{
		"action": {"edit"}, "id": {"2"}, "site": {"example.com"}, "name": {"同名"},
		"cid": {"edited-cid"}, "savepath": {"edited-path"}, "filter": {"edited-filter"},
	}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("edit status = %d", rec.Code)
	}
	entries = readFeedMap(t)["example.com"]
	if entries[0].Cid != "old-cid" || entries[0].SavePath != "old-path" || entries[0].Filter != "old-filter" || entries[0].URL != "/rss/search?q=old" {
		t.Errorf("editing #2 changed #1: %+v", entries[0])
	}
	if entries[1].Cid != "edited-cid" || entries[1].SavePath != "edited-path" || entries[1].Filter != "edited-filter" || entries[1].DedupKey != "sub:2" {
		t.Errorf("editing #2 did not apply to #2: %+v", entries[1])
	}

	// Delete #1; #2 survives with its own identity and timestamps untouched.
	rec = postForm(mux, "/subs", url.Values{
		"action": {"delete"}, "id": {"1"}, "site": {"example.com"}, "name": {"同名"},
	}, nil)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("delete status = %d", rec.Code)
	}
	entries = readFeedMap(t)["example.com"]
	if len(entries) != 1 || entries[0].ID != 2 || entries[0].DedupKey != "sub:2" {
		t.Fatalf("deleting #1 affected #2: %+v", entries)
	}
	if entries[0].CreatedAt != "2027-01-02T00:00:00Z" {
		t.Errorf("created_at changed on edit/delete of sibling: %q", entries[0].CreatedAt)
	}
}

func TestRunSubscriptionTouchesLastRunOnlyForItsOwnID(t *testing.T) {
	withTempSubs(t)
	srv := &Server{Port: 8115}
	for i := 0; i < 2; i++ {
		if err := addRSSFeed(fmt.Sprintf("https://example.com/feed%d", i), "同名", "", "1", ""); err != nil {
			t.Fatalf("add %d: %v", i, err)
		}
	}
	entries := readSubs(t)
	first, second := entries[0], entries[1]
	if first.DedupKey == second.DedupKey {
		t.Fatal("same-name subscriptions share a dedup key")
	}

	agent := &recordingAgent{fakeServerAgent: &fakeServerAgent{userInfo: elevengo.UserInfo{Id: 1}}, calls: make(chan feedCall, 4)}
	srv.Agent = agent
	if _, err := srv.runSubscription(first.runKey(), first.URL, first.Cid, first.SavePath, first.Filter); err != nil {
		t.Fatalf("run first: %v", err)
	}
	call := waitForFeedCall(t, agent)
	if call.subKey != first.runKey() {
		t.Errorf("ProcessRSSFeed got key %q, want %q", call.subKey, first.runKey())
	}
	entries = readSubs(t)
	byID := map[int64]rssFeedEntry{}
	for _, e := range entries {
		byID[e.ID] = e
	}
	if byID[first.ID].LastRunAt == "" {
		t.Error("first subscription's last_run_at was not recorded")
	}
	if byID[second.ID].LastRunAt != "" {
		t.Errorf("second subscription's last_run_at changed: %q", byID[second.ID].LastRunAt)
	}
	if byID[first.ID].CreatedAt == "" || byID[first.ID].CreatedAt != first.CreatedAt {
		t.Errorf("created_at changed while recording run: %q -> %q", first.CreatedAt, byID[first.ID].CreatedAt)
	}
	firstLastRun := byID[first.ID].LastRunAt

	// Explicit timestamp: only the matching unique key is updated.
	fixed := time.Date(2027, 1, 2, 9, 30, 0, 0, time.UTC)
	srv.touchRssSubLastRun(second.runKey(), fixed)
	entries = readSubs(t)
	byID = map[int64]rssFeedEntry{}
	for _, e := range entries {
		byID[e.ID] = e
	}
	if got := byID[second.ID].LastRunAt; got != fixed.Format(time.RFC3339) {
		t.Errorf("second last_run_at = %q, want %q", got, fixed.Format(time.RFC3339))
	}
	if got := byID[first.ID].LastRunAt; got != firstLastRun {
		t.Errorf("first last_run_at was overwritten by second subscription: %q -> %q", firstLastRun, got)
	}
	if got := srv.subscriptionLabelForKey(first.runKey()); got != fmt.Sprintf("同名 (#%d)", first.ID) {
		t.Errorf("notification label = %q", got)
	}
}

func TestSubsPageShowsIDsAndDates(t *testing.T) {
	withTempSubs(t)
	oldDir := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = oldDir })
	if err := os.WriteFile(filepath.Join(dataDir, "web-settings.json"), []byte(`{"lang":"zh","page_size":50,"timezone":"UTC"}`), 0o600); err != nil {
		t.Fatalf("write web settings: %v", err)
	}
	writeRawSubs(t, map[string][]rssFeedEntry{
		"example.com": {
			{
				ID: 7, DedupKey: "sub:7", Name: "测试订阅", URL: "/rss/search?q=x",
				Cid: "1", Enabled: true,
				CreatedAt: "2027-01-02T04:00:00Z", LastRunAt: "2027-01-02T05:30:00Z",
			},
		},
	})
	_, mux := newRecordingServer(t)
	req := httptest.NewRequest(http.MethodGet, "/subs", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /subs status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{
		"#7",
		"2027-01-02 04:00",
		"2027-01-02 05:30",
		`data-sub-id="7"`,
		`name="id" value="7"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("subscription page is missing %q", want)
		}
	}
	for _, key := range []string{"sub_id_label", "sub_created_label", "sub_updated_label", "sub_updated_hint"} {
		if tr("zh", key) == key || tr("en", key) == key {
			t.Errorf("missing translation %q", key)
		}
	}
}

func TestSubsRunByIDUsesStoredEntry(t *testing.T) {
	withTempSubs(t)
	writeRawSubs(t, map[string][]rssFeedEntry{
		"example.com": {
			{ID: 3, DedupKey: "sub:3", Name: "同名", URL: "/rss/search?q=first", Cid: "cid-1", SavePath: "p1", Filter: "f1", Enabled: true},
			{ID: 4, DedupKey: "sub:4", Name: "同名", URL: "/rss/search?q=second", Cid: "cid-2", SavePath: "p2", Filter: "f2", Enabled: true},
		},
	})
	agent, mux := newRecordingServer(t)
	rec := postForm(mux, "/subs/run", url.Values{"sub_id": {"4"}}, map[string]string{"X-Requested-With": "XMLHttpRequest"})
	if rec.Code != http.StatusOK {
		t.Fatalf("run status = %d body=%s", rec.Code, rec.Body.String())
	}
	call := waitForFeedCall(t, agent)
	if call.subKey != "sub:4" {
		t.Errorf("subKey = %q, want sub:4", call.subKey)
	}
	u, err := url.Parse(call.url)
	if err != nil {
		t.Fatalf("parse url: %v", err)
	}
	if u.Query().Get("q") != "second" || u.Query().Get("keyword") != "f2" {
		t.Errorf("ran wrong feed: %s", call.url)
	}
	if call.cid != "cid-2" || call.savepath != "p2" {
		t.Errorf("ran wrong destination: cid=%q savepath=%q", call.cid, call.savepath)
	}
}
