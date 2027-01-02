package server

import (
	"html/template"
	"strings"
	"unicode"
)

// splitNavLabel separates a label into a leading icon and the remaining text.
//
// The i18n strings no longer carry an emoji — the icon set is drawn by the
// templates — so in practice this now returns an empty icon and the whole label.
// It is kept because it is the single place that knows how a label is split, and
// because a label written by hand (or restored from an older build) may still
// start with one; the split keeps that from leaking into the monochrome UI.
func splitNavLabel(label string) (icon, text string) {
	label = strings.TrimSpace(label)
	if label == "" {
		return "", ""
	}
	i := strings.IndexAny(label, " \t")
	if i <= 0 {
		// No space: the whole label is text.
		return "", label
	}
	candidate := label[:i]
	if !isIconSequence(candidate) {
		return "", label
	}
	return candidate, strings.TrimSpace(label[i:])
}

// isIconSequence reports whether s looks like an icon rather than a word.
func isIconSequence(s string) bool {
	runes := []rune(s)
	for idx := 0; idx < len(runes); idx++ {
		r := runes[idx]
		if isIconRune(r) {
			continue
		}
		// A letter is normally a word, but some icons are letters followed by
		// VARIATION SELECTOR-16, which is how emoji presentation is spelled.
		// "ℹ️" is exactly that: U+2139 INFORMATION SOURCE (a letter) + U+FE0F.
		if idx+1 < len(runes) && runes[idx+1] == '\uFE0F' {
			continue
		}
		return false
	}
	return true
}

// isIconRune reports whether r belongs to an icon rather than a word.
//
// Letters are rejected so a label such as "Log out" keeps its leading word.
// The ranges below cover the symbols and pictographs the navigation uses;
// anything else falls through to a category test that keeps marks and symbols
// while rejecting letters, digits, punctuation and spaces.
func isIconRune(r rune) bool {
	switch {
	case r == '\uFE0F', r == '\uFE0E': // variation selectors 16 / 15
		return true
	case r == '\u200D': // zero-width joiner
		return true
	case r >= 0x1F000 && r <= 0x1FAFF: // emoji and pictographs
		return true
	case r >= 0x1F3FB && r <= 0x1F3FF: // skin-tone modifiers
		return true
	case r >= 0x2190 && r <= 0x2BFF: // arrows, misc symbols, dingbats
		return true
	case r >= 0x2600 && r <= 0x27BF: // misc symbols and dingbats
		return true
	}
	if unicode.IsLetter(r) || unicode.IsNumber(r) {
		return false
	}
	return !unicode.IsPunct(r) && !unicode.IsSpace(r)
}

// navIconSVG holds the monochrome line icons used by the sidebar and the
// collapse button.
//
// They are inline SVG rather than emoji for two reasons: emoji render in colour
// and differ per platform, which fights a monochrome UI; and their metrics vary
// wildly, so an icon rail built from them never lines up. Strokes use
// currentColor so a single CSS rule themes them, and every path is drawn on a
// 24x24 grid with 1.75 stroke width for a consistent weight.
var navIconSVG = map[string]string{
	"dashboard": `<path d="M3 10.5 12 3l9 7.5"/><path d="M5 9.5V21h14V9.5"/><path d="M9.5 21v-6h5v6"/>`,
	"home":      `<path d="M4 17V7l8-4 8 4v10l-8 4-8-4Z"/><path d="M4 7l8 4 8-4"/><path d="M12 11v10"/>`,
	"search":    `<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>`,
	"indexers":  `<circle cx="12" cy="12" r="2"/><path d="M7.8 7.8a6 6 0 0 0 0 8.4"/><path d="M16.2 16.2a6 6 0 0 0 0-8.4"/><path d="M4.9 4.9a10 10 0 0 0 0 14.2"/><path d="M19.1 19.1a10 10 0 0 0 0-14.2"/>`,
	"files":     `<path d="M3 7.5A2 2 0 0 1 5 5.5h4l2 2.5h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>`,
	"subs":      `<rect x="3.5" y="5" width="17" height="14.5" rx="2.5"/><path d="M7.5 3.5v3"/><path d="M16.5 3.5v3"/><path d="M3.5 10h17"/>`,
	"log":       `<path d="M6 3.5h9l4 4V20a.5.5 0 0 1-.5.5h-12A.5.5 0 0 1 6 20V4a.5.5 0 0 1 .5-.5Z"/><path d="M15 3.5V8h4"/><path d="M9 12h6"/><path d="M9 16h4"/>`,
	"settings":  `<circle cx="12" cy="12" r="3"/><path d="M12 2.8v2.4M12 18.8v2.4M4.3 7.5l2 1.2M17.7 15.3l2 1.2M4.3 16.5l2-1.2M17.7 8.7l2-1.2"/>`,
	"logout":    `<path d="M15 4.5h3.5a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1H15"/><path d="M10 8.5 6.5 12 10 15.5"/><path d="M6.5 12h8"/>`,
	"about":     `<circle cx="12" cy="12" r="8.5"/><path d="M12 11v6"/><circle cx="12" cy="8" r="0.9" fill="currentColor" stroke="none"/>`,
	"menu":      `<path d="M4 7h16"/><path d="M4 12h16"/><path d="M4 17h16"/>`,

	// Interface icons used outside the sidebar. Same 24x24 grid and stroke
	// weight as the navigation set, so the whole panel reads as one family.
	"tmdb":      `<rect x="3" y="6" width="18" height="13" rx="2"/><path d="M3 10h18"/><path d="M8 6v3"/><path d="M16 6v3"/><path d="M8 13h2"/><path d="M14 13h2"/><path d="M8 16h2"/><path d="M14 16h2"/>`,
	"tv":        `<rect x="3" y="7.5" width="18" height="12" rx="2"/><path d="m8 3.5 4 4 4-4"/>`,
	"download":  `<path d="M12 4v10"/><path d="m7.5 10 4.5 4.5L16.5 10"/><path d="M4 19h16"/>`,
	"play":      `<path d="M7.5 5.5v13l11-6.5-11-6.5Z"/>`,
	"edit":      `<path d="M4 20h4L20 8l-4-4L4 16v4Z"/><path d="m14.5 5.5 4 4"/>`,
	"copy":      `<rect x="8.5" y="8.5" width="11" height="11" rx="2"/><path d="M15.5 8.5v-3a2 2 0 0 0-2-2h-7a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h3"/>`,
	"close":     `<path d="m6 6 12 12"/><path d="m18 6-12 12"/>`,
	"warning":   `<path d="M12 4.5 21 19.5H3L12 4.5Z"/><path d="M12 10v4"/><circle cx="12" cy="16.6" r="0.9" fill="currentColor" stroke="none"/>`,
	"lock":      `<rect x="4.5" y="10" width="15" height="10" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>`,
	"loading":   `<path d="M12 3.5a8.5 8.5 0 1 0 8.5 8.5"/>`,
	"link":      `<path d="M10 13.5a4 4 0 0 0 5.7 0l2.8-2.8a4 4 0 0 0-5.7-5.7L11.5 6"/><path d="M14 10.5a4 4 0 0 0-5.7 0l-2.8 2.8a4 4 0 0 0 5.7 5.7L12.5 18"/>`,
	"user":      `<circle cx="12" cy="8.5" r="3.5"/><path d="M4.5 20a7.5 7.5 0 0 1 15 0"/>`,
	"external":  `<path d="M14 4h6v6"/><path d="M20 4 11 13"/><path d="M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5"/>`,
	"bell":      `<path d="M6 9a6 6 0 0 1 12 0c0 4 1.5 5.5 1.5 5.5h-15S6 13 6 9Z"/><path d="M10 18a2 2 0 0 0 4 0"/>`,
	"settings2": `<path d="M4 7h10"/><circle cx="17" cy="7" r="2.5"/><path d="M20 17H10"/><circle cx="7" cy="17" r="2.5"/>`,
	"book":      `<path d="M4 5.5A1.5 1.5 0 0 1 5.5 4H11v16H5.5A1.5 1.5 0 0 1 4 18.5v-13Z"/><path d="M20 5.5A1.5 1.5 0 0 0 18.5 4H13v16h5.5a1.5 1.5 0 0 0 1.5-1.5v-13Z"/>`,
	"film":      `<rect x="3" y="4.5" width="18" height="15" rx="2"/><path d="M7.5 4.5v15"/><path d="M16.5 4.5v15"/><path d="M3 9.5h4.5M16.5 9.5H21"/><path d="M3 14.5h4.5M16.5 14.5H21"/>`,
	"plus":      `<path d="M12 5v14"/><path d="M5 12h14"/>`,
	"check":     `<path d="m5 12.5 4.5 4.5L19 6.5"/>`,
	"refresh":   `<path d="M20 11a8 8 0 1 0-.7 4.5"/><path d="M20 4.5V11h-6.5"/>`,
	"save":      `<path d="M5 4h11l3.5 3.5V19a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1Z"/><path d="M8 4v5h7V4"/><path d="M8 20v-6h8v6"/>`,

	// File-manager icons. Drawn on the same 24x24 grid and 1.75 stroke as the
	// rest of the set. The filesystem page used to show emoji (📁/📄) that
	// rendered differently per platform and made every file look alike; the list
	// now distinguishes folders and the common media types.
	"folder":      `<path d="M3 7.5A2 2 0 0 1 5 5.5h4l2 2.5h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>`,
	"folder-plus": `<path d="M3 7.5A2 2 0 0 1 5 5.5h4l2 2.5h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/><path d="M12 11v5"/><path d="M9.5 13.5h5"/>`,
	"file":        `<path d="M6 3.5h9l4 4V20a.5.5 0 0 1-.5.5h-12A.5.5 0 0 1 6 20V4a.5.5 0 0 1 .5-.5Z"/><path d="M15 3.5V8h4"/>`,
	"video":       `<rect x="3" y="4.5" width="18" height="15" rx="2"/><path d="M7.5 4.5v15"/><path d="M16.5 4.5v15"/><path d="M3 9.5h4.5M16.5 9.5H21"/><path d="M3 14.5h4.5M16.5 14.5H21"/>`,
	"audio":       `<path d="M9 17.5V6l10.5-2.2v11"/><circle cx="6.5" cy="17.5" r="2.5"/><circle cx="17" cy="14.8" r="2.5"/>`,
	"image":       `<rect x="3" y="4.5" width="18" height="15" rx="2"/><circle cx="8.5" cy="9.5" r="1.5"/><path d="m4 17.5 4.5-4.5 4 4 3-2.5 4.5 3.5"/>`,
	"archive":     `<rect x="3" y="4" width="18" height="5" rx="1.5"/><path d="M5 9v10a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V9"/><path d="M10.5 13h3"/>`,
	"subtitle":    `<rect x="3" y="5.5" width="18" height="13" rx="2"/><path d="M6.5 10.5h4"/><path d="M13.5 10.5h4"/><path d="M6.5 14.5h7"/>`,
	"up":          `<path d="M12 19V5"/><path d="m6 11 6-6 6 6"/>`,
	"move":        `<path d="M3 19V6a1.5 1.5 0 0 1 1.5-1.5h4L11 7.5h8A1.5 1.5 0 0 1 20.5 9v10a1.5 1.5 0 0 1-1.5 1.5H4.5A1.5 1.5 0 0 1 3 19Z"/><path d="M9 14h7"/><path d="m13 11 3 3-3 3"/>`,
}

// iconSVG renders one of navIconSVG on the shared 24x24 grid.
//
// Unknown keys return an empty string: a missing icon should leave a gap, not
// take the page down. The markup is trusted (it is a constant table above), so
// it is returned as template.HTML rather than escaped.
func iconSVG(key string) template.HTML {
	body, ok := navIconSVG[key]
	if !ok {
		return ""
	}
	return template.HTML(`<svg class="ico" viewBox="0 0 24 24" fill="none" stroke="currentColor" ` +
		`stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">` +
		body + `</svg>`)
}

// navIconKeys maps a translation key onto the icon table above.
//
// It is separate from the label because two nav entries reuse translation keys
// that are also page headings ("runtime_log", "indexer_search"), so the emoji
// cannot simply be read off the label — the heading would lose its wording.
var navIconKeys = map[string]string{
	"dashboard":      "dashboard",
	"home":           "home",
	"indexer_search": "search",
	"indexers":       "indexers",
	"files":          "files",
	"subs":           "subs",
	"runtime_log":    "log",
	"settings":       "settings",
	"logout":         "logout",
	"about":          "about",
}

var dashboardTemplate = template.Must(template.New("dashboard").Funcs(template.FuncMap{
	"hasPrefix": strings.HasPrefix,
	// navIcon renders the monochrome icon for a navigation entry.
	"navIcon": func(key string) template.HTML {
		return iconSVG(navIconKeys[key])
	},
	// navText renders the label with the leading emoji stripped.
	//
	// The i18n strings still carry an emoji because the same keys are used as
	// page headings; here only the words are wanted, since the icon is drawn by
	// navIcon.
	"navText": func(lang, key string) template.HTML {
		_, text := splitNavLabel(tr(lang, key))
		if text == "" {
			return ""
		}
		return template.HTML(`<span class="nav-text sidebar-label">` + template.HTMLEscapeString(text) + `</span>`)
	},
	// navTitle is the tooltip text: the same words navText renders, without the
	// leading emoji, so a hovered tooltip matches the monochrome icon instead of
	// reintroducing a colour glyph.
	"navTitle": func(lang, key string) string {
		_, text := splitNavLabel(tr(lang, key))
		if text == "" {
			return tr(lang, key)
		}
		return text
	},
	// svgIcon exposes the table to the collapse button and other chrome.
	"svgIcon": iconSVG,
	// icoSpin renders the loading icon, spinning.
	//
	// It replaces the hourglass glyph the templates used to scatter around, so
	// every loading state looks the same and matches the icon family.
	"icoSpin": func() template.HTML {
		return template.HTML(`<svg class="ico ico-inline ico-spin" viewBox="0 0 24 24" fill="none" ` +
			`stroke="currentColor" stroke-width="1.75" stroke-linecap="round" ` +
			`aria-hidden="true"><path d="M12 3.5a8.5 8.5 0 1 0 8.5 8.5"/></svg>`)
	},
	// ico renders an icon inline inside text, sized to the current font.
	//
	// It exists for the places that used to hold a single emoji in a sentence
	// (a legend, a status line, a button label). Passing "" is allowed and
	// renders nothing, so a template branch can skip the icon without a
	// separate condition.
	"ico": func(key string) template.HTML {
		if key == "" {
			return ""
		}
		body, ok := navIconSVG[key]
		if !ok {
			return ""
		}
		return template.HTML(`<svg class="ico ico-inline" viewBox="0 0 24 24" fill="none" ` +
			`stroke="currentColor" stroke-width="1.75" stroke-linecap="round" ` +
			`stroke-linejoin="round" aria-hidden="true">` + body + `</svg>`)
	},
	"typeColor": func(t string) string {
		switch strings.ToLower(t) {
		case "public":
			return "#22c55e"
		case "semi-private":
			return "#f59e0b"
		case "private":
			return "#ef4444"
		default:
			return "#9ca3af"
		}
	},
	"indexerChecked": func(selected []string, id string) bool {
		for _, s := range selected {
			if s == id {
				return true
			}
		}
		return false
	},
	"add": func(a, b int) int { return a + b },
}).Parse(`
<!doctype html>
<html lang="{{.Lang}}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{index .T "title"}}</title>
  <style>
    :root {
      color-scheme: light;
      --bg: #f3f4f8;
      --card: rgba(255, 255, 255, 0.86);
      --card-solid: #ffffff;
      --text: #1a1c22;
      --muted: #5f6874;
      --line: rgba(16, 24, 40, 0.09);
      --line-strong: rgba(16, 24, 40, 0.18);
      --accent: #0f6cbd;
      --accent-hover: #0b5aa0;
      --accent-2: #0e7490;
      --danger: #c42b1c;
      --warn: #945400;
      --radius: 8px;
      --radius-lg: 16px;
      --shadow-sm: 0 1px 2px rgba(16, 24, 40, 0.05), 0 4px 14px rgba(16, 24, 40, 0.05);
      --shadow-md: 0 12px 32px rgba(16, 24, 40, 0.12);
      --focus-ring: 0 0 0 3px rgba(15, 108, 189, 0.22);
      --btn-primary-start: #0f7fa6;
      --btn-primary-end: #0d6f95;
      --btn-primary-hover-start: #0e789e;
      --btn-primary-hover-end: #0b698c;
      --btn-secondary-bg: #eaf7fa;
      --btn-secondary-hover: #dcf3f8;
      --btn-secondary-fg: #0d6b82;
      --btn-secondary-line: #c9e6ee;
      --btn-danger-bg: #fff1ee;
      --btn-danger-hover: #ffe7e2;
      --btn-danger-fg: #b23a2c;
      --btn-danger-line: #f4d1cb;
      --btn-neutral-bg: rgba(255, 255, 255, 0.82);
      --btn-neutral-fg: #465a6e;
      --btn-line: rgba(15, 23, 42, 0.10);
      --btn-focus-ring: 0 0 0 3px rgba(18, 134, 164, 0.22);
      --ease: cubic-bezier(0.2, 0.8, 0.2, 1);
    }
    * { box-sizing: border-box; }
    html { scroll-behavior: smooth; }
    body {
      margin: 0;
      font-family: "Segoe UI Variable Text", "Segoe UI", system-ui, -apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif;
      font-size: 14px;
      line-height: 1.5;
      background:
        radial-gradient(1100px 480px at 88% -8%, rgba(15, 108, 189, 0.12), transparent 62%),
        radial-gradient(900px 420px at -8% 0%, rgba(14, 116, 144, 0.10), transparent 58%),
        var(--bg);
      background-attachment: fixed;
      color: var(--text);
      -webkit-font-smoothing: antialiased;
      text-rendering: optimizeLegibility;
    }
    ::selection { background: rgba(15, 108, 189, 0.20); }
    * { scrollbar-width: thin; scrollbar-color: rgba(16, 24, 40, 0.28) transparent; }
    ::-webkit-scrollbar { width: 10px; height: 10px; }
    ::-webkit-scrollbar-track { background: transparent; }
    ::-webkit-scrollbar-thumb { background: rgba(16, 24, 40, 0.22); border-radius: 8px; border: 2px solid transparent; background-clip: content-box; }
    ::-webkit-scrollbar-thumb:hover { background: rgba(16, 24, 40, 0.36); border: 2px solid transparent; background-clip: content-box; }

    .wrap { display: flex; min-height: 100vh; }
    /* sidebar: acrylic-style translucent surface with a soft right edge */
    .sidebar {
      width: 230px; min-width: 230px;
      background: rgba(255, 255, 255, 0.72);
      -webkit-backdrop-filter: saturate(180%) blur(30px);
      backdrop-filter: saturate(180%) blur(30px);
      border-right: 1px solid var(--line);
      display: flex; flex-direction: column; transition: width .22s var(--ease), min-width .22s var(--ease);
      position: fixed; top: 0; left: 0; bottom: 0; z-index: 50; overflow: hidden;
    }
    /* Collapsed: shrink to an icon rail rather than sliding off-screen, so the
       navigation stays one click away. */
    .sidebar.collapsed { width: 64px; min-width: 64px; }
    /* Everything except the icons is hidden in the rail. */
    .sidebar.collapsed .sidebar-label,
    .sidebar.collapsed .sidebar-nav a .nav-text,
    .sidebar.collapsed .sidebar-search { display: none; }

    /* Header: button | title | language. Same padding in both states so the
       button keeps its exact position; the fixed height keeps the row the same
       whether the language select is present or not. */
    .sidebar-head {
      display: flex; align-items: center; gap: 8px;
      height: 52px; padding: 0 12px;
    }
    .sidebar.collapsed .sidebar-head { padding: 0 12px; gap: 0; }
    .sidebar-title { font-size: 17px; font-weight: 650; letter-spacing: -0.2px; color: var(--text); white-space: nowrap; }
    .sidebar-toggle-btn {
      flex: 0 0 auto; display: inline-flex; align-items: center; justify-content: center;
      width: 28px; height: 28px; min-height: 0; padding: 0; margin: 0; gap: 0; line-height: 1;
      background: none; border: 1px solid transparent; border-radius: 8px; box-shadow: none;
      color: var(--muted); cursor: pointer; transition: background .15s, color .15s, border-color .15s;
    }
    .sidebar-toggle-btn:hover { background: var(--btn-secondary-bg); color: var(--btn-secondary-fg); border-color: transparent; }
    .lang-select {
      margin: 0 0 0 auto; width: auto; font-size: 11px; padding: 2px 4px;
      border: 1px solid var(--line); border-radius: 6px; background: rgba(255, 255, 255, 0.6); color: var(--muted);
    }
    .lang-toggle { display: none; }
    .sidebar.collapsed .lang-select { display: none; }

    /* Monochrome line icons. Same 24x24 grid, currentColor strokes. */
    .ico { width: 18px; height: 18px; flex: 0 0 auto; display: block; }
    .sidebar-toggle-btn .ico { width: 17px; height: 17px; }
    .ico-inline {
      width: 1.05em; height: 1.05em; display: inline-block;
      vertical-align: -0.16em; margin-right: .35em;
    }
    .ico-spin { animation: ico-spin 1s linear infinite; }
    @keyframes ico-spin { to { transform: rotate(360deg); } }

    .sidebar-subtitle { padding: 0 16px 8px; font-size: 11px; color: var(--muted); }
    .sidebar-search { padding: 8px 12px 6px; }
    .sidebar-search input {
      width: 100%; padding: 8px 12px 8px 34px; font-size: 13px; border-radius: 8px;
      border: 1px solid var(--line); background: rgba(255, 255, 255, 0.65);
      cursor: pointer; caret-color: transparent; color: var(--text);
      background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='14' height='14' viewBox='0 0 24 24' fill='none' stroke='%23697487' stroke-width='2'%3E%3Ccircle cx='11' cy='11' r='8'/%3E%3Cline x1='21' y1='21' x2='16.65' y2='16.65'/%3E%3C/svg%3E");
      background-repeat: no-repeat; background-position: 10px center;
      transition: border-color .15s, box-shadow .15s, background .15s;
    }
    .sidebar-search input:hover { border-color: var(--line-strong); background: rgba(255, 255, 255, 0.9); }
    .sidebar-search input:focus { outline: none; border-color: var(--accent); background: #fff; caret-color: auto; box-shadow: var(--focus-ring); }
    .sidebar-search-hint { font-size: 10px; color: var(--muted); padding: 2px 14px 0; text-align: center; }
    .sidebar-nav { flex: 1; overflow-y: auto; padding: 6px 0; }
    .sidebar-nav a {
      display: flex; align-items: center; gap: 10px; padding: 9px 12px; margin: 2px 8px;
      text-decoration: none; color: var(--muted); font-size: 13.5px; font-weight: 500;
      transition: background .15s, color .15s, box-shadow .15s; border-radius: 8px;
      position: relative;
    }
    .sidebar-nav a:hover { background: rgba(16, 24, 40, 0.05); color: var(--text); }
    .sidebar-nav a.active { background: rgba(15, 108, 189, 0.10); color: var(--accent); font-weight: 600; box-shadow: inset 3px 0 0 var(--accent); }
    .sidebar-nav a.active .ico { color: var(--accent); }
    .sidebar.collapsed .sidebar-nav a { justify-content: center; padding: 10px 0; margin: 2px 8px; gap: 0; }
    .sidebar-footer {
      padding: 8px; border-top: 1px solid var(--line);
      display: flex; align-items: center; justify-content: space-between; gap: 4px;
    }
    .sidebar.collapsed .sidebar-footer { flex-direction: column; gap: 2px; padding: 8px 0; }

    /* main area */
    .main { flex: 1; margin-left: 230px; padding: 26px 28px 44px; transition: margin-left .22s var(--ease); min-width: 0; }
    .main.expanded { margin-left: 64px; }
    .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(280px, 1fr)); gap: 16px; }
    .card {
      background: var(--card);
      -webkit-backdrop-filter: blur(18px);
      backdrop-filter: blur(18px);
      border: 1px solid var(--line);
      border-radius: 16px;
      padding: 18px 20px;
      box-shadow: var(--shadow-sm);
      min-width: 0;
      overflow-x: auto;
      transition: box-shadow .2s var(--ease), border-color .2s var(--ease);
    }
    .card h2 { margin: 0 0 10px; font-size: 17px; font-weight: 650; letter-spacing: -0.2px; }
    .meta { display: flex; gap: 10px; flex-wrap: wrap; margin: 8px 0 0; color: var(--muted); font-size: 13px; }
    label { display: block; margin: 10px 0 4px; font-size: 12.5px; font-weight: 600; color: var(--muted); }
    input, textarea, select {
      width: 100%;
      max-width: 100%;
      border: 1px solid var(--line);
      border-radius: 8px;
      padding: 8px 10px;
      font: inherit;
      font-size: 14px;
      background: var(--card-solid);
      color: var(--text);
      transition: border-color .15s, box-shadow .15s, background .15s;
    }
    input:hover, textarea:hover, select:hover { border-color: var(--line-strong); }
    input:focus-visible, textarea:focus-visible, select:focus-visible,
    input:focus, textarea:focus, select:focus { outline: none; border-color: var(--accent); box-shadow: var(--focus-ring); }
    textarea { min-height: 100px; resize: vertical; }
    /* Selects: replace the native arrow with a consistent chevron. */
    select {
      -webkit-appearance: none; appearance: none;
      padding-right: 30px;
      background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='12' height='12' viewBox='0 0 24 24' fill='none' stroke='%235f6874' stroke-width='2.4' stroke-linecap='round' stroke-linejoin='round'%3E%3Cpath d='m6 9 6 6 6-6'/%3E%3C/svg%3E");
      background-repeat: no-repeat;
      background-position: right 9px center;
      cursor: pointer;
    }
    /* Checkboxes and radios: drawn in CSS so they look the same everywhere
       instead of inheriting the browser's native control. */
    input[type="checkbox"], input[type="radio"] {
      -webkit-appearance: none; appearance: none;
      flex: 0 0 auto;
      width: 18px !important; height: 18px !important;
      margin: 0 !important;
      padding: 0;
      border: 1.5px solid rgba(16, 24, 40, 0.30);
      border-radius: 5px;
      background: #fff;
      display: inline-block;
      position: relative;
      vertical-align: -0.2em;
      cursor: pointer;
      transition: background .12s, border-color .12s, box-shadow .12s;
    }
    input[type="radio"] { border-radius: 50%; }
    input[type="checkbox"]:hover, input[type="radio"]:hover { border-color: var(--accent); }
    input[type="checkbox"]:checked { background: var(--accent); border-color: var(--accent); }
    input[type="checkbox"]:checked::after {
      content: ""; position: absolute; left: 5px; top: 1px;
      width: 5px; height: 10px;
      border: solid #fff; border-width: 0 2px 2px 0;
      transform: rotate(45deg);
    }
    input[type="radio"]:checked { border-color: var(--accent); }
    input[type="radio"]:checked::after {
      content: ""; position: absolute; inset: 3px; border-radius: 50%; background: var(--accent);
    }
    input[type="checkbox"]:focus-visible, input[type="radio"]:focus-visible {
      outline: none; box-shadow: var(--focus-ring);
    }
    /* Toggle switches: a checkbox inside a label.switch. */
    .switch > input[type="checkbox"] {
      width: 38px !important; height: 22px !important;
      border-radius: 999px;
      border: 1px solid transparent;
      background: rgba(16, 24, 40, 0.20);
    }
    .switch > input[type="checkbox"]:hover { background: rgba(16, 24, 40, 0.28); }
    .switch > input[type="checkbox"]::after {
      content: ""; position: absolute; left: 2px; top: 2px;
      width: 16px; height: 16px; border-radius: 50%;
      background: #fff; border: 0; transform: none;
      box-shadow: 0 1px 3px rgba(16, 24, 40, 0.28);
      transition: transform .18s var(--ease);
    }
    .switch > input[type="checkbox"]:checked { background: var(--accent); border-color: transparent; }
    .switch > input[type="checkbox"]:checked::after { transform: translateX(16px); border: 0; }
    fieldset { border: 1px solid var(--line); border-radius: 14px; padding: 14px 16px; margin: 0 0 14px; background: rgba(255, 255, 255, 0.42); }
    legend { padding: 0 8px; font-weight: 600; }
    /* Button system: calm, airy surfaces with a fresh ocean-blue accent.
       The base is a neutral action; semantic variants carry the tone and the
       size modifiers keep toolbars, tables and forms visually consistent. */
    button, .btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      min-height: 34px;
      margin-top: 10px;
      padding: 7px 14px;
      border: 1px solid var(--btn-line);
      border-radius: 10px;
      background: var(--btn-neutral-bg);
      color: var(--btn-neutral-fg);
      font: inherit;
      font-size: 13px;
      font-weight: 600;
      line-height: 1.2;
      letter-spacing: .005em;
      white-space: nowrap;
      text-decoration: none;
      cursor: pointer;
      box-shadow: 0 1px 2px rgba(16, 24, 40, 0.04);
      transition: background .16s var(--ease), border-color .16s var(--ease), color .16s var(--ease), box-shadow .16s var(--ease), transform .12s var(--ease);
    }
    a.btn { margin-top: 0; }
    button .ico, .btn .ico { width: 16px; height: 16px; }
    button .ico-inline, .btn .ico-inline { margin-right: 0; vertical-align: middle; }
    button:focus-visible, .btn:focus-visible { outline: none; box-shadow: var(--btn-focus-ring); }
    button:disabled { opacity: .48; cursor: not-allowed; box-shadow: none; }
    .btn:hover:not(:disabled) {
      background: #ffffff; border-color: rgba(18, 134, 164, 0.30); color: var(--btn-secondary-fg);
      box-shadow: 0 3px 10px rgba(18, 116, 146, 0.10); transform: translateY(-1px); text-decoration: none;
    }
    .btn:active:not(:disabled) { transform: translateY(0) scale(.97); box-shadow: 0 1px 2px rgba(16, 24, 40, 0.06); }
    .btn-primary {
      color: #fff;
      background: linear-gradient(135deg, var(--btn-primary-start) 0%, var(--btn-primary-end) 100%);
      border-color: rgba(13, 100, 137, 0.30);
      box-shadow: 0 2px 6px rgba(15, 111, 139, 0.20), inset 0 1px 0 rgba(255, 255, 255, 0.18);
    }
    .btn-primary:hover:not(:disabled) {
      color: #fff;
      background: linear-gradient(135deg, var(--btn-primary-hover-start) 0%, var(--btn-primary-hover-end) 100%);
      border-color: rgba(13, 100, 137, 0.38);
      box-shadow: 0 4px 12px rgba(15, 111, 139, 0.24), inset 0 1px 0 rgba(255, 255, 255, 0.22);
    }
    .btn-secondary {
      color: var(--btn-secondary-fg);
      background: var(--btn-secondary-bg);
      border-color: var(--btn-secondary-line);
      box-shadow: none;
    }
    .btn-secondary:hover:not(:disabled) {
      color: #095b70;
      background: var(--btn-secondary-hover);
      border-color: rgba(18, 134, 164, 0.30);
      box-shadow: 0 3px 9px rgba(18, 128, 150, 0.10);
    }
    .btn-neutral { color: var(--btn-neutral-fg); background: var(--btn-neutral-bg); border-color: var(--btn-line); }
    .btn-danger {
      color: var(--btn-danger-fg);
      background: var(--btn-danger-bg);
      border-color: var(--btn-danger-line);
      box-shadow: none;
    }
    .btn-danger:hover:not(:disabled) {
      color: #9e3022;
      background: var(--btn-danger-hover);
      border-color: rgba(196, 43, 28, 0.26);
      box-shadow: 0 3px 9px rgba(178, 58, 44, 0.08);
    }
    .btn-ghost {
      color: #5a6b7c;
      background: transparent;
      border-color: transparent;
      box-shadow: none;
    }
    .btn-ghost:hover:not(:disabled) {
      color: var(--btn-secondary-fg);
      background: var(--btn-secondary-bg);
      border-color: transparent;
      box-shadow: none;
    }
    .btn-sm { min-height: 28px; padding: 4px 10px; border-radius: 8px; font-size: 12px; gap: 5px; }
    .btn-sm .ico { width: 15px; height: 15px; }
    .btn-xs { min-height: 26px; padding: 2px 8px; border-radius: 8px; font-size: 11.5px; gap: 4px; }
    .btn-xs .ico { width: 14px; height: 14px; }
    .btn-icon { width: 30px; height: 30px; min-height: 0; padding: 0; margin: 0; border-radius: 9px; font-size: 14px; gap: 0; }
    .btn-icon.btn-sm { width: 27px; height: 27px; border-radius: 8px; }
    .btn-icon.btn-xs { width: 24px; height: 24px; border-radius: 7px; }
    .btn-icon:hover:not(:disabled) { transform: none; }
    .btn-icon:active:not(:disabled) { transform: scale(.94); }
    .btn-lg { min-height: 40px; padding: 10px 22px; border-radius: 12px; font-size: 14px; gap: 7px; }
    .btn-pill { border-radius: 999px; padding-left: 22px; padding-right: 22px; }
    .btn-configured:disabled {
      opacity: .72; cursor: default; color: var(--muted);
      background: transparent; border-color: var(--line); box-shadow: none;
    }
    .btn-pagination { min-width: 32px; padding-left: 8px; padding-right: 8px; margin: 0; }
    .btn-pagination.is-current:disabled {
      opacity: 1; cursor: default; color: var(--btn-secondary-fg);
      background: var(--btn-secondary-bg); border-color: var(--btn-secondary-line); box-shadow: none;
    }
    .page-ellipsis { padding: 0 4px; color: var(--muted); font-size: 12px; }
    .page-total { font-size: 11px; color: var(--muted); margin-left: 8px; }
    /* Search-result chips share the light, pill-shaped filter language of the
       discover page. State is carried by .active, never by inline colours. */
    .filter-bar { display: flex; flex-direction: column; gap: 6px; margin-bottom: 10px; }
    .filter-row { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; }
    .filter-chip {
      display: inline-flex; align-items: center; padding: 4px 11px; border-radius: 999px;
      border: 1px solid var(--btn-line); background: rgba(255, 255, 255, 0.62);
      color: var(--muted); font-size: 11.5px; line-height: 1.35; font-weight: 500;
      white-space: nowrap; cursor: pointer; user-select: none;
      transition: background .15s var(--ease), color .15s var(--ease), border-color .15s var(--ease), box-shadow .15s var(--ease);
    }
    .filter-chip:hover { background: #fff; border-color: rgba(18, 134, 164, 0.30); color: var(--btn-secondary-fg); }
    .filter-chip.active {
      background: var(--btn-secondary-bg); border-color: var(--btn-secondary-line);
      color: var(--btn-secondary-fg); font-weight: 600;
      box-shadow: inset 0 0 0 1px rgba(18, 134, 164, 0.06);
    }
    .filter-chip.filter-chip-rss { margin-left: auto; color: var(--btn-secondary-fg); background: var(--btn-secondary-bg); border-color: var(--btn-secondary-line); font-weight: 600; }
    .filter-chip.filter-chip-rss:hover { background: var(--btn-secondary-hover); border-color: rgba(18, 134, 164, 0.30); }
    .hint { color: var(--muted); font-size: 12px; margin-top: 6px; line-height: 1.55; }
    /* Settings page: the save action is a floating icon button that is only
       shown while the form differs from what was rendered. It sits at the
       bottom-left of the content area, following the sidebar width. */
    .settings-save-fab {
      position: fixed; left: 88px; bottom: 24px; z-index: 70;
      width: 52px; height: 52px; min-height: 0; padding: 0; margin: 0; gap: 0; line-height: 1;
      display: none; align-items: center; justify-content: center;
      border-radius: 17px; color: var(--btn-primary-end);
      background: rgba(255, 255, 255, 0.92);
      -webkit-backdrop-filter: blur(14px) saturate(150%);
      backdrop-filter: blur(14px) saturate(150%);
      border: 1px solid rgba(15, 127, 155, 0.18);
      box-shadow: 0 10px 26px rgba(16, 112, 138, 0.16), 0 2px 6px rgba(16, 24, 40, 0.06), inset 0 1px 0 #fff;
      transition: left .22s var(--ease), transform .16s var(--ease), box-shadow .16s var(--ease), color .15s, background .15s, border-color .15s;
    }
    .settings-save-fab.show { display: inline-flex; animation: settings-fab-in .2s var(--ease); }
    .settings-save-fab:hover:not(:disabled) {
      color: #fff;
      background: linear-gradient(135deg, var(--btn-primary-start) 0%, var(--btn-primary-end) 100%);
      border-color: rgba(255, 255, 255, 0.78);
      transform: translateY(-2px);
      box-shadow: 0 14px 30px rgba(17, 126, 150, 0.28), 0 0 0 5px rgba(22, 154, 179, 0.10);
    }
    .settings-save-fab:active:not(:disabled) { transform: translateY(0) scale(.96); }
    .settings-save-fab:focus-visible { outline: none; box-shadow: var(--btn-focus-ring), 0 10px 26px rgba(16, 112, 138, 0.18); }
    .settings-save-fab .ico { width: 23px; height: 23px; stroke-width: 1.9; }
    .main:not(.expanded) .settings-save-fab { left: 254px; }
    @keyframes settings-fab-in { from { opacity: 0; transform: translateY(8px) scale(.96); } to { opacity: 1; transform: translateY(0) scale(1); } }
    .settings-system-grid {
      display: grid; gap: 12px 16px; align-items: start;
      grid-template-columns: minmax(220px, 1.35fr) minmax(240px, 1.1fr) minmax(140px, .55fr);
    }
    .settings-field { min-width: 0; }
    .settings-field > label:first-child { margin: 0 0 4px; line-height: 1.45; min-height: 18px; }
    .settings-field input, .settings-field select { margin: 0; }
    .settings-check-hint {
      display: flex; align-items: flex-start; gap: 6px; margin: 7px 0 0;
      font-size: 12px; font-weight: 400; line-height: 1.45; color: var(--muted); cursor: pointer;
    }
    .settings-system-actions {
      display: flex; align-items: center; gap: 10px 14px; flex-wrap: wrap;
      margin-top: 14px; padding-top: 12px; border-top: 1px solid var(--line);
    }
    .settings-system-actions > button { flex: 0 0 auto; margin: 0; padding: 6px 14px; font-size: 13px; }
    .settings-update-status { flex: 1 1 240px; min-width: 0; font-size: 12px; color: var(--muted); line-height: 1.5; }
    .settings-system-actions .switch {
      display: flex; align-items: center; gap: 6px; cursor: pointer;
      font-size: 13px; margin: 0 0 0 auto; white-space: nowrap;
    }
    .settings-footer {
      display: flex; align-items: center; justify-content: space-between; gap: 12px; flex-wrap: wrap;
      margin-top: 14px; padding-top: 12px; border-top: 1px solid var(--line);
    }
    .settings-footer .hint { margin: 0; }
    .settings-footer button { margin: 0; }
    @media (max-width: 980px) {
      .settings-system-grid { grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); }
      .settings-field-timezone { grid-column: 1 / -1; }
    }
    @media (max-width: 680px) {
      .settings-system-grid { grid-template-columns: minmax(0, 1fr); }
      .settings-field-timezone { grid-column: auto; }
      .settings-system-actions .switch { margin-left: 0; }
      .main:not(.expanded) .settings-save-fab { left: 88px; }
    }
    .status { margin-bottom: 12px; padding: 10px 14px; border-radius: 10px; background: rgba(255, 255, 255, 0.65); border: 1px solid var(--line); font-size: 14px; }
    .ok { color: var(--accent-2); }
    .err { color: var(--danger); }
    code { background: rgba(16, 24, 40, 0.055); color: #384252; padding: 2px 6px; border-radius: 6px; font-size: 12.5px; font-family: "Cascadia Code", "SF Mono", Consolas, monospace; }
    .footer { margin-top: 14px; color: var(--muted); font-size: 12px; }
    a { color: var(--accent); text-decoration: none; }
    a:hover { text-decoration: underline; }
    a:focus-visible { outline: none; border-radius: 4px; box-shadow: var(--focus-ring); }

    /* full-width panels */
    .panel { margin-top: 16px; }
    .panel h2 { font-size: 17px; margin: 0 0 8px; }

    /* tables */
    .tbl { width: 100%; border-collapse: collapse; font-size: 13px; }
    .tbl th, .tbl td { padding: 9px 10px; text-align: left; border-bottom: 1px solid var(--line); vertical-align: middle; }
    .tbl thead th { color: var(--muted); font-size: 12px; font-weight: 600; white-space: nowrap; letter-spacing: .01em; }
    .tbl tbody tr { transition: background .12s; }
    .tbl tbody tr:hover { background: rgba(15, 108, 189, 0.045); }
    .tbl tbody tr:last-child td { border-bottom: 0; }
    .tbl td { word-break: break-all; }
    .row-done { opacity: 0.6; }
    .row-failed { background: rgba(196, 43, 28, 0.055); }
    .row-running { background: rgba(13, 148, 136, 0.06); }
    .badge {
      display: inline-block;
      padding: 2px 8px;
      border-radius: 999px;
      font-size: 11px;
      font-weight: 600;
    }
    .badge-done { background: #dcfce7; color: #166534; }
    .badge-failed { background: #fee2e2; color: #991b1b; }
    .badge-running { background: #dbeafe; color: #1e40af; }
    .badge-waiting { background: #f1f3f5; color: #475569; }

    /* log */
    .log-panel {
      background: linear-gradient(180deg, #0f172a, #111827);
      color: #e2e8f0;
      border-radius: 12px;
      padding: 14px 16px;
      font-family: "Cascadia Code", "SF Mono", "Fira Code", Consolas, monospace;
      font-size: 12px;
      line-height: 1.6;
      max-height: 440px;
      overflow-y: auto;
      white-space: pre-wrap;
      word-break: break-all;
      box-shadow: inset 0 1px 0 rgba(255, 255, 255, 0.04);
    }
    .log-panel::-webkit-scrollbar { width: 6px; }
    .log-panel::-webkit-scrollbar-thumb { background: #334155; border-radius: 3px; }
    .log-clear-marker {
      display: block; padding: 4px 0; color: #f59e0b; font-size: 11px;
      border-top: 1px dashed #f59e0b; border-bottom: 1px dashed #f59e0b;
      margin: 4px 0; text-align: center;
    }
    .breadcrumb { display: flex; flex-wrap: wrap; align-items: center; gap: 0; margin-bottom: 10px; font-size: 13px; }
    .crumb { color: var(--accent); text-decoration: none; }
    .crumb:hover { text-decoration: underline; }
    .crumb-sep { color: var(--muted); margin: 0 4px; }
    .fs-tbl td.muted { color: var(--muted); font-size: 12px; }
    .fs-tbl td.mono { font-family: "Cascadia Code", Consolas, monospace; font-size: 11px; }
    /* Search result table: the short numeric columns must stay on one line;
       only the title column is allowed to wrap. */
    #search-results td:nth-child(1), #search-results td:nth-child(3), #search-results td:nth-child(4),
    #search-results td:nth-child(5), #search-results td:nth-child(6), #search-results td:nth-child(7) {
      white-space: nowrap; word-break: normal;
    }
    /* Sortable search-result headers: a click cycles desc/asc/none. */
    .tbl th.sort-th { cursor: pointer; user-select: none; white-space: nowrap; transition: color .12s; }
    .tbl th.sort-th:hover { color: var(--accent); }
    .tbl th.sort-th .sort-arrow { display: inline-block; margin-left: 3px; font-size: 10px; color: var(--accent); }
    .tbl th.sort-th.sort-on { color: var(--accent); }
    /* Entry-type icons: a fixed column so names line up regardless of icon
       shape, vertically centred with the row text. */
    .fs-tbl td.fs-icon { width: 28px; color: var(--muted); vertical-align: middle; }
    .fs-tbl td.fs-icon .ico { width: 19px; height: 19px; }
    .fs-tbl tr:hover td.fs-icon { color: var(--accent); }
    .topbar { display: flex; align-items: center; gap: 12px; margin-bottom: 18px; }
    .topbar-msg { flex: 1; font-size: 13px; color: var(--muted); padding: 8px 14px; background: rgba(255, 255, 255, 0.62); border: 1px solid var(--line); border-radius: 10px; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
    .topbar-msg.ok { color: #0b5d4a; border-color: rgba(13, 148, 136, 0.28); background: rgba(236, 253, 245, 0.82); }
    .topbar-msg.err { color: var(--danger); border-color: rgba(196, 43, 28, 0.25); background: rgba(254, 242, 242, 0.86); }
    /* Footer links carry an icon plus a label, so they follow the same rules as
       the nav entries rather than the old text-only styling. */
    .logout-text {
      display: flex; align-items: center; justify-content: flex-start; gap: 8px; width: 100%;
      min-height: 0; margin: 0; padding: 8px 10px; border: 0; border-radius: 8px;
      background: transparent; box-shadow: none;
      color: var(--muted); text-decoration: none; font-size: 13px; font-weight: 500; line-height: 1.4; white-space: nowrap;
      transition: background .15s, color .15s;
    }
    .logout-text:hover { background: var(--btn-secondary-bg); color: var(--btn-secondary-fg); }
    .sidebar.collapsed .logout-text { justify-content: center; padding: 8px 0; gap: 0; }

    /* search modal */
    .smodal-overlay { display: none; position: fixed; inset: 0; background: rgba(15, 23, 42, 0.38); -webkit-backdrop-filter: blur(6px); backdrop-filter: blur(6px); z-index: 100; justify-content: center; align-items: flex-start; padding-top: 40px; }
    .smodal-overlay.active { display: flex; }
    .smodal-card {
      background: var(--card-solid); border-radius: 18px; padding: 24px;
      width: 92%; max-width: 900px; max-height: 85vh; overflow-y: auto;
      box-shadow: var(--shadow-md);
    }
    .smodal-card h2 { margin-top: 0; }

    /* Modals: the same acrylic language as the rest of the chrome. */
    #g-modal, #sub-form { background: rgba(15, 23, 42, 0.42) !important; -webkit-backdrop-filter: blur(8px); backdrop-filter: blur(8px); }
    #g-modal > div, #sub-form > div { border-radius: 18px !important; box-shadow: var(--shadow-md) !important; border: 1px solid rgba(255, 255, 255, 0.7); }

    /* Motion: respect users who ask for less of it. */
    @media (prefers-reduced-motion: reduce) {
      * { animation-duration: .01ms !important; transition-duration: .01ms !important; scroll-behavior: auto !important; }
      .settings-save-fab.show { animation: none; }
    }
  </style>
  <script>
    // ICO returns the markup for an icon so JavaScript-built HTML uses the same
    // icon set as the templates.
    //
    // Rows and modals are assembled as strings at runtime, where a template
    // helper is unavailable; without this they would keep the emoji the rest of
    // the panel has moved away from.
    var _icoPaths={
      play:'<path d="M7.5 5.5v13l11-6.5-11-6.5Z"/>',
      files:'<path d="M3 7.5A2 2 0 0 1 5 5.5h4l2 2.5h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/>',
      warning:'<path d="M12 4.5 21 19.5H3L12 4.5Z"/><path d="M12 10v4"/><circle cx="12" cy="16.6" r="0.9" fill="currentColor" stroke="none"/>',
      film:'<rect x="3" y="4.5" width="18" height="15" rx="2"/><path d="M7.5 4.5v15"/><path d="M16.5 4.5v15"/><path d="M3 9.5h4.5M16.5 9.5H21"/><path d="M3 14.5h4.5M16.5 14.5H21"/>',
      tv:'<rect x="3" y="7.5" width="18" height="12" rx="2"/><path d="m8 3.5 4 4 4-4"/>',
      search:'<circle cx="11" cy="11" r="7"/><path d="m20 20-3.5-3.5"/>',
      loading:'<path d="M12 3.5a8.5 8.5 0 1 0 8.5 8.5"/>'
    };
    function ICO(name,spin){
      var p=_icoPaths[name];
      if(!p)return '';
      return '<svg class="ico'+(spin?' ico-inline ico-spin':'')+'" viewBox="0 0 24 24" fill="none" '+
        'stroke="currentColor" stroke-width="1.75" stroke-linecap="round" '+
        'stroke-linejoin="round" aria-hidden="true">'+p+'</svg>';
    }

    // escHTML escapes a value before it is concatenated into innerHTML.
    //
    // It lives here, in the first script block, rather than next to the webhook
    // code that first needed it: pages call it while their own script runs, and
    // a definition further down the document is not available yet. The genre
    // chips on the discover page failed exactly that way — loadTrendingGenres()
    // ran before this function was declared, threw a ReferenceError, and left
    // the filter row empty.
    function escHTML(s){
      return String(s==null?'':s).replace(/[&<>"']/g,function(c){
        return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c];
      });
    }

    // safeHref returns the URL only when it uses an allowed scheme. It is used
    // before a value is written into an href/data attribute; escHTML is still
    // applied afterwards so quotes cannot break out of the attribute.
    function safeHref(u){
      u=String(u==null?'':u).trim();
      return /^(https?:\/\/|magnet:\?)/i.test(u)?u:'';
    }

    // safePosterURL only accepts TMDB image paths; the server builds the prefix.
    function safePosterURL(u){
      u=String(u==null?'':u);
      return /^https:\/\/image\.tmdb\.org\/t\/p\/[A-Za-z0-9_\-./]+$/.test(u)?u:'';
    }

    // tmdbCardInnerHTML renders one TMDB card. Every upstream-derived string is
    // escaped; media_type is reduced to a known enum and id to an integer, so
    // neither can break the inline onclick attribute.
    function tmdbCardInnerHTML(it){
      var mt=it.media_type==='movie'?'movie':'tv';
      var title=escHTML(it.title||'');
      var year=escHTML(it.year||'');
      var poster=safePosterURL(it.poster);
      var posterHTML=poster
        ?'<img class="tmdb-poster" src="'+escHTML(poster)+'" alt="'+title+'" loading="lazy" onerror="this.parentElement.innerHTML=\'<div class=&#34;tmdb-poster-placeholder&#34;>\'+ICO(\'film\')+\'</div>\'">'
        :'<div class="tmdb-poster-placeholder">'+ICO(mt==='movie'?'film':'tv')+'</div>';
      return '<div class="tmdb-poster-wrap">'+posterHTML
        +'<div class="tmdb-card-overlay"><div class="tmdb-card-title">'+title+'</div><div class="tmdb-card-year">'+year+'</div></div></div>'
        +'<div class="tmdb-card-type">'+(mt==='movie'?'{{index .T "media_movie"}}':'{{index .T "media_tv"}}')+'</div>';
    }

    function tmdbCardHTML(it){
      var mt=it.media_type==='movie'?'movie':'tv';
      var id=parseInt(it.id,10)||0;
      return '<div class="tmdb-card" onclick="selectTMDB(\''+mt+'\','+id+')" data-type="'+mt+'" data-id="'+id+'">'
        +tmdbCardInnerHTML(it)+'</div>';
    }

    // openSubForm shows the add-subscription dialog.
    //
    // Two callers with different needs: the "+ RSS" chip on the search page
    // subscribes the current search, so it passes a prefilled internal URL and
    // name; the button on the subscriptions page adds an arbitrary feed, so it
    // passes empty values and the user types their own address.
    //
    // Pass null (not "") for url to leave the field empty rather than clearing
    // it, so a caller can prefill only part of the form.
    function openSubForm(url, name){
      var sf=document.getElementById('sub-form');
      if(!sf)return;
      document.getElementById('sub-query').value = name || '';
      document.getElementById('sub-name').value = name || '';
      document.getElementById('sub-url').value = url || '';
      sf.style.display='flex';
      // Focus the address field when starting blank: that is the one the user
      // came here to fill in.
      if(!url){
        var input=document.getElementById('sub-url');
        if(input)input.focus();
      }
    }
    var modalCb=null;
    function showModal(title,body,buttons){
      document.getElementById('g-modal-title').textContent=title;
      document.getElementById('g-modal-body').innerHTML=body;
      var btns=document.getElementById('g-modal-btns');
      btns.innerHTML='';
      (buttons||[{text:'{{index .T "confirm_btn"}}',cls:'btn-primary',cb:function(){closeModal()}}]).forEach(function(b){
        var btn=document.createElement('button');
        btn.textContent=b.text;btn.className='btn '+(b.cls||'btn-neutral');btn.style.margin='0';
        if(b.id)btn.id=b.id;
        btn.onclick=function(){if(b.cb)b.cb();};
        btns.appendChild(btn);
      });
      document.getElementById('g-modal').style.display='flex';
    }
    function closeModal(){document.getElementById('g-modal').style.display='none';modalCb=null;}
    function alertModal(msg){showModal('',escHTML(msg),[{text:'OK',cls:'btn-primary',cb:function(){closeModal()}}]);}
    async function confirmAsync(msg){return new Promise(function(resolve){showModal('',escHTML(msg),[{text:'Cancel',cls:'btn-neutral',cb:function(){closeModal();resolve(false);}},{text:'OK',cls:'btn-primary',cb:function(){closeModal();resolve(true);}}]);});}
    async function promptModal(title,label,defaultValue){return new Promise(function(resolve){var dv=(defaultValue||'').replace(/&/g,'&amp;').replace(/"/g,'&quot;').replace(/</g,'&lt;').replace(/>/g,'&gt;');var body='<div style="margin-bottom:6px;font-size:13px;color:var(--muted);">'+label+'</div><input id="g-modal-input" style="width:100%;padding:8px;border:1px solid var(--line);border-radius:6px;font-size:14px;box-sizing:border-box;" value="'+dv+'" onkeydown="if(event.key===&quot;Enter&quot;)document.getElementById(&quot;g-modal-btn-ok&quot;).click()" autofocus>';showModal(title,body,[{text:'Cancel',cls:'btn-neutral',cb:function(){closeModal();resolve(null);}},{text:'OK',cls:'btn-primary',id:'g-modal-btn-ok',cb:function(){var v=document.getElementById('g-modal-input').value.trim();closeModal();resolve(v);}}]);});}
    function openSearchModal(){
      var m=document.getElementById('search-modal');
      if(m)m.classList.add('active');
      var q=document.getElementById('search-q');
      if(q)q.focus();
    }
    function closeSearchModal(){
      var m=document.getElementById('search-modal');
      if(m)m.classList.remove('active');
    }
    // The sidebar starts collapsed as an icon rail. The choice is remembered so
    // navigating between pages does not keep re-expanding it.
    function applySidebarState(collapsed){
      var sb=document.getElementById('sidebar');
      var mn=document.getElementById('main');
      if(sb){ sb.classList.toggle('collapsed',collapsed); }
      if(mn){ mn.classList.toggle('expanded',collapsed); }
    }
    function toggleSidebar(){
      var sb=document.getElementById('sidebar');
      var isRailed=sb?sb.classList.contains('collapsed'):true;
      var next=!isRailed; // expand if railed, rail if expanded
      applySidebarState(next);
      try{ localStorage.setItem('sidebar-railed',next?'1':'0'); }catch(e){}
    }
    (function(){
      // This runs from <head>, before #sidebar exists, so the DOM has to be
      // ready first: calling getElementById here would return null and the saved
      // state would never be applied.
      function restore(){
        var railed=true;
        try{
          var v=localStorage.getItem('sidebar-railed');
          // Default to the rail: it keeps every destination visible without
          // taking 230px of a narrow screen.
          if(v==='0')railed=false;
        }catch(e){}
        applySidebarState(railed);
      }
      if(document.readyState==='loading'){
        document.addEventListener('DOMContentLoaded',restore);
      }else{
        restore();
      }
    })();
    async function restartServer(){
      if(!(await confirmAsync('{{index .T "confirm_restart"}}')))return;
      try{
        var r=await fetch('/settings/restart',{method:'POST'});
        var j=await r.json();
        if(j.ok){alertModal('{{index .T "restarting"}}');}
        else{alertModal('{{index .T "restart_failed"}}'+j.msg);}
      }catch(e){alertModal('{{index .T "restart_req_failed"}}'+e.message);}
    }
    function switchLang(lang){
      fetch('/api/lang',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:'lang='+lang}).then(function(){location.reload();});
    }
  </script>
</head>
<body>
  <!-- left sidebar -->
  <div class="sidebar collapsed" id="sidebar">
    <!-- Header: the collapse button sits left of the title, and stays in the
         same place in both states so the control does not move under the
         pointer. Only the title and the language control change. -->
    <div class="sidebar-head">
      <button class="sidebar-toggle-btn" type="button" onclick="toggleSidebar()"
        title="{{index .T "toggle_sidebar"}}" aria-label="{{index .T "toggle_sidebar"}}">{{svgIcon "menu"}}</button>
      <span class="sidebar-title sidebar-label">pan-fetcher</span>
      <select class="lang-select sidebar-label" onchange="switchLang(this.value)">
        <option value="zh"{{if eq .Lang "zh"}} selected{{end}}>CN</option>
        <option value="en"{{if eq .Lang "en"}} selected{{end}}>EN</option>
      </select>
    </div>
    <div class="sidebar-search">
      <input type="text" id="quick-search-input" placeholder="{{index .T "sidebar_quick_ph"}}" value="" autocomplete="off" onfocus="location.href='/discover';this.blur()">
      <div class="sidebar-search-hint">{{ico "tmdb"}}{{index .T "sidebar_tmdb_discover"}}</div>
    </div>
    <div class="sidebar-nav">
      <a href="/"{{if or (eq .Page "home") (eq .Page "")}} class="active"{{end}} title="{{navTitle $.Lang "dashboard"}}">{{navIcon "dashboard"}}{{navText $.Lang "dashboard"}}</a>
      <a href="/tasks"{{if eq .Page "tasks"}} class="active"{{end}} title="{{navTitle $.Lang "home"}}">{{navIcon "home"}}{{navText $.Lang "home"}}</a>
      <a href="/search"{{if eq .Page "search"}} class="active"{{end}} title="{{navTitle $.Lang "indexer_search"}}">{{navIcon "indexer_search"}}{{navText $.Lang "indexer_search"}}</a>
      <a href="/indexers"{{if eq .Page "indexers"}} class="active"{{end}} title="{{navTitle $.Lang "indexers"}}">{{navIcon "indexers"}}{{navText $.Lang "indexers"}}</a>
      <a href="/fs"{{if eq .Page "fs"}} class="active"{{end}} title="{{navTitle $.Lang "files"}}">{{navIcon "files"}}{{navText $.Lang "files"}}</a>
      <a href="/subs"{{if eq .Page "subs"}} class="active"{{end}} title="{{navTitle $.Lang "subs"}}">{{navIcon "subs"}}{{navText $.Lang "subs"}}</a>
      <a href="/log"{{if eq .Page "log"}} class="active"{{end}} title="{{navTitle $.Lang "runtime_log"}}">{{navIcon "runtime_log"}}{{navText $.Lang "runtime_log"}}</a>
      <a href="/settings"{{if eq .Page "settings"}} class="active"{{end}} title="{{navTitle $.Lang "settings"}}">{{navIcon "settings"}}{{navText $.Lang "settings"}}</a>
    </div>
    <div class="sidebar-footer">
      <form action="/logout" method="post" style="display:inline;margin:0;">
        <button type="submit" class="logout-text" title="{{navTitle $.Lang "logout"}}">{{navIcon "logout"}}{{navText $.Lang "logout"}}</button>
      </form>
      <a href="/about" class="logout-text" title="{{navTitle $.Lang "about"}}">{{navIcon "about"}}{{navText $.Lang "about"}}</a>
    </div>
  </div>

  <!-- main content -->
  <div class="main expanded" id="main">
    <div class="topbar">
      {{if .Error}}<div class="topbar-msg err">{{.Error}}</div>
      {{else if .Message}}<div class="topbar-msg ok">{{.Message}}</div>
      {{else}}<div class="topbar-msg">{{index .T "announcement"}}</div>
      {{end}}
    </div>

    {{if or (eq .Page "home") (eq .Page "")}}
    <!-- dashboard -->
    <!-- Runtime issues: unresolved problems (failed subscriptions, expired 115
         login, dead upstream indexer, rejected notifications) surfaced here so
         they are visible without reading the log. Each can be dismissed; a
         problem that is still happening is raised again on the next failure. -->
    {{if .Issues}}
    <div class="card panel" id="runtime-issues" style="margin-bottom:16px;border-left:4px solid var(--danger);">
      <div style="display:flex;justify-content:space-between;align-items:center;gap:10px;flex-wrap:wrap;">
        <h3 style="margin:0;">{{ico "warning"}} {{index .T "issue_panel_title"}} ({{len .Issues}})</h3>
        <form method="post" action="/issues/dismiss" style="margin:0;">
          <input type="hidden" name="all" value="1">
        <button type="submit" class="btn btn-neutral btn-sm" style="margin:0;">{{index .T "issue_panel_clear_all"}}</button>
        </form>
      </div>
      {{range .Issues}}
      <div class="runtime-issue" data-key="{{.Key}}" style="display:flex;justify-content:space-between;align-items:flex-start;gap:10px;padding:8px 0;border-bottom:1px solid var(--line);">
        <div style="min-width:0;flex:1;">
          <div class="issue-title" style="font-size:13px;font-weight:600;{{if eq .Severity "error"}}color:var(--danger);{{else}}color:var(--warn);{{end}}">{{.Title}}</div>
          {{if .Detail}}<div style="font-size:12px;color:var(--muted);word-break:break-all;white-space:pre-wrap;margin-top:2px;">{{.Detail}}</div>{{end}}
          <div style="font-size:11px;color:var(--muted);margin-top:2px;">{{printf (index $.T "issue_panel_times") .Count .LastSeenText}}</div>
        </div>
        <form method="post" action="/issues/dismiss" style="margin:0;">
          <input type="hidden" name="key" value="{{.Key}}">
          <button type="submit" class="btn btn-neutral btn-xs" style="margin:0;">{{index $.T "issue_panel_dismiss"}}</button>
        </form>
      </div>
      {{end}}
    </div>
    {{end}}
    <div class="grid" style="grid-template-columns:repeat(auto-fill,minmax(180px,1fr));gap:12px;">
      <div class="card" style="text-align:center;">
        <div style="font-size:32px;font-weight:700;color:var(--accent);">{{.DashStats.TotalTasks}}</div>
        <div style="font-size:13px;color:var(--muted);margin-top:4px;">{{index .T "push_count"}}</div>
      </div>
      <div class="card" style="text-align:center;">
        <div style="font-size:32px;font-weight:700;color:var(--muted);">{{.DashStats.RssSubsActive}}/{{.DashStats.RssSubsTotal}}</div>
        <div style="font-size:13px;color:var(--muted);margin-top:4px;">{{index .T "rss_subs_short"}}</div>
      </div>
      <div class="card" style="text-align:center;">
        <div style="font-size:32px;font-weight:700;color:var(--accent-2);">{{.DashStats.ActiveIndexers}}</div>
        <div style="font-size:13px;color:var(--muted);margin-top:4px;">{{index .T "active_indexers_short"}}</div>
      </div>
      <div class="card" style="text-align:center;">
        <div style="font-size:32px;font-weight:700;color:#a78bfa;">{{.DashStats.CacheEntries}}</div>
        <div style="font-size:13px;color:var(--muted);margin-top:4px;">{{index .T "cache_entries"}}</div>
      </div>
    </div>
    <div class="card panel" style="margin-top:16px;">
      <div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:12px;">
        <div>
          <span style="font-size:13px;color:var(--muted);">{{index .T "uptime_label"}}: </span>
          <strong>{{.DashStats.Uptime}}</strong>
          {{if .HasAgent}}<span style="margin-left:12px;font-size:13px;color:var(--accent-2);">{{ico "check"}}115 {{index .T "status_connected"}}</span>{{end}}
          <span style="margin-left:12px;font-size:13px;{{if .HasPassword}}color:var(--accent-2);{{else}}color:var(--warn);{{end}}">{{if .HasPassword}}{{ico "lock"}}{{index .T "pw_set"}}{{else}}{{ico "warning"}}{{index .T "pw_not_set"}}{{end}}</span>
        </div>
      </div>
    </div>
    {{if .DashStats.RecentItems}}
    <div class="card panel" style="margin-top:16px;">
      <h3 style="margin:0 0 10px;">{{ico "plus"}}最近新增资源</h3>
      <div style="max-height:300px;overflow-y:auto;">
        {{range .DashStats.RecentItems}}
        <div style="padding:6px 0;border-bottom:1px solid var(--line);">
          <div style="font-size:13px;word-break:break-all;line-height:1.5;" title="{{.Name}}">{{.Name}}</div>
          <div style="font-size:11px;color:var(--muted);margin-top:2px;">
            <span>{{.Time}}</span>
            <span style="margin-left:6px;">[{{.Sub}}]</span>
          </div>
        </div>
        {{end}}
      </div>
    </div>
    {{end}}
    {{end}}

    <!-- offline tasks page -->
    {{if eq .Page "tasks"}}
    <div class="grid">
      <div class="card">
        <h2>{{index .T "add_magnet"}}</h2>
        <form action="/add" method="post">
          <label for="tasks">{{index .T "task_url"}}</label>
          <textarea id="tasks" name="tasks" placeholder="{{index .T "task_url_ph"}}"></textarea>
          <label for="cid">{{index .T "cid"}}</label>
          <div style="display:flex;gap:4px;">
            <input id="cid" name="cid" placeholder="{{index .T "cid_ph"}}" style="flex:1;">
            <button type="button" class="btn btn-secondary btn-sm" onclick="browseDirsFor('cid')" style="margin:0;white-space:nowrap;">{{index .T "browse_btn"}}</button>
          </div>
          <label for="savepath">{{index .T "savepath"}}</label>
          <input id="savepath" name="savepath" placeholder="{{index .T "savepath_ph"}}">
          <button type="submit" class="btn btn-primary">{{index .T "submit_task"}}</button>
        </form>
        <div class="hint">{{index .T "json_api"}} <code>POST /add</code></div>
      </div>
    </div>
    {{end}}

    <!-- cloud filesystem browser -->
    {{if eq .Page "fs"}}
    <div class="card panel">
      <h2>{{index .T "cloud_files"}}</h2>
      <div class="breadcrumb">
        {{range .FSCrumbs}}<a class="crumb" href="/fs?dir={{.ID}}">{{if eq .ID "0"}}{{index $.T "root_dir"}}{{else}}{{.Name}}{{end}}</a><span class="crumb-sep">/</span>{{end}}
      </div>
      <div style="margin-bottom:10px;">
        <button class="btn btn-primary btn-sm" onclick="fsNewFolder('{{.FSCurrentID}}')" style="margin-top:0;">{{ico "folder-plus"}}{{index .T "new_folder"}}</button>
      </div>
      {{if .FSEntries}}
      <table class="tbl fs-tbl">
        <thead><tr><th></th><th>{{index .T "name"}}</th><th>{{index .T "size"}}</th><th>ID</th><th></th></tr></thead>
        <tbody>
        {{if ne .FSCurrentID "0"}}<tr><td>{{ico "up"}}</td><td><a href="/fs?dir={{.FSParentID}}">..</a></td><td></td><td></td><td></td></tr>{{end}}
        {{range .FSEntries}}<tr>
          <td class="fs-icon">{{ico .IconKey}}</td>
          <td>{{if .IsDir}}<a href="/fs?dir={{.ID}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</td>
          <td class="muted">{{.Size}}</td>
          <td class="muted mono">{{.ID}}</td>
          <td style="white-space:nowrap;">
            <button class="btn btn-icon btn-neutral btn-sm" onclick="fsRename('{{.ID}}','{{.Name}}')" title="{{index $.T "rename"}}">{{ico "edit"}}</button>
            <button class="btn btn-icon btn-neutral btn-sm" onclick="fsMove('{{.ID}}','{{.Name}}')" title="{{index $.T "move"}}">{{ico "move"}}</button>
            <button class="btn btn-icon btn-neutral btn-sm" onclick="fsCopy('{{.ID}}','{{.Name}}')" title="{{index $.T "copy"}}">{{ico "copy"}}</button>
            <button class="btn btn-icon btn-danger btn-sm" onclick="fsDelete('{{.ID}}','{{.Name}}')" title="{{index $.T "delete"}}">{{ico "close"}}</button>
          </td>
        </tr>{{end}}
        </tbody>
      </table>
      {{else}}
      <div class="hint">{{index .T "empty_dir"}}</div>
      {{end}}
    </div>
    {{end}}

    <!-- subscription management -->
    {{if eq .Page "subs"}}
    <div class="card panel">
      <h2>{{index .T "subs_mgmt"}} ({{len .RssSubs}})
        <button type="button" onclick="openSubForm('','')" title="{{index .T "add_sub_hint"}}"
          class="btn btn-primary" style="float:right;margin:0;">{{index .T "add_sub_btn"}}</button>
        {{if not .RssSubs}}<span style="font-weight:400;font-size:12px;color:var(--muted);margin-left:8px;">{{index .T "no_subs_hint"}}</span>{{end}}
      </h2>
      {{if .RssSubs}}
      <div style="display:flex;gap:8px;margin-bottom:10px;flex-wrap:wrap;">
        <button class="btn btn-secondary btn-sm" onclick="toggleAllSubs(true)" style="margin:0;">{{index .T "enable_all"}}</button>
        <button class="btn btn-danger btn-sm" onclick="toggleAllSubs(false)" style="margin:0;">{{index .T "disable_all"}}</button>
        <button class="btn btn-neutral btn-sm" onclick="clearAllCache()" style="margin:0;">{{index .T "clear_all_cache"}}</button>
      </div>
      <table class="tbl">
        <thead><tr>
          <th>{{index .T "sub_id_label"}}</th>
          <th>{{index .T "name"}}</th>
          <th>{{index .T "indexer_label"}}</th>
          <th>{{index .T "sub_status"}}</th>
          <th>{{index .T "cache"}}</th>
          <th>{{index .T "sub_created_label"}}</th>
          <th title="{{index .T "sub_updated_hint"}}">{{index .T "sub_updated_label"}}</th>
          <th></th>
        </tr></thead>
        <tbody>
        {{range .RssSubs}}<tr>
          <td style="font-size:12px;color:var(--muted);white-space:nowrap;">#{{.ID}}</td>
          <td>
            <strong>{{.Name}}</strong><br><small class="muted">{{.Site}}</small>
          </td>
          <td><small class="muted">{{.IndexerDisplay}}</small></td>
          <td>
            <form action="/subs" method="post" style="display:inline;">
              <input type="hidden" name="action" value="toggle">
              <input type="hidden" name="id" value="{{.ID}}">
              <input type="hidden" name="site" value="{{.Site}}">
              <input type="hidden" name="name" value="{{.Name}}">
              <button type="submit" class="btn btn-xs {{if .Enabled}}btn-secondary{{else}}btn-danger{{end}}" style="margin:0;">{{if .Enabled}}{{index $.T "enabled"}}{{else}}{{index $.T "disabled"}}{{end}}</button>
            </form>
          </td>
          <td>
            {{if gt .CacheCount 0}}<span style="cursor:pointer;user-select:none;font-size:12px;" data-sub-key="{{.DedupKey}}" onclick="toggleSubCache('{{.ID}}',this)">{{ico "play"}}</span>{{end}}
            <span style="font-size:12px;color:var(--muted);">{{.CacheCount}} {{index $.T "items"}}</span>
            {{if gt .CacheCount 0}}
            <form action="/dedup/clear" method="post" style="display:inline;">
              <input type="hidden" name="sub" value="{{.DedupKey}}">
              <button type="submit" class="btn btn-danger btn-xs" style="margin:0;" onclick="submitConfirm(this.form,'{{index $.T "confirm_clear_cache_msg"}}')">{{index $.T "clear"}}</button>
            </form>
            {{end}}
          </td>
          <td style="font-size:12px;color:var(--muted);white-space:nowrap;">{{.CreatedAt}}</td>
          <td style="font-size:12px;color:var(--muted);white-space:nowrap;" title="{{index $.T "sub_updated_hint"}}">{{.LastRunAt}}</td>
          <td style="white-space:nowrap;">
            <button class="btn btn-icon btn-secondary btn-sm" data-sub-id="{{.ID}}" onclick="runSub(this)" title="{{index $.T "sub_run"}}">{{ico "play"}}</button>
            <button class="btn btn-icon btn-neutral btn-sm" onclick="editSubInline(this)">{{ico "edit"}}</button>
            <form action="/subs" method="post" style="display:inline;">
              <input type="hidden" name="action" value="delete">
              <input type="hidden" name="id" value="{{.ID}}">
              <input type="hidden" name="site" value="{{.Site}}">
              <input type="hidden" name="name" value="{{.Name}}">
              <button type="submit" class="btn btn-icon btn-danger btn-sm" onclick="submitConfirm(this.form,'{{index $.T "confirm_delete_sub"}}')">{{ico "close"}}</button>
            </form>
          </td>
        </tr>
        <tr class="edit-row" style="display:none;">
          <td colspan="8" style="padding:0;">
            <div style="padding:14px;background:#f8fafc;border:1px solid var(--line);border-radius:10px;margin:8px 0;">
              <h3 style="margin:0 0 10px;">{{index $.T "edit_sub"}}</h3>
              <form action="/subs" method="post">
                <input type="hidden" name="action" value="edit">
                <input type="hidden" name="id" value="{{.ID}}">
                <input type="hidden" name="site" value="{{.Site}}">
                <input type="hidden" name="name" value="{{.Name}}">
                <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:flex-end;">
                  <div><label>CID</label><input name="cid" value="{{.Cid}}" style="font-size:13px;width:120px;"></div>
                  <div><label>{{index $.T "subdir_label"}}</label><input name="savepath" value="{{.SavePath}}" style="font-size:13px;width:100px;"></div>
                  <div><label>{{index $.T "filter_label"}}</label><input name="filter" value="{{.Filter}}" style="font-size:13px;width:100px;"></div>
                  <button type="submit" class="btn btn-primary btn-sm" style="margin-top:0;">{{index $.T "save"}}</button>
                  <button type="button" class="btn btn-danger btn-sm" onclick="closeAllEditRows()" style="margin-top:0;">{{index $.T "cancel"}}</button>
                </div>
              </form>
            </div>
          </td>
        </tr>
        <tr id="cache-{{.ID}}" style="display:none;"><td colspan="8" style="padding:0;">
          <div style="padding:4px 8px;background:#f8fafc;max-height:300px;overflow-y:auto;" id="cache-list-{{.ID}}">{{index $.T "loading"}}</div>
        </td></tr>
        {{end}}
        </tbody>
      </table>
      {{else}}
      <div id="subs-empty-guide" style="margin-top:4px;padding:16px 18px;border:1px dashed var(--line);border-radius:12px;background:var(--bg);">
        <div style="font-size:14px;font-weight:600;margin-bottom:8px;">{{index .T "subs_empty_title"}}</div>
        <ol style="margin:0 0 14px;padding-left:20px;font-size:13px;line-height:1.9;">
          <li>{{index .T "subs_empty_step1"}}</li>
          <li>{{index .T "subs_empty_step2"}}</li>
          <li>{{index .T "subs_empty_step3"}}</li>
        </ol>
        <div style="display:flex;align-items:center;gap:12px;flex-wrap:wrap;">
          <a href="/search" id="subs-empty-go-search" class="btn btn-primary">{{index .T "subs_empty_go_search"}}</a>
          <span class="hint" style="margin:0;">{{index .T "subs_empty_manual_hint"}}</span>
        </div>
      </div>
      {{end}}
      <script>
        function editSubInline(btn){
          closeAllEditRows();
          var tr=btn.closest('tr');
          var next=tr.nextElementSibling;
          if(next&&next.classList.contains('edit-row')){
            next.style.display='';
          }
        }
        function closeAllEditRows(){
          document.querySelectorAll('.edit-row').forEach(function(r){r.style.display='none';});
        }
        async function runSub(btn){
          var subId=btn.getAttribute('data-sub-id')||'';
          btn.textContent='…'; btn.disabled=true;
          try{
            var r=await fetch('/subs/run',{method:'POST',
              headers:{'Content-Type':'application/x-www-form-urlencoded','X-Requested-With':'XMLHttpRequest'},
              body:new URLSearchParams({sub_id:subId})});
            var j=await r.json();
            if(j.ok){
              // Show message in topbar
              var tb=document.querySelector('.topbar-msg');
              if(tb){tb.textContent=j.msg;tb.className='topbar-msg ok';}
              // Auto-reload after 3s to show updated cache counts
              setTimeout(function(){location.reload();},3000);
            }else{
              alertModal(j.msg||'Error');
            }
          }catch(e){alertModal(e.message);}
        btn.innerHTML=ICO('play'); btn.disabled=false;
        }
        var subCacheData={};
        async function toggleSubCache(rowId,el){
          var subKey=el.getAttribute('data-sub-key')||'';
          var row=document.getElementById('cache-'+rowId);
          if(row.style.display==='none'){
            row.style.display='table-row';
            el.textContent='▼ ';
            if(subCacheData[subKey]){
              document.getElementById('cache-list-'+rowId).innerHTML=subCacheData[subKey];
              return;
            }
            try{
              var r=await fetch('/api/dedup/hashes?sub='+encodeURIComponent(subKey));
              var items=await r.json();
              if(!items||!Array.isArray(items))items=[];
              var cnt=0;
              var html='<table style="width:100%;font-size:11px;border-collapse:collapse;">';
              items.forEach(function(it){
                cnt++;
                var display=it.name||it.hash;
                html+='<tr style="border-bottom:1px solid #e8ecf1;">';
                html+='<td style="padding:3px 6px;max-width:400px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:12px;" title="'+escHTML(it.hash||'')+'">'+escHTML(display)+'</td>'; // escHTML: titles contain & and may contain < or quotes
                html+='<td style="padding:3px 6px;text-align:right;">';
                html+='<button class="btn btn-icon btn-danger btn-xs" data-hash="'+escHTML(it.hash)+'" data-sub="'+escHTML(subKey)+'" onclick="removeCacheHash(this)">{{ico "close"}}</button>';
                html+='</td></tr>';
              });
              html+='</table>';
              if(cnt===0)html='{{index $.T "no_records"}}';
              subCacheData[subKey]=html;
              document.getElementById('cache-list-'+rowId).innerHTML=html;
            }catch(e){
              document.getElementById('cache-list-'+rowId).innerHTML='{{index .T "load_failed"}}'+escHTML(e.message);
            }
          }else{
            row.style.display='none';
            el.innerHTML=ICO('play');
          }
        }
        async function removeCacheHash(btn){
          var hash=btn.getAttribute('data-hash');
          var sub=btn.getAttribute('data-sub');
          if(!hash||!sub)return;
          if(!(await confirmAsync('{{index .T "confirm_delete"}} '+hash.substring(0,12)+'... ?')))return;
          btn.disabled=true;
          try{
            var form=new FormData();
            form.append('sub',sub);
            form.append('hash',hash);
            var r=await fetch('/api/dedup/remove-hash',{method:'POST',body:form});
            var j=await r.json();
            if(j.status==='ok'){
              var tr=btn.closest('tr');
              if(tr)tr.remove();
              delete subCacheData[sub];
            }else{
              alertModal(j.message||'Error');
            }
          }catch(e){
            alertModal(e.message);
          }
          btn.disabled=false;
        }
        async function toggleAllSubs(enabled){
          if(!(await confirmAsync(enabled?'{{index .T "enable_all_confirm"}}':'{{index .T "disable_all_confirm"}}')))return;
          try{
            var r=await fetch('/subs/toggle-all',{method:'POST',
              headers:{'Content-Type':'application/x-www-form-urlencoded','X-Requested-With':'XMLHttpRequest'},
              body:new URLSearchParams({enabled:enabled?'1':'0'})});
            var j=await r.json();
            if(j.ok)location.reload();
            else alertModal(j.msg);
          }catch(e){alertModal(e.message);}
        }
        async function clearAllCache(){
          if(!(await confirmAsync('{{index .T "clear_all_cache_confirm"}}')))return;
          try{
            var r=await fetch('/dedup/clear-all',{method:'POST',headers:{'X-Requested-With':'XMLHttpRequest'}});
            var j=await r.json();
            if(j.ok)location.reload();
            else alertModal(j.msg);
          }catch(e){alertModal(e.message);}
        }
      </script>
      {{if .HasAgent}}<div style="margin-top:10px;">
        <form action="/subs/run" method="post">
          <input name="rss_url" placeholder="{{index .T "sub_rss_ph"}}" style="width:auto;min-width:300px;display:inline;">
          <button type="submit" class="btn btn-primary" style="margin-top:0;">{{index .T "sub_run"}}</button>
        </form>
      </div>{{end}}
    </div>
    {{end}}

    <!-- offline task list -->
    {{if eq .Page "tasks"}}
    <div class="card panel" style="margin-top:16px;">
      <h2 id="task-heading">{{index .T "offline_tasks"}} (<span id="task-total">{{.TaskCount}}</span>)
        <span style="font-weight:400;font-size:12px;margin-left:8px;">
          <span id="tab-downloading" style="cursor:pointer;color:var(--accent);border-bottom:2px solid var(--accent);" onclick="switchTaskTab('downloading')">{{index .T "downloading"}} <span id="cnt-downloading"></span></span>
          <span style="margin:0 8px;color:var(--line);">|</span>
          <span id="tab-failed" style="cursor:pointer;color:var(--muted);" onclick="switchTaskTab('failed')">{{index .T "failed"}} <span id="cnt-failed"></span></span>
          <span style="margin:0 8px;color:var(--line);">|</span>
          <span id="tab-done" style="cursor:pointer;color:var(--muted);" onclick="switchTaskTab('done')">{{index .T "completed"}} <span id="cnt-done"></span></span>
        </span>
      </h2>
      <form action="/clear" method="post" style="margin-bottom:8px;">
        <select name="type" style="width:auto;display:inline;">
          <option value="1">{{index .T "clear_done"}}</option>
          <option value="4">{{index .T "clear_running"}}</option>
          <option value="3">{{index .T "clear_failed"}}</option>
          <option value="2">{{index .T "clear_all"}}</option>
        </select>
        <button type="submit" class="btn btn-primary" style="margin-top:0;">{{index .T "execute"}}</button>
      </form>
      <table class="tbl" id="task-table">
        <thead><tr><th>{{index .T "name"}}</th><th>{{index .T "size"}}</th><th style="width:60px;">%</th><th style="width:40px;"></th></tr></thead>
        <tbody>
        {{if .Tasks}}{{range .Tasks}}<tr class="{{.RowClass}}" data-status="{{.Status}}" data-url="{{.URL}}">
          <td title="{{.InfoHash}}">{{.Name}}</td>
          <td>{{.Size}}</td>
          <td>{{printf "%.0f" .Percent}}%</td>
          <td><button class="btn btn-icon btn-neutral btn-sm" onclick="copyTaskURL('{{.URL}}')" title="{{index $.T "copy_link_title"}}">{{ico "copy"}}</button></td>
        </tr>{{end}}{{else}}<tr><td colspan="4" class="hint" id="task-empty-hint">{{index .T "no_tasks"}}</td></tr>{{end}}
        </tbody>
      </table>
    </div>
    <script>
      function switchTaskTab(tab){
        document.querySelectorAll('#tab-downloading,#tab-failed,#tab-done').forEach(function(el){
          el.style.color='var(--muted)';el.style.borderBottom='none';
        });
        document.getElementById('tab-'+tab).style.color='var(--accent)';
        document.getElementById('tab-'+tab).style.borderBottom='2px solid var(--accent)';
        var rows=document.querySelectorAll('#task-table tbody tr');
        var counts={downloading:0,failed:0,done:0};
        rows.forEach(function(r){
          var s=r.getAttribute('data-status');
          if(s===tab||tab==='all'){r.style.display='';}
          else{r.style.display='none';}
          counts[s]=(counts[s]||0)+1;
        });
        document.getElementById('cnt-downloading').textContent='('+counts.downloading+')';
        document.getElementById('cnt-failed').textContent='('+counts.failed+')';
        document.getElementById('cnt-done').textContent='('+counts.done+')';
      }
      function copyTaskURL(url){
        navigator.clipboard.writeText(url).then(function(){},function(){
          alertModal('URL: '+url);
        });
      }
      // init — load tasks immediately
      refreshTasks();
      // Auto-refresh tasks every 30s
      var taskRefreshTimer=setInterval(refreshTasks,30000);
      async function refreshTasks(){
        try{
          var r=await fetch('/api/tasks');
          var j=await r.json();
          var tbody=document.querySelector('#task-table tbody');
          if(!tbody)return;
          // Update total count in heading
          var totalEl=document.getElementById('task-total');
          if(totalEl&&j.count!==undefined)totalEl.textContent=j.count;
          if(!j.tasks||j.tasks.length===0){
            tbody.innerHTML='<tr><td colspan="4" class="hint">{{index .T "no_tasks"}}</td></tr>';
            ['downloading','failed','done'].forEach(function(s){document.getElementById('cnt-'+s).textContent='(0)';});
            return;
          }
          tbody.innerHTML=j.tasks.map(function(t){
            return '<tr class="'+t.row_class+'" data-status="'+t.status+'" data-url="'+t.url+'">'+
              '<td title="'+t.info_hash+'">'+t.name+'</td>'+
              '<td>'+t.size+'</td>'+
              '<td>'+t.percent.toFixed(0)+'%</td>'+
              '<td><button class="btn btn-icon btn-neutral btn-sm" onclick="copyTaskURL(\''+t.url+'\')" title="'+'{{index .T "copy_link_title"}}'+'">'+ICO('copy')+'</button></td>'+
              '</tr>';
          }).join('');
          // Re-count
          var c={downloading:0,failed:0,done:0};
          j.tasks.forEach(function(t){c[t.status]=(c[t.status]||0)+1;});
          document.getElementById('cnt-downloading').textContent='('+c.downloading+')';
          document.getElementById('cnt-failed').textContent='('+c.failed+')';
          document.getElementById('cnt-done').textContent='('+c.done+')';
          // Re-apply current tab
          var active=document.querySelector('#tab-downloading[style*="accent"],#tab-failed[style*="accent"],#tab-done[style*="accent"]');
          if(active)switchTaskTab(active.id.replace('tab-',''));
        }catch(e){}
      }
    </script>
    {{end}}

    <!-- log panel -->
    {{if eq .Page "log"}}
    <div class="card panel">
      <h2>{{index .T "runtime_log"}}</h2>
      <div class="log-panel" id="log-panel" style="max-height:none;">{{range .Logs}}{{if hasPrefix . "--- ["}}<span class="log-clear-marker">{{.}}</span>{{else}}{{.}}{{end}}
{{end}}</div>
    </div>
    <script>
      var logLastLine='';
      var logTimer=setInterval(refreshLogs,5000);

      function logRender(lines){
        // Newest first: each line becomes a row at the top, in the order given,
        // so an incremental block lands above everything already shown without
        // being reversed.
        var panel=document.getElementById('log-panel');
        var frag=document.createDocumentFragment();
        for(var i=0;i<lines.length;i++){
          var line=lines[i];
          if(line.indexOf('--- [')===0){
            var m=document.createElement('span');
            m.className='log-clear-marker';
            m.textContent=line;
            frag.appendChild(m);
          }else{
            frag.appendChild(document.createTextNode(line+'\n'));
          }
        }
        panel.insertBefore(frag,panel.firstChild);
      }

      async function refreshLogs(){
        try{
          var url='/api/logs';
          if(logLastLine) url+='?since='+encodeURIComponent(logLastLine);
          var r=await fetch(url);
          var j=await r.json();
          if(!j.lines||j.lines.length===0)return;
          var panel=document.getElementById('log-panel');
          if(j.reset){
            // The cursor scrolled out of the server's ring buffer. Replace the
            // content instead of prepending, which would duplicate every line.
            panel.textContent='';
          }
          logRender(j.lines);
          logLastLine=j.lines[0];
        }catch(e){}
      }

      // Seed the cursor with the first rendered line: the panel is newest-first,
      // so that is the most recent line the client already has. Using the oldest
      // line instead made ?since= match near the end of the buffer, and every
      // poll re-added the whole history.
      (function(){
        var p=document.getElementById('log-panel');
        if(!p)return;
        var t=p.textContent.trim();
        if(!t)return;
        logLastLine=t.split('\n')[0].trim();
      })();
    </script>
    {{end}}

    <!-- aggregator search page -->
    {{if eq .Page "search"}}
    <div class="card panel">
      <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:16px;">
        <h2 style="margin:0;">{{index .T "indexer_search"}}</h2>
        <button type="button" class="btn btn-secondary btn-sm" onclick="clearSearch()" style="margin:0;" title="{{index .T "search_refresh"}}">{{index .T "search_refresh"}}</button>
      </div>
      <form action="/search" method="post" id="search-form" autocomplete="off">
        <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:flex-end;">
          <input name="q" id="search-q" placeholder="{{index .T "search_ph"}}" value="{{.SearchQuery}}" style="flex:3;min-width:160px;" autofocus>
          <input type="hidden" name="keyword" id="search-keyword" value="{{.SearchKeyword}}">
          <!-- Sort state, driven by the clickable table headers. Empty sort is
               the "取消排序" state. The hidden inputs keep it in the form so a
               new search starts with the same column sort. -->
          <input type="hidden" name="sort" id="search-sort" value="{{.SearchSort}}">
          <input type="hidden" name="sortdir" id="search-sortdir" value="{{.SearchSortDir}}">
          <button type="submit" class="btn btn-primary" style="margin-top:0;white-space:nowrap;">{{index .T "search_btn"}}</button>
        </div>
        {{if .IndexerList}}
        <div style="margin-top:8px;display:flex;flex-wrap:wrap;gap:4px;align-items:center;">
          <span style="font-size:12px;color:var(--muted);white-space:nowrap;">{{index .T "search_sites"}}</span>
          {{range .IndexerList}}
          <label style="font-size:11px;display:flex;align-items:center;gap:2px;cursor:pointer;padding:2px 6px;background:var(--bg);border:1px solid var(--line);border-radius:6px;">
            <input type="checkbox" name="indexer" value="{{.ID}}" style="width:auto;margin:0;"{{if indexerChecked $.SearchIndexers .ID}} checked{{end}}>
            {{.Name}}
          </label>
          {{end}}
        </div>
        {{end}}
      </form>
      <!-- Live progress for the asynchronous search. Hidden until a search
           starts; populated with DOM APIs so indexer names/errors are never
           interpreted as HTML. -->
      <div id="search-progress" style="display:none;margin-top:12px;padding:10px 12px;border:1px solid var(--line);border-radius:10px;background:var(--bg);">
        <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
          <div id="search-progress-text" style="font-size:13px;font-weight:600;"></div>
          <div id="search-progress-meta" style="font-size:12px;color:var(--muted);"></div>
        </div>
        <div style="height:8px;background:var(--line);border-radius:6px;margin-top:8px;overflow:hidden;">
          <div id="search-progress-bar" style="height:100%;width:0%;background:var(--accent);transition:width .2s ease;border-radius:6px;"></div>
        </div>
        <div id="search-progress-list" style="display:flex;flex-wrap:wrap;gap:4px;margin-top:8px;font-size:11px;"></div>
      </div>
      <div id="search-errors"></div>
      <!-- Result rows, chips and paging are rendered by the browser-side search
           cache. The server only embeds the full result set once (#search-payload). -->
      <div id="search-results-wrap" style="margin-top:16px;display:none;">
        <div id="batch-bar" style="display:flex;align-items:center;gap:10px;margin-bottom:8px;flex-wrap:wrap;">
          <span id="batch-count" style="font-size:12px;color:var(--muted);">{{index .T "batch_none_selected"}}</span>
          <button type="button" id="batch-add-btn" class="btn btn-primary btn-sm" onclick="addSelectedTasks()" disabled
            style="margin:0;">{{index .T "batch_add_btn"}}</button>
        </div>
        <table class="tbl" id="search-results"><thead><tr><th>#</th><th class="sort-th" data-sort="name" onclick="clickSortHeader('name')" title="{{index .T "sort_cycle_hint"}}">{{index .T "name"}}<span class="sort-arrow" data-sort-arrow="name"></span></th><th class="sort-th" data-sort="size" onclick="clickSortHeader('size')" title="{{index .T "sort_cycle_hint"}}">{{index .T "size"}}<span class="sort-arrow" data-sort-arrow="size"></span></th><th class="sort-th" data-sort="seeds" onclick="clickSortHeader('seeds')" title="{{index .T "sort_cycle_hint"}}">{{index .T "col_seeds"}}<span class="sort-arrow" data-sort-arrow="seeds"></span></th><th class="sort-th" data-sort="date" onclick="clickSortHeader('date')" title="{{index .T "sort_cycle_hint"}}">{{index .T "date_label"}}<span class="sort-arrow" data-sort-arrow="date"></span></th><th class="sort-th" data-sort="indexer" onclick="clickSortHeader('indexer')" title="{{index .T "sort_cycle_hint"}}">{{index .T "indexer_label"}}<span class="sort-arrow" data-sort-arrow="indexer"></span></th><th style="width:30px;text-align:center;"><input type="checkbox" id="select-all-results" title="{{index .T "select_all"}}" onchange="toggleSelectAllResults(this.checked)" style="cursor:pointer;"></th></tr></thead><tbody></tbody></table>
      <div id="pagination-bar" style="display:flex;justify-content:center;align-items:center;gap:4px;margin-top:14px;flex-wrap:wrap;"></div>
      </div>
      <div id="search-errors-sync">{{if .SearchErrors}}{{range $id, $err := .SearchErrors}}<div style="padding:4px 8px;margin:2px 0;background:#fef2f2;color:#991b1b;border-radius:6px;word-break:break-all;">{{ico "warning"}}{{$err}}</div>{{end}}{{end}}</div>
      <!-- saved searches -->
      {{if .SavedSearches}}<div style="margin-top:16px;padding-top:12px;border-top:1px solid var(--line);"><h3 style="margin:0 0 8px;">{{index .T "saved_searches_title"}}</h3>{{range .SavedSearches}}<div style="display:flex;align-items:center;gap:8px;padding:4px 0;font-size:13px;"><span style="flex:1;">{{ico "search"}}{{.Query}}</span><form action="/search" method="post" class="search-replay-form" style="display:inline;"><input type="hidden" name="q" value="{{.Query}}"><input type="hidden" name="sort" value="{{.Sort}}"><button type="submit" class="btn btn-primary btn-xs" style="margin:0;">{{index $.T "search_btn_sm"}}</button></form><form action="/search" method="post" style="display:inline;"><input type="hidden" name="action" value="unsubscribe"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" class="btn btn-danger btn-xs" style="margin:0;">{{index $.T "delete_btn"}}</button></form></div>{{end}}</div>{{end}}
    </div>
    <script type="application/json" id="search-payload">{{.SearchPayloadJSON}}</script>
    <script>
    // === Client-side search cache ===
    //
    // A search hands the complete result set to the browser once (the JSON
    // document in #search-payload). Everything after that — column sorting,
    // keyword chips, paging — runs against this in-memory list, so interactions
    // are instant and belong to this tab alone: there is no shared server-side
    // cache for another tab or another user to overwrite.
    var searchAll=[];        // merge order exactly as the indexers returned it
    var searchView=[];       // current working set: keyword-filtered + sorted
    var searchAllTags=[];    // tag universe of the full result set (unfiltered)
    var searchAllGroups=[];  // group universe of the full result set (unfiltered)
    var searchSort="";
    var searchSortDir="";
    var searchKeyword="";
    var searchLoaded=false;
    var searchTotal=0;
    var pageSize={{.PageSize}};
    if(!pageSize||pageSize<1)pageSize=50;
    var currentPage=1;
    var totalPages=1;
    var lastSearchParams="";
    var SEARCH_STATE_KEY='pan-fetcher-search-v2';

    // searchFormKey serializes the fields that decide what gets fetched from
    // Jackett. Keyword and sort are view-level state applied in the browser and
    // are deliberately left out.
    function searchFormKey(){
      var form=document.getElementById('search-form');
      if(!form)return '';
      var fd=new FormData(form);
      fd.delete('keyword');fd.delete('sort');fd.delete('sortdir');fd.delete('offset');
      return new URLSearchParams(fd).toString();
    }

    document.getElementById('search-form').addEventListener('submit',function(e){
      var kw=document.getElementById('search-keyword'),bar=document.getElementById('group-chip-bar');
      if(kw&&bar){kw.value=buildGroupKeyword();}
      // Only a changed query/indexer selection needs a new Jackett round trip.
      // Chips (keyword) and column sort are applied locally on the cached result
      // set, so pressing 搜索 after changing only those is instant.
      var cur=searchFormKey();
      if(searchLoaded&&cur===lastSearchParams){e.preventDefault();filterByChips();return;}
      // Otherwise run the search asynchronously so the per-indexer progress is
      // visible while Jackett answers, including broad queries without a result
      // cap. No-JS browsers still fall back to the plain POST to /search.
      e.preventDefault();
      var q=document.getElementById('search-q');
      if(q&&!q.value.trim()){q.focus();showSearchError(SEARCH_PROGRESS_I18N.needQuery);return;}
      startAsyncSearch();
    });
    // Saved searches replay through the same asynchronous flow so progress and
    // the full (uncapped) result set behave exactly like a fresh search.
    document.addEventListener('submit',function(e){
      var form=e.target;
      if(!form||!form.classList||!form.classList.contains('search-replay-form'))return;
      e.preventDefault();
      var q=form.querySelector('input[name="q"]'),s=form.querySelector('input[name="sort"]');
      var qEl=document.getElementById('search-q');if(qEl&&q)qEl.value=q.value||'';
      var sEl=document.getElementById('search-sort');if(sEl)sEl.value=s?s.value:'';
      var sdEl=document.getElementById('search-sortdir');if(sdEl)sdEl.value='';
      var kw=document.getElementById('search-keyword');if(kw)kw.value='';
      searchKeyword='';
      if(typeof updateRSSFilterTags==='function')updateRSSFilterTags([]);
      var bar=document.getElementById('group-chip-bar');if(bar)bar.remove();
      var sync=document.getElementById('search-errors-sync');if(sync)sync.style.display='none';
      if(qEl&&!qEl.value.trim()){qEl.focus();return;}
      startAsyncSearch();
    });

    var SEARCH_PROGRESS_I18N={
      starting:"{{index .T "search_progress_starting"}}",
      running:"{{index .T "search_progress_running"}}",
      finalizing:"{{index .T "search_progress_finalizing"}}",
      done:"{{index .T "search_progress_done"}}",
      failed:"{{index .T "search_progress_error"}}",
      results:"{{index .T "search_progress_results"}}",
      elapsed:"{{index .T "search_progress_elapsed"}}",
      waiting:"{{index .T "search_progress_waiting"}}",
      working:"{{index .T "search_progress_working"}}",
      doneState:"{{index .T "search_progress_done_state"}}",
      failedState:"{{index .T "search_progress_failed"}}",
      count:"{{index .T "search_progress_count"}}",
      needQuery:"{{index .T "enter_search_kw"}}",
      noIndexers:"{{index .T "search_no_indexers"}}",
      jobMissing:"{{index .T "search_job_missing"}}",
      saveFailed:"{{index .T "search_save_failed"}}"
    };
    function fmtSearchI18n(tpl,vals){
      var out=String(tpl||'');
      for(var k in vals){
        if(Object.prototype.hasOwnProperty.call(vals,k))out=out.split('{'+k+'}').join(String(vals[k]));
      }
      return out;
    }
    function showSearchError(msg){
      var box=document.getElementById('search-errors');if(!box)return;
      box.textContent='';
      if(!msg)return;
      var row=document.createElement('div');
      row.style.cssText='padding:4px 8px;margin:2px 0;background:#fef2f2;color:#991b1b;border-radius:6px;word-break:break-all;font-size:12px;';
      row.textContent=msg;box.appendChild(row);
    }
    function renderSearchErrors(errs){
      var box=document.getElementById('search-errors');if(!box)return;
      box.textContent='';
      var ids=Object.keys(errs||{});if(!ids.length)return;
      ids.sort().forEach(function(id){
        var row=document.createElement('div');
        row.style.cssText='padding:4px 8px;margin:2px 0;background:#fef2f2;color:#991b1b;border-radius:6px;word-break:break-all;font-size:12px;';
        row.textContent=errs[id];box.appendChild(row);
      });
    }
    var searchGen=0,searchPollTimer=0,searchActiveId='';
    var searchEntryColors={
      pending:['var(--bg)','var(--line)','var(--muted)'],
      running:['var(--accent)','var(--accent)','#fff'],
      done:['#dcfce7','#86efac','#166534'],
      failed:['#fee2e2','#fca5a5','#991b1b']
    };
    function updateSearchProgress(j){
      var panel=document.getElementById('search-progress');if(!panel)return;
      panel.style.display='';
      var text=document.getElementById('search-progress-text'),meta=document.getElementById('search-progress-meta');
      var bar=document.getElementById('search-progress-bar'),list=document.getElementById('search-progress-list');
      var state=j.state||'running';
      if(state==='done'){
        if(text)text.textContent=fmtSearchI18n(SEARCH_PROGRESS_I18N.done,{total:j.total||0,failed:j.failed||0});
      }else if(state==='error'){
        if(text)text.textContent=fmtSearchI18n(SEARCH_PROGRESS_I18N.failed,{msg:j.msg||''});
      }else if(!j.done){
        if(text)text.textContent=SEARCH_PROGRESS_I18N.starting;
      }else if((j.done||0)>=(j.total||0)){
        if(text)text.textContent=SEARCH_PROGRESS_I18N.finalizing;
      }else{
        if(text)text.textContent=fmtSearchI18n(SEARCH_PROGRESS_I18N.running,{done:j.done||0,total:j.total||0});
      }
      if(bar){
        var pct=0;
        if(state==='done')pct=100;
        else if(state==='error')pct=100;
        else if(j.total>0)pct=Math.min(99,Math.round((j.done||0)/j.total*100));
        else pct=5;
        bar.style.width=pct+'%';
        bar.style.background=state==='error'?'var(--danger)':'var(--accent)';
      }
      if(meta){
        var parts=[];
        if(typeof j.results==='number')parts.push(fmtSearchI18n(SEARCH_PROGRESS_I18N.results,{count:j.results}));
        if(typeof j.elapsed_ms==='number')parts.push(fmtSearchI18n(SEARCH_PROGRESS_I18N.elapsed,{sec:(j.elapsed_ms/1000).toFixed(1)}));
        meta.textContent=parts.join(' · ');
      }
      if(list){
        list.textContent='';
        (j.entries||[]).forEach(function(entry){
          var st=entry.state||'pending',colors=searchEntryColors[st]||searchEntryColors.pending;
          var chip=document.createElement('span');
          chip.style.cssText='display:inline-flex;align-items:center;gap:4px;padding:2px 8px;border-radius:10px;border:1px solid '+colors[1]+';background:'+colors[0]+';color:'+colors[2]+';max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;';
          var label=entry.name||entry.id;
          if(st==='running')label+=' · '+SEARCH_PROGRESS_I18N.working;
          else if(st==='pending')label+=' · '+SEARCH_PROGRESS_I18N.waiting;
          else if(st==='done')label+=' · '+fmtSearchI18n(SEARCH_PROGRESS_I18N.count,{count:entry.count||0});
          else if(st==='failed')label+=' · '+SEARCH_PROGRESS_I18N.failedState;
          chip.textContent=label;
          if(st==='failed'&&entry.error)chip.title=entry.error;
          list.appendChild(chip);
        });
      }
    }
    function applyAsyncPayload(p){
      if(typeof updateRSSFilterTags==='function')updateRSSFilterTags([]);
      applySearchState({
        all:Array.isArray(p.results)?p.results:[],
        keyword:p.keyword||'',
        sort:p.sort||'',
        sortDir:p.sortdir||'',
        pageSize:p.page_size,
        allTags:p.all_tags||[],
        allGroups:p.all_groups||[],
        query:p.query||'',
        indexers:p.indexers||[],
        page:1
      });
    }
    function stopSearchPolling(){
      if(searchPollTimer){clearTimeout(searchPollTimer);searchPollTimer=0;}
    }
    // While a new search runs, hide the previous result table so its rows are
    // not mistaken for the new query's results. On failure the previous table
    // is restored; on success rendering replaces it.
    function setSearchResultsVisible(v){
      var wrap=document.getElementById('search-results-wrap');
      if(wrap)wrap.style.display=v?'':'none';
    }
    function restoreSearchResults(){
      if(searchLoaded)setSearchResultsVisible(true);
    }
    window.addEventListener('pagehide',function(){
      searchGen++;stopSearchPolling();
    });
    function pollSearchJob(id,gen,attempt){
      if(gen!==searchGen)return;
      attempt=attempt||0;
      fetch('/search/progress?id='+encodeURIComponent(id),{headers:{'X-Requested-With':'XMLHttpRequest'},cache:'no-store'})
        .then(function(r){
          if(r.redirected){location.href=r.url;return null;}
          return r.json();
        })
        .then(function(j){
          if(!j||gen!==searchGen)return;
          if(!j.ok){stopSearchPolling();searchActiveId='';showSearchError(j.msg||SEARCH_PROGRESS_I18N.jobMissing);restoreSearchResults();return;}
          updateSearchProgress(j);
          if(j.state==='done'){
            stopSearchPolling();searchActiveId='';
            var sync=document.getElementById('search-errors-sync');if(sync)sync.style.display='none';
            renderSearchErrors(j.errors);
            applyAsyncPayload(j.payload||{});
            return;
          }
          if(j.state==='error'){stopSearchPolling();searchActiveId='';showSearchError(j.msg||'');restoreSearchResults();return;}
          searchPollTimer=setTimeout(function(){searchPollTimer=0;pollSearchJob(id,gen,0);},350);
        })
        .catch(function(){
          if(gen!==searchGen)return;
          attempt++;
          if(attempt>=15){
            stopSearchPolling();searchActiveId='';
            showSearchError(SEARCH_PROGRESS_I18N.saveFailed);
            restoreSearchResults();
            return;
          }
          searchPollTimer=setTimeout(function(){searchPollTimer=0;pollSearchJob(id,gen,attempt);},1000);
        });
    }
    function startAsyncSearch(){
      var form=document.getElementById('search-form');if(!form)return;
      var gen=++searchGen;
      stopSearchPolling();searchActiveId='';
      showSearchError('');
      var sync=document.getElementById('search-errors-sync');if(sync)sync.style.display='none';
      var panel=document.getElementById('search-progress');
      if(panel)panel.style.display='';
      var text=document.getElementById('search-progress-text');if(text)text.textContent=SEARCH_PROGRESS_I18N.starting;
      var meta=document.getElementById('search-progress-meta');if(meta)meta.textContent='';
      var bar=document.getElementById('search-progress-bar');if(bar){bar.style.width='5%';bar.style.background='var(--accent)';}
      var list=document.getElementById('search-progress-list');if(list)list.textContent='';
      setSearchResultsVisible(false);
      var fd=new FormData(form);
      fd.delete('action');fd.delete('id');
      return fetch('/search/start',{method:'POST',body:new URLSearchParams(fd),headers:{'X-Requested-With':'XMLHttpRequest'}})
        .then(function(r){
          if(r.redirected){location.href=r.url;return null;}
          return r.json();
        })
        .then(function(j){
          if(!j||gen!==searchGen)return;
          if(!j.ok){if(panel)panel.style.display='none';showSearchError(j.msg||'');restoreSearchResults();return;}
          searchActiveId=j.id;
          if(panel)panel.style.display='';
          pollSearchJob(j.id,gen);
        })
        .catch(function(){
          if(gen!==searchGen)return;
          var p=document.getElementById('search-progress');if(p)p.style.display='none';
          showSearchError(SEARCH_PROGRESS_I18N.saveFailed);
          restoreSearchResults();
        });
    }

    function updateSortArrows(){
      document.querySelectorAll('#search-results th.sort-th').forEach(function(th){
        var f=th.getAttribute('data-sort');
        var arrow=th.querySelector('.sort-arrow');
        var on=searchSort===f&&searchSortDir;
        if(arrow)arrow.textContent=on?(searchSortDir==='asc'?'▲':'▼'):'';
        th.classList.toggle('sort-on',!!on);
        th.setAttribute('aria-sort',on?(searchSortDir==='asc'?'ascending':'descending'):'none');
      });
    }
    // Clicking a sortable header cycles: descending → ascending → no sort
    // (the original merge order).
    function nextSortState(field,curField,curDir){
      if(curField!==field)return {field:field,dir:'desc'};
      if(curDir==='desc')return {field:field,dir:'asc'};
      return {field:'',dir:''};
    }
    function cmpSearchStr(a,b){a=String(a==null?'':a).toLowerCase();b=String(b==null?'':b).toLowerCase();return a<b?-1:(a>b?1:0);}
    function cmpSearchNum(a,b){return a<b?-1:(a>b?1:0);}
    function compareSearchItems(a,b,field){
      switch(field){
        case 'size':return cmpSearchNum(a.size_bytes||0,b.size_bytes||0);
        case 'date':return cmpSearchNum(a.date_ts||0,b.date_ts||0);
        case 'seeds':return cmpSearchNum(a.seeders||0,b.seeders||0);
        case 'name':return cmpSearchStr(a.title,b.title);
        case 'indexer':
          var c=cmpSearchStr(a.indexer,b.indexer);
          if(c!==0)return c;
          return cmpSearchNum(a.seeders||0,b.seeders||0);
      }
      return 0;
    }
    // sortSearchItems mirrors indexer.SortResultsDir: descending unless
    // dir==='asc', and ties keep their incoming order (Array.sort is stable).
    function sortSearchItems(arr,field,dir){
      if(!field)return arr;
      var asc=(dir==='asc');
      return arr.sort(function(a,b){
        var c=compareSearchItems(a,b,field);
        if(c===0)return 0;
        return asc?c:-c;
      });
    }
    // keywordMatchesTitle mirrors the server keywordfilter syntax: groups are
    // AND-ed, "|" inside a group is OR, quoted values may contain spaces.
    function keywordMatchesTitle(title,kw){
      kw=(kw||'').trim();
      if(!kw)return true;
      var tl=String(title||'').toLowerCase();
      var groups=keywordGroups(kw);
      for(var i=0;i<groups.length;i++){
        var g=groups[i],ci=g.indexOf(':');
        if(ci>0){
          var tags=g.substring(ci+1).split('|'),any=false;
          for(var j=0;j<tags.length;j++){
            if(tl.indexOf(tags[j].toLowerCase())>=0){any=true;break;}
          }
          if(!any)return false;
        }else if(tl.indexOf(g.toLowerCase())<0){
          return false;
        }
      }
      return true;
    }

    // Saving the whole result set is relatively expensive and sessionStorage is
    // synchronous, so rendering schedules one debounced write instead of
    // stringifying on every sort/filter/page interaction.
    var searchStateTimer=0;
    function saveSearchState(){
      if(!searchLoaded)return;
      if(searchStateTimer)clearTimeout(searchStateTimer);
      searchStateTimer=setTimeout(function(){searchStateTimer=0;saveSearchStateNow();},250);
    }
    function saveSearchStateNow(){
      if(!searchLoaded)return;
      try{
        var indexers=[];
        document.querySelectorAll('#search-form input[name=indexer]:checked').forEach(function(c){indexers.push(c.value);});
        sessionStorage.setItem(SEARCH_STATE_KEY,JSON.stringify({
          query:document.getElementById('search-q').value||'',
          keyword:searchKeyword,sort:searchSort,sortDir:searchSortDir,
          pageSize:pageSize,page:currentPage,indexers:indexers,
          all:searchAll,allTags:searchAllTags,allGroups:searchAllGroups
        }));
      }catch(e){/* quota/unavailable: the in-memory cache still works this page view */}
    }
    window.addEventListener('pagehide',function(){
      if(searchStateTimer){clearTimeout(searchStateTimer);searchStateTimer=0;saveSearchStateNow();}
    });
    function loadSearchState(){
      try{
        var raw=sessionStorage.getItem(SEARCH_STATE_KEY);
        if(!raw)return null;
        var st=JSON.parse(raw);
        if(!st||!Array.isArray(st.all))return null;
        return st;
      }catch(e){return null;}
    }

    function renderSearchView(rebuildChips){
      var wrap=document.getElementById('search-results-wrap');
      var tbl=document.getElementById('search-results');
      var tbody=tbl?tbl.querySelector('tbody'):null;
      if(!wrap||!tbody)return;
      wrap.style.display='';
      var pageStart=(currentPage-1)*pageSize;
      var rows=searchView.slice(pageStart,pageStart+pageSize);
      if(!rows.length){
        tbody.innerHTML='<tr><td colspan="7" style="text-align:center;color:var(--muted);padding:14px;">{{index .T "search_no_result"}}</td></tr>';
      }else{
        tbody.innerHTML=rows.map(function(item,i){return buildRowHTML(item,i,pageStart);}).join('');
      }
      updateSelectedCount();
      renderPagination();
      if(rebuildChips!==false){
        if(searchView.length){
          buildGroupChips(wrap,tbl,document.getElementById('search-q').value||'');
        }else{
          var old=document.getElementById('group-chip-bar');if(old)old.remove();
        }
      }
      saveSearchState();
    }

    // The filter chip bar describes the *current* result set, as the old
    // server-side cache did. These helpers port buildAllTagsList /
    // buildAllGroupsList / isValidGroup from server.go so the chip bar can be
    // recomputed in the browser after a keyword filter is applied; without this
    // the categories and counts stayed frozen at the unfiltered universe.
    function utf8Len(s){var n=0;for(var i=0;i<s.length;i++){var c=s.charCodeAt(i);if(c<0x80)n+=1;else if(c<0x800)n+=2;else if(c>=0xD800&&c<=0xDBFF){n+=4;i++;}else n+=3;}return n;}
    function collectSearchTags(results){
      var re=/[\[【]([^\]】]{1,40})[\]】]/g,seen={},tags=[];
      for(var i=0;i<results.length;i++){
        var title=results[i].title||'';re.lastIndex=0;var m;
        while((m=re.exec(title))!==null){
          var tag=m[1].trim().replace(/DBD制作组/g,'DBD-Raws').replace(/桜都字幕組/g,'桜都字幕组');
          if(!tag||utf8Len(tag)>40)continue;
          if(/^\d+\(\d+\)$/.test(tag)||/^\d{1,4}$/.test(tag))continue;
          var lk=tag.toLowerCase();if(!seen[lk]){seen[lk]=true;tags.push(tag);}
        }
      }
      return tags;
    }
    function searchGroupIsValid(g){
      g=String(g||'').trim();
      if(g===''||utf8Len(g)>40)return false;
      var noise=['合集','全集','总集','新番','特别篇','前篇','后篇','番外','剧场版','第','OVA','OAD'];
      for(var i=0;i<noise.length;i++){if(g.indexOf(noise[i])>=0)return false;}
      if(g.charCodeAt(0)>=48&&g.charCodeAt(0)<=57)return false;
      for(var j=0;j<g.length;j++){var c=g.charCodeAt(j);if((c>=0x4E00&&c<=0x9FFF)||(c>=0x3040&&c<=0x30FF))return true;}
      if(g.indexOf('&')>=0)return true;
      if(g.toLowerCase().slice(-5)==='-raws')return true;
      var known=['DBD','VCB','ANK','Moozzi2','ReinForce','Beatrice','Snow','LowPower','U3-Project','AI-Raws','NC-Raws','Lilith','GJ.Y','c.c','MCE','7³','ANi','Porter'];
      for(var k=0;k<known.length;k++){if(g.indexOf(known[k])===0)return true;}
      if(g.length>=2&&g.length<=10&&g.charAt(0)>='A'&&g.charAt(0)<='Z'&&/^[\x00-\x7F]+$/.test(g))return true;
      return false;
    }
    function collectSearchGroups(results){
      var re=/^[[【]([^\]】]{1,40})[\]】]/,seen={},groups=[];
      for(var i=0;i<results.length;i++){
        var m=re.exec(results[i].title||'');
        if(m){
          var g=m[1].trim().replace(/DBD制作组/g,'DBD-Raws').replace(/桜都字幕組/g,'桜都字幕组');
          var lk=g.toLowerCase();
          if(!seen[lk]&&searchGroupIsValid(g)){seen[lk]=true;groups.push(g);}
        }
      }
      return groups;
    }

    function recomputeSearchView(resetPage,rebuildChips){
      var kw=(searchKeyword||'').trim();
      var out=[];
      for(var i=0;i<searchAll.length;i++){
        if(keywordMatchesTitle(searchAll[i].title,kw))out.push(searchAll[i]);
      }
      if(searchSort)sortSearchItems(out,searchSort,searchSortDir);
      searchView=out;
      // Refresh the chip bar's categories/counts from the filtered results.
      // With no keyword the full universe applies. If a keyword matched
      // nothing, keep the previous universe so the selected chips stay
      // visible and can be unselected.
      if(!kw){
        window._currentAllTags=searchAllTags;
        window._currentAllGroups=searchAllGroups;
      }else if(searchView.length){
        window._currentAllTags=collectSearchTags(searchView);
        window._currentAllGroups=collectSearchGroups(searchView);
      }
      searchTotal=searchView.length;
      if(resetPage)currentPage=1;
      totalPages=Math.max(1,Math.ceil(searchTotal/pageSize));
      if(currentPage>totalPages)currentPage=totalPages;
      if(currentPage<1)currentPage=1;
      renderSearchView(rebuildChips);
    }

    function applySearchSort(field,dir){
      searchSort=field||'';
      searchSortDir=searchSort?(dir==='asc'?'asc':'desc'):'';
      var si=document.getElementById('search-sort'),sd=document.getElementById('search-sortdir');
      if(si)si.value=searchSort;
      if(sd)sd.value=searchSortDir;
      updateSortArrows();
      recomputeSearchView(true,false);
    }
    function clickSortHeader(field){
      var st=nextSortState(field,searchSort,searchSortDir);
      applySearchSort(st.field,st.dir);
    }

    // filterByChips applies the selected chips to the local result set. Called
    // from the submit handler when only the keyword changed.
    function filterByChips(){
      if(!searchLoaded)return;
      searchKeyword=buildGroupKeyword();
      var kw=document.getElementById('search-keyword');if(kw)kw.value=searchKeyword;
      recomputeSearchView(true,true);
      var tbl=document.getElementById('search-results');
      if(tbl)tbl.scrollIntoView({block:'start'});
    }

    function applySearchState(st){
      searchAll=Array.isArray(st.all)?st.all:[];
      searchKeyword=st.keyword||'';
      searchSort=st.sort||'';
      searchSortDir=searchSort?(st.sortDir==='asc'?'asc':'desc'):'';
      if(st.pageSize>0)pageSize=st.pageSize;
      searchAllTags=Array.isArray(st.allTags)?st.allTags:[];
      searchAllGroups=Array.isArray(st.allGroups)?st.allGroups:[];
      window._currentAllTags=searchAllTags;
      window._currentAllGroups=searchAllGroups;
      var q=document.getElementById('search-q');if(q)q.value=st.query||'';
      var kw=document.getElementById('search-keyword');if(kw)kw.value=searchKeyword;
      var si=document.getElementById('search-sort');if(si)si.value=searchSort;
      var sd=document.getElementById('search-sortdir');if(sd)sd.value=searchSortDir;
      var sel=st.indexers||[];
      document.querySelectorAll('#search-form input[name=indexer]').forEach(function(c){c.checked=sel.indexOf(c.value)>=0;});
      searchLoaded=true;
      lastSearchParams=searchFormKey();
      currentPage=st.page>0?st.page:1;
      updateSortArrows();
      recomputeSearchView(false,true);
    }

    // initSearchClient: called from the shared script once its helper functions
    // (buildGroupChips, buildRowHTML, …) are defined.
    function initSearchClient(){
      if(!document.getElementById('search-results'))return;
      var el=document.getElementById('search-payload');
      var raw=el?el.textContent.trim():'';
      if(raw&&raw!=='null'){
        try{
          var p=JSON.parse(raw);
          searchAll=Array.isArray(p.results)?p.results:[];
          searchKeyword=p.keyword||'';
          searchSort=p.sort||'';
          searchSortDir=searchSort?(p.sortdir==='asc'?'asc':'desc'):'';
          if(p.page_size>0)pageSize=p.page_size;
          searchAllTags=Array.isArray(p.all_tags)?p.all_tags:[];
          searchAllGroups=Array.isArray(p.all_groups)?p.all_groups:[];
          window._currentAllTags=searchAllTags;
          window._currentAllGroups=searchAllGroups;
          var q=document.getElementById('search-q');if(q)q.value=p.query||'';
          var kw=document.getElementById('search-keyword');if(kw)kw.value=searchKeyword;
          var si=document.getElementById('search-sort');if(si)si.value=searchSort;
          var sd=document.getElementById('search-sortdir');if(sd)sd.value=searchSortDir;
          var sel=p.indexers||[];
          document.querySelectorAll('#search-form input[name=indexer]').forEach(function(c){c.checked=sel.indexOf(c.value)>=0;});
          searchLoaded=true;
          lastSearchParams=searchFormKey();
          currentPage=1;
          updateSortArrows();
          recomputeSearchView(true,true);
          return;
        }catch(e){console.error('search payload',e);}
      }
      // Links from Discover ("aggregated search") land here with autostart=1.
      // Start the async job instead of restoring a previous tab state.
      var params=new URLSearchParams(location.search);
      if(params.get('autostart')==='1'){
        var aq=params.get('q')||'';
        if(aq.trim()){
          var aqEl=document.getElementById('search-q');if(aqEl)aqEl.value=aq;
          var akw=document.getElementById('search-keyword');if(akw)akw.value='';
          searchKeyword='';
          setTimeout(function(){startAsyncSearch();},0);
          return;
        }
      }
      var st=loadSearchState();
      if(st)applySearchState(st);
    }

    </script>
    {{end}}

    <script>
    // === Shared: tag extraction, AI classification, chip rendering ===
    var activeRSSFilters=[];
    // Categories the user expanded/collapsed by hand; kept across chip-bar rebuilds.
    var expandedChipCats={};

    function updateRSSFilterTags(tags){
      window.activeRSSFilters=tags;
    }
    function updateChipBarFromFilters(){
      var bar=document.getElementById('group-chip-bar');if(!bar)return;
      var set=activeRSSFilters.map(function(t){return t.toLowerCase();});
      bar.querySelectorAll('span[data-filter]').forEach(function(c){
        var f=c.getAttribute('data-filter');
        var a=f===''?!activeRSSFilters.length:set.indexOf(f.toLowerCase())!==-1;
        c.classList.toggle('active',a);
      });
      var kw=document.getElementById('search-keyword');if(kw)kw.value=buildGroupKeyword();
    }
    // keywordGroups splits a keyword string into whitespace-separated groups
    // while keeping quoted values (tags that contain spaces) together.
    // Mirrors keywordfilter.SplitGroups on the server.
    function keywordGroups(s){
      var out=[],cur='',q=false,esc=false;
      for(var i=0;i<s.length;i++){
        var ch=s.charAt(i);
        if(q){
          if(esc){cur+=ch;esc=false;}
          else if(ch==='\\'){esc=true;}
          else if(ch==='"'){q=false;}
          else cur+=ch;
        }else if(ch==='"'){q=true;}
        else if(/\s/.test(ch)){if(cur){out.push(cur);cur='';}}
        else cur+=ch;
      }
      if(cur)out.push(cur);
      return out;
    }
    // keywordQuote wraps a value containing whitespace or quotes, so that a
    // multi-word title tag ("WebRip 1080p HEVC-10bit AAC") survives the
    // keyword round-trip as one group instead of being split on its spaces.
    function keywordQuote(t){var needsQuote=/[\s"]/.test(t);return needsQuote?'"'+t.replace(/\\/g,'\\\\').replace(/"/g,'\\"')+'"':t;}
    function buildGroupKeyword(){
      var bar=document.getElementById('group-chip-bar');if(!bar)return activeRSSFilters.join(' ');
      var grp={};bar.querySelectorAll('span[data-cat]').forEach(function(c){if(c.classList.contains('active')){var t=c.getAttribute('data-filter');var g=c.getAttribute('data-cat');if(t&&g){if(!grp[g])grp[g]=[];if(grp[g].indexOf(t)===-1)grp[g].push(t);}}});
      var parts=[];for(var g in grp){parts.push(g+':'+grp[g].map(keywordQuote).join('|'));}return parts.join(' ');
    }
    function extractSeason(text){
      var n=0,cn={一:1,二:2,三:3,四:4,五:5,六:6,七:7,八:8,九:9,十:10,十一:11,十二:12,十三:13,十四:14,十五:15,十六:16,十七:17,十八:18,十九:19,二十:20};
      var cm=text.match(/第([一二三四五六七八九十]+|\d+)\s*(季|期)/);if(cm)n=cn[cm[1]]||parseInt(cm[1])||0;
      if(!n){var sm=text.match(/Season\s*(\d+)/i);if(sm)n=parseInt(sm[1])||0;}
      if(!n){var sm2=text.match(/(\d+)(?:st|nd|rd|th)\s*Season/i);if(sm2)n=parseInt(sm2[1])||0;}
      return n>0&&n<=99?'S'+String(n).padStart(2,'0'):'';
    }
    function classifyTag(tag){
      var t=tag.toLowerCase();
      if(/^\d+\(\d+\)$/.test(tag)||/^\d{1,4}$/.test(tag)||/^(vol|volume|disc|cd|part|pt)[\s.]*\d+$/i.test(t))return null;
      if(/^s\d{2}$/.test(t))return{cat:'season',label:'季'};
      if(/^\d{3,4}[pi]$/.test(t)||/^4k$/i.test(t))return{cat:'resolution',label:'分辨率'};
      if(/^(x26[45]|hevc|avc|av1|vp\d|flac|aac|opus|ac3|ddp?|dts|truehd|pcm|alac)/i.test(t)||/^(hevc-10bit|avc\s*aac|flac\s*\d|aac\s*avc)/i.test(t))return{cat:'codec',label:'编码'};
      if(/^(web-dl|webrip|bdrip|bd|dvdrip|hdtv|tvrip|bluray|remux)/i.test(t)||/^(viutv|baha|iqiyi|b-global|cr|netflix|amazon|hulu|disney|bahamut|aniplus|at-x)/i.test(t))return{cat:'source',label:'来源'};
      if(/^(mp4|mkv|avi|ts|m2ts)$/i.test(t))return{cat:'container',label:'容器'};
      if(/^(cht|chs|jpn|eng|kor|繁|简|日|英|中|外挂|内封|内嵌|字幕)/i.test(t)||/^(简繁|繁简|繁体|简体|中文|日语|英语|韩语)/.test(tag))return{cat:'language',label:'语言'};
      // Group: only from server-validated data-group
      if(window._serverGroups&&window._serverGroups[tag])return{cat:'group',label:'字幕组'};
      return{cat:'other',label:'其他'};
    }
    function tagRowsWithGroup(table){
      if(!table)return[];var rows=table.querySelectorAll('tbody tr');if(!rows.length)return[];var groups=[],seen={};
      window._serverGroups=window._serverGroups||{};
      rows.forEach(function(tr){var g=tr.getAttribute('data-group');if(g)window._serverGroups[g]=true;});
      rows.forEach(function(tr){var g=tr.getAttribute('data-group');if(g)window._serverGroups[g]=true;
      var td=tr.querySelector('td:nth-child(2)');var text=td?td.textContent.trim():(tr.getAttribute('data-title')||'');var allTags=[];var re=/[\[【]([^\]】]{1,40})[\]】]/g;var m;while((m=re.exec(text))!==null){var tag=m[1].trim().replace(/^DBD制作组$/,'DBD-Raws').replace(/^桜都字幕組$/,'桜都字幕组');if(!tag||tag.length>40||/^\d+\(\d+\)$/.test(tag)||/^\d{1,4}$/.test(tag)||/^(vol|volume|disc|cd|part|pt|ep)[\s.]*\d+$/i.test(tag))continue;tag=tag.replace(/\s+/g,' ').trim();if(tag)allTags.push(tag);}
      if(!allTags.length){var fm=text.match(/^([A-Za-z0-9_-]{2,20})(?=\s*[\[/])/);if(fm)allTags.push(fm[1]);}
      var pt=text.replace(/\[[^\]]*\]/g,' ').replace(/\s+/g,' ').trim();var sTag=extractSeason(pt);if(sTag)allTags.push(sTag);
      var sm=text.match(/(?:^|\s)S(\d{1,3})\b(?![^\[\]]*\])/);if(sm&&parseInt(sm[1])<=99){var st='S'+String(parseInt(sm[1])).padStart(2,'0');if(allTags.indexOf(st)===-1)allTags.push(st);}
      tr.setAttribute('data-group',allTags.join(' '));
      allTags.forEach(function(g){var gk=g.toLowerCase();if(!seen[gk]){seen[gk]=true;groups.push(g);}});
      });return groups;
    }

    // Mutable tag lists: filled from the search payload / session snapshot by
    // initSearchClient once the page has rendered.
    window._currentAllTags=window._currentAllTags||[];
    window._currentAllGroups=window._currentAllGroups||[];

    function buildGroupChips(container,table,rssQuery){
      var allGroups=window._currentAllGroups||[];
      window._serverGroups={};
      if(allGroups&&allGroups.length){
        allGroups.forEach(function(g){window._serverGroups[g]=true;});
      }
      var clientGroups=tagRowsWithGroup(table);
      var allTags=window._currentAllTags||[];
      var groups;
      if(allTags&&allTags.length){
        groups=allTags.slice(); // copy
        // Merge active filter tags into groups so selections persist across rebuilds
        var gf=activeRSSFilters||[];
        if(gf.length){
          var seen={};
          groups.forEach(function(g){seen[g.toLowerCase()]=true;});
          gf.forEach(function(f){
            var t=f.trim();
            if(t&&!seen[t.toLowerCase()]){groups.push(t);seen[t.toLowerCase()]=true;}
          });
        }
      }else{
        groups=clientGroups;
      }
      var old=container.querySelector('#group-chip-bar');if(old)old.remove();
      if(!table.querySelectorAll('tbody tr').length&&!allTags.length)return;
      renderChipBar(container,table,groups,null,rssQuery);
    }

    function renderChipBar(container,table,groups,catMap,rssQuery){
      var bar=document.createElement('div');bar.id='group-chip-bar';bar.className='filter-bar';
      var kwEl=document.getElementById('search-keyword');var hasKw=kwEl&&kwEl.value.trim()!=='';var akw=kwEl?kwEl.value.trim().toLowerCase():'';var akwSet=[];if(akw){var ps=keywordGroups(akw);ps.forEach(function(p){var ci=p.indexOf(':');if(ci>0){p.substring(ci+1).split('|').forEach(function(t){akwSet.push(t);});}else{akwSet.push(p);}});}
      if(hasKw){activeRSSFilters=[];keywordGroups(kwEl.value.trim()).forEach(function(p){var ci=p.indexOf(':');if(ci>0)p=p.substring(ci+1);p.split('|').forEach(function(t){if(t)activeRSSFilters.push(t);});});updateRSSFilterTags(activeRSSFilters);}
      function mkChip(t,f,isA){var c=document.createElement('span');c.textContent=t;c.setAttribute('data-filter',f);c.className='filter-chip'+(isA?' active':'');return c;}
      var top=document.createElement('div');top.className='filter-row';top.appendChild(mkChip('全部','',!hasKw));
      var rss=document.createElement('span');rss.textContent='+ RSS';rss.id='chip-rss-btn';rss.className='filter-chip filter-chip-rss';
      rss.onclick=function(){
        var q=rssQuery||'';
        var u='/rss/search?q='+encodeURIComponent(q);
        var form=document.getElementById('search-form');
        if(form){
          var fd=new FormData(form);
          var s=fd.get('sort');if(s)u+='&sort='+encodeURIComponent(s);
          var idx=fd.getAll('indexer');if(idx.length)u+='&indexers='+encodeURIComponent(idx.join(','));
        }
        var fl=buildGroupKeyword();if(fl)u+='&keyword='+encodeURIComponent(fl);
        openSubForm(u,q);
      };
      top.appendChild(rss);bar.appendChild(top);
      var cats={},co=[],cl={group:'{{index .T "chip_group"}}',source:'{{index .T "chip_source"}}',codec:'{{index .T "chip_codec"}}',resolution:'{{index .T "chip_resolution"}}',language:'{{index .T "chip_language"}}',container:'{{index .T "chip_container"}}',season:'{{index .T "chip_season"}}',other:'{{index .T "chip_other"}}'};
      groups.forEach(function(g){var ck;if(catMap&&catMap[g])ck=catMap[g];else{var cl2=classifyTag(g);if(!cl2)return;ck=cl2.cat;}if(!cats[ck]){cats[ck]={label:cl[ck]||ck,tags:[],key:ck};co.push(ck);}cats[ck].tags.push(g);});
      co.forEach(function(ck){
        var cat=cats[ck];var row=document.createElement('div');row.className='filter-row';var lbl=document.createElement('span');lbl.style.cssText='font-size:10px;color:var(--muted);margin-right:2px;white-space:nowrap;opacity:0.7;cursor:pointer;';row.appendChild(lbl);
        // A category starts collapsed except 字幕组. It stays expanded while it
        // holds a selected tag, and a manual expand/collapse survives chip-bar
        // rebuilds through expandedChipCats.
        var hasSelected=cat.tags.some(function(g){return akwSet.indexOf(g.toLowerCase())!==-1;});
        var open=ck==='group'||hasSelected||!!expandedChipCats[ck];
        var cwrap=null;
        if(ck!=='group'){
          cwrap=document.createElement('span');cwrap.style.cssText=open?'':'display:none;';row.appendChild(cwrap);
          lbl.textContent=cat.label+'('+cat.tags.length+') '+(open?'▾':'▸');
          lbl.onclick=function(){
            var isOpen=cwrap.style.display!=='none';
            cwrap.style.display=isOpen?'none':'';
            lbl.textContent=cat.label+'('+cat.tags.length+') '+(isOpen?'▸':'▾');
            expandedChipCats[ck]=!isOpen;
          };
        }else{
          lbl.textContent=cat.label;
        }
        cat.tags.forEach(function(g){var ia=akwSet.indexOf(g.toLowerCase())!==-1;var c=mkChip(g,g,ia);c.setAttribute('data-cat',ck);(cwrap?cwrap:row).appendChild(c);});
        bar.appendChild(row);
      });
      bar.addEventListener('click',function(e){
        if(e.target.id==='chip-rss-btn')return;
        if(e.target.tagName!=='SPAN')return;
        var f=e.target.getAttribute('data-filter');
        if(f===undefined||f===null)return;
        if(f===''){
          bar.querySelectorAll('span[data-filter]').forEach(function(c){c.classList.remove('active');});
          e.target.classList.add('active');
          updateRSSFilterTags([]);
          var ke2=document.getElementById('search-keyword');if(ke2)ke2.value='';
        }else{
          e.target.classList.toggle('active');
          var ac=bar.querySelector('span[data-filter=""]');
          var act=[];
          bar.querySelectorAll('span[data-filter]:not([data-filter=""])').forEach(function(c){
            if(c.classList.contains('active'))act.push(c.getAttribute('data-filter'));
          });
          if(ac)ac.classList.toggle('active',!act.length);
          updateRSSFilterTags(act);
          var ke=document.getElementById('search-keyword');if(ke)ke.value=buildGroupKeyword();
        }
      });
      container.insertBefore(bar,table);
    }

    // Initialize the browser-side search cache (search page only; the function
    // is defined in the search page block above). Wait for DOMContentLoaded:
    // buildRowHTML and the pagination helpers live in the utility script block
    // further down the page, so they are not defined while this block runs.
    if(typeof initSearchClient==='function'){
      if(document.readyState==='loading')document.addEventListener('DOMContentLoaded',initSearchClient);
      else initSearchClient();
    }

    </script>

    <!-- discover page (TMDB) -->
    {{if eq .Page "discover"}}
    <style>
      .discover-hero{text-align:center;padding:20px 0 10px;}
      .discover-hero h2{font-size:22px;margin:0 0 6px;}
      .discover-hero p{color:var(--muted);font-size:13px;margin:0;}
      .discover-search{display:flex;gap:8px;max-width:560px;margin:0 auto;}
      .discover-search input{flex:1;height:44px;font-size:15px;padding:10px 14px;border-radius:10px;}
      .discover-search button{height:44px;min-height:44px;padding:10px 24px;font-size:14px;border-radius:10px;margin:0;}
      .tmdb-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(150px,1fr));gap:14px;margin-top:16px;}
      .tmdb-card{cursor:pointer;border-radius:12px;overflow:hidden;background:var(--card);border:1px solid var(--line);transition:all .2s;position:relative;}
      .tmdb-card:hover{transform:translateY(-4px);box-shadow:0 8px 24px rgba(0,0,0,.12);border-color:var(--accent);}
      .tmdb-card.selected{border:2px solid var(--accent);box-shadow:0 0 0 3px rgba(59,130,246,.25);}
      .tmdb-poster-wrap{position:relative;aspect-ratio:2/3;overflow:hidden;background:linear-gradient(135deg,#e5e7eb,#d1d5db);}
      .tmdb-poster{width:100%;height:100%;object-fit:cover;display:block;}
      .tmdb-poster-placeholder{width:100%;height:100%;display:flex;align-items:center;justify-content:center;font-size:36px;color:#9ca3af;}
      .tmdb-card-overlay{position:absolute;bottom:0;left:0;right:0;background:linear-gradient(transparent,rgba(0,0,0,.7));padding:24px 10px 10px;}
      .tmdb-card-title{font-size:13px;font-weight:600;color:#fff;line-height:1.3;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;text-shadow:0 1px 2px rgba(0,0,0,.5);}
      .tmdb-card-year{font-size:11px;color:rgba(255,255,255,.75);margin-top:2px;}
      .tmdb-card-type{position:absolute;top:8px;right:8px;background:rgba(0,0,0,.55);color:#fff;font-size:10px;padding:2px 8px;border-radius:10px;}
      .search-tabs{display:flex;align-items:center;gap:4px;width:fit-content;max-width:100%;margin:16px 0 0;padding:4px;background:rgba(255,255,255,.56);border:1px solid var(--line);border-radius:12px;box-shadow:0 1px 2px rgba(16,24,40,.03);}
      .search-tab{display:inline-flex;align-items:center;gap:5px;padding:7px 16px;border-radius:9px;font-size:13px;font-weight:500;color:var(--muted);cursor:pointer;transition:background .15s var(--ease),color .15s var(--ease),box-shadow .15s var(--ease);}
      .search-tab .ico-inline{width:15px;height:15px;margin-right:0;vertical-align:middle;}
      .search-tab:hover{background:rgba(255,255,255,.72);color:var(--btn-secondary-fg);}
      .search-tab.active{background:#fff;color:#0d7191;font-weight:600;box-shadow:0 1px 3px rgba(16,24,40,.08),0 3px 8px rgba(18,134,164,.08);}
      .season-select{display:flex;gap:8px;flex-wrap:wrap;margin-top:10px;}
      .season-chip{padding:6px 14px;border-radius:999px;font-size:13px;cursor:pointer;border:1px solid var(--btn-line);background:rgba(255,255,255,.62);color:var(--muted);transition:background .15s var(--ease),color .15s var(--ease),border-color .15s var(--ease),box-shadow .15s var(--ease);user-select:none;}
      .season-chip:hover{border-color:rgba(18,134,164,.30);color:var(--btn-secondary-fg);background:#fff;}
      .season-chip.active{background:var(--btn-secondary-bg);color:var(--btn-secondary-fg);border-color:var(--btn-secondary-line);font-weight:600;box-shadow:inset 0 0 0 1px rgba(18,134,164,.06);}
      .search-step{display:none;animation:fadeIn .25s ease;}
      .search-step.active{display:block;}
      @keyframes fadeIn{from{opacity:0;transform:translateY(8px);}to{opacity:1;transform:translateY(0);}}
      .confirm-bar{display:flex;align-items:center;gap:12px;padding:12px 16px;background:var(--bg);border-radius:12px;margin-top:14px;border:1px solid var(--line);}
      .confirm-bar .sel-title{font-weight:600;font-size:15px;flex:1;display:flex;align-items:center;gap:8px;}
      .confirm-bar .sel-poster{width:40px;height:56px;border-radius:6px;object-fit:cover;}
      .back-to-top{position:fixed;bottom:24px;right:24px;width:44px;height:44px;min-height:0;margin:0;padding:0;gap:0;line-height:1;border-radius:50%;background:rgba(255,255,255,.92);color:var(--btn-primary-end);border:1px solid rgba(15,127,155,.18);cursor:pointer;box-shadow:0 8px 22px rgba(16,112,138,.16);display:none;align-items:center;justify-content:center;font-size:19px;font-weight:600;z-index:100;transition:transform .16s var(--ease),box-shadow .16s var(--ease),background .16s var(--ease),color .16s var(--ease);}
      .back-to-top:hover{transform:translateY(-2px);background:linear-gradient(135deg,var(--btn-primary-start) 0%,var(--btn-primary-end) 100%);color:#fff;box-shadow:0 12px 26px rgba(16,112,138,.24);}
      .back-to-top:active{transform:scale(.95);}
      .back-to-top.show{display:flex;}
      /* detail modal */
      .detail-overlay{position:fixed;inset:0;z-index:200;background:rgba(0,0,0,.75);overflow-y:auto;display:flex;align-items:flex-start;justify-content:center;padding:24px 0;animation:fadeIn .2s ease;scrollbar-width:none;-ms-overflow-style:none;}
      .detail-overlay::-webkit-scrollbar{display:none;}
      .detail-card{position:relative;width:min(780px,94vw);background:var(--card);border-radius:16px;overflow:hidden;display:flex;flex-direction:column;box-shadow:0 20px 60px rgba(0,0,0,.35);margin:0 auto;}
      .detail-close{position:absolute;top:12px;right:12px;z-index:10;width:36px;height:36px;min-height:0;margin:0;padding:0;gap:0;line-height:1;border-radius:50%;background:rgba(255,255,255,.92);color:#40566b;border:1px solid rgba(255,255,255,.72);font-size:22px;font-weight:500;cursor:pointer;display:flex;align-items:center;justify-content:center;box-shadow:0 4px 14px rgba(15,23,42,.14);transition:background .16s var(--ease),color .16s var(--ease),transform .16s var(--ease),box-shadow .16s var(--ease);}
      .detail-close:hover{background:var(--btn-secondary-bg);color:var(--btn-secondary-fg);transform:scale(1.04);box-shadow:0 6px 18px rgba(15,23,42,.18);}
      .detail-close:active{transform:scale(.95);}
      .detail-backdrop-wrap{position:relative;width:100%;height:200px;overflow:hidden;flex-shrink:0;background:linear-gradient(135deg,#1e293b,#0f172a);}
      .detail-backdrop-img{width:100%;height:100%;object-fit:cover;opacity:.55;}
      .detail-body{display:flex;gap:20px;padding:0 24px 24px;margin-top:-60px;position:relative;z-index:2;}
      .detail-poster-col{flex-shrink:0;}
      .detail-poster-img{width:130px;height:195px;border-radius:10px;object-fit:cover;box-shadow:0 8px 24px rgba(0,0,0,.3);border:3px solid var(--card);}
      .detail-poster-placeholder{width:130px;height:195px;border-radius:10px;display:flex;align-items:center;justify-content:center;font-size:48px;background:linear-gradient(135deg,#374151,#1f2937);border:3px solid var(--card);}
      /* Genre filter chips under the trending tabs. Kept visually lighter than
         the tabs above so the two levels stay distinguishable. */
      .trending-filters{display:flex;align-items:center;gap:6px;flex-wrap:wrap;margin:10px 0 12px;}
      .trending-filters-label{font-size:11px;color:var(--muted);margin-right:2px;}
      .genre-chip{
        padding:4px 12px;border-radius:999px;font-size:12px;line-height:1.35;cursor:pointer;
        background:rgba(255,255,255,.62);border:1px solid var(--btn-line);color:var(--muted);
        transition:background .15s var(--ease),color .15s var(--ease),border-color .15s var(--ease),box-shadow .15s var(--ease);user-select:none;
      }
      .genre-chip:hover{border-color:rgba(18,134,164,.30);color:var(--btn-secondary-fg);background:#fff;}
      .genre-chip.active{background:var(--btn-secondary-bg);border-color:var(--btn-secondary-line);color:var(--btn-secondary-fg);font-weight:600;box-shadow:inset 0 0 0 1px rgba(18,134,164,.06);}
      .detail-info-col{flex:1;min-width:0;padding-top:60px;}
      .detail-info-col h2{margin:0 0 4px;font-size:22px;line-height:1.3;}
      .detail-info-col .detail-orig{font-size:13px;color:var(--muted);margin-bottom:6px;}
      .detail-tagline{font-size:14px;color:var(--accent);font-style:italic;margin:0 0 10px;}
      .detail-meta{display:flex;gap:14px;flex-wrap:wrap;font-size:13px;color:var(--muted);margin-bottom:8px;}
      .detail-meta span{display:inline-flex;align-items:center;gap:4px;}
      .detail-genres{display:flex;gap:6px;flex-wrap:wrap;margin-bottom:10px;}
      .detail-genre-chip{padding:3px 12px;border-radius:14px;font-size:11px;background:var(--bg);border:1px solid var(--line);color:var(--muted);}
      .detail-overview{font-size:13.5px;line-height:1.65;color:var(--text);margin-bottom:12px;}
      .detail-season-wrap{margin:10px 0;}
      .detail-season-wrap label{font-size:13px;color:var(--muted);display:block;margin-bottom:6px;}
      .detail-actions{display:flex;gap:10px;flex-wrap:wrap;margin-top:4px;}
      .detail-actions button{margin-top:0;}
      @media(max-width:600px){.detail-body{flex-direction:column;align-items:center;margin-top:-40px;padding:0 16px 16px;}.detail-info-col{padding-top:10px;}.detail-poster-img{width:100px;height:150px;}.detail-backdrop-wrap{height:140px;}}
      .tmdb-key-guide{max-width:640px;margin:20px auto 0;padding:18px 20px;border:1px solid var(--line);border-radius:12px;background:var(--card);}
      .tmdb-key-guide h3{font-size:16px;margin:0 0 8px;}
      .tmdb-key-guide .tmdb-key-steps{margin:0 0 14px;padding-left:20px;font-size:13px;line-height:1.9;}
    </style>
    <!-- TMDB setup guide. Shown when no key is saved, or switched to the
         invalid-key wording by showTMDBKeyGuide(true) when TMDB rejects the key. -->
    <div class="tmdb-key-guide" id="tmdb-key-guide"{{if not .TMDBMissing}} style="display:none;"{{end}}
      data-title-missing="{{index .T "tmdb_guide_missing_title"}}"
      data-title-invalid="{{index .T "tmdb_guide_invalid_title"}}"
      data-desc-missing="{{index .T "tmdb_guide_missing_desc"}}"
      data-desc-invalid="{{index .T "tmdb_guide_invalid_desc"}}">
      <h3 id="tmdb-key-guide-title">{{if .TMDBMissing}}{{index .T "tmdb_guide_missing_title"}}{{else}}{{index .T "tmdb_guide_invalid_title"}}{{end}}</h3>
      <p class="hint" id="tmdb-key-guide-desc" style="margin:0 0 12px;line-height:1.7;">{{if .TMDBMissing}}{{index .T "tmdb_guide_missing_desc"}}{{else}}{{index .T "tmdb_guide_invalid_desc"}}{{end}}</p>
      <ol class="tmdb-key-steps">
        <li>{{index .T "tmdb_guide_step1"}}</li>
        <li>{{index .T "tmdb_guide_step2"}}</li>
        <li>{{index .T "tmdb_guide_step3"}}</li>
      </ol>
      <div style="display:flex;gap:14px;align-items:center;flex-wrap:wrap;">
        <a href="/settings#tmdb" class="btn btn-primary">{{index .T "tmdb_guide_go_settings"}}</a>
        <a href="https://www.themoviedb.org/settings/api" target="_blank" rel="noopener" style="font-size:12px;color:var(--accent);">{{index .T "tmdb_guide_get_key"}}</a>
      </div>
    </div>
    <div id="discover-content"{{if .TMDBMissing}} style="display:none;"{{end}}>
    <div class="discover-hero">
      <h2>{{ico "tmdb"}}{{index .T "discover_title"}}</h2>
      <p>{{index .T "discover_subtitle"}}</p>
    </div>
    <div class="discover-search">
      <input type="text" id="tmdb-query" placeholder="{{index .T "discover_search_ph"}}" autofocus>
      <button class="btn btn-primary" onclick="doTMDBSearch()">{{index .T "discover_search_btn"}}</button>
    </div>
    <div id="tmdb-status" style="text-align:center;margin-top:8px;font-size:12px;color:var(--muted);min-height:20px;"></div>

    <div id="step-tmdb" class="search-step active">
      <div class="search-tabs" id="tmdb-tabs" style="display:none;">
        <div class="search-tab active" data-tab="movies" onclick="switchTMDTab('movies')">{{ico "film"}}{{index .T "trending_tab_movies"}}</div>
        <div class="search-tab" data-tab="tv" onclick="switchTMDTab('tv')">{{ico "tv"}}{{index .T "trending_tab_tv"}}</div>
      </div>
      <div class="tmdb-grid" id="tmdb-grid"></div>
    </div>

    <!-- Discover section.
         No heading: the tabs and filter rows below say what this is, and a title
         above them only repeated the page name. -->
    <div id="trending-section" style="margin-top:24px;">
      <div class="search-tabs" style="margin-bottom:0;">
        <div class="search-tab active" data-trending="movies" onclick="switchTrendingTab('movies')">{{ico "film"}}{{index .T "trending_tab_movies"}}</div>
        <div class="search-tab" data-trending="tv" onclick="switchTrendingTab('tv')">{{ico "tv"}}{{index .T "trending_tab_tv"}}</div>
      </div>
      <!-- Sort: popular vs newest. Two separate chips rather than a toggle, so
           the current mode is always visible. -->
      <div class="trending-filters" id="trending-sorts">
        <span class="trending-filters-label">{{index .T "trending_sort"}}</span>
        <span class="genre-chip active" data-sort="popularity" onclick="selectTrendingSort('popularity')">{{index .T "trending_sort_popular"}}</span>
        <span class="genre-chip" data-sort="date" onclick="selectTrendingSort('date')">{{index .T "trending_sort_new"}}</span>
      </div>
      <!-- Year. A short list rather than a picker: the useful choices are this
           year and the few before it. -->
      <div class="trending-filters" id="trending-years">
        <span class="trending-filters-label">{{index .T "trending_year"}}</span>
        <!-- Filled by JS so the range follows the calendar. -->
      </div>
      <!-- Genre filter. TMDB's trending endpoints take no genre argument, so a
           selection switches the request to /discover. -->
      <div class="trending-filters" id="trending-filters">
        <span class="trending-filters-label">{{index .T "trending_genre"}}</span>
        <!-- Filled by JS from /api/tmdb/genres, with "all" always first. -->
      </div>
      <!-- Language filter, by original language. -->
      <div class="trending-filters" id="trending-langs">
        <span class="trending-filters-label">{{index .T "trending_lang"}}</span>
        <!-- Filled by JS from /api/tmdb/genres?type=… (languages ride along). -->
      </div>
      <div class="tmdb-grid" id="trending-grid" style="min-height:120px;">
        <div style="grid-column:1/-1;text-align:center;padding:30px;color:var(--muted);">{{icoSpin}}</div>
      </div>
      <div style="text-align:center;margin-top:14px;" id="trending-more-wrap">
        <button id="btn-trending-more" class="btn btn-secondary btn-pill" onclick="loadMoreTrending()" style="display:none;">{{ico "download"}}{{index .T "trending_more"}}</button>
      </div>
    </div>
    </div>

    <div id="step-season" class="search-step">
      <div class="confirm-bar">
        <span class="sel-title" id="sel-title"></span>
        <button class="btn btn-neutral btn-sm" onclick="backToTMDB()" style="margin:0;">&larr; {{index .T "discover_back"}}</button>
      </div>
      <div style="margin-top:10px;font-size:13px;color:var(--muted);">{{index .T "discover_season_hint"}}</div>
      <div class="season-select" id="season-list"></div>
      <button id="btn-confirm-tv" class="btn btn-primary btn-lg" onclick="confirmTVSearch()" style="margin-top:14px;">{{ico "search"}}{{index .T "discover_search_series"}}</button>
    </div>

    <div id="step-confirm" class="search-step">
      <div class="confirm-bar">
        <span class="sel-title" id="confirm-title"></span>
        <button class="btn btn-neutral btn-sm" onclick="backToTMDB()" style="margin:0;">&larr; {{index .T "discover_choose_again"}}</button>
      </div>
      <div id="confirm-query" style="margin-top:10px;font-size:13px;color:var(--muted);"></div>
      <div style="display:flex;gap:10px;margin-top:14px;flex-wrap:wrap;">
        <button class="btn btn-primary btn-lg" onclick="doAggregatedSearch()">{{ico "download"}}{{index .T "discover_aggregate"}}</button>
        <button class="btn btn-secondary btn-lg" onclick="doAggregatedSearchRSS()">{{ico "book"}}{{index .T "discover_subscribe"}}</button>
      </div>
    </div>

    <!-- Detail Modal -->
    <div id="detail-modal" class="detail-overlay" style="display:none;" onclick="if(event.target===this)closeDetail()">
      <div class="detail-card">
        <button class="detail-close" onclick="closeDetail()">&times;</button>
        <div class="detail-backdrop-wrap">
          <img id="detail-backdrop" class="detail-backdrop-img" src="" alt="">
        </div>
        <div class="detail-body">
          <div class="detail-poster-col">
            <img id="detail-poster" class="detail-poster-img" src="" alt="" onerror="this.style.display='none';document.getElementById('detail-poster-ph').style.display='flex';">
        <div id="detail-poster-ph" class="detail-poster-placeholder" style="display:none;">{{ico "film"}}</div>
          </div>
          <div class="detail-info-col">
            <h2 id="detail-title"></h2>
            <div class="detail-orig" id="detail-orig"></div>
            <p class="detail-tagline" id="detail-tagline"></p>
            <div class="detail-meta" id="detail-meta"></div>
            <div class="detail-genres" id="detail-genres"></div>
            <p class="detail-overview" id="detail-overview"></p>
            <div class="detail-season-wrap" id="detail-season-wrap" style="display:none;">
              <label>{{ico "tv"}}{{index .T "discover_season_label"}}</label>
              <div class="season-select" id="detail-season-list"></div>
            </div>
            <div class="detail-actions">
              <button class="btn btn-primary btn-lg" onclick="detailGetResources()">{{ico "download"}}{{index .T "discover_get_resources"}}</button>
            </div>
          </div>
        </div>
      </div>
    </div>

    <script>
    var DISCOVER_I18N={
      searching:'{{index .T "discover_searching"}}',
      results:'{{index .T "discover_results_fmt"}}',
      noResults:'{{index .T "discover_no_results"}}',
      requestFailed:'{{index .T "discover_request_failed"}}',
      detailFailed:'{{index .T "discover_detail_failed"}}',
      allEpisodes:'{{index .T "discover_all_episodes"}}',
      seasonEpisodes:'{{index .T "discover_season_episodes"}}',
      seasonOnly:'{{index .T "discover_season_only"}}',
      votes:'{{index .T "discover_votes_fmt"}}',
      runtime:'{{index .T "discover_runtime_fmt"}}',
      seasons:'{{index .T "discover_seasons_fmt"}}',
      episodes:'{{index .T "discover_episodes_fmt"}}',
      noOverview:'{{index .T "discover_no_overview"}}',
      backToTop:'{{index .T "discover_back_top"}}'
    };
    function discoverFmt(template, values){
      return String(template).replace(/\{(\w+)\}/g,function(m,key){
        return values[key]!=null?String(values[key]):m;
      });
    }
    var tmdbMovies=[],tmdbTV=[];
    var detailData=null, detailSeason=0;

    // showTMDBKeyGuide swaps the discover content for the setup guide. Called
    // when an API response carries need_key (TMDB rejected the saved key).
    function showTMDBKeyGuide(invalid){
      var g=document.getElementById('tmdb-key-guide');
      if(!g)return;
      var t=document.getElementById('tmdb-key-guide-title');
      var d=document.getElementById('tmdb-key-guide-desc');
      var title=g.getAttribute(invalid?'data-title-invalid':'data-title-missing');
      var desc=g.getAttribute(invalid?'data-desc-invalid':'data-desc-missing');
      if(t&&title)t.textContent=title;
      if(d&&desc)d.textContent=desc;
      g.style.display='';
      var c=document.getElementById('discover-content');
      if(c)c.style.display='none';
      var s=document.getElementById('tmdb-status');
      if(s)s.textContent='';
    }

    document.getElementById('tmdb-query').addEventListener('keydown',function(e){if(e.key==='Enter')doTMDBSearch();});

    async function doTMDBSearch(){
      var q=document.getElementById('tmdb-query').value.trim();
      if(!q)return;
      document.getElementById('tmdb-status').innerHTML='<span style="display:inline-block;width:16px;height:16px;border:2px solid var(--line);border-top-color:var(--accent);border-radius:50%;animation:spin .6s linear infinite;vertical-align:middle;margin-right:6px;"></span>'+escHTML(DISCOVER_I18N.searching);
      try{
        var r=await fetch('/api/tmdb/search?q='+encodeURIComponent(q));
        var j=await r.json();
        if(j.error){if(j.need_key){showTMDBKeyGuide(true);return;}document.getElementById('tmdb-status').textContent='!'+j.error;return;}
        tmdbMovies=j.movies||[];tmdbTV=j.tv||[];
        var total=tmdbMovies.length+tmdbTV.length;
        document.getElementById('tmdb-status').textContent=discoverFmt(DISCOVER_I18N.results,{total:total,movies:tmdbMovies.length,tv:tmdbTV.length});
        document.getElementById('tmdb-tabs').style.display=tmdbMovies.length&&tmdbTV.length?'flex':(total?'flex':'none');
        var startTab=tmdbMovies.length?'movies':'tv';
        document.querySelectorAll('.search-tab').forEach(function(t){t.classList.toggle('active',t.getAttribute('data-tab')===startTab);});
        renderTMDBCards(startTab);
        showStep('step-tmdb');
      }catch(e){document.getElementById('tmdb-status').textContent='!'+DISCOVER_I18N.requestFailed+e.message;}
    }

    function switchTMDTab(tab){
      document.querySelectorAll('.search-tab').forEach(function(t){t.classList.toggle('active',t.getAttribute('data-tab')===tab);});
      renderTMDBCards(tab);
    }

    function renderTMDBCards(tab){
      var items=tab==='movies'?tmdbMovies:tmdbTV;
      var grid=document.getElementById('tmdb-grid');
      if(!items.length){grid.innerHTML='<div style="grid-column:1/-1;text-align:center;padding:40px;color:var(--muted);">'+escHTML(DISCOVER_I18N.noResults)+'</div>';return;}
      grid.innerHTML=items.map(function(it){return tmdbCardHTML(it);}).join('');
    }

    async function selectTMDB(mediaType,id){
      document.querySelectorAll('.tmdb-card').forEach(function(c){c.classList.toggle('selected',c.getAttribute('data-id')==String(id));});
      try{
        var r=await fetch('/api/tmdb/detail?type='+encodeURIComponent(mediaType)+'&id='+id);
        var d=await r.json();
        if(d.error){if(d.need_key){closeDetail();showTMDBKeyGuide(true);return;}alert(DISCOVER_I18N.detailFailed+d.error);return;}
        detailData=d; detailSeason=0;
        if(mediaType==='movie'){
          showDetail(d,0);
        }else{
          showTVSeasonSelect(d);
        }
      }catch(e){alert(DISCOVER_I18N.requestFailed+e.message);}
    }

    function showTVSeasonSelect(d){
      detailData=d;
      var wrap=document.getElementById('detail-season-wrap');
      var list=document.getElementById('detail-season-list');
      wrap.style.display='block';
      var seasons=d.seasons||[];
      var html='<span class="season-chip active" onclick="pickSeason(0,this)">'+escHTML(discoverFmt(DISCOVER_I18N.allEpisodes,{count:d.num_episodes||'?'}))+'</span>';
      for(var i=0;i<seasons.length;i++){
        var s=seasons[i];
        html+='<span class="season-chip" onclick="pickSeason('+s.season_number+',this)">'+escHTML(discoverFmt(DISCOVER_I18N.seasonEpisodes,{season:s.season_number,count:s.episode_count}))+'</span>';
      }
      if(!seasons.length){
        for(var s=1;s<=(d.num_seasons||1);s++){html+='<span class="season-chip" onclick="pickSeason('+s+',this)">'+escHTML(discoverFmt(DISCOVER_I18N.seasonOnly,{season:s}))+'</span>';}
      }
      list.innerHTML=html;
      detailSeason=0;
      fillDetailCard(d);
      document.querySelector('.detail-actions').style.display='none';
      document.getElementById('detail-modal').style.display='flex';
      document.body.style.overflow='hidden';
    }

    function pickSeason(season,el){
      detailSeason=season;
      document.querySelectorAll('#detail-season-list .season-chip').forEach(function(c){c.classList.remove('active');});
      el.classList.add('active');
      document.querySelector('.detail-actions').style.display='';
    }

    function showDetail(d,season){
      fillDetailCard(d);
      document.getElementById('detail-season-wrap').style.display='none';
      document.querySelector('.detail-actions').style.display='';
      detailSeason=season||0;
      document.getElementById('detail-modal').style.display='flex';
      document.body.style.overflow='hidden';
    }

    function fillDetailCard(d){
      document.getElementById('detail-backdrop').src=d.backdrop||'';
      var posterImg=document.getElementById('detail-poster');
      var posterPh=document.getElementById('detail-poster-ph');
      if(d.poster){posterImg.src=d.poster;posterImg.style.display='';posterPh.style.display='none';}
      else{posterImg.style.display='none';posterPh.style.display='flex';posterPh.textContent=d.media_type==='movie'?'film':'tv';}
      document.getElementById('detail-title').textContent=d.title+' ('+d.year+')';
      var orig=document.getElementById('detail-orig');
      orig.textContent=d.original_title&&d.original_title!==d.title?d.original_title:'';
      orig.style.display=orig.textContent?'':'none';
      var tl=document.getElementById('detail-tagline');
      tl.textContent=d.tagline||'';
      tl.style.display=d.tagline?'':'none';
      // Meta
      var meta=[];
      if(d.vote_average>0)meta.push('⭐ '+d.vote_average.toFixed(1)+' '+discoverFmt(DISCOVER_I18N.votes,{count:d.vote_count}));
      if(d.media_type==='movie'&&d.runtime>0)meta.push('⏱ '+discoverFmt(DISCOVER_I18N.runtime,{count:d.runtime}));
      if(d.status)meta.push(d.status);
      if(d.media_type==='tv'){
        if(d.num_seasons>0)meta.push(discoverFmt(DISCOVER_I18N.seasons,{count:d.num_seasons}));
        if(d.num_episodes>0)meta.push(discoverFmt(DISCOVER_I18N.episodes,{count:d.num_episodes}));
      }
      document.getElementById('detail-meta').innerHTML=meta.map(function(m){return '<span>'+m+'</span>';}).join('');
      // Genres
      var genres=d.genres||[];
      document.getElementById('detail-genres').innerHTML=genres.map(function(g){return '<span class="detail-genre-chip">'+g+'</span>';}).join('');
      // Overview
      document.getElementById('detail-overview').textContent=d.overview||DISCOVER_I18N.noOverview;
    }

    function closeDetail(){
      document.getElementById('detail-modal').style.display='none';
      document.body.style.overflow='';
      detailData=null;detailSeason=0;
      document.querySelectorAll('.tmdb-card').forEach(function(c){c.classList.remove('selected');});
    }

    function detailGetResources(){
      if(!detailData)return;
      var query=detailData.title;
      if(detailData.media_type==='tv'&&detailSeason>0)query+=' S'+String(detailSeason).padStart(2,'0');
      goSearch(query,false);
    }

    function goSearch(query,subscribe){
      // Land on the search page and let its async flow show live per-indexer
      // progress (and load the uncapped result set).
      location.href='/search?q='+encodeURIComponent(query)+'&autostart=1';
    }

    // Legacy step-confirm flow (kept for keyboard-only / accessibility fallback)
    var selectedItem=null, selectedSeason=0;
    function showStep(id){document.querySelectorAll('.search-step').forEach(function(s){s.classList.remove('active');});var el=document.getElementById(id);if(el)el.classList.add('active');}
    function backToTMDB(){showStep('step-tmdb');selectedItem=null;selectedSeason=0;closeDetail();}
    function doAggregatedSearch(){
      var query=selectedItem?selectedItem.title:document.getElementById('tmdb-query').value.trim();
      if(selectedItem&&selectedItem.media_type==='tv'&&selectedSeason>0)query+=' S'+String(selectedSeason).padStart(2,'0');
      var cat=selectedItem?(selectedItem.media_type==='movie'?'movie':'tv'):'';
      goSearch(query,false);
    }
    function doAggregatedSearchRSS(){
      var query=selectedItem?selectedItem.title:document.getElementById('tmdb-query').value.trim();
      if(selectedItem&&selectedItem.media_type==='tv'&&selectedSeason>0)query+=' S'+String(selectedSeason).padStart(2,'0');
      goSearch(query,true);
    }

    // --- Trending ---
    var trendingMovies=[],trendingTV=[],trendingPage=1,trendingTab='movies';
    // Selected genre id: 0 means no filter (plain trending).
    var trendingGenre=0,trendingGenres=[];
    // 'popularity' or 'date'; date gives the newest-first view.
    var trendingSort='popularity';
    // Selected release year: 0 means any year.
    var trendingYear=0;
    // Selected original language; '' means any.
    var trendingLang='';
    var trendingLangs=[];

    function switchTrendingTab(tab){
      if(trendingTab===tab&&trendingMovies.length)return;
      trendingTab=tab;
      document.querySelectorAll('[data-trending]').forEach(function(t){t.classList.toggle('active',t.getAttribute('data-trending')===tab);});
      // The genre list belongs to the media type, so it has to be rebuilt before
      // the cards are shown — otherwise the chips would offer genres the new type
      // does not have.
      loadTrendingGenres();
      renderTrendingCards(tab);
    }

    // loadTrendingGenres fills the chip row for the current media type.
    //
    // The genre lists differ between films and series (Horror exists for films
    // only; Kids and Reality for series only), so this is re-run whenever the tab
    // changes. A previously selected genre that does not exist in the new list is
    // dropped rather than kept, because sending it would return nothing.
    async function loadTrendingGenres(){
      var box=document.getElementById('trending-filters');
      if(!box)return;
      var media=trendingTab==='movies'?'movie':'tv';
      try{
        var r=await fetch('/api/tmdb/genres?type='+media);
        var j=await r.json();
        trendingGenres=j.genres||[];
      }catch(e){ trendingGenres=[]; }
      var stillValid=false;
      trendingGenres.forEach(function(g){if(g.id===trendingGenre)stillValid=true;});
      if(!stillValid)trendingGenre=0;
      var h='<span class="trending-filters-label">{{index .T "trending_genre"}}</span>';
      h+='<span class="genre-chip'+(trendingGenre===0?' active':'')+'" data-genre="0" onclick="selectTrendingGenre(0)">{{index .T "trending_genre_all"}}</span>';
      trendingGenres.forEach(function(g){
        h+='<span class="genre-chip'+(trendingGenre===g.id?' active':'')+'" data-genre="'+g.id+'" onclick="selectTrendingGenre('+g.id+')">'+escHTML(g.name)+'</span>';
      });
      box.innerHTML=h;
    }


    // reloadTrending clears the cached lists and refetches.
    //
    // Both the genre and the sort invalidate what is on screen: the cached rows
    // belong to the previous query, and appending to them would mix two
    // different orderings.
    function reloadTrending(){
      trendingMovies=[];trendingTV=[];trendingPage=1;
      var grid=document.getElementById('trending-grid');
      if(grid)grid.innerHTML='<div style="grid-column:1/-1;text-align:center;padding:30px;color:var(--muted);">'+ICO('loading',true)+'</div>';
      loadTrending();
    }

    function selectTrendingGenre(id){
      if(trendingGenre===id)return;
      trendingGenre=id;
      document.querySelectorAll('#trending-filters .genre-chip').forEach(function(c){
        c.classList.toggle('active',Number(c.getAttribute('data-genre'))===id);
      });
      reloadTrending();
    }

    function selectTrendingSort(sort){
      if(trendingSort===sort)return;
      trendingSort=sort;
      document.querySelectorAll('#trending-sorts .genre-chip').forEach(function(c){
        c.classList.toggle('active',c.getAttribute('data-sort')===sort);
      });
      reloadTrending();
    }

    function selectTrendingYear(year){
      if(trendingYear===year)return;
      trendingYear=year;
      document.querySelectorAll('#trending-years .genre-chip').forEach(function(c){
        c.classList.toggle('active',Number(c.getAttribute('data-year'))===year);
      });
      reloadTrending();
    }

    function selectTrendingLang(code){
      if(trendingLang===code)return;
      trendingLang=code;
      document.querySelectorAll('#trending-langs .genre-chip').forEach(function(c){
        c.classList.toggle('active',c.getAttribute('data-lang')===code);
      });
      reloadTrending();
    }

    // loadTrendingLangs fills the language row. The list is short and fixed, so
    // it is fetched once.
    async function loadTrendingLangs(){
      var box=document.getElementById('trending-langs');
      if(!box)return;
      try{
        var r=await fetch('/api/tmdb/languages');
        var j=await r.json();
        trendingLangs=j.languages||[];
      }catch(e){ trendingLangs=[]; }
      var h='<span class="trending-filters-label">{{index .T "trending_lang"}}</span>';
      h+='<span class="genre-chip'+(trendingLang===''?' active':'')+'" data-lang="" onclick="selectTrendingLang(\'\')">{{index .T "trending_lang_all"}}</span>';
      trendingLangs.forEach(function(l){
        h+='<span class="genre-chip'+(trendingLang===l.code?' active':'')+'" data-lang="'+l.code+'" onclick="selectTrendingLang(\''+l.code+'\')">'+escHTML(l.name)+'</span>';
      });
      box.innerHTML=h;
    }

    function renderTrendingCards(tab){
      var items=tab==='movies'?trendingMovies:trendingTV;
      var grid=document.getElementById('trending-grid');
      var moreBtn=document.getElementById('btn-trending-more');
      if(!items.length){
        grid.innerHTML='<div style="grid-column:1/-1;text-align:center;padding:30px;color:var(--muted);">{{index .T "trending_empty"}}</div>';
        if(moreBtn)moreBtn.style.display='none';
        return;
      }
      grid.innerHTML=items.map(function(it){return tmdbCardHTML(it);}).join('');
      if(moreBtn)moreBtn.style.display='';
    }

    // trendingQuery builds the request for the current tab, filter and ordering.
    function trendingQuery(page){
      var q='/api/tmdb/trending?page='+page;
      if(trendingGenre>0)q+='&genre='+trendingGenre;
      if(trendingSort==='date')q+='&sort=date';
      if(trendingYear>0)q+='&year='+trendingYear;
      if(trendingLang)q+='&lang='+trendingLang;
      return q;
    }

    async function loadTrending(){
      var grid=document.getElementById('trending-grid');
      if(grid)grid.innerHTML='<div style="grid-column:1/-1;text-align:center;padding:30px;color:var(--muted);">'+ICO('loading',true)+'</div>';
      try{
        var r=await fetch(trendingQuery(1));
        var j=await r.json();
        if(j.error){
          if(j.need_key){showTMDBKeyGuide(true);return;}
          if(grid)grid.innerHTML='<div style="grid-column:1/-1;text-align:center;padding:30px;color:var(--muted);">'+escHTML(j.error)+'</div>';
          return;
        }
        trendingMovies=j.movies||[];trendingTV=j.tv||[];trendingPage=1;
        renderTrendingCards(trendingTab);
      }catch(e){}
    }

    async function loadMoreTrending(){
      var btn=document.getElementById('btn-trending-more');
      if(!btn||btn.disabled)return;
      btn.innerHTML=ICO('loading',true);btn.disabled=true;
      var moreLabel='{{index .T "trending_more"}}';
      var next=trendingPage+1;
      try{
        var r=await fetch(trendingQuery(next));
        var j=await r.json();
        if(j.error){if(j.need_key){showTMDBKeyGuide(true);}btn.innerHTML=moreLabel;btn.disabled=false;return;}
        var newMovies=j.movies||[],newTV=j.tv||[];
        if(!newMovies.length&&!newTV.length){
          btn.innerHTML=ICO('check')+'{{index .T "trending_all_loaded"}}';btn.disabled=true;return;
        }
        trendingPage=next;
        var grid=document.getElementById('trending-grid');
        var frag=document.createDocumentFragment();
        var items=trendingTab==='movies'?newMovies:newTV;
        items.forEach(function(it){
          var div=document.createElement('div');div.className='tmdb-card';
          var mt=it.media_type==='movie'?'movie':'tv';
          var id=parseInt(it.id,10)||0;
          div.setAttribute('onclick',"selectTMDB('"+mt+"',"+id+")");
          div.setAttribute('data-type',mt);div.setAttribute('data-id',String(id));
          div.innerHTML=tmdbCardInnerHTML(it);
          frag.appendChild(div);
        });
        grid.appendChild(frag);
        trendingMovies=trendingMovies.concat(newMovies);
        trendingTV=trendingTV.concat(newTV);
        btn.innerHTML=moreLabel;btn.disabled=false;
      }catch(e){btn.innerHTML=moreLabel;btn.disabled=false;}
    }

    // renderTrendingYears fills the year chips: this year and the four before it.
    //
    // Built here rather than server-side so the list stays correct across a year
    // boundary without a rebuild.
    function renderTrendingYears(){
      var box=document.getElementById('trending-years');
      if(!box)return;
      var h='<span class="trending-filters-label">{{index .T "trending_year"}}</span>';
      h+='<span class="genre-chip'+(trendingYear===0?' active':'')+'" data-year="0" onclick="selectTrendingYear(0)">{{index .T "trending_year_all"}}</span>';
      var thisYear=new Date().getFullYear();
      for(var y=thisYear;y>thisYear-5;y--){
        h+='<span class="genre-chip'+(trendingYear===y?' active':'')+'" data-year="'+y+'" onclick="selectTrendingYear('+y+')">'+y+'</span>';
      }
      box.innerHTML=h;
    }

    var tmdbKeyMissing={{if .TMDBMissing}}true{{else}}false{{end}};
    renderTrendingYears();
    loadTrendingLangs();
    loadTrendingGenres();
    if(!tmdbKeyMissing)loadTrending();
    var trendingObserver=new IntersectionObserver(function(entries){
      if(entries[0].isIntersecting){loadMoreTrending();}
    },{rootMargin:'200px'});
    var observeBtn=function(){var b=document.getElementById('btn-trending-more');if(b&&b.style.display!=='none')trendingObserver.observe(b);};
    var origRenderTrending=renderTrendingCards;
    renderTrendingCards=function(tab){origRenderTrending(tab);setTimeout(observeBtn,100);};
    // Back to top
    var backBtn=document.createElement('button');
    backBtn.className='back-to-top';backBtn.innerHTML='↑';backBtn.title=DISCOVER_I18N.backToTop;
    backBtn.onclick=function(){window.scrollTo({top:0,behavior:'smooth'});};
    document.body.appendChild(backBtn);
    window.addEventListener('scroll',function(){backBtn.classList.toggle('show',window.scrollY>400);});
    </script>
    {{end}}

    <!-- about page -->
    {{if eq .Page "about"}}
    <div class="card panel">
      <h2>{{index .T "about_title"}}</h2>
      <p style="font-size:14px;line-height:1.8;">{{index .T "about_desc"}}</p>
      <div style="margin-top:16px;display:flex;flex-wrap:wrap;gap:12px;">
        <span class="badge badge-running">Go</span>
        <span class="badge badge-running">SQLite</span>
        <span class="badge badge-done">115 API</span>
        <span class="badge badge-done">Torznab</span>
        <span class="badge badge-done">Docker</span>
      </div>
      <div style="margin-top:16px;padding:12px;background:#f8fafc;border-radius:10px;border:1px solid var(--line);">
        <table style="width:100%;font-size:13px;border-collapse:collapse;">
          <tr><td style="padding:4px 0;color:var(--muted);width:80px;">{{index .T "about_version"}}</td><td><strong>{{if .AboutVersion}}pan-fetcher {{.AboutVersion}}{{else}}{{index .T "about_version_error"}}{{end}}</strong></td></tr>
          <tr><td style="padding:4px 0;color:var(--muted);">Go</td><td>1.25</td></tr>
          <tr><td style="padding:4px 0;color:var(--muted);">{{index .T "about_platform"}}</td><td>{{index .T "about_platform_value"}}</td></tr>
          <tr><td style="padding:4px 0;color:var(--muted);">{{index .T "about_search_backend"}}</td><td>{{index .T "about_search_backend_value"}}</td></tr>
        </table>
      </div>
    </div>

    <!-- author -->
    <div class="card panel" style="margin-top:12px;">
      <h3 style="margin:0 0 8px;">{{ico "user"}}{{index .T "about_author_title"}}</h3>
      <p style="font-size:13px;line-height:1.8;margin:0 0 10px;">{{index .T "about_author_desc"}}</p>
      <div style="display:flex;flex-wrap:wrap;gap:10px;align-items:center;font-size:13px;">
        <a href="https://www8ld.com/" target="_blank" rel="noopener" class="btn btn-primary">
          {{ico "external"}}{{index .T "about_author_site"}}
        </a>
        <a href="https://github.com/lingeringdawn" target="_blank" rel="noopener">GitHub</a>
      </div>
      <div class="hint" style="margin-top:8px;font-size:12px;">www8ld.com</div>
    </div>

    <div class="card panel" style="margin-top:12px;">
      <h3 style="margin:0 0 8px;">{{ico "link"}}{{index .T "about_links"}}</h3>
      <div style="display:flex;flex-wrap:wrap;gap:12px;font-size:13px;">
        <a href="https://github.com/lingeringdawn/pan-fetcher" target="_blank" rel="noopener">GitHub</a>
        <span style="color:var(--line);">|</span>
        <a href="https://github.com/lingeringdawn/pan-fetcher/releases" target="_blank" rel="noopener">Releases</a>
        <span style="color:var(--line);">|</span>
        <a href="https://github.com/lingeringdawn/pan-fetcher/issues" target="_blank" rel="noopener">Issues</a>
        <span style="color:var(--line);">|</span>
        <a href="https://github.com/lingeringdawn/pan-fetcher/blob/master/CHANGELOG.md" target="_blank" rel="noopener">{{index .T "about_changelog"}}</a>
      </div>
    </div>
    <div class="card panel" style="margin-top:12px;">
      <p style="font-size:12px;color:var(--muted);margin:0;">
        {{index .T "about_based_on"}}
        <a href="https://github.com/zhifengle/rss2cloud" target="_blank" rel="noopener">rss2cloud</a>
        &nbsp;·&nbsp;
        <a href="https://github.com/Jackett/Jackett" target="_blank" rel="noopener">Jackett</a>
        &nbsp;·&nbsp;
        <a href="https://github.com/Nahuimi/elevengo" target="_blank" rel="noopener">elevengo</a>
      </p>
      <p class="hint" style="margin-top:8px;">© 2025-2026 pan-fetcher</p>
    </div>
    {{end}}

    <!-- shared utility functions -->
    <script>
      function clearSearchState(){
        try{
          sessionStorage.removeItem('pan-fetcher-search-v2');
          sessionStorage.removeItem('pan-fetcher-query');
          sessionStorage.removeItem('pan-fetcher-page');
          sessionStorage.removeItem('pan-fetcher-last-params');
        }catch(e){}
      }
      function refreshSearch(){ clearSearchState(); location.href='/search'; }
      function clearSearch(){ clearSearchState(); location.href='/search'; }
      // Bulk selection: every result row carries a checkbox and the toolbar above
      // the table acts on whatever is ticked. Each pending entry keeps its title,
      // otherwise the notification has no name to show and prints the raw link.
      var pendingItems=[];

      // Note: searchTotal, pageSize, currentPage, totalPages, searchDone
      // are declared above in the search page template section.

      function buildRowHTML(item, idx, pageStart){
        var num=pageStart+idx+1;
        // Indexer titles and URLs are attacker-controlled upstream data. Never
        // concatenate them into HTML unescaped, and only link to allowed schemes.
        var title=escHTML(item.title||'');
        var href=safeHref(item.page_url);
        if(href){title='<a href="'+escHTML(href)+'" target="_blank" rel="noopener noreferrer">'+title+'</a>';}
        var magnet=safeHref(item.magnet_url);
        var check=magnet?'<input type="checkbox" class="result-check" data-magnet="'+escHTML(magnet)+'" data-title="'+escHTML(item.title)+'" onchange="updateSelectedCount()" style="cursor:pointer;">':'';
        var seeders=parseInt(item.seeders,10)||0;
        return '<tr data-title="'+escHTML(item.title)+'" data-group="'+escHTML(item.group)+'"><td class="muted" style="font-size:11px;text-align:center;">'+num+'</td><td>'+title+'</td><td class="muted">'+escHTML(item.size||'-')+'</td><td>'+seeders+'</td><td class="muted" style="font-size:11px;">'+escHTML(item.date||'')+'</td><td class="muted">'+escHTML(item.indexer||'')+'</td><td style="text-align:center;">'+check+'</td></tr>';
      }

      function renderPagination(){
        var bar=document.getElementById('pagination-bar');
        if(!bar)return;
        var tbl=document.getElementById('search-results');
        if(!tbl||!tbl.querySelector('tbody tr')){bar.innerHTML='';return;}
        if(totalPages<=1){bar.innerHTML='<span style="font-size:11px;color:var(--muted);">{{index .T "page_total"}}</span>'.replace('%d',searchTotal);return;}
        var html='';
        html+='<button class="btn btn-neutral btn-sm btn-pagination" onclick="goToPage('+(currentPage-1)+')" '+(currentPage<=1?'disabled':'')+'>{{index .T "page_prev"}}</button>';
        var start=Math.max(1,currentPage-2);
        var end=Math.min(totalPages,currentPage+2);
        if(start>1){html+='<button class="btn btn-neutral btn-sm btn-pagination" onclick="goToPage(1)">1</button>';if(start>2)html+='<span class="page-ellipsis">…</span>';}
        for(var i=start;i<=end;i++){
          var isCurrent=i===currentPage;
          html+='<button class="btn btn-sm btn-pagination '+(isCurrent?'btn-secondary is-current':'btn-neutral')+'" onclick="goToPage('+i+')" '+(isCurrent?'disabled aria-current="page"':'')+'>'+i+'</button>';
        }
        if(end<totalPages){if(end<totalPages-1)html+='<span class="page-ellipsis">…</span>';html+='<button class="btn btn-neutral btn-sm btn-pagination" onclick="goToPage('+totalPages+')">'+totalPages+'</button>';}
        html+='<button class="btn btn-neutral btn-sm btn-pagination" onclick="goToPage('+(currentPage+1)+')" '+(currentPage>=totalPages?'disabled':'')+'>{{index .T "page_next"}}</button>';
        html+=' <span class="page-total">{{index .T "page_total"}}</span>'.replace('%d',searchTotal);
        bar.innerHTML=html;
      }

      // goToPage paginates the browser-side result set; no request needed.
      function goToPage(page){
        if(!searchLoaded||page<1||page>totalPages||page===currentPage)return;
        currentPage=page;
        recomputeSearchView(false,false);
        var tbl=document.getElementById('search-results');
        if(tbl)tbl.scrollIntoView({block:'start'});
      }

      // Init pagination bar on page load
      renderPagination();
      function selectedResults(){
        return Array.prototype.slice.call(document.querySelectorAll('.result-check:checked'));
      }
      function updateSelectedCount(){
        var boxes=document.querySelectorAll('.result-check');
        var n=selectedResults().length;
        var label=document.getElementById('batch-count');
        if(label)label.textContent = n ? '{{index .T "batch_selected"}}'.replace('%d', n) : '{{index .T "batch_none_selected"}}';
        var btn=document.getElementById('batch-add-btn');
        if(btn){btn.disabled = n===0;}
        var all=document.getElementById('select-all-results');
        if(all){
          all.checked = n>0 && n===boxes.length;
          all.indeterminate = n>0 && n<boxes.length;
        }
      }
      function toggleSelectAllResults(checked){
        document.querySelectorAll('.result-check').forEach(function(cb){cb.checked=checked;});
        updateSelectedCount();
      }
      function addSelectedTasks(){
        var items=selectedResults();
        pendingItems=items.map(function(el){
          return {magnet: el.getAttribute('data-magnet'), title: el.getAttribute('data-title')||''};
        }).filter(function(x){return x.magnet;});
        if(!pendingItems.length)return;
        window._browseShowSubdir=true;
        browseCallback=function(id){
          var box=document.getElementById('browse-subdir');
          var sp=box?box.value.trim():'';
          closeModal();
          doAddTasks(id,sp);
        };
        browseDirs('0');
      }
      async function doAddTasks(cid,savepath){
        closeModal();
        if(!pendingItems.length)return;
        var count=pendingItems.length;
        try{
          var tasks=pendingItems.map(function(x){return x.magnet;});
          var titles=pendingItems.map(function(x){return x.title;});
          var body='tasks='+encodeURIComponent(tasks.join('\n'))
            +'&titles='+encodeURIComponent(titles.join('\n'));
          if(cid&&cid!=='0')body+='&cid='+encodeURIComponent(cid);
          if(savepath)body+='&savepath='+encodeURIComponent(savepath);
          var r=await fetch('/add',{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded','X-Requested-With':'XMLHttpRequest'},body:body});
          var j=await r.json();
          if(j.status==='ok'){
            alertModal(j.message||'{{index .T "batch_added"}}'.replace('%d',count));
            document.querySelectorAll('.result-check').forEach(function(cb){cb.checked=false;});
            var all=document.getElementById('select-all-results');
            if(all){all.checked=false;all.indeterminate=false;}
            updateSelectedCount();
          }else{
            alertModal(j.message||'{{index .T "add_failed"}}');
          }
        }catch(e){alertModal(e.message);}
        pendingItems=[];
      }
      var browseTargetId='sub-cid';
      var browseCallback=null;
      function browseDirsFor(targetId){browseTargetId=targetId;window._browseShowSubdir=false;browseCallback=function(id){document.getElementById(targetId).value=id;closeModal();};browseDirs('0');}
      async function browseDirs(pid){
        if(!pid)pid='0';
        try{
          let r=await fetch('/subs/dirs?pid='+pid);
          let j=await r.json();
          if(!j.ok){showModal('{{index .T "error_label"}}','<p>'+escHTML(j.msg)+'</p>');return;}
          if(!j.entries)j.entries=[];
          if(!Array.isArray(j.entries))j.entries=[];
          var html='<div style="max-height:300px;overflow-y:auto;">';
          if(pid!=='0'){
            html+='<div style="cursor:pointer;padding:6px 8px;color:var(--accent-2);border-radius:6px;" onclick="browseDirs(\''+j.parent+'\')">{{index .T "parent_dir_label"}}</div>';
          }
          if(j.entries.length===0)html+='<p style="color:var(--muted);">{{index .T "no_subfolders"}}</p>';
          j.entries.forEach(function(e){
            html+='<div style="cursor:pointer;padding:6px 8px;margin:2px 0;border-radius:6px;display:flex;align-items:center;gap:8px;" onmouseover="this.style.background=\'#f0f4ff\'" onmouseout="this.style.background=\'\'">';
            html+=ICO('files')+'<span style="flex:1;cursor:pointer;" onclick="browseDirs(\''+e.id+'\')">'+e.name+'</span>';
            html+='<code style="font-size:11px;color:var(--muted);cursor:pointer;" onclick="browseCallback(\''+e.id+'\')" title="选定此目录">'+e.id+'</code></div>';
          });
          html+='</div>';
          updateBrowseModal('{{index $.T "select_dir_title"}}'.replace('%s',pid),html,pid);
        }catch(e){showModal('{{index $.T "error_label"}}','<p>'+escHTML(e.message)+'</p>');}
      }
      function updateBrowseModal(title,body,pid){
        document.getElementById('g-modal-title').textContent=title;
        var subdirHTML='';
        if(window._browseShowSubdir){
          subdirHTML='<div style="margin-top:10px;"><label style="font-size:12px;color:var(--muted);display:block;margin-bottom:4px;">{{index $.T "subdir_opt"}}:</label><input id="browse-subdir" type="text" placeholder="{{index $.T "subdir_opt"}}" style="width:100%;box-sizing:border-box;font-size:13px;padding:6px 10px;"></div>';
        }
        document.getElementById('g-modal-body').innerHTML=body+subdirHTML;
        var btns=document.getElementById('g-modal-btns');
        btns.innerHTML='<button class="btn btn-primary" onclick="browseCallback(\''+pid+'\')" style="margin:0;">{{index $.T "select_current_dir"}}</button><button class="btn btn-neutral" onclick="closeModal()" style="margin:0;">{{index $.T "close_btn"}}</button>';
        document.getElementById('g-modal').style.display='flex';
      }
    </script>

    <!-- indexer management -->
    {{if eq .Page "indexers"}}

    <!-- Jackett connection status. Environment checks, install, update and
         uninstall live on the settings page: they are configuration, not
         everyday indexer management. -->
    <div class="card panel" id="jk-setup-panel">
      <h2>{{ico "indexers"}}{{index .T "jk_setup_title"}}</h2>
      <div id="jk-setup-body"><span class="hint">{{icoSpin}}</span></div>
    </div>

    <!-- active indexers -->
    <div class="card panel" style="margin-top:16px;">
      <h2>{{index .T "indexer_list"}} ({{len .IndexerList}})</h2>
      {{if .IndexerList}}
      <table class="tbl" id="idx-active">
        <thead><tr><th>{{index .T "name"}}</th><th>{{index .T "sub_type"}}</th><th>{{index .T "jk_id"}}</th><th>{{index .T "idx_lang"}}</th><th>{{index .T "idx_status"}}</th><th></th></tr></thead>
        <tbody>
        {{range .IndexerList}}<tr id="row-{{.ID}}">
          <td>{{if .SiteLink}}<a href="{{.SiteLink}}" target="_blank">{{.Name}}</a>{{else}}<strong>{{.Name}}</strong>{{end}}</td>
          <td class="muted">{{.Type}}</td>
          <td class="muted" style="font-size:11px;">{{.ID}}</td>
          <td class="muted">{{.Language}}</td>
          <td id="idx-health-{{.ID}}" style="font-size:11px;white-space:nowrap;">
            {{if eq .Status "ok"}}<span style="color:var(--accent-2);font-weight:600;">{{index $.T "idx_status_ok"}}</span>
            {{else if eq .Status "slow"}}<span style="color:var(--warn);font-weight:600;">{{index $.T "idx_status_slow"}}</span>
            {{else if eq .Status "failed"}}<span style="color:var(--danger);font-weight:600;" title="{{.LastError}}">{{index $.T "idx_status_failed"}}</span>
            {{else}}<span style="color:var(--muted);">{{index $.T "idx_status_unknown"}}</span>{{end}}
            {{if .LastTest}}<span class="muted"> · {{.LastTest}}</span>{{end}}
            {{if and .LastLatencyMs (ne .Status "failed")}}<span class="muted"> · {{.LastLatencyMs}} ms</span>{{end}}
            {{if eq .Status "failed"}}<div style="font-size:10px;color:var(--muted);max-width:240px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="{{.LastError}}">{{.LastError}}</div>{{end}}
          </td>
          <td style="white-space:nowrap;">
            <button class="btn btn-secondary btn-xs" onclick="jkTestIndexer('{{.ID}}',this)" style="margin:0 2px 0 0;" title="{{index $.T "idx_test_btn"}}">{{index $.T "idx_test_btn"}}</button>
            <button class="btn btn-icon btn-danger btn-xs" onclick="jkDeactivate('{{.ID}}')" title="{{index $.T "remove"}}">−</button>
          </td>
        </tr>{{end}}
        </tbody>
      </table>
      {{else}}
      <div class="hint">{{index .T "idx_no_active"}}</div>
      {{end}}
    </div>

    <!-- jackett library (loaded async) -->
    <div class="card panel" style="margin-top:16px;">
      <h2>{{index .T "idx_lib_jackett"}} (<span id="jk-count">…</span>) 
        <span id="jk-batch-btn"></span>
        <button class="btn btn-primary btn-sm" onclick="showJKAddModal()" id="jk-add-btn" style="margin:0 0 0 8px;">{{index .T "jk_add_lib"}}</button>
      </h2>
      <div id="jk-content"><span class="hint">{{icoSpin}}</span></div>
    </div>

    <script>
      async function jkTestIndexer(id, btn){
        if(btn){btn.disabled=true;btn.textContent='{{index .T "idx_testing"}}';}
        try{
          var r=await apiPost('jk_test',{id:id});
          if(r.ok){location.reload();return;}
          alertModal(r.msg||'{{index .T "add_failed"}}');
        }catch(e){alertModal(e.message);}
        if(btn){btn.disabled=false;}
      }
      async function apiPost(action, fields){
        let form=new URLSearchParams();
        form.set('action',action);
        for(let k in fields){
          let v=fields[k];
          if(Array.isArray(v)) v.forEach(x=>form.append(k,x));
          else form.set(k,v);
        }
        let r=await fetch('/indexers',{method:'POST',body:form,headers:{'X-Requested-With':'XMLHttpRequest'}});
        try{return await r.json();}catch(e){return {};}
      }

      // ---- Jackett setup panel (discovery / install) ----
      // A URL alone is not enough to search: the Torznab API needs the key. Both
      // must be present for the panel to report a usable connection, which is
      // also the condition the backend enforces.
      var jkSetupState={configured:{{if and .JackettURL .JackettAPIKey}}true{{else}}false{{end}}};

      function renderJKSetup(info){
        var el=document.getElementById('jk-setup-body');
        if(!el) return;
        var h='';
        if(jkSetupState.configured){
          h+='<div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;">';
          h+='<span style="font-size:13px;color:var(--accent-2);font-weight:600;">● {{index .T "jk_connected"}}</span>';
          h+='<code style="font-size:12px;background:var(--bg);padding:2px 8px;border-radius:6px;">'+ (info&&info.url ? info.url : '{{.JackettURL}}') +'</code>';
          h+='<button type="button" class="btn btn-secondary btn-sm" onclick="jkDiscover()" style="margin:0;">{{index .T "jk_redetect"}}</button>';
          h+='<a href="/settings" style="font-size:12px;color:var(--accent);">{{index .T "jk_edit_manual"}}</a>';
          h+='</div>';
        } else {
          h+='<div class="hint" style="margin-bottom:10px;">{{index .T "jk_not_configured_hint"}}</div>';
          h+='<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;">';
          h+='<button type="button" id="jk-detect-btn" class="btn btn-primary" onclick="jkDiscover()" style="margin:0;">{{index .T "jk_detect_btn"}}</button>';
            h+='<a href="/settings#jackett" class="btn btn-secondary btn-sm">{{index .T "jk_go_settings_install"}}</a>';
          h+='</div>';
        }
        h+='<div id="jk-setup-result" style="margin-top:10px;font-size:12px;"></div>';
        el.innerHTML=h;
      }

      function jkSetupMsg(text,isErr){
        var el=document.getElementById('jk-setup-result');
        if(el) el.innerHTML='<span style="color:'+(isErr?'var(--danger)':'var(--accent-2)')+';">'+text+'</span>';
      }

      async function jkDiscover(){
        jkSetupMsg('{{index .T "jk_detecting"}}',false);
        try{
          var r=await fetch('/indexers/jackett/discover');
          var j=await r.json();
          if(!j.ok){jkSetupMsg(j.msg||'failed',true);return;}
          if(!j.found){
            jkSetupMsg('{{index .T "jk_not_found"}}',true);
            return;
          }
          // Persist only the values actually discovered, so an empty result can
          // never blank out a working configuration.
          var fd=new URLSearchParams();
          if(j.url) fd.set('jackett_url',j.url);
          if(j.apikey) fd.set('jackett_apikey',j.apikey);
          if(j.admin_password) fd.set('jackett_admin_password',j.admin_password);
          if([...fd.keys()].length){
            await fetch('/settings',{method:'POST',body:fd,headers:{'X-Requested-With':'XMLHttpRequest'}}).catch(function(){});
          }
          var msg='{{index .T "jk_found"}}: '+(j.url||'')+(j.running?'':' ({{index .T "jk_not_running"}})');
          jkSetupMsg(msg,false);
          // The page is reloaded so the panel re-renders from the server's view
          // of the stored configuration. Deriving "configured" from the probe
          // reply was wrong: discovery reads Jackett's config file, which may be
          // unreadable (for example HOME unset under systemd) even though the
          // saved URL and key are perfectly valid — and that marked a working
          // setup as unconfigured.
          setTimeout(function(){location.reload();},900);
        }catch(e){jkSetupMsg(e.message,true);}
      }

      // Load Jackett indexers async
      async function loadJackettLib(){
        var ct=document.getElementById('jk-content');
        var cnt=document.getElementById('jk-count');
        if(cnt) cnt.textContent='…';
        try{
          var r=await fetch('/indexers/jackett');
          var j=await r.json();
          if(!j.ok||!j.data||!j.data.length){
            ct.innerHTML='<div class="hint">{{index .T "jk_lib_empty"}}</div>';
            cnt.textContent='0';
            return;
          }
          // Use server-provided active list (always accurate, not stale DOM)
          var jkActiveIds=new Set(j.active||[]);
          cnt.textContent=j.data.length;
          var h='<table class="tbl"><thead><tr><th></th><th>{{index .T "name"}}</th><th>{{index .T "sub_type"}}</th><th>{{index .T "jk_id"}}</th><th>{{index .T "idx_lang"}}</th><th></th></tr></thead><tbody>';
          j.data.forEach(function(x){
            var isActive=jkActiveIds.has(x.id);
            h+='<tr id="jk-row-'+x.id+'"'+(isActive?' style="opacity:0.6"':'')+'><td>'+(isActive?'':'<input type="checkbox" name="jk_ids" value="'+x.id+'" style="width:auto;margin:0;">')+'</td>';
            h+='<td>'+(x.site_link?'<a href="'+x.site_link+'" target="_blank">'+x.name+'</a>':'<strong>'+x.name+'</strong>')+(x.description?'<br><small class="muted">'+x.description+'</small>':'')+'</td>';
            h+='<td class="muted">'+(x.type||'')+'</td>';
            h+='<td class="muted" style="font-size:11px;">'+x.id+'</td>';
            h+='<td class="muted">'+(x.language||'')+'</td>';
            h+='<td style="white-space:nowrap;">';
            if(isActive){
              h+='<span style="font-size:11px;color:var(--accent-2);" title="{{index .T "idx_jk_activated"}}">{{index .T "idx_activated"}}</span> ';
            }else{
              h+='<button class="btn btn-icon btn-secondary btn-xs" onclick="jkActivate(\''+x.id+'\')" title="{{index .T "idx_activate_hint"}}">+</button> ';
            }
            h+='<button class="btn btn-icon btn-danger btn-xs" onclick="jkRemoveFromJackett(\''+x.id+'\',\''+x.name.replace(/'/g,"\\'")+'\')" style="margin:0 0 0 2px;" title="{{index .T "idx_jk_delete_hint"}}">{{ico "close"}}</button>';
            h+='</td></tr>';
          });
          h+='</tbody></table>';
          document.getElementById('jk-batch-btn').innerHTML='<button class="btn btn-primary btn-sm" onclick="jkActivateSelected()" style="margin:0 0 0 12px;">{{index .T "idx_batch_add"}}</button>';
          ct.innerHTML=h;
        }catch(e){
          ct.innerHTML='<div class="hint" style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</div>';
          cnt.textContent='?';
        }
      }

      // Show modal to add indexers from Jackett's full catalog
      var jkAllData=[];
      async function showJKAddModal(){
        // Reset paging and filter state so reopening the modal starts fresh;
        // otherwise it would resume mid-list from the previous visit.
        jkAddRendered = 0;
        jkAddFilter = '';
        showModal('{{index .T "jk_add_lib"}}',
          '<div style="margin-bottom:10px;"><input id="jk-add-filter" placeholder="{{index .T "jk_search_ph"}}" style="width:100%;padding:8px;" oninput="filterJKAddList()" autofocus></div>'+ 
          '<div id="jk-add-list" style="max-height:50vh;overflow-y:auto;">{{icoSpin}}</div>',
          [{text:'{{index .T "close_btn"}}',cls:'btn-neutral',cb:function(){closeModal()}}]);
        try{
          var r=await fetch('/indexers/jackett/all');
          var j=await r.json();
          if(!j.ok||!j.data){
            document.getElementById('jk-add-list').innerHTML='<span class="hint" style="color:var(--danger);">'+ICO('close')+' '+escHTML(j.msg)+'</span>';
            return;
          }
          jkAllData=j.data;
          renderJKAddList();
        }catch(e){
          document.getElementById('jk-add-list').innerHTML='<span class="hint" style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
        }
      }

      // Rendering all ~650 indexers at once froze the modal on low-end hosts
      // (Jackett itself runs on the same box). Page them instead, and appending
      // on scroll keeps the first paint immediate.
      const JK_ADD_PAGE = 50;
      var jkAddRendered = 0;
      var jkAddFilter = '';

      function filterJKAddList(){
        jkAddFilter = (document.getElementById('jk-add-filter').value || '').toLowerCase();
        jkAddRendered = 0;
        renderJKAddList();
      }

      function jkAddMatches(x){
        if(!jkAddFilter) return true;
        return x.name.toLowerCase().indexOf(jkAddFilter) >= 0
            || x.id.toLowerCase().indexOf(jkAddFilter) >= 0;
      }

      // The table shell is built once and only rows are appended afterwards.
      //
      // The previous version rebuilt the whole table on every page and tried to
      // merge pages by stripping everything before "<tbody>". That also removed
      // the closing </tbody></table>, and the "load more" button was emitted
      // inside that markup — so after the first append the document had an
      // unterminated table plus a stray button, and the layout broke apart.
      function jkAddShell(){
        var box = document.getElementById('jk-add-list');
        if(!box) return null;
        if(document.getElementById('jk-add-tbody')) return box;
        box.innerHTML =
          '<table class="tbl"><thead><tr>'
          + '<th>{{index .T "name"}}</th><th>{{index .T "sub_type"}}</th>'
          + '<th>{{index .T "idx_lang"}}</th><th></th>'
          + '</tr></thead><tbody id="jk-add-tbody"></tbody></table>'
          + '<div id="jk-add-footer" style="text-align:center;padding:8px;"></div>';
        return box;
      }

      function jkAddRow(x){
        var h = '<tr><td>'
          + (x.site_link
              ? '<a href="'+x.site_link+'" target="_blank">'+x.name+'</a>'
              : '<strong>'+x.name+'</strong>')
          + '</td>';
        h += '<td class="muted">'+(x.type||'')+'</td>';
        h += '<td class="muted">'+(x.language||'')+'</td>';
        h += '<td style="white-space:nowrap;">';
        if(x.configured){
          h += '<span style="font-size:11px;color:var(--muted);">{{index .T "configured"}}</span>';
        }else{
          h += '<button class="btn btn-secondary btn-xs" data-jk-add="'+x.id+'" style="margin:0;">{{index .T "add"}}</button>';
        }
        h += '</td></tr>';
        return h;
      }

      function renderJKAddList(){
        var box = jkAddShell();
        if(!box) return;
        var tbody = document.getElementById('jk-add-tbody');
        var footer = document.getElementById('jk-add-footer');

        var visible = jkAllData.filter(jkAddMatches);
        var slice = visible.slice(jkAddRendered, jkAddRendered + JK_ADD_PAGE);

        if(jkAddRendered === 0){
          tbody.innerHTML = '';
          if(visible.length === 0){
            footer.innerHTML = '<div class="hint">{{index .T "jk_no_match"}}</div>';
            return;
          }
        }

        var h = '';
        slice.forEach(function(x){ h += jkAddRow(x); });
        // Append rows into the existing tbody: the table structure is never
        // rebuilt, so nothing can end up half-closed.
        tbody.insertAdjacentHTML('beforeend', h);
        jkAddRendered += slice.length;

        if(jkAddRendered < visible.length){
          footer.innerHTML = '<button id="jk-add-more" class="btn btn-neutral btn-sm" style="margin:0;">'
            + '{{index .T "loading"}} (' + jkAddRendered + '/' + visible.length + ')</button>';
          var more = document.getElementById('jk-add-more');
          if(more){ more.onclick = function(){ more.disabled = true; more.textContent = '…'; renderJKAddList(); }; }
        }else{
          footer.innerHTML = '<span class="hint">' + jkAddRendered + '/' + visible.length + '</span>';
        }

        // Wire only the buttons that do not have a handler yet, so re-rendering
        // never re-binds (or double-fires) an existing row.
        tbody.querySelectorAll('button[data-jk-add]').forEach(function(b){
          if(b.dataset.bound) return;
          b.dataset.bound = '1';
          b.onclick = function(){ jkAddToJackett(b.getAttribute('data-jk-add'), b); };
        });
      }

      function jkAddToJackett(id, btn){
        if(btn){btn.disabled = true; btn.textContent = '…';}
        // Do not reload the page on success: the modal stays where the user is
        // and only this row changes. A full reload re-fetches every indexer.
        apiPost('jk_add_to_jackett',{id:id}).then(function(r){
          if(r.ok){
            if(btn){
              btn.disabled = false;
              btn.removeAttribute('data-jk-add');
              btn.onclick = null;
              btn.textContent = '{{index .T "configured"}}';
              btn.className = 'btn btn-xs btn-configured';
              btn.disabled = true;
            }
          }else{
            if(btn){btn.disabled = false; btn.textContent = '{{index .T "add"}}';}
            alertModal('添加失败: '+r.msg);
          }
        }).catch(function(){
          if(btn){btn.disabled = false; btn.textContent = '{{index .T "add"}}';}
        });
      }

      async function jkRemoveFromJackett(id,name){
        if(!(await confirmAsync('从 Jackett 删除 <b>'+(name||id)+'</b>？<br><small style="color:var(--danger);">这将移除此索引器在 Jackett 中的所有配置</small>'))) return;
        showModal('删除索引器','正在从 Jackett 移除 <b>'+id+'</b>…');
        apiPost('jk_remove_from_jackett',{id}).then(function(r){
          closeModal();
          if(r.ok){location.reload();}
          else{alertModal('移除失败: '+r.msg);}
        });
      }
      async function jkActivate(id){
        // Instant visual feedback
        var row=document.getElementById('jk-row-'+id);
        if(row){row.style.opacity='0.5';var td=row.querySelectorAll('td');if(td.length>=6)td[5].innerHTML='<span style="font-size:11px;color:var(--accent-2);">已激活</span>';if(td.length>=1)td[0].innerHTML='';}
        await apiPost('jk_activate',{id});
        location.reload();
      }
      async function jkDeactivate(id){
        var row=document.getElementById('jk-row-'+id);
        if(row){row.style.opacity='1';var td=row.querySelectorAll('td');
          if(td.length>=6)td[5].innerHTML='<button class="btn btn-icon btn-secondary btn-xs" onclick="jkActivate(\''+escHTML(id)+'\')">+</button>';
          if(td.length>=1)td[0].innerHTML='<input type="checkbox" name="jk_ids" value="'+escHTML(id)+'" style="width:auto;margin:0;">';}
        await apiPost('jk_deactivate',{id});
        location.reload();
      }
      async function jkActivateSelected(){
        var checks=document.querySelectorAll('#jk-content input[type="checkbox"]:checked');
        if(checks.length===0) return;
        for(var c of checks){
          var id=c.value;
          var row=document.getElementById('jk-row-'+id);
          if(row){row.style.opacity='0.5';var td=row.querySelectorAll('td');if(td.length>=6)td[5].innerHTML='<span style="font-size:11px;color:var(--accent-2);">已激活</span>';if(td.length>=1)td[0].innerHTML='';}
          await apiPost('jk_activate',{id:c.value});
        }
        location.reload();
      }
      renderJKSetup(null);
      loadJackettLib();
    </script>
    {{end}}

    <!-- settings -->
    {{if eq .Page "settings"}}
    <div class="card panel">
      <h2>{{index .T "sys_settings"}}</h2>
      <!-- login -->
      <div style="margin-bottom:14px;padding:12px;background:#f8fafc;border-radius:10px;border:1px solid var(--line);">
        <h3 style="margin:0 0 8px;">{{index .T "login_115"}}
          <span style="font-weight:400;font-size:13px;margin-left:8px;">
            {{if .LoggedIn}}<span style="color:var(--accent-2);">{{index .T "connected"}}</span>{{else}}<span style="color:var(--danger);">{{index .T "disconnected"}}</span>{{end}}
          </span>
          <button id="test115-btn" class="btn btn-secondary btn-sm" style="margin:0 0 0 8px;" onclick="test115()">{{index .T "test_conn"}}</button>
          <span id="test115-result" style="font-size:12px;margin-left:6px;"></span>
        </h3>
        <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:flex-end;">
          <div style="flex:3;min-width:240px;">
            <label>{{index .T "cookies_label"}}</label>
            <input name="cookies" form="frm-cookies" type="password" autocomplete="off" placeholder="{{index .T "cookies_ph"}}" value="">
          </div>
          <button type="submit" class="btn btn-primary" form="frm-cookies" style="margin-top:0;">{{index .T "update_cookies"}}</button>
          <button type="button" id="qr-login-btn" class="btn btn-secondary" onclick="startQRLogin()" style="margin-top:0;">{{index .T "qr_login"}}</button>
        </div>
        <form id="frm-cookies" action="/login/cookies" method="post" style="display:none;"></form>
        <div id="qr-box" style="margin-top:10px;text-align:center;display:none;">
          <p>{{index .T "qrcode_wait"}}</p>
          <img id="qr-img" src="" style="max-width:200px;display:none;">
          <p id="qr-status" style="color:var(--muted);">{{index .T "qrcode_scanning"}}</p>
        </div>
          <script>
            async function startQRLogin(){
              var box=document.getElementById('qr-box');
              box.style.display='block';
              var btn=document.getElementById('qr-login-btn');
              btn.disabled=true;btn.textContent='{{index .T "waiting"}}';
              try {
                let r=await fetch('/login/qrcode',{method:'POST'});
                let d=await r.json();
                if(d.qrcode){
                  document.getElementById('qr-img').src=d.qrcode;
                  document.getElementById('qr-img').style.display='inline';
                  let polls=0;
                  let poll=setInterval(async()=>{
                    polls++;
                    if(polls>150){clearInterval(poll);document.getElementById('qr-status').textContent='{{index .T "qrcode_timeout"}}';btn.disabled=false;btn.textContent='{{index .T "qr_login"}}';return;}
                    let s=await fetch('/login/qrcode?poll=1');
                    let j=await s.json();
                    if(j.status==='ok'){document.getElementById('qr-status').textContent='{{index .T "qrcode_ok"}}';clearInterval(poll);btn.disabled=false;btn.textContent='{{index .T "qr_login"}}';}
                    else if(j.status!=='waiting'){document.getElementById('qr-status').textContent=j.status;clearInterval(poll);btn.disabled=false;btn.textContent='{{index .T "qr_login"}}';}
                  },2000);
                }else{document.getElementById('qr-status').textContent='{{index .T "qrcode_error"}}';btn.disabled=false;btn.textContent='{{index .T "qr_login"}}';}
              }catch(e){document.getElementById('qr-status').textContent='{{index .T "net_error"}}';btn.disabled=false;btn.textContent='{{index .T "qr_login"}}';}
            }
          </script>
      </div>
      <script>
        async function test115(){
          var btn=document.getElementById('test115-btn');
          var sp=document.getElementById('test115-result');
          btn.disabled=true;sp.textContent='{{index .T "testing"}}';sp.style.color='var(--muted)';
          try{
            var r=await fetch('/settings/test115');
            var j=await r.json();
            if(j.ok){sp.innerHTML=ICO('check')+' '+escHTML(j.msg);sp.style.color='var(--accent-2)';}
            else{sp.innerHTML=ICO('close')+' '+escHTML(j.msg);sp.style.color='var(--danger)';}
          }catch(e){sp.innerHTML='{{ico "close"}}{{index .T "net_error"}}';sp.style.color='var(--danger)';}
          btn.disabled=false;
        }
        async function testJackett(){
          var btn=document.getElementById('jk-test-btn');
          var sp=document.getElementById('jk-test-result');
          var urlEl=document.querySelector('input[name="jackett_url"]');
          var keyEl=document.querySelector('input[name="jackett_apikey"]');
          btn.disabled=true;sp.textContent='{{index .T "testing"}}';sp.style.color='var(--muted)';
          try{
            var fd=new URLSearchParams();
            fd.append('url',urlEl.value.trim());
            fd.append('apikey',keyEl.value.trim());
            var r=await fetch('/settings/test-jackett',{method:'POST',body:fd});
            var j=await r.json();
            if(j.ok){sp.innerHTML=ICO('check')+' '+escHTML(j.msg);sp.style.color='var(--accent-2)';}
            else{sp.innerHTML=ICO('close')+' '+escHTML(j.msg);sp.style.color='var(--danger)';}
          }catch(e){sp.innerHTML='{{ico "close"}}{{index .T "net_error"}}';sp.style.color='var(--danger)';}
          btn.disabled=false;
        }

        // ---- generic webhooks ----------------------------------------------
        var webhookEvents=[];

        function webhookMsg(text,isErr){
          var el=document.getElementById('webhook-msg');
          if(!el)return;
          el.innerHTML='<span style="color:'+(isErr?'var(--danger)':'var(--accent-2)')+';">'+ICO(isErr?'close':'check')+' '+text+'</span>';
          if(!isErr) setTimeout(function(){el.innerHTML='';},2500);
        }

        async function loadWebhooks(){
          var box=document.getElementById('webhook-list');
          if(!box)return;
          try{
            var r=await fetch('/api/webhooks');
            var j=await r.json();
            if(!j.ok){box.innerHTML='<span class="hint" style="color:var(--danger);">'+ICO('close')+' '+(j.msg||'failed')+'</span>';return;}
            webhookEvents=j.events||[];
            applyWebhooks(j.webhooks||[]);
          }catch(e){
            box.innerHTML='<span class="hint" style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
          }
        }

        function webhookEventCheckboxes(selected){
          selected=selected||[];
          var h='';
          webhookEvents.forEach(function(ev){
            var on=selected.indexOf(ev.value)>=0;
            h+='<label style="display:inline-flex;align-items:center;gap:4px;font-size:12px;margin:0 10px 4px 0;cursor:pointer;">'
              +'<input type="checkbox" name="events" value="'+ev.value+'" style="width:auto;margin:0;"'+(on?' checked':'')+'>'
              +ev.label+'</label>';
          });
          return h;
        }

        // The rows are rebuilt from the server's list after every mutation, so
        // the page never shows a state the server does not have.
        function renderWebhooks(list){
          var box=document.getElementById('webhook-list');
          if(!box)return;
          if(!list.length){
            box.innerHTML='<div class="hint">{{index .T "webhook_empty"}}</div>';
            return;
          }
          var labels={};
          webhookEvents.forEach(function(e){labels[e.value]=e.label;});
          var h='';
          list.forEach(function(w){
            var kind=w.kind||'generic';
            h+='<div style="border:1px solid var(--line);border-radius:8px;padding:10px;margin-bottom:8px;background:var(--bg);">';
            h+='<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;">';
            h+='<strong style="font-size:13px;">'+escHTML(w.name||w.id)+'</strong>';
            h+='<span class="badge" style="font-size:10px;">'+(kind==='wework'?'{{index .T "webhook_kind_wework"}}':'JSON')+'</span>';
            h+=w.secret?'<span class="badge badge-done" style="font-size:10px;">HMAC</span>':'';
            h+=w.enabled?'<span class="badge badge-running" style="font-size:10px;">{{index .T "enabled"}}</span>'
                        :'<span class="badge" style="font-size:10px;opacity:.6;">{{index .T "disabled"}}</span>';
            h+='<span style="flex:1;"></span>';
            h+='<button type="button" class="btn btn-neutral btn-xs" onclick="webhookEdit(\''+w.id+'\')" style="margin:0;">{{index .T "webhook_edit"}}</button>';
            h+='<button type="button" class="btn btn-neutral btn-xs" onclick="webhookToggle(\''+w.id+'\','+(w.enabled?'false':'true')+')" style="margin:0 0 0 4px;">'+(w.enabled?'{{index .T "disable"}}':'{{index .T "enable"}}')+'</button>';
            h+='<button type="button" class="btn btn-secondary btn-xs" onclick="webhookTest(\''+w.id+'\')" style="margin:0 0 0 4px;">{{index .T "webhook_test"}}</button>';
            h+='<button type="button" class="btn btn-danger btn-xs" onclick="webhookDelete(\''+w.id+'\')" style="margin:0 0 0 4px;">{{index .T "webhook_delete"}}</button>';
            h+='</div>';
            h+='<div style="font-size:11px;color:var(--muted);margin-top:4px;word-break:break-all;">'+escHTML(w.url)+'</div>';
            if(w.events&&w.events.length){
              h+='<div style="font-size:11px;color:var(--muted);margin-top:4px;">{{index .T "webhook_events"}}: '
                +w.events.map(function(e){return escHTML(labels[e]||e);}).join('、')+'</div>';
            }else{
              h+='<div style="font-size:11px;color:var(--muted);margin-top:4px;">{{index .T "webhook_events_all"}}</div>';
            }
            h+='</div>';
          });
          box.innerHTML=h;
        }

        // Keep the latest list for the edit form, then render it.
        function applyWebhooks(list){
          window.__webhooks=list||[];
          renderWebhooks(window.__webhooks);
        }

        // escHTML is declared in the first script block; see the note there for
        // why it is not defined next to its callers.

        function webhookAdd(){
          webhookForm('add','',{
            name:'', url:'', kind:'generic', events:[]
          });
        }

        // Adding a WeChat Work entry pre-fills the kind and a recognizable name,
        // so the destination's payload format is right without the user having
        // to know that the two differ.
        function webhookAddWework(){
          webhookForm('add','',{
            name:'{{index .T "wework_label"}}',
            url:'https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=',
            kind:'wework',
            events:[]
          });
        }

        function webhookEdit(id){
          var w=(window.__webhooks||[]).filter(function(x){return x.id===id;})[0];
          if(!w)return;
          webhookForm('update',id,{
            name:w.name||'', url:w.url||'', kind:w.kind||'generic', events:w.events||[]
          });
        }

        function webhookForm(action,id,w){
          var kind=w.kind||'generic';
          var h='<div><label>{{index .T "webhook_kind"}}</label>'
            +'<select id="wh-kind" style="width:100%;" onchange="webhookKindChanged()">'
            +'<option value="generic"'+(kind==='generic'?' selected':'')+'>{{index .T "webhook_kind_generic"}}</option>'
            +'<option value="wework"'+(kind==='wework'?' selected':'')+'>{{index .T "webhook_kind_wework"}}</option>'
            +'</select><div class="hint" style="font-size:11px;" id="wh-kind-hint"></div></div>'
            +'<div style="margin-top:8px;"><label>{{index .T "webhook_name"}}</label><input id="wh-name" value="'+escHTML(w.name)+'" style="width:100%;"></div>'
            +'<div style="margin-top:8px;"><label>{{index .T "webhook_url"}}</label><input id="wh-url" value="'+escHTML(w.url)+'" style="width:100%;"></div>'
            +'<div style="margin-top:8px;" id="wh-secret-wrap"><label>{{index .T "webhook_secret"}}</label><input id="wh-secret" placeholder="{{index .T "webhook_secret_ph"}}" style="width:100%;"></div>'
            +'<div style="margin-top:10px;"><label>{{index .T "webhook_events"}}</label><div style="margin-top:4px;">'+webhookEventCheckboxes(w.events)+'</div>'
            +'<div class="hint" style="font-size:11px;">{{index .T "webhook_events_all"}}</div></div>';
          showModal(action==='add'?'{{index .T "webhook_add"}}':'{{index .T "webhook_edit"}}', h,
            [{text:'{{index .T "webhook_cancel"}}',cls:'btn-neutral',cb:function(){closeModal()}},
             {text:'{{index .T "webhook_save"}}',cls:'btn-primary',cb:function(){webhookSubmit(action,id);}}]);
          webhookKindChanged();
        }

        // The secret field is meaningless for WeChat Work (it authenticates by
        // the token in the URL) and generic entries are not signed without it,
        // so the hint tracks the selection.
        function webhookKindChanged(){
          var sel=document.getElementById('wh-kind');
          var hint=document.getElementById('wh-kind-hint');
          var wrap=document.getElementById('wh-secret-wrap');
          if(!sel)return;
          var wework=sel.value==='wework';
          if(hint) hint.textContent=wework?'{{index .T "webhook_kind_wework_hint"}}':'{{index .T "webhook_kind_generic_hint"}}';
          if(wrap) wrap.style.display=wework?'none':'';
        }

        async function webhookSubmit(action,id){
          var fd=new URLSearchParams();
          fd.set('webhook_action',action);
          if(id) fd.set('id',id);
          var n=document.getElementById('wh-name'), u=document.getElementById('wh-url'), s=document.getElementById('wh-secret');
          var k=document.getElementById('wh-kind');
          if(n) fd.set('name',n.value.trim());
          if(u) fd.set('url',u.value.trim());
          if(s&&s.value.trim()) fd.set('secret',s.value.trim());
          if(k) fd.set('kind',k.value);
          // The list behind the modal also renders checkboxes with this name, so
          // scope the query to the modal to avoid collecting both sets.
          var modal=document.getElementById('g-modal-body')||document;
          modal.querySelectorAll('input[name="events"]:checked').forEach(function(c){fd.append('events',c.value);});
          fd.set('enabled','1');
          try{
            var r=await fetch('/api/webhooks',{method:'POST',body:fd});
            var j=await r.json();
            if(!j.ok){webhookMsg(j.msg||'failed',true);return;}
            closeModal();
            webhookMsg(j.msg||'ok',false);
            applyWebhooks(j.webhooks||[]);
          }catch(e){webhookMsg(e.message,true);}
        }

        async function webhookToggle(id,on){
          var fd=new URLSearchParams();
          fd.set('webhook_action','toggle');
          fd.set('id',id);
          fd.set('enabled',on?'1':'0');
          try{
            var r=await fetch('/api/webhooks',{method:'POST',body:fd});
            var j=await r.json();
            if(!j.ok){webhookMsg(j.msg||'failed',true);return;}
            applyWebhooks(j.webhooks||[]);
          }catch(e){webhookMsg(e.message,true);}
        }

        async function webhookDelete(id){
          if(!(await confirmAsync('{{index .T "webhook_confirm_delete"}}')))return;
          var fd=new URLSearchParams();
          fd.set('webhook_action','delete');
          fd.set('id',id);
          try{
            var r=await fetch('/api/webhooks',{method:'POST',body:fd});
            var j=await r.json();
            if(!j.ok){webhookMsg(j.msg||'failed',true);return;}
            webhookMsg(j.msg||'ok',false);
            applyWebhooks(j.webhooks||[]);
          }catch(e){webhookMsg(e.message,true);}
        }

        async function webhookTest(id){
          webhookMsg('{{index .T "testing"}}',false);
          var fd=new URLSearchParams();
          fd.set('webhook_action','test');
          fd.set('id',id);
          // Send the stored kind so the server can test with the right payload
          // format even if it cannot look the entry up.
          var w=(window.__webhooks||[]).filter(function(x){return x.id===id;})[0];
          if(w&&w.kind) fd.set('kind',w.kind);
          if(w&&w.url) fd.set('url',w.url);
          try{
            var r=await fetch('/api/webhooks',{method:'POST',body:fd});
            var j=await r.json();
            webhookMsg(j.msg||'failed',!j.ok);
          }catch(e){webhookMsg(e.message,true);}
        }

        // ---- Jackett mode --------------------------------------------------
        // The radio only decides which controls are shown; the value is stored
        // when the form is submitted, like every other setting.
        function jkModeChanged(){
          var managed=document.querySelector('input[name="jackett_mode"][value="managed"]');
          var on=managed&&managed.checked;
          var mp=document.getElementById('jk-managed-panel');
          var ep=document.getElementById('jk-external-panel');
          if(mp) mp.style.display=on?'':'none';
          if(ep) ep.style.display=on?'none':'';
          if(on){ jkCheckEnv(); jkCheckUpdate(); }
        }

        // ---- environment ---------------------------------------------------
        function jkEnvLine(label,value,ok){
          var color = ok===undefined ? 'var(--muted)' : (ok?'var(--accent-2)':'var(--danger)');
          return '<div style="display:flex;gap:8px;font-size:12px;padding:2px 0;">'
            + '<span style="color:var(--muted);min-width:96px;">'+label+'</span>'
            + '<span style="color:'+color+';word-break:break-all;">'+value+'</span></div>';
        }

        function renderJKEnv(env,usable){
          var el=document.getElementById('jk-env-body');
          if(!el) return;
          var h='';
          h+=jkEnvLine('{{index .T "jk_env_os"}}', (env.distro_name||env.os||'?')+' / '+env.arch);
          h+=jkEnvLine('{{index .T "jk_env_pm"}}', env.package_manager||'{{index .T "jk_env_pm_none"}}', !!env.package_manager);
          h+=jkEnvLine('ICU', env.has_icu?'{{index .T "jk_env_ok"}}':'{{index .T "jk_env_missing"}}', env.has_icu);
          if(env.glibc_version) h+=jkEnvLine('glibc', env.glibc_version);
          if(env.musl) h+=jkEnvLine('libc', 'musl');
          if(env.install_dir){
            h+=jkEnvLine('{{index .T "jk_env_dir"}}', env.install_dir, env.install_dir_writable);
          }
          if(env.disk_free_bytes){
            var freeMB=Math.round(env.disk_free_bytes/1048576);
            var needMB=Math.round(env.disk_required_bytes/1048576);
            h+=jkEnvLine('{{index .T "jk_env_disk"}}', freeMB+' MB / '+needMB+' MB', env.disk_free_bytes>=env.disk_required_bytes);
          }
          h+=jkEnvLine('{{index .T "jk_env_priv"}}', env.is_root?'root':'{{index .T "jk_env_nonroot"}}', env.is_root);

          if(env.problems&&env.problems.length){
            h+='<div style="margin-top:8px;padding:8px 10px;border-radius:8px;background:#fef2f2;border:1px solid #fecaca;font-size:12px;color:var(--danger);">';
            env.problems.forEach(function(p){ h+='<div>'+ICO('close')+' '+p+'</div>'; });
            h+='</div>';
          }
          if(env.warnings&&env.warnings.length){
            h+='<div style="margin-top:8px;font-size:12px;color:var(--warn);">';
            env.warnings.forEach(function(w){ h+='<div>'+ICO('warning')+w+'</div>'; });
            h+='</div>';
          }
          if(!usable&&env.can_install){
            h+='<button type="button" id="jk-deps-btn" class="btn btn-primary btn-sm" onclick="jkInstallDeps()" style="margin:8px 0 0;">{{index .T "jk_env_install_deps"}}</button>';
          }else if(!usable){
            h+='<div class="hint" style="margin-top:8px;">{{index .T "jk_env_manual_hint"}}</div>';
          }
          h+='<div id="jk-env-result" style="margin-top:8px;font-size:12px;"></div>';
          el.innerHTML=h;

          // Block install when the host cannot run Jackett, so a 50 MB download
          // is not attempted for a binary that would exit at once.
          var b=document.getElementById('jk-install-btn');
          if(b){
            b.disabled=!usable;
            b.title=usable?'':'{{index .T "jk_env_blocked"}}';
            b.style.opacity=usable?'1':'0.5';
          }
        }

        async function jkCheckEnv(){
          var el=document.getElementById('jk-env-body');
          if(el) el.innerHTML='<span class="hint">{{icoSpin}}</span>';
          try{
            var r=await fetch('/indexers/jackett/env');
            var j=await r.json();
            if(!j.ok){ if(el) el.innerHTML='<span class="hint" style="color:var(--danger);">'+ICO('close')+' '+(j.msg||'failed')+'</span>'; return; }
            renderJKEnv(j.env,j.usable);
          }catch(e){
            if(el) el.innerHTML='<span class="hint" style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
          }
        }

        async function jkInstallDeps(){
          var btn=document.getElementById('jk-deps-btn');
          var out=document.getElementById('jk-env-result');
          if(btn){btn.disabled=true;btn.textContent='{{index .T "jk_env_installing"}}';}
          if(out) out.innerHTML='<span class="hint">{{index .T "jk_env_installing"}}</span>';
          try{
            var r=await fetch('/indexers/jackett/install-deps',{method:'POST'});
            var j=await r.json();
            if(out){
              var log=(j.log&&j.log.length)?('<pre style="margin:6px 0 0;padding:8px;background:var(--bg);border-radius:6px;font-size:11px;max-height:160px;overflow:auto;white-space:pre-wrap;">'+j.log.join('\n')+'</pre>'):'';
              out.innerHTML='<span style="color:'+(j.ok?'var(--accent-2)':'var(--danger)')+';">'+ICO(j.ok?'check':'close')+' '+(j.msg||'')+'</span>'+log;
            }
            if(j.env) renderJKEnv(j.env,j.usable);
          }catch(e){
            if(out) out.innerHTML='<span style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
          }
        }

        // ---- install / uninstall -------------------------------------------
        async function jkInstall(){
          if(!(await confirmAsync('{{index .T "jk_install_confirm"}}'))) return;
          var btn=document.getElementById('jk-install-btn');
          var out=document.getElementById('jk-env-result');
          if(btn){btn.disabled=true;btn.textContent='{{index .T "jk_installing"}}';}
          if(out) out.innerHTML='<span class="hint">{{index .T "jk_installing_hint"}}</span>';
          try{
            var r=await fetch('/indexers/jackett/install',{method:'POST',body:new URLSearchParams({start:'1'})});
            var j=await r.json();
            if(out){
              var log=(j.log&&j.log.length)?('<pre style="margin:6px 0 0;padding:8px;background:var(--bg);border-radius:6px;font-size:11px;max-height:200px;overflow:auto;white-space:pre-wrap;">'+j.log.join('\n')+'</pre>'):'';
              out.innerHTML='<span style="color:'+(j.ok?'var(--accent-2)':'var(--danger)')+';">'+ICO(j.ok?'check':'close')+' '+(j.msg||'')+'</span>'+log;
            }
            if(j.ok) setTimeout(function(){location.reload();},1500);
            else if(btn){btn.disabled=false;btn.textContent='{{index .T "jk_install_btn"}}';}
          }catch(e){
            if(out) out.innerHTML='<span style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
            if(btn){btn.disabled=false;btn.textContent='{{index .T "jk_install_btn"}}';}
          }
        }

        async function jkUninstall(){
          if(!(await confirmAsync('{{index .T "jk_uninstall_confirm"}}'))) return;
          var btn=document.getElementById('jk-uninstall-btn');
          var out=document.getElementById('jk-env-result');
          if(btn){btn.disabled=true;btn.textContent='{{index .T "jk_uninstalling"}}';}
          if(out) out.innerHTML='<span class="hint">{{index .T "jk_uninstalling"}}</span>';
          try{
            var r=await fetch('/indexers/jackett/uninstall',{method:'POST'});
            var j=await r.json();
            if(out){
              var log=(j.log&&j.log.length)?('<pre style="margin:6px 0 0;padding:8px;background:var(--bg);border-radius:6px;font-size:11px;max-height:200px;overflow:auto;white-space:pre-wrap;">'+j.log.join('\n')+'</pre>'):'';
              out.innerHTML='<span style="color:'+(j.ok?'var(--accent-2)':'var(--danger)')+';">'+ICO(j.ok?'check':'close')+' '+(j.msg||'')+'</span>'+log;
            }
            if(j.ok) setTimeout(function(){location.reload();},1500);
            else if(btn){btn.disabled=false;btn.textContent='{{index .T "jk_uninstall_btn"}}';}
          }catch(e){
            if(out) out.innerHTML='<span style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
            if(btn){btn.disabled=false;btn.textContent='{{index .T "jk_uninstall_btn"}}';}
          }
        }

        // ---- version / update ----------------------------------------------
        // Mirrors the server-rendered install state: without a built-in Jackett
        // there is nothing to update, so no update button may be offered.
        var jkInstalled={{if .JackettInstalled}}true{{else}}false{{end}};
        async function jkCheckUpdate(){
          var el=document.getElementById('jk-update-body');
          if(!jkInstalled){
            if(el) el.innerHTML='<span class="hint">{{index .T "jk_update_not_installed"}}</span>';
            return;
          }
          if(el) el.innerHTML='<span class="hint">{{icoSpin}}</span>';
          try{
            var r=await fetch('/indexers/jackett/check-update');
            var j=await r.json();
            var st=j.st||{};
            if(!el) return;
            if(st.error){
              el.innerHTML='<span class="hint" style="color:var(--warn);">'+ICO('warning')+st.error+'</span>';
              return;
            }
            var h=jkEnvLine('{{index .T "jk_installed_ver"}}', st.installed||'{{index .T "jk_ver_unknown"}}', !!st.installed);
            h+=jkEnvLine('{{index .T "jk_latest_ver"}}', st.latest||'?', true);
            if(st.has_update){
              h+='<div style="margin-top:8px;"><button type="button" id="jk-update-btn" class="btn btn-primary btn-sm" onclick="jkDoUpdate()" style="margin:0;">{{index .T "jk_update_btn"}}</button></div>';
            }else{
              h+='<div class="hint" style="margin-top:6px;">{{index .T "jk_up_to_date"}}</div>';
            }
            h+='<div id="jk-update-result" style="margin-top:8px;font-size:12px;"></div>';
            el.innerHTML=h;
          }catch(e){
            if(el) el.innerHTML='<span class="hint" style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
          }
        }

        async function jkDoUpdate(){
          if(!(await confirmAsync('{{index .T "jk_update_confirm"}}'))) return;
          var btn=document.getElementById('jk-update-btn');
          var out=document.getElementById('jk-update-result');
          if(btn){btn.disabled=true;btn.textContent='{{index .T "jk_updating"}}';}
          if(out) out.innerHTML='<span class="hint">{{index .T "jk_updating"}}</span>';
          try{
            var r=await fetch('/indexers/jackett/update',{method:'POST'});
            var j=await r.json();
            if(out){
              var log=(j.log&&j.log.length)?('<pre style="margin:6px 0 0;padding:8px;background:var(--bg);border-radius:6px;font-size:11px;max-height:200px;overflow:auto;white-space:pre-wrap;">'+j.log.join('\n')+'</pre>'):'';
              out.innerHTML='<span style="color:'+(j.ok?'var(--accent-2)':'var(--danger)')+';">'+ICO(j.ok?'check':'close')+' '+(j.msg||'')+'</span>'+log;
            }
            // A stopped instance stays stopped: the user decides when to start it.
            if(j.ok&&j.was_running&&out){
              out.innerHTML+='<div style="margin-top:8px;"><button type="button" class="btn btn-secondary btn-sm" onclick="jkStart()" style="margin:0;">{{index .T "jk_start_btn"}}</button></div>';
            }
          }catch(e){
            if(out) out.innerHTML='<span style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
          }
        }

        async function jkStart(){
          var out=document.getElementById('jk-update-result');
          if(out) out.innerHTML='<span class="hint">{{index .T "loading"}}</span>';
          try{
            var r=await fetch('/indexers/jackett/start',{method:'POST'});
            var j=await r.json();
            if(out) out.innerHTML='<span style="color:'+(j.ok?'var(--accent-2)':'var(--danger)')+';">'+ICO(j.ok?'check':'close')+' '+(j.msg||'')+'</span>';
          }catch(e){
            if(out) out.innerHTML='<span style="color:var(--danger);">'+ICO('close')+' '+escHTML(e.message)+'</span>';
          }
        }
        async function checkUpdate(){
          var btn=document.getElementById('check-update-btn');
          var sp=document.getElementById('update-status');
          btn.disabled=true;sp.textContent='{{index .T "update_checking"}}';sp.style.color='var(--muted)';
          try{
            var r=await fetch('/settings/check-update');
            var j=await r.json();
            if(j.has_update){
              sp.innerHTML='{{index .T "update_new_found"}}'.replace('%s','<b>'+escHTML(j.latest)+'</b>').replace('%s','<b>'+escHTML(j.current)+'</b>')+' <button type="button" id="do-update-btn" class="btn btn-primary btn-sm" onclick="doUpdate()" style="margin:0 0 0 8px;">{{index .T "update_do_btn"}}</button>';
              sp.style.color='var(--accent-2)';
            }else if(j.latest){
              sp.innerHTML='{{ico "check"}}{{index .T "update_already_latest"}} ('+escHTML(j.latest)+')';sp.style.color='var(--accent-2)';
            }else{
              sp.innerHTML='{{ico "close"}}{{index .T "update_fetch_failed"}}';sp.style.color='var(--danger)';
            }
          }catch(e){sp.innerHTML='{{ico "close"}}{{index .T "net_error"}}';sp.style.color='var(--danger)';}
          btn.disabled=false;
        }
        async function doUpdate(){
          if(!(await confirmAsync('{{index .T "confirm_restart"}}')))return;
          var sp=document.getElementById('update-status');
          sp.textContent='{{index .T "update_checking"}}';sp.style.color='var(--muted)';
          try{
            var r=await fetch('/settings/update',{method:'POST'});
            var j=await r.json();
            if(j.ok){sp.innerHTML=ICO('check')+' '+escHTML(j.msg);sp.style.color='var(--accent-2)';setTimeout(function(){location.reload();},3000);}
            else{sp.innerHTML=ICO('close')+' '+escHTML(j.msg);sp.style.color='var(--danger)';var b=document.getElementById('check-update-btn');if(b)b.disabled=false;}
          }catch(e){sp.innerHTML='{{ico "close"}}{{index .T "net_error"}}';sp.style.color='var(--danger)';var b=document.getElementById('check-update-btn');if(b)b.disabled=false;}
        }
      </script>
      <!-- settings form -->
      <form action="/settings" method="post" id="settings-form">
        <!-- Marks that this is the full settings form, so an unchecked checkbox
             below is read as "off" rather than "not submitted". Partial posts
             (the Jackett discovery flow) omit it and leave those fields alone. -->
        <input type="hidden" name="settings_submitted" value="1">
        <!-- Group: System -->
        <fieldset style="border:1px solid var(--line);border-radius:10px;padding:14px 16px;margin-bottom:14px;">
          <legend style="font-weight:600;font-size:14px;padding:0 8px;">{{ico "settings2"}}{{index .T "system_label"}}</legend>
          <div class="settings-system-grid">
            <div class="settings-field settings-field-proxy">
              <label for="settings-proxy-http">{{index .T "http_proxy_label"}}</label>
              <input id="settings-proxy-http" name="proxy_http" placeholder="http://127.0.0.1:7890" value="{{.ProxyHTTP}}">
            </div>
            <div class="settings-field settings-field-password">
              <label for="settings-web-password">{{index .T "web_pw"}}</label>
              <input id="settings-web-password" name="web_password" type="password" autocomplete="new-password" placeholder="{{index .T "web_pw_ph"}}" value="" maxlength="128">
              <label class="settings-check-hint">
                <input type="checkbox" name="web_password_clear" value="1" style="width:auto;margin:0;"> <span>{{index .T "web_pw_clear"}}</span>
              </label>
            </div>
            <div class="settings-field settings-field-timezone">
              <label for="settings-timezone">{{index .T "timezone_label"}}</label>
              <select id="settings-timezone" name="timezone">
                {{range $val, $name := .TimezoneOptions}}<option value="{{$val}}"{{if eq $.Timezone $val}} selected{{end}}>{{$name}}</option>{{end}}
              </select>
            </div>
          </div>
          <div class="settings-system-actions">
            <button type="button" id="check-update-btn" class="btn btn-secondary" onclick="checkUpdate()">{{index .T "update_check_btn"}}</button>
            <span id="update-status" class="settings-update-status"></span>
            <label class="switch">
              <input type="checkbox" name="auto_update" value="1" style="width:auto;margin:0;"{{if .AutoUpdate}} checked{{end}}>{{index .T "update_auto_label"}}
            </label>
          </div>
        </fieldset>

        <!-- Group: Download -->
        <fieldset style="border:1px solid var(--line);border-radius:10px;padding:14px 16px;margin-bottom:14px;">
          <legend style="font-weight:600;font-size:14px;padding:0 8px;">{{ico "download"}}{{index .T "download_settings_label"}}</legend>
          <div style="display:flex;gap:10px;flex-wrap:wrap;align-items:flex-end;">
            <div style="flex:1;min-width:90px;">
              <label>{{index .T "chunk_size"}}</label>
              <input name="chunk_size" type="number" value="{{.Settings.ChunkSize}}">
            </div>
            <div style="flex:1;min-width:90px;">
              <label>{{index .T "chunk_delay"}}</label>
              <input name="chunk_delay" type="number" value="{{.Settings.ChunkDelay}}">
            </div>
            <div style="flex:1;min-width:100px;">
              <label>{{index .T "cooldown_min"}}</label>
              <input name="cooldown_min" type="number" value="{{.Settings.CooldownMinMs}}">
            </div>
            <div style="flex:1;min-width:100px;">
              <label>{{index .T "cooldown_max"}}</label>
              <input name="cooldown_max" type="number" value="{{.Settings.CooldownMaxMs}}">
            </div>
          </div>
        </fieldset>

        <!-- Group: Search -->
        <fieldset style="border:1px solid var(--line);border-radius:10px;padding:14px 16px;margin-bottom:14px;">
          <legend style="font-weight:600;font-size:14px;padding:0 8px;">{{ico "search"}}{{index .T "search_label"}}</legend>
          <div style="display:flex;gap:10px;flex-wrap:wrap;align-items:flex-end;">
            <div style="flex:1;min-width:100px;">
              <label>{{index .T "page_size_label"}}</label>
              <input name="page_size" type="number" value="{{.PageSize}}" min="10" max="500" placeholder="50">
              <div class="hint" style="font-size:11px;">10–500，默认 50</div>
            </div>
          </div>
          <div style="margin-top:10px;padding-top:10px;border-top:1px solid var(--line);">
            <!-- Marks that this fieldset was part of the submission, so an
                 unchecked box below is read as "off" rather than "not sent". -->
            <input type="hidden" name="search_settings_submitted" value="1">
            <label class="switch" style="display:flex;align-items:center;gap:6px;cursor:pointer;font-size:13px;margin:0;">
              <input type="checkbox" name="filter_search_title" value="1" style="width:auto;margin:0;"{{if .FilterSearchTitle}} checked{{end}}>{{index .T "filter_search_title_label"}}
            </label>
            <div class="hint" style="font-size:11px;margin-top:4px;">{{index .T "filter_search_title_hint"}}</div>
          </div>
        </fieldset>

        <!-- Group: Subscription & Notifications -->
        <fieldset style="border:1px solid var(--line);border-radius:10px;padding:14px 16px;margin-bottom:14px;">
          <legend style="font-weight:600;font-size:14px;padding:0 8px;">{{ico "bell"}}{{index .T "subs_notify_label"}}</legend>
          <div style="display:flex;gap:10px;flex-wrap:wrap;align-items:flex-end;">
            <div style="flex:0.8;min-width:100px;">
              <label>{{index .T "subs_interval_label"}}</label>
              <input name="subs_interval" type="number" placeholder="{{index .T "subs_interval_ph"}}" value="{{.Settings.SubsInterval}}" min="0" style="font-size:13px;">
            </div>
          </div>
        </fieldset>

        <!-- Group: notifications.
             Every destination lives in one list, WeChat Work included: the old
             single-input + on/off switches were folded in by migration, so what
             gets sent is now decided per entry by event subscription. -->
        <fieldset style="border:1px solid var(--line);border-radius:10px;padding:14px 16px;margin-bottom:14px;">
          <legend style="font-weight:600;font-size:14px;padding:0 8px;">{{ico "bell"}}{{index .T "webhook_section"}}</legend>
          <div class="hint" style="margin-bottom:10px;">{{index .T "webhook_hint"}}</div>
          <div id="webhook-list"><span class="hint">{{icoSpin}}</span></div>
          <div style="margin-top:10px;">
            <button type="button" class="btn btn-secondary btn-sm" onclick="webhookAdd()" style="margin:0;">{{index .T "webhook_add"}}</button>
            <button type="button" class="btn btn-neutral btn-sm" onclick="webhookAddWework()" style="margin:0 0 0 6px;">{{index .T "webhook_add_wework"}}</button>
          </div>
          <div class="hint" style="margin-top:10px;font-size:11px;">{{index .T "webhook_signature_doc"}}</div>
          <div id="webhook-msg" style="font-size:12px;margin-top:8px;"></div>

          <!-- Log push stays a toggle rather than an event subscription: it is
               a throttled stream (one line per second), not a discrete event. -->
          <div style="margin-top:12px;padding-top:10px;border-top:1px solid var(--line);">
            <label class="switch" style="display:flex;align-items:center;gap:6px;cursor:pointer;font-size:13px;margin:0;">
              <input type="checkbox" name="notify_log" value="1" style="width:auto;margin:0;"{{if .NotifyLog}} checked{{end}}>{{index .T "notify_log"}}
            </label>
            <div class="hint" style="font-size:11px;margin-top:4px;">{{index .T "notify_log_hint"}}</div>
          </div>
        </fieldset>

        <!-- Group: Jackett -->
        <fieldset id="jackett" style="border:1px solid var(--line);border-radius:10px;padding:14px 16px;margin-bottom:14px;">
          <legend style="font-weight:600;font-size:14px;padding:0 8px;">{{ico "indexers"}}Jackett</legend>

          <!-- Mode switch: managed install vs. an instance you run yourself -->
          <div style="margin-bottom:12px;">
            <label style="margin-bottom:6px;">{{index .T "jk_mode_label"}}</label>
            <div style="display:flex;gap:16px;flex-wrap:wrap;">
              <label style="display:flex;align-items:center;gap:6px;cursor:pointer;font-size:13px;margin:0;">
                <input type="radio" name="jackett_mode" value="managed" style="width:auto;margin:0;"
                  {{if eq .JackettMode "managed"}}checked{{end}} onchange="jkModeChanged()">
                {{index .T "jk_mode_managed"}}
              </label>
              <label style="display:flex;align-items:center;gap:6px;cursor:pointer;font-size:13px;margin:0;">
                <input type="radio" name="jackett_mode" value="external" style="width:auto;margin:0;"
                  {{if ne .JackettMode "managed"}}checked{{end}} onchange="jkModeChanged()">
                {{index .T "jk_mode_external"}}
              </label>
            </div>
            <div class="hint" style="margin-top:4px;">
              {{if eq .JackettMode "managed"}}{{index .T "jk_mode_managed_hint"}}{{else}}{{index .T "jk_mode_external_hint"}}{{end}}
            </div>
          </div>

          <!-- Connection details: used by both modes, auto-filled for managed -->
          <div style="display:flex;gap:10px;flex-wrap:wrap;align-items:flex-end;">
            <div style="flex:2;min-width:200px;">
              <label>Jackett URL</label>
              <input name="jackett_url" placeholder="http://localhost:9117" value="{{.JackettURL}}">
            </div>
            <div style="flex:1.5;min-width:160px;">
              <label>Jackett API Key</label>
              <div style="display:flex;align-items:center;gap:0;">
                <input name="jackett_apikey" placeholder="API Key" value="{{.JackettAPIKey}}" style="flex:1;">
                <button type="button" id="jk-test-btn" class="btn btn-secondary btn-sm" style="margin:0 0 0 6px;" onclick="testJackett()">{{index .T "jk_test_btn"}}</button>
              </div>
              <span id="jk-test-result" style="font-size:12px;"></span>
            </div>
            <div style="flex:1;min-width:140px;">
              <label>Admin 密码 <small style="color:var(--muted);">(WebUI 登录密码)</small></label>
              <input name="jackett_admin_password" type="password" placeholder="与 API Key 相同则留空" value="{{.JackettAdminPassword}}">
            </div>
          </div>

          <!-- Managed-install controls -->
          <div id="jk-managed-panel" style="margin-top:14px;padding-top:12px;border-top:1px solid var(--line);{{if ne .JackettMode "managed"}}display:none;{{end}}">
            <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:10px;">
              <button type="button" class="btn btn-neutral btn-sm" onclick="jkCheckEnv()" style="margin:0;">{{index .T "jk_env_refresh"}}</button>
              <button type="button" class="btn btn-neutral btn-sm" onclick="jkCheckUpdate()" style="margin:0;">{{index .T "jk_update_check_btn"}}</button>
              {{if .JackettInstalled}}
              <button type="button" id="jk-uninstall-btn" class="btn btn-danger btn-sm" onclick="jkUninstall()" style="margin:0;">{{index .T "jk_uninstall_btn"}}</button>
              {{else}}
              <button type="button" id="jk-install-btn" class="btn btn-primary btn-sm" onclick="jkInstall()" style="margin:0;">{{index .T "jk_install_btn"}}</button>
              {{end}}
            </div>

            <h3 style="font-size:13px;margin:12px 0 6px;">{{index .T "jk_env_title"}}</h3>
            <div class="hint" style="margin-bottom:6px;">{{index .T "jk_env_hint"}}</div>
            <div id="jk-env-body"><span class="hint">{{icoSpin}}</span></div>

            <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;margin:16px 0 6px;">
              <h3 style="font-size:13px;margin:0;">{{index .T "jk_update_title"}}</h3>
              <label class="switch" style="display:flex;align-items:center;gap:6px;cursor:pointer;font-size:13px;margin:0 0 0 auto;"><input type="checkbox" name="jackett_auto_check" value="1" style="width:auto;margin:0;"{{if .JackettAutoCheck}} checked{{end}}>{{index .T "jk_auto_check_label"}}</label>
            </div>
            <div class="hint" style="margin-bottom:8px;">{{index .T "jk_auto_check_hint"}}</div>
            <div id="jk-update-body"><span class="hint">{{icoSpin}}</span></div>
          </div>

          <!-- External mode note -->
          <div id="jk-external-panel" class="hint" style="margin-top:12px;padding-top:12px;border-top:1px solid var(--line);{{if eq .JackettMode "managed"}}display:none;{{end}}">
            {{index .T "jk_external_note"}}
          </div>
        </fieldset>

        <!-- Group: TMDB -->
        <fieldset id="tmdb" style="border:1px solid var(--line);border-radius:10px;padding:14px 16px;margin-bottom:14px;">
          <legend style="font-weight:600;font-size:14px;padding:0 8px;">{{ico "film"}}TMDB API</legend>
          <div style="display:flex;gap:10px;flex-wrap:wrap;align-items:flex-end;">
            <div style="flex:2;min-width:260px;">
              <label>TMDB API Key <small style="color:var(--muted);">(<a href="https://www.themoviedb.org/settings/api" target="_blank">{{index .T "tmdb_guide_get_key"}}</a>)</small></label>
              <input name="tmdb_apikey" placeholder="{{index .T "tmdb_key_placeholder"}}" value="{{.TMDBAPIKey}}">
            </div>
          </div>
        </fieldset>

        <div class="settings-footer">
          <div class="hint">{{index .T "db_path"}}: {{.Settings.DatabasePath}}</div>
          <button type="button" class="btn btn-danger" onclick="restartServer()">{{index .T "restart_service_btn"}}</button>
        </div>
      </form>
    </div>
    <!-- Lives outside the card/form and is tied back to the form with form=:
         the card's backdrop-filter would otherwise become the containing block
         of position:fixed and make the button scroll with the card. -->
    <button type="submit" id="settings-save-fab" class="settings-save-fab" form="settings-form" title="{{index .T "save"}}" aria-label="{{index .T "save"}}" aria-hidden="true">{{ico "save"}}</button>
    <script>
      // Populate the managed-Jackett panels on load. Both are cheap (a local
      // check and one GitHub request) and only rendered in managed mode.
      (function(){
        loadWebhooks();
        var managed=document.querySelector('input[name="jackett_mode"][value="managed"]');
        if(managed&&managed.checked){ jkCheckEnv(); jkCheckUpdate(); }
      })();
      // Floating save button: visible only while at least one form control
      // differs from its rendered value. Comparing serialized state also hides
      // it again when an edit is reverted, and ignores untouched fields.
      (function(){
        var form=document.getElementById('settings-form');
        var fab=document.getElementById('settings-save-fab');
        if(!form||!fab)return;
        function snapshot(){
          var parts=[];
          for(var i=0;i<form.elements.length;i++){
            var el=form.elements[i];
            if(!el.name||el.disabled)continue;
            var tag=el.tagName;
            if(tag==='BUTTON'||tag==='FIELDSET'||tag==='OUTPUT'||tag==='OBJECT')continue;
            var type=(el.type||'').toLowerCase();
            if(type==='submit'||type==='button'||type==='reset'||type==='image'||type==='file')continue;
            if((type==='checkbox'||type==='radio')&&!el.checked)continue;
            parts.push(encodeURIComponent(el.name)+'='+encodeURIComponent(el.value));
          }
          return parts.join('&');
        }
        var initial=snapshot();
        function refresh(){
          var dirty=snapshot()!==initial;
          fab.classList.toggle('show',dirty);
          fab.setAttribute('aria-hidden',dirty?'false':'true');
        }
        window.refreshSettingsSaveButton=refresh;
        form.addEventListener('input',refresh);
        form.addEventListener('change',refresh);
        // Catch values changed programmatically or restored by the browser
        // without firing input/change.
        setInterval(refresh,500);
        refresh();
      })();
    </script>
    {{end}}

  </div><!-- /.main -->

  <!-- RSS subscription modal -->
  <div id="sub-form" style="display:none;position:fixed;top:0;left:0;right:0;bottom:0;background:rgba(0,0,0,0.4);z-index:998;align-items:center;justify-content:center;" onclick="if(event.target===this)document.getElementById('sub-form').style.display='none'">
    <div style="background:#fff;border-radius:16px;padding:24px;width:92%;max-width:600px;max-height:85vh;overflow-y:auto;box-shadow:0 12px 40px rgba(0,0,0,.2);" onclick="event.stopPropagation()">
      <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:16px;">
        <h3 style="margin:0;">{{index .T "add_rss_sub_title"}}</h3>
        <button class="btn btn-icon btn-ghost btn-sm" onclick="document.getElementById('sub-form').style.display='none'">×</button>
      </div>
      <form action="/search/subscribe" method="post">
        <input type="hidden" name="query" id="sub-query">
        <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:flex-end;">
          <div style="flex:2;min-width:120px;"><label style="font-size:12px;">{{index .T "sub_name_label"}}</label><input name="name" id="sub-name" placeholder="{{index .T "add_sub_name_ph"}}" style="font-size:13px;"></div>
          <div style="flex:2;min-width:160px;"><label style="font-size:12px;">{{index .T "rss_addr_label"}}</label><input name="url" id="sub-url" placeholder="{{index .T "add_sub_url_ph"}}" style="font-size:13px;"></div>
          <div style="flex:1;min-width:200px;"><label style="font-size:12px;">{{index .T "dir_id_opt"}} / {{index .T "subdir_opt"}}</label><div style="display:flex;gap:4px;"><input name="cid" id="sub-cid" placeholder="cid" style="font-size:13px;flex:1;"><input name="savepath" placeholder="{{index .T "subdir_opt"}}" style="font-size:13px;flex:1;"><button type="button" class="btn btn-neutral btn-sm" onclick="browseDirsFor('sub-cid')" title="{{index .T "browse_btn"}}" style="margin:0;">{{index .T "browse_btn"}}</button></div></div>
        </div>
        <!-- Says what can go in the address field, because "just a feed URL" is
             not the constraint the caller runs into: the feed itself has to carry
             a magnet or torrent link per entry. -->
        <div class="hint" style="margin-top:8px;font-size:11px;line-height:1.6;">{{index .T "sub_form_hint"}}</div>
        <div style="margin-top:10px;text-align:right;">
          <button type="submit" class="btn btn-primary" style="margin-top:0;">{{index .T "add_sub_btn"}}</button>
        </div>
      </form>
    </div>
  </div>

  <!-- global modal -->
  <div id="g-modal" style="display:none;position:fixed;top:0;left:0;right:0;bottom:0;background:rgba(0,0,0,0.4);z-index:999;align-items:center;justify-content:center;" onclick="if(event.target===this)closeModal()">
    <div style="background:#fff;border-radius:12px;padding:20px;min-width:300px;max-width:500px;max-height:80vh;overflow-y:auto;box-shadow:0 4px 24px rgba(0,0,0,0.15);" onclick="event.stopPropagation()">
      <div id="g-modal-title" style="font-weight:600;margin-bottom:12px;"></div>
      <div id="g-modal-body"></div>
      <div id="g-modal-btns" style="margin-top:14px;display:flex;gap:8px;justify-content:flex-end;"></div>
    </div>
  </div>
  <script>
    var modalCb=null;
    function showModal(title,body,buttons){
      document.getElementById('g-modal-title').textContent=title;
      document.getElementById('g-modal-body').innerHTML=body;
      var btns=document.getElementById('g-modal-btns');
      btns.innerHTML='';
      (buttons||[{text:'{{index .T "confirm_btn"}}',cls:'btn-primary',cb:function(){closeModal()}}]).forEach(function(b){
        var btn=document.createElement('button');
        btn.textContent=b.text;btn.className='btn '+(b.cls||'btn-neutral');btn.style.margin='0';
        if(b.id)btn.id=b.id;
        btn.onclick=function(){if(b.cb)b.cb();};
        btns.appendChild(btn);
      });
      document.getElementById('g-modal').style.display='flex';
    }
    function closeModal(){document.getElementById('g-modal').style.display='none';modalCb=null;}
    function alertModal(msg){showModal('',escHTML(msg),[{text:'OK',cls:'btn-primary',cb:function(){closeModal()}}]);}
    async function confirmAsync(msg){return new Promise(function(resolve){showModal('',escHTML(msg),[{text:'Cancel',cls:'btn-neutral',cb:function(){closeModal();resolve(false);}},{text:'OK',cls:'btn-primary',cb:function(){closeModal();resolve(true);}}]);});}
    async function promptModal(title,label,defaultValue){return new Promise(function(resolve){var dv=(defaultValue||'').replace(/&/g,'&amp;').replace(/"/g,'&quot;').replace(/</g,'&lt;').replace(/>/g,'&gt;');var body='<div style="margin-bottom:6px;font-size:13px;color:var(--muted);">'+label+'</div><input id="g-modal-input" style="width:100%;padding:8px;border:1px solid var(--line);border-radius:6px;font-size:14px;box-sizing:border-box;" value="'+dv+'" onkeydown="if(event.key===&quot;Enter&quot;)document.getElementById(&quot;g-modal-btn-ok&quot;).click()" autofocus>';showModal(title,body,[{text:'Cancel',cls:'btn-neutral',cb:function(){closeModal();resolve(null);}},{text:'OK',cls:'btn-primary',id:'g-modal-btn-ok',cb:function(){var v=document.getElementById('g-modal-input').value.trim();closeModal();resolve(v);}}]);});}
    function submitConfirm(form,msg){if(event)event.preventDefault();confirmAsync(msg).then(function(ok){if(ok)form.submit();});}
    async function fsApi(endpoint,body){var r=await fetch(endpoint,{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams(body)});var t=await r.text();try{return JSON.parse(t);}catch(e){return{status:'error',message:t}}}
    async function fsRename(id,name){var nn=await promptModal('{{index .T "rename"}}','{{index .T "new_name"}}:',name);if(!nn||nn===name)return;var r=await fsApi('/api/fs/rename',{id:id,name:nn});if(r.status==='ok')location.reload();else alertModal(r.message||'Error');}
    async function fsDelete(id,name){var ok=await confirmAsync('{{index .T "confirm_delete"}} '+name+' ?');if(!ok)return;var r=await fsApi('/api/fs/delete',{id:id});if(r.status==='ok')location.reload();else alertModal(r.message||'Error');}
    async function fsNewFolder(parentId){var name=await promptModal('{{index .T "new_folder"}}','{{index .T "folder_name"}}:','');if(!name)return;var r=await fsApi('/api/fs/mkdir',{parent_id:parentId,name:name});if(r.status==='ok')location.reload();else alertModal(r.message||'Error');}
    async function fsMove(id,name){var target=await promptModal('{{index .T "move"}}','{{index .T "target_dir_id"}} '+name+':','');if(!target)return;var r=await fsApi('/api/fs/move',{id:id,target_dir:target});if(r.status==='ok')location.reload();else alertModal(r.message||'Error');}
    async function fsCopy(id,name){var target=await promptModal('{{index .T "copy"}}','{{index .T "target_dir_id"}} '+name+':','');if(!target)return;var r=await fsApi('/api/fs/copy',{id:id,target_dir:target});if(r.status==='ok')location.reload();else alertModal(r.message||'Error');}
  </script>
</body>
</html>`))
