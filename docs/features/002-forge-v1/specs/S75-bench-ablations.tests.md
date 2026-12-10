# S75 · Bench ablations — test manifest

Written by `feature-tdd` (steps 2–7) on 2026-12-09. Base: `feature/002-forge-v1`. Branch: `feature/002-S75-bench-ablations`.
Only test files changed. `check_changed_paths.sh tests-only feature/002-forge-v1` printed `ok`.

Every Go row is red now because its package does not compile: each test names S75 types, fields or functions that do not
exist yet. The reason given is the first missing name the row uses. The tests were also type-checked and run against
throwaway stubs in a scratch copy (never committed). That run showed every test compiles once the §4 names exist, that
each test fails on an assertion (not a test bug) against empty stubs, and that every existing test in
`internal/...` still passes with the S07 count change and the S72 fake opener change.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, D01, D15 | TestAblationsListIsClosedAndOrdered | internal/services/ablation_plan_test.go | red: compile (undefined: models.Ablations, FindAblation, AblationNameList, CheckAblationName) |
| T02 | R03, R09, R15, R29, R37, §4.8 | TestBenchAblationErrorsKnowTheirExitCodes, TestBenchAblationErrorsKeepTheirFields | internal/apperrors/bench_ablations_errors_test.go | red: compile (undefined: NewErrAblatedCandidateNotShippable) |
| T03 | R02, E01 | TestExecRequestValidateRejectsUnknownAblationLast | internal/requests/exec_request_test.go | red: compile (ExecRequest has no field Ablation) |
| T04 | R02, E01 | TestBenchABRequestValidateRejectsUnknownAblationLast | internal/requests/bench_ab_request_test.go | red: compile (BenchABRequest has no field Ablation) |
| T05 | R11 | TestAblationAppliedIsAValidEventType | internal/services/ablation_plan_test.go | red: compile (undefined: adapters.AblationAppliedData, adapters.EventTypeAblationApplied) |
| 16b | R11, D35, Q08 | TestEventTypesListsTwelveUniqueTypes (expected value only: 13 types, ablation_applied last) | internal/adapters/core_adapter_imports_test.go | red: compile (undefined: adapters.EventTypeAblationApplied) |
| T06 | R06, D14 | TestWithAblationArgumentInsertsAfterExec | internal/services/ablation_plan_test.go | red: compile (undefined: WithAblationArgument) |
| T07 | R04 | TestABCandidateLabelNamesTheAblation | internal/services/ablation_plan_test.go | red: compile (undefined: ABCandidateLabel) |
| T08 | R19, R22, E17 | TestCapVerifyTopLayerCapsAtL1 | internal/services/ablation_plan_test.go | red: compile (undefined: CapVerifyTopLayer) |
| T09 | R12 | TestNoResearchFacetServiceRunsNoFacet | internal/services/ablation_plan_test.go | red: compile (undefined: researchSkippingFacetService) |
| T10 | R19, R20, E14, E17 | TestL1OnlyFixLoopPassDecidesTheGateOnMandatoryLayers | internal/services/ablation_plan_test.go | red: compile (undefined: l1OnlyFixLoopService) |
| T11 | R21, E15, E16, E26 | TestL1OnlyFixLoopFailureBlocksVerify | internal/services/ablation_plan_test.go | red: compile (undefined: l1OnlyFixLoopService) |
| T12 | R19, E18 | TestL1OnlyFixLoopReturnsStartPhaseErrorsUnchanged | internal/services/ablation_plan_test.go | red: compile (undefined: l1OnlyFixLoopService) |
| T13 | R22 | TestL1OnlyRunFixLoopCapsTheVerifyRequestOnly | internal/services/ablation_plan_test.go | red: compile (undefined: l1OnlyFixLoopService) |
| T14 | R23, R35, E25 | TestAblatedPipelineDependenciesReplacesOnlyNamedServices | internal/services/ablation_plan_test.go | red: compile (undefined: AblatedPipelineDependencies, NoResearchServices) |
| T15 | R24 | TestNewAblatedPipelineServicesBuildsOnePipelinePerAblation | internal/services/ablation_plan_test.go | red: compile (undefined: NewAblatedPipelineServices) |
| T16a | R14, R20, D06, D08 | TestAblatedGatesPassWithTheRealPhaseService | internal/services/ablation_plan_test.go | red: compile (undefined: NewAblatedGapService, l1OnlyFixLoopService) |
| T16 | R13, E09 | TestAblatedGapServiceWritesEmptyResearchWithoutAgent | internal/services/gap_service_ablation_test.go | red: compile (undefined: NewAblatedGapService) |
| T17 | R14, D06, Q10 | TestAblatedDecideGapsRecordsAblatedGateAndAudit | internal/services/gap_service_ablation_test.go | red: compile (undefined: NewAblatedGapService) |
| T18 | R15, E13 | TestAblatedDecideGapsRefusesWhenItCannotDecide | internal/services/gap_service_ablation_test.go | red: compile (undefined: NewAblatedGapService, apperrors.ErrAblatedResearchHasGaps) |
| T19 | R13, D15 | TestNewAblatedGapServiceAcceptsOnlyNoResearch | internal/services/gap_service_ablation_test.go | red: compile (undefined: NewAblatedGapService) |
| T20 | R16, E09 | TestLoadDesignInputsAcceptsEmptyResearch | internal/services/design_service_inputs_test.go | red: compile (the services package does not build because of the other S75 names). Green-before in substance: it guards S38 behaviour that already exists (it passes against the stubs with no change to loadDesignInputs) |
| T21 | R17, R35, D07, E10 | TestAblatedRateLimitClaimRuleTurnsErrorsIntoAblatedWarnings | internal/services/lintrules/rate_limit_claim_rule_test.go | red: compile (undefined: NewAblatedRateLimitClaimRule, models.AblationNoResearch) |
| T22 | R18, E12 | TestAblatedTraceabilityAddsTheAblatedNoteAsWarn | internal/services/traceability_service_test.go | red: compile (undefined: NewAblatedTraceabilityService) |
| T23 | R25, D11, E19, E20 | TestTaskAblationFromEventsReadsTheAblationAppliedEvent | internal/services/scorecard_metrics_test.go | red: compile (undefined: TaskAblationFromEvents) |
| T24 | R26, D09, E17 | TestIsForgeVerifiedForAblationUsesTheOwnMandatorySet | internal/services/scorecard_metrics_test.go | red: compile (undefined: IsForgeVerifiedForAblation) |
| T25 | R27, Q12 | TestBuildScorecardHeadlineCarriesTheCommonAblation | internal/services/scorecard_metrics_test.go | red: compile (undefined: CommonAblation; ScorecardTask has no field Ablation) |
| T26 | R25, R26, R27, E19, E20, E21 | TestScoreRunLabelsAblatedTasksAndCountsFalsePasses | internal/services/bench_scorecard_service_test.go | red: compile (ScoreRunRequest has no field Ablation) |
| T27 | R05, D15 | TestRunAblatedTasksWithUnknownAblationWritesNothing | internal/services/bench_runner_service_test.go | red: compile (undefined: AblatedBenchRunnerService, NewAblatedBenchRunnerService) |
| T28 | R06, R07, D14 | TestRunAblatedTasksPassesTheAblationToEveryChild | internal/services/bench_runner_service_test.go | red: compile (undefined: NewAblatedBenchRunnerService, WithAblationArgument) |
| T29 | R05, R07, E03 | TestRunTasksIsRunAblatedTasksWithoutAblation | internal/services/bench_runner_service_test.go | red: compile (undefined: NewAblatedBenchRunnerService) |
| T30 | R03, E02, E10 | TestRunABChecksTheAblationBeforePreflight | internal/services/bench_ab_service_ablation_test.go | red: compile (undefined: AblatedBenchRunnerService; BenchABDependencies has no field AblatedBenchRunner) |
| T31 | R04, R28, D02, E08 | TestRunABAppliesTheAblationToTheCandidateArmOnly | internal/services/bench_ab_service_ablation_test.go | red: compile (BenchABRequest/ABResult/ScoreRunRequest have no field Ablation) |
| T32 | R29, D12, E04 | TestRunABWithAblationNeverShips | internal/services/bench_ab_service_ablation_test.go | red: compile (undefined: apperrors.ErrAblatedCandidateNotShippable, models.ABVerdictAblated) |
| T33 | R30, R34, E05, E06, E07 | TestRunABWithAblationKeepsBlockedCancelledAndScoringVerdicts | internal/services/bench_ab_service_ablation_test.go | red: compile (ABResult has no field Ablation) |
| T34 | R31 | TestRunABLogsTheAblationOnStartAndVerdict | internal/services/bench_ab_service_ablation_test.go | red: compile (BenchABRequest has no field Ablation) |
| T35 | R28, R33, D10, E03, E17 | TestToABResultDTOCopiesTheAblation | internal/mappers/ab_result_mapper_test.go | red: compile (ABResult has no field Ablation; undefined: models.ABVerdictAblated) |
| T36 | R08, R09, E22 | TestExecPicksTheAblatedPipeline | internal/services/exec_service_ablation_test.go | red: compile (ExecDependencies has no field AblatedPipelineServices) |
| T36a | R36, D16, E27, Q13 | TestExecWithAblationOutsideABenchWorkspaceIsRefused | internal/services/exec_service_ablation_test.go | red: compile (ExecDependencies has no field ProjectDirectory; ExecRequest has no field Ablation) |
| T37 | R10, E23 | TestExecWithAblationEmitsAblationAppliedFirst | internal/services/exec_service_ablation_test.go | red: compile (undefined: adapters.AblationAppliedData) |
| T38 | R32, E01 | TestExecCommandPassesTheAblationFlag | internal/cli/exec_command_test.go | red: compile (unknown field Ablation in requests.ExecRequest) |
| T39 | R32, R33, D12, E02, E03, E17 | TestBenchABCommandPrintsAblatedResult | internal/cli/bench_ab_command_test.go | red: compile (ABResult has no field Ablation; undefined: apperrors.NewErrAblatedCandidateNotShippable) |
| T39a | R37, D17, E28 | TestAblationGuardedDeployRefusesAblatedApprovals, TestAblationGuardedDeployPassesOtherMethodsThrough | internal/services/ablation_plan_deploy_guard_test.go | red: compile (undefined: NewAblationGuardedDeployService) |
| T40 | R12, R13, R14, R17, R18 | TestExecNoResearchRunsToSimulate | tests/e2e/wave_12_e2e_test.go | not written: e2e (handed to wire-wave-12 / S85, per .claude/rules/testing.md) |
| T41 | R19, R20, R26 | TestExecL1OnlyRunsToSimulate | tests/e2e/wave_12_e2e_test.go | not written: e2e (handed to wire-wave-12 / S85) |
| T42 | R03, R29, R33 | TestBenchABWithAblationIsNeverShipped | tests/e2e/wave_12_e2e_test.go | not written: e2e (handed to wire-wave-12 / S85) |
| T43 | R13 (finder E27) | TestAblatedGapServiceFinishesAfterAPartialWrite | internal/services/gap_service_ablation_test.go | red: compile (undefined: NewAblatedGapService) |
| T44 | R13, R15 (finder E28) | TestAblatedGapServiceWithCorruptGapsFileReturnsALoadingError | internal/services/gap_service_ablation_test.go | red: compile (undefined: NewAblatedGapService) |
| T45 | R14 (finder E31) | TestAblatedDecideGapsInTheWrongPhaseRecordsNoGate | internal/services/gap_service_ablation_test.go | red: compile (undefined: NewAblatedGapService) |
| T46 | R33, D10 (finder E15) | TestABResultWithoutAblationKeepsTheS70Shape | internal/services/bench_ab_service_ablation_test.go | red: compile (ABResult has no field Ablation) |
| T47 | R36, §4.7 (finder E20, E21, E22) | TestBenchWorkspaceMarkerExistsNeedsARegularMarkerFile | internal/services/exec_service_inputs_test.go | red: compile (ExecInputOpener has no method BenchWorkspaceMarkerExists) |

Totals: 51 rows. 48 are written and red (compile). 3 are e2e rows handed to S85 and not written here. T20 is red only
because its package does not compile; in substance it is green-before (see above).

## Edge cases from edge-case-finder (step 2)

| finder id | decision |
|---|---|
| E01 | Covered by T03/T04. Cases added for a non-ASCII hyphen, a tab, a newline and a trailing space. T38/T39 cover the command. |
| E02 | Covered by T03/T04. Cases added for a whitespace-only value (not blank, so refused) and a very long value. T27 covers `"   "` at the runner. |
| E03 | Covered by T29, T34, T35, T38 and T39. Cases added: `--ablation ""` on both commands, and no `ablation` key in the logs or JSON. |
| E04 | Covered by T38/T39. Cases added: a missing value (a flag error, exit 2, no service call), and the flag given twice. pflag keeps the last value, and Validate then checks it (D?? below). |
| E05 | Covered by T38. Case added: `--ablation …` typed after `--` is goal text. |
| E06 | Covered by T06. Case added: a goal that starts with `--ablation` stays one element after `--`. |
| E07 | Covered by T06. Cases added: argv of 2, 1 and 0 (nil) elements. It never panics, and the flag goes in at `min(2, len)` (D?? below). |
| E08 | Covered by T27 (runner), T30 (RunAB) and T14 (builders). |
| E09 | Covered by T31. Case added: blank ablation with a nil `AblatedBenchRunner` gives the S70 ship run. |
| E10 | Covered by T30. Case added: an unknown name with no runner wired gives exit 2. |
| E11 | Covered by T32 and T33. |
| E12 | Out of scope. An atomic `ab_result.json` write belongs to S70's repository and `LocalFileStore.WriteFile`, which S75 does not change. T33 "saving fails" keeps `ErrSavingABResult` (exit 1). |
| E13 | Out of scope. Every A/B run gets a fresh run id from the random source (S70), and S67 gives each arm its own run folder. S75 only adds the `-<name>` label suffix, which T07 and T31 cover. |
| E14 | Covered by T06 (an input with spare capacity is never written into, and two calls are independent) and by T31 (four workers: only candidate arms get the flag and label). |
| E15 | New row T46 (an old file without `ablation` loads, and a blank ablation encodes with no key), plus T35. |
| E16 | Covered by T39 (the S70 printer prints `Verdict: ablated`). A grep found no other `ABVerdict` switch outside `bench_ab_service*` and `ship_rule.go`, and the printer prints the verdict text as it is. Other sites are out of scope. |
| E17 | Covered by T35 and T39. |
| E18 | Covered by T33. Case added: an older candidate exits 1 (`internal_error`), both pairs are blocked, and the result is `no_headline` (exit 6) with the reason first. |
| E19 | Covered by T36a. |
| E20 | New row T47 (real opener): a marker that is a folder or a dangling link counts as false, a relative folder is never trusted, and an unreadable folder is an error. |
| E21 | Covered by T06 (persona path with spaces), T28 and T47 (folder with spaces). |
| E22 | Covered by T47: a blank folder gives false, so exec refuses with exit 2 (T36a path). |
| E23 | Covered by T37. Case added: when the inputs fail first, no `ablation_applied` event is written and no pipeline runs. |
| E24 | Covered by T37. Cases: an event-log failure is a WARN and the run continues, and a stdout failure still ends in S72's `ErrExecOutputFailed`. |
| E25 | Covered by T36. Case added: a key with a nil `PipelineService` gives `ErrAblationNotAvailable` (exit 1) and no panic. |
| E26 | Covered by T16 (refresh rewrites the empty files) and T18 (analysed gaps are refused). |
| E27 | New row T43. |
| E28 | New row T44. |
| E29 | Out of scope. T17 checks that later calls are not made. `audit.jsonl` is an append-only history, so a retry that adds a second audit line is accepted (D?? below). |
| E30 | Covered by T18 ("research already passed"). |
| E31 | New row T45. |
| E32 | Covered by T16a. Assertions added that the gate and audit times equal the injected clock, in UTC. |
| E33 | Covered by T21. Case added for an empty `rate_limit`. A Unicode node id is out of scope: the message text is S23's, and S75 only adds a prefix. |
| E34 | Covered by T22 ("zero gaps" case). |
| E35 | Covered by T08. Cases added: `L9` and `l2` are kept unchanged, so the S54 request rule refuses them. |
| E36 | Covered by T11. Cases added: a wrapped `context.Canceled` (errors.Is), and a nil report with a nil error (verify is blocked, no gate, no panic). |
| E37 | Covered by T23 and T26. Case added: an empty event log gives `no_events` first. A truncated line gives `unreadable:events.jsonl`, which S66's own test covers, so it is out of scope. |
| E38 | Covered by T24 (empty list and nil list). |
| E39 | Covered by T25. Pinned: a blank next to a name gives `mixed`. |
| E40 | Covered by T39a. Cases added: a note that contains `ablated (` but does not start with it, a mixed-case prefix, a note on another gate, and a nil state. |
| E41 | Covered by row 16b, whose trailing "last type" check was also updated. A grep found no other place that hard-codes the event-type count. `event_log_service_guards.go` and `scripted_script.go` loop over `EventTypes`. |
| E42 | Covered. Every new package-level test name starts with `ablation` (checked by grep and by compiling with all names present). The S70 world, S72 fakes, S69 fixture, S37 harness, S66 world and S67 fixture are reused, not forked. The S72 `execFakeInputOpener` gains only the new interface method. |

## Choices the tests pin (decisions, numbers to be given by the orchestrator)

- D?? · 2026-12-09 · `WithAblationArgument` puts `--ablation <name>` at index `min(2, len(argv))`, so a nil argv gives `["--ablation", name]`. It never modifies its input or shares its array · source: default (finder E07; §4.3 "never modifies argv") · by: feature-tdd
- D?? · 2026-12-09 · When a report came back, the l1-only wrapper's BlockPhase reason starts with the report's verdict, even when the wrapped call also returned an error (for example pass plus a failed save gives `pass (ablation l1-only): …`). The error code is used only when there is no report · source: R21 text (E26's wording is read as the no-report case) · by: feature-tdd
- D?? · 2026-12-09 · The l1-only wrapper treats a nil report with a nil error as a failure. Verify is blocked with a reason ending in ` (ablation l1-only): see the latest verify report`. No audit entry, no gate, no panic · source: default, fail closed (finder E36) · by: feature-tdd
- D?? · 2026-12-09 · A cancellation (`errors.Is` `context.Canceled` or `context.DeadlineExceeded`, or exit 10) makes no audit entry and no phase call after the wrapped loop · source: R21, S54 R16 · by: feature-tdd
- D?? · 2026-12-09 · `TaskAblationFromEvents` returns `problem` as the text after `unknown_ablation:` (`conflicting`, `undecodable`, or the unknown name), with a blank name whenever there is a problem. Data that is not a JSON object is `undecodable` · source: §4.6 constants (finder E37) · by: feature-tdd
- D?? · 2026-12-09 · `CommonAblation` counts only rows with status `scored`. A blank next to a name gives `mixed`, and zero rows give `""` · source: R27 "scored tasks", Q12 (finder E39) · by: feature-tdd
- D?? · 2026-12-09 · A verified task without an ablation gets `verified_basis: "full_ladder"` (R26). The D10 "byte for byte" promise covers the `ablation` keys, which are absent when blank · source: R26 over D10 · by: feature-tdd
- D?? · 2026-12-09 · `AblatedPipelineDependencies` names the missing no-research service as `gap service`, `design service` or `fix loop service` in `ErrAblationNotAvailable.Missing` · source: §4.8 example (`design service`) · by: feature-tdd
- D?? · 2026-12-09 · `ErrAblatedGateNotDeployable` for `gaps_acknowledged` ends `run forge research without --ablation first` · source: §4.8 ("`forge research` for gaps_acknowledged") · by: feature-tdd
- D?? · 2026-12-09 · A failed workspace-marker check is `ErrReadingExecInput` with `Flag: "ablation"`, so the message says `--ablation` · source: R36, `internal/apperrors/exec_errors.go:93` · by: feature-tdd
- D?? · 2026-12-09 · `BenchWorkspaceMarkerExists` is true only for a regular file in an absolute folder. A blank or relative folder, a marker that is a folder and a dangling link are all false with no error. A stat failure other than "not found" is an error · source: default, fail closed (finder E20, E22) · by: feature-tdd
- D?? · 2026-12-09 · The deploy guard treats a nil `*ProjectState` with a nil error as "no ablated gate" and calls the wrapped Deploy (S51 does its own gate checks). The `ablated (` prefix match is case-sensitive and only matches at the start of the note · source: default (finder E40) · by: feature-tdd
- D?? · 2026-12-09 · The ablated `DecideGaps` makes no phase call when it refuses (missing file, already passed, gaps present). On success only the order AppendAudit → RecordGate → CompletePhase is pinned. A retry after a later failure may add a second audit line · source: R14, R15 (finder E29) · by: feature-tdd
- D?? · 2026-12-09 · A failed `ablation_applied` emit is logged at WARN level · source: R10 ("log a warning") · by: feature-tdd
- D?? · 2026-12-09 · `--ablation` given twice keeps the last value (pflag string flag), and Validate then checks it · source: Cobra/pflag behaviour (finder E04) · by: feature-tdd
- D?? · 2026-12-09 · The S75 service tests live in new files inside the Owns globs (`ablation_plan_test.go`, `ablation_plan_fakes_test.go`, `ablation_plan_deploy_guard_test.go`, `gap_service_ablation_test.go`, `bench_ab_service_ablation_test.go`, `exec_service_ablation_test.go`, `design_service_inputs_test.go`) to keep merges small. `exec_service_test.go` gains only `BenchWorkspaceMarkerExists` and two fields on the S72 fake, because `ExecInputOpener` gains that method. `loadDesignInputs` lives in `design_service.go` (D300-style merge), and T20 already holds, so no production change is needed there · source: simple-code "Features read like a story", §5 rows 10/14/15 · by: feature-tdd
