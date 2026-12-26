---
worth: maybe
where: timeout.go:setHeaderLocked
added: 2026-12-25
---
# Timeout records 103 Early Hints as the final status

`setHeaderLocked` keeps the first status it gets and ignores the later ones, informational statuses
included. When a handler behind `Timeout` sends `103 Early Hints` and then a 404, `Timeout` sends only
the 103 and writes the body, so `net/http` adds an implicit 200. The client gets a 200 with the body
of the 404. The 500 of a `Recoverer` directly inside `Timeout` is sent, as it resets the response first.

Tested on a real server: 103 followed by 404 gives 404 without a wrapper, and 200 with `Timeout`.
`http.TimeoutHandler` of the standard library gives 200 too.

Possible fix: don't record 1xx statuses other than 101. The 103 is then dropped, as the response is
buffered until the handler returns and an early hint has no use by then.

Found in the review of https://github.com/go-pkgz/rest/pull/73, which doesn't change `Timeout`.
