# S31 cases

## EARS (summary; full list in the spec §2)
R01 fetch safety (scheme, address, port) · R02 robots · R03 timeouts/size/redirects · R04 content type/charset · R05 user agent · R06 cache · R07 extraction routing + fallback · R08 Python text.extract · R09 normalization · R10 exact/fuzzy/ellipsis · R11 quote length bounds · R12 support judgement · R13 strict verdict · R14 injection · R15 corroboration · R16 load-bearing · R17 status table · R18 confidence · R19 recency · R20 persistence/merge · R21 input validation · R22 cancellation · R23 infra abort · R24 CheckClaim detail · R25 logging without page text.

## Edge cases (edge-case-finder checklist)
- empty claims list → no fetch, no write. Blank/duplicate id → exit 2.
- claim with zero sources → rejected. Source with blank quote → quote_unusable.
- unicode: curly quotes, NBSP, em dash, zero-width space, soft hyphen in page and quote.
- very long quote (> 200 tokens) / very short (< 4 tokens).
- page > 5 MiB; robots > 500 KiB; 6 redirects; redirect to file:// or to 127.0.0.1.
- robots 404 → allowed; robots 503 → disallowed; robots unreachable → disallowed.
- content type application/pdf; charset shift_jis; invalid UTF-8 bytes.
- sidecar lacks text.extract; sidecar returns error; sidecar nil; html > 1 MiB.
- same URL cited by two claims → one fetch (cache).
- cache write fails (FailingFileStore) → typed error exit 1, claims not saved.
- judge returns extra field / wrong enum / trailing text → judge_error.
- judge errors 3 times in a row → abort exit 9. Every fetch fails with network errors 5 times and none succeeded → abort exit 9.
- ctx cancelled mid-run → exit 10, claims.jsonl unchanged.
- Published "2025-11" vs "2025-11-27" vs "" vs "last year" with fixed clock 2026-11-28.
- two sources on developer.x.com and help.x.com → one domain; same text syndicated on two domains → one.
- injection text in page (not quote) → rejected; injection beside the quote → judge decides, rubric unchanged.
- quote only inside <script> → not found.
- run twice → second run uses the cache, same statuses (idempotent).

## Test plan order
adapters (address, robots, fetch, extractor) → repository → matching → corroboration → recency → judge → status → service orchestration → errors → python.

## Open questions (safe defaults)
- Q01 HTTP proxies → no proxy (Transport.Proxy nil).
- Q02 PDF pages → unsupported_content (unverified).
- Q03 unknown published date on platform/pricing claim → stale (fail closed).
- Q04 trust of ClaimSource.Primary → trusted only when that source is itself supported and https.
- Q05 S16 capability registry shape → follow S16 §4.
- Q06 sidecar max frame → send ≤ 1 MiB html to the sidecar; larger uses Go.
- Q07 confidence mapping owned by verifier → yes (high/medium/low table).
- Q08 judge model for quote support → FORGE_HELPER_MODEL passed as JudgeRequest.Model; S18 decides how codex treats it.
- Q09 verdict schema location → Go raw-string constant in the owned assets file (no owned schema file).
- Q10 FindClaims on a missing file → treat fs.ErrNotExist as empty.
