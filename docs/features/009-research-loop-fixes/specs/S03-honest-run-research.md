# S03 · An honest `run_research` result and a confirmed `from_scratch`

- **Feature:** 009-research-loop-fixes · **Tier:** deep · **Wave:** 2 · **Depends on:** S01, S02
- **Requirements covered:** R06, R08, R09, R10, R11, R13, R14, R15, R16, R18, R19
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.
- **Base code:** the working tree with the uncommitted feature-008 changes (06-context.md, D1718). `agent_tools.go` is an 008-era file; build on its working-tree content. Needs S01 (`Claim.UncheckedReason`, `ErrNoVerifiedClaims.ClaimsJudgeCouldNotCheck`, fail-soft verifier) and S02 (the repeated-failure stop) merged first.

## 1. Problem
`run_research` returns the bare error of whichever step failed (`internal/services/agent/agent_tools.go:167-191`),
so the agent cannot tell that the facets are done and the claims are saved. Its argument `from_scratch` wipes
every facet and claim at once (`agent_tools.go:175-179`), and its schema invites that ("forget earlier research and
start again", `agent_tools.go:65`). On 2026-12-13 the agent used it three times to "recover" from a broken judge.
The result must say what is done, what failed and how to retry without starting over, and a wipe must need the
person's yes in the terminal.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R06 | WHEN `run_research` runs after a quote check that left claims unverified THE SYSTEM SHALL send only the claims with no status or status `unverified` to the quote verifier. |
| R08 | IF the quote check stops because the network is down THEN THE SYSTEM SHALL return a `run_research` error that says the facets are done, how many claims are saved, that the network was down, and to retry later without `from_scratch`. |
| R09 | WHEN the quote check returns with some claims the judge could not check THE SYSTEM SHALL go on to the gap analysis and return its result. |
| R10 | IF the gap analysis fails with `ErrNoVerifiedClaims` and the judge could not check some claims THEN THE SYSTEM SHALL return a `run_research` error whose advice says the judge could not check the claims, to fix the judge (codex or `FORGE_JUDGE`) or retry later, and never to use `from_scratch`. |
| R11 | WHEN `run_research` succeeds THE SYSTEM SHALL return `facets_done`, `claims_saved`, `claims_the_judge_could_not_check`, `gap_analysis` and `next`. |
| R13 | IF a step of `run_research` fails THEN THE SYSTEM SHALL return `ErrResearchStepFailed` naming whether the facets are done, the failed step (`research facets`, `quote check` or `gap analysis`) and the cause, and, when the facets are done, how many claims are saved (all lines of `claims.jsonl`). |
| R14 | WHEN the facets are done and the quote check or the gap analysis failed THE SYSTEM SHALL put in the error the advice to call `run_research` again without `from_scratch` (or, for the cases in R08 and R10, the advice those rows give; and when the gap analysis finds no verified claim and the judge failed for none, the advice to tell the person and let them decide, since only the person may start research over, D1732). |
| R15 | WHEN `run_research` is called with `from_scratch` true THE SYSTEM SHALL ask the person the confirm question `agent.research_from_scratch` (default and recommended `no`) before it changes anything. |
| R15 | IF the person answers `no` THEN THE SYSTEM SHALL wipe nothing, start no phase, and return the text result that the person kept the research and to call `run_research` without `from_scratch`. |
| R15 | IF asking the person fails (for example stdin is closed) THEN THE SYSTEM SHALL wipe nothing and return the prompter's error as a tool error. |
| R15 | THE SYSTEM SHALL describe `from_scratch` in the tool schema as only for when the person asked to start research over, with Forge asking them first, and never to recover from a failure. |
| R16 | WHEN `run_research` is called again without `from_scratch` THE SYSTEM SHALL call `RunFacets` and never `ResetFacets`. |
| R18 | WHEN the agent calls `run_research` a third time in a turn after two failures THE SYSTEM SHALL refuse it (S02) before any confirm question or researcher call. |
| R19 | WHEN an agent session replays 2026-12-13 (a judge that always fails, the agent calling `run_research` three times, the last with `from_scratch`) THE SYSTEM SHALL run the researchers once, keep every claim, end the second call with the judge advice and refuse the third call. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Keep `from_scratch`; Forge asks the person before wiping | decisions.md D1713 (03-answers.json Q05) |
| D02 | The confirm is asked before `StartPhase`, default and recommended `no` | D1727 |
| D03 | A failure is `agenterrors.ErrResearchStepFailed`, a tool error, so S02's stop counts it; exit code is the cause's | D1726 |
| D04 | The network stop is kept; the result says so | D1712 (Q04) |
| D05 | Zero verified claims stays a failure; the advice names the judge | D1716 (Q08) |
| D06 | A "no" is a normal (not error) result: the person chose, nothing failed | D1727 |
| D07 | `forge research` (the hidden command) still starts research over on purpose; only the agent path asks | 002 R11; `pipeline_service.go:441-492` (D1731) |
| D08 | The R19 regression is an e2e test of `forge -p` with a fake OpenRouter server and the scripted researcher and judge | R19; `tests/e2e/agent_session_e2e_test.go:52-78` |
| D09 | Zero verified claims with no judge failure (every claim rejected or unfetchable): the advice is to tell the person and let them decide; retrying cannot help and only the person may start over. The cause text of `ErrNoVerifiedClaims` (count 0, 'run "forge research" again', S01 keeps it) stays inside the agent error; the advice after it governs | D1732 (00-prd.md "must not use from_scratch to recover", D1713) |
| D10 | Errors of `StartPhase`, `GetIntent` and the claim count read before the question are returned bare: they are not research steps and nothing was run | `agent_tools.go:172-183` |

## 4. Contracts
```go
// internal/apperrors/agenterrors/agent_errors.go
// ErrResearchStepFailed means one step of run_research failed; it says what is already done and what to do.
type ErrResearchStepFailed struct {
	FacetsDone  bool
	ClaimsSaved int
	FailedStep  string // "research facets", "quote check" or "gap analysis"
	Advice      string
	Err         error
}
func NewErrResearchStepFailed(facetsDone bool, claimsSaved int, failedStep string, advice string, err error) error
// Error(), facets done:
//   research facets are done and <N> claims are saved; the <step> failed: <err>. <Advice>
// Error(), facets not done:
//   the research facets failed: <err>. <Advice>
func (e *ErrResearchStepFailed) Unwrap() error     { return e.Err }
func (e *ErrResearchStepFailed) ExitCode() int     { return sharederrors.ExitCodeFor(e.Err) }
func (e *ErrResearchStepFailed) ErrorCode() string { return "research_step_failed" }

// internal/services/agent/agent_tools.go
const (
	researchStepFacets      = "research facets"
	researchStepQuoteCheck  = "quote check"
	researchStepGapAnalysis = "gap analysis"

	researchFromScratchQuestionID = "agent.research_from_scratch"
	researchFromScratchQuestion   = "Forget all research (%d claims) and start again? This runs every researcher again and costs money."
	researchKeptResult            = "the person chose to keep the research; nothing was wiped. Call run_research without from_scratch."

	retryWithoutFromScratchAdvice = "Call run_research again without from_scratch; finished steps are not run again."
	quoteCheckStoppedAdvice       = "Retry run_research later without from_scratch; the claims checked so far are kept."
	judgeFailedAdvice             = "The judge could not check the claims. Tell the person to fix the judge (codex, or FORGE_JUDGE) or retry run_research later without from_scratch. Never use from_scratch for this."
	noVerifiedClaimsAdvice        = "No claim could be verified. Tell the person and ask what to do; only they may decide to start research over."
	retryFacetsAdvice             = "Call run_research again without from_scratch to retry only the failed facets."
	researchDoneNext              = "Research is done up to the gap decisions. Call decide_gaps next."
)

// runResearchOutput is what run_research returns when every step worked.
type runResearchOutput struct {
	FacetsDone                    bool                 `json:"facets_done"`
	ClaimsSaved                   int                  `json:"claims_saved"`
	ClaimsTheJudgeCouldNotCheck   int                  `json:"claims_the_judge_could_not_check"`
	GapAnalysis                   research.GapAnalysis `json:"gap_analysis"`
	Next                          string               `json:"next"`
}

// runResearch keeps its handler signature; it now uses the prompter.
func (toolbox *Toolbox) runResearch(ctx context.Context, arguments json.RawMessage, prompter shared.Prompter) (any, error)
// verifyUnverifiedClaims now reports how many claims are saved and how many the judge could not check.
func (toolbox *Toolbox) verifyUnverifiedClaims(ctx context.Context) (claimsSaved int, claimsTheJudgeCouldNotCheck int, err error)
// confirmResearchFromScratch asks the person; true only on "yes".
func (toolbox *Toolbox) confirmResearchFromScratch(prompter shared.Prompter) (bool, error)
```

`runResearchSchema` becomes:
`{"type":"object","properties":{"from_scratch":{"type":"boolean","description":"only when the person asked to start research over: forget every finished facet and claim and pay for all research again. Forge asks the person first. Never use it to recover from a failure."}},"additionalProperties":false}`

The feature function, in order (about 50 lines):
```go
// 1. Read the arguments.
// 2. Starting over throws away paid research: ask the person first; a "no" changes nothing.
// 3. Mark research as running; wipe the facets only after a "yes".
// (errors of the question's claim count, StartPhase and GetIntent are returned bare, D10)
// 4. Run the facets not finished yet (none when all are done, so a retry costs no researcher call).
//    failure -> NewErrResearchStepFailed(false, 0, researchStepFacets, retryFacetsAdvice, err)
// 5. Check the quotes of the claims not checked yet; each checked claim is already saved.
//    failure -> NewErrResearchStepFailed(true, claimsSaved, researchStepQuoteCheck, quoteCheckAdvice(err), err)
// 6. Analyse the gaps on the verified claims: LoadOrAnalyzeGaps(ctx, input.FromScratch); refresh is true only after a
//    confirmed yes, because ResetFacets does not delete gaps.json (research_facet_service.go:274-287).
//    failure -> NewErrResearchStepFailed(true, claimsSaved, researchStepGapAnalysis, gapAnalysisAdvice(err), err)
// 7. Say what is done and what comes next.
```
`quoteCheckAdvice(err)`: `ErrQuoteVerificationAborted` (network stop or run-id failure; its own text says which, for example "quote verification stopped: 5 page fetches failed with a network error and none succeeded") gives `quoteCheckStoppedAdvice`, anything else `retryWithoutFromScratchAdvice`.
`claimsSaved` is `len` of `ResearchRepository.FindClaims()` read in `verifyUnverifiedClaims` (every line of `claims.jsonl`); `claimsTheJudgeCouldNotCheck` counts the claims the verifier returned with `UncheckedReason == judge_error` (only unverified claims can carry it, and all of them were sent).
`gapAnalysisAdvice(err)`: `ErrNoVerifiedClaims` with `ClaimsJudgeCouldNotCheck > 0` gives `judgeFailedAdvice`; with 0
gives `noVerifiedClaimsAdvice`; anything else `retryWithoutFromScratchAdvice`. Both live below the feature function.

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge`, `forge -p` (tool `run_research`) | `{"from_scratch": bool}` | unchanged | success: the `runResearchOutput` JSON; failure: `error: <ErrResearchStepFailed text>`; a "no": the `researchKeptResult` text | unchanged |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/apperrors/agenterrors/agent_errors.go | changed | errors | `ErrResearchStepFailed` | `ErrCallingModel` in the same file |
| 2 | internal/services/agent/agent_tools.go | changed | service | constants, schema text, `runResearchOutput`, the `runResearch` story, `confirmResearchFromScratch`, `verifyUnverifiedClaims` with counts, `countClaimsTheJudgeCouldNotCheck`, `quoteCheckAdvice`, `gapAnalysisAdvice` | the existing `runResearch` |
| 3 | internal/apperrors/agenterrors/agent_errors_test.go | new | tests | T01 | `internal/apperrors/researcherrors/gap_errors_test.go:16` |
| 4 | internal/services/agent/agent_research_test.go | new | tests | T02–T12, with fakes in the same file: fake phase, intent, facet, verifier and gap services (each embeds the interface and overrides only the methods `runResearch` calls), the real `ResearchRepository` on a `MemoryFileStore`, and `testutil.FakeQuestionPrompter` | `internal/services/agent/agent_tools_test.go:14` |
| 5 | tests/e2e/research_loop_e2e_test.go | new | e2e | T13 | `tests/e2e/agent_session_e2e_test.go:52`, `tests/e2e/wave_09_e2e_test.go:62` |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `from_scratch` true, person says `no` | no `StartPhase`, no `ResetFacets`, no researcher call; `researchKeptResult`; not a tool error |
| E02 | `from_scratch` true, person says `yes` | `StartPhase`, `ResetFacets`, then the normal steps; the question text holds the claim count |
| E03 | `from_scratch` true, stdin closed (`ErrPromptInputClosed`) | tool error with that cause; nothing wiped, no phase started |
| E04 | `from_scratch` true, no claims saved yet | question says 0 claims; still asked |
| E05 | all facets done, no `from_scratch` | `RunFacets` called once, `ResetFacets` never, `LoadOrAnalyzeGaps` with refresh false (that `RunFacets` then makes no researcher call is S01 T17) |
| E06 | claims: 2 verified, 1 rejected, 2 unverified, 1 with no status | the verifier gets exactly the 3 unchecked ones |
| E07 | no unchecked claims | verifier not called; gap analysis runs |
| E08 | verifier returns `ErrQuoteVerificationAborted` (network) | `quote check` failed, facets done, N claims saved, the cause text names the network error, `quoteCheckStoppedAdvice`, exit 9 |
| E09 | verifier returns `ErrQuoteVerificationCancelled` | `quote check` failed, `retryWithoutFromScratchAdvice`, exit 10 |
| E10 | gap analysis returns `ErrNoVerifiedClaims` with count 4 | `gap analysis` failed, `judgeFailedAdvice`, exit 7 |
| E11 | gap analysis returns `ErrNoVerifiedClaims` with count 0 | `noVerifiedClaimsAdvice`, exit 7 |
| E12 | `RunFacets` fails | facets not done, `retryFacetsAdvice`, verifier and gaps not called |
| E13 | success with 2 claims the judge could not check | `claims_the_judge_could_not_check` 2, `next` = `researchDoneNext` |
| E14 | the advice text of every case | never tells the agent to use `from_scratch` or to start over: after removing the phrases "without from_scratch" and "Never use from_scratch", no advice holds "from_scratch"; every advice except `noVerifiedClaimsAdvice` holds "without from_scratch"; `noVerifiedClaimsAdvice` holds "Tell the person" |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R13 | unit | TestResearchStepFailedSaysWhatIsDoneAndKeepsTheCauseExitCode | internal/apperrors/agenterrors/agent_errors_test.go | both message forms; exit code of an `ErrQuoteVerificationAborted` cause is 9, of `ErrNoVerifiedClaims` 7; code `research_step_failed`; `errors.As` reaches the cause |
| T02 | R15 | unit | TestRunResearchFromScratchAsksBeforeWipingAndNoKeepsEverything | internal/services/agent/agent_research_test.go | R15 rows 1-2; E01, E04: one question with id `agent.research_from_scratch`, kind confirm, default and recommended `no`; nothing else called; result text, `IsError` false through `Toolbox.Run` |
| T03 | R15 | unit | TestRunResearchFromScratchYesWipesThenRuns | internal/services/agent/agent_research_test.go | R15 row 1; E02: order of calls is question, `StartPhase`, `ResetFacets`, `RunFacets`; `LoadOrAnalyzeGaps` gets refresh true |
| T04 | R15 | unit | TestRunResearchFromScratchWithClosedInputWipesNothing | internal/services/agent/agent_research_test.go | R15 row 3; E03 |
| T05 | R15 | unit | TestRunResearchSchemaSaysFromScratchIsOnlyForThePerson | internal/services/agent/agent_research_test.go | R15 row 4: the `run_research` definition's schema holds "only when the person asked" and "Never use it to recover from a failure" |
| T06 | R16 | unit | TestRunResearchRetryNeverResetsTheFacets | internal/services/agent/agent_research_test.go | E05 |
| T07 | R06 | unit | TestRunResearchSendsOnlyUncheckedClaimsToTheVerifier | internal/services/agent/agent_research_test.go | E06, E07 |
| T08 | R13 | unit | TestRunResearchNamesTheStepThatFailed | internal/services/agent/agent_research_test.go | table E08, E09, E10, E11, E12: failed step, facets done, claims saved count and exit code |
| T09 | R14 | unit | TestRunResearchFailureAdviceNeverTellsTheAgentToUseFromScratch | internal/services/agent/agent_research_test.go | E14 over every row of T08 |
| T10 | R08 | unit | row "network down" of TestRunResearchNamesTheStepThatFailed | internal/services/agent/agent_research_test.go | E08 text holds "network error", "facets are done" and the saved count |
| T11 | R10 | unit | row "judge could not check" of TestRunResearchNamesTheStepThatFailed | internal/services/agent/agent_research_test.go | E10 text holds "judge could not check the claims" |
| T12 | R11 | unit | TestRunResearchReturnsCountsAndTheGapAnalysis | internal/services/agent/agent_research_test.go | E13 and R09: the verifier returns two `judge_error` claims and no error; the gap service is called; output JSON fields and values |
| T13 | R19 | e2e | TestAgentDoesNotLoopResearchWhenTheJudgeFails | tests/e2e/research_loop_e2e_test.go | project seeded with `waveNineResearchProject` (signed intent, cached page) and logged in as in `agent_session_e2e_test.go:52-78`; a new fake OpenRouter server in this file answers a fixed list of chat responses in order; `forge -p` with a fake OpenRouter server answering `run_research` {} , `run_research` {}, `run_research` {"from_scratch":true}, then text; scripted researcher facet entries with `max_uses` 1 and a judge that always fails (`FORGE_JUDGE=scripted`): exit 0; the second tool result holds "judge could not check the claims"; the third holds "not run: run_research failed twice" (R18); `claims.jsonl` keeps every claim, each `unverified` with `judge_error`; facets ran once (a second researcher call would fail the script); stdout and stderr never hold "Forget all research" (no confirm question was asked) |

## 8. Out of scope
- The quote verifier, the claim field, the gap error and its block reason (S01).
- The repeated-failure stop and the system prompt (S02).
- `forge research` and the pipeline's `--from-scratch` behaviour (D1731), and dropping `from_scratch` from the tool.
- A spend cap (D1717).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| — | none | — |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/apperrors/agenterrors/... ./internal/services/agent/...
go test -tags e2e ./tests/e2e/ -run 'TestAgentDoesNotLoopResearchWhenTheJudgeFails'
make verify
```
