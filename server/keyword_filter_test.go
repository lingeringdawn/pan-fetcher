package server

import (
	"strings"
	"testing"

	"github.com/lingeringdawn/pan-fetcher/indexer"
)

func kwResult(title string) indexer.SearchResult {
	return indexer.SearchResult{Title: title}
}

// TestApplyKeywordFilterQuotedMultiWordTag covers the chip round-trip bug: a
// bracketed title tag such as "WebRip 1080p HEVC-10bit AAC" contains spaces, so
// without quoting it was split into four unrelated AND terms and the rebuild
// after a filter could not recognize the chip as selected any more.
func TestApplyKeywordFilterQuotedMultiWordTag(t *testing.T) {
	results := []indexer.SearchResult{
		kwResult("[豌豆字幕组&LoliHouse] 关于我转生变成史莱姆这档事 - 01 [WebRip 1080p HEVC-10bit AAC][简繁外挂字幕]"),
		kwResult("[豌豆字幕组&LoliHouse] 关于我转生变成史莱姆这档事 - 02 [1080p AAC][简繁外挂字幕]"),
		kwResult("[其他人] 某番 - 01 [WebRip 1080p AVC AAC][简繁外挂字幕]"),
	}
	kw := `group:豌豆字幕组&LoliHouse language:简繁外挂字幕 source:"WebRip 1080p HEVC-10bit AAC"`
	got := applyKeywordFilter(results, kw)
	if len(got) != 1 {
		t.Fatalf("got %d results, want 1: %v", len(got), got)
	}
	if got[0].Title != results[0].Title {
		t.Errorf("matched %q, want the full-phrase title", got[0].Title)
	}
}

func TestApplyKeywordFilterQuotedOrGroup(t *testing.T) {
	results := []indexer.SearchResult{
		kwResult("A - 01 [WebRip 1080p HEVC-10bit AAC]"),
		kwResult("A - 02 [BDRip]"),
		kwResult("A - 03 [WEB-DL]"),
	}
	got := applyKeywordFilter(results, `source:"WebRip 1080p HEVC-10bit AAC|BDRip"`)
	if len(got) != 2 {
		t.Fatalf("got %d results, want 2: %v", len(got), got)
	}
}

// TestApplyKeywordFilterLegacyUnquotedSyntax confirms existing subscription
// keywords (no quotes) keep their previous token-AND behaviour.
func TestApplyKeywordFilterLegacyUnquotedSyntax(t *testing.T) {
	results := []indexer.SearchResult{
		kwResult("[NEST] 侦探已死 - 01 [简日内封][1080p]"),
		kwResult("[NEST] 侦探已死 - 02 [简日内封][720p]"),
		kwResult("[OTHER] 侦探已死 - 01 [繁日内嵌][1080p]"),
	}
	got := applyKeywordFilter(results, "group:NEST language:简日内封")
	if len(got) != 2 {
		t.Fatalf("got %d results, want 2: %v", len(got), got)
	}
}

func TestSearchPageQuotesMultiWordChipValues(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		"function keywordGroups(",
		"function keywordQuote(",
		".map(keywordQuote).join('|')",
		"var ps=keywordGroups(akw)",
		"if(kw&&bar){kw.value=buildGroupKeyword();}",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("search page missing quoted-keyword handling: %q", want)
		}
	}
	// The old unquoted builder must be gone from both call sites.
	if strings.Contains(src, "parts.push(g+':'+grp[g].join('|'))") {
		t.Error("an unquoted keyword builder is still present")
	}
}

func TestFilterByChipsClearsRowsWhenEmpty(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		"searchTotal=0;currentPage=1;totalPages=1;renderPagination();",
		`{{index .T "search_no_result"}}`,
		"document.getElementById('search-keyword').value=kw;",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("filterByChips empty-result handling missing %q", want)
		}
	}
	// The old early return is what left stale rows on screen.
	if strings.Contains(src, "if(!j.results||j.results.length===0){return;}") {
		t.Error("the empty-result early return is still present")
	}
}
