# S62 test manifest · Fix loop

The rows are unit and command tests in `internal/config`, `internal/apperrors`, `internal/repositories`,
`internal/services` and `internal/cli`. In Go a missing type stops the whole test package from compiling, so every row
written here is "red: compile". The lists below come from `go test -gcflags=-e` (each package's undefined names). Only
these five packages fail `go test ./...`; every other package stays green.

I also type-checked every test against throwaway stubs with the §4 signatures, in a scratch copy outside the repo.
`go vet` was clean. Against those do-nothing stubs, all 53 test functions fail on assertions and none panics. Four index
expressions were given a `Fatalf` length guard first, so a half-built loop fails cleanly instead of panicking. So the
only reason a row is red is the missing production code. No row is green before the change.

Undefined names per package (first compile errors):
- `internal/config`: FixConfig, LoadFixConfig, FixMaxTriesEnvName, FixTokenBudgetEnvName, DefaultFixMaxTries,
  DefaultFixTokenBudget, MaxFixTriesLimit, MinFixTokenBudget, MaxFixTokenBudget
- `internal/apperrors`: ErrFixBudgetExhausted, NewErrFixBudgetExhausted, NewErrFixBuilderUnavailable,
  NewErrSavingBlockedReport, NewErrFixMisconfigured
- `internal/repositories`: NewBlockedReportRepository, models.BlockedReport, models.FixAttempt, models.FixDiffSummary,
  models.CurrentBlockedReportSchemaVersion, models.BlockedStop*, models.FixOutcome*
- `internal/services`: FixTarget, PickFixTarget, FixEvidenceFor, FixAttemptNotes, FixBodyHash, SummarizeBodyChange,
  FixBudget, FixBudgetUsage, FixTryAllowed, FixTokensForTry, FixBlockedReason, FixInfraRetryLimit, MinFixTokensPerTry,
  FixLoopService, FixLoopRequest, FixLoopOutcome, FixLoopDependencies, FixLoopSettings, NewFixLoopService,
  UseConfiguredFixTries, repositories.NewBlockedReportRepository, apperrors.ErrFix*/ErrSavingBlockedReport, models.*
- `internal/cli`: newVerifyCommandWithFixLoop, services.FixLoopService/FixLoopRequest/FixLoopOutcome/UseConfiguredFixTries,
  models.BlockedReport, models.BlockedStop*, apperrors.NewErrFixBudgetExhausted

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R24 | TestLoadFixConfigReadsDefaultsAndRejectsBadValues | internal/config/fix_config_test.go | red: compile (undefined: LoadFixConfig, FixConfig) |
| T02 | R19, R21 | TestFixErrorsKeepExitCodesMessagesAndCauses, TestErrFixBudgetExhaustedKeepsItsFields | internal/apperrors/fix_errors_test.go | red: compile (undefined: NewErrFixBudgetExhausted, ErrFixBudgetExhausted …) |
| T03 | R19 | TestSaveBlockedReportWritesTheExampleAndAddsSuffixes | internal/repositories/blocked_report_repository_test.go | red: compile (undefined: NewBlockedReportRepository, models.BlockedReport) |
| T04 | R21 | TestSaveBlockedReportReturnsStorageErrorRaw | internal/repositories/blocked_report_repository_test.go | red: compile (undefined: NewBlockedReportRepository) |
| T05 | R18 | TestFixTryAllowedStopsOnTriesAndTokens | internal/services/fix_budget_test.go | red: compile (undefined: FixTryAllowed, FixBudget, FixBudgetUsage) |
| T06 | R19 | TestFixBlockedReasonWritesOneSentencePerStopReason | internal/services/fix_budget_test.go | red: compile (undefined: FixBlockedReason, FixTarget) |
| T07 | R06, R07 | TestPickFixTargetChoosesTheLowestFailingLayerAndNode | internal/services/fix_loop_service_target_test.go | red: compile (undefined: PickFixTarget, FixTarget) |
| T08 | R08 | TestFixEvidenceForKeepsOnlyAllowlistedFieldsWithinLimits | internal/services/fix_loop_service_evidence_test.go | red: compile (undefined: FixEvidenceFor) |
| T09 | R14, R16 | TestFixBodyHashAndSummarizeBodyChange | internal/services/fix_loop_service_evidence_test.go | red: compile (undefined: FixBodyHash, SummarizeBodyChange, FixAttemptNotes) |
| T10 | R01 | TestNewFixLoopServiceRejectsMissingDependencies | internal/services/fix_loop_service_test.go | red: compile (undefined: NewFixLoopService, FixLoopDependencies, apperrors.ErrFixMisconfigured) |
| T11 | R01, R02 | TestRunFixLoopReturnsAPassingRunWithoutCallingTheBuilder | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries, FixLoopOutcome) |
| T12 | R03 | TestRunFixLoopReturnsBlockedAndOtherErrorsUnchanged | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T13 | R05 | TestRunFixLoopWithZeroTriesBehavesLikeVerify | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T14 | R09, R15, R17 | TestRunFixLoopRepairsAFailingNodeAndRerunsTheFailedLayerThenTheFullRequest | internal/services/fix_loop_service_test.go | red: compile (undefined: FixLoopOutcome, UseConfiguredFixTries) |
| T15 | R10, R16, R18, R19 | TestRunFixLoopWritesABlockedReportWhenTriesRunOut | internal/services/fix_loop_service_test.go | red: compile (undefined: apperrors.ErrFixBudgetExhausted, models.BlockedStopTriesExhausted) |
| T16 | R18 | TestRunFixLoopStopsWhenTheTokenBudgetIsSpent | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTokenBudgetExhausted) |
| T17 | R14 | TestRunFixLoopStopsOnARepeatedFix | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopRepeatedFix) |
| T18 | R11 | TestRunFixLoopCountsAnInvalidAnswerAndPassesTheProblemOn | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T19 | R12 | TestRunFixLoopCountsBuilderTurnAndBudgetStops | internal/services/fix_loop_service_test.go | red: compile (undefined: models.FixOutcomeBuilderTurnLimit, models.FixOutcomeBuilderBudget) |
| T20 | R04, R13 | TestRunFixLoopRetriesInfrastructureErrorsWithoutUsingTries | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T21 | R04, R13 | TestRunFixLoopReturnsInfrastructureErrorsWhenTheRetryLimitIsSpent | internal/services/fix_loop_service_test.go | red: compile (undefined: apperrors.ErrFixBuilderUnavailable) |
| T22 | R16 | TestRunFixLoopMovesOnToTheNextFailingLayer | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTriesExhausted) |
| T23 | R07, R19 | TestRunFixLoopBlocksAtOnceWhenNothingIsFixable | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopNotFixable) |
| T24 | R20 | TestRunFixLoopAuditsTheBlockOnlyForFullRuns | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTriesExhausted) |
| T25 | R21 | TestRunFixLoopReturnsSaveAndPhaseErrors | internal/services/fix_loop_service_test.go | red: compile (undefined: apperrors.ErrSavingBlockedReport) |
| T26 | R22 | TestRunFixLoopStopsWhenCancelled | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T27 | R23 | TestRunFixLoopReturnsWriterAndLoadErrorsUnchanged | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T28 | R28 | TestRunFixLoopLogsTriesWithoutPromptsOrBodies | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTriesExhausted) |
| T29 | R29 | TestVerifyUntilGreenUsesTheConfiguredTries | internal/services/fix_loop_service_test.go | red: compile (undefined: FixLoopService via newService) |
| T30 | R25, R26 | TestVerifyCommandWithFixBudgetPrintsTheFixLine | internal/cli/verify_command_fix_test.go | red: compile (undefined: newVerifyCommandWithFixLoop, services.FixLoopRequest) |
| T31 | R25 | TestVerifyCommandRejectsAnOutOfRangeFixBudget | internal/cli/verify_command_fix_test.go | red: compile (undefined: newVerifyCommandWithFixLoop) |
| T32 | R19, R26 | TestVerifyCommandPrintsTheBlockedReportPathAndExitsSeven | internal/cli/verify_command_fix_test.go | red: compile (undefined: newVerifyCommandWithFixLoop, apperrors.NewErrFixBudgetExhausted) |
| T33 | R27 | TestVerifyCommandWithoutFixLoopKeepsS54BehaviourAndRejectsFixBudget | internal/cli/verify_command_fix_test.go | red: compile (undefined: newVerifyCommandWithFixLoop) |
| T34 | R26 | TestVerifyCommandWithFixLoopPrintsOnlyJSONOnStdout | internal/cli/verify_command_fix_test.go | red: compile (undefined: services.FixLoopOutcome) |
| T35 | R15, R17 | TestVerifyRepairsAFailingNodeWithTheScriptedBuilder | tests/e2e/wave_08_e2e_test.go | not written here: e2e (handed to wire-wave-8, S68) |
| T36 | R19, R20 | TestVerifyWritesABlockedReportWhenTheFixBudgetRunsOut | tests/e2e/wave_08_e2e_test.go | not written here: e2e (handed to wire-wave-8, S68) |
| T37 | R25 (new; finder E01, E02) | TestVerifyCommandReadsFixBudgetAsAWholeNumberInRange | internal/cli/verify_command_fix_test.go | red: compile (undefined: newVerifyCommandWithFixLoop) |
| T38 | R01, R25 (new; finder E03) | TestRunFixLoopRejectsABadTriesValueOrRequestBeforeVerifying | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T39 | R24 (new; finder E04, E05, E06) | TestLoadFixConfigAcceptsBoundariesAndReadsOnlyWholeNumbers | internal/config/fix_config_test.go | red: compile (undefined: LoadFixConfig, FixConfig) |
| T40 | R10, R18 (new; finder E08) | TestFixBudgetNeverGoesNegativeWhenTheBuilderOverspends | internal/services/fix_budget_test.go | red: compile (undefined: FixBudget, FixTryAllowed, FixTokensForTry) |
| T41 | R03, R05 (new; finder E10) | TestRunFixLoopReturnsAFailWithoutAReportUnchanged | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T42 | R06, R07 (new; finder E11) | TestRunFixLoopBlocksWhenTheFailVerdictHasNoFailingLayer | internal/services/fix_loop_service_test.go | red: compile (undefined: PickFixTarget, models.BlockedStopNotFixable) |
| T43 | R06, R07 (new; finder E13–E16) | TestPickFixTargetHandlesUnknownNodesMixedNodeIDsAndMixedCovers | internal/services/fix_loop_service_target_test.go | red: compile (undefined: PickFixTarget, FixTarget) |
| T44 | R08 (new; finder E17, E18, E20) | TestFixEvidenceForKeepsExactLimitsAndCountsFailures | internal/services/fix_loop_service_evidence_test.go | red: compile (undefined: FixEvidenceFor) |
| T45 | R11 (new; finder E21) | TestRunFixLoopCountsEveryParseFailureAsAnInvalidAnswer | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTriesExhausted) |
| T46 | R11 (new; finder E22) | TestRunFixLoopPassesOnlyTheLatestAnswerProblemAndClearsIt | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTriesExhausted) |
| T47 | R14 (new; finder E24) | TestRunFixLoopKeepsTheTriedBodiesPerNode | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T48 | R14, R18 (new; finder E25) | TestRunFixLoopReportsARepeatedFixOnTheLastTry | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopRepeatedFix) |
| T49 | R22 (new; finder E26) | TestRunFixLoopStopsWhenCancelledAfterTheBodyIsWritten | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T50 | R03 (new; finder E27) | TestRunFixLoopReturnsARerunsBlockedOrOtherErrorUnchanged | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T51 | R15 (new; finder E29) | TestRunFixLoopKeepsTheRequestScopeAndSkipsADuplicateRerun | internal/services/fix_loop_service_test.go | red: compile (undefined: UseConfiguredFixTries) |
| T52 | R19 (new; finder E34) | TestSaveBlockedReportNamesTheFileByTheUTCMinute | internal/repositories/blocked_report_repository_test.go | red: compile (undefined: NewBlockedReportRepository) |
| T53 | R19, §4.7 run id (new; finder E34) | TestRunFixLoopUsesUTCForRunIDsAndTheBlockedReport | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTriesExhausted) |
| T54 | R19, R20 (new; finder E35, E36) | TestRunFixLoopTwiceAfterABlockSavesASecondReportAndAudit | internal/services/fix_loop_service_test.go | red: compile (undefined: models.BlockedStopTriesExhausted) |

Shared test helpers (no rows of their own): `internal/services/fix_loop_service_fakes_test.go` holds the spec,
report and answer builders and the fakes `fixLoopFakeVerifyService`, `fixLoopFakePhaseService`, `fixLoopFakeSpecService`,
`fixLoopFakeIntentService`, `fixLoopFakeProfileService`, `fixLoopFakeCoreAdapter` and `fixLoopProjectStore`. Every new
package-level name starts with `fixLoop`, `fixTarget`, `fixEvidence`, `fixConfig`, `blockedReport` or `verifyFixCommand`.
The cli tests reuse S54's `verifyCommandFakeService`, `verifyCommandOutcome` and `verifyCommandContextKey`.

## Edge cases from edge-case-finder (step 2)

- E01 blank, non-numeric or decimal `--fix-budget`: new row T37.
- E02 `--fix-budget 0` and `10`: new row T37 (both accepted). T33 covers 0 on S54's constructor.
- E03 a tries value of -2 or 11 in `RunFixLoop`: new row T38. On the CLI, -1 is in T31.
- E04 blank, padded, `+3`, `03`, `3.0` in `FORGE_FIX_MAX_TRIES`: new row T39 (see decision 6).
- E05 token budget edges 1000 and 10000000, and an overflowing number: new row T39.
- E06 both variables bad: new row T39 (tries are reported first).
- E07 a profile budget below the remaining tokens, and exactly 1000 against 999 left: covered by T05 ("profile is smaller", "exactly 1000 tokens left", "999 tokens left").
- E08 the builder overspends: new row T40.
- E09 zero or missing `Usage` on an `error` stop: covered by T20 ("builder errors": a call error adds 0, an `error` stop adds its 200 tokens and uses no try).
- E10 `ErrVerificationFailed` with a nil report: new row T41.
- E11 a `fail` verdict with no failing layer: new row T42.
- E12 a failing node of a kind without a body: covered by T07 ("L1 node kind without a body").
- E13 an L2 edge `From` not in the spec: new row T43.
- E14 L3 failures with mixed node ids: new row T43.
- E15 L4 covered by nodes with and without a body: new row T43.
- E16 an L4 criterion missing from the intent: new row T43 (see decision 4).
- E17 text exactly at the 200 and 500 rune limits: new row T44. The cut with emoji is in T08.
- E18 0, 10 and 11 failures: new row T44.
- E19 the judge note leaking: covered by T08 and T07 ("L4 has the intent text and not the judge note").
- E20 newlines, control characters and prompt-injection text: new row T44 (see decision 5).
- E21 an answer that is invalid JSON, empty, or has an extra key: new row T45.
- E22 two invalid answers, then a valid one: new row T46.
- E23 the body versus prompt separator: covered by T09.
- E24 tried bodies kept per node: new row T47.
- E25 `repeated_fix` on the last try: new row T48.
- E26 a cancel after the write and before the re-run: new row T49. A cancel during the builder run is in T26.
- E27 a re-run returning a non-fail error: new row T50.
- E28 the re-run passes, then the original request fails another layer: covered by T22 (the third verify run is the original request failing L2, and try 2 targets L2).
- E29 the top layer already equals the target, `--node`, or a scoped run: new row T51.
- E30 the infra limit shared by verify and the builder: covered by T20 and T21 ("limit shared by verify and builder").
- E31 blocked report name collisions and past `-99`: covered by T03.
- E32 a missing `reports/`, or a relative or spaced `FORGE_DIR`: partly covered. A missing `reports/` folder is covered by T03 and T15, which use an empty memory store. A relative or spaced `FORGE_DIR` is out of scope for unit tests: the repository returns FORGE_DIR-relative paths (T03, T24 detail), and resolving `FORGE_DIR` is the real binary's job, run by the e2e row T36 (wire-wave-8).
- E33 a save that fails halfway: covered by T04 and T25. Atomic writes belong to `LocalFileStore` by the repo rule.
- E34 a non-UTC `CreatedAt` or clock: new rows T52 (repository) and T53 (service run id and report).
- E35 `AppendAudit` failing after the save: covered by T25. The rerun that follows is new row T54.
- E36 running verify twice after a block: new row T54.
- E37 S54 phase errors passed through: covered by T12 ("phase out of order") and T50.
- E38 the spec changing during the loop, or missing or corrupt: a missing or corrupt spec is covered by T27 ("spec load fails"). The mid-loop change is covered by T15, which loads the spec once per loop (see decision 11).
- E39 an old-schema or corrupt `verify-*.json`: out of scope. The loop uses the in-memory `VerifyOutcome` S54 returns and never re-reads a report file.
- E40 unicode node ids and messages in the logs: covered by T28. No body, prompt or failure message reaches the log.
- Code note, an error from `NodeBodyWriter.PathsFor`: covered by T27 ("writer refuses the body path": `ErrBuildWriteNotAllowed` unchanged, exit 2, no builder run).

## Decisions taken in this stage (to be appended to decisions.md as D??)

1. `NewFixLoopService` also checks its settings (T10). A relative `ProjectDirectory`, `MaxTries` outside 0–10, or a
   `TokenBudget` below 1000 is `ErrFixMisconfigured` whose `Dependency` names the setting.
2. `RunFixLoop` checks the tries value itself (T38). A value other than 0–10 or `UseConfiguredFixTries` is
   `ErrInvalidInput{fix-budget, "must be between 0 and 10"}`, and `request.Validate()` runs before any verify run.
3. A `fail` verdict whose layers name no failing layer (T42) gives `not_fixable` with the reason
   `the report has no failing layer`, 0 attempts and no builder run. A failing run without a report (T41) is
   returned unchanged.
4. An unknown node gives `node <id> (kind ) has no builder-written body`, with an empty kind (T43). An L4 criterion
   missing from the intent is still targeted, with an empty message and a nil `Criterion` (T43). The judge note never
   stands in for the missing text.
5. Evidence text is passed through without changes apart from the rune cuts (T44). Containing prompt injection is the
   job of S46's `BuildNodePrompt`, which escapes the closing data tag.
6. `LoadFixConfig` uses S02's `readIntEnvOrDefault` as it is (T39). An empty value means the default. `+3` and `03` are
   accepted because `strconv.Atoi` accepts them. Spaces, decimals and an overflowing number give `must be a whole number`.
   `FORGE_FIX_MAX_TRIES` is checked before `FORGE_FIX_TOKEN_BUDGET`.
7. `FixTokensForTry` never goes below 0 (T40). `FixBlockedReason` prints the real tokens used, even above the budget.
8. A builder stop of `aborted` while the context is still live is `ErrVerificationCancelled` wrapping
   `context.Canceled` (T26), so callers can always test `errors.Is(err, context.Canceled)`.
9. The builder request copies S46's `buildService` request (T14): model and max turns from the profile, read-only
   tools, run id from the first 3 random bytes in UTC, and prompt before body when writing. `FixAttempt.Diff.Files` lists
   every path written, which for an `llm` node is the prompt and then the body.
10. `FixAttempt.Problem` holds the `ParseNodeBodyOutput` error text for `invalid_answer` only (T45, T46). The next
    prompt gets only the latest problem, and a valid answer clears it.
11. Spec, intent and profile are loaded once per loop (T15). A spec edited during the loop is not seen, and every body
    is written with the spec hash loaded at the start of the loop.
12. The re-run copies the original request with only `TopLayer` changed, keeping `K`, `Full` and `ScopedNodeIDs`.
    It is skipped when the target layer equals `EffectiveTopLayer()`, so `--node` counts as L1 (T51).
13. A `--fix-budget` flag that does not parse is `ErrInvalidInput` for field `fix-budget` (T37). The range check is
    done in the command before `RunFixLoop` (T31). S54's constructor accepts `--fix-budget 0` and runs plain verify (T33).
14. R26 output (T32): the fix line is printed only when at least one try ran. The `blocked report:` line is printed
    whenever a report was saved, including `not_fixable` with 0 tries. An error before any report prints nothing on stdout.
15. R28 log shape (T28): the info line per try has the outcome and the node id as attribute values. The warn line has
    the stop reason and the blocked report path as attribute values.
