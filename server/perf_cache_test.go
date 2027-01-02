package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lingeringdawn/pan-fetcher/indexer"
)

// withPerfTempDataDir points the runtime data directory at a fresh temp dir for
// the duration of one test.
func withPerfTempDataDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old := dataDir
	dataDir = dir
	t.Cleanup(func() { dataDir = old })
	return dir
}

// TestLoadWebSettingsCacheSeesExternalEdits pins the stat-validated cache
// introduced for loadWebSettings: repeated calls reuse the parsed struct, an
// external rewrite with a new mtime is picked up, and saveWebSettings keeps the
// cache in sync.
func TestLoadWebSettingsCacheSeesExternalEdits(t *testing.T) {
	dir := withPerfTempDataDir(t)
	path := filepath.Join(dir, "web-settings.json")
	if err := os.WriteFile(path, []byte(`{"page_size":30,"lang":"zh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	ws := s.loadWebSettings()
	if ws.PageSize != 30 || ws.Lang != "zh" || ws.SubsInterval != 60 {
		t.Fatalf("initial settings = %+v, want page_size=30 lang=zh subs_interval=60", ws)
	}
	// Cached read returns the same values without touching the file content.
	if got := s.loadWebSettings().PageSize; got != 30 {
		t.Fatalf("cached read page_size = %d, want 30", got)
	}

	// External edit: same path, different size/content and explicit new mtime.
	if err := os.WriteFile(path, []byte(`{"page_size":77,"lang":"en"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	newer := ws2Time()
	if err := os.Chtimes(path, newer, newer); err != nil {
		t.Fatal(err)
	}
	if got := s.loadWebSettings(); got.PageSize != 77 || got.Lang != "en" {
		t.Errorf("after external edit = %+v, want page_size=77 lang=en", got)
	}

	// saveWebSettings must make the written values visible immediately.
	ws = s.loadWebSettings()
	ws.PageSize = 88
	ws.Lang = "zh"
	s.saveWebSettings(ws)
	if got := s.loadWebSettings(); got.PageSize != 88 || got.Lang != "zh" {
		t.Errorf("after saveWebSettings = %+v, want page_size=88 lang=zh", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk webSettings
	if err := json.Unmarshal(data, &onDisk); err != nil {
		t.Fatalf("saved file is not valid JSON: %v", err)
	}
	if onDisk.PageSize != 88 {
		t.Errorf("on-disk page_size = %d, want 88", onDisk.PageSize)
	}

	// Missing file falls back to the documented defaults.
	empty := &Server{}
	old := dataDir
	dataDir = t.TempDir()
	defer func() { dataDir = old }()
	def := empty.loadWebSettings()
	if def.Lang != "zh" || def.SubsInterval != 60 || def.PageSize != 50 {
		t.Errorf("defaults = %+v, want zh/60/50", def)
	}
}

// serialGoroutineTest exercises the mutex guarding the settings cache so
// `go test -race` covers concurrent readers and writers.
func TestLoadWebSettingsConcurrentAccess(t *testing.T) {
	dir := withPerfTempDataDir(t)
	path := filepath.Join(dir, "web-settings.json")
	if err := os.WriteFile(path, []byte(`{"page_size":40}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Server{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if i%4 == 0 {
					ws := s.loadWebSettings()
					ws.PageSize = 40 + i
					s.saveWebSettings(ws)
				} else {
					_ = s.loadWebSettings()
				}
			}
		}(i)
	}
	wg.Wait()
	if ws := s.loadWebSettings(); ws.PageSize < 40 || ws.PageSize > 47 {
		t.Errorf("final page_size = %d, want one of the written values", ws.PageSize)
	}
}

// TestCollectSearchFacetsMatchesLegacyRules pins the tag/group facet rules
// (normalisation, noise filtering, case-insensitive de-duplication, order) so
// the single-pass refactor cannot drift from what the chip bar expects.
func TestCollectSearchFacetsMatchesLegacyRules(t *testing.T) {
	results := []indexer.SearchResult{
		{Title: "[豌豆字幕组][标题][1080P][简体][01-24(73-96)][01(01)][2024][BDRip][BDRip]"},
		{Title: "【DBD制作组】无标签"},
		{Title: "[VCB-Studio][繁体][简体]"},
		{Title: "[vc b] lowercase"},
	}
	tags, groups := collectSearchFacets(results)

	// Legacy tag noise filtering only drops the exact "01(01)"-shaped range
	// and bare years, so "01-24(73-96)" and lowercase "[vc b]" stay tags.
	// Group validation is stricter: "vc b" does not start with an uppercase
	// ASCII letter, so it is not accepted as a fansub group.
	wantTags := []string{"豌豆字幕组", "标题", "1080P", "简体", "01-24(73-96)", "BDRip", "DBD-Raws", "VCB-Studio", "繁体", "vc b"}
	if len(tags) != len(wantTags) {
		t.Fatalf("tags = %q, want %q", tags, wantTags)
	}
	for i := range wantTags {
		if tags[i] != wantTags[i] {
			t.Errorf("tags[%d] = %q, want %q (all: %q)", i, tags[i], wantTags[i], tags)
		}
	}
	wantGroups := []string{"豌豆字幕组", "DBD-Raws", "VCB-Studio"}
	if len(groups) != len(wantGroups) {
		t.Fatalf("groups = %q, want %q", groups, wantGroups)
	}
	for i := range wantGroups {
		if groups[i] != wantGroups[i] {
			t.Errorf("groups[%d] = %q, want %q (all: %q)", i, groups[i], wantGroups[i], groups)
		}
	}

	// The building-block functions must stay consistent with the combined pass.
	legacyTags := buildAllTagsList(results)
	legacyGroups := buildAllGroupsList(results)
	if len(legacyTags) != len(tags) || len(legacyGroups) != len(groups) {
		t.Errorf("wrappers disagree: tags %q vs %q, groups %q vs %q", legacyTags, tags, legacyGroups, groups)
	}

	// Empty input must still encode as [] (not null) for the embedded payload.
	if b, _ := json.Marshal(buildAllTagsList(nil)); string(b) != "[]" {
		t.Errorf("empty tags JSON = %s, want []", b)
	}
	if b, _ := json.Marshal(buildAllGroupsList(nil)); string(b) != "[]" {
		t.Errorf("empty groups JSON = %s, want []", b)
	}
	if b := buildAllTagsJSON(results); len(b) == 0 || string(b) != mustJSON(t, tags) {
		t.Errorf("buildAllTagsJSON = %s, want %s", b, mustJSON(t, tags))
	}
	if b := buildAllGroupsJSON(results); len(b) == 0 || string(b) != mustJSON(t, groups) {
		t.Errorf("buildAllGroupsJSON = %s, want %s", b, mustJSON(t, groups))
	}
}

func mustJSON(t *testing.T, v interface{}) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// regexFacets is the original regexp-based implementation, kept as a test
// oracle for the allocation-free bracket scanner.
func regexFacets(results []indexer.SearchResult) (tags, groups []string) {
	tags, groups = []string{}, []string{}
	seenTag := make(map[string]bool)
	seenGroup := make(map[string]bool)
	for i := range results {
		title := results[i].Title
		for _, m := range searchTagRe.FindAllStringSubmatch(title, -1) {
			tag := normalizeFacetTag(m[1])
			if tag == "" || len(tag) > 40 {
				continue
			}
			if searchEpRangeRe.MatchString(tag) || searchYearTagRe.MatchString(tag) {
				continue
			}
			lk := strings.ToLower(tag)
			if !seenTag[lk] {
				seenTag[lk] = true
				tags = append(tags, tag)
			}
		}
		if m := searchGroupRe.FindStringSubmatch(title); m != nil {
			g := normalizeFacetTag(m[1])
			lk := strings.ToLower(g)
			if !seenGroup[lk] && isValidGroup(g) {
				seenGroup[lk] = true
				groups = append(groups, g)
			}
		}
	}
	return tags, groups
}

func TestCollectSearchFacetsMatchesRegexReference(t *testing.T) {
	forty := strings.Repeat("a", 40)
	titles := []string{
		"", "plain title", "[tag]", "【标签】", "[]", "【】", "[ ]",
		"[a][b][c]", "prefix [tag] suffix", "【prefix [tag] suffix】",
		"[outer[inner]]", "[a[b]c]", "[[nested]]", "[abc】", "【abc]",
		"[unclosed", "[a]b]c", "[" + forty + "]", "[" + forty + "a]",
		"[" + strings.Repeat("界", 40) + "]", "[" + strings.Repeat("界", 13) + "]",
		"[" + strings.Repeat("界", 14) + "]", "[vc b] lowercase",
		"[VCB-Studio][繁体][简体]", "[DBD制作组]", "【DBD制作组】",
		"[01(01)][2024][1080P]", "\ufeff[tag]", "[a😀b]", "[a\nb]",
		"[a]b【c】d[e]",
	}
	for _, title := range titles {
		results := []indexer.SearchResult{{Title: title}}
		wantTags, wantGroups := regexFacets(results)
		gotTags, gotGroups := collectSearchFacets(results)
		if !reflect.DeepEqual(gotTags, wantTags) || !reflect.DeepEqual(gotGroups, wantGroups) {
			t.Errorf("title %q:\n tags = %q, want %q\n groups = %q, want %q",
				title, gotTags, wantTags, gotGroups, wantGroups)
		}
	}
}

// TestApplyKeywordFilterPrecomputedTerms pins the semantics after hoisting the
// lower-casing out of the per-result loop.
func TestApplyKeywordFilterPrecomputedTerms(t *testing.T) {
	results := []indexer.SearchResult{
		{Title: "[Group] Show 1080p 简体"},
		{Title: "[GROUP] Show 1080p 繁体"},
		{Title: "[Other] Show 简体"},
	}
	got := applyKeywordFilter(results, `group:Group language:简体|繁体`)
	if len(got) != 2 {
		t.Fatalf("got %d results, want 2: %+v", len(got), got)
	}
	if got[0].Title != results[0].Title || got[1].Title != results[1].Title {
		t.Errorf("unexpected survivors: %q, %q", got[0].Title, got[1].Title)
	}
	if out := applyKeywordFilter(results, `简体`); len(out) != 2 {
		t.Errorf("plain keyword matched %d, want 2", len(out))
	}
	if out := applyKeywordFilter(results, ""); len(out) != len(results) {
		t.Errorf("empty keyword dropped results: %d", len(out))
	}
}

// TestHandleSearchFacetsEmbeddedInPayload guards the handleSearch wiring: the
// embedded JSON payload still carries the tag/group facets computed from the
// complete result set.
func TestHandleSearchFacetsEmbeddedInPayload(t *testing.T) {
	old := dataDir
	dataDir = t.TempDir()
	t.Cleanup(func() { dataDir = old })
	h := newFakeJackett(t)
	s := &Server{Agent: &fakeServerAgent{}, JackettURL: h.srv.URL, JackettAPIKey: "key", Port: 8115}

	form := url.Values{"q": {"item"}, "indexer": {"jackett:good1"}}
	req := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s.handleSearch(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"all_tags"`) || !strings.Contains(body, `good1`) {
		t.Errorf("search payload is missing facets computed from the result set")
	}
}

func ws2Time() time.Time { return time.Now().Add(2 * time.Second) }
