# S31 quote-verifier: what was built

No command is added. S31 adds `QuoteVerifierService`, which the pipeline (S69) and `forge research` call after
`RunFacets` (S30). It checks that each claim's quote is really on the cited page (a safe web fetcher, text extraction
and quote matching), asks the isolated judge whether a found quote supports the claim, and sets each claim's
`Status`, `Confidence`, `Corroboration`, `Stale` and `CheckedAt`. The Python sidecar gains the `text.extract` capability.
Exit codes 1, 2, 9 and 10 already existed (S02).

## Files by layer
- `internal/apperrors/quote_verifier_errors.go`: `ErrPageFetchRefused` (reason constants `FetchRefused*`),
  `ErrSavingPageCache`, `ErrLoadingPageCache` (exit 1), `ErrQuoteVerificationAborted` (exit 9),
  `ErrQuoteVerificationCancelled` (exit 10).
- `internal/assets/rubrics/quote_support.md` + `internal/assets/quote_support_rubric_assets.go`: the embedded rubric
  `QuoteSupportRubric` and the verdict schema constant `QuoteSupportVerdictSchemaJSON`.
- `internal/adapters/web_fetcher.go`: `WebFetcher`, `FetchedPage`, `WebFetcherSettings`, `DefaultWebFetcherSettings`,
  `NewWebFetcher`, `Fetch` (URL check → robots → request → status/type/charset → capped body → UTF-8).
- `internal/adapters/web_fetcher_address.go`: `IsPublicAddress`, the URL check and the `net.Dialer.Control` guard.
- `internal/adapters/web_fetcher_robots.go`: `RobotsAllows` (RFC 9309) and the per-fetcher robots cache.
- `internal/adapters/text_extractor.go`: `TextExtractor`, `ExtractedText`, `NewTextExtractor` (sidecar routing + Go fallback).
- `internal/adapters/text_extractor_html.go`: `ExtractTextFromHTML`, a hand-written tag scanner that never fails.
- `internal/repositories/page_cache_repository.go`: `PageCacheRepository`, `PageCacheDirectory`, `PageCacheFileName`,
  plus `FindPageFinalURL`, `SavePageFinalURL` and `PageCacheFinalURLFileName` (review F04, see Deviations).
- `internal/services/quote_verifier_service.go`: the interface, `ClaimCheck`, `SourceCheck`, the `SourceOutcome*`
  constants, the two feature functions `VerifyClaims` and `CheckClaim`, then their helpers in call order (run start,
  claim check, source check, page cache/fetch, judge call, materials, excerpt, merge, logging).
- `internal/services/quote_verifier_service_guards.go`: input checks (R21), the usable-quote rule (R12), the strict
  verdict parser (R15) and the outcome mappings.
- `internal/services/quote_verifier_service_matching.go`: `NormalizeForMatching`, `FindQuote`, token edit distance.
- `internal/services/claim_corroboration.go`: `RegistrableDomain`, `IsLoadBearingClaim`, `DecideClaimStatus`.
- `internal/services/claim_recency.go`: `ClaimRecencyApplies`, `IsClaimStale`.
  Spec §5's `quote_verifier_service_support.go` is merged into `quote_verifier_service.go` and the guards file (D39);
  matching, corroboration and recency stay in their own files because later specs (S65) reuse them.
- `sidecars/python/forge_sidecar/text_extract.py`: `extract_text`, `handle_text_extract`, `TextExtractParamsError`,
  `MAX_EXTRACT_HTML_BYTES`. `capabilities.py` appends `Capability("text.extract", False, handle_text_extract, True)`.

## Rules
- Fetcher: only absolute `http`/`https` URLs with a host, no user info and port 80/443 (any port in test mode);
  every dialled IP must be public unicast (§4.3), checked after DNS; every redirect hop is checked again; at most
  5 redirects; 10 s dial, 10 s TLS, 15 s headers, 30 s for the whole request including the body; 5 MiB page and
  500 KiB robots caps; only 2xx `text/html`, `application/xhtml+xml`, `text/plain` in UTF-8, US-ASCII or ISO-8859-1;
  invalid UTF-8 becomes U+FFFD; `User-Agent: Forge/<version> (quote verifier)`, fixed `Accept`, no proxy, no cookies.
- Robots: fetched once per scheme + host + port per fetcher; 4xx allows all, 5xx or a redirect loop disallows all
  (remembered), a network error is returned as it is and the page is not fetched.
- Extraction: `text/plain` as is (`plain`); HTML up to 1 MiB goes to the Python sidecar when it announces
  `text.extract` (`python`); otherwise, or when the call fails or answers blank text, the Go extractor (`go`,
  `FellBack` true after a failed call). A cancelled context returns the context error. Both extractors close the
  head at the first start tag that cannot live there (anything but `html head title meta link base style script
  noscript template`), as a browser does, so a page that leaves out `</head>` and `<body>` keeps its text (review F01).
- Page cache: `research/pages/<sha256 of the normalised URL>.txt` (lower-case scheme and host, no fragment, no default
  port), and beside it `<same hash>.url` holding the final URL after redirects (written first); a present `.txt` is a
  hit; a failed fetch is not cached; each normalised URL is loaded once per run.
- Matching: typography folded on both sides; quotes split on `...`/`[...]`; segments found in order; exact first,
  then fuzzy (token similarity ≥ 0.90) only for segments of 8+ tokens; quotes with fewer than 4 or more than 200
  tokens are `quote_unusable` and never judged.
- Judge: one call per (claim text, quote, URL) per run, with the embedded rubric, the helper model, the strict schema
  and the materials `{claim, quote, source_url, page_excerpt}` (±800 characters, HTML escaping off). Only a strictly
  valid `supports` gives `supported`; any error or malformed verdict is `judge_error`. The judge is never asked about
  a quote that was not found.
- Status (§4.9): 2 supported registrable domains or a supported primary source whose final URL is `https` give
  `verified`/`high`; a load-bearing claim (`must` or a rate limit) with less is `single_source`/`medium`; any other
  supported claim is `verified`/`medium`; no supported source is `rejected` when every quote was missing or unusable,
  else `unverified`.
- Recency: platform claims and claims with pricing words are `Stale` when their newest supported (or, with none
  supported, any) published date is more than 12 months old, comparing whole days, or no date parses.
- Run stops: context done → exit 10; 3 judge failures in a row, or 5 network failures with no successful fetch → exit 9;
  page cache read/write failure → exit 1. In every case `research/claims.jsonl` is not written.
- `VerifyClaims` validates input (exit 2), loads `claims.jsonl` before any fetch, merges by id (in place; new ids
  appended in input order) and writes once with `ReplaceClaims`. `CheckClaim` never writes claims.
- Logs (service only): Info per claim (`claim_id`, `status`, `corroboration`, `stale`), Debug per source (`claim_id`,
  `host`, `outcome`, `extractor`), one Warn per abort or cancellation, Error with only an `error_code` otherwise. Page
  text, quotes, claim text and full URLs are never logged.

## Data on disk
- `research/pages/<64 hex>.txt`: exactly the extracted UTF-8 text of one page.
- `research/pages/<64 hex>.url`: exactly the URL that page was finally fetched from, after redirects.
- `research/claims.jsonl`: the S06 claim lines, now with `status`, `confidence`, `corroboration`, `stale`, `checked_at`.

## How to try it
```bash
go test ./internal/adapters/ -run 'Fetch|Robots|PublicAddress|ExtractText|TextExtractor|DefaultWebFetcher'
go test ./internal/repositories/ -run PageCache
go test ./internal/services/ -run 'QuoteVerifier|CheckClaim|VerifyClaims|NormalizeForMatching|FindQuote|RegistrableDomain|DecideClaimStatus|ClaimRecency'
cd sidecars/python && python3 -m pytest -q tests/test_text_extract.py
```

Wiring is handed to wire-wave-4 (spec §8): build `repositories.NewPageCacheRepository(forgeFileStore)`,
`adapters.NewWebFetcher(adapters.DefaultWebFetcherSettings(version.Version))`,
`adapters.NewTextExtractor(<python sidecar client or nil>)`, the judge from S18's factory, and
`services.NewQuoteVerifierService(...)` with `QuoteVerifierSettings{HelperModel: coreConfig.HelperModel}`.
The e2e rows T34 and T35 are handed to S69, which adds `forge research`.

## Deviations
- A source whose page came from the cache reports extractor `cache`. Its final URL is read from the `<hash>.url` file
  beside the text, so the primary-https rule (§4.9, Q04) gives the same answer on a rerun as on the first run (E29).
  With no `.url` file the final URL is unknown and a primary source on that page does not count (fail closed). §4.11
  caches only the text; the `.url` file and the two repository methods are added, nothing in §4 is changed (review F04).
- Blank text from the sidecar counts as a failed call: the Go extractor runs and `FellBack` is true.
- `ErrPageFetchRefused` for unsupported content has an empty `Detail` (the manifest's T06 expects it).
- Outside the Owns cell: `sidecars/python/tests/test_sidecar_host_dispatch.py` (S16). Besides the capability list
  that §9 Q11 allows, T07's hello result and T08's expectations changed: without the SDK, `text.extract` is now
  announced and answered (from a request task) instead of refused with -32001, so T08 waits for request tasks, finds
  frames by id, and still checks that the synchronous refusals for ids 2, 4 and 5 come in request order (review F05).
- The run id and the error-code log field use the use-policy feature's helpers `newPolicyRunID` and `policyErrorCode`
  (`internal/services/use_policy_service.go`), shared rather than copied. Both call sites say so; moving them to a
  neutral `run_identifier.go` is left to a later cleanup, because that file is outside S31's Owns cell (review F06).
