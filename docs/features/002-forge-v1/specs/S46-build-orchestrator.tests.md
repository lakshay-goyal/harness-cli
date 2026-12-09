# S46 test manifest · Build orchestrator

The Go rows are unit and command tests in `internal/services`, `internal/mappers`, `internal/cli` and
`internal/apperrors`. In Go a missing type stops the whole test package from compiling, so every row is "red: compile".
The first undefined name the compiler reports for each file is listed below. Every test was also type-checked against
throwaway stubs with the §4 signatures, in a scratch copy outside the repo. `go vet` was clean there, and each test
failed on an assertion without panicking. So the only reason a row is red is the missing production code.

Rows T26–T28 are e2e rows. The spec hands them to S53 (wire-wave-6, `tests/e2e/wave_06_e2e_test.go`), so they are
not written here.

Fakes and fixtures (all names carry this spec's domain prefix so parallel merges cannot clash):
- `internal/services/build_service_test.go`: `buildServiceFakePhaseService`, `buildServiceFakeSpecService`,
  `buildServiceFakeIntentService`, `buildServiceFakeProfileService`, `buildServiceFakeCompileService` (writes
  S34-like stubs when absent), `buildServiceFakeTestGenerationService`, `buildServiceFakeL1Runner` (per-node result
  queue, whole-layer override, cancel hook), `buildServiceFakeCoreAdapter` (per-node answer queue, records requests
  and sinks, cancel hook), `buildServiceFixture`, and the §7 x-posting spec `buildServiceXPostingSpec` (next_post
  action, draft llm, guard check, approve human, publish action, record store).
- `internal/services/node_body_writer_test.go`: `nodeBodyRecordingFileStore`, `nodeBodyPathFailingFileStore` and the
  answer helper `nodeBodyAnswer`. The build service tests reuse them.
- The spec's `RecordingBuildCostRecorder` idea is covered by `buildServiceFakePhaseService.AddBuildCost`, which records
  every call. T09 and T36 prove there are none. The event sink is `testutil.RecordingEventSink`, and T09 checks that
  the same sink reaches every `CoreAdapter.Run`.

First compile error per file:
- `internal/services/node_body_writer_test.go`: undefined: assets.NodeBodySchemaJSON
- `internal/services/build_service_prompt_test.go`: undefined: NodePromptInput
- `internal/services/build_service_test.go`: undefined: NodeBodyPath
- `internal/mappers/build_mapper_test.go`: undefined: models.BuildResult
- `internal/cli/build_command_test.go`: undefined: models.BuildResult
- `internal/apperrors/build_errors_test.go`: undefined: NewErrBuildMisconfigured

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R11 | TestNodeBodySchemaIsStrictAndUsesOnlySupportedKeywords | internal/services/node_body_writer_test.go | red: compile (undefined: assets.NodeBodySchemaJSON) |
| T02 | R11, R12 | TestParseNodeBodyOutputChecksEveryRule | internal/services/node_body_writer_test.go | red: compile (undefined: ParseNodeBodyOutput) |
| T03 | R14 | TestMatchesWriteAllowlistMatchesBodiesAndPromptsOnly | internal/services/node_body_writer_test.go | red: compile (undefined: MatchesWriteAllowlist) |
| T04 | R04, R14 | TestNodeBodyWriterRefusesPathsOutsideTheAllowlist | internal/services/node_body_writer_test.go | red: compile (undefined: NewNodeBodyWriter, models.NodeBodyOutput, apperrors.ErrBuildWriteNotAllowed) |
| T05 | R13 | TestNodeBodyWriterWritesPromptThenMarkedBody | internal/services/node_body_writer_test.go | red: compile (undefined: NewNodeBodyWriter, BuilderMarkerLine, NodeBodyPath, NodePromptPath) |
| T06 | R15 | TestNodeBodyWriterReturnsSavingAndLoadingErrors | internal/services/node_body_writer_test.go | red: compile (undefined: apperrors.ErrSavingNodeBody, apperrors.ErrLoadingNodeBody) |
| T07 | R08 | TestNodeBodyWriterCurrentBodyRecognisesTheMarker | internal/services/node_body_writer_test.go | red: compile (undefined: NewNodeBodyWriter) |
| T08 | R10 | TestBuildNodePromptQuotesEveryInputAsData | internal/services/build_service_prompt_test.go | red: compile (undefined: NodePromptInput, BuildNodePrompt) |
| T09 | R05, R06, R07, R09, R13, R18, R21, R22, R23, R24 | TestBuildXPostingWritesOnlyBodiesAndPassesTheGate | internal/services/build_service_test.go | red: compile (undefined: NewBuildService, BuildDependencies, BuildSettings) |
| T10 | R01 | TestBuildRejectsMisconfiguredSettings | internal/services/build_service_test.go | red: compile (undefined: BuildSettings, apperrors.ErrBuildMisconfigured) |
| T11 | R02, R03 | TestBuildPassesPhaseAndLoadErrorsThrough | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T12 | R05, R06, R21 | TestBuildStopsOnCompileOrTestGenerationErrors | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T13 | R09 | TestBuildGivesTheBuilderNoWriteTools | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T14 | R12 | TestBuildRetriesOnceOnAnInvalidAnswer | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuilderOutputInvalid) |
| T15 | R16, R17 | TestBuildMapsBuilderStopsAndErrors | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuilderTurnLimit, ErrBuilderBudgetExhausted, ErrBuildCancelled, ErrBuilderFailed) |
| T16 | R19 | TestBuildStopsAtTheFirstFailingNodeAndBlocksThePhase | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuildNodeFailed) |
| T17 | R20 | TestBuildMapsUnknownAndInfraL1Results | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuildInconclusive, ErrBuildInfrastructure) |
| T18 | R08 | TestBuildResumesNodesWhoseMarkedBodyStillPasses | internal/services/build_service_test.go | red: compile (undefined: BuilderMarkerLine, models.NodeBuildRebuilt) |
| T19 | R18 | TestBuildCancelledDuringTestsReturnsCancelled | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuildCancelled, models.BuildStatusCancelled) |
| T20 | R22 | TestBuildPassesGateErrorsThrough | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T21 | R09 | TestBuildReturnsPreparingErrorWhenRandomSourceFails | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrPreparingBuild) |
| T22 | R27 | TestBuildMapperFormatsCostAndCleansText | internal/mappers/build_mapper_test.go | red: compile (undefined: models.BuildResult, ToBuildDTO) |
| T23 | R25 | TestBuildCommandPrintsTheNodeTable | internal/cli/build_command_test.go | red: compile (undefined: models.BuildResult, newBuildCommand) |
| T24 | R26 | TestBuildCommandWithJSONPrintsOneDTO | internal/cli/build_command_test.go | red: compile (undefined: dtos.BuildDTO, newBuildCommand) |
| T25 | R27 | TestBuildCommandPrintsResultThenReturnsNodeFailure | internal/cli/build_command_test.go | red: compile (undefined: apperrors.NewErrBuildNodeFailed, newBuildCommand) |
| T26 | R05, R09, R13, R22 | TestBuildWithScriptedBuilderWritesBodiesAndApprovesGate | tests/e2e/wave_06_e2e_test.go (S53) | handed to wire-wave-6 (S53); not written here |
| T27 | R08 | TestBuildRerunReusesBodies | tests/e2e/wave_06_e2e_test.go (S53) | handed to wire-wave-6 (S53); not written here |
| T28 | R14 | TestBuildRefusesNarrowedWriteAllowlist | tests/e2e/wave_06_e2e_test.go (S53) | handed to wire-wave-6 (S53); not written here |
| T29 | R07, R18 | TestNodeKindHasL1TestsMatchesTheGeneratedKinds | internal/services/node_body_writer_test.go | red: compile (undefined: NodeKindHasL1Tests, NodeKindHasBody, NodeKindHasPrompt) |
| T30 | R19 | TestBuildStopsAtACheckNodeWithAnUnfilledFixtureStub | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuildNodeFailed, models.NodeBuildReused) |
| T31 | R09 (E25) | TestBuildPassesTheProjectDirectoryUnchanged | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T32 | R04 (E03, Q07) | TestBuildRefusesANarrowedAllowlistBeforeAnyRun | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuildWriteNotAllowed) |
| T33 | R07, R22 (E06) | TestBuildWithoutBodyNodesOnlyTestsAndPassesTheGate | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T34 | R07 | TestBuildTreatsAnUnknownKindAsTemplatedWithoutL1 | internal/services/build_service_test.go | red: compile (undefined: models.NodeBuildTemplated) |
| T35 | R12, R16, R17 | TestBuildMapsTheRetryRunStopsLikeTheFirstRun | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuilderOutputInvalid) |
| T36 | R23 | TestBuildCountsBothRunsOfARetryInRunsAndCost | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T37 | R17 | TestBuildCancelledBetweenNodesStopsBeforeTheNextNode | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrBuildCancelled) |
| T38 | R09 (§4.4 RunID) | TestBuildRunIDUsesUTCTime | internal/services/build_service_test.go | red: compile (undefined: NewBuildService) |
| T39 | R15 (E20) | TestBuildReturnsSavingErrorWhenABodyWriteFails | internal/services/build_service_test.go | red: compile (undefined: apperrors.ErrSavingNodeBody) |
| T40 | R24 (§4.1) | TestBuildResultStatusFollowsTheOutcome | internal/services/build_service_test.go | red: compile (undefined: models.BuildStatusBuilt and the other statuses) |
| T41 | R25, R27 (§4.6) | TestBuildCommandPrintsAShortSpecHashWhole | internal/cli/build_command_test.go | red: compile (undefined: newBuildCommand) |
| T42 | R26, R27 | TestBuildCommandWithJSONPrintsTheDTOThenReturnsTheError | internal/cli/build_command_test.go | red: compile (undefined: dtos.BuildDTO, newBuildCommand) |
| T43 | R25 (§4.6) | TestBuildCommandRejectsArgumentsAndUnknownFlags | internal/cli/build_command_test.go | red: compile (undefined: newBuildCommand) |
| T44 | §4.7 | TestBuildErrorsHaveTheirContractExitCodesAndMessages | internal/apperrors/build_errors_test.go | red: compile (undefined: NewErrBuildMisconfigured and the other 12 constructors) |

## New rows (not in spec section 7)
| row | source | why |
|---|---|---|
| T31 | spec §6 E25; finder E02, E03 | E25 had no row. Spaces, unicode and a path that is not cleaned (`/a/../b`) reach `WorkingDirectory` unchanged. |
| T32 | spec R04, §6 E03, Q07; finder E08, E09 | T04 tests only the writer. This row proves the service refuses before compile and before any builder run, that an empty list is refused, and that a spec with no body node builds with any allowlist. |
| T33 | spec §6 E06 | E06 had no row. |
| T34 | spec R07; finder E16, E17 | An unknown kind is templated, gets no L1 call, keeps an empty `L1Status` and does not block. |
| T35 | spec R12, R16, R17; finder E27 | The retry run's stop reason and error map the same way as a first run. |
| T36 | spec R23; finder E28 | `BuilderRuns` 2 and the summed cost for a retried node. |
| T37 | spec R17; finder E31 | A cancel between nodes, with no call in flight. |
| T38 | spec §4.4 RunID, 06-contracts §8; finder E33 | A clock in a non-UTC zone. |
| T39 | spec R15, §6 E20 | Service-level write failure: exit 1, error log, result returned, re-run rebuilds. |
| T40 | spec R24, §4.1; finder E41, E43 | The status of every stop, which the spec leaves open (see decision below). |
| T41 | spec §4.6; finder E45 | A spec hash shorter than 12 characters must not be sliced out of range. |
| T42 | spec R26, R27; finder E46 | `--json` together with an error. |
| T43 | spec §4.6 (no args); finder E47 | An extra argument is exit 2, and an unknown flag fails without calling the service. |
| T44 | spec §4.7 | The 13 errors: exit code, error code, message and cause. |

## Edge-case decisions (finder cases not in section 7)
- E01 relative, empty `ProjectDirectory` or nil `RandomSource`: covered by T10 (case "empty project folder" added).
- E02 unicode project path: new row T31.
- E03 non-clean absolute path: new row T31 (`/a/../b` passed unchanged; the service does no path cleaning).
- E04 design phase not passed: covered by T11.
- E05 `StartPhase` on a phase blocked by an earlier failure: out of scope. S03 owns resume and restart of a blocked phase. The build passes any `StartPhase` error through unchanged (T11), and the re-run itself is covered by T18 and T30.
- E06 stale marking of later phases on a re-run: out of scope (S03 owns it). T18 checks that the gate is recorded again.
- E07 load failures: covered by T11. The corrupt and old-schema variants are out of scope: S04, S05 and S08 test them, and S46 only passes them through.
- E08 missing `builder` profile or empty allowlist: covered by T11 (profile not found) and by T04 and T32 (empty list).
- E09 narrowed allowlist with no body nodes: new row T32 (case "no body nodes").
- E10 allowlist pattern edges: covered by T03 (cases added: `prompts` itself, `promptsX/`, `..` after the prefix and as the star part, an absolute path, Windows separators, a bad pattern `[`, no patterns). `**` alone and a trailing-slash pattern are out of scope: the S08 profile check defines the allowed pattern forms.
- E11 empty tool list: covered by T13 (case "no read-only tool").
- E12 `MaxTurns` or `TokenBudget` of 0 or below: out of scope. S08 refuses such a profile with `ErrInvalidProfile` (`internal/services/profile_service_guards.go:63-67`), so the build never sees one.
- E13 compile fails first: covered by T12. E14 test generation fails: covered by T12.
- E15 zero-node spec: out of scope. S05 validation and the design gate refuse a spec without nodes. A spec with no body node is covered by T33.
- E16 duplicate node ids: out of scope (S05 refuses them). Unknown kind: new row T34, and the "webhook_reply" case of T29.
- E17 unknown kind counted as ready: new row T34 (templated, no L1, empty `L1Status`, gate approved, not counted in "tested nodes").
- E18 empty, `null` or non-JSON answer: covered by T02 and T14.
- E19 missing field: covered by T02 (case "missing field").
- E20 trailing data and JSON type mismatch: covered by T02 (cases "trailing data", "wrong json type"). Duplicate keys: out of scope. `encoding/json` keeps the last value, and strict structured output cannot produce a duplicate key.
- E21 NUL in other fields: covered by T02 (NUL in `prompt_md` and `notes`). Raw invalid UTF-8: out of scope as its own case, because `encoding/json` turns invalid UTF-8 into U+FFFD while decoding, so a decoded field is always valid UTF-8. The "not valid text" rule is reached through NUL.
- E22 size boundaries and byte counting: covered by T02 (65536 passes and 65537 fails; 32768 and 32769; 2000 and 2001; 1001 × "é" = 2002 bytes fails).
- E23 whitespace-only body or prompt: covered by T02 (cases "whitespace body" and "llm with whitespace prompt").
- E24 rule order: covered by T02 (case "first broken rule wins"; see decision below).
- E25 `node_id` mismatch: covered by T14.
- E26 escape in the answer-problem block: covered by T08 (`AnswerProblem` with `</forge-data>`).
- E27 retry run fails: new row T35.
- E28 cost and runs across the retry: new row T36.
- E29 error together with a done context: covered by T15 (cases "context done with an error" and "context done with a completed stop").
- E30 unknown or empty stop reason: covered by T15 (cases added; both are `ErrBuilderFailed`, exit 9).
- E31 cancel between nodes: new row T37.
- E32 short read from the random source: covered by T21 (case "reader is short").
- E33 non-UTC clock: new row T38.
- E34 write fails halfway: covered by T06 (writer) and new row T39 (service and re-run).
- E35 marked `llm` body whose prompt file was lost: out of scope. R13 writes the prompt before the body, so a marked body always had its prompt written. If the user deletes the prompt later, S34's compile writes the stub again (it writes LLM-owned files only when absent), and S40 evals in verify catch a bad prompt. A prompt marker would need a spec change.
- E36 marker variants: covered by T07 (cases added: other node id, short hash, marker on line 2, BOM, CRLF).
- E37 unreadable body: covered by T06.
- E38 resume with L1 `fail`: covered by T18.
- E39 L1 result with the wrong, zero or extra nodes: covered by T17 (cases "no entry for the node", "another node only", "two nodes").
- E40 L1 status mapping and `BlockPhase` failure: covered by T16, T17 and T18.
- E41 final compile fails after every node passed: covered by T12 (no gate) and new row T40 (status `failed` for `ErrCompileCheckFailed`, `error` for other errors).
- E42 gate or completion fails: covered by T20. The half-done state (gate recorded, phase not completed) is out of scope. S03 owns it, and a re-run records the gate again.
- E43 status per stop: new row T40.
- E44 cost rounding: covered by T22 and T09 (total from unrounded values).
- E45 control characters, newlines and short hash: covered by T22 (newline in a failure becomes `?`, unicode kept) and new row T41.
- E46 `--json` with an error: new row T42.
- E47 unknown flag and extra arguments: new row T43.
- E48 `failures` as `[]`, not `null`: covered by T22 (non-nil list) and T24 (`"failures": []`).
- E49 bad stub fixture: covered by T30.
- E50 injection in every block kind: covered by T08 (criterion text, current body, current prompt, earlier failure, answer problem and node prompt; the test checks that the closing-tag count equals the block count).

## Decisions taken in this stage
- D?? · 2026-12-09 · S46 test fakes are named with domain prefixes (`buildService…`, `nodeBody…`, `buildPrompt…`, `buildCommand…`, `buildMapper…`) instead of the spec's `fakePhaseService` and similar names, so wave-6 merges cannot clash · source: wave parallel rule · by: feature-tdd
- D?? · 2026-12-09 · S46 §6 E14 and E18 name `draft` as the node that fails L1, but `draft` is llm and has no L1 tests (R07, D14, E27). The tests use the check node `guard` for those cases. §6 E09 (prompt for a transform) is tested on `guard` at service level and on a transform node in T02 · source: spec R07, D14, E27 · by: feature-tdd
- D?? · 2026-12-09 · S46 `BuildResult.Status` follows the exit code of the returned error: no error → built, 6 → failed, 7 → blocked, 10 → cancelled, anything else → error. So `max_turns` is blocked, budget and aborted are cancelled, a final `ErrCompileCheckFailed` is failed, and a final `ErrNodeNotInstalled`, write failure or gate failure is error (T40) · source: spec §4.1 status comments, R24 (open); default · by: feature-tdd
- D?? · 2026-12-09 · S46 every result returned after the compile step lists every spec node in order. Nodes not reached are `not_started`, and `Workflow` and `SpecHash` are filled. Errors before the compile step return the zero result (T11, T15, T17, T20, T40) · source: spec R19, R24 · by: feature-tdd
- D?? · 2026-12-09 · S46 answer rules are checked in the §4.3 table order, and the first broken rule is the reported problem. "Blank" means empty after `strings.TrimSpace`. A missing field, `null`, a non-object, trailing data or a JSON type mismatch is `the answer is not the node_body JSON object: <detail>` · source: spec §4.3, R11 · by: feature-tdd
- D?? · 2026-12-09 · S46 an unknown or empty stop reason with no adapter error is `ErrBuilderFailed` (exit 9), and nothing is written (fail closed) · source: spec R16 (open); default · by: feature-tdd
- D?? · 2026-12-09 · S46 `MatchesWriteAllowlist` never matches a path with a `..` part, an absolute path or a path with a backslash. A bad pattern (`path.Match` error) does not match. `<dir>/**` does not match `<dir>` itself. `NodeBodyPath` and `NodePromptPath` join strings without cleaning, so a node id that leaves the folder is refused by the allowlist · source: spec §4.3, R14; finder E10 · by: feature-tdd
- D?? · 2026-12-09 · S46 a body is marked only when its first line (up to the first `\n`) equals `BuilderMarkerLine(id, hash)` exactly. A CRLF line ending, a BOM, a short hash, another node id or the marker on a later line all count as unmarked, so the node is rebuilt · source: spec R08, §4.3; finder E36 · by: feature-tdd
- D?? · 2026-12-09 · S46 the run id reads exactly 3 random bytes with `io.ReadFull` (a short read is `ErrPreparingBuild`) and formats the clock in UTC · source: spec §4.4, 06-contracts §8 · by: feature-tdd
- D?? · 2026-12-09 · S46 `BuildNodeDTO.Failures` is always a list (`[]` in JSON, never `null`), and a node cost with no builder run is `"0.00"`. `ToBuildDTO` keeps the full spec hash; the text output cuts it to 12 characters only when it is longer · source: spec §4.6; finder E45, E48 · by: feature-tdd
- D?? · 2026-12-09 · S46 `forge build` with a positional argument is `ErrInvalidInput` (exit 2) without calling the service, like `forge compile`. An unknown flag fails with Cobra's error and prints nothing on stdout. The table test compares lines with trailing spaces trimmed · source: `internal/cli/compile_command.go` requireNoCompileArguments; spec §4.6 · by: feature-tdd
- D?? · 2026-12-09 · S46 gate note counts: `<b> built` counts nodes the builder wrote in this run, `<r> reused` counts reused nodes, and `<t> tested nodes` counts nodes with an L1 call. Unknown kinds and llm, agent and branch nodes are not counted as tested (T09, T18, T33, T34) · source: spec R22, R07 · by: feature-tdd
- D?? · 2026-12-09 · S46 T01 also refuses `format` and `enum` in the node-body schema. The §4.2 schema uses neither, and strict structured outputs may not accept them · source: spec D04 · by: feature-tdd
