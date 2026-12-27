package rest

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/go-pkgz/rest/logger"
	"github.com/go-pkgz/rest/realip"
)

func TestMiddleware_AppInfo(t *testing.T) {
	err := os.Setenv("MHOST", "host1")
	assert.NoError(t, err)

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err = w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})
	ts := httptest.NewServer(AppInfo("app-name", "Umputun", "12345")(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/blah")
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	defer resp.Body.Close()

	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)

	assert.Equal(t, "blah blah", string(b))
	assert.Equal(t, "app-name", resp.Header.Get("App-Name"))
	assert.Equal(t, "12345", resp.Header.Get("App-Version"))
	assert.Equal(t, "Umputun", resp.Header.Get("Author"))
	assert.Equal(t, "host1", resp.Header.Get("Host"))
}

func TestMiddleware_Ping(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})
	ts := httptest.NewServer(Ping(handler))
	defer ts.Close()

	t.Run("GET returns pong", func(t *testing.T) {
		resp, err := http.Get(ts.URL + "/ping")
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "text/plain", resp.Header.Get("Content-Type"))
		b, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Equal(t, "pong", string(b))
	})

	t.Run("HEAD returns 200 with no body", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodHead, ts.URL+"/ping", http.NoBody)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "text/plain", resp.Header.Get("Content-Type"))
		b, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Empty(t, b, "HEAD should return empty body")
	})

	t.Run("POST passes to next handler", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPost, ts.URL+"/ping", http.NoBody)
		require.NoError(t, err)
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		b, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Equal(t, "blah blah", string(b))
	})

	t.Run("other paths pass to next handler", func(t *testing.T) {
		resp, err := http.Get(ts.URL + "/blah")
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		b, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Equal(t, "blah blah", string(b))
	})
}

func TestMiddleware_Recoverer(t *testing.T) {

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/failed" {
			panic("oh my!")
		}
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})
	l := &mockLgr{}
	ts := httptest.NewServer(Recoverer(l)(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/failed")
	s := l.buf.String()
	t.Log("->> ", s)
	require.NoError(t, err)
	assert.Equal(t, 500, resp.StatusCode)

	assert.Contains(t, s, "request panic for /failed from")
	assert.Contains(t, s, "oh my!")
	assert.Contains(t, s, "goroutine")
	assert.Contains(t, s, "github.com/go-pkgz/rest.TestMiddleware_Recoverer")

	resp, err = http.Get(ts.URL + "/blah")
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))
}

func TestMiddleware_RecovererHidesSecrets(t *testing.T) {
	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("oh my!") })
	for _, key := range []string{"password", "passwd", "secret", "credentials", "token"} {
		t.Run(key, func(t *testing.T) {
			l := &mockLgr{}
			req := httptest.NewRequest("GET", "/failed?"+key+"=abc123&a=1", http.NoBody)
			Recoverer(l)(handler).ServeHTTP(httptest.NewRecorder(), req)
			assert.Contains(t, l.buf.String(), "request panic for /failed?a=1&"+key+"=******** from 192.0.2.1:1234, oh my!")
			assert.NotContains(t, l.buf.String(), "abc123")
		})
	}
	t.Run("broken query with nothing to hide", func(t *testing.T) {
		l := &mockLgr{}
		req := httptest.NewRequest("GET", "/failed?z=100%&a=1", http.NoBody)
		Recoverer(l)(handler).ServeHTTP(httptest.NewRecorder(), req)
		assert.Contains(t, l.buf.String(), "request panic for /failed?z=100%&a=1 from 192.0.2.1:1234, oh my!")
	})
}

func TestMiddleware_RecovererURLOnOneLine(t *testing.T) {
	handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("oh\nmy!") })
	l := &mockLgr{}
	req := httptest.NewRequest("GET", "/failed?a=x\u2028y\u2029z\u0085end", http.NoBody)
	Recoverer(l)(handler).ServeHTTP(httptest.NewRecorder(), req)
	assert.Contains(t, l.buf.String(), "request panic for /failed?a=x y z end from 192.0.2.1:1234, oh\nmy!")
}

func TestMiddleware_RecovererAbortHandler(t *testing.T) {
	handler := http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		panic(http.ErrAbortHandler)
	})
	l := &mockLgr{}

	t.Run("propagated to the caller", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/failed", http.NoBody)
		w := httptest.NewRecorder()
		assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
			Recoverer(l)(handler).ServeHTTP(w, req)
		})
		assert.Empty(t, l.buf.String(), "abort sentinel should not be logged")
		assert.Empty(t, w.Body.String(), "no error body should be written")
	})

	t.Run("connection aborted without response", func(t *testing.T) {
		// net/http recovers the sentinel itself and closes the connection without a reply
		ts := httptest.NewServer(Recoverer(l)(handler))
		defer ts.Close()

		_, err := http.Get(ts.URL + "/failed")
		require.Error(t, err, "server must drop the connection instead of answering 500")
	})
}

func TestMiddleware_RecovererStartedResponse(t *testing.T) {
	flushed := func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("partial"))
		assert.NoError(t, err)
		assert.NoError(t, http.NewResponseController(w).Flush())
		panic("oh my!")
	}
	unflushed := func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, err := w.Write([]byte("partial"))
		assert.NoError(t, err)
		panic("oh my!")
	}
	direct := func(h http.Handler) http.Handler { return h }

	tbl := []struct {
		name    string
		inside  func(http.Handler) http.Handler
		handler http.HandlerFunc
		body    string
		err     error
	}{
		{name: "flushed", inside: direct, handler: flushed, body: "partial", err: io.ErrUnexpectedEOF},
		{name: "not flushed", inside: direct, handler: unflushed, err: io.EOF},
		{name: "flushed gzip", inside: Gzip(), handler: flushed, body: "partial", err: io.ErrUnexpectedEOF},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			l := &mockLgr{}
			ts := httptest.NewServer(Recoverer(l)(tt.inside(tt.handler)))
			defer ts.Close()

			var body []byte
			resp, err := ts.Client().Get(ts.URL + "/failed")
			if err == nil {
				defer resp.Body.Close()
				body, err = io.ReadAll(resp.Body)
			}
			require.ErrorIs(t, err, tt.err, "the client must see that the response is cut off")
			assert.Equal(t, tt.body, string(body))
			ts.Close()
			assert.Contains(t, l.buf.String(), "request panic for /failed from")
			assert.Contains(t, l.buf.String(), "oh my!")
		})
	}
}

// a write that only Timeout had buffered counted as a started response, and the client got a dropped connection
func TestMiddleware_RecovererInsideTimeout(t *testing.T) {
	handler := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Handler", "value")
		w.WriteHeader(http.StatusCreated)
		_, err := w.Write([]byte("partial"))
		assert.NoError(t, err)
		panic("oh my!")
	}
	earlyHints := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Handler", "value")
		w.Header().Set("Content-Encoding", "gzip")
		w.WriteHeader(http.StatusEarlyHints)
		panic("oh my!")
	}
	noStatus := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Handler", "value")
		panic("oh my!")
	}
	direct := func(h http.Handler) http.Handler { return h }

	tbl := []struct {
		name            string
		handler         http.HandlerFunc
		between, inside func(http.Handler) http.Handler
		appName, header string // App-Name and X-Handler of the 500
		aborted         bool
	}{
		{name: "directly inside", handler: handler, between: direct, inside: direct},
		{name: "headers only between", handler: handler, between: AppInfo("app", "author", "1.0"), inside: direct, appName: "app"},
		{name: "headers only inside", handler: handler, between: direct, inside: AppInfo("app", "author", "1.0")},
		{name: "after early hints", handler: earlyHints, between: AppInfo("app", "author", "1.0"), inside: direct, appName: "app"},
		{name: "no status and no write", handler: noStatus, between: direct, inside: AppInfo("app", "author", "1.0"),
			appName: "app", header: "value"},
		{name: "gzip inside recoverer", handler: handler, between: direct, inside: Gzip()},
		{name: "another writer between", handler: handler, between: Gzip(), inside: direct, aborted: true},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			l, reqLog := &mockLgr{}, &mockLgr{}
			ts := httptest.NewServer(Wrap(tt.handler, logger.New(logger.Log(reqLog)).Handler, Timeout(time.Minute), tt.between,
				Recoverer(l), tt.inside))
			defer ts.Close()

			var body []byte
			resp, err := ts.Client().Get(ts.URL + "/failed")
			if err == nil {
				defer resp.Body.Close()
				body, err = io.ReadAll(resp.Body)
			}
			ts.Close()
			assert.Contains(t, l.buf.String(), "request panic for /failed from")
			if tt.aborted {
				require.ErrorIs(t, err, io.EOF)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
			assert.Equal(t, "Internal Server Error\n", string(body))
			assert.Equal(t, tt.header, resp.Header.Get("X-Handler"))
			assert.Equal(t, tt.appName, resp.Header.Get("App-Name"))
			assert.Contains(t, reqLog.buf.String(), " - 500 (")
		})
	}
}

// over HTTP/1 net/http removes the uploaded files only when the handler returns, so an abort left them on disk
func TestMiddleware_RecovererRemovesUploadedFiles(t *testing.T) {
	upload := func(t *testing.T, mws ...func(http.Handler) http.Handler) (status int, err error) {
		t.Helper()
		var file *multipart.FileHeader
		ts := httptest.NewServer(Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			assert.NoError(t, r.ParseMultipartForm(1))
			file = r.MultipartForm.File["file"][0]
			_, wErr := w.Write([]byte("partial"))
			assert.NoError(t, wErr)
			panic("oh my!")
		}), mws...))
		defer ts.Close()

		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		part, err := mw.CreateFormFile("file", "test.txt")
		require.NoError(t, err)
		_, err = part.Write(bytes.Repeat([]byte("x"), 1000))
		require.NoError(t, err)
		require.NoError(t, mw.Close())

		resp, err := ts.Client().Post(ts.URL, mw.FormDataContentType(), &body)
		if err == nil {
			status = resp.StatusCode
			resp.Body.Close()
		}
		ts.Close()
		_, openErr := file.Open()
		require.ErrorIs(t, openErr, os.ErrNotExist)
		return status, err
	}

	t.Run("aborted response", func(t *testing.T) {
		_, err := upload(t, Recoverer(&mockLgr{}))
		require.ErrorIs(t, err, io.EOF)
	})

	t.Run("response buffered by timeout", func(t *testing.T) {
		status, err := upload(t, Timeout(time.Minute), Recoverer(&mockLgr{}))
		require.NoError(t, err)
		assert.Equal(t, http.StatusInternalServerError, status)
	})
}

func TestMiddleware_RecovererResponseNotStarted(t *testing.T) {
	tbl := []struct {
		name    string
		handler http.HandlerFunc
	}{
		{name: "header set only", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Test", "1")
			panic("oh my!")
		}},
		{name: "early hints", handler: func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusEarlyHints)
			panic("oh my!")
		}},
		{name: "invalid status", handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(0) }},
		{name: "copy from a reader that panics", handler: func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.Copy(w, readerFunc(func([]byte) (int, error) { panic("oh my!") }))
		}},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			ts := httptest.NewServer(Recoverer(&mockLgr{})(tt.handler))
			defer ts.Close()
			resp, err := ts.Client().Get(ts.URL)
			require.NoError(t, err)
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)
			assert.Equal(t, http.StatusInternalServerError, resp.StatusCode)
			assert.Equal(t, "Internal Server Error\n", string(body))
		})
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(b []byte) (int, error) { return f(b) }

func TestWrap(t *testing.T) {
	handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Logf("%s", r.URL.String())
	})

	mw1 := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-MW1", "1")
			h.ServeHTTP(w, r)
		})
	}
	mw2 := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-MW2", "2")
			h.ServeHTTP(w, r)
		})
	}

	t.Run("no middleware", func(t *testing.T) {
		h := Wrap(handler)
		ts := httptest.NewServer(h)
		defer ts.Close()

		resp, err := http.Get(ts.URL + "/something")
		require.NoError(t, err)
		assert.Equal(t, 200, resp.StatusCode)
		assert.Equal(t, "", resp.Header.Get("X-MW1"))
		assert.Equal(t, "", resp.Header.Get("X-MW2"))
	})

	t.Run("with middleware", func(t *testing.T) {
		h := Wrap(handler, mw1, mw2)
		ts := httptest.NewServer(h)
		defer ts.Close()

		resp, err := http.Get(ts.URL + "/something")
		require.NoError(t, err)
		assert.Equal(t, 200, resp.StatusCode)
		assert.Equal(t, "1", resp.Header.Get("X-MW1"))
		assert.Equal(t, "2", resp.Header.Get("X-MW2"))
	})
}

func TestHeaders(t *testing.T) {
	req := httptest.NewRequest("GET", "/something", http.NoBody)
	w := httptest.NewRecorder()

	h := Headers("h1:v1", "bad", "h2:v2")(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	h.ServeHTTP(w, req)
	resp := w.Result()
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	t.Logf("%+v", req.Header)
	assert.Equal(t, "v1", req.Header.Get("h1"))
	assert.Equal(t, "v2", req.Header.Get("h2"))
	assert.Equal(t, 2, len(req.Header))
}

func TestMaybe(t *testing.T) {
	var count atomic.Int32
	h := Maybe(Headers("h1:v1", "bad", "h2:v2"), func(*http.Request) bool {
		return count.Add(1) == 1
	})(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))

	{
		req := httptest.NewRequest("GET", "/something", http.NoBody)
		w := httptest.NewRecorder()

		h.ServeHTTP(w, req)
		resp := w.Result()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		t.Logf("%+v", req.Header)
		assert.Equal(t, "v1", req.Header.Get("h1"))
		assert.Equal(t, "v2", req.Header.Get("h2"))
		assert.Equal(t, 2, len(req.Header))
	}
	{
		req := httptest.NewRequest("GET", "/something", http.NoBody)
		w := httptest.NewRecorder()

		h.ServeHTTP(w, req)
		resp := w.Result()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		t.Logf("%+v", req.Header)
		assert.Equal(t, "", req.Header.Get("h1"))
		assert.Equal(t, "", req.Header.Get("h2"))
		assert.Equal(t, 0, len(req.Header))
	}
}

func TestMaybe_MiddlewareState(t *testing.T) {
	allowOne := func(next http.Handler) http.Handler {
		var count atomic.Int32
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if count.Add(1) > 1 {
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
	h := Maybe(allowOne, func(r *http.Request) bool { return r.URL.Path == "/limited" })(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))

	for _, tt := range []struct {
		path   string
		status int
	}{{"/other", http.StatusOK}, {"/limited", http.StatusOK}, {"/other", http.StatusOK}, {"/limited", http.StatusTooManyRequests}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tt.path, http.NoBody))
		assert.Equal(t, tt.status, w.Code, tt.path)
	}
}

func TestRealIP(t *testing.T) {

	handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Logf("%v", r)
		require.Equal(t, "1.2.3.4", r.RemoteAddr)
		adr, err := realip.Get(r)
		require.NoError(t, err)
		assert.Equal(t, "1.2.3.4", adr)
	})

	ts := httptest.NewServer(RealIP(handler))

	req, err := http.NewRequest("GET", ts.URL+"/something", http.NoBody)
	require.NoError(t, err)
	client := http.Client{Timeout: time.Second}
	req.Header.Add("X-Real-IP", "1.2.3.4")
	_, err = client.Do(req)
	require.NoError(t, err)
}

// RealIPWithTrustedProxies has to leave nothing below it that resolves another address: realip.Get, the
// request logger and OnlyFrom read the forwarding headers again, so the headers are removed on every path
func TestRealIPWithTrustedProxies(t *testing.T) {
	trusted, err := realip.ParseTrustedProxies([]string{"172.16.0.0/12", "2001:db8::/32"})
	require.NoError(t, err)

	tests := []struct {
		name, peer, xRealIP, xff, cfIP string
		trusted                        []*net.IPNet
		prefer                         bool // with realip.PreferXRealIP
		want                           string
	}{
		{name: "trusted peer, the client's X-Real-IP passed on, the proxy's X-Forwarded-For entry",
			peer: "172.18.0.18:5555", xRealIP: "127.0.0.1", xff: "203.0.113.7", trusted: trusted, want: "203.0.113.7"},
		{name: "trusted peer, forged entry ahead of the proxy's in X-Forwarded-For", peer: "172.18.0.18:5555",
			xff: "8.8.8.8, 203.0.113.7", trusted: trusted, want: "203.0.113.7"},
		{name: "trusted peer, CF-Connecting-IP alone", peer: "172.18.0.18:5555", cfIP: "9.9.9.9", trusted: trusted,
			want: "172.18.0.18"},
		{name: "trusted v6 peer", peer: "[2001:db8::5]:5555", xff: "8.8.8.8", trusted: trusted, want: "8.8.8.8"},
		{name: "untrusted peer sending all three headers", peer: "203.0.113.9:1234", xRealIP: "8.8.8.8", xff: "8.8.8.8",
			cfIP: "9.9.9.9", trusted: trusted, want: "203.0.113.9"},
		{name: "no trusted proxies", peer: "172.18.0.18:5555", xRealIP: "8.8.8.8", xff: "8.8.8.8", want: "172.18.0.18"},
		{name: "PreferXRealIP, trusted peer, X-Real-IP", peer: "172.18.0.18:5555", xRealIP: "203.0.113.7", trusted: trusted,
			prefer: true, want: "203.0.113.7"},
		{name: "PreferXRealIP, X-Real-IP inside the trusted range, forged X-Forwarded-For and CF-Connecting-IP",
			peer: "172.18.0.18:5555", xRealIP: "172.18.0.1", xff: "8.8.8.8, 172.18.0.1", cfIP: "9.9.9.9", trusted: trusted,
			prefer: true, want: "172.18.0.1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var addr, downstream string
			var left http.Header
			handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				addr, left = r.RemoteAddr, r.Header.Clone()
				var getErr error
				downstream, getErr = realip.Get(r)
				require.NoError(t, getErr)
			})
			logged := &bufLog{}
			reqLog := logger.New(logger.Log(logged))

			req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
			req.RemoteAddr = tt.peer
			for name, value := range map[string]string{"X-Real-IP": tt.xRealIP, "X-Forwarded-For": tt.xff,
				"CF-Connecting-IP": tt.cfIP} {
				if value != "" {
					req.Header.Set(name, value)
				}
			}
			var opts []realip.TrustedOption
			if tt.prefer {
				opts = append(opts, realip.PreferXRealIP())
			}
			RealIPWithTrustedProxies(tt.trusted, opts...)(reqLog.Handler(handler)).ServeHTTP(httptest.NewRecorder(), req)

			assert.Equal(t, tt.want, addr, "RemoteAddr the handler sees")
			assert.Equal(t, tt.want, downstream, "address realip.Get resolves below the middleware")
			assert.Contains(t, logged.buf.String(), " - "+tt.want+" - ", "address the request logger writes")
			for _, name := range []string{"X-Real-IP", "X-Forwarded-For", "CF-Connecting-IP"} {
				assert.Empty(t, left.Values(name), "%s is not passed on", name)
			}
		})
	}

	// httputil.ReverseProxy appends its peer to X-Forwarded-For and passes the client's X-Real-IP on
	t.Run("behind httputil.ReverseProxy a client's X-Real-IP is not read", func(t *testing.T) {
		loopback, err := realip.ParseTrustedProxies([]string{"127.0.0.1", "::1"})
		require.NoError(t, err)
		for _, prefer := range []bool{false, true} {
			var opts []realip.TrustedOption
			if prefer {
				opts = append(opts, realip.PreferXRealIP())
			}
			var addr string
			backend := httptest.NewServer(RealIPWithTrustedProxies(loopback, opts...)(
				http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { addr = r.RemoteAddr })))
			target, err := url.Parse(backend.URL)
			require.NoError(t, err)
			front := httptest.NewServer(httputil.NewSingleHostReverseProxy(target))

			req, err := http.NewRequest(http.MethodGet, front.URL, http.NoBody)
			require.NoError(t, err)
			req.Header.Set("X-Real-IP", "8.8.8.8")
			resp, err := front.Client().Do(req)
			require.NoError(t, err)
			require.NoError(t, resp.Body.Close())
			front.Close()
			backend.Close()
			if prefer {
				assert.Equal(t, "8.8.8.8", addr, "with PreferXRealIP such a proxy lets the client choose")
				continue
			}
			assert.Equal(t, "127.0.0.1", addr, "the address the proxy appended, not the client's header")
		}
	})

	t.Run("RemoteAddr without an IP is left as it is, headers removed", func(t *testing.T) {
		var addr string
		var left http.Header
		handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { addr, left = r.RemoteAddr, r.Header.Clone() })
		req := httptest.NewRequest(http.MethodGet, "/", http.NoBody)
		req.RemoteAddr = "garbage"
		req.Header.Set("X-Real-IP", "8.8.8.8")
		RealIPWithTrustedProxies(trusted)(handler).ServeHTTP(httptest.NewRecorder(), req)
		assert.Equal(t, "garbage", addr)
		assert.Empty(t, left.Values("X-Real-IP"))
	})
}

func TestHealthPassed(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	check1 := func(context.Context) (string, error) {
		return "check1", nil
	}
	check2 := func(context.Context) (string, error) {
		return "check2", nil
	}

	ts := httptest.NewServer(Health("/health", check1, check2)(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/health")
	require.Nil(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, `[{"name":"check1","status":"ok"},{"name":"check2","status":"ok"}]`+"\n", string(b))

	resp, err = http.Get(ts.URL + "/blah")
	require.Nil(t, err)
	assert.Equal(t, http.StatusOK, resp.StatusCode)
	defer resp.Body.Close()
	b, err = io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, "blah blah", string(b))
}

func TestHealthFailed(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	check1 := func(context.Context) (string, error) {
		return "check1", nil
	}
	check2 := func(context.Context) (string, error) {
		return "check2", errors.New("some error")
	}

	ts := httptest.NewServer(Health("/health", check1, check2)(handler))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/health")
	require.Nil(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	assert.NoError(t, err)
	assert.Equal(t, `[{"name":"check1","status":"ok"},{"name":"check2","status":"failed","error":"some error"}]`+"\n", string(b))
}

func TestHealthContentType(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	t.Run("healthy returns json content-type", func(t *testing.T) {
		check := func(context.Context) (string, error) {
			return "check1", nil
		}
		ts := httptest.NewServer(Health("/health", check)(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL + "/health")
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))
	})

	t.Run("unhealthy returns json content-type", func(t *testing.T) {
		check := func(context.Context) (string, error) {
			return "check1", errors.New("some error")
		}
		ts := httptest.NewServer(Health("/health", check)(handler))
		defer ts.Close()

		resp, err := http.Get(ts.URL + "/health")
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusServiceUnavailable, resp.StatusCode)
		assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("Content-Type"))
	})
}

func TestReject(t *testing.T) {
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write([]byte("blah blah"))
		require.NoError(t, err)
	})

	rej := Reject(http.StatusForbidden, "no no", func(r *http.Request) bool {
		return r.Header.Get("h1") == "v1"
	})

	ts := httptest.NewServer(rej(handler))
	defer ts.Close()

	client := http.Client{Timeout: time.Second}
	{ // not rejected
		req, err := http.NewRequest("GET", ts.URL+"/something", http.NoBody)
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		b, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Equal(t, `blah blah`, string(b))
	}
	{ // rejected
		req, err := http.NewRequest("GET", ts.URL+"/something", http.NoBody)
		req.Header.Add("h1", "v1")
		require.NoError(t, err)
		resp, err := client.Do(req)
		require.NoError(t, err)
		defer resp.Body.Close()
		assert.Equal(t, http.StatusForbidden, resp.StatusCode)
		b, err := io.ReadAll(resp.Body)
		assert.NoError(t, err)
		assert.Equal(t, "no no\n", string(b))
	}
}

// the order section of README.md states these results
func TestMiddlewareOrder(t *testing.T) {
	serve := func(h http.Handler, method string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/something", http.NoBody)
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	// late runs h after the deadline, when the client has its answer, and waits until everything inside Timeout is done
	late := func(t *testing.T, h http.HandlerFunc, outside, inside func(http.Handler) http.Handler) {
		t.Helper()
		release, done := make(chan struct{}), make(chan struct{})
		waiting := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			<-release
			h(w, r)
		})
		finish := func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				defer close(done)
				next.ServeHTTP(w, r)
			})
		}
		rr := serve(Wrap(waiting, outside, Timeout(time.Millisecond), finish, inside), "GET")
		assert.Equal(t, http.StatusGatewayTimeout, rr.Code)
		close(release)
		<-done
	}
	none := func(next http.Handler) http.Handler { return next }

	t.Run("logger and timeout", func(t *testing.T) {
		l := &mockLgr{}
		reqLogger := logger.New(logger.Log(l)).Handler
		late(t, ok, reqLogger, none)
		assert.Contains(t, l.buf.String(), " - 504 (")

		l.buf.Reset()
		late(t, func(http.ResponseWriter, *http.Request) {}, none, reqLogger)
		assert.Contains(t, l.buf.String(), " - 200 (", "inside the timeout")

		l.buf.Reset()
		late(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) }, none, reqLogger)
		assert.Contains(t, l.buf.String(), " - 201 (", "inside the timeout, the status of the handler")
	})

	t.Run("logger and recoverer", func(t *testing.T) {
		reqLog := &mockLgr{}
		reqLogger := logger.New(logger.Log(reqLog)).Handler
		assert.Equal(t, http.StatusInternalServerError, serve(Wrap(http.HandlerFunc(panicForOrder), reqLogger, Recoverer(&mockLgr{})), "GET").Code)
		assert.Contains(t, reqLog.buf.String(), " - 500 (")

		reqLog.buf.Reset()
		assert.Equal(t, http.StatusInternalServerError, serve(Wrap(http.HandlerFunc(panicForOrder), Recoverer(&mockLgr{}), reqLogger), "GET").Code)
		assert.Contains(t, reqLog.buf.String(), " - 200 (", "logged before the recoverer answers")
	})

	t.Run("recoverer and timeout", func(t *testing.T) {
		l := &mockLgr{}
		serve(Wrap(http.HandlerFunc(panicForOrder), Timeout(time.Minute), Recoverer(l)), "GET")
		assert.Contains(t, l.buf.String(), "panicForOrder", "stack of the goroutine that panicked")

		l.buf.Reset()
		serve(Wrap(http.HandlerFunc(panicForOrder), Recoverer(l), Timeout(time.Minute)), "GET")
		assert.Contains(t, l.buf.String(), "request panic")
		assert.Contains(t, l.buf.String(), "goroutine ")
		assert.NotContains(t, l.buf.String(), "panicForOrder")

		l.buf.Reset()
		release, done := make(chan struct{}), make(chan struct{})
		h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(done)
			<-release
			panicForOrder(w, r)
		})
		rr := &hookedRecorder{ResponseRecorder: httptest.NewRecorder(), beforeHeader: func() {
			close(release) // the panic comes after the deadline, but before Timeout and Recoverer return
			<-done
		}}
		Wrap(h, Recoverer(l), Timeout(time.Millisecond)).ServeHTTP(rr, httptest.NewRequest("GET", "/something", http.NoBody))
		assert.Equal(t, http.StatusGatewayTimeout, rr.Code)
		assert.Empty(t, l.buf.String(), "a panic after the deadline, recoverer outside")

		l.buf.Reset()
		late(t, panicForOrder, none, Recoverer(l))
		assert.Contains(t, l.buf.String(), "panicForOrder", "a panic after the deadline")
	})

	t.Run("path changes and router", func(t *testing.T) {
		router := func(onRoute func(http.Handler) http.Handler) http.Handler {
			mux := http.NewServeMux()
			mux.Handle("/something", onRoute(ok))
			return mux
		}
		get := func(h http.Handler, path string) int {
			rr := httptest.NewRecorder()
			h.ServeHTTP(rr, httptest.NewRequest("GET", path, http.NoBody))
			return rr.Code
		}
		assert.Equal(t, http.StatusOK, get(Wrap(router(none), StripSlashes), "/something/"))
		assert.Equal(t, http.StatusNotFound, get(router(StripSlashes), "/something/"))
		assert.Equal(t, http.StatusOK, get(Wrap(router(none), Rewrite("/old", "/something")), "/old"))
		assert.Equal(t, http.StatusNotFound, get(router(Rewrite("/old", "/something")), "/old"))

		mux := http.NewServeMux()
		mux.Handle("/images/", ok)
		rr := httptest.NewRecorder()
		StripSlashes(mux).ServeHTTP(rr, httptest.NewRequest("GET", "/images/", http.NoBody))
		assert.Equal(t, "/images/", rr.Header().Get("Location"), "redirect to the same path")
	})

	t.Run("cors and authentication", func(t *testing.T) {
		preflight := []string{"Origin", "https://example.com", "Access-Control-Request-Method", "POST"}
		auth := BasicAuthWithUserPasswd("user", "passwd")
		assert.Equal(t, http.StatusNoContent, serve(Wrap(ok, CORS(), auth), "OPTIONS", preflight...).Code)
		assert.Equal(t, http.StatusUnauthorized, serve(Wrap(ok, auth, CORS()), "OPTIONS", preflight...).Code)
	})

	t.Run("nocache and cache control", func(t *testing.T) {
		cacheControl := CacheControl(time.Hour, "v1")
		etag := serve(Wrap(ok, cacheControl), "GET").Header().Get("Etag")
		assert.Equal(t, http.StatusNotModified, serve(Wrap(ok, cacheControl), "GET", "If-None-Match", etag).Code)
		rr := serve(Wrap(ok, NoCache, cacheControl), "GET", "If-None-Match", etag)
		assert.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, serve(Wrap(ok, cacheControl), "GET").Header().Values("Cache-Control"), rr.Header().Values("Cache-Control"))
	})

	t.Run("timeout and headers set outside", func(t *testing.T) {
		vary := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Header().Add("Vary", "Cookie") })
		get := func(mws ...func(http.Handler) http.Handler) []string {
			return serve(Wrap(vary, mws...), "GET", "Origin", "https://example.com", "Accept-Encoding", "gzip").Header().Values("Vary")
		}
		all := []string{"Origin", "Accept-Encoding", "Cookie"}
		assert.Equal(t, all, get(CORS(), Gzip()))
		assert.Equal(t, all, get(CORS(), Gzip(), Timeout(time.Minute)))
		assert.Equal(t, all, get(CORS(), Timeout(time.Minute), Gzip()))
		assert.Equal(t, all, get(Timeout(time.Minute), CORS(), Gzip()))
	})
}

// hookedRecorder calls beforeHeader before it records the status
type hookedRecorder struct {
	*httptest.ResponseRecorder
	beforeHeader func()
}

func (h *hookedRecorder) WriteHeader(code int) {
	h.beforeHeader()
	h.ResponseRecorder.WriteHeader(code)
}

func panicForOrder(http.ResponseWriter, *http.Request) { panic("oh my!") }

type mockLgr struct {
	buf bytes.Buffer
}

func (m *mockLgr) Logf(format string, args ...any) {
	_, _ = m.buf.WriteString(fmt.Sprintf(format+"\n", args...))
}

func TestHeadersValueWithColon(t *testing.T) {
	req := httptest.NewRequest("GET", "/something", http.NoBody)
	h := Headers("X-Upstream: http://10.0.0.1:8080", "X-Empty:")(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {}))
	h.ServeHTTP(httptest.NewRecorder(), req)
	assert.Equal(t, "http://10.0.0.1:8080", req.Header.Get("X-Upstream"))
	assert.Equal(t, []string{""}, req.Header.Values("X-Empty"))
}

// bufLog is a logger.Backend that keeps what is logged
type bufLog struct{ buf bytes.Buffer }

func (b *bufLog) Logf(format string, args ...any) { fmt.Fprintf(&b.buf, format, args...) }

type logFunc func(format string, args ...any)

func (f logFunc) Logf(format string, args ...any) { f(format, args...) }

func TestRecovererStackIsNotFormat(t *testing.T) {
	var formats, lines []string
	h := Recoverer(logFunc(func(format string, args ...any) {
		formats, lines = append(formats, format), append(lines, fmt.Sprintf(format, args...))
	}))(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("oh my!") }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/failed", http.NoBody))
	assert.Equal(t, []string{"request panic for %s from %s, %v", "%s"}, formats)
	require.Len(t, lines, 2)
	assert.Contains(t, lines[1], "goroutine ")
}
