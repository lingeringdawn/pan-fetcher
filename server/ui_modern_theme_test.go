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
// radio buttons, toggle switches and select chevrons.
func TestModernFormControlStyles(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`input[type="checkbox"]:checked::after`,
		`input[type="radio"]:checked::after`,
		`.switch > input[type="checkbox"] {`,
		`.switch > input[type="checkbox"]:checked::after`,
		`-webkit-appearance: none; appearance: none;`,
		`background-position: right 9px center;`,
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

// TestFreshButtonSystem pins the airy, ocean-blue button language. The old
// Fluent-style remapping of inline backgrounds is gone: templates and
// dynamically generated buttons all carry explicit semantic classes.
func TestFreshButtonSystem(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`--btn-primary-start: #0f7fa6;`,
		`--btn-primary-end: #0d6f95;`,
		`--btn-secondary-fg: #0d6b82;`,
		`--btn-secondary-line: #c9e6ee;`,
		`--btn-danger-fg: #b23a2c;`,
		`--btn-neutral-fg: #465a6e;`,
		`--btn-focus-ring: 0 0 0 3px rgba(18, 134, 164, 0.22);`,
		`button, .btn {`,
		`.btn-primary {`,
		`background: linear-gradient(135deg, var(--btn-primary-start) 0%, var(--btn-primary-end) 100%);`,
		`.btn-primary:hover:not(:disabled) {`,
		`.btn-secondary {`,
		`.btn-neutral {`,
		`.btn-danger {`,
		`.btn-ghost {`,
		`.btn-sm {`,
		`.btn-xs {`,
		`.btn-icon {`,
		`.btn-lg {`,
		`.btn-pill {`,
		`.btn-icon:hover:not(:disabled) { transform: none; }`,
		`.btn:active:not(:disabled) {`,
		`button:focus-visible, .btn:focus-visible {`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("fresh button system is missing %q", want)
		}
	}
	for _, stale := range []string{
		`button[style*="var(--accent)"]`,
		`button[style*="var(--accent-2)"]`,
		`button[style*="var(--danger)"]`,
		`button[style*="background:var(--bg)"]`,
		`button[style*="background:#6b7280"]`,
		`background: linear-gradient(180deg, #1b79c9 0%, #0f6cbd 100%);`,
		`button.secondary`,
	} {
		if strings.Contains(src, stale) {
			t.Errorf("legacy button styling still present: %q", stale)
		}
	}
}

// TestFloatingSaveButtonFreshSurface covers the visual redesign of the
// settings save action: a quiet frosted surface with an ocean-blue icon that
// fills with the primary gradient on hover.
func TestFloatingSaveButtonFreshSurface(t *testing.T) {
	src := readSource(t, templateSourceFile)
	fab := cssBlock(t, src, `.settings-save-fab {`)
	for _, want := range []string{
		`border-radius: 17px;`,
		`color: var(--btn-primary-end);`,
		`background: rgba(255, 255, 255, 0.92);`,
		`backdrop-filter: blur(14px) saturate(150%);`,
		`box-shadow: 0 10px 26px rgba(16, 112, 138, 0.16), 0 2px 6px rgba(16, 24, 40, 0.06), inset 0 1px 0 #fff;`,
	} {
		if !strings.Contains(fab, want) {
			t.Errorf("floating save button style missing %q: %s", want, fab)
		}
	}
	hover := cssBlock(t, src, `.settings-save-fab:hover:not(:disabled) {`)
	for _, want := range []string{
		`color: #fff;`,
		`background: linear-gradient(135deg, var(--btn-primary-start) 0%, var(--btn-primary-end) 100%);`,
		`transform: translateY(-2px);`,
	} {
		if !strings.Contains(hover, want) {
			t.Errorf("floating save hover style missing %q: %s", want, hover)
		}
	}
	focus := cssBlock(t, src, `.settings-save-fab:focus-visible {`)
	if !strings.Contains(focus, `var(--btn-focus-ring)`) {
		t.Errorf("floating save focus style should use the fresh focus ring: %s", focus)
	}
}
