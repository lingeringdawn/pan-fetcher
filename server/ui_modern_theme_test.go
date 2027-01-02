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

// TestModernFormControlStyles pins the custom-drawn form controls: checkboxes,
// radio buttons, toggle switches, select chevrons and gradient buttons.
func TestModernFormControlStyles(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`input[type="checkbox"]:checked::after`,
		`input[type="radio"]:checked::after`,
		`.switch > input[type="checkbox"] {`,
		`.switch > input[type="checkbox"]:checked::after`,
		`-webkit-appearance: none; appearance: none;`,
		`background-position: right 9px center;`,
		`background: linear-gradient(180deg, #1b79c9 0%, #0f6cbd 100%);`,
		`button:hover { filter: brightness(1.06);`,
		`button:active { transform: scale(.985); filter: brightness(.94); }`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("modern form-control style missing %q", want)
		}
	}
	if n := strings.Count(src, `class="switch"`); n != 4 {
		t.Errorf("want 4 switch labels (auto_update, filter_search_title, notify_log, jackett_auto_check), got %d", n)
	}
	for _, name := range []string{`name="auto_update"`, `name="filter_search_title"`, `name="notify_log"`, `name="jackett_auto_check"`} {
		i := strings.Index(src, name)
		if i < 0 {
			t.Fatalf("%s not found", name)
		}
		if !strings.Contains(src[i-200:i], `class="switch"`) {
			t.Errorf("%s should sit inside a label.switch", name)
		}
	}
}

// TestFluentButtonVariants pins the tonal button scheme: inline background
// overrides are remapped for primary, secondary, danger, neutral and grey
// buttons, covering template and JS-generated buttons alike.
func TestFluentButtonVariants(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`button[style*="var(--accent)"]:not(:disabled) {`,
		`button[style*="var(--accent-2)"]:not(:disabled) {`,
		`button[style*="var(--danger)"]:not(:disabled) {`,
		`button[style*="background:var(--bg)"]:not(:disabled) {`,
		`button[style*="background:#6b7280"]:not(:disabled) {`,
		`background: rgba(14, 116, 144, 0.10) !important;`,
		`background: rgba(196, 43, 28, 0.09) !important;`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("button variant rule missing %q", want)
		}
	}
}
