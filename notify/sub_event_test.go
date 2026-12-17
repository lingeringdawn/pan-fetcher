package notify

import (
	"strings"
	"testing"
)

func TestSubscriptionEventsAreSelectable(t *testing.T) {
	for _, want := range []EventType{EventSubFailed, EventSubRecovered} {
		if !want.Valid() {
			t.Errorf("%q should be valid", want)
		}
		found := false
		for _, have := range AllEventTypes() {
			if have == want {
				found = true
			}
		}
		if !found {
			t.Errorf("%q missing from AllEventTypes", want)
		}
	}

	kept := parseEventTypes([]string{"sub.failed", "sub.recovered", "not.a.real.event"})
	if len(kept) != 2 || kept[0] != EventSubFailed || kept[1] != EventSubRecovered {
		t.Errorf("parseEventTypes kept %v", kept)
	}
}

func TestSubFailedEventCarriesDetail(t *testing.T) {
	ev := SubFailedEvent("某订阅", "fetch RSS failed: http://example.test/feed")
	if ev.Type != EventSubFailed {
		t.Errorf("type = %q", ev.Type)
	}
	if ev.Data["sub"] != "某订阅" {
		t.Errorf("data sub = %v", ev.Data["sub"])
	}
	if ev.Data["error"] != "fetch RSS failed: http://example.test/feed" {
		t.Errorf("data error = %v", ev.Data["error"])
	}
	if !strings.Contains(ev.Body, "某订阅") || !strings.Contains(ev.Body, "fetch RSS failed") {
		t.Errorf("body missing content: %s", ev.Body)
	}
}

func TestSubRecoveredEventCarriesSub(t *testing.T) {
	ev := SubRecoveredEvent("某订阅")
	if ev.Type != EventSubRecovered {
		t.Errorf("type = %q", ev.Type)
	}
	if ev.Data["sub"] != "某订阅" {
		t.Errorf("data sub = %v", ev.Data["sub"])
	}
	if !strings.Contains(ev.Body, "某订阅") {
		t.Errorf("body missing sub: %s", ev.Body)
	}
}

func TestSubFailedClipsLongDetail(t *testing.T) {
	huge := strings.Repeat("错误", 1000)
	ev := SubFailedEvent("某订阅", huge)
	// WeCom caps markdown at 4096 bytes; a long error must not eat the budget.
	if len(ev.Body) > 4096 {
		t.Errorf("body is %d bytes, want <= 4096", len(ev.Body))
	}
}
