package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
