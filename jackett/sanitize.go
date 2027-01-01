package jackett

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
)

// SanitizeError removes credentials from an error before it is logged, stored
// or returned to a client. Go's *url.Error embeds the full request URL, and a
// Jackett URL carries the API key in its query string, so a plain timeout used
// to leak the key into logs and API responses.
func SanitizeError(err error) error {
	return sanitizeError(err)
}

func sanitizeError(err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		clean := *ue
		clean.URL = redactURL(clean.URL)
		if clean.Err != nil {
			clean.Err = sanitizeError(clean.Err)
		}
		return &clean
	}
	// Errors from net/http sometimes carry the URL only in their text.
	msg := err.Error()
	if strings.Contains(msg, "apikey=") || strings.Contains(msg, "apikey%3D") ||
		strings.Contains(msg, "password=") {
		return errors.New(redactQueryText(msg))
	}
	// Unwrap wrapped chain.
	if inner := errors.Unwrap(err); inner != nil {
		sanitized := sanitizeError(inner)
		if sanitized != inner {
			return fmt.Errorf("%s: %w", stripErrorPrefix(msg, inner.Error()), sanitized)
		}
	}
	return err
}

func stripErrorPrefix(msg, inner string) string {
	if i := strings.LastIndex(msg, inner); i > 0 {
		return strings.TrimSuffix(msg[:i], ": ")
	}
	return msg
}

// redactURL keeps scheme/host/path for debugging but drops userinfo, query and
// fragment, which is where credentials live.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[redacted]"
	}
	u.User = nil
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

func redactQueryText(msg string) string {
	// Redact anything that looks like a URL and query credential assignments.
	for _, key := range []string{"apikey", "password", "passkey", "token"} {
		lower := strings.ToLower(msg)
		idx := 0
		for {
			p := strings.Index(lower[idx:], key+"=")
			if p < 0 {
				break
			}
			start := idx + p + len(key) + 1
			end := start
			for end < len(msg) && msg[end] != '&' && msg[end] != ' ' && msg[end] != '"' && msg[end] != '\'' && msg[end] != ')' {
				end++
			}
			msg = msg[:start] + "***" + msg[end:]
			lower = strings.ToLower(msg)
			idx = start
		}
	}
	return msg
}

// readLimited reads at most limit bytes and fails when the upstream tries to
// send more, instead of buffering an unbounded response into memory.
func readLimited(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response body exceeds %d bytes", limit)
	}
	return data, nil
}

// readLimitedBestEffort is readLimited for error-message snippets. It never
// fails: a truncated snippet is preferable to masking the real error.
func readLimitedBestEffort(r io.Reader, limit int64) string {
	data, _ := io.ReadAll(io.LimitReader(r, limit))
	return strings.TrimSpace(string(data))
}

const (
	maxIndexerListBytes = 8 << 20
	maxSearchBytes      = 16 << 20
	maxConfigBytes      = 2 << 20
	maxErrorSnippet     = 1024
)
