---
worth: later
where: file_server.go:Open
added: 2026-12-25
---
# SPA mode hides directory listings

With both `FsOptSPA` and `FsOptListing` on, a request for a directory without an `index.html` gets the root
`index.html` and not the listing. `http.FileServer` opens the directory's `index.html` through `customFS.Open`,
which falls back to the root one in SPA mode, so the file server never reaches its listing branch. The listing
appears only when the root `index.html` is missing too. Reproduced with `/static/1/` over `testdata/root`.
Surfaced reviewing PR #68, which did not cause it.

Fix: keep the lookup of a directory's own `index.html` out of the SPA fallback when listing is on, with a test
for both options together. It changes the response for services using both, so it goes in its own PR.
