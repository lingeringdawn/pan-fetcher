package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lingeringdawn/pan-fetcher/indexer"
)

// perfBenchResults builds a realistic search result set: fansub-style titles
// with several bracketed tags, mixed languages and sizes.
func perfBenchResults(n int) []indexer.SearchResult {
	groups := []string{"豌豆字幕组", "LoliHouse", "VCB-Studio", "ANi", "DMG", "SweetSub", "喵萌奶茶屋"}
	tags := []string{"BDRip", "WebRip 1080p HEVC-10bit AAC", "简体", "繁体", "简繁内封", "1080P", "MP4", "MKV", "01-24(73-96) 合集", "Fin", "END"}
	out := make([]indexer.SearchResult, n)
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range out {
		g := groups[i%len(groups)]
		t1 := tags[i%len(tags)]
		t2 := tags[(i+3)%len(tags)]
		out[i] = indexer.SearchResult{
			Title:       fmt.Sprintf("[%s][关于我转生变成史莱姆这档事 剧场版%02d 苍海之泪篇][%s][%s][%d]", g, i%30+1, t1, t2, i),
			MagnetURL:   fmt.Sprintf("magnet:?xt=urn:btih:%040x&dn=test", i+1),
			Size:        int64(1_000_000_000 + i*12345),
			Seeders:     100 - i%100,
			PublishDate: base.Add(time.Duration(i) * time.Hour),
			IndexerID:   "dmhy",
			IndexerName: "动漫花园",
			Group:       g,
		}
	}
	return out
}

func BenchmarkBuildSearchFacets(b *testing.B) {
	results := perfBenchResults(500)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		tags := buildAllTagsList(results)
		groups := buildAllGroupsList(results)
		if len(tags) == 0 || len(groups) == 0 {
			b.Fatal("empty facets")
		}
	}
}

func BenchmarkApplyKeywordFilter(b *testing.B) {
	results := perfBenchResults(500)
	kw := `language:简体|繁体 group:豌豆字幕组|LoliHouse`
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := applyKeywordFilter(results, kw)
		if len(out) == 0 {
			b.Fatal("empty result")
		}
	}
}

func BenchmarkApplyTitleFilter(b *testing.B) {
	results := perfBenchResults(500)
	q := "关于我转生变成史莱姆这档事"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out := applyTitleFilter(results, q)
		if len(out) != len(results) {
			b.Fatalf("got %d, want %d", len(out), len(results))
		}
	}
}

func BenchmarkLoadWebSettings(b *testing.B) {
	dir := b.TempDir()
	oldDir := dataDir
	dataDir = dir
	b.Cleanup(func() { dataDir = oldDir })
	body := `{"lang":"zh","subs_interval":60,"page_size":50,"jackett_url":"http://127.0.0.1:9117","jackett_apikey":"key","tmdb_apikey":"tk","filter_search_title":true}`
	if err := os.WriteFile(filepath.Join(dir, "web-settings.json"), []byte(body), 0o644); err != nil {
		b.Fatal(err)
	}
	s := &Server{}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ws := s.loadWebSettings()
		if ws.PageSize != 50 {
			b.Fatal("bad settings")
		}
	}
}

// perfBenchJackett serves one indexer with 60 items whose titles contain "slime".
func perfBenchJackett(b *testing.B, items int) *httptest.Server {
	b.Helper()
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed"><channel>`)
	for i := 0; i < items; i++ {
		fmt.Fprintf(&sb, `<item><title>[豌豆字幕组] slime 第%02d集 [1080p][简体]</title><guid>magnet:?xt=urn:btih:%040x&amp;dn=x</guid><link>http://example.test/%d</link><pubDate>Mon, 05 Jan 2026 10:00:00 +0800</pubDate><size>%d</size><jackettindexer id="dmhy">动漫花园</jackettindexer><torznab:attr name="seeders" value="%d"/><torznab:attr name="peers" value="5"/></item>`, i+1, i+1, i, 1500000000+i, 50+i%50)
	}
	sb.WriteString(`</channel></rss>`)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml")
		w.Write([]byte(sb.String()))
	}))
	b.Cleanup(srv.Close)
	return srv
}

func BenchmarkHandleSearchE2E(b *testing.B) {
	jackett := perfBenchJackett(b, 60)
	oldDir := dataDir
	dataDir = b.TempDir()
	b.Cleanup(func() { dataDir = oldDir })

	s := &Server{JackettURL: jackett.URL, JackettAPIKey: "key", Port: 8115, startTime: time.Now()}
	form := url.Values{}
	form.Set("q", "slime")
	form.Set("indexer", "jackett:dmhy")
	form.Set("indexer", "jackett:dmhy")
	body := form.Encode()

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		req := httptest.NewRequest(http.MethodPost, "/search", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		s.handleSearch(rec, req)
		if rec.Code != http.StatusOK {
			b.Fatalf("status=%d", rec.Code)
		}
	}
}

func BenchmarkBuildSearchPayloadJSON(b *testing.B) {
	results := perfBenchResults(60)
	p := searchPayload{
		Query: "slime", PageSize: 50,
		AllTags:   []string{"豌豆字幕组", "1080P", "简体"},
		AllGroups: []string{"豌豆字幕组"},
		Results:   searchItems(results),
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if len(buildSearchPayloadJSON(p)) == 0 {
			b.Fatal("empty payload")
		}
	}
}
