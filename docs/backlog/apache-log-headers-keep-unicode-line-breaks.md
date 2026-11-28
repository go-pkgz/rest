---
worth: later
where: logger/logger.go:formatApacheCombined
added: 2026-11-28
---
# Apache Combined log writes Referer and User-Agent with Unicode line breaks intact

`formatApacheCombined` writes the `Referer` and `User-Agent` headers into the record as received. net/http
rejects CR, LF, VT and FF in header values but accepts bytes 0x80 and up, so NEL, U+2028 and U+2029 reach the
log. A client sending `User-Agent: x<U+2028>[ERROR] forged` gets a second record in any viewer that honors
Unicode line separators. Plain terminals and LF-based log shippers do not split on them, which is why it is
`later`.

The URL, body and trace ID already go through `lineBreaks.Replace`. The fix is the same call on both headers,
plus the `p.user` and `subjFn` values in `formatDefault` and `formatApacheCombined`, which come from consumer
callbacks that often echo request data. Surfaced reviewing PR #60, which made the `errDetailsMsg` record
single-line.
