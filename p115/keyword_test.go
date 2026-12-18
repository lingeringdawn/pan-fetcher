package p115

import "testing"

// TestMatchKeywordQuotedMultiWordTag covers a subscription keyword carrying a
// title tag that itself contains spaces. Quoting keeps it as one phrase; without
// quotes the value used to be split into several independent terms.
func TestMatchKeywordQuotedMultiWordTag(t *testing.T) {
	title := "[豌豆字幕组&LoliHouse] 关于我转生变成史莱姆这档事 - 01 [WebRip 1080p HEVC-10bit AAC][简繁外挂字幕]"
	kw := `group:豌豆字幕组&LoliHouse language:简繁外挂字幕 source:"WebRip 1080p HEVC-10bit AAC"`
	if !matchKeyword(title, kw) {
		t.Error("quoted multi-word tag should match its full phrase")
	}

	other := "[豌豆字幕组&LoliHouse] 关于我转生变成史莱姆这档事 - 02 [1080p AAC][简繁外挂字幕]"
	if matchKeyword(other, kw) {
		t.Error("a title without the quoted phrase must not match")
	}
}

// TestMatchKeywordLegacyUnquotedSyntax confirms pre-existing keyword filters
// without quotes keep working exactly as before.
func TestMatchKeywordLegacyUnquotedSyntax(t *testing.T) {
	title := "[NEST] 侦探已死 - 01 [简日内封][1080p]"
	if !matchKeyword(title, "group:NEST language:简日内封") {
		t.Error("legacy unquoted keyword should still match")
	}
	if matchKeyword(title, "group:OTHER") {
		t.Error("unrelated group should not match")
	}
}
