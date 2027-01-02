package media

import (
	"net/http"
	"net/url"
	"sync"
	"testing"
)

func TestMetadataLanguage(t *testing.T) {
	cases := map[string]string{
		"":     "zh-CN",
		"zh":   "zh-CN",
		"en":   "en-US",
		" EN ": "en-US",
		"fr":   "zh-CN",
	}
	for in, want := range cases {
		if got := MetadataLanguage(in); got != want {
			t.Errorf("MetadataLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTrendingGenresLang(t *testing.T) {
	zhMovies := TrendingGenres("movie")
	enMovies := TrendingGenresLang("en", "movie")
	if len(zhMovies) != len(enMovies) {
		t.Fatalf("movie genre count changed: zh=%d en=%d", len(zhMovies), len(enMovies))
	}
	for i := range zhMovies {
		if zhMovies[i].ID != enMovies[i].ID {
			t.Errorf("genre id at %d changed: zh=%d en=%d", i, zhMovies[i].ID, enMovies[i].ID)
		}
	}
	wantMovies := map[int]string{28: "Action", 16: "Animation", 27: "Horror", 878: "Science Fiction"}
	for id, name := range wantMovies {
		if !hasGenre(enMovies, id, name) {
			t.Errorf("English movie genres missing %d=%q", id, name)
		}
	}
	// The default helper keeps the historical Chinese labels.
	if !hasGenre(zhMovies, 28, "动作") {
		t.Error("TrendingGenres should keep its Chinese default labels")
	}

	zhTV := TrendingGenres("tv")
	enTV := TrendingGenresLang("en", "tv")
	if len(zhTV) != len(enTV) {
		t.Fatalf("TV genre count changed: zh=%d en=%d", len(zhTV), len(enTV))
	}
	wantTV := map[int]string{10759: "Action & Adventure", 10762: "Kids", 10765: "Sci-Fi & Fantasy"}
	for id, name := range wantTV {
		if !hasGenre(enTV, id, name) {
			t.Errorf("English TV genres missing %d=%q", id, name)
		}
	}
	if !hasGenre(zhTV, 10765, "科幻奇幻") {
		t.Error("TrendingGenres(tv) should keep its Chinese default labels")
	}
}

func TestTrendingLanguagesLang(t *testing.T) {
	zh := TrendingLanguages()
	en := TrendingLanguagesLang("en")
	if len(zh) != len(en) {
		t.Fatalf("language count changed: zh=%d en=%d", len(zh), len(en))
	}
	want := map[string]string{"ja": "Japanese", "zh": "Chinese", "en": "English", "ko": "Korean"}
	for i := range zh {
		if zh[i].Code != en[i].Code {
			t.Errorf("language code at %d changed: zh=%q en=%q", i, zh[i].Code, en[i].Code)
		}
		if want[en[i].Code] != en[i].Name {
			t.Errorf("English language %q name = %q, want %q", en[i].Code, en[i].Name, want[en[i].Code])
		}
	}
	if zh[0].Name != "日语" {
		t.Errorf("default language labels should stay Chinese, got %q", zh[0].Name)
	}
}

func TestDiscoverMetadataLanguage(t *testing.T) {
	var urls []*url.URL
	c := newTestClient(t, emptyResults, &urls)
	if _, err := c.Discover(DiscoverQuery{
		MediaType: "movie", Language: "ja", MetadataLanguage: "en",
	}); err != nil {
		t.Fatalf("Discover: %v", err)
	}
	q := urls[0].Query()
	if got := q.Get("language"); got != "en-US" {
		t.Errorf("metadata language = %q, want en-US", got)
	}
	// The original-language filter stays independent of the metadata language.
	if got := q.Get("with_original_language"); got != "ja" {
		t.Errorf("with_original_language = %q, want ja", got)
	}
}

// concurrentLanguageRecorder records the language parameter of parallel TMDB
// requests. SearchAllLang and TrendingPageLang issue two requests each.
func concurrentLanguageRecorder(t *testing.T) (*TMDBClient, func() []url.Values) {
	t.Helper()
	var mu sync.Mutex
	var queries []url.Values
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.Query())
		mu.Unlock()
		emptyResults(w, r)
	}, nil)
	return c, func() []url.Values {
		mu.Lock()
		defer mu.Unlock()
		return append([]url.Values(nil), queries...)
	}
}

func TestTMDBMethodsUseUILanguage(t *testing.T) {
	// Single-request detail lookup.
	var urls []*url.URL
	detailClient := newTestClient(t, emptyResults, &urls)
	if _, err := detailClient.GetDetailLang(123, "movie", "en"); err != nil {
		t.Fatalf("GetDetailLang: %v", err)
	}
	if got := urls[0].Query().Get("language"); got != "en-US" {
		t.Errorf("GetDetailLang language = %q, want en-US", got)
	}
	if _, err := detailClient.GetDetail(123, "movie"); err != nil {
		t.Fatalf("GetDetail: %v", err)
	}
	if got := urls[1].Query().Get("language"); got != "zh-CN" {
		t.Errorf("default GetDetail language = %q, want zh-CN", got)
	}

	// Two-request fan-outs: SearchAllLang and TrendingPageLang.
	cases := []struct {
		name string
		call func(*TMDBClient) error
	}{
		{"SearchAllLang", func(c *TMDBClient) error {
			_, _, err := c.SearchAllLang("dune", "en")
			return err
		}},
		{"TrendingPageLang", func(c *TMDBClient) error {
			_, _, err := c.TrendingPageLang(2, "en")
			return err
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, queries := concurrentLanguageRecorder(t)
			if err := tc.call(c); err != nil {
				t.Fatalf("%s: %v", tc.name, err)
			}
			got := queries()
			if len(got) != 2 {
				t.Fatalf("%s issued %d requests, want 2", tc.name, len(got))
			}
			for i, q := range got {
				if lang := q.Get("language"); lang != "en-US" {
					t.Errorf("request %d language = %q, want en-US", i, lang)
				}
			}
		})
	}
}
