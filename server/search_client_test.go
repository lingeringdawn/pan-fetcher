package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lingeringdawn/pan-fetcher/indexer"
)

func TestNormalizeSearchSort(t *testing.T) {
	cases := []struct {
		field, dir         string
		wantField, wantDir string
	}{
		{"", "", "", ""},
		{"seeds", "", "seeds", "desc"},
		{"SIZE", "ASC", "size", "asc"},
		{"date", "weird", "date", "desc"},
		{"name", "desc", "name", "desc"},
		{"indexer", "asc", "indexer", "asc"},
		{"bogus", "asc", "", ""},
		{"", "asc", "", ""},
	}
	for _, c := range cases {
		f, d := normalizeSearchSort(c.field, c.dir)
		if f != c.wantField || d != c.wantDir {
			t.Errorf("normalizeSearchSort(%q,%q) = (%q,%q), want (%q,%q)",
				c.field, c.dir, f, d, c.wantField, c.wantDir)
		}
	}
}

func TestSearchItemsCarrySortableNumbers(t *testing.T) {
	t0 := time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)
	rs := []indexer.SearchResult{
		{Title: "Beta", MagnetURL: "magnet:?xt=urn:btih:aaaa", PageURL: "https://x/b", Size: 300, SizeFmt: "300 B", Seeders: 5, PublishDate: t0, IndexerName: "Nyaa", Group: "G1"},
		{Title: "Gamma", Size: 200, Seeders: 50, PublishDate: t0.Add(time.Hour), IndexerName: "Mikan"},
	}
	items := searchItems(rs)
	if len(items) != 2 {
		t.Fatalf("got %d items", len(items))
	}
	a := items[0]
	if a.Title != "Beta" || a.MagnetURL != "magnet:?xt=urn:btih:aaaa" || a.PageURL != "https://x/b" {
		t.Errorf("text fields lost: %+v", a)
	}
	if a.SizeBytes != 300 || a.Seeders != 5 || a.Indexer != "Nyaa" || a.Group != "G1" {
		t.Errorf("sortable fields lost: %+v", a)
	}
	if a.Size != "300 B" || a.DateTs != t0.Unix() || a.Date != "2026-01-02 03:04" {
		t.Errorf("display fields wrong: %+v", a)
	}
	// A bare result still gets a formatted size/date for display.
	b := items[1]
	if b.Size == "" || b.Date == "" || b.SizeBytes != 200 {
		t.Errorf("fallback formatting missing: %+v", b)
	}
}

func TestBuildSearchPayloadJSONEscapesScriptEnd(t *testing.T) {
	p := searchPayload{
		Query: "q", Keyword: "kw", Sort: "size", SortDir: "desc", PageSize: 50,
		Indexers: []string{"jackett:good1"},
		AllTags:  []string{"t"},
		Results:  []searchItem{{Title: "bad </script><b>&\"", Seeders: 1}},
	}
	encoded := string(buildSearchPayloadJSON(p))
	if strings.Contains(encoded, "</script") {
		t.Fatalf("payload would close its script element: %s", encoded)
	}
	var got searchPayload
	if err := json.Unmarshal([]byte(encoded), &got); err != nil {
		t.Fatalf("payload is not valid JSON after escaping: %v", err)
	}
	if len(got.Results) != 1 || got.Results[0].Title != "bad </script><b>&\"" {
		t.Errorf("title changed by escaping: %q", got.Results[0].Title)
	}
	if got.Sort != "size" || got.SortDir != "desc" || got.PageSize != 50 || got.Keyword != "kw" {
		t.Errorf("metadata lost: %+v", got)
	}
}

func TestSearchPageUsesClientSideCache(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`<script type="application/json" id="search-payload">{{.SearchPayloadJSON}}</script>`,
		`function keywordMatchesTitle(`,
		`function sortSearchItems(`,
		`function applySearchState(`,
		`function saveSearchState(`,
		`function loadSearchState(`,
		`function initSearchClient(`,
		`var SEARCH_STATE_KEY='pan-fetcher-search-v2';`,
		`document.addEventListener('DOMContentLoaded',initSearchClient)`,
		`// goToPage paginates the browser-side result set; no request needed.`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("search page is missing client-cache wiring %q", want)
		}
	}
	// No per-interaction request may remain: sorting/paging/filtering are local.
	for _, gone := range []string{"/search/more", "/search/clear-cache", "fetch('/search/more'"} {
		if strings.Contains(src, gone) {
			t.Errorf("search page still references the removed server cache endpoint %q", gone)
		}
	}
}

func TestSearchPageHasNoSortDropdown(t *testing.T) {
	src := readSource(t, templateSourceFile)
	if strings.Contains(src, `name="sort"`) && strings.Contains(src, "<select name=\"sort\"") {
		t.Error("the sort select should have been removed from the search form")
	}
	for _, want := range []string{
		`id="search-sort"`, `id="search-sortdir"`,
		`data-sort="name"`, `data-sort="size"`, `data-sort="seeds"`, `data-sort="date"`, `data-sort="indexer"`,
		`onclick="clickSortHeader('size')"`, `onclick="clickSortHeader('seeds')"`, `onclick="clickSortHeader('date')"`,
		`function nextSortState(`, `function clickSortHeader(`, `function applySearchSort(`, `function updateSortArrows(`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("search page is missing sortable-header markup %q", want)
		}
	}
	if strings.Contains(src, "<th>↑</th>") {
		t.Error("the old seeders header arrow is still present")
	}
}

func TestSortI18nBothLanguagesPresent(t *testing.T) {
	for _, k := range []string{"col_seeds", "sort_cycle_hint"} {
		for _, lang := range []string{"zh", "en"} {
			if tr(lang, k) == "" {
				t.Errorf("missing i18n %q for %s", k, lang)
			}
		}
	}
}

// TestSearchPageRendersOnGET makes sure the template no longer depends on
// server-side search fields that were removed (SearchResults, AllTagsJSON, …).
func TestSearchPageRendersOnGET(t *testing.T) {
	_, _, mux := newTestServer()
	req := httptest.NewRequest(http.MethodGet, "/search", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /search status = %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `id="search-results"`) {
		t.Error("search page lost its result table")
	}
	if !strings.Contains(body, `id="search-payload"`) {
		t.Error("search page lost its payload element")
	}
}

// payloadFromHTML extracts the JSON document embedded in the search page.
func payloadFromHTML(t *testing.T, body string) searchPayload {
	t.Helper()
	const open = `<script type="application/json" id="search-payload">`
	i := strings.Index(body, open)
	if i < 0 {
		t.Fatal("search-payload element not found")
	}
	rest := body[i+len(open):]
	j := strings.Index(rest, "</script>")
	if j < 0 {
		t.Fatal("unterminated search-payload element")
	}
	var p searchPayload
	if err := json.Unmarshal([]byte(strings.TrimSpace(rest[:j])), &p); err != nil {
		t.Fatalf("search payload is not valid JSON: %v", err)
	}
	return p
}

// TestHandleSearchEmbedsFullPayload covers the new contract: a POST search
// returns every result inside the page for the browser-side cache, together
// with the presentation state (sort, keyword, tags, groups).
func TestHandleSearchEmbedsFullPayload(t *testing.T) {
	resetRuntimeIssues(t)
	h := newFakeJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: h.srv.URL, JackettAPIKey: "key", Port: 8115, startTime: time.Now()}

	form := "q=item&indexer=jackett%3Agood1&sort=size&sortdir=asc&keyword=foo"
	req := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.handleSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /search status = %d: %s", rec.Code, rec.Body.String())
	}
	p := payloadFromHTML(t, rec.Body.String())
	if p.Query != "item" {
		t.Errorf("payload query = %q", p.Query)
	}
	if p.Sort != "size" || p.SortDir != "asc" {
		t.Errorf("payload sort = (%q,%q), want (size,asc)", p.Sort, p.SortDir)
	}
	if p.Keyword != "foo" {
		t.Errorf("payload keyword = %q, want foo", p.Keyword)
	}
	if len(p.Results) == 0 {
		t.Fatal("payload carries no results")
	}
	if p.Results[0].Title != "[good1] item" {
		t.Errorf("payload title = %q", p.Results[0].Title)
	}
	if len(p.AllTags) == 0 {
		t.Errorf("payload tag list is empty (AllTags=%v)", p.AllTags)
	}
	if len(p.Indexers) != 1 || p.Indexers[0] != "jackett:good1" {
		t.Errorf("payload indexers = %v", p.Indexers)
	}
	if p.PageSize <= 0 {
		t.Errorf("payload page_size = %d", p.PageSize)
	}
}

// TestChipBarRecomputesTagsAfterFilter verifies the filter chip bar is rebuilt
// from the filtered result set (categories/counts change after 搜索), mirroring
// what the old server-side cache returned as all_tags/all_groups.
func TestChipBarRecomputesTagsAfterFilter(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		"function collectSearchTags(",
		"function collectSearchGroups(",
		"function searchGroupIsValid(",
		"function utf8Len(",
		"window._currentAllTags=collectSearchTags(searchView);",
		"window._currentAllGroups=collectSearchGroups(searchView);",
		"searchAllTags=Array.isArray(p.all_tags)?p.all_tags:[];",
		"searchAllGroups=Array.isArray(p.all_groups)?p.all_groups:[];",
		"allTags:searchAllTags,allGroups:searchAllGroups",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("filter chip bar refresh missing %q", want)
		}
	}
	// The old snapshot code stored only the filtered tag list, which would
	// make clearing the keyword unable to restore the full chip bar.
	if strings.Contains(src, "allTags:window._currentAllTags||[]") {
		t.Error("snapshot still stores the filtered tag list instead of the full universe")
	}
}

// rssTwoItemJackett serves two items: one whose title contains "slime" and one
// that does not, so the title filter's effect is observable.
func rssTwoItemJackett(t *testing.T) *httptest.Server {
	t.Helper()
	item := func(hash, title string) string {
		return "<item><title>" + title + "</title>" +
			"<guid>magnet:?xt=urn:btih:" + hash + "&amp;dn=&amp;tr=udp%3A%2F%2Ft.example%3A80</guid>" +
			"<enclosure url=\"magnet:?xt=urn:btih:" + hash + "&amp;dn=&amp;tr=udp%3A%2F%2Ft.example%3A80\" type=\"application/x-bittorrent\"/>" +
			"<jackettindexer id=\"good1\">Good One</jackettindexer></item>"
	}
	hashA := "1111111111111111111111111111111111111111"
	hashB := "2222222222222222222222222222222222222222"
	body := `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>` +
		item(hashA, "[Good] slime alpha [1080p]") + item(hashB, "[Good] unrelated beta [1080p]") + `</channel></rss>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRssSearchAppliesSearchTitleFilter(t *testing.T) {
	resetRuntimeIssues(t)
	srv := rssTwoItemJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: srv.URL, JackettAPIKey: "key", Port: 8115}

	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, httptest.NewRequest("GET", "/rss/search?q=slime&indexers=jackett:good1", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, "slime alpha") {
		t.Error("title matching the query was dropped from the RSS feed")
	}
	if strings.Contains(body, "unrelated beta") {
		t.Error("RSS feed still returns results the search list filters out (title filter missing)")
	}

	// The keyword chip filter is applied on top of the title filter, same as the
	// web search view.
	rec2 := httptest.NewRecorder()
	s.handleRssSearch(rec2, httptest.NewRequest("GET", "/rss/search?q=slime&indexers=jackett:good1&keyword=language:alpha", nil))
	body2 := rec2.Body.String()
	if strings.Contains(body2, "unrelated beta") {
		t.Error("keyword filter let a title-filtered result through")
	}
}

func TestRssSearchRespectsTitleFilterSettingOff(t *testing.T) {
	resetRuntimeIssues(t)
	saved := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = saved })
	if err := os.WriteFile(filepath.Join(dataDir, "web-settings.json"), []byte(`{"filter_search_title":false}`), 0644); err != nil {
		t.Fatal(err)
	}
	srv := rssTwoItemJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: srv.URL, JackettAPIKey: "key", Port: 8115}

	rec := httptest.NewRecorder()
	s.handleRssSearch(rec, httptest.NewRequest("GET", "/rss/search?q=slime&indexers=jackett:good1", nil))
	body := rec.Body.String()
	if !strings.Contains(body, "unrelated beta") {
		t.Error("with filter_search_title off the RSS feed must return all results, like the search list")
	}
}

// TestRssSearchAndSearchPayloadAgree runs the same query through both paths
// against the same fake Jackett and asserts the result titles are identical
// after the title filter.
func TestRssSearchAndSearchPayloadAgree(t *testing.T) {
	resetRuntimeIssues(t)
	srv := rssTwoItemJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: srv.URL, JackettAPIKey: "key", Port: 8115, startTime: time.Now()}

	form := "q=slime&indexer=jackett%3Agood1"
	req := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(form))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.handleSearch(rec, req)
	p := payloadFromHTML(t, rec.Body.String())
	webTitles := []string{}
	for _, r := range p.Results {
		webTitles = append(webTitles, r.Title)
	}

	rrec := httptest.NewRecorder()
	s.handleRssSearch(rrec, httptest.NewRequest("GET", "/rss/search?q=slime&indexers=jackett:good1", nil))
	body := rrec.Body.String()
	rssCount := strings.Count(body, "<item>")
	if rssCount != len(webTitles) {
		t.Errorf("rss item count %d != web payload count %d (web=%v)", rssCount, len(webTitles), webTitles)
	}
	for _, title := range webTitles {
		if !strings.Contains(body, title) {
			t.Errorf("web result %q missing from RSS feed", title)
		}
	}
}
