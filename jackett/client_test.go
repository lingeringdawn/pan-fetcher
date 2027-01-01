package jackett

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// TestCheckTorznabBody covers the discriminator that a status code alone cannot
// provide: Jackett reports a rejected API key as HTTP 200 with an <error>
// document, so the body is the only reliable signal.
func TestCheckTorznabBody(t *testing.T) {
	cases := []struct {
		name    string
		body    string
		wantErr bool
		errText string
	}{
		{
			name:    "caps document is healthy",
			body:    `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<caps><server title="Jackett" /><limits default="1000" max="1000" /></caps>`,
			wantErr: false,
		},
		{
			name:    "indexers document is healthy",
			body:    `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<indexers><indexer id="x"><title>X</title></indexer></indexers>`,
			wantErr: false,
		},
		{
			name:    "empty indexers list is healthy",
			body:    `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<indexers />`,
			wantErr: false,
		},
		{
			name:    "invalid api key is an error",
			body:    `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<error code="100" description="Invalid API Key" />`,
			wantErr: true,
			errText: "API Key",
		},
		{
			name:    "error without xml declaration",
			body:    `<error code="100" description="Invalid API Key" />`,
			wantErr: true,
			errText: "API Key",
		},
		{
			name:    "other error code is reported with its description",
			body:    `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<error code="201" description="Indexer is not configured" />`,
			wantErr: true,
			errText: "Indexer is not configured",
		},
		{
			name:    "error with no description still fails",
			body:    `<error code="999" />`,
			wantErr: true,
		},
		{
			name:    "leading whitespace is tolerated",
			body:    "\n\n   " + `<?xml version="1.0"?>` + "\n" + `  <error code="100" description="Invalid API Key" />`,
			wantErr: true,
			errText: "API Key",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := checkTorznabBody([]byte(tc.body))
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				if tc.errText != "" && !strings.Contains(err.Error(), tc.errText) {
					t.Errorf("error %q does not mention %q", err.Error(), tc.errText)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

// TestCheckTorznabBodyRFC7807 verifies the helper is not confused by a JSON body
// (Prowlarr can answer with JSON errors); it must simply not report a Torznab
// error for content it does not recognise.
func TestCheckTorznabBodyJSON(t *testing.T) {
	if err := checkTorznabBody([]byte(`{"error":"Invalid API key"}`)); err != nil {
		t.Errorf("JSON body should not be treated as a Torznab error document: %v", err)
	}
}


// TestNewTransportPoolsConnections pins the tuned Jackett transport: searches fan
// out to many indexers at once and the default two idle connections per host
// forced repeated TCP/TLS handshakes between searches.
func TestNewTransportPoolsConnections(t *testing.T) {
	tr := newTransport()
	if tr.MaxIdleConnsPerHost != 32 {
		t.Errorf("MaxIdleConnsPerHost = %d, want 32", tr.MaxIdleConnsPerHost)
	}
	if tr.MaxIdleConns != 100 {
		t.Errorf("MaxIdleConns = %d, want 100", tr.MaxIdleConns)
	}
	if tr.IdleConnTimeout != 90*time.Second {
		t.Errorf("IdleConnTimeout = %v, want 90s", tr.IdleConnTimeout)
	}
}

// TestSetProxyKeepsPooledTransport verifies clearing the proxy restores a tuned
// transport (it used to assign nil, falling back to http.DefaultTransport with
// its 2 idle connections per host) and that setting one still installs the proxy.
func TestSetProxyKeepsPooledTransport(t *testing.T) {
	old := client.Transport
	t.Cleanup(func() {
		client.Transport = old
		SetProxy("")
	})
	SetProxy("")
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("Transport after clearing proxy = %T, want *http.Transport", client.Transport)
	}
	if tr.MaxIdleConnsPerHost != 32 || tr.MaxIdleConns != 100 {
		t.Errorf("cleared-proxy transport lost pool tuning: idle/host=%d MaxIdleConns=%d", tr.MaxIdleConnsPerHost, tr.MaxIdleConns)
	}
	// The cleared state keeps the default transport's proxy behaviour
	// (http.ProxyFromEnvironment), exactly as a nil Transport did before.
	if tr.Proxy == nil {
		t.Error("cleared-proxy transport should keep ProxyFromEnvironment like http.DefaultTransport")
	}

	SetProxy("http://127.0.0.1:7890")
	tr, ok = client.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		t.Fatalf("Transport after setting proxy = %T, want *http.Transport with a proxy function", client.Transport)
	}
	if tr.MaxIdleConnsPerHost != 32 {
		t.Errorf("proxied transport lost the pool tuning: MaxIdleConnsPerHost=%d", tr.MaxIdleConnsPerHost)
	}
}
