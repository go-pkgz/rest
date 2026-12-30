package urlmask

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestString(t *testing.T) {
	tbl := []struct {
		name, in, want string
	}{
		{"no query", "https://example.com/a%20b", "https://example.com/a%20b"},
		{"nothing to hide", "/test?b=1&a=%2A&access_token=abc123", "/test?b=1&a=%2A&access_token=abc123"},
		{"password", "/test?password=abc123&a=1", "/test?a=1&password=********"},
		{"passwd", "/test?passwd=abc123&a=1", "/test?a=1&passwd=********"},
		{"secret", "/test?secret=abc123&a=1", "/test?a=1&secret=********"},
		{"credentials", "/test?credentials=abc123&a=1", "/test?a=1&credentials=********"},
		{"token", "/test?token=abc123&a=1", "/test?a=1&token=********"},
		{"other letter case", "/test?Token=abc123", "/test?Token=********"},
		{"every value of a repeated parameter", "/test?token=abc123&token=def456", "/test?token=********&token=********"},
		{"nothing to hide, broken escape", "/test?z=100%&a=1", "/test?z=100%&a=1"},
		{"nothing to hide, semicolon", "/test?z=1;a=2&b=3", "/test?z=1;a=2&b=3"},
		{"escaped name", "/test?to%6Ben=abc123", "/test?token=********"},
		{"broken escape in the hidden value", "/test?a=1&token=abc123%2", "/test?a=1"},
		{"broken escape in another value", "/test?z=%2&token=abc123", "/test?token=********"},
		{"semicolon in the hidden value", "/test?a=1&token=abc123;def456", "/test?a=1"},
		{"semicolon before the hidden name", "/test?a=1;token=abc123", "/test"},
		{"broken escape in the name", "/test?a=1&token%=abc123", "/test?a=1"},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, String(u))
			assert.Equal(t, tt.in, u.String(), "the url itself is not changed")
		})
	}
}

func TestDecoded(t *testing.T) {
	tbl := []struct {
		name, in, want string
	}{
		{"escapes decoded, value hidden", "/a%20b?token=abc123&q=x+y%0Az", "/a b?q=x y\nz&token=********"},
		{"broken escape", "/a%20b?q=100%", "/a b?q=100%"},
		{"broken escape in another value", "/test?a=b%2Ec+d&z=%2&e=%zz%2E", "/test?a=b.c d&z=%2&e=%zz."},
		{"escapes on both sides of a broken one", "/test?a=b%2Ec%%2ed%4", "/test?a=b.c%.d%4"},
		{"decoded once", "/a%2540b?q=c%252Ed&z=%", "/a%40b?q=c%2Ed&z=%"},
		{"value hidden, broken escape", "/test?token=abc123&q=x%2Ey&z=%", "/test?q=x.y&token=********"},
		{"plus in the path", "/users/alice+work%2Bx%3F?q=a+b%2Bc?d+e", "/users/alice+work+x??q=a b+c?d e"},
		{"no query", "/a+b%20c", "/a+b c"},
		{"empty query", "/a+b?", "/a+b?"},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			u, err := url.Parse(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, Decoded(u))
		})
	}
}

func TestText(t *testing.T) {
	tbl := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"no query", "https://example.com/a%20b#top", "https://example.com/a%20b#top"},
		{"nothing to hide", "https://example.com/?b=1&a=2#top", "https://example.com/?b=1&a=2#top"},
		{"in the query", "https://example.com/?token=abc123&a=1#top", "https://example.com/?a=1&token=********#top"},
		{"in the fragment", "https://example.com/?b=1&a=2#/page?token=abc123", "https://example.com/?b=1&a=2#/page?token=********"},
		{"in both", "https://example.com/?token=abc123#/page?secret=def456", "https://example.com/?token=********#/page?secret=********"},
		{"second question mark", "https://example.com/?a=1?&token=abc123", "https://example.com/?a=1%3F&token=********"},
		{"not a valid url", "https://exa mple.com:port/%zz?token=abc123", "https://exa mple.com:port/%zz?token=********"},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Text(tt.in))
		})
	}
}

func TestSanitizeQuery(t *testing.T) {
	tbl := []struct {
		in  string
		out string
	}{
		{"", ""},
		{"xyz=123", "xyz=123"},
		{"foo=bar&foo=buzz", "foo=bar&foo=buzz"},
		{"foo=%2&password=1234", "password=********"},
		{"xyz=123&seCret=asdfghjk", "seCret=********&xyz=123"},
		{"xyz=123&secret=asdfghjk&key=val", "key=val&secret=********&xyz=123"},
		{"xyz=123&secret=asdfghjk&key=val&password=1234", "key=val&password=********&secret=********&xyz=123"},
		{"xyz=тест&passwoRD=1234", "passwoRD=********&xyz=тест"},
		{"xyz=тест&password=1234&bar=buzz", "bar=buzz&password=********&xyz=тест"},
		{"xyz=тест&password=пароль&bar=buzz", "bar=buzz&password=********&xyz=тест"},
		{"xyz=тест&password=пароль&bar=buzz&q=?sss?ccc", "bar=buzz&password=********&q=?sss?ccc&xyz=тест"},
	}
	unesc := func(s string) string {
		s, _ = url.QueryUnescape(s)
		return s
	}
	for i, tt := range tbl {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.out, unesc(sanitizeQuery(tt.in)), "check #%d, %s", i, tt.in)
		})
	}
}
