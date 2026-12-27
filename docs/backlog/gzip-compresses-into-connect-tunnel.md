---
worth: later
where: gzip.go:decide
added: 2026-12-26
---
# Gzip compresses into a CONNECT tunnel after a Flush

If a `CONNECT` handler sets a compressible `Content-Type`, sends 200, calls `Flush` and then `Hijack`, the client
gets gzip bytes ahead of the tunnel data: the start of the stream from the flush, and its end from `hijack`.
Everything after the header of a successful `CONNECT` response belongs to the tunnel, so the client reads them as data.
It takes a client that accepts gzip. Without a content type or without the `Flush` the tunnel is clean.

Fix: don't compress a 2xx response to `CONNECT`, and keep compression for its error responses. `gzipResponseWriter`
doesn't know the request method, so it needs a field that `Gzip` sets. The test needs a real server, as in
`TestGzipHijackOnServer`.

It is `later` as the combination is rare and nobody has reported it. Found in the review of
https://github.com/go-pkgz/rest/pull/82. The tunnel was broken before it too: in the reproduction the client got 15
bytes of gzip, and 25 after it, as `hijack` now flushes the end of the stream.
