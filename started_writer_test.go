package rest

import (
	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStartedWriter_Started(t *testing.T) {
	long := strings.Repeat("x", 2000)
	tbl := []struct {
		name    string
		call    func(w *startedWriter) error
		started bool
		body    string
	}{
		{name: "nothing", call: func(*startedWriter) error { return nil }},
		{name: "final status", call: func(w *startedWriter) error { w.WriteHeader(http.StatusTeapot); return nil }, started: true},
		{name: "switching protocols", call: func(w *startedWriter) error { w.WriteHeader(http.StatusSwitchingProtocols); return nil },
			started: true},
		{name: "early hints", call: func(w *startedWriter) error { w.WriteHeader(http.StatusEarlyHints); return nil }},
		{name: "write", call: func(w *startedWriter) error { _, err := w.Write([]byte("abc")); return err }, started: true, body: "abc"},
		{name: "empty write", call: func(w *startedWriter) error { _, err := w.Write(nil); return err }, started: true},
		{name: "flush", call: func(w *startedWriter) error { return w.FlushError() }, started: true},
		{name: "short copy", call: func(w *startedWriter) error { return copyAll(w, "abc") }, started: true, body: "abc"},
		{name: "long copy", call: func(w *startedWriter) error { return copyAll(w, long) }, started: true, body: long},
		{name: "copy after status", call: func(w *startedWriter) error { w.WriteHeader(http.StatusOK); return copyAll(w, long) },
			started: true, body: long},
		{name: "empty copy", call: func(w *startedWriter) error { return copyAll(w, "") }},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			w := &startedWriter{ResponseWriter: rec}
			require.NoError(t, tt.call(w))
			assert.Equal(t, tt.started, w.started)
			assert.Equal(t, tt.body, rec.Body.String())
		})
	}
}

func copyAll(w io.ReaderFrom, s string) error {
	n, err := w.ReadFrom(struct{ io.Reader }{strings.NewReader(s)})
	if err == nil && n != int64(len(s)) {
		return io.ErrShortWrite
	}
	return err
}

func TestStartedWriter_ReadFromUsesWriterBeneath(t *testing.T) {
	rf := &readerFromWriter{ResponseWriter: httptest.NewRecorder()}
	require.NoError(t, copyAll(&startedWriter{ResponseWriter: rf}, strings.Repeat("x", 2000)))
	assert.Equal(t, int64(2000-512), rf.copied)
}

type readerFromWriter struct {
	http.ResponseWriter
	copied int64
}

func (w *readerFromWriter) ReadFrom(r io.Reader) (n int64, err error) {
	w.copied, err = io.Copy(w.ResponseWriter, r)
	return w.copied, err
}

func TestStartedWriter_FlushError(t *testing.T) {
	t.Run("not supported beneath", func(t *testing.T) {
		w := &startedWriter{ResponseWriter: struct{ http.ResponseWriter }{httptest.NewRecorder()}}
		require.ErrorIs(t, http.NewResponseController(wrapStartedWriter(w)).Flush(), http.ErrNotSupported)
		assert.False(t, w.started)
	})
	t.Run("failed", func(t *testing.T) {
		errFlush := errors.New("broken pipe")
		w := &startedWriter{ResponseWriter: failedFlushWriter{ResponseWriter: httptest.NewRecorder(), err: errFlush}}
		require.ErrorIs(t, http.NewResponseController(wrapStartedWriter(w)).Flush(), errFlush)
		assert.True(t, w.started)
	})
}

type failedFlushWriter struct {
	http.ResponseWriter
	err error
}

func (w failedFlushWriter) FlushError() error { return w.err }

func TestStartedWriter_Unwrap(t *testing.T) {
	errDeadline := make(chan error, 1)
	ts := httptest.NewServer(Recoverer(&mockLgr{})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		errDeadline <- http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
	})))
	defer ts.Close()
	resp, err := ts.Client().Get(ts.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.NoError(t, <-errDeadline)
}

func TestStartedWriter_OptionalInterfaces(t *testing.T) {
	rec := httptest.NewRecorder()
	plain := struct{ http.ResponseWriter }{rec}
	tbl := []struct {
		name              string
		w                 http.ResponseWriter
		flusher, hijacker bool
	}{
		{name: "neither", w: plain},
		{name: "flusher", w: rec, flusher: true},
		{name: "hijacker", w: hijackOnlyWriter{plain}, hijacker: true},
		{name: "both", w: struct {
			hijackOnlyWriter
			http.Flusher
		}{hijackOnlyWriter{plain}, rec}, flusher: true, hijacker: true},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			sw := &startedWriter{ResponseWriter: tt.w}
			w := wrapStartedWriter(sw)
			f, isFlusher := w.(http.Flusher)
			assert.Equal(t, tt.flusher, isFlusher)
			if isFlusher {
				f.Flush()
				assert.True(t, sw.started)
			}
			h, isHijacker := w.(http.Hijacker)
			assert.Equal(t, tt.hijacker, isHijacker)
			if isHijacker {
				_, _, err := h.Hijack()
				require.ErrorIs(t, err, errHijackCalled)
			}
		})
	}
}

var errHijackCalled = errors.New("hijack called")

type hijackOnlyWriter struct{ http.ResponseWriter }

func (hijackOnlyWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return nil, nil, errHijackCalled
}
