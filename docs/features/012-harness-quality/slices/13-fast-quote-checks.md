# Slice 13: fast quote checks, progress

Ledger: S04-006, 014, 039 to 048, 050, 051, 057, 059, 064 to 066, 069, 072 to 079 (S04-049 moved to slice 28 by D127; 067/068 stay slice 29).
Spec: S04 Part B steps 4 and 5 ("Check quotes fast", "Show progress as it happens"), tests. Decisions: suggested answer "facts found by quote only may not support a must rule" = no; D124: the S08 events from slices 2a/2b (progress, model_call, live research sink) satisfy S04-050/051/066/078; verify no silence >15s. Depends on slice 2a/2b events.

## Facts (base: integration after slice 2; check lines again)
- Quote verification: `internal/services/research/quote_verifier_service.go` `VerifyClaims` loops claims sequentially (`:123-171`), `checkClaim` `:210-258`, `checkSource` `:262-313` (quote usable -> load page -> FindQuote -> judge -> outcome), `judgeQuoteSupport` `:392-449`, single `askJudge` `:422-450`, materials `:86-92`; memo maps `run.pages`, `run.judgedSources`.
- Matching: `internal/services/research/quote_verifier_service_matching.go:52-88` `FindQuote` splits on `...` / `[...]` in order; exact then fuzzy for >=8 tokens; score returned; 0.90 threshold; no out-of-order parts or <4-word exact rule.
- Status: `internal/services/research/claim_corroboration.go:77-100` `DecideClaimStatus` (verified/single_source/unverified/rejected; load-bearing must/rate limit; primary https; domains); source outcomes `quote_verifier_service.go:25-35`.
- Claim data/schema: `internal/models/researchmodels/claim.go:48-71` `Claim` (ID, Facet, Claim, Level, Sources, Corroboration, Confidence, AppliesTo, Status, CheckedAt, Stale, UncheckedReason) and `ClaimSource`; `internal/assets/schemas/facet_claims.schema.json` (`claim`, `level`, `sources`, `applies_to`); guard `research_facet_service_guards.go:304-345` `checkFacetClaimsOutput`/`CheckFacetClaim`; `toFacetClaims` in `research_facet_service.go`; `types.FacetClaimOutput`/`FacetSourceOutput` in `internal/types/services_research.go:58-64`; types `ClaimCheck` `:91-96`, `SourceCheck` `:99-107`.
- Research events today (after slices 2a/2b): `EventSink`/event types `internal/types/adapters_event_adapters.go` (progress, model_call, phase_started/finished etc.), `EventLogService` single writer; facet workers share live sink; judge adapter event-emitting wrapper exists (`event_emitting_judge_adapter`).
- Tests: `tests/internal/services/research/quote_verifier_service_*_test.go`, `quote_verifier_service_matching_test.go`, `claim_corroboration_test.go`, `research_facet_service_*_test.go`, e2e research/verify tests. `shared.RunBounded` in `internal/services/shared`.

## Behaviour
1. Claims carry `fact` (close to page words, checked) and `meaning` (advice for this project, NOT checked for quote/support). Only fact is matched/judged/verified; meaning never enters a must rule. Update facet schema/guards/prompt and all readers (with migration or old field compatibility if needed).
2. `FindQuote`: allow quote parts in any order (all must be on the SAME page); every part matches exactly when under 4 words, fuzzily (>=0.90) when long enough; a missing part fails; keep match score for weak matches visible. Update matching tests.
3. Judge only `must` facts and facts containing a number. Other facts with a found quote are marked `quote_checked` (visible weaker proof), never `verified`; facts from unverified/unusable sources never pass as verified. Update `DecideClaimStatus` + tests. A `quote_checked` fact may not satisfy a `must` rule/load-bearing requirement (answer no, S04-059).
4. Batch judge: send up to 10 facts in one judge call, at most 3 judge calls at a time via `shared.RunBounded`; a batch answer with missing or extra ids is refused and retried one by one; save after each batch so a stop loses nothing.
5. 3-minute limit for the whole check step: unchecked facts stay `unverified`; user is told how many are unverified; a hanging judge ends at the limit and checked facts are saved. Cancel stops cleanly.
6. Progress: emit S08 `progress` and `model_call` events from each worker directly through a serialising sink (no held-back buffer), with different times while research runs; no silence longer than 15 s (heartbeat slices 2a/2b cover transport). Judge adapter never discards its sink. S04-050/051/066/069/078 are proven here by tests against the slice 2 code.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | fact vs meaning: only fact checked, meaning ignored; old data/readers still work |
| T2 | FindQuote out-of-order parts pass, missing part fails, parts <4 words exact, same-page rule, score kept; fuzzy still works |
| T3 | Judge called only for must/numeric; quote_checked status marked and visible; quote_checked never verified and never satisfies must; unverified sources never verified; DecideClaimStatus table |
| T4 | Batch up to 10, max 3 concurrent (race), missing/extra ids refused and retried one by one; save after each batch on stop |
| T5 | 3-minute limit with fake clock: hanging judge ends, unchecked facts unverified, count told to user, checked saved |
| T6 | Live progress/model_call events from workers with different times; judge events not discarded; no >15s silence |
| T7 | Research + checking under 3 minutes / start time; existing e2e research paths pass |

## Out of scope
Template/cache steps 1,2,3,6 (slice 29), read_page (slice 28), heartbeats/transport internals (slice 2), search plan (slice 28).
