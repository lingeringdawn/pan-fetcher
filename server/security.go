package server

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lingeringdawn/pan-fetcher/internal/atomicfile"
)

// Password storage format: pbkdf2-sha256$<iterations>$<salt-b64>$<hash-b64>.
// A value without the prefix is a legacy plaintext password; it still verifies
// and is migrated to a hash the next time settings are saved or loaded.
const (
	passwordAlgo       = "pbkdf2-sha256"
	passwordIterations = 210_000
	passwordSaltBytes  = 16
	passwordHashBytes  = 32
	sessionTTL         = 7 * 24 * time.Hour
)

func isPasswordHash(s string) bool {
	return strings.HasPrefix(s, passwordAlgo+"$")
}

// hashPassword derives a PBKDF2-HMAC-SHA256 hash with a fresh random salt.
func hashPassword(pw string) (string, error) {
	if pw == "" {
		return "", nil
	}
	salt := make([]byte, passwordSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, pw, salt, passwordIterations, passwordHashBytes)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s$%d$%s$%s", passwordAlgo, passwordIterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key)), nil
}

// verifyPassword compares pw against a stored hash (or a legacy plaintext
// value) in constant time.
func verifyPassword(stored, pw string) bool {
	if stored == "" {
		return false
	}
	if !isPasswordHash(stored) {
		return subtle.ConstantTimeCompare([]byte(stored), []byte(pw)) == 1
	}
	parts := strings.Split(stored, "$")
	if len(parts) != 4 {
		return false
	}
	iter, err := strconv.Atoi(parts[1])
	if err != nil || iter < 1 || iter > 10_000_000 {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[2])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[3])
	if err != nil || len(want) == 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pw, salt, iter, len(want))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, want) == 1
}

// randomToken returns n random bytes hex encoded.
func randomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failing is unrecoverable for auth; refuse to continue
		// with a predictable value.
		panic("crypto/rand failed: " + err.Error())
	}
	return hex.EncodeToString(b)
}

// generatePassword returns a URL-safe random password with ~n bytes of entropy.
func generatePassword(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ---------- login rate limiting ----------

const (
	loginMaxFailures = 5
	loginWindow      = 15 * time.Minute
	loginLockout     = 15 * time.Minute
)

type loginAttempt struct {
	failures    int
	windowStart time.Time
	lockedUntil time.Time
	lastSeen    time.Time
}

type loginLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
}

var webLoginLimiter = &loginLimiter{attempts: make(map[string]*loginAttempt)}

func (l *loginLimiter) pruneLocked(now time.Time) {
	for k, a := range l.attempts {
		if now.Sub(a.lastSeen) > 4*loginWindow {
			delete(l.attempts, k)
		}
	}
}

// blocked reports whether ip must wait before another password attempt.
func (l *loginLimiter) blocked(ip string) (time.Duration, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.pruneLocked(now)
	a := l.attempts[ip]
	if a == nil {
		return 0, false
	}
	if now.Before(a.lockedUntil) {
		return a.lockedUntil.Sub(now), true
	}
	return 0, false
}

func (l *loginLimiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	l.pruneLocked(now)
	a := l.attempts[ip]
	if a == nil {
		a = &loginAttempt{windowStart: now}
		l.attempts[ip] = a
	}
	if now.Sub(a.windowStart) > loginWindow {
		a.failures = 0
		a.windowStart = now
	}
	a.failures++
	a.lastSeen = now
	if a.failures >= loginMaxFailures {
		a.lockedUntil = now.Add(loginLockout)
	}
}

func (l *loginLimiter) reset(ip string) {
	l.mu.Lock()
	delete(l.attempts, ip)
	l.mu.Unlock()
}

// clientIP extracts the peer address used for rate limiting. Proxy headers are
// deliberately not trusted here: they are attacker-controlled on direct
// connections and would let a brute-forcer rotate the key freely.
func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}

// ---------- request helpers ----------

// isSecureRequest reports whether the browser reached us over HTTPS, either
// directly or through a TLS-terminating reverse proxy.
func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

// setSessionCookie writes the session cookie with the attributes browsers need
// to keep it away from scripts and cross-site requests.
func setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     "r2c_session",
		Value:    token,
		Path:     "/",
		MaxAge:   int(sessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "r2c_session",
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// ---------- middleware ----------

// securityHeaders adds defence-in-depth headers to every response. The panel
// uses inline scripts and inline styles today, so those two sources still need
// 'unsafe-inline'; frame-ancestors, base-uri, form-action and connect-src keep
// the important restrictions even so.
func securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; " +
		"script-src 'self' 'unsafe-inline'; " +
		"style-src 'self' 'unsafe-inline'; " +
		"img-src 'self' data: https://image.tmdb.org; " +
		"font-src 'self' data:; " +
		"connect-src 'self'; " +
		"object-src 'none'; " +
		"base-uri 'self'; " +
		"form-action 'self'; " +
		"frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Content-Security-Policy", csp)
		if isSecureRequest(r) {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		next.ServeHTTP(w, r)
	})
}

// csrfGuard rejects browser requests whose Origin/Referer/Sec-Fetch-Site proves
// they came from another site. Non-browser clients (no such headers) keep
// working for the API, as do same-origin form posts and fetch() calls.
func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if !sameOriginRequest(r) {
			http.Error(w, "cross-site request rejected", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func sameOriginRequest(r *http.Request) bool {
	if origin := r.Header.Get("Origin"); origin != "" {
		if origin == "null" {
			return false
		}
		u, err := url.Parse(origin)
		if err != nil || u.Host == "" {
			return false
		}
		return sameRequestHost(u.Host, r.Host)
	}
	if ref := r.Header.Get("Referer"); ref != "" {
		u, err := url.Parse(ref)
		if err != nil || u.Host == "" {
			return false
		}
		return sameRequestHost(u.Host, r.Host)
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}
	return true
}

// sameRequestHost compares hostnames while ignoring an explicit port, so a
// reverse proxy that rewrites Host to "backend:8115" does not break same-origin
// form posts from the public hostname.
func sameRequestHost(urlHost, requestHost string) bool {
	stripped := func(h string) string {
		h = strings.TrimSpace(h)
		if host, _, err := net.SplitHostPort(h); err == nil {
			h = host
		}
		return strings.Trim(h, "[]")
	}
	a, b := stripped(urlHost), stripped(requestHost)
	return a != "" && strings.EqualFold(a, b)
}

// authOrFeedToken protects /rss/search: a browser session, the loopback feed
// token used by the subscription runner, or an installation with authentication
// disabled are accepted. It returns 401 instead of redirecting so feed readers
// get a clear failure.
func (s *Server) authOrFeedToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if currentWebPassword() == "" {
			next(w, r)
			return
		}
		if c, err := r.Cookie("r2c_session"); err == nil && validSession(c.Value) {
			next(w, r)
			return
		}
		if tok := r.URL.Query().Get("feed_token"); tok != "" &&
			subtle.ConstantTimeCompare([]byte(tok), []byte(feedToken)) == 1 {
			next(w, r)
			return
		}
		http.Error(w, "authentication required", http.StatusUnauthorized)
	}
}

// slidingLimiter is a small per-key request limiter used by the public-facing
// RSS endpoint. It bounds the work an unauthenticated or stolen-session caller
// can trigger without adding a dependency.
type slidingLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string][]time.Time
}

func newSlidingLimiter(limit int, window time.Duration) *slidingLimiter {
	return &slidingLimiter{limit: limit, window: window, entries: make(map[string][]time.Time)}
}

func (l *slidingLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.window)
	times := l.entries[key]
	kept := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.entries[key] = kept
		return false
	}
	kept = append(kept, now)
	l.entries[key] = kept
	if len(l.entries) > 2048 {
		for k, v := range l.entries {
			if len(v) == 0 || v[len(v)-1].Before(cutoff) {
				delete(l.entries, k)
			}
		}
	}
	return true
}

var rssRequestLimiter = newSlidingLimiter(60, time.Minute)

// withFeedToken attaches the per-process loopback token to a local /rss/search
// URL. External feeds are returned unchanged.
func (s *Server) withFeedToken(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.Path != "/rss/search" {
		return raw
	}
	host := u.Hostname()
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		return raw
	}
	if u.Port() != strconv.Itoa(s.Port) {
		return raw
	}
	q := u.Query()
	q.Set("feed_token", feedToken)
	u.RawQuery = q.Encode()
	return u.String()
}

// redactedURLForLog hides credentials and query strings for log lines.
func redactedURLForLog(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

// migrateLegacyPasswordHash upgrades a plaintext persisted password to a hash
// and writes it back with restrictive permissions.
func migrateLegacyPasswordHash(plain string) string {
	if plain == "" || isPasswordHash(plain) {
		return plain
	}
	hash, err := hashPassword(plain)
	if err != nil {
		log.Printf("[auth] failed to hash legacy password: %v", err)
		return plain
	}
	// Persist through the same settings file shape the rest of the server uses.
	path := resolveDataFile("web-settings.json")
	data, err := os.ReadFile(path)
	if err == nil {
		var raw map[string]interface{}
		if json.Unmarshal(data, &raw) == nil {
			raw["web_password"] = hash
			if out, err := json.MarshalIndent(raw, "", "  "); err == nil {
				if err := atomicfile.WriteFile(path, out, 0o600); err != nil {
					log.Printf("[auth] failed to persist migrated password hash: %v", err)
				}
			}
		}
	}
	return hash
}
