---
worth: later
where: gzip.go:hijack
added: 2026-12-25
---
# Hijack under Gzip can lose the status and the end of the stream

Three cases, all only for a request that accepts gzip. An ordinary websocket upgrade works: `WriteHeader`
sends 101 at once, and the server's writer offers `Hijacker` directly.

- **Status lost.** `WriteHeader` with no content type waits for the first `Write` to decide about compression.
  `hijack` doesn't send that pending status, and `close` does nothing after a hijack. Tested with `CONNECT`:
  `WriteHeader(200)`, then `Hijack`; the client gets the tunnel bytes with no status line. Without gzip the
  server sends it. Fix: send a pending status before the hijack, with no compression.
- **End of the gzip stream lost.** After a compressed `Write` and `Flush`, `hijack` closes the compressor, which
  writes the end of the stream into the server's response buffer. The server's `Hijack` drops that buffer.
  Fix: flush the writer beneath after closing the compressor, and return a failed flush.
- **Hijack goes around Gzip.** Over a writer that has only `Unwrap`, `Gzip` offers no `Hijacker`, so
  `http.ResponseController` finds the server's one through `Unwrap` and `hijacked` stays false. `close` then
  calls `WriteHeader`, and the server logs "response.WriteHeader on hijacked connection" for each upgrade, as
  with `httputil.ReverseProxy`. A compressor in use loses the end of its stream too. No middleware of this
  library has only `Unwrap`. Fix: look for a `Hijacker` through `Unwrap`, as `canFlush` does for a flush, and
  hijack through `http.ResponseController`. This changes the rule for `Hijack` in the README and AGENTS.md.

The tests need a real server: `hijackStub` in `gzip_test.go` has no response buffer.

Found in the review of https://github.com/go-pkgz/rest/pull/69, which doesn't change these cases.
