package rest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTimeout(t *testing.T) {
	t.Run("fast handler passes through status, headers and body", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("X-Custom", "value")
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("ok"))
		})

		rec := httptest.NewRecorder()
		Timeout(time.Second)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))

		assert.Equal(t, http.StatusCreated, rec.Code)
		assert.Equal(t, "ok", rec.Body.String())
		assert.Equal(t, "value", rec.Header().Get("X-Custom"))
	})

	t.Run("handler without explicit status defaults to 200", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte("body"))
		})

		rec := httptest.NewRecorder()
		Timeout(time.Second)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))

		assert.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "body", rec.Body.String())
	})

	t.Run("empty write sets status 200", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write(nil)
			w.WriteHeader(http.StatusTeapot)
		})

		rec := httptest.NewRecorder()
		Timeout(time.Minute)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		assert.Equal(t, http.StatusOK, rec.Code)
	})

	t.Run("context carries the deadline", func(t *testing.T) {
		var hasDeadline bool
		handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			_, hasDeadline = r.Context().Deadline()
		})

		rec := httptest.NewRecorder()
		Timeout(time.Second)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		assert.True(t, hasDeadline, "handler should see a context deadline")
	})

	t.Run("non-positive timeout disables the middleware", func(t *testing.T) {
		for _, d := range []time.Duration{0, -time.Second} {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, hasDeadline := r.Context().Deadline()
				assert.False(t, hasDeadline, "a disabled timeout must not set a deadline")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("ok"))
			})

			rec := httptest.NewRecorder()
			Timeout(d)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "ok", rec.Body.String())
		}
	})

	t.Run("handler ignoring the context is timed out at the deadline", func(t *testing.T) {
		release := make(chan struct{})
		handlerDone := make(chan struct{})
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			defer close(handlerDone)
			<-release // ignores the request context entirely
			_, _ = w.Write([]byte("late"))
		})

		rec := httptest.NewRecorder()
		start := time.Now()
		Timeout(20*time.Millisecond)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		elapsed := time.Since(start)

		assert.Equal(t, http.StatusGatewayTimeout, rec.Code)
		assert.Empty(t, rec.Body.String(), "the handler's buffered output must be discarded")
		assert.Less(t, elapsed, 2*time.Second, "ServeHTTP must return at the deadline, not wait for the handler")

		close(release)
		<-handlerDone
	})

	t.Run("handler respecting the context times out", func(t *testing.T) {
		handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			<-r.Context().Done()
		})

		rec := httptest.NewRecorder()
		Timeout(20*time.Millisecond)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		assert.Equal(t, http.StatusGatewayTimeout, rec.Code)
	})

	t.Run("partially written response is discarded on timeout", func(t *testing.T) {
		release := make(chan struct{})
		handlerDone := make(chan struct{})
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			defer close(handlerDone)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("partial"))
			<-release
		})

		rec := httptest.NewRecorder()
		Timeout(20*time.Millisecond)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))

		assert.Equal(t, http.StatusGatewayTimeout, rec.Code)
		assert.Empty(t, rec.Body.String(), "buffered partial output must not leak after a timeout")

		close(release)
		<-handlerDone
	})

	t.Run("writes after the timeout return ErrHandlerTimeout", func(t *testing.T) {
		release := make(chan struct{})
		handlerDone := make(chan struct{})
		var writeErr error
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			defer close(handlerDone)
			<-release // resumes only after the timeout has fired
			_, writeErr = w.Write([]byte("late"))
		})

		rec := httptest.NewRecorder()
		Timeout(20*time.Millisecond)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		assert.Equal(t, http.StatusGatewayTimeout, rec.Code)

		close(release)
		<-handlerDone
		assert.ErrorIs(t, writeErr, http.ErrHandlerTimeout)
	})

	t.Run("duplicate WriteHeader keeps the first status", func(t *testing.T) {
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusCreated)
			w.WriteHeader(http.StatusBadRequest) // ignored
		})

		rec := httptest.NewRecorder()
		Timeout(time.Second)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		assert.Equal(t, http.StatusCreated, rec.Code)
	})

	t.Run("WriteHeader after the timeout is a no-op", func(t *testing.T) {
		release := make(chan struct{})
		handlerDone := make(chan struct{})
		handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			defer close(handlerDone)
			<-release // resumes only after the timeout has fired
			w.WriteHeader(http.StatusTeapot)
		})

		rec := httptest.NewRecorder()
		Timeout(20*time.Millisecond)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		assert.Equal(t, http.StatusGatewayTimeout, rec.Code)

		close(release)
		<-handlerDone
	})

	t.Run("handler panic propagates", func(t *testing.T) {
		handler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
			panic("boom")
		})

		rec := httptest.NewRecorder()
		assert.PanicsWithValue(t, "boom", func() {
			Timeout(time.Second)(handler).ServeHTTP(rec, httptest.NewRequest("GET", "/", http.NoBody))
		})
	})

	t.Run("cancelled parent context stops the handler without a 504", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		handlerDone := make(chan struct{})
		handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			defer close(handlerDone)
			<-r.Context().Done()
		})

		req := httptest.NewRequest("GET", "/", http.NoBody).WithContext(ctx)
		rec := httptest.NewRecorder()
		cancel() // parent is cancelled, not timed out

		Timeout(time.Second)(handler).ServeHTTP(rec, req)
		<-handlerDone
		assert.NotEqual(t, http.StatusGatewayTimeout, rec.Code, "parent cancellation must not send a 504")
	})

	t.Run("writes after parent cancellation return the context error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		handlerDone := make(chan struct{})
		var writeErr error
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(handlerDone)
			<-r.Context().Done()
			// the middleware records the cancellation cause under the writer's lock; retry
			// until a write is rejected so the assertion doesn't race that bookkeeping
			for writeErr == nil {
				_, writeErr = w.Write([]byte("x"))
			}
		})

		req := httptest.NewRequest("GET", "/", http.NoBody).WithContext(ctx)
		cancel()
		Timeout(time.Second)(handler).ServeHTTP(httptest.NewRecorder(), req)
		<-handlerDone

		assert.ErrorIs(t, writeErr, context.Canceled, "a write after parent cancellation must return the context error")
		assert.NotErrorIs(t, writeErr, http.ErrHandlerTimeout, "cancellation must not be reported as a handler timeout")
	})
}

func TestTimeoutWriter_Reset(t *testing.T) {
	t.Run("drops the buffered response", func(t *testing.T) {
		tw := &timeoutWriter{h: http.Header{"Content-Encoding": {"gzip"}}}
		tw.WriteHeader(http.StatusCreated)
		_, err := tw.Write([]byte("partial"))
		require.NoError(t, err)

		assert.True(t, tw.reset(http.Header{"Vary": {"Origin"}}))
		assert.Equal(t, http.Header{"Vary": {"Origin"}}, tw.Header())
		tw.WriteHeader(http.StatusInternalServerError)
		_, err = tw.Write([]byte("error"))
		require.NoError(t, err)
		assert.Equal(t, http.StatusInternalServerError, tw.code)
		assert.Equal(t, "error", tw.wbuf.String())
	})

	t.Run("refused after the timeout", func(t *testing.T) {
		tw := &timeoutWriter{h: http.Header{}, err: http.ErrHandlerTimeout}
		assert.False(t, tw.reset(http.Header{}))
	})
}

// Timeout only stored an invalid status, so net/http panicked on it after the handler and Recoverer had returned
func TestTimeout_InvalidStatus(t *testing.T) {
	tbl := []struct {
		name     string
		statuses []int
		want     int
	}{
		{name: "zero", statuses: []int{0}, want: http.StatusInternalServerError},
		{name: "too small", statuses: []int{99}, want: http.StatusInternalServerError},
		{name: "too big", statuses: []int{1000}, want: http.StatusInternalServerError},
		{name: "before a valid one", statuses: []int{0, http.StatusTeapot}, want: http.StatusInternalServerError},
		{name: "after a valid one", statuses: []int{http.StatusTeapot, 0}, want: http.StatusTeapot},
	}
	for _, tt := range tbl {
		t.Run(tt.name, func(t *testing.T) {
			lgr := &mockLgr{}
			ts := httptest.NewServer(Timeout(time.Minute)(Recoverer(lgr)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for _, status := range tt.statuses {
					w.WriteHeader(status)
				}
			}))))
			defer ts.Close()
			resp, err := ts.Client().Get(ts.URL)
			require.NoError(t, err)
			defer resp.Body.Close()
			assert.Equal(t, tt.want, resp.StatusCode)
			ts.Close() // the handler is done with the log
			if tt.want == http.StatusInternalServerError {
				assert.Contains(t, lgr.buf.String(), fmt.Sprintf("invalid WriteHeader code %d", tt.statuses[0]))
			}
		})
	}

	t.Run("after the timeout", func(t *testing.T) {
		tw := &timeoutWriter{h: http.Header{}, err: http.ErrHandlerTimeout}
		assert.NotPanics(t, func() { tw.WriteHeader(0) })
	})

	t.Run("valid limits", func(t *testing.T) {
		for _, status := range []int{100, 999} {
			tw := &timeoutWriter{h: http.Header{}}
			assert.NotPanics(t, func() { tw.WriteHeader(status) })
			assert.Equal(t, status, tw.code)
		}
	})
}
