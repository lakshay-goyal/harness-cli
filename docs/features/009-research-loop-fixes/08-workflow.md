# Workflow · Stop the research rerun loop

Three specs, two waves. The human asked for few specs; two would make the agent spec about 500 lines (over the
~400-line task size), and splitting the loop guard out lets it run in wave 1 beside the quote check (D1728).

## Tasks

| id | slug | requirements | depends on | wave | tier | files (from 05-architecture) |
|---|---|---|---|---|---|---|
| S01 | S01-fail-soft-quote-check | R01, R02, R03, R04, R05, R07, R08, R09, R10, R11, R12, R16 | none | 1 | deep | `internal/adapters/judge_adapter_factory.go` (+ `_test.go`); `internal/models/researchmodels/claim.go`; `internal/services/research/quote_verifier_service.go` (+ `quote_verifier_service_test.go`); `internal/services/research/gap_service.go`, `gap_service_guards.go` (+ `gap_service_test.go`); `internal/apperrors/researcherrors/gap_errors.go` (+ `gap_errors_test.go`); `internal/services/research/research_facet_service_test.go` (one test); `tests/e2e/research_fail_soft_e2e_test.go` (new) |
| S02 | S02-agent-tool-failure-stop | R17, R18 | none | 1 | standard | `internal/services/agent/agent_service.go`, `agent_service_guards.go` (+ `agent_service_test.go`); `internal/assets/agent/system_prompt.md` |
| S03 | S03-honest-run-research | R06, R08, R09, R10, R11, R13, R14, R15, R16, R18, R19 | S01, S02 | 2 | deep | `internal/services/agent/agent_tools.go`; `internal/services/agent/agent_research_test.go` (new); `internal/apperrors/agenterrors/agent_errors.go` (+ `agent_errors_test.go`, new); `tests/e2e/research_loop_e2e_test.go` (new) |

Why S03 waits for both: it reads `Claim.UncheckedReason` and `ErrNoVerifiedClaims.ClaimsJudgeCouldNotCheck`
from S01, and its e2e regression (R19) needs the tool stop from S02.

Tier reasons: S01 changes a saved file format (`claims.jsonl`) and the failure semantics of a shared step (deep).
S03 guards the only wipe of paid research (deep, safety gate). S02 is new behaviour in the agent loop plus
prompt text (standard).

## Waves

wave 1: S01, S02 · wave 2: S03

File overlap check: S01 touches only `internal/adapters`, `researchmodels`, `services/research`,
`researcherrors` and one new e2e file; S02 touches only `agent_service*.go` and `system_prompt.md`. No shared file
in wave 1. S03 touches `agent_tools.go`, `agenterrors` and two new test files, none of which S01 or S02 touch.

Model per stage: deep → spec opus, review opus; standard → spec sonnet, review opus.

## Longest chain

S01 → S03 (S02 → S03 is the same length)

## Coverage

| requirement | priority | spec(s) |
|---|---|---|
| R01 | must | S01 |
| R02 | should | S01 |
| R03 | must | S01 |
| R04 | must | S01 |
| R05 | must | S01 |
| R06 | must | S03 |
| R07 | must | S01 |
| R08 | should | S01 (stop kept, progress saved); S03 (the result says the network was down) |
| R09 | must | S01 (verifier and pipeline go on), S03 (agent goes on) |
| R10 | should | S01 (block reason), S03 (result advice) |
| R11 | should | S01 (Warn line), S03 (count in the result) |
| R12 | should | S01 |
| R13 | must | S03 |
| R14 | must | S03 |
| R15 | must | S03 |
| R16 | must | S01 (facet test), S03 (retry calls RunFacets, never ResetFacets) |
| R17 | must | S02 |
| R18 | must | S02, S03 (e2e) |
| R19 | should | S03 |
| R20 | could | none: out of scope (D1717); the README notes it as a separate feature |
