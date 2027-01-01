package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestTemplateOutputEscapingRegression pins the XSS fixes: upstream titles,
// URLs and error messages must be escaped before reaching innerHTML, and
// secrets must never be echoed back into form values.
func TestTemplateOutputEscapingRegression(t *testing.T) {
	src := readSource(t, templateSourceFile)

	for _, forbidden := range []string{
		`value="{{.Settings.WebPassword}}"`,
		`value="{{.Cookies}}"`,
		`<div class="tmdb-card-title">'+it.title+`,
		`data-type="'+it.media_type+'"`,
		`' + it.title + '</div>`,
		`+' '+j.msg`,
		`+' '+e.message`,
	} {
		if strings.Contains(src, forbidden) {
			t.Errorf("template still contains a raw interpolation sink %q", forbidden)
		}
	}
	for _, want := range []string{
		`escHTML(item.title)`,
		`escHTML(href)`,
		`tmdbCardInnerHTML(it)`,
		`function safeHref(u){`,
		`function safePosterURL(u){`,
		`escHTML(msg)`,
		`name="web_password_clear"`,
		`action="/logout" method="post"`,
		`function saveSearchStateNow(){`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("template is missing hardening marker %q", want)
		}
	}
}

func TestLoginEndpointsRequireSessionAndRssSearchAuth(t *testing.T) {
	saved := currentWebPassword()
	setWebPasswordValue("")
	t.Cleanup(func() { setWebPasswordValue(saved) })
	SetPassword("correct-horse-battery")

	s := &Server{Port: 8115}
	mux := http.NewServeMux()
	s.registerRoutes(mux)

	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/login/cookies"},
		{http.MethodPost, "/login/qrcode"},
		{http.MethodGet, "/login/qrcode?poll=1"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader("cookies=abc"))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
			t.Errorf("%s %s without a session: status=%d location=%q, want redirect to /login",
				tc.method, tc.path, rec.Code, rec.Header().Get("Location"))
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/rss/search?q=foo", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated /rss/search status=%d, want 401", rec.Code)
	}

	// The loopback feed token used by the subscription runner is accepted.
	tokenReq := httptest.NewRequest(http.MethodGet, "/rss/search?q=foo&feed_token="+url.QueryEscape(feedToken), nil)
	tokenRec := httptest.NewRecorder()
	mux.ServeHTTP(tokenRec, tokenReq)
	if tokenRec.Code == http.StatusUnauthorized {
		t.Error("loopback feed token was rejected by /rss/search")
	}

	// A valid session cookie is accepted too.
	token := newSessionToken()
	createSession(token)
	sessReq := httptest.NewRequest(http.MethodGet, "/rss/search?q=foo", nil)
	sessReq.AddCookie(&http.Cookie{Name: "r2c_session", Value: token})
	sessRec := httptest.NewRecorder()
	mux.ServeHTTP(sessRec, sessReq)
	if sessRec.Code == http.StatusUnauthorized {
		t.Error("valid web session was rejected by /rss/search")
	}
}

func TestLoginCookieFlagsAndLogoutMethod(t *testing.T) {
	saved := currentWebPassword()
	setWebPasswordValue("")
	webLoginLimiter.reset("192.0.2.1")
	t.Cleanup(func() {
		setWebPasswordValue(saved)
		webLoginLimiter.reset("192.0.2.1")
	})
	SetPassword("correct-horse")
	if !isPasswordHash(currentWebPassword()) {
		t.Fatalf("SetPassword must store a hash, got %q", currentWebPassword())
	}

	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader("password=correct-horse"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	s := &Server{}
	s.handleLogin(rec, req)
	if rec.Code != http.StatusSeeOther {
		t.Fatalf("login status=%d body=%s", rec.Code, rec.Body.String())
	}
	var sessionCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "r2c_session" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil || sessionCookie.Value == "" {
		t.Fatal("login did not issue a session cookie")
	}
	if !sessionCookie.HttpOnly {
		t.Error("session cookie must be HttpOnly")
	}
	if sessionCookie.SameSite != http.SameSiteLaxMode {
		t.Errorf("session cookie SameSite=%v, want Lax", sessionCookie.SameSite)
	}
	if !validSession(sessionCookie.Value) {
		t.Error("issued session token is not valid")
	}

	// Logout must be a POST; GET is rejected.
	getRec := httptest.NewRecorder()
	s.handleLogout(getRec, httptest.NewRequest(http.MethodGet, "/logout", nil))
	if getRec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /logout status=%d, want 405", getRec.Code)
	}
	postRec := httptest.NewRecorder()
	postReq := httptest.NewRequest(http.MethodPost, "/logout", nil)
	postReq.AddCookie(sessionCookie)
	s.handleLogout(postRec, postReq)
	if validSession(sessionCookie.Value) {
		t.Error("logout did not revoke the session")
	}
}

func TestLoginRateLimiter(t *testing.T) {
	l := &loginLimiter{attempts: make(map[string]*loginAttempt)}
	for i := 0; i < loginMaxFailures; i++ {
		l.fail("203.0.113.9")
	}
	if _, blocked := l.blocked("203.0.113.9"); !blocked {
		t.Fatal("the limiter must block after repeated failures")
	}
	if _, blocked := l.blocked("203.0.113.10"); blocked {
		t.Error("one client's lockout must not block a different address")
	}
	l.reset("203.0.113.9")
	if _, blocked := l.blocked("203.0.113.9"); blocked {
		t.Error("reset must clear the lockout")
	}
}

func TestCSRFGuardAndSecurityHeaders(t *testing.T) {
	handler := securityHeaders(csrfGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})))

	cross := httptest.NewRequest(http.MethodPost, "/settings", nil)
	cross.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, cross)
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-site POST status=%d, want 403", rec.Code)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Error("security headers missing on rejection path")
	}

	same := httptest.NewRequest(http.MethodPost, "/settings", nil)
	same.Header.Set("Origin", "http://example.com")
	rec2 := httptest.NewRecorder()
	handler.ServeHTTP(rec2, same)
	if rec2.Code != http.StatusNoContent {
		t.Errorf("same-origin POST status=%d, want 204", rec2.Code)
	}

	noOrigin := httptest.NewRequest(http.MethodPost, "/settings", nil)
	rec3 := httptest.NewRecorder()
	handler.ServeHTTP(rec3, noOrigin)
	if rec3.Code != http.StatusNoContent {
		t.Errorf("non-browser POST without Origin status=%d, want 204", rec3.Code)
	}

	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "same-origin",
	} {
		if got := rec3.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	if csp := rec3.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP missing frame-ancestors: %q", csp)
	}
}

func TestListenAddrUsesConfiguredDomain(t *testing.T) {
	s := &Server{Port: 8115}
	if got := s.listenAddr(); got != ":8115" {
		t.Errorf("empty domain listen address = %q, want :8115", got)
	}
	s.SetDomain("127.0.0.1")
	if got := s.listenAddr(); got != "127.0.0.1:8115" {
		t.Errorf("loopback listen address = %q", got)
	}
	s.SetDomain("::1")
	if got := s.listenAddr(); got != "[::1]:8115" {
		t.Errorf("IPv6 listen address = %q", got)
	}
}

func TestInitialPasswordGeneratedOnce(t *testing.T) {
	savedDir, savedPw := dataDir, currentWebPassword()
	dataDir = t.TempDir()
	setWebPasswordValue("")
	t.Cleanup(func() {
		dataDir = savedDir
		setWebPasswordValue(savedPw)
	})

	generated, err := EnsureInitialWebPassword()
	if err != nil {
		t.Fatalf("EnsureInitialWebPassword: %v", err)
	}
	if len(generated) < 16 {
		t.Errorf("generated password is too short: %d chars", len(generated))
	}
	if currentWebPassword() == "" || !verifyPassword(currentWebPassword(), generated) {
		t.Error("generated password does not verify against the stored hash")
	}
	fi, err := os.Stat(filepath.Join(dataDir, "web-settings.json"))
	if err != nil {
		t.Fatalf("web-settings.json not written: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("web-settings.json mode = %v, want 0600", fi.Mode().Perm())
	}

	// A second call must not overwrite the existing password.
	setWebPasswordValue("")
	again, err := EnsureInitialWebPassword()
	if err != nil {
		t.Fatalf("second EnsureInitialWebPassword: %v", err)
	}
	if again != "" {
		t.Error("an existing installation must not have its password regenerated")
	}
}
