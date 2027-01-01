package request

import (
	"errors"
	"net/url"
)

// sensitiveQueryKeys are removed from URLs before they reach logs or errors.
var sensitiveQueryKeys = []string{"feed_token", "token", "apikey", "key", "password", "passkey"}

// RedactURL hides userinfo and the values of credential-like query parameters
// while keeping the URL structure readable.
func RedactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[invalid-url]"
	}
	u.User = nil
	if u.RawQuery != "" {
		q := u.Query()
		changed := false
		for _, k := range sensitiveQueryKeys {
			if q.Has(k) {
				q.Set(k, "***")
				changed = true
			}
		}
		if changed {
			u.RawQuery = q.Encode()
		}
	}
	return u.String()
}

func sanitizeError(err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		clean := *ue
		clean.URL = RedactURL(clean.URL)
		if clean.Err != nil {
			clean.Err = sanitizeError(clean.Err)
		}
		return &clean
	}
	return err
}
