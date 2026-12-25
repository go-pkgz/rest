---
worth: later
where: csrf.go:Check
added: 2026-11-28
---
# CSRF fallback matches origins case-insensitively, the stdlib does not

The `!go1.25` implementation lowercases the Origin host and the request Host before comparing them, and
lowercases trusted origins in `AddTrustedOrigin` and at lookup. The Go 1.25+ stdlib compares both exactly. So
after an upgrade a POST without `Sec-Fetch-Site` gets 403 when its Origin and Host differ only in case, such as when
a proxy sends a mixed-case Host. A mixed-case Origin also doesn't match a trusted origin any more, because
`AddTrustedOrigin` lowercases its argument on both. The README and AGENTS.md compatibility notes list only the
bypass-pattern differences. Surfaced reviewing PR #59.

Fix: add the case-comparison difference to both notes.
