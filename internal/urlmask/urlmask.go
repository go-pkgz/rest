// Package urlmask prints request URLs for the log with the secret query values hidden. The logger package
// and rest share it, as logger can't import rest because rest imports it.
package urlmask

import (
	"net/url"
	"slices"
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

// sanitizeQuery hides query values for keysToHide. A query with nothing to hide stays as it is. Otherwise the params
// are sorted and escaped, and the ones that can't be parsed are dropped, as their values can't be hidden.
func sanitizeQuery(rawQuery string) string {
	if !hasHidden(rawQuery) {
		return rawQuery
	}

	query, _ := url.ParseQuery(rawQuery) // has the params it could parse even on an error
	for key, values := range query {
		if isHidden(key) {
			for i := range values {
				values[i] = mask
			}
		}
	}

	// Encode escapes the asterisks, a query can have them as they are
	return strings.ReplaceAll(query.Encode(), url.QueryEscape(mask), mask)
}

// hasHidden looks for keysToHide in the text of the query, as url.ParseQuery leaves out a param with a broken escape
// or a semicolon. A key that can't be unescaped counts as hidden, it could be any.
func hasHidden(rawQuery string) bool {
	for param := range strings.FieldsFuncSeq(rawQuery, func(r rune) bool { return r == '&' || r == ';' }) {
		rawKey, _, _ := strings.Cut(param, "=")
		if key, err := url.QueryUnescape(rawKey); err != nil || isHidden(key) {
			return true
		}
	}
	return false
}

func isHidden(key string) bool {
	return slices.ContainsFunc(keysToHide, func(k string) bool { return strings.EqualFold(k, key) })
}
