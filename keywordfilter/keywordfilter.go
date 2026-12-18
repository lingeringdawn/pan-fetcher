// Package keywordfilter parses the group-aware keyword syntax shared by the
// search page's filter chips and the subscription keyword filter.
//
// The syntax is a list of whitespace-separated groups:
//
//	group:LoliHouse language:简日内封
//
// Within one group "|" means OR, across groups AND. A value that itself contains
// spaces is wrapped in double quotes:
//
//	source:"WebRip 1080p HEVC-10bit AAC" language:简繁外挂字幕
//
// Quoting matters because the search page's filter chips are raw bracketed
// title tags, and many of those ("WebRip 1080p HEVC-10bit AAC", "x264 AAC")
// contain spaces. Without quotes the value turned into several unrelated
// constraints, and the chip could not be recognised as selected again after a
// filter round-trip.
package keywordfilter

import (
	"strings"
	"unicode"
)

// SplitGroups splits a keyword string into its whitespace-separated groups.
//
// Quotes are removed and keep the enclosed whitespace inside the same group.
// A backslash escapes the next character inside quotes (\", \\). An unclosed
// quote simply runs to the end of the string, which keeps malformed hand-typed
// filters working rather than throwing their tail away.
func SplitGroups(s string) []string {
	var out []string
	var b strings.Builder
	inQuote := false
	escaped := false
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for _, r := range s {
		if inQuote {
			switch {
			case escaped:
				b.WriteRune(r)
				escaped = false
			case r == '\\':
				escaped = true
			case r == '"':
				inQuote = false
			default:
				b.WriteRune(r)
			}
			continue
		}
		switch {
		case r == '"':
			inQuote = true
		case unicode.IsSpace(r):
			flush()
		default:
			b.WriteRune(r)
		}
	}
	if escaped {
		b.WriteRune('\\')
	}
	flush()
	return out
}

// QuoteValue renders one tag value for the keyword syntax. Values without
// whitespace or quotes are left untouched, so the common case reads the same as
// it always did.
func QuoteValue(v string) string {
	if !strings.ContainsAny(v, " \t\r\n\"") {
		return v
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
