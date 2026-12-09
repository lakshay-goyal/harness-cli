# S34 test manifest

Go rows are unit and command tests in `internal/config`, `internal/adapters`, `internal/services` and `internal/cli`.
In Go a missing type stops the whole test package from compiling, so every Go row is "red: compile". The first
undefined name the compiler reports is given. Every new test was also type-checked against throwaway stubs with the
§4 signatures, in a scratch copy outside the repo, so the only reason it is red is the missing production code.

TypeScript rows (T37–T41, T45, T46) are `node:test` tests stored as `internal/assets/typescript/project/tests/forge/*.test.ts.tmpl`,
plus the verbatim fixture `tests/forge/fixtures/workflow_fixture.ts`. They import `src/forge/*` and `src/runtime/*`, which exist
only in a compiled project, so they run through T42. To prove they are red for the right reason, they were copied into a
scratch project with the S26/S27 runtime. With no `src/forge/`, `node --test` fails with `ERR_MODULE_NOT_FOUND src/forge/node_context.ts`
(run_node.test.ts) and `src/forge/run_node.ts` (run_workflow.test.ts). With empty stub modules every file parses and linking fails
on the missing exports (`createNodeContext`, `runActionNode`).

Each test has its row id in a comment above it (`// T07 (R07): …`).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R32 | TestLoadNodeConfigDefaultsToNode | internal/config/node_config_test.go | red: compile (undefined: DefaultNodeCommand, LoadNodeConfig) |
| T02 | R32 | TestLoadNodeConfigRejectsLineBreaksAndNul | internal/config/node_config_test.go | red: compile (undefined: LoadNodeConfig). The NUL case skips on Unix, where the OS refuses a NUL byte in an environment value. |
| T03 | R33 | TestNodeRunnerRunsNodeWithArgumentsDirectoryAndTimeout, TestNodeRunnerKeepsANilEnvironment | internal/adapters/node_runner_test.go | red: compile (undefined: adapters.NewNodeRunner) |
| T04 | R33 | TestNodeRunnerCheckVersionTrimsOutputAndReportsFailures | internal/adapters/node_runner_test.go | red: compile (undefined: adapters.NewNodeRunner) |
| T05 | R04 | TestGuardNodeVersionAcceptsAndRejectsVersions | internal/services/compile_service_test.go | red: compile (undefined: models.CompileResult, guardNodeVersion) |
| T06 | R08 | TestOutputPathForMapsTemplatePaths | internal/services/template_renderer_test.go | red: compile (undefined: outputPathFor) |
| T07 | R07 | TestTemplateRendererDiscoversEveryFileWithoutAList | internal/services/template_renderer_test.go | red: compile (undefined: newTemplateRenderer) |
| T08 | R08, R11 | TestTemplateRendererUsesPercentDelimitersAndFailsOnMissingKeys | internal/services/template_renderer_test.go | red: compile (undefined: newTemplateRenderer) |
| T09 | R10 | TestCopyRuntimeFilesSkipsTestFiles | internal/services/template_renderer_test.go | red: compile (undefined: copyRuntimeFiles) |
| T10 | R11 | TestTypeScriptTargetRejectsTwoTemplatesForOnePath | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T11 | R16, R17, R18 | TestTypeScriptTargetRejectsUnsupportedNodeFields, TestCompileSpecUnsupportedMessageNamesNodeFieldAndReason | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T12 | R19 | TestTypeScriptTargetMapsRetryPolicies | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T13 | R20 | TestTypeScriptTargetOrdersNodesTopologicallyByEdges | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T14 | R21 | TestTypeScriptTargetChecksOnFailRoutes | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T15 | R22 | TestTypeScriptTargetChoosesTriggerTimeZone | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T16 | R23 | TestRenderSchemaTypesMapsEverySubsetType, TestTypeScriptTargetRejectsBadSchemas | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T17 | R15, R19 | TestBuildNodeDefinitionWritesCanonicalJSON | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T18 | R07, R13, R15, R23, R25 | TestTypeScriptTargetMatchesGoldenXPostingProject | internal/services/typescript_target_golden_test.go | red: compile (undefined: assets.TypeScriptTemplateFiles). Goldens are written by `-update` in feature-execute. |
| T19 | R07, R13, R15 | TestTypeScriptTargetMatchesGoldenAllKindsProject | internal/services/typescript_target_golden_test.go | red: compile (undefined: assets.TypeScriptTemplateFiles) |
| T20 | R09 | TestTypeScriptTargetKeepsExistingLLMOwnedFiles | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T21 | R14 | TestTypeScriptTargetIsDeterministic | internal/services/typescript_target_test.go | red: compile (undefined: assets.TypeScriptTemplateFiles) |
| T22 | R07, R24 | TestEveryNodeKindHasANodeTemplate | internal/services/typescript_target_test.go | red: compile (undefined: assets.TypeScriptNodeTemplateDirectory) |
| T23 | R24 | TestGeneratedTypeScriptUsesOnlyStrippableSyntax | internal/services/typescript_target_test.go | red: compile (undefined: assets.TypeScriptTemplateFiles) |
| T24 | R12 | TestTypeScriptTargetWritesInPathOrderAndReportsTheFailingPath | internal/services/typescript_target_test.go | red: compile (undefined: apperrors.ErrWritingCompiledProject) |
| T25 | R13 | TestTypeScriptTargetCountsTemplatedAndLLMFiles | internal/services/typescript_target_test.go | red: compile (undefined: models.CompileResult) |
| T26 | R02 | TestCompileWithUnknownTargetListsKnownTargets | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T27 | R03 | TestCompileUsesTheOutDirectoryStore | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T28 | R04 | TestCompileStopsBeforeWritingWhenNodeIsMissingOrOld | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T29 | R05, R06 | TestCompilePassesSpecAndIntentErrorsThrough | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T30 | R26 | TestCompileCheckRunsMainWithCheckFlag | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T31 | R26 | TestCompileCheckFailuresReturnCheckFailed | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T32 | R34 | TestCompileLogsFailureOnceAndSuccessAtInfo | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T33 | R01 | TestNewCompileServiceRejectsDuplicateTargets | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T34 | R01 | TestCompileCommandPrintsTheSummary | internal/cli/compile_command_test.go | red: compile (undefined: models.CompileResult, newCompileCommand) |
| T35 | R02, R03 | TestCompileCommandPassesTargetAndOutFlags | internal/cli/compile_command_test.go | red: compile (undefined: newCompileCommand) |
| T36 | R04, R26 | TestCompileCommandMapsErrorsToExitCodes | internal/cli/compile_command_test.go | red: compile (undefined: apperrors.NewErrCompileCheckFailed, newCompileCommand) |
| T37 | R27, R29 | "read retries map 429/timeout and honour Retry-After", "read retries use a seed from run:node", "connector call errors map to runtime errors", "read failures outside retryOn are not retried" | internal/assets/typescript/project/tests/forge/run_node.test.ts.tmpl | red: load (ERR_MODULE_NOT_FOUND src/forge/node_context.ts). Runs only in a compiled project, through T42 (red: compile). |
| T38 | R28, R29 | "write composes retry, idempotency and gate in simulate mode and never double-posts", "write releases the key when the connector refuses with 4xx", "write never double-posts after a 5xx on an unsafe external write", "write returns the connector result and passes the key" | internal/assets/typescript/project/tests/forge/run_node.test.ts.tmpl | red: load (ERR_MODULE_NOT_FOUND src/forge/node_context.ts), through T42 |
| T39 | R28 | "idempotency key is sha256 of canonical key parts" | internal/assets/typescript/project/tests/forge/run_node.test.ts.tmpl | red: load (ERR_MODULE_NOT_FOUND src/forge/node_context.ts), through T42 |
| T40 | R31 | "runWorkflowOnce follows order and records spans and the run", "… skips untaken branches", "… fails on a bad branch result", "… routes failed checks", "… stops at approvals" | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl (+ tests/forge/fixtures/workflow_fixture.ts) | red: load (ERR_MODULE_NOT_FOUND src/forge/run_node.ts), through T42 |
| T41 | R30 | "main.ts --check and an unknown flag", "main.ts modes exit 2 when their module is missing" | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl | red: load (ERR_MODULE_NOT_FOUND src/forge/run_node.ts), through T42 |
| T42 | R24, R26, R30 | TestCompiledProjectLoadsAndPassesItsTestsWithRealNode | internal/services/typescript_target_node_test.go | red: compile (undefined: assets.TypeScriptTemplateFiles). Skips when node >= 22.18 is missing; node v24.22.0 is installed on this machine. |
| T43 | R01, R10 | TestUserCanCompileTheXPostingSpec | tests/e2e/wave_04_e2e_test.go | not written here: e2e, handed to wire-wave-4 |
| T44 | R04 | TestCompileWithoutNodeExitsNine | tests/e2e/wave_04_e2e_test.go | not written here: e2e, handed to wire-wave-4 |
| T45 | R30, R31 | "toSimulationTrigger maps every trigger type", "toSimulationWorkflow satisfies the S35 seam", "… reports a rejected approval as failed", "… seeds retries from the context seed", "… rethrows runtime errors after writing the run record" | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl | red: load (ERR_MODULE_NOT_FOUND src/forge/run_node.ts), through T42 |
| T46 | R29, R35 | "a connector 401 ends the run with error code unauthorized" | internal/assets/typescript/project/tests/forge/run_workflow.test.ts.tmpl | red: load (ERR_MODULE_NOT_FOUND src/forge/run_node.ts), through T42 |
| T47 | R32 | TestLoadNodeConfigTreatsWhitespaceAsBlankAndKeepsOtherValues | internal/config/node_config_test.go | red: compile (undefined: LoadNodeConfig) |
| T48 | R26, R33 | TestNodeRunnerRunReturnsTimeoutErrorsUnchanged | internal/adapters/node_runner_test.go | red: compile (undefined: adapters.NewNodeRunner) |
| T49 | R12 | TestTypeScriptTargetReportsAWriteErrorWhenTheOutRootIsAFile | internal/services/typescript_target_test.go | red: compile (undefined: apperrors.ErrWritingCompiledProject) |
| T50 | §4.6 | TestWorkflowTemplateBuildsProjectDirectoryWithFileURLToPath | internal/services/typescript_target_test.go | red: compile (undefined: assets.TypeScriptTemplateFiles) |
| T51 | R02, §4.4 | TestCompileTargetNameMatchesExactly | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T52 | R26 | TestCompileReturnsAContextCancelUnchanged | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T53 | R26 | TestEvaluateCompileCheckReadsOnlyTheFirstStdoutLine | internal/services/compile_service_test.go | red: compile (undefined: evaluateCompileCheck) |
| T54 | R26, §4.2 | TestEvaluateCompileCheckDetailIsTheLastStderrLineCutByRune | internal/services/compile_service_test.go | red: compile (undefined: evaluateCompileCheck) |
| T55 | R06 | TestCompileRejectsSpecsS05Refuses | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |
| T56 | §4.6 | TestTypeScriptTargetWritesPromptStubFromPromptText | internal/services/typescript_target_test.go | red: compile (undefined: assets.TypeScriptTemplateFiles) |
| T57 | R09 | TestTypeScriptTargetStopsWhenStubExistenceCannotBeChecked | internal/services/typescript_target_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T58 | R07, R11 | TestNewTypeScriptTargetTurnsWalkErrorsIntoRenderingErrors | internal/services/template_renderer_test.go | red: compile (undefined: NewTypeScriptTarget) |
| T59 | R04, §5 | TestCompileChecksNodeBeforeReadingTheSpec | internal/services/compile_service_test.go | red: compile (undefined: NewCompileService) |

## New rows (not in spec section 7)

The edge-case finder numbered its cases E01–E40, which clash with the spec's section 6 ids. Here they are named EC01–EC40.

| row | edge case | source |
|---|---|---|
| T47 | EC08: `FORGE_NODE_COMMAND` whitespace only, surrounding spaces, `node --inspect` | R32, §4.3 |
| T48 | EC14: the process runner returns `context.DeadlineExceeded` for a timeout | R26, R33, adapters/process_runner.go:92-94 |
| T49 | EC02, EC31: `--out` is an existing file (a raw OS error must become a typed error) | R03, R12 |
| T50 | EC05: `import.meta.url` of a project path with a space | §4.6 (`projectDirectory` from `import.meta.url`) |
| T51 | EC06: `--target ""`, `TypeScript`, ` typescript ` | R02, §4.4 (`""` = typescript) |
| T52 | EC15, EC40: Ctrl-C (context cancel) during `--check` | R26 |
| T53 | EC16, EC17: first stdout line only; extra lines, CRLF, BOM, key order, spaces | R26 |
| T54 | EC18: blank stderr, unicode cut by rune, control characters | R26, §4.2 |
| T55 | EC20, EC21: zero nodes; node ids with `..`, `/`, uppercase | R06, S05 CheckSpec (spec_service_guards.go:122, 161-162) |
| T56 | EC24: prompt ends in `.md`, is blank, is unicode, looks like a template | §4.6 (prompt stub rule), E24 |
| T57 | EC29: `FileExists` returns an error instead of false | R09 |
| T58 | EC32: walking the embedded template folders fails | R07, R11 |
| T59 | EC35: a missing node hides a missing spec (the version check runs first) | R04, §5 step order, Q03 |

## Edge-case decisions (cases not in section 7)

- EC01 blank, spaces-only or tab-only `--out`: covered by T27 (a tab case was added).
- EC02 `--out` is a file or an unwritable folder: new row T49. `..` and absolute `--out` values are allowed, because the user chooses where to write. An unwritable folder takes the same path as T49 and T24.
- EC03 `--out` with a space: covered by T27 (`my project`) and T03 (the folder is passed as one argument). `FORGE_PROJECT_DIR` with a space is out of scope: wire-wave-4 builds the project store, and S34 only receives it.
- EC04 relative `--out` and `FORGE_DIR`: `OutDirectory` and the node `Directory` both come from the same store's `RootDirectory()` (T25, T30). How `FORGE_DIR` resolves is `main.ts` behaviour (§4.9), covered when T42 runs the compiled project. Making paths absolute is out of scope.
- EC05 `import.meta.url` with `%20`: new row T50.
- EC06 target name case and spaces: new row T51.
- EC07 extra positional argument: covered by T35.
- EC08 `FORGE_NODE_COMMAND` whitespace or arguments: new row T47.
- EC09 relative `FORGE_NODE_COMMAND` (`./node`): out of scope. The OS resolves a relative program path against `Directory`. The documented value is a name on PATH or an absolute path. Recorded as a decision.
- EC10 CRLF or a trailing blank line in `node --version`: covered by T04 (a case was added). A BOM is out of scope, because node never prints one.
- EC11 overflowing, short and long versions: covered by T05 (cases `v99999999999.0.0` accepted, `v99999999999999999999.0.0`, `v22.18` and `v22.18.0.1` unreadable).
- EC12 `v22.18.0-rc.1` is accepted: covered by T05. Recorded as a decision (§6 E06: the suffix is ignored).
- EC13 `node --version` exits non-zero: covered by T04 and T28.
- EC14 the runner returns a timeout as an error: new row T48, plus the T31 "timeout" case. The fake runner returns `context.DeadlineExceeded` and the service must give exit 6 with "timed out after 60s".
- EC15 killed by a signal: covered by T31 (case "killed by a signal", ExitCode -1 gives exit 6). Context cancel: new row T52.
- EC16 more than 16 MiB of output, truncation: covered by T53 (only the first line counts). `NodeRunResult` has no truncation flag, so a truncated tail cannot fail a good check.
- EC17 BOM, spaces, key order, later lines: new row T53.
- EC18 detail cut by rune, control characters: new row T54.
- EC19 node removed between the version check and the check: covered by T31 ("cannot start" gives exit 9).
- EC20 zero nodes: new row T55 (S05 CheckSpec refuses it with "at least one node is required", so the target never sees it).
- EC21 node ids that escape the output root, or uppercase ids: new row T55. S05's `nodeIDPattern` `^[a-z][a-z0-9_]*$` rejects them, and compile always runs CheckSpec before the target (R06). Duplicate ids are S05's `broken_duplicate_node_id` rule. `main` and `forge` cannot collide, because node files live under `src/nodes/<id>/`.
- EC22 escaping of spec text: covered by T18. The x_posting test spec's guard rules hold quotes, `</script>`, a newline, unicode and U+2028, and the golden locks the bytes. T17 checks the canonical JSON. Invalid UTF-8 cannot reach the target, because the spec is parsed from YAML (which must be valid UTF-8). Text over 1 MB is out of scope (no limit is specified).
- EC23 a spec id that is not a valid npm name: out of scope, accepted. Only JSON escaping is promised (§4.5), and `--check` does not use npm.
- EC24 prompt stub fallbacks: new row T56.
- EC25 an invalid IANA time zone: out of scope for S34. Only a blank zone is unsupported (R22). The zone is checked by S26 `checkTimeZone` when the project simulates or runs.
- EC26 no time in outputs: covered by T21.
- EC27 an absolute `OutDirectory` and R14 "identical on every machine": covered by T21 and T18. Recorded as a decision: R14's "identical CompileResult" is per machine and output root. Goldens store `files.txt` and file contents, never `OutDirectory`.
- EC28 compile twice on a non-empty store: covered by T20 and T21.
- EC29 an empty stub, or a `FileExists` error: an empty existing stub is kept (added to T20). A `FileExists` error is new row T57.
- EC30 a write fails halfway: covered by T24.
- EC31 `src` is a file, or a folder is read-only: covered by T24 and T49.
- EC32 a walk error, or a path with a backslash: new row T58. An embedded path never has a backslash (embed.FS uses `/`).
- EC33 `foo.test.ts.bak`, `x.test.mts`, `.test.ts`: covered by T09 (cases added).
- EC34 a runtime file on a project path: covered by T10 (second case).
- EC35 a missing node hides a missing spec: new row T59.
- EC36 compile before design is done: out of scope by D18 (compile changes and checks no phase; the gate belongs to S46). Recorded as a decision.
- EC37 an old schema_version or corrupt YAML: covered by T29 (any S05 error is returned unchanged).
- EC38 a node binds to itself: covered by T11 (case "binding to itself").
- EC39 logging once: covered by T32.
- EC40 exit codes through the command, and context cancel: covered by T36 (codes 1, 2, 3, 6, 9) and T52 (cancel).

## Decisions taken while writing the tests

- D?? · 2026-12-09 · Test fakes use domain-prefixed names (`compileFakeTarget`, `compileFakeNodeRunner`, `compileFakeSpecService`, `compileFakeIntentService`, `compileCountingFailingStore`, `nodeRunnerFakeProcessRunner`) instead of §7's `fakeX`/`countingFailingStore`, so parallel wave-4 merges never clash · source: coordinator rule (package-level test names carry the domain prefix) · by: feature-tdd
- D?? · 2026-12-09 · `models.CompileResult` gains `SpecID string \`json:"spec_id"\`` and `NodeCount int \`json:"node_count"\``, so `forge compile` can print the §4.10 summary (spec id, "(5 nodes)") from the result alone, as Q02 requires. §4.1 has neither field. The target fills both (T25) · source: §4.10 vs §4.1 gap; Q02 default · by: feature-tdd
- D?? · 2026-12-09 · `projectTemplateData.Nodes` is in run order (R20), so `workflow.ts` writes `order` by ranging over `.Nodes`. Tests read the order, the definitions, the trigger and the schemas through small `fstest.MapFS` templates (`<% range .Nodes %>`, `<% .DefinitionJSON %>`, `<% .TriggerJSON %>`, `<% .SchemaTypes %>`, `<% .SchemasJSON %>`), not through the unexported helpers of §4.4, which have no signatures · source: §4.4 template data; default · by: feature-tdd
- D?? · 2026-12-09 · `SchemasJSON` is the bare JSON object (the template adds `export const schemas … =`), and `SchemaTypes` is the `export type …;` lines in byte order of name · source: §4.7; default · by: feature-tdd
- D?? · 2026-12-09 · `TriggerJSON` leaves `time_zone` out when no zone applies (a webhook or manual trigger without tz), the same as "absent optional fields are left out" in §4.6 · source: §6 E21; default · by: feature-tdd
- D?? · 2026-12-09 · A `FORGE_NODE_COMMAND` that is blank after trimming means `node`. Any other value is kept unchanged: it is not trimmed and not split, so `node --inspect` is one program name and fails as not found (exit 9) · source: EC08; R32 "blank → node"; judge_config precedent of no trimming · by: feature-tdd
- D?? · 2026-12-09 · `NodeRunner.Run` returns process-runner errors unchanged, including `context.DeadlineExceeded`. During `--check` the service maps `context.DeadlineExceeded` to `ErrCompileCheckFailed{Detail: "timed out after 60s"}` (exit 6) and returns `context.Canceled` unchanged. Any other `Run` error becomes `ErrNodeNotInstalled` (exit 9) · source: EC14, EC15; R26; adapters/process_runner.go:92-94 · by: feature-tdd
- D?? · 2026-12-09 · The `--check` first stdout line must equal `{"ok":true,"nodes":<n>,"spec_hash":"<hash>"}` byte for byte, after dropping one trailing `\r`. Later lines are ignored. Another key order, spaces or a BOM fail the check (exit 6) · source: R26; EC16, EC17 · by: feature-tdd
- D?? · 2026-12-09 · `ErrCompileCheckFailed.Detail` is the last non-blank stderr line, cut to 200 runes (valid UTF-8). It is empty when stderr has no non-blank line. Control characters print as `?` in `Error()` · source: R26, §4.2; EC18 · by: feature-tdd
- D?? · 2026-12-09 · `guardNodeVersion` ignores a pre-release suffix (`v22.18.0-rc.1` is accepted). A part that does not fit an int, or a version without exactly three numeric parts, is `ErrNodeVersionUnreadable` · source: §6 E06, E07; EC11, EC12 · by: feature-tdd
- D?? · 2026-12-09 · The target name must match exactly (no case folding, no trimming). Only `""` means typescript · source: §4.4; EC06 · by: feature-tdd
- D?? · 2026-12-09 · When `FileExists` on an LLM-owned path returns an error, the compile stops with `ErrWritingCompiledProject` naming that path and keeping the cause, and writes nothing. An existing stub is never assumed absent · source: R09, R12; EC29 · by: feature-tdd
- D?? · 2026-12-09 · A prompt that is blank after trimming falls back to `Write the prompt for <id> here.`, the same as a value ending in `.md` · source: §4.6; EC24 · by: feature-tdd
- D?? · 2026-12-09 · An unsupported `edges` problem uses Field `edges` (tests do not check NodeID). Schema-name problems are checked by Reason only · source: R20, R23 · by: feature-tdd
- D?? · 2026-12-09 · No phase guard in `forge compile` (D18). An invalid IANA zone, a relative `FORGE_NODE_COMMAND`, a non-npm-valid spec id and `FORGE_PROJECT_DIR` handling are out of scope for S34 · source: D18, R22, §4.5; EC09, EC23, EC25, EC36 · by: feature-tdd
- D?? · 2026-12-09 · R14 "identical CompileResult on every machine" holds per output root. `OutDirectory` is the store's root, and goldens never store it (only `files.txt` and file contents) · source: R13, R14; EC27 · by: feature-tdd
- D?? · 2026-12-09 · The project test fixture is stored verbatim as `typescript/project/tests/forge/fixtures/workflow_fixture.ts` (no `.tmpl`). It is not a `*.test.ts`, so `make test-runtime` ignores it. The two project test files are `.test.ts.tmpl` as §4.5 says. The T41 missing-module checks run in a temporary copy of `src/` with the module removed, so they stay valid after S35 adds `runtime/sim/run_simulation.ts` and S40 adds `eval_runner.ts` · source: §4.5; S35, S40 ownership · by: feature-tdd
- D?? · 2026-12-09 · The golden update flag is `-update` (`flag.Bool("update", …)` in `typescript_target_golden_test.go`). Later golden specs in package services (S57, S58) must reuse it, not define it again · source: D17 · by: feature-tdd
- D?? · 2026-12-09 · The service tests do not check `ErrNodeNotInstalled.Command`, because `CompileService` gets no node command (the `NodeRunner` interface has no getter). feature-execute must choose how the §4.2 message names the program, for example from `exec.Error.Name` or the wiring · source: §4.2, §4.4 gap · by: feature-tdd
