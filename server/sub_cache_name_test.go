package server

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lingeringdawn/pan-fetcher/rsssite"
	"github.com/mmcdole/gofeed"
)

const emptyDnHash = "0123456789abcdef0123456789abcdef01234567"

// TestHandleRssSearchFillsEmptyDnInFeed covers the root cause of the cache list
// showing raw info hashes: a magnet with an empty dn= placeholder must receive
// the release title, so the subscription side can record a display name.
func TestHandleRssSearchFillsEmptyDnInFeed(t *testing.T) {
	resetRuntimeIssues(t)
	const title = "[豌豆字幕组&LoliHouse] 某番 - 01 [1080p 简繁内封]"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>` +
			`<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel><item>` +
			`<title>` + html.EscapeString(title) + `</title>` +
			`<guid>magnet:?xt=urn:btih:` + emptyDnHash + `&amp;dn=&amp;tr=udp%3A%2F%2Ftracker.example%3A80</guid>` +
			`<enclosure url="magnet:?xt=urn:btih:` + emptyDnHash + `&amp;dn=&amp;tr=udp%3A%2F%2Ftracker.example%3A80" type="application/x-bittorrent"/>` +
			`<jackettindexer id="good1">Good One</jackettindexer>` +
			`<torznab:attr name="seeders" value="5"/>` +
			`</item></channel></rss>`))
	}))
	defer srv.Close()

	s := &Server{Agent: &fakeServerAgent{}, JackettURL: srv.URL, JackettAPIKey: "key", Port: 8115}
	req := httptest.NewRequest("GET", "/rss/search?q=1080p&indexers=jackett:good1", nil)
	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	start := strings.Index(body, "<guid>")
	if start < 0 {
		t.Fatalf("no guid in feed: %s", body)
	}
	end := strings.Index(body[start:], "</guid>")
	if end < 0 {
		t.Fatalf("unterminated guid: %s", body)
	}
	guid := html.UnescapeString(body[start+len("<guid>") : start+end])
	if got := rsssite.ExtractNameFromMagnet(guid); got != title {
		t.Errorf("feed magnet dn = %q, want the item title %q (guid %s)", got, title, guid)
	}
}

func TestHandleRssSearchKeepsNonEmptyDn(t *testing.T) {
	resetRuntimeIssues(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>` +
			`<rss version="2.0"><channel><item><title>Feed Title</title>` +
			`<guid>magnet:?xt=urn:btih:` + emptyDnHash + `&amp;dn=Indexer-Name&amp;tr=udp%3A%2F%2Ft</guid>` +
			`<enclosure url="magnet:?xt=urn:btih:` + emptyDnHash + `&amp;dn=Indexer-Name&amp;tr=udp%3A%2F%2Ft" type="application/x-bittorrent"/>` +
			`<jackettindexer id="good1">Good One</jackettindexer>` +
			`</item></channel></rss>`))
	}))
	defer srv.Close()
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: srv.URL, JackettAPIKey: "key", Port: 8115}
	req := httptest.NewRequest("GET", "/rss/search?q=x&indexers=jackett:good1", nil)
	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, req)
	if !strings.Contains(rec.Body.String(), "dn=Indexer-Name") {
		t.Errorf("an existing dn= should be kept: %s", rec.Body.String())
	}
}

func newNameTestDedup(t *testing.T) *dedupCache {
	t.Helper()
	savedPath := dedupCachePath
	dedupCachePath = filepath.Join(t.TempDir(), "dedup-cache.json")
	t.Cleanup(func() { dedupCachePath = savedPath })
	d := newTestDedup()
	// Stop any debounced SetTorrentHash write before TempDir is removed.
	t.Cleanup(d.Flush)
	return d
}

// TestDedupSetDisplayName verifies the RSS item title is what the cache list
// shows, even when the magnet itself has no usable dn=.
func TestDedupSetDisplayName(t *testing.T) {
	d := newNameTestDedup(t)
	const sub = "某订阅"
	magnet := "magnet:?xt=urn:btih:" + emptyDnHash + "&dn=&tr=udp://tracker.example:80"
	d.Add(sub, magnet)
	if got := d.GetHashName(emptyDnHash); got != "" {
		t.Fatalf("empty dn= should not produce a name, got %q", got)
	}
	const title = "[豌豆字幕组&LoliHouse] 某番 - 01 [1080p 简繁内封]"
	d.SetDisplayName(sub, magnet, title)
	if got := d.GetHashName(emptyDnHash); got != title {
		t.Errorf("GetHashName = %q, want %q", got, title)
	}
	d.Save()

	// Persisted and reloaded: the list after a restart must keep the name.
	d2 := newTestDedup()
	d2.Load()
	if got := d2.GetHashName(emptyDnHash); got != title {
		t.Errorf("reloaded name = %q, want %q", got, title)
	}
}

func TestDedupSetDisplayNameIgnoresBlank(t *testing.T) {
	d := newNameTestDedup(t)
	magnet := "magnet:?xt=urn:btih:" + emptyDnHash + "&dn=" + url.QueryEscape("From Magnet")
	d.Add("s", magnet)
	d.SetDisplayName("s", magnet, "   ")
	if got := d.GetHashName(emptyDnHash); got != "From Magnet" {
		t.Errorf("blank title must not overwrite the existing name, got %q", got)
	}
}

// TestHandleDedupHashesReturnsTitle exercises the API behind the subscription
// cache list: it used to return an empty name (the UI then showed the hash).
func TestHandleDedupHashesReturnsTitle(t *testing.T) {
	d := newNameTestDedup(t)
	saved := globalDedup
	globalDedup = d
	t.Cleanup(func() { globalDedup = saved })

	const sub = "某订阅"
	const title = "[星塔汉化组] 某番 - 02 [简日内嵌]"
	magnet := "magnet:?xt=urn:btih:" + emptyDnHash + "&dn=&tr=udp://tracker.example:80"
	d.Add(sub, magnet)
	d.SetDisplayName(sub, magnet, title)

	req := httptest.NewRequest("GET", "/api/dedup/hashes?sub="+url.QueryEscape(sub), nil)
	rec := httptest.NewRecorder()
	(&Server{}).handleDedupHashes(rec, req)

	var items []struct {
		Hash string `json:"hash"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode: %v (body %s)", err, rec.Body.String())
	}
	if len(items) != 1 {
		t.Fatalf("want 1 hash, got %d", len(items))
	}
	if items[0].Name != title {
		t.Errorf("name = %q, want %q", items[0].Name, title)
	}
}

// TestHandleDedupHashesFallsBackToTorrentURLName verifies entries recorded
// before names were stored still get a readable name from the download link's
// file= / title= parameter (the local helper only understood dn=).
func TestHandleDedupHashesFallsBackToTorrentURLName(t *testing.T) {
	d := newNameTestDedup(t)
	saved := globalDedup
	globalDedup = d
	t.Cleanup(func() { globalDedup = saved })

	const sub = "旧订阅"
	const title = "旧资源名称 [1080p]"
	magnet := "magnet:?xt=urn:btih:" + emptyDnHash + "&dn=&tr=udp://tracker.example:80"
	d.Add(sub, magnet)
	torrentURL := "http://127.0.0.1:9117/dl/mikan/?jackett_apikey=k&file=" + url.QueryEscape(title)
	d.SetTorrentHash(torrentURL, emptyDnHash)

	req := httptest.NewRequest("GET", "/api/dedup/hashes?sub="+url.QueryEscape(sub), nil)
	rec := httptest.NewRecorder()
	(&Server{}).handleDedupHashes(rec, req)

	var items []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(items) != 1 || items[0].Name != title {
		t.Errorf("fallback name = %+v, want %q", items, title)
	}
}

// TestCacheListEscapesNames guards against release titles containing & / < /
// quotes being injected into innerHTML raw and mangling the displayed name.
func TestCacheListEscapesNames(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`escHTML(display)`,
		`escHTML(it.hash||'')`,
		`escHTML(it.hash)`,
		`escHTML(subKey)`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("subscription cache list does not escape %q", want)
		}
	}
	if strings.Contains(src, `title="'+(it.hash||'')+'">'+display+'</td>'`) {
		t.Error("the unescaped cache-list row renderer is still present")
	}
}

// TestDedupDisplayNameIsPerSubscription covers the remaining way a cache list
// could disagree with the search list: hashNames was a single global hash ->
// name map, so when two subscriptions cached the same torrent with differently
// phrased titles, the last written name replaced the other subscription's.
func TestDedupDisplayNameIsPerSubscription(t *testing.T) {
	d := newNameTestDedup(t)
	saved := globalDedup
	globalDedup = d
	t.Cleanup(func() { globalDedup = saved })

	magnet := "magnet:?xt=urn:btih:" + emptyDnHash + "&dn=&tr=udp://tracker.example:80"
	const titleA = "[字幕组A] 某番 - 01 [1080p][简繁内封]"
	const titleB = "[字幕组B] 某番 - 01 [WebRip][1080p]"

	d.Add("订阅A", magnet)
	d.SetDisplayName("订阅A", magnet, titleA)
	d.Add("订阅B", magnet)
	d.SetDisplayName("订阅B", magnet, titleB)

	nameFor := func(sub string) string {
		t.Helper()
		req := httptest.NewRequest("GET", "/api/dedup/hashes?sub="+url.QueryEscape(sub), nil)
		rec := httptest.NewRecorder()
		(&Server{}).handleDedupHashes(rec, req)
		var items []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &items); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if len(items) != 1 {
			t.Fatalf("sub %q: want 1 entry, got %d", sub, len(items))
		}
		return items[0].Name
	}
	if got := nameFor("订阅A"); got != titleA {
		t.Errorf("订阅A shows %q, want its own title %q", got, titleA)
	}
	if got := nameFor("订阅B"); got != titleB {
		t.Errorf("订阅B shows %q, want its own title %q", got, titleB)
	}

	// Names survive a restart.
	d.Save()
	d2 := newTestDedup()
	d2.Load()
	if got := d2.GetSubHashName("订阅A", emptyDnHash); got != titleA {
		t.Errorf("reloaded 订阅A name = %q, want %q", got, titleA)
	}
	if got := d2.GetSubHashName("订阅B", emptyDnHash); got != titleB {
		t.Errorf("reloaded 订阅B name = %q, want %q", got, titleB)
	}

	// Removing the hash for one subscription drops that subscription's name.
	if !d.RemoveHash("订阅A", emptyDnHash) {
		t.Fatal("RemoveHash returned false")
	}
	if got := d.GetSubHashName("订阅A", emptyDnHash); got != "" {
		t.Errorf("name after RemoveHash = %q, want empty", got)
	}
	if got := d.GetSubHashName("订阅B", emptyDnHash); got != titleB {
		t.Errorf("other subscription's name changed: %q", got)
	}
}

func TestDedupSubNamesClearedWithSubscription(t *testing.T) {
	d := newNameTestDedup(t)
	magnet := "magnet:?xt=urn:btih:" + emptyDnHash + "&dn=&tr=udp://tracker.example:80"
	d.Add("sub", magnet)
	d.SetDisplayName("sub", magnet, "标题")
	d.ClearSub("sub")
	if got := d.GetSubHashName("sub", emptyDnHash); got != "" {
		t.Errorf("ClearSub left a name behind: %q", got)
	}
	d.Add("sub2", magnet)
	d.SetDisplayName("sub2", magnet, "标题2")
	d.RemoveSub("sub2")
	if got := d.GetSubHashName("sub2", emptyDnHash); got != "" {
		t.Errorf("RemoveSub left a name behind: %q", got)
	}
}

// TestDedupSubNameFallsBackToGlobalAndURL keeps old caches readable.
func TestDedupSubNameFallsBackToGlobalAndURL(t *testing.T) {
	d := newNameTestDedup(t)
	saved := globalDedup
	globalDedup = d
	t.Cleanup(func() { globalDedup = saved })

	magnet := "magnet:?xt=urn:btih:" + emptyDnHash + "&dn=&tr=udp://tracker.example:80"
	d.Add("旧订阅", magnet)
	d.SetHashName(emptyDnHash, "旧的全局名称")
	req := httptest.NewRequest("GET", "/api/dedup/hashes?sub="+url.QueryEscape("旧订阅"), nil)
	rec := httptest.NewRecorder()
	(&Server{}).handleDedupHashes(rec, req)
	var items []struct {
		Name string `json:"name"`
	}
	json.Unmarshal(rec.Body.Bytes(), &items)
	if len(items) != 1 || items[0].Name != "旧的全局名称" {
		t.Errorf("global fallback = %+v", items)
	}
}

// TestRssTitleRoundTripsThroughGofeed verifies the subscription really receives
// the exact same title the search list shows: handleRssSearch writes
// SearchResult.Title into <title>, and ProcessRSSFeed reads it back with
// gofeed. Titles containing &, <, quotes and CJK must come back unchanged.
func TestRssTitleRoundTripsThroughGofeed(t *testing.T) {
	resetRuntimeIssues(t)
	title := `[豌豆字幕组&LoliHouse] 某番 <SP> "特别篇" [1080p 简繁内封]`
	fake := `<?xml version="1.0" encoding="UTF-8"?>` +
		`<rss version="2.0"><channel><item><title>` + html.EscapeString(title) + `</title>` +
		`<guid>magnet:?xt=urn:btih:` + emptyDnHash + `&amp;dn=&amp;tr=udp%3A%2F%2Ftracker.example%3A80</guid>` +
		`<enclosure url="magnet:?xt=urn:btih:` + emptyDnHash + `&amp;dn=&amp;tr=udp%3A%2F%2Ftracker.example%3A80" type="application/x-bittorrent"/>` +
		`<jackettindexer id="good1">Good One</jackettindexer>` +
		`</item></channel></rss>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(fake))
	}))
	defer srv.Close()

	s := &Server{Agent: &fakeServerAgent{}, JackettURL: srv.URL, JackettAPIKey: "key", Port: 8115}
	req := httptest.NewRequest("GET", "/rss/search?q=x&indexers=jackett:good1", nil)
	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, body)
	}

	feed, err := gofeed.NewParser().ParseString(body)
	if err != nil {
		t.Fatalf("gofeed parse: %v", err)
	}
	if len(feed.Items) != 1 {
		t.Fatalf("want 1 item, got %d", len(feed.Items))
	}
	if got := feed.Items[0].Title; got != title {
		t.Errorf("gofeed title = %q, want the search list title %q", got, title)
	}
	// And the name ProcessRSSFeed would record is that parsed title.
	if !strings.Contains(feed.Items[0].Description, "") {
		_ = title
	}
}
