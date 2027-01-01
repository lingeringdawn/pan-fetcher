package media

import "testing"

// BenchmarkParseTitle measures release-name parsing, called once per feed item
// during subscription matching and video metadata extraction.
func BenchmarkParseTitle(b *testing.B) {
	title := "[豌豆字幕组][关于我转生变成史莱姆这档事 剧场版02 苍海之泪篇 / Tensei Shitara Slime Datta Ken Movie02][BDRip 1080p HEVC-10bit AAC][简体][MP4]"
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		info := ParseTitle(title)
		if info == nil || info.Title == "" {
			b.Fatal("empty parse")
		}
	}
}
