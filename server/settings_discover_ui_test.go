package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSettingsFloatingSaveButtonAndSystemLayout(t *testing.T) {
	src := readSource(t, templateSourceFile)

	// Markup: the form owns an id, the old footer save button is gone, and the
	// floating button is a submit control carrying the save icon.
	for _, want := range []string{
		`<form action="/settings" method="post" id="settings-form">`,
		`id="settings-save-fab" class="settings-save-fab" form="settings-form"`,
		`title="{{index .T "save"}}" aria-label="{{index .T "save"}}" aria-hidden="true">{{ico "save"}}`,
		`class="settings-system-grid"`,
		`class="settings-field settings-field-proxy"`,
		`class="settings-field settings-field-password"`,
		`class="settings-field settings-field-timezone"`,
		`class="settings-system-actions"`,
		`class="settings-system-actions"`,
		`class="settings-footer"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("settings template missing %q", want)
		}
	}
	oldSave := `<button type="submit" style="margin-top:0;">{{index .T "save"}}</button>`
	if strings.Contains(src, oldSave) {
		t.Error("old bottom save button should be replaced by the floating icon button")
	}
	// The button must not live inside the settings form/card: the card's
	// backdrop-filter creates a containing block for fixed descendants, which
	// made the button scroll away with the card instead of sticking to the
	// viewport. It associates with the form through the form attribute instead.
	formStart := strings.Index(src, `<form action="/settings" method="post" id="settings-form">`)
	formEnd := strings.Index(src[formStart:], `</form>`)
	fabStart := strings.Index(src, `id="settings-save-fab"`)
	if formStart < 0 || formEnd < 0 || fabStart < 0 {
		t.Fatal("settings form or floating save button not found")
	}
	if fabStart < formStart+formEnd {
		t.Error("floating save button must be outside the settings form/card so position:fixed is relative to the viewport")
	}
	between := src[formStart+formEnd : fabStart]
	if !strings.Contains(between, "</div>") {
		t.Error("floating save button should directly follow the settings card, outside the backdrop-filtered ancestor")
	}
	if _, ok := navIconSVG["save"]; !ok {
		t.Error("the save icon is missing from navIconSVG")
	}

	// Styling: fixed at the content area's bottom-left, hidden by default, shown
	// only with .show, and following the sidebar width.
	fab := cssBlock(t, src, `.settings-save-fab {`)
	for _, want := range []string{"position: fixed;", "left: 88px;", "bottom: 24px;", "display: none;"} {
		if !strings.Contains(fab, want) {
			t.Errorf("floating save rule missing %q: %s", want, fab)
		}
	}
	show := cssBlock(t, src, `.settings-save-fab.show {`)
	if !strings.Contains(show, "display: inline-flex") {
		t.Errorf("visible floating save rule = %s", show)
	}
	expandedSidebar := cssBlock(t, src, `.main:not(.expanded) .settings-save-fab {`)
	if !strings.Contains(expandedSidebar, "left: 254px;") {
		t.Errorf("expanded-sidebar save position = %s", expandedSidebar)
	}

	// Dirty-state logic: snapshot form controls, compare against render state,
	// toggle visibility, and refresh on edits plus a fallback tick.
	for _, want := range []string{
		`function snapshot(){`,
		`if((type==='checkbox'||type==='radio')&&!el.checked)continue;`,
		`parts.push(encodeURIComponent(el.name)+'='+encodeURIComponent(el.value));`,
		`var initial=snapshot();`,
		`var dirty=snapshot()!==initial;`,
		`fab.classList.toggle('show',dirty);`,
		`fab.setAttribute('aria-hidden',dirty?'false':'true');`,
		`form.addEventListener('input',refresh);`,
		`form.addEventListener('change',refresh);`,
		`setInterval(refresh,500);`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("floating save dirty logic missing %q", want)
		}
	}

	// Rendered settings page starts clean: the button exists but is hidden.
	_, mux, _ := newJackettTestServer(t, webSettings{Lang: "zh", JackettMode: JackettModeManaged})
	body := getTestPage(t, mux, "/settings")
	for _, want := range []string{
		`id="settings-form"`,
		`id="settings-save-fab" class="settings-save-fab"`,
		`class="settings-system-grid"`,
		`class="settings-system-actions"`,
		`class="settings-footer"`,
		`placeholder="http://127.0.0.1:7890"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("rendered settings page missing %q", want)
		}
	}
	if strings.Contains(body, `id="settings-save-fab" class="settings-save-fab show"`) {
		t.Error("save button must start hidden before any edit")
	}
	if strings.Contains(body, `<button type="submit" style="margin-top:0;">保存</button>`) {
		t.Error("rendered page still contains the old bottom save button")
	}
}

func TestDiscoverUILocalization(t *testing.T) {
	zhWant := []string{
		`placeholder="搜索电影、剧集..."`,
		"TMDB 发现",
		"搜索电影和剧集，找到你想要的资源",
		`placeholder="输入电影或剧集名称..."`,
		"搜索此剧集",
		"重新选择",
		"聚合搜索",
		"一键订阅",
		"选择季（可选，不选则搜索全部季）：",
		"获取资源",
		"搜索中...",
		"找到 {total} 个结果（电影 {movies}，剧集 {tv}）",
		"无结果",
		"请求失败: ",
		"获取详情失败: ",
		"全部 ({count}集)",
		"第{season}季 ({count}集)",
		"({count}票)",
		"{count}分钟",
		"(暂无简介)",
		"回到顶部",
		"var DISCOVER_I18N={",
		"function discoverFmt(",
		"DISCOVER_I18N.backToTop",
	}
	enWant := []string{
		`placeholder="Search movies &amp; TV..."`,
		"TMDB Discover",
		"Search movies and TV series to find what you need",
		`placeholder="Enter a movie or TV series title..."`,
		"Search this series",
		"Choose again",
		"Aggregated Search",
		"Subscribe",
		"Select a season (optional; leave unselected to search all seasons):",
		"Get releases",
		"Searching...",
		"Found {total} results ({movies} movies, {tv} TV series)",
		"No results",
		"Request failed: ",
		"Failed to load details: ",
		"All ({count} episodes)",
		"Season {season} ({count} episodes)",
		"({count} votes)",
		"{count} min",
		"(No overview)",
		"Back to top",
		"var DISCOVER_I18N={",
		"function discoverFmt(",
		"DISCOVER_I18N.backToTop",
	}
	oldChinese := []string{
		"搜索电影、剧集...",
		"TMDB 发现",
		"搜索电影和剧集",
		"输入电影或剧集名称",
		"搜索此剧集",
		"重新选择",
		"选择季（可选",
		"获取资源",
		"搜索中...",
		"请求失败: ",
		"获取详情失败: ",
		"无结果",
		"回到顶部",
		"{count}票",
	}
	for _, tc := range []struct {
		lang string
		want []string
	}{
		{"zh", zhWant},
		{"en", enWant},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			_, mux, _ := newJackettTestServer(t, webSettings{
				Lang:       tc.lang,
				TMDBAPIKey: "a-key",
			})
			body := getTestPage(t, mux, "/discover")
			for _, want := range tc.want {
				if !strings.Contains(body, want) {
					t.Errorf("%s discover page missing %q", tc.lang, want)
				}
			}
			if tc.lang == "en" {
				for _, old := range oldChinese {
					if strings.Contains(body, old) {
						t.Errorf("English discover page still contains hardcoded Chinese %q", old)
					}
				}
			}
			if tc.lang == "zh" && strings.Contains(body, "电视节目") {
				t.Error("Chinese discover page still contains the old hardcoded tab label 电视节目")
			}
		})
	}
}

func TestDiscoverTranslationKeysPresent(t *testing.T) {
	keys := []string{
		"discover_title", "discover_subtitle", "discover_search_ph", "discover_search_btn",
		"discover_back", "discover_choose_again", "discover_season_hint", "discover_search_series",
		"discover_aggregate", "discover_subscribe", "discover_season_label", "discover_get_resources",
		"discover_searching", "discover_results_fmt", "discover_no_results", "discover_request_failed",
		"discover_detail_failed", "discover_all_episodes", "discover_season_episodes", "discover_season_only",
		"discover_votes_fmt", "discover_runtime_fmt", "discover_seasons_fmt", "discover_episodes_fmt",
		"discover_no_overview", "discover_back_top", "tmdb_key_placeholder",
		"sidebar_quick_ph", "sidebar_tmdb_discover",
	}
	for _, lang := range []string{"zh", "en"} {
		for _, key := range keys {
			got := tr(lang, key)
			if got == "" || got == key {
				t.Errorf("translation %s/%s is missing", lang, key)
			}
		}
	}
	// The two languages must not be accidentally identical for these labels.
	for _, key := range keys[:len(keys)-2] {
		if tr("zh", key) == tr("en", key) {
			t.Errorf("translation %s is identical in zh and en", key)
		}
	}
}

func TestTMDBFilterEndpointsFollowUILanguage(t *testing.T) {
	type genre struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	genreName := func(list []genre, id int) string {
		for _, g := range list {
			if g.ID == id {
				return g.Name
			}
		}
		return ""
	}
	cases := []struct {
		lang      string
		movieName string
		tvName    string
		japanese  string
	}{
		{"zh", "动作", "动作冒险", "日语"},
		{"en", "Action", "Action & Adventure", "Japanese"},
	}
	for _, tc := range cases {
		t.Run(tc.lang, func(t *testing.T) {
			withTempWebSettings(t, `{"lang":"`+tc.lang+`"}`)
			s := &Server{}

			rec := httptest.NewRecorder()
			s.handleTMDBGenres(rec, httptest.NewRequest(http.MethodGet, "/api/tmdb/genres?type=movie", nil))
			var movieResp struct {
				Genres []genre `json:"genres"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &movieResp); err != nil {
				t.Fatalf("decode movie genres: %v (%s)", err, rec.Body.String())
			}
			if got := genreName(movieResp.Genres, 28); got != tc.movieName {
				t.Errorf("movie genre 28 = %q, want %q", got, tc.movieName)
			}

			rec = httptest.NewRecorder()
			s.handleTMDBGenres(rec, httptest.NewRequest(http.MethodGet, "/api/tmdb/genres?type=tv", nil))
			var tvResp struct {
				Genres []genre `json:"genres"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &tvResp); err != nil {
				t.Fatalf("decode TV genres: %v (%s)", err, rec.Body.String())
			}
			if got := genreName(tvResp.Genres, 10759); got != tc.tvName {
				t.Errorf("TV genre 10759 = %q, want %q", got, tc.tvName)
			}

			rec = httptest.NewRecorder()
			s.handleTMDBLanguages(rec, httptest.NewRequest(http.MethodGet, "/api/tmdb/languages", nil))
			var langResp struct {
				Languages []struct {
					Code string `json:"code"`
					Name string `json:"name"`
				} `json:"languages"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &langResp); err != nil {
				t.Fatalf("decode languages: %v (%s)", err, rec.Body.String())
			}
			gotJa := ""
			for _, l := range langResp.Languages {
				if l.Code == "ja" {
					gotJa = l.Name
				}
			}
			if gotJa != tc.japanese {
				t.Errorf("Japanese filter label = %q, want %q", gotJa, tc.japanese)
			}
		})
	}
}

func TestRequestUILangUsesSavedLanguage(t *testing.T) {
	withTempWebSettings(t, `{"lang":"en"}`)
	s := &Server{}
	req := httptest.NewRequest(http.MethodGet, "/api/tmdb/genres", nil)
	// Saved interface language wins over a stale cookie, matching pageData.
	req.AddCookie(&http.Cookie{Name: "r2c_lang", Value: "zh"})
	if got := s.requestUILang(req); got != "en" {
		t.Errorf("requestUILang = %q, want en from saved settings", got)
	}
}
