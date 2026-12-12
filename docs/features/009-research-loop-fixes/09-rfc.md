# RFC · Stop the research rerun loop (feature 009)

Status: **approved** by the human on 2026-12-13 (RFC gate). Build waits for feature 008 to be committed (D1718).

## Summary

On 2026-12-13 one project ran research three times: $13.75 spent against a $2/month budget, and 96 claims were
left `unverified`. There were three causes.

1. **Wrong judge model.** The quote check asks codex to judge with the person's login model, which codex cannot run, so every judge call failed (C01–C04).
2. **Quote check fails hard.** After three judge failures in a row the quote check stops with exit 9, and because nothing is saved until the end, every check is lost (C05, C06).
3. **Agent wipes and reruns.** `run_research` returns a bare error, and the agent "recovered" by calling it with `from_scratch`, which wiped the paid research. Its prompt suggests "calling an earlier phase again", and no limit applies (C12, C13, C16, C17).

This RFC fixes all three:

- codex gets no `--model`;
- the quote check becomes fail-soft and saves each claim as soon as it is checked;
- `run_research` says what is done, what failed and how to retry without starting over;
- `from_scratch` needs the person's yes in the terminal;
- Forge refuses a tool that already failed twice in a row in the same turn.

## Architecture

There is no new package, dependency, command, flag or exit code, and `internal/app/app.go` does not change.

```mermaid
flowchart TB
  person([person]) --> agent["forge agent loop<br/>agent_service.go<br/>NEW: stop after 2 failures of one tool"]
  agent --> tool["run_research<br/>agent_tools.go<br/>NEW: confirm from_scratch, honest result"]
  cmd["forge research / new / resume / exec<br/>pipeline (unchanged)"] --> verifier
  tool --> facets["RunFacets (unchanged:<br/>no researcher call when all done)"]
  tool --> verifier["quote verifier<br/>NEW: fail-soft, save per claim"]
  tool --> gaps["gap analysis<br/>NEW: names the judge when it failed"]
  cmd --> gaps
  verifier --> fallback["fallback judge factory<br/>NEW: codex gets no model"]
  fallback --> codex["codex CLI (its own default model)"]
  fallback --> core["core judge (helper model, as today)"]
  verifier --> claims[(".forge/research/claims.jsonl")]
```

### Key flow: one quote check after the fix

```mermaid
sequenceDiagram
  participant T as run_research or pipeline
  participant Q as VerifyClaims
  participant J as fallback judge
  participant R as claims.jsonl
  T->>Q: claims with no status or unverified
  loop each claim
    alt fewer than 3 judge failures in a row
      Q->>J: Judge (codex without --model)
      J-->>Q: verdict, or error (source = judge_error)
    else judge stopped
      Note over Q: pages still matched; a source that needs the judge = judge_error, no call
    end
    Q->>R: ReplaceClaims (saved claims + every claim checked so far)
  end
  Q-->>T: checked claims, no error; one Warn line with the count
  T->>T: gap analysis on verified claims (blocks with exit 7 naming the judge if none)
```

A cancel (exit 10) and the network stop (exit 9) still end the run, but every claim checked before them is
already saved.

## Data & files

| file | change | schema version | migration |
|---|---|---|---|
| `.forge/research/claims.jsonl` | New optional key `"unchecked_reason":"judge_error"` after `"stale"`. It is set only when a claim ends `unverified` and at least one source had a judge error, and cleared when a later check gets an answer. The file is rewritten atomically after every checked claim (C08). | stays 1 (D1719) | None. Old lines read as `""`. Older Forge builds ignore the key because claim lines are decoded with plain `json.Unmarshal` (C09). |
| `.forge/state.json` | Research may be blocked with the new reason `no verified claims: the judge could not check the claims` | unchanged | none |

Model change (`internal/models/researchmodels/claim.go`):
```go
const ClaimUncheckedReasonJudgeError = "judge_error"
// Claim gains, after Stale and before SchemaVersion:
UncheckedReason string `json:"unchecked_reason,omitempty"`
```

## Contracts

| command | change | exit codes |
|---|---|---|
| `forge research`, `forge new`, `forge resume`, `forge exec` | When the judge could not check some claims, research goes on to the gap analysis. stderr gets one line: `level=WARN msg="claims left unverified because the judge failed" claims=<K> judge_stopped=<bool>` | **0 (or the gate's code) where it was 9** when at least one claim is verified; 7 when none is verified (new message); 9 only for the network stop; 10 on cancel |
| `forge`, `forge -p`: tool `run_research` | On success it returns `{"facets_done","claims_saved","claims_the_judge_could_not_check","gap_analysis","next"}`. On failure it returns `error: research facets are done and N claims are saved; the <step> failed: <cause>. <advice>`. `from_scratch` asks the person `Forget all research (N claims) and start again? …` (id `agent.research_from_scratch`, default "no"); a "no" changes nothing. | unchanged |
| `forge`, `forge -p`: agent loop | A third call of a tool whose last two results in this turn were errors is not run. Its result is `not run: <tool> failed twice in a row in this turn; stop calling tools, explain both failures to the person and wait for their reply`. The person's next message resets the count. | unchanged |

New and changed Go types (the specs' section 4 holds the full signatures):

```go
// apperrors/researcherrors/gap_errors.go
type ErrNoVerifiedClaims struct{ ClaimsJudgeCouldNotCheck int } // exit 7, code no_verified_claims (unchanged)
func NewErrNoVerifiedClaimsAfterJudgeFailures(claimsJudgeCouldNotCheck int) error

// apperrors/agenterrors/agent_errors.go
type ErrResearchStepFailed struct { FacetsDone bool; ClaimsSaved int; FailedStep, Advice string; Err error }
// exit code = the cause's (sharederrors.ExitCodeFor), code research_step_failed

// QuoteVerifierService.VerifyClaims: same signature. The doc changes: it saves each claim when checked,
// and only a cancel, the network stop or a storage error return an error.
```

The system prompt (`internal/assets/agent/system_prompt.md:32-33`) loses "for example by calling an earlier phase again".
It gains these rules:

- retry only the way a failed result says;
- never re-run a step that already produced results unless the person asks or a failed result says to retry;
- never use `from_scratch` to recover;
- stop and explain after the same tool fails twice;
- when the person says move on, do it.

## Build flow

| spec | title | wave | tier | depends on | files |
|---|---|---|---|---|---|
| S01 | Fail-soft quote check with a judge model codex can run | 1 | deep | none | `adapters/judge_adapter_factory.go`, `researchmodels/claim.go`, `research/quote_verifier_service.go`, `research/gap_service.go`, `research/gap_service_guards.go`, `researcherrors/gap_errors.go` (+ tests), new `tests/e2e/research_fail_soft_e2e_test.go` |
| S02 | The agent stops after the same tool fails twice | 1 | standard | none | `agent/agent_service.go`, `agent/agent_service_guards.go`, `assets/agent/system_prompt.md` (+ `agent_service_test.go`) |
| S03 | An honest `run_research` result and a confirmed `from_scratch` | 2 | deep | S01, S02 | `agent/agent_tools.go`, `agenterrors/agent_errors.go`, new `agent/agent_research_test.go`, new `agenterrors/agent_errors_test.go`, new `tests/e2e/research_loop_e2e_test.go` |

- S01 and S02 share no file and can be built in parallel.
- The longest chain is S01 → S03.
- Release gate: `make verify` is green.
- Precondition: the uncommitted feature-008 changes (`agent_tools.go`, `agent_toolbox.go`, `system_prompt.md`, `app.go` and the intake files) are committed first. The specs build on that working tree (D1718).

**Test plan.** Each spec writes its tests first (TDD order in its section 7). The key proofs:

**S01**
- The factory unit test sees a codex command line without `--model`, while the core fallback keeps the model.
- Quote-verifier unit tests cover:
  - one failure marks only its claim;
  - 3 failures stop the judge with no 4th call, and a missing quote is still rejected after that;
  - one `claims.jsonl` write per claim;
  - cancel, network stop and a failed save keep the earlier claims;
  - exactly one Warn line.
- Gap unit tests cover the judge block reason and message.
- A facet test shows a second `RunFacets` makes no researcher call.
- Two e2e runs of `forge research` with the scripted judge:
  - the judge fails for one claim: exit 0 and `judge_error` saved;
  - the judge always fails: exit 7, the message names the judge, every claim saved.

**S02**
- Prompt-text tests.
- Agent-loop tests for the twice-failed refusal:
  - per-tool counting, with a reset on success;
  - a reset on a new turn;
  - the cancel and step-limit tests stay green.

**S03**
- Tool tests with fakes:
  - `from_scratch`: "no" changes nothing, "yes" wipes then runs, closed input changes nothing;
  - only unchecked claims go to the verifier;
  - each failed step is named with its advice and exit code, and no advice tells the agent to start over;
  - the success fields.
- An e2e replay of 2026-12-13 through `forge -p` with a fake OpenRouter:
  - 3 `run_research` calls and a judge that always fails;
  - the researchers run once and the claims are kept;
  - the 2nd result gives the judge advice;
  - the 3rd call (with `from_scratch`) is refused before any question.

## Rollout

- No flag. The change is on for everyone when merged.
- Old `.forge` folders work unchanged. `claims.jsonl` without the new key reads as before, and claims written by the new build still load in older builds.
- To undo, revert the three spec commits. No data migration needs undoing: the extra key is ignored by old code.
- `forge research` (the hidden phase command) still starts research over on purpose (D1731). Only the agent's `run_research` asks first.

## Risks & blast radius

| risk | who sees it | mitigation |
|---|---|---|
| Spec review through codex also stops sending `--model claude-sonnet-5-5` and uses the codex default (the same bug, fixed by the same line). | `forge design` spec review | Intended (D1722). Codex could not run that model anyway (C21). The core fallback still gets the spec-review model. |
| Scripts that relied on exit 9 for a broken judge now get exit 0 and a Warn line when at least one claim is verified. | CI or scripts around `forge research` and `forge new` | Decided (D1715). The Warn line gives the count, and zero verified claims still exit 7. |
| The tool stop may refuse a legitimate third call of the same tool in one turn (for example `read_project_file` on two missing paths, then a correct one). | agent users | The refusal tells the agent to explain and wait. The next message from the person resets the count (D1714, D1721). |
| Writing `claims.jsonl` once per claim means N atomic rewrites of a small file. | large research runs (about 100 claims) | The file is small and the judge call dominates. The existing atomic `ReplaceClaims` is used (D1724). |
| After the judge stops, later claims stay `unverified`, so the gap analysis works on fewer claims. | research quality | The Warn line and `claims_the_judge_could_not_check` say so. A retry without `from_scratch` checks only those claims (R06). |
| The step limit counts model calls, not tool calls (C17), so the per-turn stop is the only per-tool limit. | agent users | That is why S02 adds it. A cross-turn limit or a spend cap is out of scope (D1717). |
| 008 is not committed yet. | builders | Commit 008 before building (D1718). |

## Requirement coverage

| requirement | priority | spec |
|---|---|---|
| R01 codex judge never gets the request model | must | S01 (unit test on the codex command line; the e2e from 02-requirements was replaced by this, D1729) |
| R02 core judge keeps the request model | should | S01 |
| R03 helper model choice unchanged | must | S01 |
| R04 a judge failure marks only its claim | must | S01 |
| R05 each checked claim saved at once | must | S01 |
| R06 a retry checks only unchecked claims | must | S03 |
| R07 cancel still stops, progress kept | must | S01 |
| R08 network stop kept, progress kept, result says so | should | S01, S03 |
| R09 research goes on to the gap analysis | must | S01, S03 |
| R10 zero verified claims: block naming the judge | should | S01, S03 |
| R11 count of claims the judge could not check | should | S01, S03 |
| R12 the pipeline gets the same fail-soft check | should | S01 |
| R13 `run_research` names finished and failed steps | must | S03 |
| R14 retry advice without `from_scratch` | must | S03 |
| R15 no wipe without the person's yes | must | S03 |
| R16 a retry makes no researcher call | must | S01, S03 |
| R17 prompt forbids re-running a step with results | must | S02 |
| R18 stop after the same tool fails twice | must | S02, S03 (e2e) |
| R19 the rerun loop cannot come back | should | S03 |
| R20 spend limits | could | none: out of scope (D1717) |

Every must-requirement has a spec.

## Verified claims

Checked by the `claim-verifier` agent against the working tree on 2026-12-13. All 22 were confirmed; C17 was corrected.

| id | claim | evidence |
|---|---|---|
| C01 | `fallbackJudgeAdapter.askCodex` passes the caller's request, model included, to codex, and falls back to the core judge with the same request. | `internal/adapters/judge_adapter_factory.go:75-82,91-95` |
| C02 | Codex is started with `--model <model>` when the request model is not empty. | `internal/adapters/judgeadapters/codex_judge_adapter.go:75,175-186` |
| C03 | The quote check's judge request uses the helper model. | `internal/services/research/quote_verifier_service.go:409-415` |
| C04 | The helper model is `FORGE_HELPER_MODEL`, else the login model, else `claude-haiku-5-5`. | `internal/app/app.go:708-717` |
| C05 | Three judge failures in a row abort the run with exit 9. | `quote_verifier_service.go:38,44,393-394`; `quote_verifier_errors.go:97-98` |
| C06 | `VerifyClaims` saves claims once, after all are checked; an abort or cancel saves nothing. | `quote_verifier_service.go:164,177-183,186-189` |
| C07 | Five network fetch failures with no success abort the run (exit 9). | `quote_verifier_service.go:39,45,371-374` |
| C08 | `ReplaceClaims` rewrites `claims.jsonl` atomically. | `internal/repositories/researchrepositories/research_repository.go:84-91` |
| C09 | Claim lines are decoded with plain `json.Unmarshal`, so unknown keys are ignored. | `research_repository.go:190,199` |
| C10 | With no verified claim, the gap analysis blocks research and returns `ErrNoVerifiedClaims` before any researcher call. | `internal/services/research/gap_service.go:104,182-184`; `gap_service_guards.go:15-18` |
| C11 | `ErrNoVerifiedClaims` tells the user to run `forge research` again (which starts over); its exit code is 7. | `internal/apperrors/researcherrors/gap_errors.go:19-21,23` |
| C12 | `run_research` returns each step's error unchanged and ignores the prompter. | `internal/services/agent/agent_tools.go:167-191` |
| C13 | The `from_scratch` description is "forget earlier research and start again". | `agent_tools.go:65` |
| C14 | Only claims with no status or `unverified` go to the verifier. | `agent_tools.go:194-209` |
| C15 | `RunFacets` makes no researcher call when every facet is done. | `internal/services/research/research_facet_service.go:193-196` |
| C16 | The prompt says to fix a failure "for example by calling an earlier phase again". | `internal/assets/agent/system_prompt.md:32-33` |
| C17 | Corrected: the only limit is `MaxAgentStepsPerTurn = 80` model calls per turn. Tool calls in one model answer are unlimited, and a failing tool may be called again and again. | `internal/services/agent/agent_service.go:21,105-133,189-204` |
| C18 | A tool error becomes a result `error: …` with `IsError` true. | `internal/services/agent/agent_toolbox.go:134-138,152-155` |
| C19 | `StartPhase` marks later phases stale, so the confirm must be asked before it (a design consequence). | `internal/services/shared/phase_service.go:68-90` |
| C20 | The pipeline's research step calls the verifier, then the gap analysis, and returns the verifier's error. | `internal/services/pipeline/pipeline_service.go:443-472,476-492` |
| C21 | Spec review sends `claude-sonnet-5-5` in its judge request. | `internal/services/design/spec_review_service.go:76-81,114`; `internal/assets/profiles/spec_reviewer.yaml` |
| C22 | A scripted judge entry may hold a `failure` (returned as `ErrCoreUpstream`), matched by `rubric_contains` and `materials_contains`. | `internal/adapters/scriptedadapters/scripted_script.go:44-50`; `scripted_judge_adapter.go:46-47,59-62` |
