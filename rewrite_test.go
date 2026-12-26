package rest

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRewrite(t *testing.T) {

	rr := httptest.NewRecorder()
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Logf("%+v", r)
		assert.Equal(t, "/xyzzz/params?foo=bar", r.URL.String())
		assert.Equal(t, "/xyzzz/params", r.URL.Path)
		assert.Equal(t, "/api/v1/params", r.Header.Get("X-Original-URL"))
	})

	handler := Rewrite("/api/v1/(.*)", "/xyzzz/$1?foo=bar")(testHandler)
	req, err := http.NewRequest("GET", "/api/v1/params", http.NoBody)
	require.NoError(t, err)
	handler.ServeHTTP(rr, req)
}

func TestRewriteCleanup(t *testing.T) {

	rr := httptest.NewRecorder()
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Logf("%+v", r)
		assert.Equal(t, "/xyzzz/params?foo=bar", r.URL.String())
		assert.Equal(t, "/xyzzz/params", r.URL.Path)
		assert.Equal(t, "/api/v1/params", r.Header.Get("X-Original-URL"))
	})

	handler := Rewrite("/api/v1/(.*)", "/xyzzz/abc/../$1?foo=bar")(testHandler)
	req, err := http.NewRequest("GET", "/api/v1/params", http.NoBody)
	require.NoError(t, err)
	handler.ServeHTTP(rr, req)
}

func TestRewriteCleanupWithSlash(t *testing.T) {

	rr := httptest.NewRecorder()
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		t.Logf("%+v", r)
		assert.Equal(t, "/xyzzz/params/", r.URL.String())
		assert.Equal(t, "/xyzzz/params/", r.URL.Path)
		assert.Equal(t, "/api/v1/params/", r.Header.Get("X-Original-URL"))
	})

	handler := Rewrite("/api/v1/(.*)/", "/xyzzz/abc/../$1/")(testHandler)
	req, err := http.NewRequest("GET", "/api/v1/params/", http.NoBody)
	require.NoError(t, err)
	handler.ServeHTTP(rr, req)
}

func TestRewriteToRoot(t *testing.T) {
	for _, to := range []string{"/", "/?foo=bar", "//", "/abc/../"} {
		t.Run(to, func(t *testing.T) {
			called := false
			handler := Rewrite("^/home$", to)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				called = true
				assert.Equal(t, "/", r.URL.Path)
			}))
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest("GET", "/home", http.NoBody))
			assert.True(t, called, "status %d", rr.Code)
		})
	}
}

func TestRewrite_Target(t *testing.T) {
	const from, to = "^/sites/(.*)/settings/$", "/sites/settings/$1"
	tests := []struct {
		name, from, to, url string
		path, query         string
	}{
		{name: "url in the query", from: "^/home$", to: "/login?next=https://example.com/a", url: "/home",
			path: "/login", query: "next=https://example.com/a"},
		{name: "dot segments in the query", from: "^/home$", to: "/login?next=/a/../b", url: "/home", path: "/login", query: "next=/a/../b"},
		{name: "query ends with a slash", from: "^/home$", to: "/login?next=/a/", url: "/home", path: "/login", query: "next=/a/"},
		{name: "slash before a query with dot segments", from: "^/home$", to: "/a/?next=/b/../c/", url: "/home",
			path: "/a/", query: "next=/b/../c/"},
		{name: "path cleaned before the query", from: "^/home$", to: "/a/..//b/?x=1", url: "/home", path: "/b/", query: "x=1"},
		{name: "root path before the query", from: "^/api/(.*)$", to: "/$1?x=//", url: "/api/", path: "/", query: "x=//"},

		{name: "percent in a capture", from: from, to: to, url: "/sites/100%25/settings/", path: "/sites/settings/100%"},
		{name: "question mark in a capture", from: from, to: to, url: "/sites/a%3Fb=c/settings/", path: "/sites/settings/a?b=c"},
		{name: "hash in a capture", from: from, to: to, url: "/sites/a%23b/settings/", path: "/sites/settings/a#b"},
		{name: "line break in a capture", from: "(?s)" + from, to: to, url: "/sites/a%0Ab/settings/", path: "/sites/settings/a\nb"},
		{name: "doubly encoded capture", from: from, to: to, url: "/sites/a%2541/settings/", path: "/sites/settings/a%41"},
		{name: "doubly encoded dot segment", from: from, to: to, url: "/sites/%252e%252e/settings/", path: "/sites/settings/%2e%2e"},
		{name: "percent outside the match", from: "/old/", to: "/new/", url: "/100%25/old/50%25", path: "/100%/new/50%"},
		{name: "question mark and hash after the match", from: "^/old", to: "/new", url: "/old/a%3Fb%23c", path: "/new/a?b#c"},
		{name: "percent with several matches", from: "/([a-z%]+)(?P<opt>=)?", to: "/x$0-$1${opt}", url: "/a%25/b%25",
			path: "/x/a%-a%/x/b%-b%"},
		{name: "escaped query value in a capture", from: "^/q/(.*)$", to: "/search?$1", url: "/q/x=a%252Bb", path: "/search", query: "x=a%252Bb"},
		{name: "percent in a capture for the query", from: "^/find/(.*)$", to: "/search?q=$1", url: "/find/100%25", path: "/search", query: "q=100%25"},

		{name: "slashes in a capture", from: from, to: to, url: "/sites/a/b/settings/", path: "/sites/settings/a/b"},
		{name: "space and unicode in a capture", from: from, to: to, url: "/sites/a%20%C3%A9/settings/", path: "/sites/settings/a é"},
		{name: "dot segments in a capture", from: from, to: to, url: "/sites/../settings/", path: "/sites"},
		{name: "escape in the rule", from: "^/home$", to: "/a%20b%3Fc", url: "/home", path: "/a b?c"},
		{name: "named and optional groups", from: "^/(?P<id>[a-z]+)(/x)?$", to: "/v/${id}$2", url: "/abc", path: "/v/abc"},
		{name: "several matches", from: "/a", to: "/b", url: "/a/a/c", path: "/b/b/c"},
		{name: "query pairs in a capture", from: "^/q/(.*)$", to: "/search?$1", url: "/q/a=1&b=2", path: "/search", query: "a=1&b=2"},
		{name: "rest of the path after the query", from: "^/old", to: "/new?x=1", url: "/old/abc", path: "/new", query: "x=1/abc"},
		{name: "target with a query only", from: "^/home$", to: "?next=//a", url: "/home", path: "", query: "next=//a"},
		{name: "plus in a capture for the query", from: "^/find/(.*)$", to: "/search?q=$1", url: "/find/a+b", path: "/search", query: "q=a+b"},
		{name: "request query kept", from: "^/home$", to: "/new", url: "/home?a=b", path: "/new", query: "a=b"},
		{name: "request query replaced", from: "^/home$", to: "/new?x=1", url: "/home?a=b", path: "/new", query: "x=1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			called := false
			handler := Rewrite(tt.from, tt.to)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				called = true
				assert.Equal(t, tt.path, r.URL.Path)
				assert.Equal(t, tt.query, r.URL.RawQuery)
			}))
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest("GET", tt.url, http.NoBody))
			assert.True(t, called, "status %d", rr.Code)
		})
	}
}

func TestRewrite_EscapedPath(t *testing.T) {
	for reqURL, want := range map[string]string{
		"/old/a!b(c)":     "/new/a!b(c)",
		"/old/100%25":     "/new/100%25",
		"/old/%252e%252e": "/new/%252e%252e",
		"/old/a%3Fb":      "/new/a%3Fb",
	} {
		t.Run(reqURL, func(t *testing.T) {
			called := false
			handler := Rewrite("^/old/(.*)$", "/new/$1")(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				called = true
				assert.Equal(t, want, r.URL.EscapedPath())
			}))
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, httptest.NewRequest("GET", reqURL, http.NoBody))
			assert.True(t, called, "status %d", rr.Code)
		})
	}
}

func TestRewrite_NoMatch(t *testing.T) {
	handlerCalled := false
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		handlerCalled = true
		assert.Equal(t, "/other/path", r.URL.Path)
		assert.Empty(t, r.Header.Get("X-Original-URL"), "X-Original-URL should not be set when no rewrite")
	})

	rr := httptest.NewRecorder()
	handler := Rewrite("/api/v1/(.*)", "/xyzzz/$1")(testHandler)
	req, err := http.NewRequest("GET", "/other/path", http.NoBody)
	require.NoError(t, err)
	handler.ServeHTTP(rr, req)
	assert.True(t, handlerCalled, "handler should be called for non-matching path")
}

func TestRewrite_DoubleRewritePrevention(t *testing.T) {
	rewriteCount := 0
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		// after two rewrites in chain, path should only be rewritten once
		assert.Equal(t, "/first/params", r.URL.Path)
	})

	// first rewrite
	firstRewrite := Rewrite("/api/(.*)", "/first/$1")
	// second rewrite that would match the result of first
	secondRewrite := Rewrite("/first/(.*)", "/second/$1")

	// wrap with counter to see if second rewrite applies
	countingHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Original-URL") != "" {
			rewriteCount++
		}
		testHandler.ServeHTTP(w, r)
	})

	rr := httptest.NewRecorder()
	handler := firstRewrite(secondRewrite(countingHandler))
	req, err := http.NewRequest("GET", "/api/params", http.NoBody)
	require.NoError(t, err)
	handler.ServeHTTP(rr, req)
	// only first rewrite should be applied
	assert.Equal(t, 1, rewriteCount, "only one rewrite should be applied")
}

func TestCleanPath(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "no change needed", input: "/users/1", expected: "/users/1"},
		{name: "double slash", input: "/users//1", expected: "/users/1"},
		{name: "multiple double slashes", input: "//users////1", expected: "/users/1"},
		{name: "trailing double slash", input: "/users//", expected: "/users/"},
		{name: "root path", input: "/", expected: "/"},
		{name: "mixed", input: "//api//v1//users", expected: "/api/v1/users"},
		{name: "single trailing slash preserved", input: "/users/", expected: "/users/"},
		{name: "double slash with trailing preserved", input: "/api//v1/", expected: "/api/v1/"},
		{name: "dot segments preserved", input: "/api/../admin", expected: "/api/../admin"},
		{name: "dot segments with double slash", input: "/api//../admin", expected: "/api/../admin"},
		{name: "single dot preserved", input: "/api/./v1", expected: "/api/./v1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var resultPath string
			testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				resultPath = r.URL.Path
			})

			req := httptest.NewRequest("GET", tt.input, http.NoBody)
			rr := httptest.NewRecorder()
			CleanPath(testHandler).ServeHTTP(rr, req)
			assert.Equal(t, tt.expected, resultPath)
		})
	}
}

func TestCleanPath_EmptyPath(t *testing.T) {
	var resultPath string
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		resultPath = r.URL.Path
	})

	req := httptest.NewRequest("GET", "/", http.NoBody)
	req.URL.Path = "" // manually set empty path
	rr := httptest.NewRecorder()
	CleanPath(testHandler).ServeHTTP(rr, req)
	assert.Empty(t, resultPath, "empty path should remain empty")
}

func TestCleanPath_DoubleCleanPrevention(t *testing.T) {
	cleanCount := 0
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/users/1", r.URL.Path)
	})

	countingClean := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			cleanCount++
			CleanPath(next).ServeHTTP(w, r)
		})
	}

	req := httptest.NewRequest("GET", "/users//1", http.NoBody)
	rr := httptest.NewRecorder()
	// chain two CleanPath calls
	countingClean(countingClean(testHandler)).ServeHTTP(rr, req)
	// the first call cleans the path and sets a context flag, so the second one skips it
	assert.Equal(t, 2, cleanCount, "middleware called twice")
}

func TestStripSlashes(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "trailing slash removed", input: "/users/", expected: "/users"},
		{name: "no trailing slash", input: "/users", expected: "/users"},
		{name: "root preserved", input: "/", expected: "/"},
		{name: "deep path", input: "/api/v1/users/", expected: "/api/v1/users"},
		{name: "multiple segments", input: "/a/b/c/d/", expected: "/a/b/c/d"},
		{name: "multiple trailing slashes", input: "/users//", expected: "/users/"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var resultPath string
			testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				resultPath = r.URL.Path
			})

			req := httptest.NewRequest("GET", tt.input, http.NoBody)
			rr := httptest.NewRecorder()
			StripSlashes(testHandler).ServeHTTP(rr, req)
			assert.Equal(t, tt.expected, resultPath)
		})
	}
}

func TestStripSlashes_WithRawPath(t *testing.T) {
	var resultRawPath string
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		resultRawPath = r.URL.RawPath
	})

	req := httptest.NewRequest("GET", "/users/1/", http.NoBody)
	req.URL.RawPath = "/users%2F1/" // encoded slash in segment
	rr := httptest.NewRecorder()
	StripSlashes(testHandler).ServeHTTP(rr, req)
	// RawPath trailing slash should also be stripped
	assert.Equal(t, "/users%2F1", resultRawPath)
}

func TestCleanPath_WithRawPath(t *testing.T) {
	t.Run("rawpath only set when originally present", func(t *testing.T) {
		var resultRawPath string
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			resultRawPath = r.URL.RawPath
		})

		// request without RawPath - should NOT set RawPath after cleaning
		req := httptest.NewRequest("GET", "/users//1", http.NoBody)
		req.URL.RawPath = "" // explicitly empty
		rr := httptest.NewRecorder()
		CleanPath(testHandler).ServeHTTP(rr, req)
		assert.Empty(t, resultRawPath, "RawPath should remain empty when not originally set")
	})

	t.Run("rawpath with literal double slashes cleaned", func(t *testing.T) {
		var resultRawPath string
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			resultRawPath = r.URL.RawPath
		})

		req := httptest.NewRequest("GET", "/users//1", http.NoBody)
		req.URL.RawPath = "/users//1" // literal double slash in RawPath
		rr := httptest.NewRecorder()
		CleanPath(testHandler).ServeHTTP(rr, req)
		assert.Equal(t, "/users/1", resultRawPath, "literal double slashes in RawPath should be cleaned")
	})

	t.Run("rawpath encoding preserved", func(t *testing.T) {
		var resultRawPath string
		testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			resultRawPath = r.URL.RawPath
		})

		req := httptest.NewRequest("GET", "/files//tmp", http.NoBody)
		req.URL.RawPath = "/files//tmp%2Flog%20file" // literal // but encoded %2F and %20
		rr := httptest.NewRecorder()
		CleanPath(testHandler).ServeHTTP(rr, req)
		// literal // cleaned, but %2F and %20 preserved
		assert.Equal(t, "/files/tmp%2Flog%20file", resultRawPath, "percent-encoding should be preserved")
	})
}

func TestCleanPath_ChainedWithStripSlashes(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{name: "double slash with trailing", input: "/api//v1/", expected: "/api/v1"},
		{name: "multiple double slashes with trailing", input: "//api////v1//", expected: "/api/v1"},
		{name: "only double slashes", input: "//", expected: "/"},
		{name: "clean path only", input: "/api//v1", expected: "/api/v1"},
		{name: "strip only", input: "/api/v1/", expected: "/api/v1"},
		{name: "no changes needed", input: "/api/v1", expected: "/api/v1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var resultPath string
			testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				resultPath = r.URL.Path
			})

			req := httptest.NewRequest("GET", tt.input, http.NoBody)
			rr := httptest.NewRecorder()
			// chain: CleanPath first, then StripSlashes
			CleanPath(StripSlashes(testHandler)).ServeHTTP(rr, req)
			assert.Equal(t, tt.expected, resultPath)
		})
	}
}

func TestCleanPath_EncodedSlashes(t *testing.T) {
	// this test verifies that cleanDoubleSlashes operates on Path, not RawPath
	// URL-encoded slashes (%2F) in RawPath don't become // in Path
	var resultPath string
	testHandler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		resultPath = r.URL.Path
	})

	req := httptest.NewRequest("GET", "/api/v1/file", http.NoBody)
	req.URL.Path = "/api/v1/file"
	req.URL.RawPath = "/api/v1/file%2Fname" // %2F is encoded /
	rr := httptest.NewRecorder()
	CleanPath(testHandler).ServeHTTP(rr, req)
	assert.Equal(t, "/api/v1/file", resultPath, "Path should not be affected by encoded chars in RawPath")
}
