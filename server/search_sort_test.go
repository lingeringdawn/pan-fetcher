package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// snapshotSearchGlobals saves and restores the package-level search cache so
// tests that drive handleSearchMore cannot leak state into other tests.
func snapshotSearchGlobals(t *testing.T) {
	t.Helper()
	searchCacheMu.Lock()
	cache, full, original := searchCache, searchCacheFull, searchCacheOriginal
	ctx := searchCtx
	kw := filterKeyword
	searchCacheMu.Unlock()
	savedFile := searchCacheFile
	// handleSearchMore now persists sort/keyword changes; keep them out of the
	// repository working directory.
	searchCacheFile = filepath.Join(t.TempDir(), "search-cache.json")
	t.Cleanup(func() {
		searchCacheMu.Lock()
		searchCache, searchCacheFull, searchCacheOriginal = cache, full, original
		searchCtx = ctx
		filterKeyword = kw
		searchCacheMu.Unlock()
		searchCacheFile = savedFile
	})
}

func sortTestFixture() []indexer.SearchResult {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return []indexer.SearchResult{
		{Title: "Beta", IndexerName: "Nyaa", Size: 300, Seeders: 5, PublishDate: t0.Add(2 * time.Hour)},
		{Title: "alpha", IndexerName: "Mikan", Size: 100, Seeders: 50, PublishDate: t0},
		{Title: "Gamma", IndexerName: "Nyaa", Size: 200, Seeders: 5, PublishDate: t0.Add(time.Hour)},
	}
}

func moreTitles(t *testing.T, field, dir string) []string {
	t.Helper()
	form := url.Values{}
	form.Set("offset", "0")
	form.Set("sort", field)
	form.Set("sortdir", dir)
	req := httptest.NewRequest(http.MethodPost, "/search/more", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	(&Server{}).handleSearchMore(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("handleSearchMore status %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		Results []struct {
			Title string `json:"title"`
		} `json:"results"`
		Total int `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	out := make([]string, len(resp.Results))
	for i, r := range resp.Results {
		out[i] = r.Title
	}
	return out
}

// TestSearchMoreSortCycle walks the three states a header click cycles through:
// descending → ascending → no sort (the original merge order).
func TestSearchMoreSortCycle(t *testing.T) {
	snapshotSearchGlobals(t)

	orig := sortTestFixture()
	searchCacheMu.Lock()
	searchCacheOriginal = append([]indexer.SearchResult(nil), orig...)
	searchCacheFull = append([]indexer.SearchResult(nil), orig...)
	searchCache = searchCacheFull
	filterKeyword = ""
	searchCtx = searchContext{Query: "q", Sort: "", SortDir: "", PageSize: 50}
	searchCacheMu.Unlock()

	steps := []struct {
		field, dir string
		want       []string
	}{
		{"size", "desc", []string{"Beta", "Gamma", "alpha"}},
		{"size", "asc", []string{"alpha", "Gamma", "Beta"}},
		{"", "", []string{"Beta", "alpha", "Gamma"}}, // 取消排序 restores merge order
		{"seeds", "desc", []string{"alpha", "Beta", "Gamma"}},
		{"name", "asc", []string{"alpha", "Beta", "Gamma"}},
		{"indexer", "desc", []string{"Beta", "Gamma", "alpha"}},
		{"", "", []string{"Beta", "alpha", "Gamma"}},
	}
	for i, s := range steps {
		got := moreTitles(t, s.field, s.dir)
		if strings.Join(got, ",") != strings.Join(s.want, ",") {
			t.Errorf("step %d sort=(%q,%q): got %v, want %v", i, s.field, s.dir, got, s.want)
		}
		searchCacheMu.Lock()
		gs, gd := searchCtx.Sort, searchCtx.SortDir
		searchCacheMu.Unlock()
		if gs != s.field || gd != s.dir {
			t.Errorf("step %d: searchCtx.Sort=%q SortDir=%q, want (%q,%q)", i, gs, gd, s.field, s.dir)
		}
	}
}

func TestSearchMoreSortKeepsKeywordFilter(t *testing.T) {
	snapshotSearchGlobals(t)

	orig := sortTestFixture()
	searchCacheMu.Lock()
	searchCacheOriginal = append([]indexer.SearchResult(nil), orig...)
	searchCacheFull = append([]indexer.SearchResult(nil), orig...)
	searchCache = applyKeywordFilter(searchCacheFull, "ma")
	filterKeyword = "ma"
	searchCtx = searchContext{Query: "q", Sort: "", SortDir: "", PageSize: 50}
	searchCacheMu.Unlock()
	_ = searchCache

	reply := func(keyword, field, dir string) []string {
		t.Helper()
		form := url.Values{}
		form.Set("keyword", keyword)
		form.Set("sort", field)
		form.Set("sortdir", dir)
		form.Set("offset", "0")
		req := httptest.NewRequest(http.MethodPost, "/search/more", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		(&Server{}).handleSearchMore(rec, req)
		var resp struct {
			Results []struct {
				Title string `json:"title"`
			} `json:"results"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode: %v", err)
		}
		out := make([]string, len(resp.Results))
		for i, r := range resp.Results {
			out[i] = r.Title
		}
		return out
	}

	// Only Gamma contains "ma". A sort change must not drop the keyword filter.
	if got := reply("ma", "size", "desc"); strings.Join(got, ",") != "Gamma" {
		t.Errorf("keyword=ma after sort=size desc: got %v, want [Gamma]", got)
	}
	// keyword "et" matches only Beta; sorting again still applies the filter.
	if got := reply("et", "size", "asc"); strings.Join(got, ",") != "Beta" {
		t.Errorf("keyword=et after sort=size asc: got %v, want [Beta]", got)
	}
	// 取消排序 with the keyword still active restores the original order of matches.
	if got := reply("et", "", ""); strings.Join(got, ",") != "Beta" {
		t.Errorf("keyword=et after cancel sort: got %v, want [Beta]", got)
	}
	if got := reply("", "", ""); strings.Join(got, ",") != "Beta,alpha,Gamma" {
		t.Errorf("clearing keyword should show all three in merge order, got %v", got)
	}
}

// TestSearchCacheSortPersists verifies a reload rebuilds the sorted view from
// the saved merge order and that "取消排序" still has that order afterwards.
func TestSearchCacheSortPersists(t *testing.T) {
	snapshotSearchGlobals(t)

	savedFile := searchCacheFile
	searchCacheFile = filepath.Join(t.TempDir(), "search-cache.json")
	t.Cleanup(func() { searchCacheFile = savedFile })

	orig := sortTestFixture()
	searchCacheMu.Lock()
	searchCacheOriginal = append([]indexer.SearchResult(nil), orig...)
	searchCacheFull = append([]indexer.SearchResult(nil), orig...)
	searchCache = searchCacheFull
	filterKeyword = ""
	searchCtx = searchContext{Query: "q", Sort: "size", SortDir: "desc", PageSize: 50}
	indexer.SortResultsDir(searchCacheFull, "size", "desc")
	searchCacheMu.Unlock()

	saveSearchCache()

	// Simulate a fresh process: wipe the in-memory state, then load from disk.
	searchCacheMu.Lock()
	searchCache, searchCacheFull, searchCacheOriginal = nil, nil, nil
	searchCtx = searchContext{}
	filterKeyword = ""
	searchCacheMu.Unlock()

	ps := loadSearchCache()
	if ps == nil {
		t.Fatal("loadSearchCache returned nil")
	}
	if ps.Sort != "size" || ps.SortDir != "desc" {
		t.Fatalf("restored sort state = (%q,%q), want (size,desc)", ps.Sort, ps.SortDir)
	}
	searchCacheMu.Lock()
	got := make([]string, len(searchCache))
	for i, r := range searchCache {
		got[i] = r.Title
	}
	searchCacheMu.Unlock()
	if strings.Join(got, ",") != "Beta,Gamma,alpha" {
		t.Errorf("restored sorted view = %v, want size desc", got)
	}

	// Cancel: must come back to the original merge order even after reload.
	got = moreTitles(t, "", "")
	if strings.Join(got, ",") != "Beta,alpha,Gamma" {
		t.Errorf("cancel sort after reload = %v, want the original merge order", got)
	}
}

func TestSearchPageHeaderSortingMarkup(t *testing.T) {
	src := readSource(t, templateSourceFile)
	if strings.Contains(src, `name="sort"`) && strings.Contains(src, "<select name=\"sort\"") {
		t.Error("the sort dropdown should have been removed from the search form")
	}
	for _, want := range []string{
		`id="search-sort"`,
		`id="search-sortdir"`,
		`data-sort="name"`,
		`data-sort="size"`,
		`data-sort="seeds"`,
		`data-sort="date"`,
		`data-sort="indexer"`,
		`onclick="clickSortHeader('size')"`,
		`onclick="clickSortHeader('seeds')"`,
		`onclick="clickSortHeader('date')"`,
		`function nextSortState(`,
		`function clickSortHeader(`,
		`function applySearchSort(`,
		`function updateSortArrows(`,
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
