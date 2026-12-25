package rest

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSendErrorJSON(t *testing.T) {
	l := &mockLgr{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/error" {
			t.Log("http err request", r.URL)
			SendErrorJSON(w, r, l, 500, errors.New("error 500"), "error details 123456")
			return
		}
		w.WriteHeader(404)
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/error")
	require.Nil(t, err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	require.Nil(t, err)
	assert.Equal(t, 500, resp.StatusCode)
	assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("content-type"))
	assert.Equal(t, `{"error":"error details 123456"}`+"\n", string(body))
	t.Log(l.buf.String())
}

func TestErrorDetailsMsg(t *testing.T) {
	callerFn := func() {
		req, err := http.NewRequest("GET", "https://example.com/test?k1=v1&k2=v2", http.NoBody)
		require.Nil(t, err)
		req.RemoteAddr = "1.2.3.4"
		msg := errDetailsMsg(req, 500, errors.New("error 500"), "error details 123456")
		assert.Contains(t, msg, "error details 123456 - error 500 - 500 - 1.2.3.4 - https://example."+
			"com/test?k1=v1&k2=v2 [caused by")
		assert.Contains(t, msg, "/httperrors_test.go:49 rest.TestErrorDetailsMsg]", msg)

	}
	callerFn()
}

func TestErrorDetailsMsgNoError(t *testing.T) {
	callerFn := func() {
		req, err := http.NewRequest("GET", "https://example.com/test?k1=v1&k2=v2", http.NoBody)
		require.Nil(t, err)
		req.RemoteAddr = "1.2.3.4"
		msg := errDetailsMsg(req, 500, nil, "error details 123456")
		assert.Contains(t, msg, "error details 123456 - no error - 500 - 1.2.3.4 - https://example.com/test?k1=v1&k2=v2 [caused by")
		assert.Contains(t, msg, "/httperrors_test.go:61 rest.TestErrorDetailsMsgNoError]", msg)
	}
	callerFn()
}

func TestErrorLogger_Log(t *testing.T) {
	l := &mockLgr{}
	errLogger := NewErrorLogger(l)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/error" {
			t.Log("http err request", r.URL)
			errLogger.Log(w, r, 500, errors.New("error 500"), "error details 123456")
			return
		}
		w.WriteHeader(404)
	}))
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/error")
	require.Nil(t, err)
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	require.Nil(t, err)
	assert.Equal(t, 500, resp.StatusCode)

	assert.Equal(t, `{"error":"error details 123456"}`+"\n", string(body))
	assert.Equal(t, "application/json; charset=utf-8", resp.Header.Get("content-type"))

	t.Log(l.buf.String())
}

func TestErrorDetailsMsgRemoteAddr(t *testing.T) {
	tbl := []struct {
		remoteAddr, want string
	}{
		{remoteAddr: "1.2.3.4:5678", want: "1.2.3.4"},
		{remoteAddr: "1.2.3.4", want: "1.2.3.4"},
		{remoteAddr: "[2001:db8::1]:1234", want: "2001:db8::1"},
		{remoteAddr: "2001:db8::1", want: "2001:db8::1"},
	}
	for _, tt := range tbl {
		t.Run(tt.remoteAddr, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/test", http.NoBody)
			req.RemoteAddr = tt.remoteAddr
			msg := errDetailsMsg(req, 500, errors.New("error 500"), "details")
			assert.Contains(t, msg, "details - error 500 - 500 - "+tt.want+" - /test [caused by", msg)
		})
	}
}

func TestShortCallerPath(t *testing.T) {
	tbl := []struct {
		file, want string
	}{
		{file: "/home/user/go/src/github.com/x/y/handlers.go", want: "x/y/handlers.go"},
		{file: "github.com/x/y/app/main.go", want: "y/app/main.go"},
		{file: "app/main.go", want: "app/main.go"}, // root of a single-element module built with -trimpath
		{file: "main.go", want: "main.go"},
	}
	for _, tt := range tbl {
		t.Run(tt.file, func(t *testing.T) {
			assert.Equal(t, tt.want, shortCallerPath(tt.file))
		})
	}
}

func TestErrorDetailsMsgSingleLine(t *testing.T) {
	tests := []struct {
		name string
		esc  string // the line-break char escaped in the query
		raw  string // the same char in the error and the message
	}{
		{"line feed", "%0A", "\n"},
		{"carriage return", "%0D", "\r"},
		{"vertical tab", "%0B", "\v"},
		{"form feed", "%0C", "\f"},
		{"next line", "%C2%85", "\u0085"},
		{"line separator", "%E2%80%A8", "\u2028"},
		{"paragraph separator", "%E2%80%A9", "\u2029"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, err := http.NewRequest("GET", "https://example.com/login?user=x"+tt.esc+"[ERROR]%20forged", http.NoBody)
			require.NoError(t, err)
			req.RemoteAddr = "1.2.3.4:1234"
			var msg string
			func() { msg = errDetailsMsg(req, 401, errors.New("bad"+tt.raw+"user"), "can't"+tt.raw+"login") }()
			assert.NotContains(t, msg, tt.raw, "the record is one line")
			assert.Contains(t, msg, "can't login - bad user - 401 - 1.2.3.4 - https://example.com/login?user=x [ERROR] forged",
				"collapsed inline, not dropped")
		})
	}
}

func TestErrorLogHidesSecrets(t *testing.T) {
	places := []struct {
		name string
		send func(w http.ResponseWriter, r *http.Request, l *mockLgr)
	}{
		{"SendErrorJSON", func(w http.ResponseWriter, r *http.Request, l *mockLgr) {
			SendErrorJSON(w, r, l, 400, errors.New("bad"), "details")
		}},
		{"ErrorLogger", func(w http.ResponseWriter, r *http.Request, l *mockLgr) {
			NewErrorLogger(l).Log(w, r, 400, errors.New("bad"), "details")
		}},
	}
	for _, p := range places {
		for _, key := range []string{"password", "passwd", "secret", "credentials", "token"} {
			t.Run(p.name+" "+key, func(t *testing.T) {
				l := &mockLgr{}
				req := httptest.NewRequest("GET", "/test?"+key+"=abc123&a=b%20c", http.NoBody)
				p.send(httptest.NewRecorder(), req, l)
				assert.Contains(t, l.buf.String(), "details - bad - 400 - 192.0.2.1 - /test?a=b c&"+key+"=******** [caused by ")
				assert.NotContains(t, l.buf.String(), "abc123")
			})
		}
		t.Run(p.name+" broken query with nothing to hide", func(t *testing.T) {
			l := &mockLgr{}
			p.send(httptest.NewRecorder(), httptest.NewRequest("GET", "/test?z=100%&a=1", http.NoBody), l)
			assert.Contains(t, l.buf.String(), "details - bad - 400 - 192.0.2.1 - /test?z=100%&a=1 [caused by ")
		})
	}
}
