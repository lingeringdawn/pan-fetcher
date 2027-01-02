package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lingeringdawn/pan-fetcher/jackett"
	"github.com/lingeringdawn/pan-fetcher/notify"
)

func jackettAutoCheckboxChecked(body string) bool {
	i := strings.Index(body, `name="jackett_auto_check"`)
	if i < 0 {
		return false
	}
	end := strings.Index(body[i:], ">")
	if end < 0 {
		return false
	}
	return strings.Contains(body[i:i+end], " checked")
}

func jackettAutoCheckRunning(srv *Server) bool {
	srv.jackettCheckMu.Lock()
	defer srv.jackettCheckMu.Unlock()
	return srv.jackettCheckCancel != nil
}

func getSettingsPageForTest(t *testing.T, srv *Server) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/settings", nil)
	srv.handleSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /settings status = %d body=%s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func createManagedJackettForTest(t *testing.T, settingsPath string) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(settingsPath), "jackett")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir Jackett dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "jackett"), []byte("fake binary"), 0o755); err != nil {
		t.Fatalf("write fake Jackett: %v", err)
	}
}

// TestJackettAutoCheckSettingPersistsAndControlsPoll covers the switch from
// form POST through disk persistence to the background checker lifecycle.
func TestJackettAutoCheckSettingPersistsAndControlsPoll(t *testing.T) {
	srv, _, settingsPath := newJackettTestServer(t, webSettings{
		Lang:        "zh",
		JackettMode: JackettModeManaged,
	})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	t.Cleanup(srv.stopJackettAutoCheck)
	srv.startJackettAutoCheck(ctx)

	body := getSettingsPageForTest(t, srv)
	if !strings.Contains(body, `name="jackett_auto_check"`) {
		t.Fatal("settings page is missing the Jackett auto-check checkbox")
	}
	if jackettAutoCheckboxChecked(body) {
		t.Fatal("the Jackett auto-check checkbox should default to unchecked")
	}
	if jackettAutoCheckRunning(srv) {
		t.Fatal("disabled setting must not start the Jackett update poll")
	}

	// Full form submitted with the checkbox ticked: persisted, renders checked
	// in the response, and starts the poll immediately.
	rec := postSettings(t, srv, url.Values{
		"settings_submitted": {"1"},
		"jackett_mode":       {JackettModeManaged},
		"jackett_auto_check": {"1"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /settings status = %d", rec.Code)
	}
	if ws := readSettingsFile(t, settingsPath); !ws.JackettAutoCheck {
		t.Error("jackett_auto_check=true was not persisted")
	}
	if !jackettAutoCheckRunning(srv) {
		t.Error("enabling jackett_auto_check should start the update poll immediately")
	}
	if !jackettAutoCheckboxChecked(rec.Body.String()) {
		t.Error("saved settings response should render the checkbox checked")
	}

	// A partial POST (the Jackett discovery flow uses one) has no form marker
	// and must leave both the stored setting and the running poll alone.
	postSettings(t, srv, url.Values{"jackett_url": {"http://127.0.0.1:9117"}})
	if ws := readSettingsFile(t, settingsPath); !ws.JackettAutoCheck {
		t.Error("partial POST cleared jackett_auto_check")
	}
	if !jackettAutoCheckRunning(srv) {
		t.Error("partial POST stopped the Jackett update poll")
	}

	// External mode never polls, while keeping the preference for a later
	// switch back to managed mode.
	postSettings(t, srv, url.Values{
		"settings_submitted": {"1"},
		"jackett_mode":       {JackettModeExternal},
		"jackett_auto_check": {"1"},
	})
	if ws := readSettingsFile(t, settingsPath); !ws.JackettAutoCheck {
		t.Error("external mode should keep the saved preference for managed mode")
	}
	if jackettAutoCheckRunning(srv) {
		t.Error("external mode must stop the managed-Jackett update poll")
	}

	// Full form without the checkbox while back in managed mode: off.
	postSettings(t, srv, url.Values{
		"settings_submitted": {"1"},
		"jackett_mode":       {JackettModeManaged},
	})
	if ws := readSettingsFile(t, settingsPath); ws.JackettAutoCheck {
		t.Error("submitting the full form with the checkbox unchecked should turn it off")
	}
	if jackettAutoCheckRunning(srv) {
		t.Error("disabled setting should leave the update poll stopped")
	}
}

func TestJackettAutoCheckTranslations(t *testing.T) {
	checks := []struct {
		lang string
		key  string
		want string
	}{
		{"zh", "jk_auto_check_label", "自动检查更新并通知"},
		{"en", "jk_auto_check_label", "Auto-check for updates and notify"},
		{"zh", "jk_auto_check_hint", ""},
		{"en", "jk_auto_check_hint", ""},
	}
	for _, tc := range checks {
		got := tr(tc.lang, tc.key)
		if tc.want != "" && got != tc.want {
			t.Errorf("tr(%q, %q) = %q, want %q", tc.lang, tc.key, got, tc.want)
		}
		if got == "" {
			t.Errorf("tr(%q, %q) is empty", tc.lang, tc.key)
		}
	}
	if got := eventTypeLabel("zh", notify.EventJackettUpdateAvailable); got != "Jackett 有新版本" {
		t.Errorf("zh Jackett update event label = %q", got)
	}
	if got := eventTypeLabel("en", notify.EventJackettUpdateAvailable); got != "Jackett update available" {
		t.Errorf("en Jackett update event label = %q", got)
	}
}

// TestJackettAutoCheckStartsAtServerStartup ensures the poll is wired to the
// server lifetime rather than only to a settings POST.
func TestJackettAutoCheckStartsAtServerStartup(t *testing.T) {
	body := funcBody(t, readSource(t, "server.go"), "func (s *Server) Start(ctx context.Context) error")
	if !strings.Contains(body, "startJackettAutoCheck(ctx)") {
		t.Error("Server.Start must start the managed-Jackett update poll")
	}
}

func TestCheckJackettUpdateOnceGuardsManagedInstall(t *testing.T) {
	cases := []struct {
		name      string
		mode      string
		auto      bool
		installed bool
		wantCall  bool
	}{
		{"managed enabled installed", JackettModeManaged, true, true, true},
		{"empty mode defaults to managed", "", true, true, true},
		{"disabled", JackettModeManaged, false, true, false},
		{"not installed", JackettModeManaged, true, false, false},
		{"external mode", JackettModeExternal, true, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, settingsPath := newJackettTestServer(t, webSettings{
				Lang:             "zh",
				JackettMode:      tc.mode,
				JackettAutoCheck: tc.auto,
			})
			if tc.installed {
				createManagedJackettForTest(t, settingsPath)
			}
			var calls atomic.Int32
			old := fetchJackettUpdateStatus
			fetchJackettUpdateStatus = func(ctx context.Context, dir string) jackett.UpdateStatus {
				calls.Add(1)
				return jackett.UpdateStatus{Installed: "v0.25.407", Latest: "v0.25.407"}
			}
			t.Cleanup(func() { fetchJackettUpdateStatus = old })

			if got := srv.checkJackettUpdateOnce(context.Background(), "previous"); got != "previous" {
				t.Errorf("lastSeen = %q, want previous", got)
			}
			if called := calls.Load() > 0; called != tc.wantCall {
				t.Errorf("update check called = %v, want %v", called, tc.wantCall)
			}
		})
	}
}

type jackettEventCapture struct {
	events chan notify.Event
}

func (c *jackettEventCapture) Name() string { return "jackett-auto-check-test" }
func (c *jackettEventCapture) Events() []notify.EventType {
	return []notify.EventType{notify.EventJackettUpdateAvailable}
}
func (c *jackettEventCapture) Send(ev notify.Event) error {
	c.events <- ev
	return nil
}

func awaitJackettEvent(t *testing.T, ch <-chan notify.Event) notify.Event {
	t.Helper()
	select {
	case ev := <-ch:
		return ev
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Jackett update notification")
		return notify.Event{}
	}
}

func expectNoJackettEvent(t *testing.T, ch <-chan notify.Event) {
	t.Helper()
	select {
	case ev := <-ch:
		t.Fatalf("unexpected extra notification: %+v", ev)
	case <-time.After(150 * time.Millisecond):
	}
}

// TestCheckJackettUpdateOnceNotifiesOncePerVersion checks the notification
// contents, once-per-version de-duplication, and that failures/non-updates are
// silent.
func TestCheckJackettUpdateOnceNotifiesOncePerVersion(t *testing.T) {
	srv, _, settingsPath := newJackettTestServer(t, webSettings{
		Lang:             "zh",
		JackettMode:      JackettModeManaged,
		JackettAutoCheck: true,
	})
	createManagedJackettForTest(t, settingsPath)

	status := jackett.UpdateStatus{Installed: "v0.25.407", Latest: "v0.25.436", HasUpdate: true}
	old := fetchJackettUpdateStatus
	fetchJackettUpdateStatus = func(ctx context.Context, dir string) jackett.UpdateStatus {
		return status
	}
	t.Cleanup(func() { fetchJackettUpdateStatus = old })

	capture := &jackettEventCapture{events: make(chan notify.Event, 8)}
	notify.SetChannels([]notify.Channel{capture})
	t.Cleanup(func() { notify.SetChannels(nil) })

	last := srv.checkJackettUpdateOnce(context.Background(), "")
	if last != "v0.25.436" {
		t.Fatalf("lastSeen after first check = %q, want v0.25.436", last)
	}
	ev := awaitJackettEvent(t, capture.events)
	if ev.Type != notify.EventJackettUpdateAvailable {
		t.Errorf("event type = %q, want %q", ev.Type, notify.EventJackettUpdateAvailable)
	}
	if ev.Title != "Jackett 有新版本" {
		t.Errorf("event title = %q", ev.Title)
	}
	if !strings.Contains(ev.Body, "v0.25.436") || !strings.Contains(ev.Body, "v0.25.407") || !strings.Contains(ev.Body, "Jackett") {
		t.Errorf("event body = %q", ev.Body)
	}
	if ev.Data["latest"] != "v0.25.436" || ev.Data["current"] != "v0.25.407" {
		t.Errorf("event data = %#v", ev.Data)
	}

	// The same pending version must not notify again on the next poll.
	if got := srv.checkJackettUpdateOnce(context.Background(), last); got != last {
		t.Errorf("same version changed lastSeen to %q", got)
	}
	expectNoJackettEvent(t, capture.events)

	// A newer release is a new notification.
	status = jackett.UpdateStatus{Installed: "v0.25.436", Latest: "v0.25.500", HasUpdate: true}
	last = srv.checkJackettUpdateOnce(context.Background(), last)
	if last != "v0.25.500" {
		t.Fatalf("lastSeen after second version = %q, want v0.25.500", last)
	}
	ev = awaitJackettEvent(t, capture.events)
	if ev.Data["latest"] != "v0.25.500" || ev.Data["current"] != "v0.25.436" {
		t.Errorf("second event data = %#v", ev.Data)
	}

	// A failed check is silent and does not reset de-duplication state.
	status = jackett.UpdateStatus{Installed: "v0.25.436", Error: "rate limited"}
	if got := srv.checkJackettUpdateOnce(context.Background(), last); got != last {
		t.Errorf("failed check changed lastSeen to %q", got)
	}
	expectNoJackettEvent(t, capture.events)

	// No update: silent.
	status = jackett.UpdateStatus{Installed: "v0.25.500", Latest: "v0.25.500", HasUpdate: false}
	if got := srv.checkJackettUpdateOnce(context.Background(), last); got != last {
		t.Errorf("up-to-date check changed lastSeen to %q", got)
	}
	expectNoJackettEvent(t, capture.events)
}

func TestAutoCheckJackettLoopRepeatsAndStops(t *testing.T) {
	srv, _, settingsPath := newJackettTestServer(t, webSettings{
		Lang:             "zh",
		JackettMode:      JackettModeManaged,
		JackettAutoCheck: true,
	})
	createManagedJackettForTest(t, settingsPath)

	var calls atomic.Int32
	old := fetchJackettUpdateStatus
	fetchJackettUpdateStatus = func(ctx context.Context, dir string) jackett.UpdateStatus {
		calls.Add(1)
		return jackett.UpdateStatus{Installed: "v0.25.436", Latest: "v0.25.436"}
	}
	t.Cleanup(func() { fetchJackettUpdateStatus = old })

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		srv.autoCheckJackettUpdatesEvery(ctx, time.Millisecond, 5*time.Millisecond)
		close(done)
	}()

	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if calls.Load() < 2 {
		cancel()
		<-done
		t.Fatalf("loop made %d checks, want at least 2", calls.Load())
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("update loop did not stop after cancellation")
	}
	after := calls.Load()
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != after {
		t.Errorf("loop kept checking after cancellation: %d -> %d", after, calls.Load())
	}
}
