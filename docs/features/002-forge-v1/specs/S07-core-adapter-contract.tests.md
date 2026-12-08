# S07 · Core adapter contract: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S07-core-adapter-contract` (base `feature/002-forge-v1`).
Rows T01–T34 come from spec §7. Rows T35–T55 are new. They come from the edge-case-finder list (step 2, below).
"red: compile" means the package does not build, so every test in it fails. The missing names are given in brackets.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R26 | TestCoreErrorsReportTheirExitAndErrorCodes | `internal/services/event_log_service_test.go` | red: compile (no non-test Go files in internal/adapters; undefined: apperrors.NewErrCoreScriptInvalid …NewErrRecordingBuildCost) |
| T02 | R01 | TestAdaptersImportOnlyTheStandardLibraryAndForge | `internal/adapters/core_adapter_imports_test.go` | red: compile (no non-test Go files in internal/adapters). Once it compiles, it also fails with fewer than 3 contract files |
| T03 | R01 | TestEventTypesListsTwelveUniqueTypes | `internal/adapters/core_adapter_imports_test.go` | red: compile (undefined: adapters.EventTypes, EventType* constants) |
| T04 | R01 | TestAgentRunRequestEncodesAsSnakeCaseWithRawSchema | `internal/adapters/core_adapter_imports_test.go` | red: compile (undefined: adapters.AgentRunRequest, AgentRunResult) |
| T05 | R02 | TestLoadCoreConfigUsesDefaultsForUnsetOrEmptyValues | `internal/config/core_config_test.go` | red: compile (undefined: CoreEnvName, CoreScriptEnvName, BuilderModelEnvName, HelperModelEnvName, CoreConfig, LoadCoreConfig, DefaultBuilderModel, CoreScripted, DefaultCore) |
| T06 | R03 | TestLoadCoreConfigRejectsBadCoreSettings | `internal/config/core_config_test.go` | red: compile (undefined: LoadCoreConfig and the core constants) |
| T07 | R04, R05 | TestScriptedCoreRejectsInvalidScripts | `internal/adapters/scripted_script_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter, apperrors.ErrCoreScriptInvalid) |
| T08 | R06, R07 | TestScriptedCoreReplaysTheMatchingEntry | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter, RunStartedData, UsageData, RunFinishedData …) |
| T09 | R06 | TestScriptedCoreMatchesFirstEntryAndCountsUses | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter, apperrors.ErrScriptedCallUnmatched) |
| T10 | R08 | TestScriptedCoreWithoutAMatchReturnsUnmatched | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: apperrors.ErrScriptedCallUnmatched) |
| T11 | R09 | TestScriptedCoreRefusesToInventStructuredOutput | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter) |
| T12 | R10 | TestScriptedCoreFailureEntryEmitsErrorAndReturnsUpstream | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: apperrors.ErrCoreUpstream, adapters.StopReasonError) |
| T13 | R11 | TestScriptedCoreStopsWhenTheContextIsCancelled | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.StopReasonAborted) |
| T14 | R12 | TestScriptedCoreStopsWhenTheSinkFails | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter; testutil.RecordingEventSink cannot build without adapters) |
| T15 | R13 | TestScriptedCoreForkNumbersForksAndRejectsBlankIds | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter) |
| T16 | R06 | TestScriptedCoreIsSafeUnderConcurrentRuns | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.CoreAdapter). Run with `go test -race` |
| T17 | R14 | TestScriptedJudgeReplaysMatchesAndFailures | `internal/adapters/scripted_judge_adapter_test.go` | red: compile (undefined: adapters.NewScriptedJudgeAdapter, JudgeRequest) |
| T18 | R15 | TestEventRepositoryAppendsAndListsLinesInOrder | `internal/repositories/event_repository_test.go` | red: compile (no non-test Go files in internal/adapters; undefined: NewEventRepository) |
| T19 | R24 | TestEventRepositoryRejectsACorruptLineWithItsNumber | `internal/repositories/event_repository_test.go` | red: compile (undefined: NewEventRepository, apperrors.ErrEventLogCorrupt) |
| T20 | R25 | TestSessionRepositorySavesAndFindsARecord | `internal/repositories/session_repository_test.go` | red: compile (undefined: NewSessionRepository, adapters.SessionRecord) |
| T21 | R15 | TestEmitStampsTimeVersionAndAppendsOneLine | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService, NewPassThroughEventRedactor, EventLogService, BuildCostRecorder, EventRedactor) |
| T22 | R16 | TestEmitRejectsInvalidEvents | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService, apperrors.ErrInvalidEvent) |
| T23 | R17 | TestEmitRedactsAndCapsEventData | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService, EventRedactor) |
| T24 | R18 | TestEmitReturnsSavingErrorWhenAppendFails | `internal/services/event_log_service_test.go` | red: compile (undefined: apperrors.ErrSavingEvent) |
| T25 | R19 | TestRunFinishedSavesTheSessionAndAddsTheCost | `internal/services/event_log_service_test.go` | red: compile (undefined: adapters.RunFinishedData, SessionRecord) |
| T26 | R20 | TestRunFinishedWithUnsafeIdsOrCostIsRejected | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService) |
| T27 | R22 | TestRunFinishedAddsOnlyTheNewCostOfAResumedSession | `internal/services/event_log_service_test.go` | red: compile (undefined: repositories.NewSessionRepository, NewEventLogService) |
| T28 | R21 | TestRunFinishedReportsSessionAndCostFailures | `internal/services/event_log_service_test.go` | red: compile (undefined: apperrors.ErrSavingSession, ErrRecordingBuildCost) |
| T29 | R23 | TestListEventsFiltersByRunInFileOrder | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService) |
| T30 | R24 | TestListEventsReturnsLoadingErrorForCorruptOrUnreadableLog | `internal/services/event_log_service_test.go` | red: compile (undefined: apperrors.ErrLoadingEvents, ErrEventLogCorrupt) |
| T31 | R25 | TestFindSessionHandlesUnsafeMissingAndUnreadableIds | `internal/services/event_log_service_test.go` | red: compile (undefined: apperrors.ErrSessionNotFound, ErrLoadingSession) |
| T32 | R07, R19 | TestScriptedRunThroughEventLogAddsBuildCost | `internal/services/event_log_service_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter, NewEventLogService) |
| T33 | R03 | TestInvalidCoreSettingDoesNotBreakVersion | `tests/e2e/wave_01_e2e_test.go` (S11) | not written here: handed to wire-wave-1 (S11) per spec §7 and §8 |
| T34 | R16, R01 | TestEmitAcceptsAnOutcomeCheckEvent | `internal/services/event_log_service_test.go` | red: compile (undefined: adapters.OutcomeCheckPayload, EventTypeOutcomeCheck) |
| T35 | R05 | TestScriptedCoreRejectsEmptyTruncatedAndTrailingDataScripts | `internal/adapters/scripted_script_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter) |
| T36 | R04 | TestScriptedCoreLoadsARelativeScriptPathOnce | `internal/adapters/scripted_script_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter) |
| T37 | R05 | TestScriptedJudgeRejectsInvalidJudgeEntries | `internal/adapters/scripted_script_test.go` | red: compile (undefined: adapters.NewScriptedJudgeAdapter) |
| T38 | R08 | TestScriptedCoreUnmatchedExcerptCutsOnlyLongPrompts | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: apperrors.ErrScriptedCallUnmatched) |
| T39 | R09 | TestScriptedCoreStructuredOutputCheckUsesAnyNonEmptySchemaAndSpendsNoUse | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter) |
| T40 | R08, R09, R11 | TestScriptedCoreChecksTheContextBeforeMatching | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.StopReasonAborted) |
| T41 | R11 | TestScriptedCoreStopsBeforeLaterEventsWhenCancelledLate | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.Event, StopReasonAborted) |
| T42 | R12 | TestScriptedCoreReturnsTheSinkErrorFromAnyEvent | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter) |
| T43 | R13 | TestScriptedCoreForkRejectsWhitespaceIdsAndCancelledContexts | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.NewScriptedCoreAdapter) |
| T44 | R10 | TestScriptedCoreFailureEventsCarryMessageSessionAndUsage | `internal/adapters/scripted_core_adapter_test.go` | red: compile (undefined: adapters.ErrorData, UsageData, RunFinishedData) |
| T45 | R14 | TestScriptedJudgeMatchesMaterialsAsRawText | `internal/adapters/scripted_judge_adapter_test.go` | red: compile (undefined: adapters.NewScriptedJudgeAdapter) |
| T46 | R03 | TestLoadCoreConfigIgnoresTheScriptUnlessCoreIsScripted | `internal/config/core_config_test.go` | red: compile (undefined: LoadCoreConfig, CoreSidecarTypeScript, CoreSidecarPython, CoreScripted) |
| T47 | R16 | TestEmitRejectsBlankRunIdsNullDataAndBrokenJSON | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService) |
| T48 | R15 | TestEmitOverwritesACallerSchemaVersion | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService) |
| T49 | R17, R23 | TestEmitCapsDataAtExactlyTheLimitAndReadsItBack | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService) |
| T50 | R15 | TestEmitKeepsHTMLCharactersAndUnicodeAsWritten | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService) |
| T51 | R20 | TestRunFinishedChecksSessionIdLengthFirstCharacterAndResumedId | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService, adapters.RunFinishedData) |
| T52 | R16, R20 | TestRunFinishedWithUndecodablePayloadIsRejected | `internal/services/event_log_service_test.go` | red: compile (undefined: NewEventLogService) |
| T53 | R21, R22 | TestRunFinishedWithUnreadableSessionRecordReturnsLoadingError | `internal/services/event_log_service_test.go` | red: compile (undefined: apperrors.ErrLoadingSession) |
| T54 | R23 | TestEventRepositoryReadsLinesLongerThanSixtyFourKilobytes | `internal/repositories/event_repository_test.go` | red: compile (undefined: NewEventRepository) |
| T55 | R26 | TestCoreWrappingErrorsWithoutACauseStillPrintAMessage | `internal/services/event_log_service_test.go` | red: compile (undefined: apperrors.NewErrEventLogCorrupt …NewErrRecordingBuildCost) |

Test helpers and data written in this stage: `internal/testutil/core_fakes.go` (`RecordingEventSink`, `RecordingBuildCostRecorder`,
`ReplacingEventRedactor`, spec §4.9), and five fixtures in `internal/testutil/testdata/scripts/`: `core_pipeline.json` (§4.5 as written),
`core_max_uses.json`, `invalid_unknown_field.json`, `invalid_schema_version.json`, `judge_only.json`.

Commands run (2026-12-09, go1.26.5): `go test` on `./internal/adapters/`, `./internal/config/`, `./internal/repositories/`,
`./internal/services/`, `./internal/testutil/`, `./internal/cli/`, `./internal/storage/`. All fail to build with the missing names above.
`./internal/apperrors/` still passes because no S07 test lives there (Q07). `gofmt -l .` prints nothing. `go vet -tags e2e ./tests/...` passes.
Type check: every test file was vetted in a throwaway scratch copy against signature-only stubs of spec §4.1–§4.8. `go vet ./internal/...` passed.
The stubs were deleted and never entered the worktree. This shows the tests compile against the spec's names once production code exists.
`.claude/scripts/check_changed_paths.sh tests-only feature/002-forge-v1` prints `check_changed_paths: ok (tests-only)`.
Not run: `make verify`, `make test-race`, `make cover`, `make lint` (golangci-lint is not installed, so it prints NOT RUN). These belong to feature-execute.

Side effect for feature-execute: `internal/testutil/core_fakes.go` imports `harness_cli/internal/adapters`, so every package whose tests import
`testutil` (cli, storage, services, repositories) cannot build until `internal/adapters` has its production files. Config tests do not import it.
`make test` is red as a whole until then.

## Edge cases found in step 1 and not in spec §7 (step 2)

The finder already marked these as covered by §7 rows, so nothing changes: E01, E02, E09, E10, E11, E14, E26, E27, E29, E30, E33, E34, E38, E44, E51, E56 (T27 E27), E57 (first half),
E71, E74, E77, E79.

| edge case | decision | row / reason |
|---|---|---|
| E03 permission-denied script | covered | T07 "missing file" exercises the same read failure and the same `cannot read the script:` reason. A chmod-based case would not work when the tests run as root |
| E04 empty file, truncated, trailing data `{} {}` | new row | T35 |
| E05 relative `FORGE_CORE_SCRIPT` and a later working-folder change | new row | T36 |
| E06 string `schema_version` | covered (case added) | T07 "schema_version is a string", plus a `schema_version 0` case |
| E07 judge entry with both or neither result and failure | new row | T37 |
| E08 judge blank failure message, negative max_uses, null or array verdict | new row | T37, with the prefix `judge entry <i>:` (decision below) |
| E12 prompt of 80 runes or fewer | new row | T38 |
| E13 empty prompt or newlines in the excerpt | new row (empty) / out of scope (newlines) | T38 covers the empty prompt. The excerpt is not rewritten. Escaping for display belongs to the error message, and the spec does not define it |
| E15 blank request profile | covered (case added) | T09 "a blank request profile matches nothing" |
| E16 schema `{}` or `null` counts as asking | new row | T39 |
| E17 the R09 refusal must not spend a use | new row | T39 |
| E18 cancel just before usage or run_finished, or during a failure entry | new row | T41 |
| E19 cancelled and unmatched | new row | T40 (the context is checked first) |
| E20 cancelled and missing structured output | new row | T40 |
| E21 sink fails on run_started or run_finished; the use stays spent | new row | T42 |
| E22 sink fails on a failure entry | new row | T42 (the sink error wins) |
| E23 whitespace-only id or a cancelled context for Fork | new row | T43. An unsafe fork id such as `../x-fork-1` is out of scope: R20 and R25 check ids where they become file names |
| E24 `scripted-failed-<i>` session id on a failure | new row | T44 |
| E25 failure usage cost | new row (adapter side) | T44 checks that the failure usage reaches `usage` and `run_finished`. The cost then follows the same R19 path as T25 (stop reason is not inspected) |
| E28 materials_contains against nil or HTML-character materials | new row | T45 |
| E31 model with spaces is not trimmed | covered (case added) | T05 "models are not trimmed" |
| E32 script ignored unless core is scripted; the file is not read by config | new row | T46 |
| E35 future At, monotonic reading | covered / out of scope | T21 keeps any given At (offset case). A monotonic reading never survives JSON, so nothing can be tested |
| E36 whitespace-only run id, `null` data | new row | T47 |
| E37 caller-set schema_version | new row | T48 (overwritten with 1) |
| E39 truncated data bytes must not reach the redactor | new row | T47 (it runs with a `BreakJSON` redactor and still expects `data` rejected) |
| E40 exact 65 536 / 65 537 boundary; size before or after redaction | new row | T49 |
| E41 HTML characters and Unicode unescaped | new row | T50 (service) and T18 (repository line). U+2028 is out of scope: Go's JSON compactor escapes it when escaping is on, and the spec does not ask for it |
| E42 redactor that breaks escaping | covered | T23 E21 (broken JSON stores the marker). The real redactor's quality belongs to S13 |
| E43 half-written append | out of scope | S02 R03 makes `AppendFile` leave no partial write (S02 T05/T44); a truncated last line is reported by T19 |
| E45 id length 128 and 129, first character `.` or `-`, blank | new row | T51 |
| E46 `+Inf` cost | new row | T52 (`1e999` does not decode into float64, so it is rejected as `data`). NaN is in T26 |
| E47 run_finished data with wrong types | new row | T52 |
| E48 unsafe `resumed_from_session_id` | new row | T51 |
| E49 unknown stop reason or blank profile on run_finished | out of scope | R20 lists its checks; extra rejects would drop real sidecar events. Not validated |
| E50 float rounding in cost increments | covered | T27 compares with a 1e-9 tolerance |
| E52 reported cost equals the previous cost | covered (case added) | T27 "an unchanged cost adds nothing" |
| E53 resumed session record unreadable | new row | T53 |
| E54 own session record corrupt | new row | T53 |
| E55 the same run_finished emitted twice | out of scope | No dedupe is specified: a second line is appended, run_count grows and the cost is added again. S17 emits run_finished once per run. Recorded as a decision |
| E57 retry after a recorder failure double counts | out of scope | No retry exists in S07; callers own retries |
| E58 half-written session file | out of scope | Atomic `WriteFile` (storage layer, S02) |
| E59 file of only `\n`, trailing `\n\n`, no final newline | covered (cases added) | T19 |
| E60 CRLF, BOM, line longer than 64 KiB | new row (long line) / out of scope (CRLF, BOM) | T54 (repository, 100 000 bytes) and T49 (service, 65 536 bytes read back). Forge writes only `\n` lines without a BOM. Other writers are not supported |
| E61 line without schema_version | covered (case added) | T19 "line 1 has no schema_version" |
| E62 unknown or whitespace-only run id in ListEvents | covered (assertions added) | T29 |
| E63 large log read into memory | out of scope | No size limit is specified; R23 reads the whole file |
| E64 corrupt session file in FindSession | covered (case added) | T31 "a corrupt record is ErrLoadingSession". A schema_version check or an id/file-name mismatch is out of scope: R25 does not ask for it |
| E65 repository given an unchecked id | out of scope | By design (§4.7): the service checks ids (T26, T31, T51) |
| E66 ids that differ only by case on macOS | out of scope | D17 allows both cases; tests use the memory store. Noted for S17 |
| E67 Windows-reserved names | out of scope | Forge v1 targets macOS and Linux |
| E68 relative or absolute FORGE_DIR with spaces | out of scope | Handled and tested by FileStore (S02); S07 sees only relative paths |
| E69 two forge processes appending | out of scope | Single-goroutine rule (§4.7, Q08) |
| E70 nil RawMessage fields encode as null | covered (subtest added) | T04 "empty optional fields are left out" |
| E72 wrapping error with a nil cause | new row | T55 |
| E73 exit code through `fmt.Errorf("%w")` | covered | T01 wraps every error with `fmt.Errorf` before `ExitCodeFor` |
| E75 nil logger | out of scope | Wiring always passes a logger, as for ProjectService; not user input |
| E76 nil recorder or redactor | out of scope | Same: a wiring bug, caught by S11's e2e runs |
| E78 wrong phase or state | out of scope | S07 adds no command and no phase guard; `Emit` works in any phase (spec §4.9) |

### Decisions taken in this stage (defaults where the spec is open)

- D?? · 2026-12-09 · Script load failures in a judge entry use the prefix `judge entry <i>:` for every rule (exactly one of result or failure, failure message, max_uses, verdict). §4.5 writes `core entry <i>:` in the shared row only, and the verdict row already uses `judge entry` · source: default (edge cases E07, E08; T37) · by: feature-tdd
- D?? · 2026-12-09 · A request "has OutputSchemaJSON" when `len(OutputSchemaJSON) > 0`, so `{}` and `null` ask for structured output. R09 applies only to entries with a `result`; a `failure` entry still returns ErrCoreUpstream · source: default (E16; T39) · by: feature-tdd
- D?? · 2026-12-09 · Scripted `Run` checks the context before matching. A cancelled context wins over unmatched (R08) and over the R09 refusal, and returns stop reason `aborted` with the context error. During a run, cancellation and sink errors win over a failure entry's ErrCoreUpstream · source: default (E18–E20, E22; T40–T42) · by: feature-tdd
- D?? · 2026-12-09 · A scripted entry's use is spent when it is matched under the lock, before the first event. An R09 refusal or an already-cancelled context spends nothing. A sink failure or later cancellation leaves the use spent · source: default (E17, E21; D20; T39, T40, T42) · by: feature-tdd
- D?? · 2026-12-09 · Scripted `Fork`: a whitespace-only id is blank (ErrInvalidInput `session_id`). A cancelled context returns the context error and no id. A refused fork is not counted. The fork counter is per adapter, across all ids · source: default (E23; T43) · by: feature-tdd
- D?? · 2026-12-09 · The unmatched prompt excerpt keeps prompts of 80 runes or fewer whole, with no `…`, and does not rewrite newlines or control characters · source: default (E12, E13; T38) · by: feature-tdd
- D?? · 2026-12-09 · `Emit`: a whitespace-only run id is blank. Only nil or empty `Data` becomes `{}`; a literal `null` is "not a JSON object" (ErrInvalidEvent `data`), checked before the redactor. A caller-set `SchemaVersion` is overwritten with 1 · source: default (E36, E37, E39; T47, T48) · by: feature-tdd
- D?? · 2026-12-09 · The R17 cap applies to the redacted data: exactly 65 536 bytes is kept, and `original_bytes` is the redacted size · source: default (E40; T49) · by: feature-tdd
- D?? · 2026-12-09 · A run_finished payload that does not decode into RunFinishedData (wrong types, an out-of-range number such as 1e999) is ErrInvalidEvent naming `data`. JSON cannot carry NaN, so spec E25's NaN case also gives field `data`. The finite check on `usage.cost_usd` stays as a defence and covers negative costs (field `usage.cost_usd`) · source: default (E25, E46, E47; T26, T52) · by: feature-tdd
- D?? · 2026-12-09 · On run_finished, a session record that exists but cannot be read or decoded (the resumed one or the run's own) gives ErrLoadingSession naming that session. The event line stays (D16), and no cost is added · source: default (E53, E54; T53) · by: feature-tdd
- D?? · 2026-12-09 · `ListEvents` treats a whitespace-only run id as blank (all events). An unknown run id gives an empty, non-nil list · source: default (E62; T29) · by: feature-tdd
- D?? · 2026-12-09 · run_finished is not deduplicated: emitting the same one twice appends two lines, makes run_count 2 and adds the cost twice. Stop reason and profile name are not validated · source: default (E49, E55) · by: feature-tdd
