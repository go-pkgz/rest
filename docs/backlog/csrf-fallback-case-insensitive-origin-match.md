---
worth: later
where: csrf.go:Check
added: 2026-11-28
---
# CSRF fallback matches origins case-insensitively, the stdlib does not

The `!go1.25` implementation lowercases the Origin host and the request Host before comparing them, and
lowercases trusted origins in `AddTrustedOrigin` and at lookup. The Go 1.25+ stdlib compares both exactly. So
`AddTrustedOrigin("https://Admin.example.com")` works on older toolchains and stops matching after an upgrade,
and a proxy sending a mixed-case Host gets 403 on POSTs without `Sec-Fetch-Site`. The README and AGENTS.md
compatibility notes list only the bypass-pattern differences. Surfaced reviewing PR #59.

Fix: add the case-comparison difference to both notes, and tell callers to add trusted origins in lowercase.
