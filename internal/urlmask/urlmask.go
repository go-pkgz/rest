// Package urlmask prints request URLs for the log with the secret query values hidden. The logger package
// and rest share it, as logger can't import rest because rest imports it.
package urlmask

import (
	"net/url"
	"strings"
)

const mask = "********"

var keysToHide = []string{"password", "passwd", "secret", "credentials", "token"}

// String returns u as text with the query values of keysToHide replaced by asterisks. It doesn't change u.
func String(u *url.URL) string {
	masked := *u // shallow copy
	masked.RawQuery = sanitizeQuery(u.RawQuery)
	return masked.String()
}

// sanitizeQuery hides query values for keysToHide. May change order of query params.
// May escape unescaped query params, drops the ones that can't be parsed.
func sanitizeQuery(rawQuery string) string {
	// note that we skip non-nil error further
	query, err := url.ParseQuery(rawQuery)

	isHidden := func(key string) bool {
		for _, k := range keysToHide {
			if strings.EqualFold(k, key) {
				return true
			}
		}
		return false
	}

	present := false
	for key, values := range query {
		if isHidden(key) {
			present = true
			for i := range values {
				values[i] = mask
			}
		}
	}

	// short circuit
	if (err == nil) && !present {
		return rawQuery
	}

	// Encode escapes the asterisks, a query can have them as they are
	return strings.ReplaceAll(query.Encode(), url.QueryEscape(mask), mask)
}
