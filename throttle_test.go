package rest

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThrottle(t *testing.T) {

	thrMw := Throttle(10)
	var calls atomic.Int32
	h := thrMw(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		time.Sleep(200 * time.Millisecond)
	}))
	get := func() int {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
		return rr.Code
	}

	var okStatus, badStatus int32
	var wg sync.WaitGroup

	wg.Add(100)
	for range 100 {
		go func() {
			defer wg.Done()
			switch code := get(); code {
			case 200:
				atomic.AddInt32(&okStatus, 1)
			case 503:
				atomic.AddInt32(&badStatus, 1)
			default:
				t.Errorf("unexpected status %d", code)
			}
		}()
	}
	wg.Wait()

	// two more calls, should pass
	assert.Equal(t, http.StatusOK, get())
	assert.Equal(t, http.StatusOK, get())

	assert.Equal(t, int32(12), calls.Load())
	assert.Equal(t, int32(10), atomic.LoadInt32(&okStatus))
	assert.Equal(t, int32(90), atomic.LoadInt32(&badStatus))
}

func TestThrottleDisabled(t *testing.T) {

	thrMw := Throttle(0)
	var calls atomic.Int32
	h := thrMw(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		time.Sleep(200 * time.Millisecond)
	}))
	get := func() int {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", http.NoBody))
		return rr.Code
	}

	var okStatus, badStatus int32
	var wg sync.WaitGroup

	wg.Add(100)
	for range 100 {
		go func() {
			defer wg.Done()
			switch code := get(); code {
			case 200:
				atomic.AddInt32(&okStatus, 1)
			case 503:
				atomic.AddInt32(&badStatus, 1)
			default:
				t.Errorf("unexpected status %d", code)
			}
		}()
	}
	wg.Wait()

	// two more calls, should pass
	assert.Equal(t, http.StatusOK, get())
	assert.Equal(t, http.StatusOK, get())

	assert.Equal(t, int32(102), calls.Load())
	assert.Equal(t, int32(100), atomic.LoadInt32(&okStatus))
	assert.Equal(t, int32(0), atomic.LoadInt32(&badStatus))
}

func TestThrottleNegativeLimit(t *testing.T) {
	var mw func(http.Handler) http.Handler
	require.NotPanics(t, func() { mw = Throttle(-1) })

	req := httptest.NewRequest("GET", "/", http.NoBody)
	rr := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })).ServeHTTP(rr, req)
	assert.Equal(t, http.StatusOK, rr.Code)
}

func TestThrottleReleasesSlotOnPanic(t *testing.T) {
	h := Throttle(1)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/panic" {
			panic("oh my!")
		}
	}))
	assert.PanicsWithValue(t, "oh my!", func() {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/panic", http.NoBody))
	})
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest("GET", "/", http.NoBody))
	assert.Equal(t, http.StatusOK, rr.Code, "the slot of the panicked request is free again")
}

func TestThrottleSharedByHandlers(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	mw := Throttle(1)
	slow := mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(entered)
		<-release
	}))
	other := mw(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	get := func(h http.Handler) int {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest("GET", "/", http.NoBody))
		return rr.Code
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		get(slow)
	}()
	<-entered
	assert.Equal(t, http.StatusServiceUnavailable, get(other), "routers wrap every route, the limit is for all of them")
	close(release)
	<-done
	assert.Equal(t, http.StatusOK, get(other))
}

func TestThrottleDisabledWraps(t *testing.T) {
	assert.IsType(t, http.HandlerFunc(nil), Throttle(0)(http.NewServeMux()), "the same type as with a limit")
	assert.NotNil(t, Throttle(0)(nil))
}
