# S17 · Sidecar core adapter: test manifest

Written by `feature-tdd` (steps 2–7) on 2026-12-09. Do not hand-edit; re-run the skill if the spec changes.

All tests are in package `adapters_test`. File abbreviations:
- `SCA` = `internal/adapters/sidecar_core_adapter_test.go`
- `GATE` = `internal/adapters/sidecar_core_adapter_gate_test.go`
- `FACT` = `internal/adapters/core_adapter_factory_test.go`
- fakes: `internal/adapters/sidecar_core_adapter_fakes_test.go` (`sidecarCoreFakeClient`, `sidecarCoreFakeStarter`,
  `sidecarCoreRecordingDecider`, `sidecarCoreRecordingSink`)

**Red reason for every written row:** `red: compile`. The package `harness_cli/internal/adapters_test` does not build.
Every compile error is an S17 §4 name that does not exist yet: `undefined: adapters.ClosableCoreAdapter`,
`adapters.NewSidecarCoreAdapter`, `adapters.ToolCallDecider`, `adapters.SidecarEventRejectedCode`, `adapters.AbortFailedCode`,
`adapters.NewCoreAdapterFromConfig`, `adapters.SidecarProcessSpecFor`, `adapters.SidecarEntryPathFor` and
`adapters.NewProcessSidecarStarter`. This was checked with `go test -gcflags=-e ./internal/adapters/`. The test package
has no other compile error. `go build ./...` passes.

Extra check (not a substitute for the real red): the test files were also built in a scratch copy of the module, outside
the repo, against a no-op stub of the §4 API. `go vet` was clean. With `-race` every S17 test failed on an assertion,
except T01: a stub that starts nothing satisfies T01 by design. No test panicked or raced, and every existing
adapter test still passed.

## Rows

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestNewSidecarCoreAdapterDoesNotStartTheSidecar | SCA | red: compile (undefined: adapters.NewSidecarCoreAdapter) |
| T02 | R04 | TestRunWithInvalidRequestReturnsInvalidInputAndStartsNothing | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T03 | R05 | TestRunWithCancelledContextReturnsAbortedWithoutEvents | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T04 | R02 | TestRunStartsTheSidecarOnceAndReusesIt | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T05 | R02 | TestRunReturnsStarterErrorAndRetriesOnNextCall | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T06 | R03 | TestRunRefusesSidecarWithoutAgentAbort | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T07 | R07, R08 | TestRunSendsWireParamsAndReturnsMappedResult | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T08 | R07 | TestRunSendsPhaseDerivedFromProfile | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T09 | R08 | TestRunFillsBlankUsageModelAndSendsEmptyListsNotNull | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T10 | R09, R18 | TestRunWithInvalidWireResultReturnsProtocolViolation | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T11 | R09 | TestRunAcceptsMaxTurnsResultWithoutStructuredOutput | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T12 | R06 | TestRunWithActiveRunIdentifierReturnsInvalidInput | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T13 | R10 | TestRunForwardsAllowedHostEventsInOrder | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T14 | R11 | TestNotificationsForUnknownRunsOrBadParamsAreDropped | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T15 | R12 | TestForbiddenOrMalformedHostEventsBecomeRejectionErrors | SCA | red: compile (undefined: adapters.SidecarEventRejectedCode) |
| T16 | R18, R19 | TestRunUsesPartialResultFromHostErrorData | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T17 | R13 | TestHostGateDecisionEventsAreDroppedSilently | SCA | red: compile (undefined: adapters.SidecarEventRejectedCode) |
| T18 | R17, R18 | TestRunCancelledMidRunAbortsAndRecordsCost | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T19 | R17 | TestRunStopsWhenSinkFailsInsideHandler | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T20 | R07, R18 | TestRunSinkFailuresOnFramingEvents | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T21 | R19 | TestRunMapsHostErrorsToStopReasons | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T22 | R18 | TestFailedRunUsesResumeSessionIdentifier | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T23 | R20 | TestAbortFailureIsRecordedAndOutcomeKept | SCA | red: compile (undefined: adapters.AbortFailedCode) |
| T24 | R14 | TestGateDeniesRequestsThatDoNotMatchTheRun | GATE | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T25 | R15 | TestGateAsksDeciderWithTheRunsPhaseAndProfile | GATE | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T26 | R15 | TestGateTurnsCaptureIntoNoAllowAndDeniesWithoutDecider | GATE | red: compile (undefined: adapters.NewSidecarCoreAdapter) |
| T27 | R16 | TestGateEmitsOneDecisionEventPerAnswer | GATE | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T28 | R16 | TestGateDeniesWhenDecisionCannotBeRecorded | GATE | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T29 | R14 | TestUnknownSidecarRequestReturnsError | GATE | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T30 | R21 | TestForkValidatesIdentifiersAndMapsErrors | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T31 | R22 | TestCloseIsIdempotentAndBlocksLaterCalls | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T32 | R23 | TestEventsOfOneRunNeverReachAnotherRunsSink | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T33 | R23 | TestSidecarCoreAdapterIsRaceFree | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …); run with `go test -race` |
| T34 | R24 | TestNewCoreAdapterFromConfigPicksTheCore | FACT | red: compile (undefined: adapters.NewCoreAdapterFromConfig, adapters.ToolCallDecider) |
| T35 | R25 | TestSidecarProcessSpecForBuildsExactSpecs | FACT | red: compile (undefined: adapters.SidecarProcessSpecFor, adapters.SidecarEntryPathFor) |
| T36 | R26 | TestProcessStarterWithMissingEntryReturnsSidecarUnavailable | FACT | red: compile (undefined: adapters.NewProcessSidecarStarter) |
| T37 | R26, R24 | TestAgentCommandWithMissingSidecarHomeExitsNine | tests/e2e/wave_02_e2e_test.go | not written here: e2e handed to wire-wave-2 (S20), per `.claude/rules/testing.md` |
| T38 | R04, D18 (finder E06) | TestRunSendsWorkingDirectoryUnchanged | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T39 | R17, §4.5 row 4 (finder E10) | TestRunWithDeadlinePassingMidRunAborts | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T40 | R22, R23 (finder E16, E17) | TestCloseDuringActiveRunEndsTheRunWithoutDeadlock | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T41 | R22 (finder E18) | TestCloseReturnsClientCloseErrorOnce | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T42 | R02, R06 (finder E20, E52) | TestRunReusesIdentifierAfterRunFinishes | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T43 | R18, R20 (finder E23) | TestRunReturnsFirstSinkErrorOnClosingErrorEvents | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T44 | R09 (finder E40) | TestRunAcceptsSessionIdentifierOfExactly128Characters | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T45 | R09, §4.5 row 2 (finder E41) | TestRunReturnsBudgetOrAbortedResultWithoutError | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |
| T46 | R21, R05 by analogy (finder E43) | TestForkWithCancelledContextCallsNothing | SCA | red: compile (undefined: adapters.ClosableCoreAdapter …) |

`ClosableCoreAdapter …` means the error comes from `newSidecarCoreFixture` in the fakes file, which every SCA and GATE
row uses. `adapters.NewSidecarCoreAdapter` is undefined in the same place.

## Edge cases from edge-case-finder (step 2)

The finder numbers these `E01`…`E52` independently of spec §6. Below they are called "finder Exx".

| finder id | verdict |
|---|---|
| E01 | covered by T02 (spec E01) |
| E02 | covered by T02: a 101-character run id was added to the table |
| E03 | covered by T02: unicode run id and whitespace-only prompt added. RTL and control characters fail the same ASCII pattern, so they are not added separately |
| E04 | covered by T21: `ErrSidecarMessageTooLarge` added as a row 8 case |
| E05 | out of scope: R04 does not list the output schema. Phase services build it from embedded assets, and an invalid schema fails inside S09's `Call` and goes through §4.5 row 8 unchanged |
| E06 | new row T38 (spaces and `..` sent unchanged). The blank and relative cases stay in T02 |
| E07 | out of scope for a relative home: `config.LoadSidecarConfig` always makes Home absolute (`internal/config/sidecar_config.go` `makeAbsolute`), and §4.6 trusts SidecarConfig. Spaces are covered by T35 and T36, whose homes contain a space |
| E08 | covered by T03 |
| E09 | covered by T05: any starter error, including one caused by a cancelled context, is returned unchanged and nothing is kept |
| E10 | new row T39 |
| E11 | covered by T05 |
| E12 | out of scope: `(nil, nil)` breaks the `SidecarStarter` contract, and `sidecar.Start` never returns it |
| E13 | covered by T06: the table adds empty capabilities and agent.abort-only, and checks that agent.run is named first |
| E14 | covered by T06: a "close fails too" case was added |
| E15 | covered by T33 (one start for two concurrent first runs) |
| E16, E17 | new row T40 |
| E18 | new row T41 |
| E19 | covered by T31 |
| E20, E52 | new row T42 |
| E21 | covered by T02 (nil sink) |
| E22 | covered by T20: a "run_finished fails and is not retried" case was added |
| E23 | new row T43 (closing error event and abort_failed event). The row 1 case "no abort_failed after the sink broke" was added to T23 |
| E24 | out of scope: a panic in a decider or sink is a programmer error. simple-code.md has no recover rule, and S08 and S07 own those implementations |
| E25 | covered by T14: a late event after `Run` returned was added |
| E26 | covered by T14 (empty outer run id is dropped) and T15 (empty inner run id is rejected) |
| E27 | covered by T13 (`null` data is forwarded as `{}`, see D?? below). Unicode inside data is passed through by T13's `…` |
| E28 | covered by T15: empty type, `Assistant_Text`, and a 300-rune multibyte type cut to 40 runes, checked as valid UTF-8 |
| E29 | covered by T15: a type with a newline is not echoed raw |
| E30 | out of scope: D06 chose one error event per rejected event. Rate limiting is not in the spec, and the host's own max_turns and budget bound the run |
| E31 | covered by T24: `input_json: null` and an empty `tool_name` were added |
| E32 | out of scope: a decider panic is a programmer error, and the empty rule or reason is S08's contract (S08 tests) |
| E33 | covered by T33: each concurrent run sends a gate request, under `-race` |
| E34 | covered by T24: `write` vs `Write` gives tool_not_allowed (the match is case-sensitive). A path outside the working directory is S08's rule |
| E35 | covered by T24 (unknown run) |
| E36 | covered by T23 (`aborted:false` is not a failure) and T18 (the abort context is fresh and has a deadline within 5 s) |
| E37 | covered by T21: no abort is sent for host errors (rows 5–8), so a crash never leads to abort_failed |
| E38 | covered by T16: malformed data, negative cost in data, and a data stop_reason that never wins were added |
| E39 | out of scope: `encoding/json` cannot decode NaN or Infinity, so the case is unreachable from the wire |
| E40 | covered by T10 (129 characters rejected) and new row T44 (128 accepted) |
| E41 | new row T45 |
| E42 | covered by T30: a fork during an active run was added |
| E43 | new row T46 |
| E44 | out of scope: the result is decoded inside S09's `Call`, and its error goes back from `Fork` unchanged |
| E45 | covered by T34: blank and `SIDECAR-TS` give FORGE_CORE |
| E46 | covered by T34: a scripted core with a missing script passes `ErrCoreScriptInvalid` (exit 2) through, and a scripted core with a nil decider is fine |
| E47 | covered by T36 (an entry path that is a folder counts as missing). Symlinks: `os.Stat` follows them. An unreadable file is left to the host start (out of scope) |
| E48 | covered by T35 (a `.venv/bin/python` folder falls back to python3). Executable bits are left to the process start (out of scope) |
| E49 | covered by T04 (one start, so no re-check after a successful start) |
| E50 | covered by T18 and T39: no sleeps, and the abort deadline is read from the fake. T32 has one bounded 50 ms wait, which proves a host event cannot get past `run_started` |
| E51 | covered by T03, T18 and T39 (raw context errors, D10) and by exit-code checks in T05, T06, T10, T21, T31 and T34–T36 |

## Decisions taken in this stage (to be numbered by the orchestrator)

- D?? · 2026-12-09 · Test fakes use the `sidecarCore` prefix (`sidecarCoreFakeClient`, `sidecarCoreFakeStarter`, `sidecarCoreRecordingDecider`, `sidecarCoreRecordingSink`) instead of spec §5 row 7's `fakeSidecarClient` / `fakeSidecarStarter` / `recordingToolCallDecider`, so wave-2 merges into `adapters_test` cannot clash · source: default (wave rule) · by: feature-tdd
- D?? · 2026-12-09 · Host `agent.event` data of literal `null` counts as missing and is forwarded as `{}`, the same as §4.3's rule that a null `structured_output_json` is missing · source: default · by: feature-tdd
- D?? · 2026-12-09 · An empty inner `event.run_id` "differs" from the outer one and is rejected with reason `event run_id does not match`, because S09 §4.2 marks the inner run_id required. An empty outer run_id is an unknown run and is dropped · source: S09 §4.2 · by: feature-tdd
- D?? · 2026-12-09 · A rejected event type is cut to 40 runes and then quoted (`%q`), so newlines and control characters never reach the event log raw. An empty type appears as `""` · source: §4.3 example · by: feature-tdd
- D?? · 2026-12-09 · Gate: an empty `tool_name` or `input_json: null` is denied with `invalid_request` without asking the decider. The `AllowedTools` match is exact and case-sensitive · source: default (fail closed, D04) · by: feature-tdd
- D?? · 2026-12-09 · The `error` event code for §4.5 rows 3–8 is the `ErrorCode()` of the error `Run` returns (row 7: `core_upstream_error`) · source: §4.5 · by: feature-tdd
- D?? · 2026-12-09 · The `abort_failed` event is the first closing event, before `usage` and `run_finished`. An `{aborted:false}` answer is not a failure and emits no `abort_failed` · source: §4.2 order (sendAbort, then emitClosingEvents) · by: feature-tdd
- D?? · 2026-12-09 · If the sink fails on a closing `error` or `abort_failed` event, `Run` returns that sink error and emits nothing more, the same as spec E24 for `usage` · source: spec E24 · by: feature-tdd
- D?? · 2026-12-09 · The stop reason always comes from the §4.5 row and never from a `stop_reason` in `error.data`. Data with a negative cost or malformed JSON is not usable (placeholder session id, zero usage) · source: R18, §4.5 · by: feature-tdd
- D?? · 2026-12-09 · `Close` returns the client's close error once. The adapter counts as closed anyway, so a second `Close` returns nil and later `Run` and `Fork` calls return `ErrSidecarClosed` · source: default (R22, S09 Client.Close) · by: feature-tdd
- D?? · 2026-12-09 · `Fork` with a context that is already done returns the context error and makes no `agent.fork` call, the same as R05 for `Run` · source: default · by: feature-tdd
- D?? · 2026-12-09 · A deadline that passes during `agent.run` takes §4.5 row 4 (`aborted`, `context.DeadlineExceeded`, abort sent), even though S09 returns `ErrSidecarCallTimedOut`, because row 4 comes before row 8 · source: §4.5 · by: feature-tdd
- D?? · 2026-12-09 · Factory: the nil decider check applies only to sidecar cores. `FORGE_CORE` is matched exactly, so a blank or upper-case value is `ErrInvalidInput{FORGE_CORE}`. Errors from the scripted constructor pass through unchanged · source: R24, §4.6 · by: feature-tdd
- D?? · 2026-12-09 · `.venv/bin/python` is used only when it exists and is not a folder. An entry path that is a folder counts as "does not exist" · source: default (D15) · by: feature-tdd
