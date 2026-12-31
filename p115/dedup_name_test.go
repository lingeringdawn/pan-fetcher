package p115

import (
	"os"
	"strings"
	"testing"
)

// TestProcessRSSFeedStoresRSSTitleAsDisplayName pins the wiring that makes the
// subscription cache list show the release title instead of the raw info hash.
//
// ProcessRSSFeed submits to 115 and cannot run in a unit test, so the contract
// is checked at the source level: after Add, the optional DedupNamer receives
// the RSS item title that belongs to the same chunk position.
func TestProcessRSSFeedStoresRSSTitleAsDisplayName(t *testing.T) {
	src, err := os.ReadFile("p115.go")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	for _, want := range []string{
		"type DedupNamer interface {",
		"SetDisplayName(subKey, magnet, name string)",
		"namer, _ := ag.Dedup.(DedupNamer)",
		"namer.SetDisplayName(subKey, u, names[base+j])",
		"base += len(urls)",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("ProcessRSSFeed no longer records the RSS title for the cache list: missing %q", want)
		}
	}
}
