---
worth: later
where: internal/urlmask/urlmask.go:Decoded
added: 2026-12-25
---
# a plus sign in a URL path is logged as a space

The request logger and `errDetailsMsg` in `httperrors.go` use `urlmask.Decoded`, which runs `url.QueryUnescape` over
the whole URL, and in query rules `+` means a space. In a path it is a plain `+`, so a request for `/users/alice+work`
is logged as `/users/alice work`, the same as `/users/alice%20work`, and a search for the real path misses the line.
`Recoverer` doesn't decode the URL and logs it right.

Fix: decode the path with `url.PathUnescape` and only the query with `url.QueryUnescape` in `urlmask.Decoded`. Keep the
line break replacement after it, and log the whole URL as it is when either part can't be decoded, as now. It changes
the logged paths where a literal `+` becomes a space today, and nobody has reported it, which is why it is `later`.
Surfaced reviewing PR #66.
