package notify

import (
	"strings"
	"testing"
)

func TestJackettUpdateEventAndType(t *testing.T) {
	if !EventJackettUpdateAvailable.Valid() {
		t.Fatalf("%q should be a valid event type", EventJackettUpdateAvailable)
	}
	found := false
	for _, have := range AllEventTypes() {
		if have == EventJackettUpdateAvailable {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("%q missing from AllEventTypes", EventJackettUpdateAvailable)
	}

	ev := JackettUpdateAvailableEvent("v0.25.436", "v0.25.407")
	if ev.Type != EventJackettUpdateAvailable {
		t.Errorf("type = %q", ev.Type)
	}
	if ev.Title != "Jackett 有新版本" {
		t.Errorf("title = %q", ev.Title)
	}
	if !strings.Contains(ev.Body, "v0.25.436") || !strings.Contains(ev.Body, "v0.25.407") {
		t.Errorf("body = %q", ev.Body)
	}
	if ev.Data["latest"] != "v0.25.436" || ev.Data["current"] != "v0.25.407" {
		t.Errorf("data = %#v", ev.Data)
	}

	// An install without a recorded version still produces a readable message.
	unknown := JackettUpdateAvailableEvent("v0.25.436", "")
	if !strings.Contains(unknown.Body, "未知") {
		t.Errorf("unknown current version body = %q", unknown.Body)
	}
}

func TestJackettUpdateEventSubscription(t *testing.T) {
	kept := parseEventTypes([]string{
		string(EventUpdateAvailable),
		string(EventJackettUpdateAvailable),
		"not.a.real.event",
	})
	if len(kept) != 2 || kept[0] != EventUpdateAvailable || kept[1] != EventJackettUpdateAvailable {
		t.Errorf("parseEventTypes kept %v, want update.available then jackett.update.available", kept)
	}

	ch := NewWebhookChannel(WebhookConfig{
		ID:      "w",
		URL:     "http://example.invalid",
		Enabled: true,
		Events:  []string{string(EventJackettUpdateAvailable)},
	})
	if !wants(ch, EventJackettUpdateAvailable) {
		t.Error("a channel subscribed to jackett.update.available should receive it")
	}
	if wants(ch, EventUpdateAvailable) {
		t.Error("a channel subscribed only to jackett.update.available should not receive app updates")
	}
}
