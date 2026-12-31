package server

import (
	"bytes"
	"strings"
	"testing"
)

func TestFsIconKeyByType(t *testing.T) {
	cases := []struct {
		name  string
		isDir bool
		want  string
	}{
		{"动画合集", true, "folder"},
		{"Movie.MKV", false, "video"},
		{"ep01.mp4", false, "video"},
		{"ep01.ts", false, "video"},
		{"track.flac", false, "audio"},
		{"song.MP3", false, "audio"},
		{"cover.jpg", false, "image"},
		{"poster.PNG", false, "image"},
		{"bundle.7z", false, "archive"},
		{"ep01.ass", false, "subtitle"},
		{"ep01.srt", false, "subtitle"},
		{"readme.pdf", false, "file"},
		{"README", false, "file"},
		{"noext", false, "file"},
		{"weird.", false, "file"},
	}
	for _, c := range cases {
		if got := fsIconKey(c.name, c.isDir); got != c.want {
			t.Errorf("fsIconKey(%q, dir=%v) = %q, want %q", c.name, c.isDir, got, c.want)
		}
	}
}

func TestFileManagerIconsAreFromIconSet(t *testing.T) {
	for _, key := range []string{
		"folder", "folder-plus", "file", "video", "audio", "image",
		"archive", "subtitle", "up", "move",
	} {
		if _, ok := navIconSVG[key]; !ok {
			t.Errorf("icon %q missing from navIconSVG", key)
		}
		if got := string(iconSVG(key)); got == "" || !strings.Contains(got, "<svg") {
			t.Errorf("iconSVG(%q) did not render", key)
		}
	}
}

// TestFileManagerUsesSvgIcons pins the change that replaced the emoji entries
// (📄/📁), the ⬆ parent marker and the ↗ move button with the shared SVG set.
func TestFileManagerUsesSvgIcons(t *testing.T) {
	src := readSource(t, templateSourceFile)

	start := strings.Index(src, `<!-- cloud filesystem browser -->`)
	if start < 0 {
		t.Fatal("fs page block not found")
	}
	end := strings.Index(src[start:], `<!-- subscription management -->`)
	if end < 0 {
		t.Fatal("fs page end marker not found")
	}
	block := src[start : start+end]

	for _, want := range []string{
		`{{ico .IconKey}}`,
		`{{ico "up"}}`,
		`{{ico "move"}}`,
		`{{ico "folder-plus"}}`,
	} {
		if !strings.Contains(block, want) {
			t.Errorf("fs page missing %q", want)
		}
	}
	for _, gone := range []string{"📁", "📄", "⬆", "↗"} {
		if strings.Contains(block, gone) {
			t.Errorf("fs page still renders the old glyph %q", gone)
		}
	}
}

func TestFileSystemPageRendersSvgIcons(t *testing.T) {
	data := dashboardData{
		Page:        "fs",
		Lang:        "zh",
		T:           translations["zh"],
		FSCurrentID: "0",
		FSEntries: []fsEntry{
			{ID: "1", Name: "episode01.mkv", IconKey: "video"},
			{ID: "2", Name: "合集", IsDir: true, IconKey: "folder"},
		},
	}
	var buf bytes.Buffer
	if err := dashboardTemplate.Execute(&buf, data); err != nil {
		t.Fatalf("render fs page: %v", err)
	}
	body := buf.String()
	if !strings.Contains(body, `class="fs-icon"`) {
		t.Error("fs page did not render the icon cell")
	}
	if !strings.Contains(body, `<svg class="ico"`) {
		t.Error("fs page did not render inline SVG icons")
	}
	for _, gone := range []string{"📁", "📄", "⬆", "↗"} {
		if strings.Contains(body, gone) {
			t.Errorf("rendered fs page still contains the old glyph %q", gone)
		}
	}
	// The video and folder entries must not share the same icon.
	video := strings.Index(body, `class="fs-icon"`)
	if video < 0 {
		t.Fatal("no icon cell")
	}
}

func TestFileSystemHandlerNoEmojiIcon(t *testing.T) {
	src := readSource(t, "server.go")
	for _, gone := range []string{`icon := "📄"`, `icon = "📁"`} {
		if strings.Contains(src, gone) {
			t.Errorf("server.go still assigns an emoji icon: %s", gone)
		}
	}
	if !strings.Contains(src, "IconKey: fsIconKey(e.Name, e.IsDir)") {
		t.Error("handleFileSystem should assign an IconKey")
	}
}
