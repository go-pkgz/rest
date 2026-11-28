---
worth: yes
where: README.md
added: 2026-11-28
---
# Profiler README omits the stdlib handlers on DefaultServeMux

`profiler.go` imports `net/http/pprof` and `expvar`, whose `init` functions register `/debug/pprof/*` and
`/debug/vars` on `http.DefaultServeMux`. So any program importing rest exposes them whenever it serves
`DefaultServeMux` (including a server with a nil Handler), and a restricted `rest.Profiler(...)` mounted under
`/debug/` on that mux is bypassed for those paths, since the more specific stdlib patterns win. The README
example uses its own `http.NewServeMux()`, which is safe, but never says why. Surfaced reviewing PR #59.

Fix: one sentence in the README Profiler section: importing rest registers the stdlib debug handlers on
`http.DefaultServeMux`, so serve a mux of your own, never `DefaultServeMux` or a nil Handler.
