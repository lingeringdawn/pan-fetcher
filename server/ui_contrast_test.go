package server

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// buttonTags returns every opening <button ...> tag in the template source.
func buttonTags(src string) []string {
	return regexp.MustCompile(`(?s)<button\b[^>]*>`).FindAllString(src, -1)
}

// TestButtonsHaveSemanticClassesAndNoInlineVisualStyles makes button coverage
// enforceable: every control must choose a semantic class instead of setting
// colours, padding or radii inline. The four purpose-built icon controls
// (sidebar toggle, sidebar logout, detail close and the floating save action)
// keep their dedicated classes because their layout is not button-like.
func TestButtonsHaveSemanticClassesAndNoInlineVisualStyles(t *testing.T) {
	src := readSource(t, templateSourceFile)
	tags := buttonTags(src)
	if len(tags) < 75 {
		t.Fatalf("expected the template's full button set, found only %d tags", len(tags))
	}
	special := []string{
		`class="sidebar-toggle-btn"`,
		`class="logout-text"`,
		`class="detail-close"`,
		`class="settings-save-fab"`,
	}
	inlineStyle := regexp.MustCompile(`style="([^"]*)"`)
	banned := []string{"background", "color:", "padding", "font-size", "border-radius", "border:", "opacity", "filter:", "box-shadow"}
	for _, tag := range tags {
		if !strings.Contains(tag, `class="btn`) {
			ok := false
			for _, s := range special {
				if strings.Contains(tag, s) {
					ok = true
					break
				}
			}
			if !ok {
				t.Errorf("button has no semantic class: %s", tag)
			}
		}
		if m := inlineStyle.FindStringSubmatch(tag); m != nil {
			for _, b := range banned {
				if strings.Contains(m[1], b) {
					t.Errorf("button has inline visual styling %q: %s", m[1], tag)
					break
				}
			}
		}
	}
}

// TestModalButtonsReceiveSemanticClasses verifies buttons created at runtime
// by the shared modal helpers use the same class system as server-rendered
// controls, rather than old inline background values.
func TestModalButtonsReceiveSemanticClasses(t *testing.T) {
	src := readSource(t, templateSourceFile)
	for _, want := range []string{
		`cls:'btn-primary'`,
		`cls:'btn-neutral'`,
		`btn.className='btn '+(b.cls||'btn-neutral')`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("dynamic modal buttons missing %q", want)
		}
	}
	for _, stale := range []string{
		`btn.style.background=b.cls`,
		`btn.style.padding='6px 16px'`,
	} {
		if strings.Contains(src, stale) {
			t.Errorf("dynamic modal buttons still use legacy inline styling %q", stale)
		}
	}
}

// TestAddSubBrowseButtonHasTextColor guards the original contrast regression:
// the browse button next to the directory fields must use the neutral variant,
// whose dark foreground is readable on its light surface.
func TestAddSubBrowseButtonHasTextColor(t *testing.T) {
	src := readSource(t, templateSourceFile)
	tag := buttonTagContaining(t, src, `browseDirsFor('sub-cid')`)
	if !strings.Contains(tag, `class="btn btn-neutral btn-sm"`) {
		t.Errorf("add-subscription browse button should use the neutral small variant: %s", tag)
	}
	neutral := cssBlock(t, src, `.btn-neutral {`)
	if !strings.Contains(neutral, `color: var(--btn-neutral-fg);`) {
		t.Errorf("neutral button variant must declare its readable foreground: %s", neutral)
	}
}

// TestIssuePanelClearAllHasReadableTextColor pins the same readable neutral
// treatment for the issue-panel clear action.
func TestIssuePanelClearAllHasReadableTextColor(t *testing.T) {
	src := readSource(t, templateSourceFile)
	i := strings.Index(src, `issue_panel_clear_all`)
	if i < 0 {
		t.Fatal("clear-all button not found")
	}
	start := strings.LastIndex(src[:i], "<button")
	if start < 0 {
		t.Fatal("could not isolate the clear-all button tag")
	}
	end := strings.Index(src[start:], ">")
	if end < 0 {
		t.Fatal("unterminated clear-all button tag")
	}
	tag := src[start : start+end]
	if !strings.Contains(tag, `class="btn btn-neutral btn-sm"`) {
		t.Errorf("clear-all button should use the neutral small variant: %s", tag)
	}
}

// buttonTagContaining returns the opening tag of the button containing marker.
func buttonTagContaining(t *testing.T, src, marker string) string {
	t.Helper()
	i := strings.Index(src, marker)
	if i < 0 {
		t.Fatalf("marker %q not found", marker)
	}
	start := strings.LastIndex(src[:i], "<button")
	if start < 0 {
		t.Fatalf("no <button> before %q", marker)
	}
	end := strings.Index(src[start:], ">")
	if end < 0 {
		t.Fatalf("unterminated button tag before %q", marker)
	}
	return src[start : start+end]
}

// TestButtonPaletteContrast keeps the fresh low-saturation surfaces readable:
// every meaningful foreground/background pair meets WCAG AA (4.5:1).
func TestButtonPaletteContrast(t *testing.T) {
	src := readSource(t, templateSourceFile)
	pairs := []struct {
		name   string
		fg, bg string
	}{
		{"primary start", "--btn-primary-start", "#ffffff"},
		{"primary end", "--btn-primary-end", "#ffffff"},
		{"primary hover start", "--btn-primary-hover-start", "#ffffff"},
		{"primary hover end", "--btn-primary-hover-end", "#ffffff"},
		{"secondary rest", "--btn-secondary-fg", "--btn-secondary-bg"},
		{"secondary hover", "--btn-secondary-fg", "--btn-secondary-hover"},
		{"danger rest", "--btn-danger-fg", "--btn-danger-bg"},
		{"danger hover", "--btn-danger-fg", "--btn-danger-hover"},
		{"neutral on white", "--btn-neutral-fg", "#ffffff"},
	}
	for _, p := range pairs {
		ratio := contrastRatio(buttonTokenHex(t, src, p.fg), buttonTokenHex(t, src, p.bg))
		if ratio < 4.5 {
			t.Errorf("%s contrast = %.2f, want at least 4.5 (%s on %s)", p.name, ratio, p.fg, p.bg)
		}
	}
}

// buttonTokenHex resolves either a literal hex colour or a :root custom
// property used by the button palette.
func buttonTokenHex(t *testing.T, src, token string) string {
	t.Helper()
	value := token
	if !strings.HasPrefix(token, "#") {
		needle := token + ":"
		if !strings.HasPrefix(token, "--") {
			needle = "--" + needle
		}
		i := strings.Index(src, needle)
		if i < 0 {
			t.Fatalf("button colour token %s not found", token)
		}
		rest := src[i+len(needle):]
		j := strings.Index(rest, ";")
		if j < 0 {
			t.Fatalf("unterminated button colour token %s", token)
		}
		value = strings.TrimSpace(rest[:j])
	}
	if len(value) != 7 || !strings.HasPrefix(value, "#") {
		t.Fatalf("colour %s = %q, want a #rrggbb hex value", token, value)
	}
	if _, err := strconv.ParseUint(value[1:], 16, 24); err != nil {
		t.Fatalf("colour %s = %q is not valid hex: %v", token, value, err)
	}
	return value
}

func relativeLuminance(hex string) float64 {
	channel := func(s string) float64 {
		n, _ := strconv.ParseUint(s, 16, 8)
		v := float64(n) / 255
		if v <= 0.03928 {
			return v / 12.92
		}
		return math.Pow((v+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(hex[1:3]) + 0.7152*channel(hex[3:5]) + 0.0722*channel(hex[5:7])
}

func contrastRatio(a, b string) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}
