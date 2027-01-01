package notify

import (
	"errors"
	"net/url"
)

// RedactError strips the request URL from transport errors. Webhook URLs carry
// their credential in the path or query (Slack, WeCom, etc.), so returning the
// *url.Error verbatim would leak it into logs and API responses.
func RedactError(err error) error {
	if err == nil {
		return nil
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		clean := *ue
		if u, perr := url.Parse(clean.URL); perr == nil {
			u.User = nil
			u.RawQuery = ""
			u.Fragment = ""
			clean.URL = u.String()
		} else {
			clean.URL = "***"
		}
		if clean.Err != nil {
			clean.Err = RedactError(clean.Err)
		}
		return &clean
	}
	return err
}
