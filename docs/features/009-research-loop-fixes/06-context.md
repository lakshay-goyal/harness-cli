# Context · Stop the research rerun loop

**Base code.** The working tree on branch `feature/005-framework-export` holds UNCOMMITTED feature-008 changes
(saved answers) in files this feature reads or changes: `internal/services/agent/agent_tools.go`,
`agent_toolbox.go`, `agent_tools_test.go`, `agent_service_test.go`, `internal/assets/agent/system_prompt.md`,
`internal/app/app.go`, the intake files and `internal/services/pipeline/pipeline_service_test.go`. Every fact
and line number below is from that working tree, not from `HEAD` (f07f6c2). The specs build on it; the human
commits 008 before Phase C (D1718). If 008 changes again before then, re-check the agent line numbers.

## Today

Judge model
- The quote check asks the judge with `Model: service.settings.HelperModel` — `internal/services/research/quote_verifier_service.go:409-415`.
- It is built with `QuoteVerifierSettings{HelperModel: helperModelName(application.LoginModel)}` — `internal/app/app.go:763-765`; `helperModelName` prefers the login model when `FORGE_HELPER_MODEL` is unset — `internal/app/app.go:705-717`.
- With `FORGE_JUDGE=codex` (default, `internal/config/judge_config.go:21`) the judge is `fallbackJudgeAdapter` — `internal/adapters/judge_adapter_factory.go:23-52`. `askCodex` passes the request as is — `judge_adapter_factory.go:75-82`; `askFallback` passes it to the core judge — `:91-104`.
- Codex gets `--model <request.Model>` whenever it is not blank — `internal/adapters/judgeadapters/codex_judge_adapter.go:75,175-186`; usage reports `codex-default` for a blank model — `codex_judge_adapter.go:34,239-242`.
- The core judge uses `request.Model`, else its profile model — `internal/adapters/judgeadapters/core_judge_adapter.go:62-66`; the fallback profile model is `FORGE_JUDGE_FALLBACK_MODEL` (default `claude-sonnet-5-5`) — `judge_adapter_factory.go:41-44`, `internal/config/judge_config.go:20-23`.
- Other judge callers: spec review sends the `spec_reviewer` profile model (`claude-sonnet-5-5`) — `internal/services/design/spec_review_service.go:76-81,114`, `internal/assets/profiles/spec_reviewer.yaml:4`; monitor sends `JudgeModel: ""` — `internal/app/app.go:1202`; trajectory eval sends `""` — `internal/services/verify/trajectory_eval_service.go:312-317`; holistic judge sends `""` — `holistic_judge_service.go:339`; LLM eval sets none — `llm_eval_service.go:697`.

Quote check
- `VerifyClaims` loads saved claims once, checks every claim, then merges and saves once at the end — `quote_verifier_service.go:152-191` (save `:186-189`).
- Per-run memory: `consecutiveJudgeFailures`, `networkFailures`, `anyFetchSucceeded` — `:93-101`.
- 3 judge failures in a row abort with `ErrQuoteVerificationAborted` (exit 9) — `:38,44,389-395`; 5 network failures with no success abort — `:39,45,371-374`; `abortRun` logs one Warn — `:510-514`.
- A cancel is checked before each claim and after each judge call — `:229-231,386-388`; it returns `ErrQuoteVerificationCancelled` (exit 10) — `:516-520`.
- `askJudge` turns any judge error or malformed verdict into outcome `judge_error` — `:400-424`.
- Status rule: no supported source gives `unverified`, unless every quote is missing or unusable (`rejected`) — `internal/services/research/claim_corroboration.go:76-83,115-127`.
- `checkClaim` copies the claim and sets Status, Confidence, Corroboration, Stale, CheckedAt — `quote_verifier_service.go:247-256`.
- `mergeCheckedClaims` replaces by id and appends new ids — `:469-486`.
- Claim model: statuses `:36-39`, fields `:44-57`, `CurrentClaimSchemaVersion = 1` — `internal/models/researchmodels/claim.go:7`.
- Claim lines are read with plain `json.Unmarshal` (unknown fields ignored); a version above 1 is refused — `internal/repositories/researchrepositories/research_repository.go:190-215`. `ReplaceClaims` is one atomic write — `:84-91`.

Gap analysis
- `runGapAnalysis` loads verified fresh claims and, with none, blocks research with `gapBlockReasonNoClaims` and `ErrNoVerifiedClaims` — `internal/services/research/gap_service.go:173-185`, reason text `:104`, `blockResearchForGaps` `:810-816`.
- `loadVerifiedGapClaims` = `loadGapClaims` + `selectVerifiedGapClaims` — `gap_service.go:291,308-315,326-335`.
- `guardHasVerifiedGapClaims` — `internal/services/research/gap_service_guards.go:14-20`.
- `ErrNoVerifiedClaims` (exit 7, code `no_verified_claims`, message tells the user to run `forge research` again) — `internal/apperrors/researcherrors/gap_errors.go:11-24`.

Facets
- `RunFacets` returns the saved claims with no researcher call when every facet is done — `internal/services/research/research_facet_service.go:193-196`.
- `ResetFacets` deletes facet progress and empties `claims.jsonl` — `research_facet_service.go:274-287`.

Agent
- `runResearch`: decode, `StartPhase`, optional `ResetFacets`, `GetIntent`, `RunFacets`, `verifyUnverifiedClaims`, `LoadOrAnalyzeGaps(ctx, FromScratch)` — `internal/services/agent/agent_tools.go:161-191`; it ignores the prompter (`_ shared.Prompter`, `:167`).
- `verifyUnverifiedClaims` sends claims with blank or `unverified` status — `agent_tools.go:193-210`.
- `from_scratch` schema text "forget earlier research and start again" — `agent_tools.go:65`; tool description — `:45`.
- `signIntent` shows how a tool asks a confirm question — `agent_tools.go:141-159`.
- `Toolbox.Run` turns a handler error into `"error: " + err.Error()` with `IsError: true` — `internal/services/agent/agent_toolbox.go:125-140,152-155`.
- `RunTurn` loops model calls up to `MaxAgentStepsPerTurn = 80`; `runToolCalls` runs each call and appends one tool message — `internal/services/agent/agent_service.go:21,105-133,189-204`. No per-tool failure count exists.
- System prompt failure advice "(for example by calling an earlier phase again)" — `internal/assets/agent/system_prompt.md:32-33`; "never repeat one that already passed unless the person asks" — `:24-25`.

Pipeline
- `runResearchStep` runs StartPhase, ResetFacets only for `forge research`, RunFacets, `verifyUnverifiedClaims`, `LoadOrAnalyzeGaps`, then gap decisions — `internal/services/pipeline/pipeline_service.go:441-471`; its filter — `:476-492`.

## Reference examples

| new or changed thing | copy |
|---|---|
| optional model field + constant | `Status`/`Stale` in `internal/models/researchmodels/claim.go:34-56` |
| error with a field and two constructors | `ErrGapAnalysisFailed` in `internal/apperrors/researcherrors/gap_errors.go:26-` |
| agent wrapping error | `ErrCallingModel` in `internal/apperrors/agenterrors/agent_errors.go:9-26` |
| confirm question in a tool | `signIntent` in `agent_tools.go:141-159` |
| guard function | `guardUserPrompt` in `internal/services/agent/agent_service_guards.go:19-28` |
| agent loop test with scripted model | `TestRunTurnStopsAtTheStepLimit` in `internal/services/agent/agent_service_test.go:139` (uses `testutil.FakeChatClient`, `AssistantToolCall`) |
| quote check tests | rig `newQuoteVerifierRig`, `quoteVerifierGuideClaims`, judge answers — `internal/services/research/quote_verifier_service_test.go:150-160,865-956` |
| factory judge tests | `TestCodexJudgeFallsBackToCoreWhenCodexIsMissing` — `internal/adapters/judge_adapter_factory_test.go:157-235` |
| `forge research` e2e with scripted core and judge | `TestResearchVerifiesQuotesWithoutPython` — `tests/e2e/wave_09_e2e_test.go:452-480` |
| agent e2e with a fake OpenRouter | `fakeOpenRouterChat` + `TestForgePrintModeRunsOneAgentTurnAgainstOpenRouter` — `tests/e2e/agent_session_e2e_test.go:19-77` |

## Reusable code

- `testutil.FakeQuestionPrompter{AnswerValues, Err, Questions}` — `internal/testutil/agent_fakes.go:80-93`: answers the from_scratch confirm in tests.
- `testutil.FakeChatClient` / `ScriptedChatCall` / `AssistantToolCall` / `AssistantText` — `internal/testutil/agent_fakes.go:11-78`.
- `testutil.NewTestClaim` — `internal/testutil/research_fakes.go:9`.
- Scripted judge `failure` entries matched by `materials_contains` and `max_uses` — `internal/adapters/scriptedadapters/scripted_judge_adapter.go:34-71`: lets an e2e test fail the judge for one claim only.
- `sharederrors.ExitCodeFor(err)` — `internal/apperrors/sharederrors/exit_codes.go:20-32`.
- `sharederrors.NewErrPromptInputClosed` is what the terminal prompter returns on closed stdin — `internal/cli/sharedcommands/terminal_prompter.go:115`: a `forge -p` run with no stdin gets an error, not a wipe.

## Traps

- Four existing quote-check tests assert today's behaviour and must change on purpose (not weakened):
  "the judge fails for 3 sources in a row" and "five network failures" in `TestVerifyClaimsAbortsWhenTheJudgeOrNetworkIsDown` (`quote_verifier_service_test.go:865-956`, they check claims stay unchanged), `TestVerifyClaimsStopsOnCancellationWithoutSaving` (`:703`), and "one warn line per abort" in `TestQuoteVerifierLogsStatusesButNeverPageText` (`:1232-1248`, uses the judge abort).
- `TestNewJudgeAdapterFromConfigPicksTheJudge` / `TestCodexJudgeFallsBackToCoreWhenCodexIsMissing` use a request with no model (`internal/adapters/judgeadapters_helpers_copied_test.go:49-56`), so they cannot show the change; a new test must set `Model`.
- `internal/adapters/judgeadapters/codex_judge_adapter_test.go:158-192` proves codex supports `--model`; it stays green because the codex adapter is not changed.
- `pipeline_service_test.go:416` feeds `NewErrQuoteVerificationAborted("judge down", …)` from a fake step: still a valid error value; leave it (it is also a 008-modified file).
- `ErrNoVerifiedClaims` tells users to run `forge research` again (`gap_errors.go:19-21`), which starts over. Keep that text for the plain case (out of scope); only the judge case gets new text.
- The agent tools test files carry 008 edits; add new tests in a new file (`agent_research_test.go`) instead of editing `agent_tools_test.go`.
- `StartPhase` on a passed research marks later phases stale (`internal/services/shared/phase_service.go:83-90`): ask the from_scratch question before it.

## Open

- none
