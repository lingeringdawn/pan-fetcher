package server

import (
	"strings"
	"testing"
)

// TestChipCategoriesStayExpandedWhenSelected covers the filter-chip expand
// behavior: initially only 字幕组 is open; any category that still has a
// selected tag stays open after the bar is rebuilt, and manual expand/collapse
// is remembered across rebuilds.
func TestChipCategoriesStayExpandedWhenSelected(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`var expandedChipCats={};`,
		`var hasSelected=cat.tags.some(function(g){return akwSet.indexOf(g.toLowerCase())!==-1;});`,
		`var open=ck==='group'||hasSelected||!!expandedChipCats[ck];`,
		`expandedChipCats[ck]=!isOpen;`,
		`(cwrap?cwrap:row).appendChild(c)`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("chip category expand logic missing %q", want)
		}
	}
	// The old logic collapsed every non-字幕组 category unconditionally.
	if strings.Contains(src, "var isCollapsed=ck!=='group';") {
		t.Error("the old unconditional collapse logic is still present")
	}
}

func TestSearchClearResultsLabel(t *testing.T) {
	if got := tr("zh", "search_refresh"); got != "清除搜索结果" {
		t.Errorf("zh search_refresh = %q, want 清除搜索结果", got)
	}
	if got := tr("en", "search_refresh"); got != "Clear search results" {
		t.Errorf("en search_refresh = %q, want Clear search results", got)
	}
}

// TestModernThemeTokens pins the design tokens and polish that the restyled
// theme depends on (focus ring, transparent/acrylic surfaces, motion).
func TestModernThemeTokens(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		"--focus-ring:",
		"--shadow-sm:",
		"--ease:",
		"backdrop-filter: saturate(180%) blur(30px);",
		"::selection",
		"button:focus-visible",
		"input:focus-visible",
		"prefers-reduced-motion",
		"#g-modal, #sub-form",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("modern theme is missing %q", want)
		}
	}
	// The old flat accent / background palette should be gone.
	for _, stale := range []string{"--accent: #1d4ed8;", "--bg: #f5f7fb;"} {
		if strings.Contains(src, stale) {
			t.Errorf("old theme token still present: %q", stale)
		}
	}
}
