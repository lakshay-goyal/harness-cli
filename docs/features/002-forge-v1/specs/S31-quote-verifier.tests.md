# S31 · Quote verifier: test manifest

Written by `feature-tdd` on 2026-12-09. Rows T01–T35 come from spec §7; T36–T40 are new rows from the edge-case review
(step 2). The status is the state before any production code exists. In Go a missing type stops the whole package from
compiling, so every Go row in a package has the same compile error. The first undefined names are listed.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02 | TestIsPublicAddressRefusesPrivateAndSpecialRanges | internal/adapters/web_fetcher_test.go | red: compile (undefined: adapters.IsPublicAddress, adapters.FetchedPage …) |
| T02 | R01 | TestFetchRefusesUnsupportedURLsWithoutDialling | internal/adapters/web_fetcher_test.go | red: compile (undefined: adapters.NewWebFetcher, apperrors.FetchRefusedUnsupportedURL) |
| T03 | R02 | TestFetchRefusesLoopbackWhenTestModeIsOff, TestDefaultWebFetcherSettingsHoldTheProductionLimits | internal/adapters/web_fetcher_test.go | red: compile (undefined: adapters.DefaultWebFetcherSettings, apperrors.FetchRefusedBlockedAddress) |
| T04 | R02, R04 | TestFetchChecksEveryRedirectHop | internal/adapters/web_fetcher_test.go | red: compile (undefined: adapters.NewWebFetcher, apperrors.FetchRefusedTooManyRedirects) |
| T05 | R04 | TestFetchRefusesBodiesOverTheCap | internal/adapters/web_fetcher_test.go | red: compile (undefined: apperrors.FetchRefusedTooLarge) |
| T06 | R05 | TestFetchAcceptsOnlyTextMediaTypesAndKnownCharsets | internal/adapters/web_fetcher_test.go | red: compile (undefined: apperrors.ErrPageFetchRefused, apperrors.FetchRefusedUnsupportedContent) |
| T07 | R06 | TestFetchSendsTheNeutralUserAgentAndNoCookies | internal/adapters/web_fetcher_test.go | red: compile (undefined: adapters.NewWebFetcher) |
| T08 | R03 | TestRobotsAllowsFollowsRFC9309 | internal/adapters/web_fetcher_robots_test.go | red: compile (undefined: adapters.RobotsAllows) |
| T09 | R03 | TestFetchAppliesRobotsAndCachesItPerHost | internal/adapters/web_fetcher_robots_test.go | red: compile (undefined: adapters.NewWebFetcher, apperrors.FetchRefusedRobotsDisallowed) |
| T10 | R04 | TestFetchStopsAtTheRequestTimeout | internal/adapters/web_fetcher_test.go | red: compile (undefined: adapters.DefaultWebFetcherSettings) |
| T11 | R08 | TestExtractTextFromHTMLKeepsVisibleTextOnly | internal/adapters/text_extractor_test.go | red: compile (undefined: adapters.ExtractTextFromHTML, adapters.ExtractorGo) |
| T12 | R07 | TestTextExtractorRoutesToTheSidecarWhenAnnounced | internal/adapters/text_extractor_test.go | red: compile (undefined: adapters.NewTextExtractor, adapters.TextExtractCapability) |
| T13 | R07 | TestTextExtractorFallsBackToGo | internal/adapters/text_extractor_test.go | red: compile (undefined: adapters.NewTextExtractor, adapters.MaxSidecarExtractBytes) |
| T14 | R10 | TestPageCacheSavesAndFindsTextByNormalisedURL | internal/repositories/page_cache_repository_test.go | red: compile (undefined: PageCacheFileName, NewPageCacheRepository, PageCacheDirectory) |
| T15 | R11 | TestNormalizeForMatchingFoldsTypography | internal/services/quote_verifier_service_matching_test.go | red: compile (undefined: NormalizeForMatching) |
| T16 | R12, R13 | TestFindQuoteMatchesExactlyThenFuzzily, TestFindQuoteHandlesALongPageWithoutAMatch | internal/services/quote_verifier_service_matching_test.go | red: compile (undefined: FindQuote) |
| T17 | R17, R18 | TestRegistrableDomainAndLoadBearingRules | internal/services/claim_corroboration_test.go | red: compile (undefined: RegistrableDomain, IsLoadBearingClaim) |
| T18 | R19 | TestDecideClaimStatusFollowsTheStatusTable | internal/services/claim_corroboration_test.go | red: compile (undefined: DecideClaimStatus, SourceCheck) |
| T19 | R20 | TestClaimRecencyFlagsOldPlatformAndPricingClaims | internal/services/claim_recency_test.go | red: compile (undefined: IsClaimStale, ClaimRecencyApplies) |
| T20 | R14, R16 | TestCheckClaimJudgesAFoundQuoteWithTheFixedRubric | internal/services/quote_verifier_service_test.go | red: compile (undefined: QuoteVerifierService, NewQuoteVerifierService, assets.QuoteSupportRubric) |
| T21 | R15 | TestCheckClaimRecordsJudgeErrorForMalformedVerdicts | internal/services/quote_verifier_service_test.go | red: compile (undefined: SourceOutcomeJudgeError, ClaimCheck) |
| T22 | R16 | TestInjectedPageTextNeverReachesTheRubricOrSkipsTheQuoteCheck | internal/services/quote_verifier_service_test.go | red: compile (undefined: SourceOutcomeQuoteNotFound, assets.QuoteSupportRubric) |
| T23 | R10 | TestVerifyClaimsFetchesEachURLOnceAndReusesTheCache | internal/services/quote_verifier_service_test.go | red: compile (undefined: repositories.PageCacheDirectory, repositories.PageCacheFileName) |
| T24 | R19, R20, R23 | TestVerifyClaimsSavesMergedClaimsWithStatuses | internal/services/quote_verifier_service_test.go | red: compile (undefined: NewQuoteVerifierService) |
| T25 | R21, R22 | TestVerifyClaimsRejectsBadInputBeforeFetching | internal/services/quote_verifier_service_test.go | red: compile (undefined: NewQuoteVerifierService) |
| T26 | R23 | TestVerifyClaimsReturnsLoadErrorForCorruptClaims | internal/services/quote_verifier_service_test.go | red: compile (undefined: NewQuoteVerifierService) |
| T27 | R24 | TestVerifyClaimsStopsOnCancellationWithoutSaving | internal/services/quote_verifier_service_test.go | red: compile (undefined: apperrors.ErrQuoteVerificationCancelled) |
| T28 | R25 | TestVerifyClaimsAbortsWhenTheJudgeOrNetworkIsDown | internal/services/quote_verifier_service_test.go | red: compile (undefined: apperrors.ErrQuoteVerificationAborted) |
| T29 | R26, R23 | TestVerifyClaimsReturnsPageCacheErrorsWithoutSaving | internal/services/quote_verifier_service_test.go | red: compile (undefined: apperrors.ErrSavingPageCache, apperrors.ErrLoadingPageCache) |
| T30 | R27 | TestCheckClaimReturnsDetailWithoutWritingClaims | internal/services/quote_verifier_service_test.go | red: compile (undefined: SourceOutcomeRobotsDisallowed, adapters.ExtractorPlain) |
| T31 | R28 | TestQuoteVerifierLogsStatusesButNeverPageText | internal/services/quote_verifier_service_test.go | red: compile (undefined: NewQuoteVerifierService) |
| T32 | R09 | test_extract_text_matches_the_go_rules | sidecars/python/tests/test_text_extract.py | red: collection error (ModuleNotFoundError: No module named 'forge_sidecar.text_extract') |
| T33 | R09 | test_text_extract_handler_validates_params_and_is_announced_without_sdk | sidecars/python/tests/test_text_extract.py | red: collection error (ModuleNotFoundError: No module named 'forge_sidecar.text_extract') |
| T33 (S16 T10 expectation, Q11) | R09 | test_registry_lists_agent_capabilities_in_order | sidecars/python/tests/test_capabilities.py | red: assertion (announced_methods(True) lacks "text.extract"; announced_methods(False) == []) |
| T33 (S16 T07/T08/T09/T36/T37 expectations) | R09 | test_host_answers_hello_first_and_refuses_methods_before_it, test_host_without_sdk_announces_no_agent_capabilities, test_host_rejects_unknown_methods_ignores_notifications_and_reports_crashes, test_host_answers_a_repeated_or_unusual_hello_with_the_same_result, test_host_answers_unreadable_lines_and_keeps_serving | sidecars/python/tests/test_sidecar_host_dispatch.py | red: assertion (hello capabilities lack "text.extract"; text.extract answers -32001 instead of {text, title}) |
| T34 | R07, R09 | TestResearchVerifiesQuotesWithThePythonExtractor | tests/e2e/ (S69) | not written here: e2e handed to S69, which adds `forge research` (spec §7, §8) |
| T35 | R07 | TestResearchVerifiesQuotesWithoutPython | tests/e2e/ (S69) | not written here: e2e handed to S69 |
| T36 | R12 | TestCheckClaimMarksShortLongAndEllipsisOnlyQuotesUnusable | internal/services/quote_verifier_service_test.go | red: compile (undefined: SourceOutcomeQuoteUnusable, NewQuoteVerifierService) |
| T37 | R14 | TestVerifyClaimsJudgesTheSameClaimQuoteAndURLOnce | internal/services/quote_verifier_service_test.go | red: compile (undefined: NewQuoteVerifierService) |
| T38 | R04 | TestFetchStopsWhenTheBodyStallsAfterTheHeaders | internal/adapters/web_fetcher_test.go | red: compile (undefined: adapters.DefaultWebFetcherSettings) |
| T39 | R19 (§4.9, Q04) | TestCheckClaimCountsPrimaryOnlyWhenTheFinalURLIsHTTPS | internal/services/quote_verifier_service_test.go | red: compile (undefined: NewQuoteVerifierService) |
| T40 | R20, §4.2 run id | TestCheckClaimSendsAUTCRunIDAndUTCCheckedAt | internal/services/quote_verifier_service_test.go | red: compile (undefined: NewQuoteVerifierService) |

Proof the Go tests are only missing production code: the 8 Go test files were copied into a scratch copy of the
repo with empty stubs of the §4 names, and `go vet ./internal/adapters/ ./internal/repositories/ ./internal/services/`
passed there. The stubs were never added to the worktree.

## New rows (step 2)

| row | edge cases | source |
|---|---|---|
| T36 | E05 (4 and 200 tokens), E07 (only `...`, `......`, `[...]`, ellipsis between 3 words) | R12, §4.2 `minimumQuoteTokens`/`maximumQuoteTokens`, §4.6; D?? (ellipsis markers are not tokens) |
| T37 | E16 (same claim text + quote + URL twice in one run) | R14 "judged at most once per run" |
| T38 | E36 (body stalls after the headers) | R04 "whole request 30 s" |
| T39 | E45 (primary on `https`, `http`, `https` redirected to `http`, primary not supported) | §4.9 last paragraph, Q04 |
| T40 | E53 (run id format, UTC), E41 (`CheckedAt` UTC when the clock is not UTC) | §4.2 run id, 06-contracts.md §8, R20 |

## Edge cases folded into existing rows (step 2)

| edge case | row | what was added |
|---|---|---|
| E01, E02, E03 | T25 | spec cases + a later claim's later source + `CheckClaim` validation |
| E04 | T36 | blank, 3-token and 201-token quotes (with E05) |
| E06 | T15, T16 | CJK and emoji kept; offsets checked after CJK, emoji, `İ` and `ß` |
| E08 | T16 | out-of-order segments and a second segment only before the first |
| E09 | T16 | 10 tokens with 1 change is exactly 0.90 → found, score 0.9; 7 tokens with 1 change → not found |
| E11, E12, E15 | T11, T22 | spec cases |
| E13 | T20, T22 | claim text with `<` and `&` reaches the materials unescaped and as valid JSON; claim-text injection stays out of the rubric |
| E14 | T21 | missing field, `null` values, array, `null`, empty output, two objects, 500 vs 501 runes, whitespace around one object |
| E17 | T28 | judge fails, fails, succeeds, fails, fails → no abort |
| E18 | T27 | third judge failure arrives with a cancellation → exit 10, not 9 |
| E19 | T28 | 6 robots refusals → no abort |
| E20 | T27 | cancelled before claim 1, deadline already passed, cancelled mid-fetch |
| E21 | T27 | first claim's page cache file remains after a cancellation |
| E22, E23 | T29 | spec cases |
| E25, E26 | T23, T14 | spec cases |
| E27 | T14 | query, trailing slash, scheme and port make different cache files |
| E28 | T14, T02 | unparsable URL hashed as given; the fetcher refuses it with `unsupported_url` |
| E29 | T02 | spec cases + empty host, relative URL, blank URL |
| E30 | T03 | IPv6 loopback literal, IPv4-mapped literal, explicit port 80, IPv6 literal with another port |
| E32 | T04 | redirect chains use relative `Location` headers; 5 hops succeed, 6 fail |
| E33 | T08, T09 | UTF-8 BOM, CRLF lines; robots redirects followed; robots redirect loop → disallow all |
| E34 | T09 | a robots 503 is remembered: two pages, one robots request, both refused |
| E35 | T06 | missing Content-Type, `TEXT/HTML` with `charset="UTF-8"`, HTTP 500 |
| E37 | T05 | spec cases |
| E38, E40 | T13, T33 | 1 MiB in UTF-8 bytes with fewer runes; exactly 1 MiB still uses the sidecar (T12) and the Python handler (T33) |
| E39 | T13 | the sidecar answers empty text for real HTML → Go extractor, `FellBack` true (D??) |
| E41 | T19, T40 | `2025-13`, `2025-02-30`, newest date wins; `CheckedAt` UTC |
| E43, E44 | T17 | `1,000/day`, `5 an hour`, `2.5 … each second`; upper case + trailing dot, `localhost`, IPv6, `.com.au` |
| E46 | T24 | spec case |
| E47 | T26 | a claim line with `schema_version` 99 → `ErrLoadingResearch`, no fetch |
| E48 | T30 | spec case |
| E49 | T18 | `fetch_failed` + `quote_not_found` → `unverified`; robots + unsupported content → `unverified` |
| E50 | T31 | the log holds no quote, claim text, page text or URL path, also on the abort path |
| E52 | T14 | page cache on a `LocalFileStore` in a folder whose name has spaces |

## Edge cases out of scope (step 2)

| edge case | reason |
|---|---|
| E10 (5 MiB fuzzy timing) | A timing test would be flaky. The cost is bounded by `maximumFuzzyCandidates` and the multiset prefilter (§4.6); T16's long-page case proves a large miss still returns. |
| E09 (exactly 8 tokens) | Not observable: with 8 or 9 tokens, one changed word already falls below 0.90, so "fuzzy allowed" and "exact only" give the same answer. |
| E24 (empty cache file) | R10 makes a present cache file a hit, and §4.11 says the file holds exactly the extracted text. Treating an empty file as a miss would change the spec. An unreadable file is covered by T29. |
| E28 (IDN host), E44 (host with a port, IDN) | §4.8 works on labels as given and the service passes `url.Hostname()`. Punycode handling is not in the spec. |
| E30 (decimal or octal IP such as `http://2130706433/`, trailing-dot host) | These need a DNS or `getaddrinfo` lookup, and Go tests never use the network. The `Dialer.Control` check (R02) sees the resolved IP whatever the spelling. |
| E31 (DNS rebinding, several A records) | No resolver seam in the §4.1 contract. `Dialer.Control` checks every dialled address (D05). |
| E33 (a rule line cut at exactly 500 KiB) | T09 proves the cap. Where a cut line falls is not specified. |
| E42 (`cost` inside `costume`) | Q10 accepts over-inclusive substring matching as the fail-closed default. |
| E50 (URLs inside error messages) | Errors are not logs. §4.12 puts the URL in error messages on purpose, and `ErrPageFetchRefused` never reaches the CLI. |
| E51 (unknown Level/Facet/Status, empty HelperModel) | Claim shape belongs to S06/S30. An unknown level is simply not `must`, which T17 already covers. HelperModel always has a default (D04, wiring). |
