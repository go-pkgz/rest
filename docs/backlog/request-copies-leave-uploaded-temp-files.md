---
worth: maybe
added: 2026-12-25
---
# Uploaded temp files stay on disk behind middlewares that copy the request

`ParseMultipartForm` stores large uploads in temp files and keeps them in `r.MultipartForm`. `net/http`
removes them after the handler returns, but only through the request it created. A middleware that passes
`r.WithContext(...)` gives the handler a copy, so the original request has no `MultipartForm` and the files
stay.

The copies are in `trace.go:Trace`, `timeout.go:Timeout`, `basic_auth.go` (`BasicAuth` and the variants with a
prompt), and in `rewrite.go` for `Rewrite` and `CleanPath` when they change the path. The cleanup in
`Recoverer` has the same gap: with a copying middleware inside it, its request has no `MultipartForm` either.

Tested on a real server with a 12 MB upload: one file left behind each of `Trace`, `Timeout` and
`BasicAuthWithUserPasswd`, none without a middleware.

To decide first: who removes the files. Each copying middleware could call `RemoveAll` on its copy after the
handler returns, or set `MultipartForm` of the request it got to that of the copy. Under `Timeout` the handler can
still read the files after the 504, so there the cleanup has to wait for the handler. Until then a handler that
takes uploads can do `defer r.MultipartForm.RemoveAll()` itself.

Found in the review of https://github.com/go-pkgz/rest/pull/71, which doesn't change these middlewares.
