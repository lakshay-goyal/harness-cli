# S77 · Live read probe · test manifest

Written by `feature-tdd` on 2026-12-09, against the branch `feature/002-S77-live-read-probe`, cut from `feature/002-forge-v1`. Rows T01–T31 come from spec §7.
T32–T35 are e2e rows handed to wire-wave-12 (S85), and S77 does not write them. Rows T36–T41 are new and come from the edge-case review below.

How "red" was checked:
- `cd internal/assets/typescript && node --test "**/*.test.ts"` gives 698 tests, 673 pass and 25 fail. The failures are the 23 T01 subtests, the T01 parent, and `runtime/probe.test.ts`, which cannot load.
- `go test ./internal/{requests,repositories,services,mappers,cli}/` gives `[build failed]` for all five packages. `go build ./...` passes, so production code is untouched.
- Extra check, outside the worktree: every new test was type-checked and run in a scratch copy against a throwaway implementation written from spec §4. Nothing from that copy was committed.
  - TypeScript: 153/153 new tests pass, and the full runtime suite passes 815/815.
  - Go: every new row passes.
  - The only failures left were the S34 goldens. Q04 says the execute stage regenerates them with `-update`.
  - Conclusion: every row can be met by a spec-conforming implementation.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | the probe gate refuses every write and holds no write path | internal/assets/typescript/runtime/effect_gate_probe.test.ts | red: assertion (mode "probe" throws `unknown_mode`; 23 of 23 subtests fail) |
| T02 | R03 | live and simulate gates behave as before and near-miss modes stay unknown | internal/assets/typescript/runtime/effect_gate_probe.test.ts | green-before: regression guard. R03 requires S27's live/simulate behaviour and `unknown_mode` for near-miss modes to stay unchanged, and they already exist |
| T03 | R04 | selectProbeTargets keeps read action nodes in order and refuses bad node ids | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T04 | R05 | the probe registry forwards allowed reads and sends everything else to the gate | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T05 | R06, R09 | runReadProbe calls each read node once and keeps outputs out of the report | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T06 | R07 | classifyProbeError maps errors without reading messages | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T07 | R08 | overallProbeStatus never treats unknown as a pass | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T08 | R10, R11 | runProbeMain prints one report line and returns the documented exit codes | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T09 | R11 | parseProbeArguments reads run id, connectors folder and repeated nodes | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T10 | R12 | TestProbeRequestRejectsBadNodeIDsAndTriggers | internal/requests/probe_request_test.go | red: compile (undefined: ProbeRequest) |
| T11 | R22 | TestLiveProbeRepositorySavesAndFindsRecords | internal/repositories/live_probe_repository_test.go | red: compile (undefined: models.LiveProbeRecord, NewLiveProbeRepository) |
| T12 | R21 | TestNewLiveProbeServiceRejectsMissingDependencies | internal/services/live_probe_service_test.go | red: compile (undefined: LiveProbeDependencies, NewLiveProbeService) |
| T13 | R13 | TestProbeLiveRejectsUnknownAndWriteNodesBeforeRunning | internal/services/live_probe_service_test.go | red: compile (undefined: LiveProbeService, requests.ProbeRequest) |
| T14 | R14, R32 | TestProbeLiveChecksEntryConnectorsAndSecretsBeforeRunning | internal/services/live_probe_service_test.go | red: compile (undefined: apperrors.ErrLiveProbeEntryNotFound, ErrLiveProbeSecretMissing) |
| T15 | R15 | TestProbeLiveRunsProbeEntryWithRunIDAndConnectorsFolder | internal/services/live_probe_service_test.go | red: compile (undefined: LiveProbeSettings) |
| T16 | R16, R32 | TestDecodeLiveProbeReportRefusesBadOrInconsistentReports | internal/services/live_probe_service_report_test.go | red: compile (undefined: decodeLiveProbeReport, overallLiveProbeStatus, apperrors.ErrLiveProbeRunFailed) |
| T17 | R16 | TestProbeLiveMapsRunnerErrorsToTypedErrors | internal/services/live_probe_service_test.go | red: compile (undefined: apperrors.ErrLiveProbeCancelled) |
| T18 | R17, R18 | TestProbeLiveSavesRecordAndFailsUnlessPassed | internal/services/live_probe_service_test.go | red: compile (undefined: apperrors.ErrLiveProbeFailed) |
| T19 | R17 | TestProbeLiveReturnsSavingErrorWhenStorageFails | internal/services/live_probe_service_test.go | red: compile (undefined: apperrors.ErrSavingLiveProbe) |
| T20 | R20 | TestProbeWorkspaceProbesCandidateWithLiveConnectors | internal/services/live_probe_service_test.go | red: compile (undefined: models.LiveProbeTarget) |
| T21 | R19, R32 | TestProbeLiveLogsOutcomesWithoutValues | internal/services/live_probe_service_test.go | red: compile (services package does not build) |
| T22 | R23 | TestProbeCheckedDeployServicePassesCallsThroughWithoutProbing | internal/services/probe_checked_deploy_test.go | red: compile (undefined: NewProbeCheckedDeployService) |
| T23 | R24 | TestDeployWithProbeDeploysOnlyAfterAPassingProbe | internal/services/probe_checked_deploy_test.go | red: compile (undefined: NewProbeCheckedDeployService, models.ProbedDeployment) |
| T24 | R25, R26 | TestLiveProbeMapperBuildsDTOs | internal/mappers/live_probe_mapper_test.go | red: compile (undefined: models.LiveProbeRecord, ToLiveProbeDTO, ToProbedDeploymentDTO, dtos.LiveProbeDTO) |
| T25 | R25 | TestProbeCommandPrintsResultAndExitCodes | internal/cli/probe_command_test.go | red: compile (undefined: newProbeCommand, requests.ProbeRequest) |
| T26 | R26, R27 | TestDeployCommandProbeFlag | internal/cli/deploy_command_test.go | red: compile (undefined: newDeployCommandWithProbe, models.ProbedDeployment) |
| T27 | R28, R29 | TestUpdateRunsLiveProbeWhenPlanListsIt | internal/services/update_service_probe_test.go | red: compile (unknown field LiveProbeService in UpdateDependencies) |
| T28 | R28 | TestUpdateSkipsLiveProbeWhenNoReadNodeUsesChangedConnector | internal/services/update_service_probe_test.go | red: compile (unknown field LiveProbeService in UpdateDependencies) |
| T29 | R30 | TestUpdateWithoutProbeCheckKeepsStageSequence | internal/services/update_service_probe_test.go | red: compile (unknown field LiveProbeService). It guards S63's existing stage order, so adding the field alone would turn it green |
| T30 | R31 | TestUpdateWithoutLiveProbeServiceFailsClosedOnlyWhenAReadNodeMustBeProbed | internal/services/update_service_probe_test.go | red: compile (UpdateDependencies has no field LiveProbeService; undefined: apperrors.ErrLiveProbeUnavailable) |
| T31 | R06, R09, R10, R16 | TestCompiledProjectProbeEntryPrintsAValidReportWithRealNode | internal/services/live_probe_service_node_test.go | red: compile (undefined: decodeLiveProbeReport). With node ≥ 22.18 it also fails until `project/src/probe.ts` exists. It skips when node is missing |
| T32 | R25, R14 | TestProbeWithoutConnectorsFileExitsNotFound | tests/e2e/wave_12_e2e_test.go (S85) | not written: handed to wire-wave-12 (S85) |
| T33 | R13 | TestProbeOfWriteNodeExitsInvalidInput | tests/e2e/wave_12_e2e_test.go (S85) | not written: handed to wire-wave-12 (S85) |
| T34 | R24, R26 | TestDeployWithProbeRefusesWhenProbeFails | tests/e2e/wave_12_e2e_test.go (S85) | not written: handed to wire-wave-12 (S85) |
| T35 | R14, R32 | TestProbeWithMissingSecretExitsDependencyUnavailable | tests/e2e/wave_12_e2e_test.go (S85) | not written: handed to wire-wave-12 (S85) |
| T36 | R06, R07, D01 | runReadProbe keeps probing after a failed node and skips reads that need its output | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T37 | R06 | runReadProbe seeds triggers from now() and records whole non-negative latencies | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T38 | R07 | runReadProbe treats synchronous throws like rejections | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T39 | R10, R11 | runProbeMain returns 1 with only the error name when setup, the clock or output fails | internal/assets/typescript/runtime/probe.test.ts | red: load (ERR_MODULE_NOT_FOUND runtime/probe.ts) |
| T40 | R15 | TestProbeLiveFailsBeforeRunningWhenNoRunIDCanBeMade | internal/services/live_probe_service_test.go | red: compile (services package does not build) |
| T41 | R28 | TestUpdateProbeNodeListIsUniqueReadNodesInSpecOrder | internal/services/update_service_probe_test.go | red: compile (unknown field LiveProbeService in UpdateDependencies) |

Shared test helpers (not rows):
- `internal/services/live_probe_service_fakes_test.go` holds the fake NodeRunner, the fixture, the fake LiveProbeService and the fake inner DeployService.
- `internal/cli/probe_command_fakes_test.go` holds the fake LiveProbeService and the §4.10 texts.
- `internal/cli/deploy_command_fakes_test.go` gains the fake ProbeDeployService, which embeds the S51 fake.
- `internal/services/update_service_fakes_test.go` changes per spec §5 row 14. The S63 kit gets a fake LiveProbeService that always passes. The R42 nil table is unchanged.

## Edge cases from edge-case-finder, verified into the plan

Each finder edge case that spec §7 does not already cover is listed here with its decision. Spec edge-case ids (§6) are written "spec Exx"; finder ids are written "finder Exx".

| finder id | decision |
|---|---|
| E01 | covered by T01 |
| E02 | covered by T01: cases added for null, undefined, number and string requests, plus a Proxy proving that only `connector` is read before the refusal |
| E03 | covered by T01: cases added for 64 and 65 characters, a newline, unicode, a space, empty, a number and an object |
| E04 | covered by T02 |
| E05 | an empty `order` is covered by T03. An `order` that names a node missing from `nodes` is out of scope: S34 builds `order` from `nodes` and `check_project` checks it, so a compiled workflow cannot hold that |
| E06 | covered by T03: cases added for a blank or whitespace `connector`/`operation`, and for no connector |
| E07 | covered by T03 |
| E08 | covered by T03 (TS returns `workflow.order`) and T15 (Go `--node` keeps request order). R04 and R15 do not conflict |
| E09 | new row T36 (a read of a not-requested read node is `skipped`). The trigger seed is in T05 |
| E10 | new row T37 (fixed `now`). The invalid-Date `RangeError` is in new row T39 |
| E11 | new row T38 |
| E12 | covered by T06: cases added for a thrown string, null, undefined, a number, a plain object with `status`, and a throwing `message` getter |
| E13 | covered by T06: cases added for status `"401"`, 401.5, 99, 100, 599 and 600 |
| E14 | covered by T06 (a gate error with status 401 is `write_refused`) |
| E15 | covered by T06: cases added for 64 and 65 characters, uppercase, unicode, empty, a leading digit, and a non-string code |
| E16 | new row T37 (a clock that goes backwards gives an integer latency ≥ 0). Go also refuses a negative latency in T16 |
| E17 | covered by T06 (codes) and T36 (one call each, no retry) |
| E18 | covered by T06 |
| E19 | covered by T04 |
| E20 | covered by T04: cases added for the same connector with another operation, and another connector with a target's operation name |
| E21 | covered by T04 (`get` failed means nothing to close; a `close` that throws a non-Error is listed). A double `closeAll` is out of scope: R05 does not define it and runProbeMain calls it once |
| E22 | covered by T04 |
| E23 | new row T39 (`loadConnectors` throws: exit 1, `forge probe: unexpected WorkflowError`, nothing on stdout) |
| E24 | covered by T36 (spec E12: `connector_not_configured`, other node still probed) |
| E25 | covered by T06 (`ConnectorConfigurationError` `sdk_missing` is `connector_not_configured`) and T31 |
| E26 | covered by T09: cases added for a duplicate `--run-id`/`--connectors-from`, the `--run-id=value` form, an empty value, and a value that is a flag |
| E27 | covered by T09 (`~/x` and `./x` are relative; a folder with spaces is kept) and T08 (`--connectors-from "/live/x poster"` reaches `loadConnectors`) |
| E28 | covered by T03 (TS `Next_post` is `unknown_node`) and T10/T25 (Go is `ErrInvalidInput`) |
| E29 | new row T39 (`writeOutput` throws: exit 1, only the error name) |
| E30 | covered by T10: cases added for an empty trigger, a blank id, empty NodeIDs, and a long id with no length limit |
| E31 | covered by T13 (a missing spec is `ErrSpecNotFound` unchanged; an unreadable spec is the GetSpec error unchanged). Project phase/state gating is out of scope: R13 only loads the spec, and the probe is read-only |
| E32 | covered by T13: cases added for an llm node and a read action with a blank `uses` |
| E33 | covered by T16: a usage exit 2 is `bad_exit`, and the detail shows the `forge probe:` line. Spec §8 puts spec/compiled drift out of scope |
| E34 | covered by T14 |
| E35 | covered by T14: cases added for tab/newline-only and empty values, a duplicate name listed once, and no secrets at all. A unicode name is out of scope: S05 validates secret names |
| E36 | covered by T15 (a project folder with spaces is one argv element) and T20 |
| E37 | covered by T12 (all fields missing names the first one, in struct order) |
| E38 | new row T40 |
| E39 | covered by T11 (the same run id saved twice keeps the newer record) |
| E40 | covered by T16 |
| E41 | covered by T16: cases added for empty stdout, a BOM, a blank first line, trailing whitespace accepted, and garbage after the line |
| E42 | covered by T16: cases added for negative and fractional latency, `http_status` 99 and 600, ok with an error code, non-ok without one, and `nodes: null` |
| E43 | covered by T16 (another run id, schema_version 2, a duplicate node id) |
| E44 | covered by T16 (exit 2 is `bad_exit` with the detail; exit 1 with a valid failed report is accepted) |
| E45 | covered by T16 (a long unicode line cut to at most 200 runes of valid UTF-8). Redacting a key split by the cut is out of scope: R16 fixes the order as cut then redact, and a fragment shorter than a key pattern is not key-shaped |
| E46 | covered by T17 (cancelled while the runner reports a deadline is `ErrLiveProbeCancelled`) |
| E47 | out of scope: the S18 process runner owns process lifetime. A `Run` error means no stdout is decoded (T17) |
| E48 | covered by T19 (no probe file after a failed save) |
| E49 | covered by T11 (the first save on a real disk store creates `probes/`) |
| E50 | covered by T11 (an empty file, a JSON list or string, and a wrong field type are all corrupt). A wrong run id inside the file is out of scope: R22 does not define it |
| E51 | out of scope: `FindLiveProbe` gets run ids only from Forge (`NewLiveRunID`). No command takes a probe run id (§8: no listing of past probes) |
| E52 | covered by T18 (exactly 10 problems has no "more"; no `http_status` is omitted; `no_read_nodes` message) |
| E53 | covered by T25 |
| E54 | covered by T25 (`--node a --node a` is exit 2 with no service call) |
| E55 | covered by T23 and T26 |
| E56 | covered by T26 (`--probe --json` with no record prints nothing and exits 9; `--target` passes through) |
| E57 | covered by T23 (inner `Deploy` returns nil, nil: Deployment nil, no crash) |
| E58 | new row T41 (a finding id gone from the candidate is left out). A candidate spec that cannot load at probing is out of scope: the candidate spec is already loaded and built before the shadow stage |
| E59 | new row T41 (duplicates removed, candidate spec order) |
| E60 | covered by T27–T30 |
| E61 | covered by T20 (a workspace folder with spaces) |
| E62 | covered by T27 (a cancel during the probe fails the update with `live_probe_cancelled`, never stuck at `probing`) |
| E63 | out of scope for a test: no run lock is a structural guarantee, because `LiveProbeDependencies` has no lock and the probe writes only `probes/` |
| E64 | covered by T05 and T21 |
| E65 | covered by T18 (a non-UTC clock gives UTC record times, finish not before start) and T24 (RFC 3339 UTC DTO times from a CET record) |
| E66 | covered by the existing S34 golden tests. They fail once `src/probe.ts` exists, until regenerated with `-update` (Q04) |
| E67 | covered by T20 |
