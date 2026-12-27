---
worth: later
where: gzip.go:wrapGzipWriter
added: 2026-12-25
---
# Hijack can bypass Gzip through Unwrap

If the writer beneath has `Unwrap` but no `Hijack`, `Gzip` offers no `Hijack` either. If `http.ResponseController` finds
a `Hijacker` further down the `Unwrap` chain, it bypasses `Gzip`, and `hijacked` stays false. If the handler returns
without a status sent through `Gzip`, `close` calls `WriteHeader`, and the server logs "response.WriteHeader on hijacked connection". A
pending status and the end of a started stream are lost too. It happens only for a request that accepts gzip, and no
middleware of this library has only `Unwrap`.

Fix: look for a `Hijacker` through `Unwrap`, as `canFlush` does for a flush, and hijack through
`http.ResponseController`. This changes the rule for `Hijack` in the README and AGENTS.md. The test needs a real server,
as in `TestGzipHijackOnServer`.

Found in the review of https://github.com/go-pkgz/rest/pull/69, which doesn't change this case.
