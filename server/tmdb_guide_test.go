package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lingeringdawn/pan-fetcher/media"
)

// getTestPage issues a GET through the server mux and returns the body.
func getTestPage(t *testing.T, mux *http.ServeMux, path string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status = %d, want 200; body=%s", path, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// --- TMDB discover guidance ---

func TestDiscoverShowsSetupGuideWhenKeyMissing(t *testing.T) {
	_, mux, _ := newJackettTestServer(t, webSettings{Lang: "zh"})
	body := getTestPage(t, mux, "/discover")

	for _, want := range []string{
		`id="tmdb-key-guide"`,
		`id="discover-content" style="display:none;"`,
		`href="/settings#tmdb"`,
		"尚未配置 TMDB API Key",
		"前往设置填写 API Key",
		"var tmdbKeyMissing=true;",
		`data-title-invalid="TMDB API Key 无效或已过期"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("discover page without a key is missing %q", want)
		}
	}
	// The guide must be visible, i.e. not carry the hidden style the
	// configured-key branch uses.
	if strings.Contains(body, `id="tmdb-key-guide" style="display:none;"`) {
		t.Error("setup guide is hidden while no API key is saved")
	}
	if strings.Contains(body, `id="discover-content">`) {
		t.Error("search and trending content must be hidden without an API key")
	}
}

func TestDiscoverHidesGuideWhenKeyPresent(t *testing.T) {
	_, mux, _ := newJackettTestServer(t, webSettings{Lang: "en", TMDBAPIKey: "a-key"})
	body := getTestPage(t, mux, "/discover")

	for _, want := range []string{
		`id="tmdb-key-guide" style="display:none;"`,
		`id="discover-content">`,
		`data-title-invalid="TMDB API Key is invalid or expired"`,
		"var tmdbKeyMissing=false;",
		"showTMDBKeyGuide(true)",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("discover page with a key is missing %q", want)
		}
	}
	if strings.Contains(body, `id="discover-content" style="display:none;"`) {
		t.Error("search content must be visible once a key is saved")
	}
}

// TestTMDBHandlersReportMissingKey verifies every discover API answers with
// need_key when no client is configured, so the page can show the guide.
func TestTMDBHandlersReportMissingKey(t *testing.T) {
	old := media.DefaultTMDB
	media.DefaultTMDB = nil
	t.Cleanup(func() { media.DefaultTMDB = old })

	s := &Server{}
	cases := []struct {
		name string
		path string
		fn   http.HandlerFunc
	}{
		{"search", "/api/tmdb/search?q=dune", s.handleTMDBSearch},
		{"trending", "/api/tmdb/trending", s.handleTMDBTrending},
		{"detail", "/api/tmdb/detail?type=movie&id=1", s.handleTMDBDetail},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		c.fn(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		var out map[string]interface{}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: response is not JSON: %v (body=%s)", c.name, err, rec.Body.String())
		}
		if need, _ := out["need_key"].(bool); !need {
			t.Errorf("%s: need_key = %v, want true; body=%s", c.name, out["need_key"], rec.Body.String())
		}
		if msg, _ := out["error"].(string); msg == "" {
			t.Errorf("%s: missing error message; body=%s", c.name, rec.Body.String())
		}
	}
}

// TestWriteTMDBErrorFlagsRejectedKey verifies only key rejections (401/403) ask
// the page for the key guide; other upstream failures stay generic.
func TestWriteTMDBErrorFlagsRejectedKey(t *testing.T) {
	cases := []struct {
		name    string
		err     error
		needKey bool
	}{
		{"unauthorized", &media.TMDBError{StatusCode: http.StatusUnauthorized, StatusMessage: "Invalid API key"}, true},
		{"forbidden", &media.TMDBError{StatusCode: http.StatusForbidden}, true},
		{"server error", &media.TMDBError{StatusCode: http.StatusInternalServerError}, false},
		{"network error", os.ErrDeadlineExceeded, false},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		writeTMDBError(rec, c.err)
		var out map[string]interface{}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: response is not JSON: %v", c.name, err)
		}
		got, _ := out["need_key"].(bool)
		if got != c.needKey {
			t.Errorf("%s: need_key = %v, want %v; body=%s", c.name, got, c.needKey, rec.Body.String())
		}
		if msg, _ := out["error"].(string); msg == "" {
			t.Errorf("%s: error message is empty", c.name)
		}
	}
}

// --- subscription empty-state guide ---

func TestSubsEmptyStateShowsSearchGuide(t *testing.T) {
	_, mux, _ := newJackettTestServer(t, webSettings{Lang: "zh"})
	body := getTestPage(t, mux, "/subs")

	for _, want := range []string{
		`id="subs-empty-guide"`,
		`id="subs-empty-go-search"`,
		`href="/search"`,
		"通过聚合搜索添加订阅",
		"打开「聚合搜索」，输入关键词并搜索。",
		// html/template escapes the plus sign in text nodes as &#43;, so the
		// assertions either side of "+ RSS" are checked separately.
		"点击结果上方的「",
		"RSS」，在弹窗中确认名称与保存目录后保存",
		"新订阅默认停用",
		"前往聚合搜索",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("empty subscriptions page is missing %q", want)
		}
	}
	// The manual URL entry stays available in the heading.
	if !strings.Contains(body, `onclick="openSubForm('','')"`) {
		t.Error("empty subscriptions page should keep the manual Add Subscription button")
	}
}

// --- Jackett install/uninstall/update contradictions ---

func TestSettingsJackettButtonsAreMutuallyExclusive(t *testing.T) {
	t.Run("not installed", func(t *testing.T) {
		_, mux, _ := newJackettTestServer(t, webSettings{Lang: "zh"})
		body := getTestPage(t, mux, "/settings")

		if strings.Contains(body, `id="jk-uninstall-btn"`) {
			t.Error("uninstall button shown while built-in Jackett is not installed")
		}
		if !strings.Contains(body, `id="jk-install-btn"`) {
			t.Error("install button missing while built-in Jackett is not installed")
		}
		if !strings.Contains(body, "var jkInstalled=false;") {
			t.Error("update panel should know Jackett is not installed")
		}
		if !strings.Contains(body, "尚未安装内置 Jackett，安装后可在此检查更新。") {
			t.Error("update panel is missing the not-installed explanation")
		}
	})

	t.Run("installed", func(t *testing.T) {
		_, mux, _ := newJackettTestServer(t, webSettings{Lang: "zh"})
		// The test helper runs in a temp dir with the default db.sqlite, so the
		// managed Jackett dir is ./jackett next to it.
		if err := os.MkdirAll("jackett", 0o755); err != nil {
			t.Fatalf("create managed jackett dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join("jackett", "jackett"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatalf("create managed jackett binary: %v", err)
		}
		body := getTestPage(t, mux, "/settings")

		if strings.Contains(body, `id="jk-install-btn"`) {
			t.Error("install button still shown after built-in Jackett is installed")
		}
		if !strings.Contains(body, `id="jk-uninstall-btn"`) {
			t.Error("uninstall button missing after built-in Jackett is installed")
		}
		if !strings.Contains(body, "var jkInstalled=true;") {
			t.Error("update panel should know Jackett is installed")
		}
	})
}

// TestIndexersPageHasNoDeadInstallAction pins that the indexers setup panel
// points at Settings instead of calling jkInstall(), which only exists in the
// settings page script block (clicking it threw a ReferenceError).
func TestIndexersPageHasNoDeadInstallAction(t *testing.T) {
	_, mux, _ := newJackettTestServer(t, webSettings{Lang: "zh"})
	body := getTestPage(t, mux, "/indexers")

	if strings.Contains(body, `onclick="jkInstall()"`) {
		t.Error("indexers page still renders an install action whose handler is not defined there")
	}
	if strings.Contains(body, "jk-install-btn") {
		t.Error("indexers page still renders an install button; install lives in Settings")
	}
	if !strings.Contains(body, "/settings#jackett") {
		t.Error("indexers setup panel should link to Settings for install/configuration")
	}
}
