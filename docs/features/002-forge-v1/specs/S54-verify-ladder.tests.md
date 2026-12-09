# S54 test manifest · Verify ladder

The rows are unit and command tests in `internal/requests`, `internal/services`, `internal/mappers` and `internal/cli`.
In Go a missing type stops the whole test package from compiling, so every row written here is "red: compile". The
lists below come from `go test -gcflags=-e` (each file's undefined names).

I also type-checked every test against throwaway stubs with the §4 signatures, in a scratch copy outside the repo.
`go vet` was clean. Against those do-nothing stubs, all 39 test functions fail on assertions and none panics. No
fixture helper fails either: the spec, intent, eval-case, event and report fixtures were all written and read back
through the real S05 spec repository, S04 intent repository, S40 eval repository, S07 event repository and S21 report
repository. A separate scratch check confirmed two more things: the spec hash the tests compute matches the hash of the
spec after a YAML save and load, and a corrupt `intent.yaml` gives `*repositories.IntentDecodeError`. So the only
reason a row is red is the missing production code.

First compile errors per file (undefined names):
- `internal/requests/verify_request_test.go`: VerifyRequest, MaxVerifySamples
- `internal/services/verify_thresholds_test.go`: DecideFastPath, HasDataEdges, MandatoryVerifyLayers, ParseVerifyMetricValue,
  CheckNodeThresholds, MergeNodeResults, LayerResultFromError, VerdictError, VerifyAssertionNoResult/Threshold/Unmeasured,
  maxVerifyLayerFailures, apperrors.ErrVerificationFailed/Blocked/Infrastructure
- `internal/services/verify_ladder_trajectory_source_test.go`: NewEventLogTrajectorySource, AgentEvalRunID, OutcomeCheckEventType,
  OutcomeCheckEventData, maxAgentEvalRunsPerNode
- `internal/services/verify_service_fakes_test.go`: VerifyService, VerifyDependencies, VerifyOutcome, NewVerifyService, requests.VerifyRequest
- `internal/services/verify_service_test.go`: NewVerifyService, VerifyDependencies, AgentEvalRunID, VerifyNote* constants,
  apperrors.ErrVerificationCancelled, ErrVerifyInputMissing, ErrVerifyMisconfigured, ErrWritingVerifyHTML, requests.VerifyRequest
- `internal/mappers/verify_mapper_test.go`: ToVerifyReportDTO, dtos.VerifyLayerDTO, dtos.VerifyProblemDTO
- `internal/cli/verify_command_test.go`: newVerifyCommand, services.VerifyOutcome, requests.VerifyRequest, dtos.VerifyReportDTO,
  mappers.ToVerifyReportDTO, apperrors.NewErrVerificationBlocked
- Also needed: the field `models.LayerResult.Failures`. The other errors hide it from the compiler, and the scratch
  stub check needed it (see decision 1 below).

In-file fakes and fixtures are in `internal/services/verify_service_fakes_test.go`. Every package-level name has the
`verifyLadder` prefix, so a parallel merge cannot clash: `verifyLadderCallLog` (one ordered log shared by all fakes),
`verifyLadderFakePhaseService`, one fake per layer service, `verifyLadderFakeHTMLWriter`,
`verifyLadderFakeAgentEvalRunner`, `verifyLadderReadFailingStore` and `verifyLadderServiceFixture` (real S05, S04,
S07, S40 and S21 repositories on memory stores). The CLI test uses the `verifyCommand` prefix, the mapper test uses
`verifyMapper`, and the request test uses `verifyRequest`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | TestVerifyRequestValidateRejectsBadShapes; TestVerifyRequestEffectiveTopLayerAndIsFullRun | internal/requests/verify_request_test.go | red: compile (undefined: VerifyRequest, MaxVerifySamples) |
| T02 | R09 | TestDecideFastPathAppliesEveryRule | internal/services/verify_thresholds_test.go | red: compile (undefined: DecideFastPath) |
| T03 | R13, R17 | TestMandatoryVerifyLayersFollowsTopLayerFastPathAndDataEdges; TestHasDataEdgesNeedsAnInputBoundToAnotherNodesOutput | internal/services/verify_thresholds_test.go | red: compile (undefined: MandatoryVerifyLayers, HasDataEdges) |
| T04 | R12 | TestParseVerifyMetricValueReadsDecimalsFractionsAndBooleans | internal/services/verify_thresholds_test.go | red: compile (undefined: ParseVerifyMetricValue) |
| T05 | R12 | TestCheckNodeThresholdsFailsClosed; TestCheckNodeThresholdsCapsFailuresAtTwenty | internal/services/verify_thresholds_test.go | red: compile (undefined: CheckNodeThresholds, VerifyAssertionUnmeasured, maxVerifyLayerFailures) |
| T06 | R11 | TestMergeNodeResultsCombinesStatusesMetricsAndFailures | internal/services/verify_thresholds_test.go | red: compile (undefined: MergeNodeResults, VerifyAssertionNoResult) |
| T07 | R16 | TestLayerResultFromErrorMapsExitCodes | internal/services/verify_thresholds_test.go | red: compile (undefined: LayerResultFromError; LayerResult.Failures) |
| T08 | R21 | TestVerdictErrorReturnsTypedErrorPerVerdict | internal/services/verify_thresholds_test.go | red: compile (undefined: VerdictError, apperrors.ErrVerificationFailed/Blocked/Infrastructure) |
| T09 | R22 | TestEventLogTrajectorySourceGroupsOnlyThisNodesRunsForThisSpec | internal/services/verify_ladder_trajectory_source_test.go | red: compile (undefined: NewEventLogTrajectorySource, AgentEvalRunID) |
| T10 | R23 | TestEventLogTrajectorySourceReadsOutcomeChecksAndFailsClosed | internal/services/verify_ladder_trajectory_source_test.go | red: compile (undefined: OutcomeCheckEventType, OutcomeCheckEventData, maxAgentEvalRunsPerNode) |
| T11 | R03, R04 | TestRunVerificationReturnsInputErrorsBeforeAnyLayer | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, apperrors.ErrVerifyInputMissing) |
| T12 | R05 | TestRunVerificationStartsThePhaseOnlyOnFullRuns | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, requests.VerifyRequest) |
| T13 | R06, R07 | TestRunVerificationStopsTheLadderAtTheFirstLayerThatDoesNotPass; TestRunVerificationTurnsLintErrorsIntoL0Failures | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService; LayerResult.Failures) |
| T14 | R08 | TestRunVerificationTakesTheFastPathForReadOnlyLowBlastSpecs | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, VerifyNoteFastPath) |
| T15 | R10, R11, R12 | TestRunVerificationBuildsL1FromRunnerAndEvalsInSpecOrder | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, VerifyAssertionNoResult) |
| T16 | R13 | TestRunVerificationSkipsL2WithoutDataEdges | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, VerifyNoteNoDataEdge) |
| T17 | R14 | TestRunVerificationRunsSimulationThenJudgeThenTraceability | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService) |
| T18 | R16 | TestRunVerificationTurnsLayerErrorsIntoLayerStatuses | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, apperrors.ErrVerificationCancelled) |
| T19 | R15 | TestRunVerificationScopedReVerifyCarriesOnlyReusableResults | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, VerifyNoteCarried, VerifyNoteScoped) |
| T20 | R17, R18 | TestRunVerificationBuildsTheReportWithVerdictAndCost | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService) |
| T21 | R19 | TestRunVerificationSavesReportThenHTML | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, apperrors.ErrWritingVerifyHTML) |
| T22 | R20 | TestRunVerificationRecordsTheGateOnlyForPassingFullRuns | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, VerifyNotePartial) |
| T23 | R21, R28 | TestVerifyReturnsTheReportAndTheVerdictError | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, apperrors.ErrVerifyMisconfigured, apperrors.ErrVerificationBlocked) |
| T23b | R10, R11, R25 | TestRunVerificationSendsOnlyTestedKindsToTheRunnerAndFillsBranchesFromL2 | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, VerifyAssertionNoResult) |
| T24 | R24 | TestToVerifyReportDTOSummarisesLayersProblemsAndNotes; TestToVerifyReportDTOListsFailuresWithTheirSubjects; TestToVerifyReportDTOUsesEmptyListsAndCapsProblems | internal/mappers/verify_mapper_test.go | red: compile (undefined: ToVerifyReportDTO, dtos.VerifyLayerDTO, dtos.VerifyProblemDTO) |
| T25 | R24 | TestVerifyCommandPassesFlagsAndPrintsTheReport | internal/cli/verify_command_test.go | red: compile (undefined: newVerifyCommand, services.VerifyOutcome) |
| T26 | R24, R21 | TestVerifyCommandPrintsTheReportAndReturnsTheVerdictError | internal/cli/verify_command_test.go | red: compile (undefined: newVerifyCommand, apperrors.NewErrVerificationBlocked) |
| T27 | R05, R20, R24 | TestVerifyFastPathApprovesTheGateForAReadOnlyWorkflow | tests/e2e/wave_07_e2e_test.go (S61) | not written here: e2e (handed to wire-wave-7) |
| T28 | R06, R21 | TestVerifyBlocksWhenAnAgentNodeHasNoRecordedRuns | tests/e2e/wave_07_e2e_test.go (S61) | not written here: e2e (handed to wire-wave-7) |
| T29 | R26, R28 | TestRunVerificationRecordsMissingAgentEvalRunsBeforeScoring | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService, AgentEvalRunID) |
| T30 | R27 | TestRunVerificationTurnsAgentEvalRunnerErrorsIntoErrorInfra | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService) |
| T31 | R05, R08, D03, D04 | TestRunVerificationTakesTheFastPathOnlyOnFullRuns | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService) |
| T32 | R20 | TestRunVerificationReturnsPhaseErrorsAfterTheReportIsSaved | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService) |
| T33 | R19, R20, D18 | TestRunVerificationTwiceInOneMinuteUsesTheSecondReportPath | internal/services/verify_service_test.go | red: compile (undefined: NewVerifyService) |
| T34 | R24, §4.7 | TestVerifyCommandRejectsUnparsableFlagsAndArguments | internal/cli/verify_command_test.go | red: compile (undefined: newVerifyCommand) |

No row is green-before. 33 rows are written and red. T27 and T28 are e2e rows handed to wire-wave-7 (S61).

## New rows (not in spec section 7)

| row | source | proves |
|---|---|---|
| T31 | finder E07, E08 | On a fast-path-eligible spec, `--layer L1` runs the L1 runner (`load,shape`): L1 is not `skipped`, and the layers and mandatory layers are `[L0 L1]`. `--node shape` tests `shape` only. `--layer L0` gives only L0 in the report, with no `skipped` L1..L4. |
| T32 | finder E22 | After a saved report, a `CompletePhase` error (pass) or a `BlockPhase` error (fail) is returned unchanged, and the report file stays. |
| T33 | finder E25, D18 | Two full runs in one minute in one process: the second report is `reports/verify-2026-11-28T09-00-2.json`, and the second gate note names that file. |
| T34 | finder E02, E45 | `--k abc` gives exit 2, prints nothing and makes no service call. A positional argument fails before the service is called and prints nothing. |

## Edge-case decisions (finder cases not in section 7)

- E01 `l1`, `L5`, blank `--layer ""`: covered by T01 ("lower case layer", "layer L5", "layer with a space") and T26. A blank layer is *valid*: R01 says blank means L4.
- E02 `--k abc`: new row T34. `--k 21` and `-1` are covered by T01 and T26.
- E03 whitespace-only, over-64 and unicode node ids: covered by T01 (cases "node of spaces only", "node of 65 characters", "unicode node"; "node of 64 characters" is valid).
- E04 `""` in `ScopedNodeIDs`: covered by T01 ("blank scoped id"). Duplicates are covered by T19 (E29).
- E05 `--node` with an explicit `--layer L1`: covered by T01 ("node with layer L1" is valid) and T25 (flag mapping).
- E06 scoped plus `--layer L1`: covered by T01 (`IsFullRun` false) and T12 (no phase call). See decision 3.
- E07, E08 fast path on partial runs: new row T31. See decision 2.
- E09 top L2 and L3 with or without data edges: covered by T03 (cases "top L2 with data edges", "top L2 without data edges", "top L3 without data edges").
- E10 corrupt intent: covered by T11 ("corrupt intent.yaml": the `*repositories.IntentDecodeError` comes back unchanged, exit 1, no layer, no report). A corrupt spec goes through the same unchanged path of S05 `GetSpec` and is not repeated.
- E11 spec with zero nodes: out of scope. S05 `CheckSpec` and the S12 lint L0 judge an empty spec, and S54 trusts L0's status. A `0/0 nodes pass` summary is still produced by the mapper's counting rule, which T24 already covers.
- E12 re-run from `blocked` or `passed`: out of scope. Whether `StartPhase(verify)` allows it is S03's rule. T12 proves that S54 returns the `StartPhase` error unchanged and runs no layer.
- E13 partial run before build passed: by design (D04). A partial run makes no phase call (T12), and an L3 precondition error becomes `error_infra` (T18 "E19").
- E14 the lint cap note: covered by T13 (`TestRunVerificationTurnsLintErrorsIntoL0Failures` "E37": 20 failures and the note `20 of 27 lint errors shown`).
- E15 a lint error that is not `ErrLintFailed`: covered by T18 (case "lint exit 9": L0 `error_infra`, `L0_not_run`, verdict error, exit 9).
- E16 metric strings: covered by T04 (cases added: `" 0.9 "`, `"TRUE"`, `"Inf"`, `"+Inf"`, `"1/2/3"`, `"9/0"`, `"1/-2"`, `""`). `"+1"`, `"1e0"` and `"0x1p-2"` are not pinned (decision 4).
- E17 float rounding: covered by T05 ("rounding just below the threshold": `0.8999999` < 0.9 fails).
- E18 threshold on a runner-only metric after the merge: covered by T06 (the runner-only metric `error_paths` is kept, and "runner only" keeps its metric).
- E19 `judge_fell_back` values `True`, `1`, `false`: covered by T17 (cases added: only `"true"` sets JudgeFellBack).
- E20 ctx cancelled before start or after StartPhase: covered by T18 (cancellation surfaces through a layer service's error, giving exit 10, no report and no block). A phase left `in_progress` after cancellation is the intended R16 behaviour: the next `StartPhase` resumes it. A pre-cancelled ctx is not pinned separately, because S54 only learns of it through the first layer's error.
- E21 cancellation after the report is saved: out of scope. `SaveReport`, `WriteHTMLReport`, `RecordGate`, `CompletePhase` and `BlockPhase` take no context, so nothing can be cancelled after the save.
- E22 `CompletePhase` or `BlockPhase` failing: new row T32.
- E23 `SaveReport` fails: covered by T21 ("E24 saving fails").
- E24 HTML writer returns an empty path: out of scope. S50's writer returns a path or an error. The writer failure itself is covered by T21 ("E25"), which leaves the phase unmoved.
- E25 the same full verify twice in one minute: new row T33.
- E26 a non-UTC clock and the carried-note format: covered by T20 ("clock in another zone": `CreatedAt` in UTC and the report path is the UTC stamp) and T19 (the exact `carried: publish from the report of 2026-11-27T09:00:00Z`).
- E27 carry-over across a changed spec hash: out of scope, by design (R15, D09). The carry rule is id, kind and pass/warn. S52's re-verify plan (mapped by S63) puts every node whose body changed into `ScopedNodeIDs`. See decision 6.
- E28 corrupt latest report: covered by T19 ("corrupt earlier report": every node re-runs).
- E29 every node carried: covered by T19 ("E29": the runner is not called when every tested node is carried).
- E30 carried branch node: covered by R25 behaviour in T23b. A branch result is always rebuilt from the L2 edges, and L2 runs in full on a scoped run, so carry-over cannot freeze a branch node. Not pinned separately.
- E31 `ProjectMonthlyCost` fails: covered by T20 ("E31").
- E32 negative or NaN `BuildCostUSD`: out of scope. S03 owns `state.json` and its checks.
- E33 events with an old schema version: out of scope. S07 `ListEvents` rejects them as `ErrEventLogCorrupt`, which T10 covers ("corrupt events.jsonl").
- E34 run id edge cases: covered by T09 (prefix overlap `tri` against `tri_age`, hyphenated case id `case-2`, blank case id, older hash). A short spec hash is not reachable, because `SpecHash` always gives 64 hex.
- E35 duplicate case ids in `cases.jsonl`: out of scope. The visible case file is S40's, and case ids are unique there. Not pinned.
- E36 a run with events but no `run_finished`: by design. R26 treats it as recorded, and S41 scores it as incomplete or infra (never pass). The run id pins the spec hash, so the next spec change records it again. See decision 7.
- E37 `null` input or an `eval_set` outside the project: out of scope. S40 `EvalRepository` reads only through the project `FileStore`, and S58's runner validates its input.
- E38 a runner that writes no events: out of scope. S41 scores the node from what is in the log, which gives `unknown`.
- E39 caps of 50: covered by T10 (E35, the last 50 runs) and T29 (E47, the first 50 cases).
- E40 events or cases failing to load: covered by T30 ("E48 event log unreadable", "E46 bad line", "case file unreadable" through `verifyLadderReadFailingStore`).
- E41 branch with all edges `skipped`: covered by T23b ("every branch edge skipped" gives `unknown`).
- E42 `Full` together with scoped: covered by T01 ("full and scoped" is valid). The behaviour is defined: a scoped run is full and `--full` turns the fast path off.
- E43 `Simulate` returns an empty run id: out of scope. S44 always returns a run id with a nil error, and S48 rejects a blank id with its own error, which T18's R16 path turns into `unknown`.
- E44 the judge failing: covered by T18 ("E22").
- E45 extra positional args and a stdout write failure: positional args are new row T34. A stdout write failure is out of scope (Cobra's writer).
- E46 a relative `FORGE_DIR`: out of scope for unit tests. The paths are repository-relative, as in T21. The e2e rows T27 and T28 (S61) run the real binary.
- E47 nil Clock, nil Logger, typed nil: covered by T23 (nil `Clock`, nil `Logger`, all nil gives `PhaseService`). Typed nil is not pinned.
- E48 problems over 50 and empty lists: covered by T24.

## Decisions taken in this stage (to be appended to decisions.md as D??)

1. `models.LayerResult` gets one additive field: `Failures []CheckFailure \`json:"failures,omitempty"\``. The file is
   `internal/models/verify_report.go`, which is S21's and outside S54's Owns cell. R07 (L0: one failure per lint error)
   and R16 (one `<layer>_not_run` failure per layer) need a layer-level failure list, and `LayerResult` has none. Because
   of `omitempty`, the canonical S21 JSON and the schema version are unchanged. T07, T13 and T18 read `layer.Failures`.
2. The fast path (R08) is decided only on a full run (`IsFullRun`). A partial run (`--layer` below L4 or `--node`)
   runs exactly the layers and nodes it asked for (T31). Otherwise `--node X` would report `pass` without ever testing X.
3. `IsFullRun` is true only when `NodeID` is blank and the effective top layer is L4, whether or not the run is scoped.
   So scoped with `--layer L1` is a partial run and makes no phase call (T01, T12).
4. `ParseVerifyMetricValue` fails closed. Only exact lower-case `true` and `false` count as booleans. Text with
   surrounding whitespace, `Inf`, `NaN`, three-part fractions, and fractions with a negative part or a zero
   denominator are not measured (T04). `+1`, `1e0` and hex floats are left to the implementation.
5. `judge_fell_back` counts only when the text is exactly `true` (T17).
6. Scoped carry-over follows R15 as written: same id, same kind, status `pass` or `warn`. The spec hash is not compared
   (finder E27).
7. An agent eval run id that already has any event is "already run" (R26), even without `run_finished` (finder E36).
8. `RunVerification` calls `request.Validate()` itself, as the reference services do (T11 "bad layer shape").
9. A `forge verify` flag that does not parse gives exit 2 (`ErrInvalidInput`, like the existing simulate and deploy
   flag error funcs). Positional arguments must fail before the service runs (T34).
10. A failed `SaveReport` returns the repository's error (R19), checked with `errors.Is(err, testutil.ErrDiskFull)` and
    exit 1. The test does not force `ErrSavingReport`, so either form meets E24.
11. Carried-node notes may sit on L1's notes. `NodeResult` has no notes, so T19 searches every layer's notes.
