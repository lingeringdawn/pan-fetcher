package server

import (
	"strings"
	"testing"
)

// buttonsWithLightBackground scans the template for <button> tags whose inline
// style sets the light --bg background but does not override the text colour.
//
// The global `button` rule sets color:#fff, so such a button ends up white on
// near-white: the "浏览" button in the add-RSS-subscription dialog shipped
// exactly like that and its label was effectively invisible.
func buttonsWithLightBackground(src string) []string {
	var out []string
	parts := strings.Split(src, "<button")
	for _, p := range parts[1:] {
		tag := p
		if i := strings.Index(tag, ">"); i >= 0 {
			tag = tag[:i]
		}
		if strings.Contains(tag, "background:var(--bg)") && !strings.Contains(tag, "color:") {
			if len(tag) > 180 {
				tag = tag[:180] + "…"
			}
			out = append(out, tag)
		}
	}
	return out
}

func TestLightBackgroundButtonsHaveReadableTextColor(t *testing.T) {
	src := readSource(t, templateSourceFile)
	if bad := buttonsWithLightBackground(src); len(bad) > 0 {
		for _, b := range bad {
			t.Errorf("button has a light background but no explicit text colour (global button colour is #fff): <button%s>", b)
		}
	}
}

// TestAddSubBrowseButtonHasTextColor pins the specific button from the bug
// report: the 浏览 button next to the directory fields of the add-subscription
// dialog.
func TestAddSubBrowseButtonHasTextColor(t *testing.T) {
	src := readSource(t, templateSourceFile)
	i := strings.Index(src, `onclick="browseDirsFor('sub-cid')"`)
	if i < 0 {
		t.Fatal("add-subscription browse button not found")
	}
	start := strings.LastIndex(src[:i], "<button")
	closeRel := strings.Index(src[start:], ">")
	if start < 0 || closeRel < 0 {
		t.Fatal("could not isolate the browse button tag")
	}
	tag := src[start : start+closeRel]
	if !strings.Contains(tag, "color:") {
		t.Errorf("browse button does not set a text colour: %s", tag)
	}
	if !strings.Contains(tag, "color:var(--text)") && !strings.Contains(tag, "color:var(--accent") {
		t.Errorf("browse button text colour should be a dark/readable colour: %s", tag)
	}
}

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
	tag := src[start:i]
	if !strings.Contains(tag, "color:var(--text)") {
		t.Errorf("clear-all button should set color:var(--text): %s", tag)
	}
}
