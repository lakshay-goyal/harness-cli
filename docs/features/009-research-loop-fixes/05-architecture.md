# Architecture · Stop the research rerun loop

Binding for the specs. Base code: the working tree on 2026-12-13, including the uncommitted feature-008 changes
(D1718); line numbers below are from that tree.

## System map

```mermaid
flowchart TB
  subgraph agent["internal/services/agent (changed)"]
    tools["agent_tools.go<br/>runResearch: honest result, from_scratch confirm"]
    service["agent_service.go + _guards.go<br/>repeated tool failure stop"]
    prompt["assets/agent/system_prompt.md<br/>no-repeat rules"]
  end
  subgraph research["internal/services/research (changed)"]
    verifier["quote_verifier_service.go<br/>fail-soft, save per claim"]
    gaps["gap_service.go + _guards.go<br/>judge-failure block reason"]
  end
  pipeline["internal/services/pipeline<br/>(unchanged code)"]
  factory["internal/adapters/judge_adapter_factory.go<br/>codex gets no model (changed)"]
  model["models/researchmodels/claim.go<br/>+ unchecked_reason (changed)"]
  errorsResearch["apperrors/researcherrors/gap_errors.go (changed)"]
  errorsAgent["apperrors/agenterrors/agent_errors.go (changed)"]
  tools --> verifier
  tools --> gaps
  pipeline --> verifier
  pipeline --> gaps
  verifier --> factory
  verifier --> model
  gaps --> errorsResearch
  tools --> errorsAgent
  classDef changed fill:#fff3cd,stroke:#b58900;
  class tools,service,prompt,verifier,gaps,factory,model,errorsResearch,errorsAgent changed;
```

No new package, no new dependency, no change to `internal/app/app.go` or `internal/cli/root_command.go`.

## Layer by layer

| layer | new files | changed files | why (requirements) |
|---|---|---|---|
| adapters (factory) | — | `internal/adapters/judge_adapter_factory.go` | codex is asked with `Model` cleared; the core fallback keeps the caller's model (R01, R02, D1709, D1722) |
| models | — | `internal/models/researchmodels/claim.go` | optional `UncheckedReason` + constant `ClaimUncheckedReasonJudgeError` (R04, D1711, D1719) |
| errors | — | `internal/apperrors/researcherrors/gap_errors.go` | `ErrNoVerifiedClaims` carries the judge-failure count and says so (R10, D1716) |
| errors | — | `internal/apperrors/agenterrors/agent_errors.go` | new `ErrResearchStepFailed` (R13, R14, D1726) |
| services/research | — | `quote_verifier_service.go` | fail-soft judge, judge stop after 3 in a row, save after each claim, one Warn line with the count (R04, R05, R07, R08, R09, R11, R12, D1710, D1712, D1715, D1723, D1724) |
| services/research | — | `gap_service.go`, `gap_service_guards.go` | the zero-verified guard counts claims with `judge_error` and blocks with the judge reason (R10, D1716) |
| services/agent | — | `agent_tools.go` | `runResearch` returns a step report or `ErrResearchStepFailed`; `from_scratch` asks the person first (R06, R09, R13, R14, R15, R16, D1713, D1727) |
| services/agent | — | `agent_service.go`, `agent_service_guards.go` | per-turn failure count per tool; a third call after two failures is not run (R18, D1714, D1721) |
| assets | — | `internal/assets/agent/system_prompt.md` | never re-run a step with results; stop after a tool fails twice; never `from_scratch` to recover (R17, R18) |
| services/pipeline | — | none | fail-soft lives in the verifier, so `forge research/new/resume/exec` go on to the gap analysis unchanged (R09, R12, D1725) |
| tests | `tests/e2e/research_fail_soft_e2e_test.go`, `tests/e2e/research_loop_e2e_test.go`, `internal/services/agent/agent_research_test.go`, `internal/apperrors/agenterrors/agent_errors_test.go` | the matching `_test.go` of every changed file | R12, R19 and every unit test |

## Interfaces

No interface changes signature. Changed doc comment only:

```go
// QuoteVerifierService (internal/services/research/quote_verifier_service.go:50) — unchanged signatures.
type QuoteVerifierService interface {
	// VerifyClaims checks every claim, saves each one to research/claims.jsonl as soon as it is checked, and
	// returns the checked claims in input order. A judge failure only marks its claim (unchecked_reason
	// judge_error); only a cancel, the network stop or a storage error return an error.
	VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error)
	CheckClaim(ctx context.Context, claim researchmodels.Claim) (ClaimCheck, error)
}
```

New and changed types (the specs' section 4 holds the exact shapes):

```go
// researchmodels
const ClaimUncheckedReasonJudgeError = "judge_error"
// Claim gains: UncheckedReason string `json:"unchecked_reason,omitempty"` (after Stale, before SchemaVersion)

// researcherrors
type ErrNoVerifiedClaims struct{ ClaimsJudgeCouldNotCheck int }
func NewErrNoVerifiedClaimsAfterJudgeFailures(claimsJudgeCouldNotCheck int) error // NewErrNoVerifiedClaims() stays

// agenterrors
type ErrResearchStepFailed struct {
	FacetsDone  bool
	ClaimsSaved int
	FailedStep  string // "research facets", "quote check" or "gap analysis"
	Advice      string
	Err         error
}
func NewErrResearchStepFailed(facetsDone bool, claimsSaved int, failedStep string, advice string, err error) error
```

## Patterns used

- **Adapter** (existing `fallbackJudgeAdapter`): the codex-specific rule "no model" stays next to the code that
  knows it is talking to codex.
- **Guard clause**: `guardHasVerifiedGapClaims` and a new `guardToolMayRunAgain` keep the rules out of the
  feature functions.
- Nothing new.

## Data & files

| file | change | schema version | migration |
|---|---|---|---|
| `.forge/research/claims.jsonl` | one optional field `unchecked_reason` per line; rewritten (atomically) after every checked claim instead of once at the end | stays 1 (D1719) | none: old lines have no field and read as "" |
| `.forge/state.json` | research block reason may now read "the judge could not check the claims" | unchanged | none |
| `.forge/research/facets.json`, `pages/` | unchanged | — | — |

## Errors & exit codes

| error | code | exit | change |
|---|---|---|---|
| `ErrQuoteVerificationAborted` | `quote_verification_aborted` | 9 | now only for the network stop and a run-id failure; no longer for the judge |
| `ErrNoVerifiedClaims` | `no_verified_claims` | 7 | new field and a message naming the judge when the count is > 0 |
| `ErrResearchStepFailed` (new) | `research_step_failed` | the cause's exit code (`sharederrors.ExitCodeFor`) | only seen by the agent as a tool error |
| none for the repeated-tool stop | — | — | it is a tool result text, not an error |

No new exit code; `docs/architecture/errors-and-validation.md` needs no new row.

## Reuse

- `ResearchRepository.ReplaceClaims` — atomic rewrite, used per claim (`internal/repositories/researchrepositories/research_repository.go:84-91`).
- `mergeCheckedClaims` — merges checked into saved by id (`internal/services/research/quote_verifier_service.go:469-486`).
- `SourceOutcomeJudgeError` and `DecideClaimStatus` already give `unverified` for a judge failure (`quote_verifier_service.go:32`, `claim_corroboration.go:76-83`).
- The retry filter "blank or unverified" in both callers (`agent_tools.go:193-210`, `pipeline_service.go:476-492`).
- `RunFacets` returns early with no researcher call when every facet is done (`research_facet_service.go:193-196`).
- `sharedmodels.Question` confirm kind and `prompter.Ask`, as `signIntent` does (`agent_tools.go:141-159`).
- `sharederrors.ExitCodeFor` (`internal/apperrors/sharederrors/exit_codes.go:20-32`).
- e2e helpers `waveNineResearchProject`, `waveNineResearchScript`, `waveNineGapAnswers` (`tests/e2e/wave_09_e2e_test.go:62,379,388`) and `saveE2EOpenRouterKey`, `runForgeWithEnvironment` (`tests/e2e/agent_session_e2e_test.go`).

## Boundaries

- Do not touch `internal/app/app.go`, `helperModelName`, the use policy or `internal/config/*` (R03, D1709).
- Do not touch `internal/adapters/judgeadapters/codex_judge_adapter.go`: codex still supports `--model` for a
  caller that sets one through another path; only the fallback adapter stops passing it.
- Do not change `pipeline_service.go`; `forge research` still starts over on purpose (002 R11).
- Do not add a spend cap (D1717) or a new setting such as `FORGE_JUDGE_MODEL` (D1709).
- Do not change `agent_toolbox.go` or the 008 parts of `agent_tools.go` (`startProject`, `askUser`).

## Risks

- Spec review through codex changes from `--model claude-sonnet-5-5` (which codex cannot serve either) to the
  codex default (`spec_review_service.go:76-81,114`, `profiles/spec_reviewer.yaml:4`). This is the same bug
  fixed; noted in the RFC.
- Saving after every claim rewrites `claims.jsonl` N times (about 100 claims, a few KB each): cheap, and each
  write is atomic.
- A broken judge now yields `exit 0` with a warning for the pipeline when at least one claim was verified
  (D1715); scripts that relied on exit 9 for judge trouble no longer see it.
- The repeated-tool stop may refuse a legitimate third `read_project_file` after two refusals in one turn;
  the agent is told why, and the person's next message resets it (D1721).
