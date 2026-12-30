package logger

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoggerMinimal(t *testing.T) {

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO] REST"), Log(lb))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/blah", "", bytes.NewBufferString("1234567890 abcdefg"))
	require.Nil(t, err)
	defer resp.Body.Close() // nolint
	assert.Equal(t, 200, resp.StatusCode)
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))

	s := lb.buf.String()
	t.Log(s)
	prefix := "[INFO] REST POST - /blah - 127.0.0.1 - 127.0.0.1 - 200 (9) - "
	assert.True(t, strings.HasPrefix(s, prefix), s)
	_, err = time.ParseDuration(s[len(prefix):])
	assert.NoError(t, err)

}

func TestLoggerMethodIsNotALevel(t *testing.T) {
	line := func(method string, opts ...Option) string {
		lb := &mockLgr{}
		h := New(append([]Option{Log(lb)}, opts...)...).Handler(http.NotFoundHandler())
		r := httptest.NewRequest(http.MethodGet, "/x", http.NoBody)
		r.Method = method // httptest.NewRequest panics on some of these
		h.ServeHTTP(httptest.NewRecorder(), r)
		return lb.buf.String()
	}
	for _, method := range []string{"TRACE", "DEBUG", "INFO", "WARN", "ERROR", "PANIC", "FATAL", "[FATAL]", "FATAL: x"} {
		assert.True(t, strings.HasPrefix(line(method), `"`+method+`" - /x - `), line(method))
		assert.True(t, strings.HasPrefix(line(method, Prefix("[INFO]")), "[INFO] "+method+" - /x - "))
	}
	assert.True(t, strings.HasPrefix(line(http.MethodGet), "GET - /x - "))
}

func TestLoggerMinimalLocalhost(t *testing.T) {

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO] REST"), Log(lb))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	port := strings.Split(ts.URL, ":")[2]
	resp, err := http.Post("http://localhost:"+port+"/blah", "", bytes.NewBufferString("1234567890 abcdefg"))
	require.Nil(t, err)
	defer resp.Body.Close() // nolint
	assert.Equal(t, 200, resp.StatusCode)
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))

	s := lb.buf.String()
	t.Log(s)
	prefix := "[INFO] REST POST - /blah - localhost - 127.0.0.1 - 200 (9) - "
	assert.True(t, strings.HasPrefix(s, prefix), s)
	_, err = time.ParseDuration(s[len(prefix):])
	assert.NoError(t, err)
}

func TestLogger(t *testing.T) {

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO] REST"), WithBody,
		Log(lb),
		IPfn(func(ip string) string {
			return ip + "!masked"
		}),
		UserFn(func(*http.Request) (string, error) {
			return "user", nil
		}),
		SubjFn(func(*http.Request) (string, error) {
			return "subj", nil
		}),
	)

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/blah?password=secret&key=val&var=123", "", bytes.NewBufferString("1234567890 abcdefg"))
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	defer resp.Body.Close() // nolint
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))

	s := lb.buf.String()
	t.Log(s)
	assert.True(t, strings.Contains(s, "[INFO] REST POST - /blah?key=val&password=********&var=123 - 127.0.0.1 - 127.0.0.1!masked - 200 (9) -"), s)
	assert.True(t, strings.HasSuffix(s, "- user - subj - 1234567890 abcdefg"))
}

func TestLoggerIP(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Log(lb), Prefix("[INFO] REST"), IPfn(func(ip string) string { return ip + "!masked" }))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	clint := http.Client{}

	req, err := http.NewRequest("GET", ts.URL+"/blah", http.NoBody)
	require.NoError(t, err)
	resp, err := clint.Do(req)
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	s := lb.buf.String()
	t.Log(s)
	assert.True(t, strings.Contains(s, "- 127.0.0.1!masked -"))

	lb.buf.Reset()
	req, err = http.NewRequest("GET", ts.URL+"/blah", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp, err = clint.Do(req)
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	s = lb.buf.String()
	t.Log(s)
	assert.True(t, strings.Contains(s, "- 1.2.3.4!masked -"))
}

func TestLoggerIPAnon(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Log(lb), Prefix("[INFO] REST"), IPfn(AnonymizeIP))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	clint := http.Client{}

	req, err := http.NewRequest("GET", ts.URL+"/blah", http.NoBody)
	require.NoError(t, err)
	resp, err := clint.Do(req)
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	s := lb.buf.String()
	t.Log(s)
	assert.True(t, strings.Contains(s, "- 127.0.0.0 -"), s)

	lb.buf.Reset()
	req, err = http.NewRequest("GET", ts.URL+"/blah", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	resp, err = clint.Do(req)
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	s = lb.buf.String()
	t.Log(s)
	assert.True(t, strings.Contains(s, "- 1.2.3.0 -"), s)
}

func TestLoggerTraceID(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO] REST"), WithBody,
		Log(lb),
		IPfn(func(ip string) string {
			return ip + "!masked"
		}),
		UserFn(func(*http.Request) (string, error) {
			return "user", nil
		}),
		SubjFn(func(*http.Request) (string, error) {
			return "subj", nil
		}),
	)

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	clint := http.Client{}
	req, err := http.NewRequest("GET", ts.URL+"/blah", http.NoBody)
	require.NoError(t, err)
	req.Header.Set("X-Request-ID", "0000-reqid")
	resp, err := clint.Do(req)
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)

	s := lb.buf.String()
	t.Log(s)
	assert.True(t, strings.HasSuffix(s, "- user - subj - 0000-reqid"))

	req, err = http.NewRequest("POST", ts.URL+"/blah", bytes.NewBufferString("1234567890 abcdefg"))
	require.NoError(t, err)
	req.Header.Set("X-Request-ID", "11111-reqid")
	resp, err = clint.Do(req)
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	s = lb.buf.String()
	t.Log(s)
	assert.True(t, strings.HasSuffix(s, "- user - subj - 11111-reqid - 1234567890 abcdefg"))
}

func TestLoggerMaxBodySize(t *testing.T) {

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, "1234567890 abcdefg", string(body))
		_, err = w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO] REST"), WithBody, Log(lb), MaxBodySize(10))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/blah", "", bytes.NewBufferString("1234567890 abcdefg"))
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))

	s := lb.buf.String()
	t.Log(s)
	assert.True(t, strings.Contains(s, "[INFO] REST POST - /blah - 127.0.0.1 - 127.0.0.1 - 200 (9) -"), s)
	assert.True(t, strings.Contains(s, "1234567890..."), s)
}

func TestLoggerDefault(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	ts := httptest.NewServer(Logger(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/blah")
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))
}

type mockLgr struct {
	buf bytes.Buffer
}

func (m *mockLgr) Logf(format string, args ...any) {
	_, _ = m.buf.WriteString(fmt.Sprintf(format, args...))
}

func TestGetBody(t *testing.T) {
	req, err := http.NewRequest("GET", "http://example.com/request", strings.NewReader("body"))
	require.Nil(t, err)

	l := New()
	body := l.getBody(req)
	assert.Equal(t, "", body)

	l = New(WithBody)
	body = l.getBody(req)
	assert.Equal(t, "body", body)

	// nil transform reproduces the default path, including the truncation marker
	reqTrunc, err := http.NewRequest("POST", "http://example.com/", strings.NewReader("0123456789abc"))
	require.NoError(t, err)
	l = New(WithBody, MaxBodySize(5), BodyFn(nil))
	assert.Equal(t, "01234...", l.getBody(reqTrunc))

	// a lone carriage return in the raw body is collapsed to a space (single-line guarantee)
	reqCR, err := http.NewRequest("POST", "http://example.com/", strings.NewReader("a\rb"))
	require.NoError(t, err)
	l = New(WithBody)
	assert.Equal(t, "a b", l.getBody(reqCR))
}

func TestGetBodyBodyFn(t *testing.T) {
	// arbitrary (non-json) transform: upper-cases a whole body, or wraps a
	// truncated one with its flag - exercises both the transform and the flag
	fn := func(body string, truncated bool) string {
		if truncated {
			return "<truncated:" + body + ">"
		}
		return strings.ToUpper(body)
	}

	tests := []struct {
		name        string
		body        string
		maxBodySize int
		want        string
	}{
		{"transforms body", "hello world", 1024, "HELLO WORLD"},
		{"plain text, not json", "just text, no braces", 1024, "JUST TEXT, NO BRACES"},
		{"empty body", "", 1024, ""},
		{"collapses transform newlines", "a\nb", 1024, "A B"},
		{"collapses lone carriage return", "a\rb", 1024, "A B"},
		{"collapses unicode line separator", "a\u2028b", 1024, "A B"},
		{"truncated flag set", "0123456789abc", 5, "<truncated:01234>"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest("POST", "http://example.com/", strings.NewReader(tt.body))
			require.NoError(t, err)
			l := New(WithBody, MaxBodySize(tt.maxBodySize), BodyFn(fn))
			assert.Equal(t, tt.want, l.getBody(req))
		})
	}
}

func TestGetBodyBodyFnNoWithBody(t *testing.T) {
	called := false
	fn := func(string, bool) string {
		called = true
		return "should not appear"
	}
	req, err := http.NewRequest("POST", "http://example.com/", strings.NewReader("hello"))
	require.NoError(t, err)

	l := New(BodyFn(fn)) // no WithBody, body logging disabled
	assert.Equal(t, "", l.getBody(req))
	assert.False(t, called, "bodyFn must not run when body logging is disabled")
}

func TestGetBodyBodyFnSkipsEmpty(t *testing.T) {
	called := false
	fn := func(string, bool) string {
		called = true
		return "should not appear" // non-empty even for empty input
	}
	req, err := http.NewRequest("GET", "http://example.com/", http.NoBody)
	require.NoError(t, err)

	l := New(WithBody, BodyFn(fn))
	assert.Equal(t, "", l.getBody(req))
	assert.False(t, called, "bodyFn must not run on an empty body")
}

func TestLoggerBodyFn(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		// downstream handler still receives the original, unmasked body
		assert.Equal(t, `{"user":"alice","password":"secret"}`, string(body))
		_, err = w.Write([]byte("ok"))
		require.NoError(t, err)
	})

	// plain-string masker, deliberately not json-aware, to show the transform
	// need not parse the body
	masker := func(body string, truncated bool) string {
		if truncated {
			return "[body too large]"
		}
		return strings.ReplaceAll(body, "secret", "****")
	}

	lb := &mockLgr{}
	l := New(Prefix("[INFO] REST"), WithBody, Log(lb), BodyFn(masker))
	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/login", "application/json",
		bytes.NewBufferString(`{"user":"alice","password":"secret"}`))
	require.NoError(t, err)
	defer resp.Body.Close() // nolint
	assert.Equal(t, 200, resp.StatusCode)

	s := lb.buf.String()
	t.Log(s)
	assert.Contains(t, s, `{"user":"alice","password":"****"}`)
	assert.NotContains(t, s, "secret")
}

func TestLoggerBodyWithPercent(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("ok"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO] REST"), WithBody, Log(lb))
	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	// a body with a percent verb must be logged verbatim, not treated as a format directive
	resp, err := http.Post(ts.URL+"/blah", "", bytes.NewBufferString("a%sb 100%done"))
	require.NoError(t, err)
	defer resp.Body.Close() // nolint
	assert.Equal(t, 200, resp.StatusCode)

	s := lb.buf.String()
	t.Log(s)
	assert.Contains(t, s, "a%sb 100%done")
	assert.NotContains(t, s, "MISSING")
}

func TestLoggerDecodedURL(t *testing.T) {
	tbl := []struct {
		name, in, want string
	}{
		{"masked value and line break", "/test?token=abc123&a=x%0Ay", "/test?a=x y&token=********"},
		{"broken escape stays, the others are decoded", "/test?z=100%&a=b%20c", "/test?z=100%&a=b c"},
		{"plus is a space only in the query", "/users/alice+work?q=a+b", "/users/alice+work?q=a b"},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			lb := &mockLgr{}
			h := New(Log(lb)).Handler(http.NotFoundHandler())
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, tt.in, http.NoBody))
			assert.Contains(t, lb.buf.String(), "GET - "+tt.want+" - ")
		})
	}
}

func TestLoggerURLCantForgeLogLine(t *testing.T) {
	tests := []struct {
		name string
		esc  string // escaped line-break char in the query
	}{
		{"line feed", "%0A"},
		{"carriage return", "%0D"},
		{"vertical tab", "%0B"},
		{"form feed", "%0C"},
		{"next line", "%C2%85"},
		{"line separator", "%E2%80%A8"},
		{"paragraph separator", "%E2%80%A9"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lb := &mockLgr{}
			l := New(Prefix("[INFO] REST"), Log(lb))
			req := httptest.NewRequest("GET", "/x?q="+tt.esc+"[ERROR]%20forged", http.NoBody)
			l.Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(httptest.NewRecorder(), req)

			s := lb.buf.String()
			t.Log(s)
			assert.Equal(t, 1, strings.Count(s, "[INFO] REST"), "single log record, no forged one")
			assert.Contains(t, s, "/x?q= [ERROR] forged", "collapsed inline, not dropped")
		})
	}
}

func TestPeek(t *testing.T) {
	cases := []struct {
		body    string
		n       int64
		excerpt string
		hasMore bool
	}{
		{"", -1, "", false},
		{"", 0, "", false},
		{"", 1024, "", false},
		{"123456", -1, "", true},
		{"123456", 0, "", true},
		{"123456", 4, "1234", true},
		{"123456", 5, "12345", true},
		{"123456", 6, "123456", false},
		{"123456", 7, "123456", false},
		{"123456", math.MaxInt64, "123456", false},
	}

	for _, c := range cases {
		r, excerpt, hasMore, err := peek(strings.NewReader(c.body), c.n)
		if !assert.NoError(t, err) {
			continue
		}
		body, err := io.ReadAll(r)
		if !assert.NoError(t, err) {
			continue
		}
		assert.Equal(t, c.body, string(body))
		assert.Equal(t, c.excerpt, excerpt)
		assert.Equal(t, c.hasMore, hasMore)
	}

	_, _, _, err := peek(errReader{}, 1024)
	assert.Error(t, err)
}

func TestLoggerBodyReadError(t *testing.T) {
	errRead := errors.New("read failed")
	tbl := []struct {
		name    string
		maxBody int
		body    func(w http.ResponseWriter, r *http.Request) io.ReadCloser
		wantErr func(t *testing.T, err error)
	}{
		{"prefix and error from one read", 1024, func(_ http.ResponseWriter, _ *http.Request) io.ReadCloser {
			return io.NopCloser(&prefixErrReader{data: "12345", err: errRead})
		}, func(t *testing.T, err error) { assert.ErrorIs(t, err, errRead) }},
		{"error with the byte past the logged size", 4, func(_ http.ResponseWriter, _ *http.Request) io.ReadCloser {
			return io.NopCloser(&prefixErrReader{data: "12345", err: errRead})
		}, func(t *testing.T, err error) { assert.ErrorIs(t, err, errRead) }},
		{"body over the size limit", 1024, func(w http.ResponseWriter, r *http.Request) io.ReadCloser {
			return http.MaxBytesReader(w, r.Body, 5)
		}, func(t *testing.T, err error) {
			var maxErr *http.MaxBytesError
			assert.ErrorAs(t, err, &maxErr)
		}},
	}

	for _, tt := range tbl {
		for _, withBody := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, body logged %v", tt.name, withBody), func(t *testing.T) {
				var got string
				var gotErr error
				handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
					b, err := io.ReadAll(r.Body)
					got, gotErr = string(b), err
				})
				opts := []Option{Log(&mockLgr{}), MaxBodySize(tt.maxBody)}
				if withBody {
					opts = append(opts, WithBody)
				}
				logged := New(opts...).Handler(handler)
				wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					r.Body = tt.body(w, r)
					logged.ServeHTTP(w, r)
				})

				req := httptest.NewRequest("POST", "/blah", strings.NewReader("1234567890"))
				wrapped.ServeHTTP(httptest.NewRecorder(), req)
				assert.Equal(t, "12345", got)
				tt.wantErr(t, gotErr)
			})
		}
	}
}

func TestLoggerKeepsBodyCloser(t *testing.T) {
	body := &closeRecorder{Reader: strings.NewReader("body")}
	handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.NoError(t, r.Body.Close())
	})
	req := httptest.NewRequest("POST", "/blah", http.NoBody)
	req.Body = body
	New(Log(&mockLgr{}), WithBody).Handler(handler).ServeHTTP(httptest.NewRecorder(), req)
	assert.True(t, body.closed)
}

// prefixErrReader returns its data and err from the first read, then io.EOF
type prefixErrReader struct {
	data string
	err  error
	done bool
}

func (r *prefixErrReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	return copy(p, r.data), r.err
}

// closeRecorder records whether it was closed
type closeRecorder struct {
	io.Reader
	closed bool
}

func (c *closeRecorder) Close() error {
	c.closed = true
	return nil
}

type errReader struct{}

func (errReader) Read(_ []byte) (n int, err error) {
	return 0, errors.New("test error")
}

func TestLoggerApacheCombined(t *testing.T) {

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Log(lb), ApacheCombined,
		IPfn(func(ip string) string {
			return ip + "!masked"
		}),
		UserFn(func(*http.Request) (string, error) {
			return "user", nil
		}),
	)

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Post(ts.URL+"/blah?password=secret&key=val&var=123", "", bytes.NewBufferString("1234567890 abcdefg"))
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))

	s := lb.buf.String()
	t.Log(s)
	assert.True(t, strings.HasPrefix(s, "127.0.0.1!masked - user ["))
	assert.True(t, strings.HasSuffix(s, ` "POST /blah?key=val&password=********&var=123 HTTP/1.1" 200 9 "" "Go-http-client/1.1"`), s)
}

func TestLoggerApacheCombinedReferer(t *testing.T) {
	tbl := []struct {
		name, referer, logged string
	}{
		{"no referer", "", ""},
		{"nothing to hide", "https://example.com/a%20b?q=%2A&b=1&a=2#top", "https://example.com/a%20b?q=%2A&b=1&a=2#top"},
		{"nothing to hide, broken escape", "https://example.com/?z=100%&a=1", "https://example.com/?z=100%&a=1"},
		{"secret value", "https://example.com/reset?token=abc123&a=1", "https://example.com/reset?a=1&token=********"},
		{"secret value before a fragment", "https://example.com/reset?token=abc123#top", "https://example.com/reset?token=********#top"},
		{"secret value in the fragment", "https://example.com/#/reset?token=abc123", "https://example.com/#/reset?token=********"},
		{"secret value in the fragment after a query", "https://example.com/?b=1&a=2#/reset?token=abc123",
			"https://example.com/?b=1&a=2#/reset?token=********"},
		{"not a url", "://%zz?token=abc123", "://%zz?token=********"},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			lb := &mockLgr{}
			handler := New(Log(lb), ApacheCombined).Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			req := httptest.NewRequest("GET", "/style.css", http.NoBody)
			req.Header.Set("Referer", tt.referer)
			req.Header.Set("User-Agent", "agent")
			handler.ServeHTTP(httptest.NewRecorder(), req)
			assert.True(t, strings.HasSuffix(lb.buf.String(), ` "GET /style.css HTTP/1.1" 200 0 "`+tt.logged+`" "agent"`), lb.buf.String())
			assert.Equal(t, tt.referer, req.Header.Get("Referer"), "the header itself is not changed")
		})
	}
}

func TestLoggerApacheCombinedQuotes(t *testing.T) {
	tbl := []struct {
		name, method, url, referer, agent, want string
	}{
		{"quote in the url", "GET", "/search?q=12%22", "", "agent", `"GET /search?q=12\" HTTP/1.1" 200 0 "" "agent"`},
		{"quote and broken escape in the url", "GET", "/search?q=12%22&discount=10%", "", "agent",
			`"GET /search?q=12\"&discount=10% HTTP/1.1" 200 0 "" "agent"`},
		{"backslash before a quote in the url", "GET", "/a%5C%22", "", "agent", `"GET /a\\\" HTTP/1.1" 200 0 "" "agent"`},
		{"method", `G"\T`, "/a", "", "agent", `"G\"\\T /a HTTP/1.1" 200 0 "" "agent"`},
		{"referer and agent", "GET", "/a", `https://example.com/"\`, `a"b\`,
			`"GET /a HTTP/1.1" 200 0 "https://example.com/\"\\" "a\"b\\"`},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			lb := &mockLgr{}
			handler := New(Log(lb), ApacheCombined).Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			req := httptest.NewRequest("GET", tt.url, http.NoBody)
			req.Method = tt.method
			req.Header.Set("Referer", tt.referer)
			req.Header.Set("User-Agent", tt.agent)
			handler.ServeHTTP(httptest.NewRecorder(), req)
			assert.True(t, strings.HasSuffix(lb.buf.String(), "] "+tt.want), lb.buf.String())
		})
	}
}

func TestAnonymizeIP(t *testing.T) {
	tbl := []struct {
		inp, out string
	}{
		{"12.34.56.78", "12.34.56.0"},
		{"", ""},
		{"", ""},
		{"12.34.56", "12.34.56"},
		{"unknown ip", "unknown ip"},
		{"::ffff:12.34.56.78", "::ffff:12.34.56.0"},
		{"2001:4860:4860::8888", "2001:4860:4860::"},
		{"2001:db8:abcd:12:3456:789a:bcde:f012", "2001:db8:abcd::"},
		{"::1", "::"},
		{"::ffff:808:404", "::ffff:8.8.4.0"},
		{"2001:DB8:ABCD:12::1", "2001:db8:abcd::"},
		{"::1.2.3.4", "::"},
		{"fe80::1%eth0", "fe80::"},
		{"[2001:db8:abcd:12::1]", "2001:db8:abcd::"},
		{"[2001:db8:abcd:12::1]:443", "2001:db8:abcd::"},
		{"12.34.56.78:80", "12.34.56.0"},
		{"012.034.056.078", "012.034.056.0"},
	}

	for i, tt := range tbl {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			assert.Equal(t, tt.out, AnonymizeIP(tt.inp))
		})
	}
}

func TestLogger_WriteHeader(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, err := w.Write([]byte("created"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO]"), Log(lb))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/test")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusCreated, resp.StatusCode)

	s := lb.buf.String()
	assert.Contains(t, s, "201")
}

func TestLogger_StatusClientGets(t *testing.T) {
	type rw = http.ResponseWriter
	tbl := []struct {
		name string
		fn   func(w rw)
		want int
	}{
		{"no status", func(rw) {}, http.StatusOK},
		{"second status", func(w rw) { w.WriteHeader(http.StatusCreated); w.WriteHeader(http.StatusTeapot) }, http.StatusCreated},
		{"after a write", func(w rw) { _, _ = w.Write([]byte("ok")); w.WriteHeader(http.StatusTeapot) }, http.StatusOK},
		{"after Flush", func(w rw) { w.(http.Flusher).Flush(); w.WriteHeader(http.StatusTeapot) }, http.StatusOK},
		{"after FlushError", func(w rw) { _ = http.NewResponseController(w).Flush(); w.WriteHeader(http.StatusTeapot) }, http.StatusOK},
		{"after early hints", func(w rw) { w.WriteHeader(http.StatusEarlyHints); w.WriteHeader(http.StatusTeapot) }, http.StatusTeapot},
		{"early hints only", func(w rw) { w.WriteHeader(http.StatusEarlyHints) }, http.StatusOK},
		{"after an invalid status", func(w rw) {
			assert.Panics(t, func() { w.WriteHeader(0) })
			w.WriteHeader(http.StatusInternalServerError)
		}, http.StatusInternalServerError},
	}
	wrappers := []struct { // the logger has a writer of its own for each
		name string
		wrap func(w rw) rw
	}{
		{"flusher and hijacker", func(w rw) rw { return w }},
		{"flusher", func(w rw) rw { return flushOnlyWriter{plainWriter{w}} }},
		{"unwrap", func(w rw) rw { return unwrapOnlyWriter{plainWriter{w}} }},
	}
	for _, tt := range tbl {
		for _, wr := range wrappers {
			if tt.name == "after Flush" && wr.name == "unwrap" {
				continue // no Flush to call
			}
			t.Run(tt.name+", "+wr.name, func(t *testing.T) {
				lb := &mockLgr{}
				h := New(Log(lb)).Handler(http.HandlerFunc(func(w rw, _ *http.Request) { tt.fn(w) }))
				ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w rw, r *http.Request) {
					h.ServeHTTP(wr.wrap(w), r)
				}))
				ts.Config.ErrorLog = log.New(io.Discard, "", 0) // the server reports every superfluous WriteHeader
				ts.Start()
				resp, err := http.Get(ts.URL)
				require.NoError(t, err)
				require.NoError(t, resp.Body.Close())
				ts.Close() // waits for the log line
				assert.Equal(t, tt.want, resp.StatusCode)
				assert.Contains(t, lb.buf.String(), fmt.Sprintf(" - %d (", tt.want))
			})
		}
	}
}

func TestLogger_Flush(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("streaming"))
		require.NoError(t, err)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		_, err = w.Write([]byte(" data"))
		require.NoError(t, err)
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO]"), Log(lb))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/test")
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusOK, resp.StatusCode)

	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "streaming data", string(body))
}

func TestLogger_Hijack(t *testing.T) {
	// hijack requires a real TCP connection, not httptest.ResponseRecorder
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hj, ok := w.(http.Hijacker)
		if !ok {
			http.Error(w, "hijack not supported", http.StatusInternalServerError)
			return
		}
		conn, _, err := hj.Hijack()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		defer conn.Close()
		_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\n\r\nhijacked"))
	})

	lb := &mockLgr{}
	l := New(Prefix("[INFO]"), Log(lb))

	ts := httptest.NewServer(l.Handler(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/test")
	require.NoError(t, err)
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Equal(t, "hijacked", string(body))
}

func TestLogger_WriterCapabilities(t *testing.T) {
	type caps struct{ flusher, hijacker bool }
	capsOf := func(w http.ResponseWriter) caps {
		_, f := w.(http.Flusher)
		_, h := w.(http.Hijacker)
		return caps{flusher: f, hijacker: h}
	}

	tbl := []struct {
		name string
		w    http.ResponseWriter
		want caps
	}{
		{name: "neither", w: plainWriter{httptest.NewRecorder()}, want: caps{}},
		{name: "flusher only", w: httptest.NewRecorder(), want: caps{flusher: true}},
		{name: "hijacker only", w: hijackOnlyWriter{plainWriter{httptest.NewRecorder()}}, want: caps{hijacker: true}},
		{name: "flusher and hijacker", w: flushHijackRecorder{httptest.NewRecorder()}, want: caps{flusher: true, hijacker: true}},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			var got caps
			h := New(Log(&mockLgr{})).Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				got = capsOf(w)
			}))
			h.ServeHTTP(tt.w, httptest.NewRequest("GET", "/", http.NoBody))
			assert.Equal(t, tt.want, got, "the logger's writer must offer what the writer beneath offers, no more")
		})
	}
}

func TestLogger_WriterPassesCallsThrough(t *testing.T) {
	t.Run("flusher only", func(t *testing.T) {
		rr := httptest.NewRecorder()
		var rcErr error
		var flushedByController bool
		New(Log(&mockLgr{})).Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			rcErr = http.NewResponseController(w).Flush()
			flushedByController = rr.Flushed
			w.(http.Flusher).Flush()
		})).ServeHTTP(rr, httptest.NewRequest("GET", "/", http.NoBody))
		require.NoError(t, rcErr)
		assert.True(t, flushedByController, "ResponseController.Flush must reach the writer beneath")
		assert.True(t, rr.Flushed)
	})
	t.Run("hijacker only", func(t *testing.T) {
		var hjErr error
		New(Log(&mockLgr{})).Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _, hjErr = w.(http.Hijacker).Hijack()
		})).ServeHTTP(hijackOnlyWriter{plainWriter{httptest.NewRecorder()}}, httptest.NewRequest("GET", "/", http.NoBody))
		assert.EqualError(t, hjErr, "not used", "Hijack must reach the writer beneath")
	})
	t.Run("flusher and hijacker", func(t *testing.T) {
		rr := httptest.NewRecorder()
		var rcErr, hjErr error
		var flushedDirectly, flushedByController bool
		New(Log(&mockLgr{})).Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
				flushedDirectly = rr.Flushed
			}
			rr.Flushed = false
			rcErr = http.NewResponseController(w).Flush()
			flushedByController = rr.Flushed
			if hj, ok := w.(http.Hijacker); ok {
				_, _, hjErr = hj.Hijack()
			}
		})).ServeHTTP(flushHijackRecorder{rr}, httptest.NewRequest("GET", "/", http.NoBody))
		assert.True(t, flushedDirectly, "Flush must reach the writer beneath")
		require.NoError(t, rcErr)
		assert.True(t, flushedByController, "ResponseController.Flush must reach the writer beneath")
		assert.EqualError(t, hjErr, "not used", "Hijack must reach the writer beneath")
	})
}

func TestLogger_ResponseController(t *testing.T) {
	errCh := make(chan error, 1)
	l := New(Log(&mockLgr{}))
	ts := httptest.NewServer(l.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		errCh <- http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
	})))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/test")
	require.NoError(t, err)
	defer resp.Body.Close()
	require.NoError(t, <-errCh, "ResponseController must reach the server's writer through Unwrap")
}

func TestLogger_ResponseControllerFlushError(t *testing.T) {
	type result struct{ deadlineErr, flushErr error }
	resCh := make(chan result, 1)
	l := New(Log(&mockLgr{}))
	ts := httptest.NewServer(l.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		rc := http.NewResponseController(w)
		var res result
		if res.deadlineErr = rc.SetWriteDeadline(time.Now().Add(-time.Second)); res.deadlineErr == nil {
			_, _ = w.Write([]byte("data"))
			res.flushErr = rc.Flush()
		}
		resCh <- res
	})))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/test")
	if err == nil {
		resp.Body.Close()
	}
	res := <-resCh
	require.NoError(t, res.deadlineErr, "SetWriteDeadline must reach the server's writer")
	assert.Error(t, res.flushErr, "a failed flush must reach the handler through ResponseController")
}

func TestLogger_TraceIDOnOneLine(t *testing.T) {
	lb := &mockLgr{}
	h := New(Log(lb)).Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Request-ID", "id\nforged record\r\u2028end")
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", http.NoBody))
	s := strings.TrimSuffix(lb.buf.String(), "\n")
	assert.NotContains(t, s, "\n")
	assert.NotContains(t, s, "\r")
	assert.NotContains(t, s, "\u2028")
	assert.True(t, strings.HasSuffix(s, " - id forged record  end"), s)
}

func TestLogger_ClientTextOnOneLine(t *testing.T) {
	const raw, clean = "x\u2028y\u2029z\u0085end", "x y z end"
	user := UserFn(func(*http.Request) (string, error) { return "user-" + raw, nil })
	subj := SubjFn(func(*http.Request) (string, error) { return "subj-" + raw, nil })

	tests := []struct {
		name string
		opts []Option
		want []string
	}{
		{"default", []Option{user, subj}, []string{
			`"method-` + clean + `" - / - host-` + clean + " - ", " - user-" + clean + " - subj-" + clean}},
		{"prefix", []Option{user, subj, Prefix("REST")}, []string{
			"REST method-" + clean + " - / - host-" + clean + " - ", " - user-" + clean + " - subj-" + clean}},
		{"apache", []Option{user, ApacheCombined}, []string{
			" - user-" + clean + " [", `"method-` + clean + " / ", `"referer-` + clean + `" "agent-` + clean + `"`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lb := &mockLgr{}
			r := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			r.Method, r.Host = "method-"+raw, "host-"+raw
			r.Header.Set("Referer", "referer-"+raw)
			r.Header.Set("User-Agent", "agent-"+raw)
			New(append(tt.opts, Log(lb))...).Handler(http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), r)

			s := lb.buf.String()
			assert.False(t, strings.ContainsAny(s, "\u2028\u2029\u0085"), "%q", s)
			for _, want := range tt.want {
				assert.Contains(t, s, want)
			}
		})
	}
}

// plainWriter hides every optional interface of the writer it wraps
type plainWriter struct{ w http.ResponseWriter }

func (p plainWriter) Header() http.Header         { return p.w.Header() }
func (p plainWriter) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p plainWriter) WriteHeader(code int)        { p.w.WriteHeader(code) }

type flushOnlyWriter struct{ plainWriter }

func (f flushOnlyWriter) Flush() { f.w.(http.Flusher).Flush() }

type unwrapOnlyWriter struct{ plainWriter }

func (u unwrapOnlyWriter) Unwrap() http.ResponseWriter { return u.w }

type hijackOnlyWriter struct{ plainWriter }

func (hijackOnlyWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, errors.New("not used")
}

// flushHijackRecorder is a recorder that is also a Hijacker, as the server's writer for an HTTP/1 request is
type flushHijackRecorder struct{ *httptest.ResponseRecorder }

func (flushHijackRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, errors.New("not used")
}

func TestLoggerHost(t *testing.T) {
	for host, logged := range map[string]string{
		"example.com":        "example.com",
		"example.com:8080":   "example.com",
		"127.0.0.1:8080":     "127.0.0.1",
		"[::1]:8080":         "::1",
		"[2001:db8::1]":      "2001:db8::1",
		"[2001:db8::1]:8080": "2001:db8::1",
	} {
		t.Run(host, func(t *testing.T) {
			lb := &mockLgr{}
			handler := New(Log(lb)).Handler(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
			req := httptest.NewRequest("GET", "/something", http.NoBody)
			req.Host = host
			handler.ServeHTTP(httptest.NewRecorder(), req)
			assert.Contains(t, lb.buf.String(), "GET - /something - "+logged+" - ")
		})
	}
}
