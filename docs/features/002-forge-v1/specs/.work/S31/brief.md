# S31 brief · quote-verifier

## Task row (08-workflow.md)
| S31 | quote-verifier | REQ-F02, REQ-SAFE06 | S06, S09, S16, S18 | 4 | deep | `int/adapters/{web_fetcher,text_extractor}*`, `int/services/{quote_verifier_service,claim_corroboration,claim_recency}*`, `int/repositories/page_cache_repository*`, `int/assets/rubrics/quote_support.md`, `int/assets/quote_support_rubric_assets.go`, `int/apperrors/quote_verifier_errors.go`, `sidecars/python/forge_sidecar/text_extract*.py`, `sidecars/python/forge_sidecar/capabilities.py` |
Plus `docs/features/002-forge-v1/built/S31-quote-verifier.md`.

## Requirement cards (02-requirements.md)
- REQ-F02 (§9.1–9.2): parallel faceted research produces cited claims.jsonl, and a separate verifier checks every quote. Build: quote fetch + match + support judge; corroboration; recency. Keep: quote-verifier tests on fixture pages.
- REQ-SAFE06 (§9.3 research risk): fetched web content is untrusted data, never instructions; a single low-credibility source can't be load-bearing. Keep: injection-fixture tests.

## Answers and decisions
- Q02 / D02: polyglot sidecars; text.extract may live in Python only; Go routes by announced capability.
- Q03 / D03: judges via codex exec, fallback to fresh Claude context with fell_back=true.
- D06: goroutines only in sidecar, adapters (process pipes), RunBounded.
- D08: helper calls (quote support) default `claude-haiku-5-5`.
- D11: research adopted improvements become decisions sourced by URL.

## Contracts rows used (06-contracts.md)
- §2 `research/claims.jsonl` writers S06 (repo), S30, S31. `research/pages/<sha256>.txt` owner S31.
- §3 exit codes 1, 2, 9, 10 (`ExitCodeDependencyUnavailable`, `ExitCodeCancelled`).
- §5 S06 `Claim`, `ClaimSource`, `ResearchRepository` (FindClaims, ReplaceClaims).
- §5 S07 `JudgeAdapter`, `JudgeRequest`, `JudgeResult`.
- §5 S09 `sidecar.Client` (Call, Capabilities, Close).
- §5 later services: `QuoteVerifierService.VerifyClaims(ctx, claims) ([]models.Claim, error)`; `WebFetcher.Fetch(ctx, url) (FetchedPage, error)`.
- §6 `text.extract` (Python only) `{html, url}` → `{text, title}`; error `-32001` capability not supported.
- 05-architecture §1 (WebFetcher in adapters), §2 (adapters never log), §4 (capability routing, helper model), §8.1, §8.2 (fail closed, untrusted text is data).
