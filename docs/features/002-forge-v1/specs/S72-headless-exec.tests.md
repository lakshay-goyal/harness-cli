# S72 · Headless exec (`forge exec --json`) — test manifest

Written by `feature-tdd` (steps 2–7) on 2026-12-10. The rows come from spec §7 (T01–T29) plus four new rows (T30–T33)
from the edge-case review. Each test has its row id in a comment above it. Fakes live in the test files and carry the
domain prefix: `exec…` in services, `execCommand…` in cli, `execRequest…` in requests, and `jsonlSinkTest…` /
`outputSchemaTest…` in adapters. That way they cannot clash with S71, which runs in parallel. The fakes §7 names
(`fakePipelineService`, `fakePhaseService`, `fakeExecInputOpener`, `recordingEventSink`, `failingWriter`, `fakeRedactor`)
exist under those prefixed names: `execFakePipelineService`, `execFakePhaseService`, `execFakeInputOpener`,
`execRecordingEventSink`, `execTestFailingWriter` / `jsonlSinkTestFailingWriter`, and `execTestRedactor` /
`jsonlSinkTestRedactor`.

Status was measured on branch `feature/002-S72-headless-exec` before any production change. All five packages fail to
compile because the S72 names are missing. Every compile error is `undefined: …`; there is no other kind. So every row
in those packages is red.

The test code was also checked a second way. It was type-checked and vetted against throwaway stubs with the §4
signatures, in a scratch copy outside the worktree. There, every S72 test failed by assertion and none passed. The S59
persona fixtures were checked against the real `NewBenchTaskRepository`, `CheckPersona` and `NewPersonaPrompter` in
that copy, and they behave as the tests assume.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 (E01–E04; finder E-01, E-02, E-06, E-09) | TestExecRequestValidateRejectsEachBrokenRule, TestExecRequestValidateAcceptsEveryStopAfterPhase | internal/requests/exec_request_test.go | red: compile (undefined: ExecRequest, ExecStopAfterPhases) |
| T02 | R04 (E23; finder E-03, E-23) | TestJSONLEventSinkWritesVersionedEnvelopesWithSequence | internal/adapters/jsonl_event_sink_test.go | red: compile (undefined: adapters.NewJSONLEventSink, adapters.ExecLine) |
| T03 | R05, R20 (finder E-25, E-26) | TestJSONLEventSinkWritesResultAsLastLine, TestJSONLEventSinkLeavesOutTheOutputSchemaWhenNotChecked | internal/adapters/jsonl_event_sink_test.go | red: compile (undefined: adapters.ExecResult, adapters.ExecOutputSchemaCheck) |
| T04 | R13 (E17; finder E-29) | TestJSONLEventSinkKeepsFirstWriteErrorAndSkipsLaterLines, TestJSONLEventSinkWithoutFailuresHasNoWriteError | internal/adapters/jsonl_event_sink_test.go | red: compile (undefined: adapters.NewJSONLEventSink) |
| T05 | R14 (E18; finder E-24) | TestJSONLEventSinkRedactsAndReplacesBrokenLines | internal/adapters/jsonl_event_sink_test.go | red: compile (undefined: adapters.NewJSONLEventSink, adapters.ExecResult) |
| T06 | R11 (D07) | TestTeeEventSinkEmitsToEverySinkAndReturnsFirstError, TestTeeEventSinkWithoutFailuresReturnsNil | internal/adapters/jsonl_event_sink_test.go | red: compile (undefined: adapters.NewTeeEventSink) |
| T07 | R02 (E08; finder E-15, E-16, E-17) | TestReadOutputSchemaFileAcceptsSubsetAndRejectsOthers, TestReadOutputSchemaFileKeepsTheExampleRules, TestReadOutputSchemaFileMissingOrUnreadable | internal/adapters/jsonl_event_sink_output_schema_test.go | red: compile (undefined: adapters.ReadOutputSchemaFile, adapters.MaxOutputSchemaFileBytes, apperrors.ErrExecOutputSchemaInvalid) |
| T08 | R07 (D05, E10; finder E-36, E-37) | TestHeadlessPrompterAnswersMustGapOverrideNo | internal/services/exec_service_prompter_test.go | red: compile (undefined: headlessPrompter, adapters.ExecOverride) |
| T09 | R08 (D06, E12; finder E-38) | TestHeadlessPrompterTurnsDefaultYesIntoNo | internal/services/exec_service_prompter_test.go | red: compile (undefined: headlessPrompter, adapters.ExecOverrideDefaultNeverApproves) |
| T10 | R09 (E13; finder E-39) | TestDefaultsOnlyPrompterUsesDefaultOrReturnsAnswerRequired | internal/services/exec_service_prompter_test.go | red: compile (undefined: defaultsOnlyPrompter, apperrors.ErrExecAnswerRequired) |
| T11 | R11 | TestHeadlessPrompterEmitsQuestionAndAnswerEventsForAnswerFile | internal/services/exec_service_prompter_test.go | red: compile (undefined: headlessPrompter) |
| T12 | R10, R02 (E06, E07; finder E-12) | TestOpenPersonaLoadsFromFolderAndChecksIt, TestExecInputOpenerPassesAnswerFileAndSchemaErrorsThrough | internal/services/exec_service_inputs_test.go | red: compile (undefined: NewExecInputOpener, apperrors.ErrExecPersonaInvalid) |
| T13 | R02, R05 (E06–E09, E24; finder E-14, E-21, E-22) | TestExecWithBadInputsWritesFailedResultWithoutRunningPipeline, TestExecWhenTheRunIDFailsReturnsPreparingExecRun | internal/services/exec_service_test.go | red: compile (undefined: NewExecService, ExecDependencies, apperrors.ErrPreparingExecRun) |
| T14 | R03 (Q02) | TestExecCallsRunPipelineWithNewModeAndRequestFields | internal/services/exec_service_test.go | red: compile (undefined: NewExecService, requests.ExecRequest) |
| T15 | R05, R06 (E11, E14; finder E-34, time note) | TestExecReturnsPipelineErrorUnchangedAndReportsItsExitCode | internal/services/exec_service_test.go | red: compile (undefined: NewExecService, adapters.ExecResult) |
| T16 | R10, R11 (D07) | TestExecWithPersonaListsRevealedRequirements | internal/services/exec_service_test.go | red: compile (undefined: NewExecService) |
| T17 | R12 (E15, E16; finder E-18, E-19, E-26) | TestExecChecksResultAgainstOutputSchema | internal/services/exec_service_test.go | red: compile (undefined: NewExecService, apperrors.ErrExecOutputSchemaMismatch) |
| T18 | R13 (E17; finder E-29, E-30) | TestExecWhenStdoutFailsReturnsOutputFailed | internal/services/exec_service_test.go | red: compile (undefined: NewExecService, apperrors.ErrExecOutputFailed) |
| T19 | R16 (E22; finder E-32) | TestExecFillsPhasesInPipelineOrderOrEmptyOnFailure | internal/services/exec_service_test.go | red: compile (undefined: NewExecService) |
| T20 | R18 (E19; finder E-35) | TestExecWhenCancelledWritesStoppedResult | internal/services/exec_service_test.go | red: compile (undefined: NewExecService) |
| T21 | R15 (finder E-31) | TestExecWritesOnlyEnvelopeLinesToStdout | internal/services/exec_service_test.go | red: compile (undefined: NewExecService, adapters.ExecLine) |
| T22 | R17, R06 (E05; finder E-05, E-09) | TestExecCommandPassesGoalAfterDoubleDashAndFlags, TestExecCommandReturnsTheServiceErrorUnchanged | internal/cli/exec_command_test.go | red: compile (undefined: newExecCommand, requests.ExecRequest) |
| T23 | R17, R01 (E01–E03, D11; finder E-07, E-08) | TestExecCommandWithoutJSONFlagReturnsInvalidInput | internal/cli/exec_command_test.go | red: compile (undefined: newExecCommand) |
| T24 | R06 (§4.8; finder E-20) | TestExecErrorsHaveExitCodesAndMessages, TestExecErrorsKeepTheirFields | internal/apperrors/exec_errors_test.go | red: compile (undefined: NewErrExecAnswerRequired, NewErrExecOutputSchemaMismatch …) |
| T25 | R03, R05, R06 | TestExecJSONWithScriptedCoreStopsAfterResearchAndPrintsResult | tests/e2e/wave_10_e2e_test.go | not written here: e2e, handed to wire-wave-10 (S73) per spec §7 and testing.md |
| T26 | R07, R10 | TestExecWithPersonaNeverOverridesMustGap | tests/e2e/wave_10_e2e_test.go | not written here: e2e, handed to wire-wave-10 (S73) per spec §7 and testing.md |
| T27 | R19 (D12, E25–E28; finder E-13, E-38, E-40) | TestHeadlessPrompterApprovesOnlyTheGatesThePersonaLists | internal/services/exec_service_prompter_test.go | red: compile (undefined: headlessPrompter) |
| T28 | R20, R14 (E25, E27, E30; finder E-25) | TestExecResultListsThePersonaApprovedGates | internal/services/exec_service_test.go | red: compile (undefined: NewExecService) |
| T29 | R10 (E29; finder E-13) | TestOpenPersonaRefusesAnOverrideGate | internal/services/exec_service_inputs_test.go | red: compile (undefined: NewExecInputOpener) |
| T30 | R17, §4.7 "exactly one" (finder E-04) | TestExecCommandRequiresExactlyOneGoal | internal/cli/exec_command_test.go | red: compile (undefined: newExecCommand) |
| T31 | R10 (finder E-10, E-11) | TestOpenPersonaHandlesRelativePathsSpacesAndBadFiles, TestOpenPersonaWithAnUnreadableFileReturnsPersonaInvalid | internal/services/exec_service_inputs_test.go | red: compile (undefined: NewExecInputOpener); the unreadable case skips only when run as root |
| T32 | §4.4 error_message, E21 (finder E-27) | TestExecResultCutsLongErrorMessagesAtARuneBoundary | internal/services/exec_service_test.go | red: compile (undefined: NewExecService) |
| T33 | R14, §4.4 "redacted" (finder E-28) | TestExecRedactsSecretsInEventsAndTheErrorMessage | internal/services/exec_service_test.go | red: compile (undefined: NewExecService) |

## Edge cases from the review (not in spec §7) and where they went

| edge | decision | where |
|---|---|---|
| E-01 blank or whitespace goal | covered (whitespace case added) | T01, T23 |
| E-02 500-rune boundary, multibyte | covered by an existing row (cases added: 500 and 501 runes, emoji, CJK) | T01 |
| E-03 newline, quote or secret in text | covered: T02 has an event whose data holds a newline and quotes; T33 covers a secret | T02, T33 |
| E-04 no goal or two goals | new row: exit 2, stdout empty, service not called (the same as the other commands' `requireOne…` argument checks) | T30 |
| E-05 goal starting with `-` after `--` | covered | T22 |
| E-06 `--stop-after` deploy, monitor, wrong case, leading space | covered (cases added); the match is exact and case-sensitive | T01, T23 |
| E-07 `--json=false` | covered (case added) | T23 |
| E-08 both `--answers` and `--persona` | covered | T01, T23 |
| E-09 empty flag value; length and NUL for `output-schema` | covered (cases added: `--answers ""` with `--persona` is valid; 4097 bytes and a NUL byte for each of the three flags, and 4096 bytes accepted) | T01, T22 |
| E-10 relative paths, `./`, spaces, bare file name | new row | T31 |
| E-11 persona is a folder, unreadable, or old or newer schema version | new row (all → `ErrExecPersonaInvalid`, exit 2); corrupt YAML and unknown keys are covered | T31, T12 |
| E-12 persona file missing | covered | T12, T13 |
| E-13 `G1_override: approve` in the persona | covered | T29 |
| E-14 answer file missing, not JSON, unreadable | covered (cases added: exit 3, 2 and 1, each returned unchanged). "Too large" is S19's `ErrAnswerFileInvalid` and takes the same path as "not JSON" | T13 |
| E-15 schema missing, empty, not JSON, folder, over 1 MiB, trailing data, top type not object | covered (cases added, plus the exact 1 MiB boundary) | T07 |
| E-16 `additionalProperties`, `oneOf`, an unknown keyword deep inside | covered (cases added) | T07 |
| E-17 UTF-8 BOM in the schema file | covered by an existing row (case added): the BOM is not stripped, and the file is refused with `ErrExecOutputSchemaInvalid` (2); see the decisions below | T07 |
| E-18 schema check without its own `output_schema` block | covered: T17's schema requires only `status` and `exit_code`. Not checked directly, because the checked object is internal; the implementer follows R12 | T17 |
| E-19 pipeline error before schema mismatch | covered | T17 |
| E-20 `1 problem` / `2 problems` | covered | T24 |
| E-21 `NewLiveRunID` fails | covered (one-byte source added next to the empty one) | T13 |
| E-22 result-only stream has `seq` 1 | covered: T13 asserts exactly one line with seq 1 | T13 |
| E-23 `seq` gap-free also across a replaced line | covered | T02, T05 |
| E-24 redactor breaks JSON for an event and for the result | covered | T05, T28 |
| E-25 minimal result keeps `[]` lists | covered | T05, T28 |
| E-26 nil slices, including `output_schema.failures` | covered (`"failures":[]` asserted in the sink and in Exec) | T03, T17 |
| E-27 rune-safe cut at 2000 bytes | new row (together with E21, which had no T row) | T32 |
| E-28 secret in the error message | new row | T33 |
| E-29 stdout breaks on the first line, inside a line, or later | covered (cases added, with a writer that fails after N bytes) | T04, T18 |
| E-30 stdout failure plus a pipeline error | covered | T18 |
| E-31 only envelope lines on stdout | covered | T21 |
| E-32 `CurrentState` fails | covered | T19, T21 |
| E-33 project already exists; `FORGE_DIR` relative, with spaces, or missing | out of scope for S72 unit tests: S72 never reads `FORGE_DIR`. S69 owns the project folder, and its errors come back unchanged by the same path T15 tests. The real-folder cases belong to S73's e2e (T25/T26) | T15 |
| E-34 refused (8) or paused (5) | covered | T15 |
| E-35 cancelled before the run starts | covered (case added): Exec still calls `RunPipeline` once with the cancelled context, and the pipeline's own cancel error decides | T20 |
| E-36 `_OVERRIDE`, `_overrides` | covered (cases added): the match is S59's `IsOverrideQuestion` (an exact, case-sensitive `_override` suffix), so near misses go to the source | T08 |
| E-37 `_override` on a question that is not a confirm | covered (case added): goes to the source | T08 |
| E-38 `UsedDefault` decides, not the text | covered | T09, T27 |
| E-39 defaults-only prompter | covered | T10 |
| E-40 `ErrPersonaGateUnanswered` passed through | covered | T27, T28 |
| time: UTC RFC 3339, finished not before started | covered (asserted on every T15 case and in T03) | T03, T15 |

## Decisions taken while writing the tests (returned to the orchestrator as D?? entries)

- §4.1 names `models.PipelinePhases` as "a var" holding the six S69 phases. In the code, `models.PipelinePhases()` is a
  function that returns all eight phases with their gates (`internal/models/project_state.go:70`). The six phases are
  `models.PipelineStepPhases()` (`internal/models/pipeline.go:18`). T19 asserts the six, in that order, with deploy and
  monitor left out.
- On the result line, `exit_code` and `error_code` describe the error that `Exec` returns. So a schema mismatch on a
  good run shows `6` and `exec_output_schema_mismatch`, and a pipeline error keeps its own code (R06, E15, E16).
- The `_override` rule reuses S59's `adapters.IsOverrideQuestion` (`internal/adapters/persona_prompter_rules.go:107`).
  It matches a confirm question whose ID or Slot ends in exactly `_override`, case-sensitive.
- A UTF-8 BOM at the start of an `--output-schema` file is not stripped. The file is refused with
  `ErrExecOutputSchemaInvalid` (exit 2).
- The JSONL sink writes every nil list as `[]`, including `output_schema.failures`.
- After a stdout write fails, the tests do not pin what `Emit` and `WriteResult` return. `WriteError()` is the
  contract.
- `Exec` does not check the context itself. The pipeline returns its own cancel error (R18).
- A wrong number of positional arguments is `ErrInvalidInput` (exit 2), not Cobra's plain error (exit 1).
- An unreadable persona file is `ErrExecPersonaInvalid` (exit 2), following R10's "a file error from S59's
  repository".
