package rsssite

import (
	neturl "net/url"
	"strings"
	"testing"
)

// TestEnsureMagnetNameFillsEmptyDn is the regression test for the subscription
// cache showing hashes instead of release names: dmhy (via Jackett) returns
// magnets with an empty dn= placeholder, which used to be taken as "already
// named".
func TestEnsureMagnetNameFillsEmptyDn(t *testing.T) {
	const title = "[豌豆字幕组&LoliHouse] 某番 - 01 [1080p 简繁内封]"
	in := "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=&tr=udp://tracker.example:80"
	got := EnsureMagnetName(in, title)
	if !strings.Contains(got, "dn="+neturl.QueryEscape(title)) {
		t.Errorf("empty dn= was not filled: %s", got)
	}
	if name := ExtractNameFromMagnet(got); name != title {
		t.Errorf("round trip name = %q, want %q", name, title)
	}
	// The hash and tracker parameters must be untouched.
	if !strings.Contains(got, "xt=urn:btih:0123456789abcdef0123456789abcdef01234567") ||
		!strings.Contains(got, "tr=udp://tracker.example:80") {
		t.Errorf("other magnet parameters changed: %s", got)
	}
}

func TestEnsureMagnetNameAppendsMissingDn(t *testing.T) {
	const title = "某番 02"
	got := EnsureMagnetName("magnet:?xt=urn:btih:aaa&tr=udp://x", title)
	if name := ExtractNameFromMagnet(got); name != title {
		t.Errorf("name = %q, want %q (magnet %s)", name, title, got)
	}
}

func TestEnsureMagnetNameKeepsExistingDn(t *testing.T) {
	in := "magnet:?xt=urn:btih:aaa&dn=Indexer-Name&tr=udp://x"
	if got := EnsureMagnetName(in, "Feed Title"); got != in {
		t.Errorf("a non-empty dn= must be kept, got %s", got)
	}
}

func TestEnsureMagnetNameNoTitleOrNotMagnet(t *testing.T) {
	in := "magnet:?xt=urn:btih:aaa&dn=&tr=udp://x"
	if got := EnsureMagnetName(in, ""); got != in {
		t.Errorf("empty title should leave the magnet alone: %s", got)
	}
	if got := EnsureMagnetName("https://example.test/a.torrent", "x"); got != "https://example.test/a.torrent" {
		t.Errorf("non-magnet should be untouched: %s", got)
	}
}
