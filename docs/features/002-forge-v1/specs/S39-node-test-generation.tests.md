# S39 test manifest

All rows are Go tests in `internal/services` (package `services`). In Go a missing name stops the whole test package
from compiling, so every row is "red: compile". The status gives the S39 name the test needs first. The compiler
reports these names as undefined: `TestGenerationService`, `NewTestGenerationService`, `NodeKindsWithTestFiles`,
`nodeTestGenerator`, `newNodeTestGenerators`, `fixtureStub`, `nodeTestPlan`, `planAssert`, `planFixture`, `planWindow`,
`resolveFixtureEntry`, `parsePlanAssert`, `boundInputSchemas`, `findZoneOffsetChanges`, `assets.NodeTestTemplateFiles`
and `assets.NodeTestTemplateDirectory`. No other compile error is reported (`go test -gcflags=-e`). Every test was also
type-checked with `go vet` against throwaway stubs with the section 4 signatures, in a scratch copy outside the repo.
That check was clean, so the missing production code is the only reason the rows are red. `go build ./...` still passes.

T20 and T21 compare outputs with `internal/services/test_generation_service_golden/{x_posting,all_kinds}/`. The goldens do
not exist yet. feature-execute creates them with `go test ./internal/services/ -run Golden -update`, which reuses S34's
`-update` flag. A second flag with the same name would panic.

T23–T30 compile the all-kinds spec with S34 into a `t.TempDir()` subfolder named `node tests project`, then generate the
node tests, fill the fixtures and bodies, and run `node --test --test-reporter=tap <file>`. They skip ("node ≥ 22.18 not
available", reported as NOT RUN) when Node is missing. Node v24.22.0 is installed here, so they will run.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R07 | TestResolveFixtureEntryMapsNamesAndRejectsUnsafePaths | internal/services/test_generation_service_plans_test.go | red: compile (undefined: resolveFixtureEntry, planFixture) |
| T02 | R08 | TestParsePlanAssertAcceptsTheSmallGrammarOnly, TestParsePlanAssertRejectsEverythingElse, TestParsePlanAssertMarshalsInFixedFieldOrder | internal/services/test_generation_service_plans_test.go | red: compile (undefined: parsePlanAssert) |
| T03 | R15 | TestBoundInputSchemasFollowsBindingsToUpstreamSchemas, TestBoundInputSchemasOfANodeWithoutInputsIsAnEmptyObject | internal/services/test_generation_service_plans_test.go | red: compile (undefined: boundInputSchemas) |
| T04 | R09, R10, R11, R12, R13 | TestActionTestGeneratorBuildsPlanForReadsAndWrites | internal/services/action_test_generator_test.go | red: compile (undefined: newNodeTestGenerators, planFixture) |
| T05 | R08, R14, R15 | TestTransformTestGeneratorBuildsCasesAndPropertyPlan | internal/services/transform_test_generator_test.go | red: compile (undefined: fixtureStub, planAssert) |
| T06 | R16 | TestCheckTestGeneratorWritesStubsForCasesAndMutants | internal/services/check_test_generator_test.go | red: compile (undefined: fixtureStub) |
| T07 | R17 | TestHumanTestGeneratorBuildsPlan | internal/services/human_test_generator_test.go | red: compile (undefined: nodeTestGenerator) |
| T08 | R18 | TestTriggerWindowsCoverDstAndMonthBoundariesInLondon | internal/services/trigger_test_generator_test.go | red: compile (undefined: nodeTestPlan, planWindow) |
| T09 | R18 | TestTriggerWindowsForUtcAndFrequentSchedules | internal/services/trigger_test_generator_test.go | red: compile (undefined: nodeTestPlan) |
| T10 | R18 | TestTriggerPlanCarriesProblemForBadZoneOrExpression | internal/services/trigger_test_generator_test.go | red: compile (undefined: nodeTestPlan) |
| T11 | R20 | TestControlTestGeneratorBuildsStoreWaitAndMapPlans | internal/services/control_test_generator_test.go | red: compile (undefined: newNodeTestGenerators) |
| T12 | R01 | TestGenerateNodeTestsRejectsNilSpecOrStore | internal/services/test_generation_service_test.go | red: compile (undefined: TestGenerationService, NewTestGenerationService) |
| T13 | R02, R03, R06 | TestGenerateNodeTestsWritesOneFilePerSupportedNodeAndReturnsSortedPaths | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService, assets.NodeTestTemplateFiles) |
| T14 | R02 | TestGenerateNodeTestsWritesWorkflowTriggerTestOnlyWithoutTriggerNode | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T15 | R05, R06 | TestGenerateNodeTestsKeepsExistingFixtureStubs | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T16 | R04, R24 | TestGenerateNodeTestsFailsOnTemplateErrorsAndWritesNothing | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService, assets.NodeTestTemplateDirectory) |
| T17 | R23 | TestGenerateNodeTestsMapsStoreFailuresToWritingCompiledProject | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T18 | R22 | TestGenerateNodeTestsIsDeterministic | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T19 | R06 | TestGenerateNodeTestsLogsCountsOnly | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T20 | R03, R22 | TestNodeTestsMatchGoldenXPosting | internal/services/test_generation_service_golden_test.go | red: compile (undefined: NewTestGenerationService); after that, golden missing until `-update` |
| T21 | R02, R03, R22 | TestNodeTestsMatchGoldenAllKinds | internal/services/test_generation_service_golden_test.go | red: compile (undefined: NewTestGenerationService, nodeTestPlan); after that, golden missing until `-update` |
| T22 | R21 | TestGeneratedNodeTestsUseOnlyStrippableSyntaxAndNoLiveConnectors | internal/services/test_generation_service_golden_test.go | red: compile (undefined: assets.NodeTestTemplateFiles, assets.NodeTestTemplateDirectory) |
| T23 | R09, R10, R11, R12, R13 | TestGeneratedActionTestsPassOnTheCompiledWrapperWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T24 | R11 | TestGeneratedActionTestsCatchAWrapperThatSwallowsErrorsWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T25 | R14, R15 | TestGeneratedTransformTestsPassAndCatchImpureBodiesWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T26 | R16 | TestGeneratedCheckTestsRequireEveryMutantCaughtWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T27 | R17 | TestGeneratedHumanTestsExerciseRejectAndTimeoutWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T28 | R18, R19 | TestGeneratedTriggerTestsAgreeWithGoCronWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T29 | R20 | TestGeneratedStoreWaitAndMapTestsPassWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T30 | R08, R14 | TestGeneratedAssertsFailClosedWithRealNode | internal/services/test_generation_service_node_test.go | red: compile (undefined: NewTestGenerationService); needs node ≥ 22.18, else NOT RUN |
| T31 | R25 | TestNodeKindsWithTestFilesMatchesTheGenerators | internal/services/test_generation_service_test.go | red: compile (undefined: NodeKindsWithTestFiles, newNodeTestGenerators) |
| T32 | R02 | TestGenerateNodeTestsSkipsNodesWithoutAGenerator | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T33 | R01 | TestGenerateNodeTestsRejectsNodeIdsThatAreNotSafePaths | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T34 | R04 | TestGenerateNodeTestsRejectsTwoNodesWithOneIdAndWritesNothing | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T35 | R05, R06 | TestGenerateNodeTestsWritesEachFixtureStubOnceAndListsEachPathOnce | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T36 | R05, R07 | TestTestGeneratorsNeverStubPathOrUnsafeEntries | internal/services/check_test_generator_test.go | red: compile (undefined: newNodeTestGenerators) |
| T37 | R04, R22 | TestGenerateNodeTestsWritesInPathOrderAndRecoversOnRerun | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T38 | R24 | TestNewTestGenerationServiceRejectsNilTemplateFiles | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T39 | R18 | TestTriggerOffsetChangesForZonesWithoutAndWithUnusualDst, TestTriggerWindowsForSydneyUseLocalMidnights | internal/services/trigger_test_generator_test.go | red: compile (undefined: findZoneOffsetChanges, nodeTestPlan) |
| T40 | R02, R18 | TestTriggerTestGeneratorBuildsPlanForWebhookAndManualTriggers | internal/services/trigger_test_generator_test.go | red: compile (undefined: nodeTestPlan) |
| T41 | R18 | TestTriggerWindowsAroundDstGapAndRepeatMatchCron | internal/services/trigger_test_generator_test.go | red: compile (undefined: nodeTestPlan, planWindow) |
| T42 | R23 | TestGenerateNodeTestsLogsFailuresWithPathAndCodeOnly | internal/services/test_generation_service_test.go | red: compile (undefined: NewTestGenerationService) |
| T43 | R03 | TestNodeTestTemplatesShipNoRuntimeTestsAndSkipSupportTestFiles | internal/services/test_generation_service_golden_test.go | red: compile (undefined: assets.NodeTestTemplateFiles, NewTestGenerationService) |

No row is green before the change.

## New rows (not in spec section 7)

| row | requirement | proves | source |
|---|---|---|---|
| T32 | R02 | A node with an unknown or blank kind gets no file and causes no error. | edge case E03; R02, R25 |
| T33 | R01 | A node id that does not match S05's `^[a-z][a-z0-9_]*$` (`../escape`, `a/b`, blank, `Upper`, `x y`, `café`) is refused with `ErrInvalidInput` `spec` (exit 2). Nothing is written. | E04; `internal/assets/schemas/workflow-spec.schema.json:38` |
| T34 | R04 | Two nodes with one id cause an `ErrRenderingTemplate` path collision. Nothing is written. | E05 (only the MapFS case was covered) |
| T35 | R05, R06 | A name and the same path, a repeated mutant name, and one path shared by two nodes each give one stub write. The returned paths are sorted and hold no duplicates. | E08, E09, E47 |
| T36 | R05, R07 | A path entry is used as given and never stubbed (check cases, check mutants, transform cases). An unsafe entry is never stubbed either. | E10; §4.4 "a path entry is used as given" |
| T37 | R04, R22 | Files are written in byte order of path. After a write fails partway, a rerun gives the same paths and bytes as a clean run. | E14, E15 |
| T38 | R24 | A nil `templateFiles` is refused with `ErrInvalidInput` `templateFiles` (exit 2) instead of a panic. | E17 |
| T39 | R18 | `findZoneOffsetChanges` for 2027 returns no change for UTC, Kolkata, Kathmandu and São Paulo, two changes for London, New York and Sydney, and the half-hour change for Lord Howe. Sydney's calendar windows start at local midnight. | E29 |
| T40 | R02, R18 | A trigger node in a webhook or manual spec gets a trigger plan with `windows: []` and no problem. | E34 |
| T41 | R18 | A London 01:30 schedule (inside the DST gap and the repeated hour) still gets both offset windows, and they match `internal/cron`. | E30; D10 |
| T42 | R23 | A write failure is logged at error level with `path` and `error_code` only, never the error text. | E48; D14 |
| T43 | R03 | The embedded tree is exactly the 7 support modules plus 9 templates, with no `*.test.ts` and no `.stub.tmpl`. A support file ending `.test.ts` is never copied. | E18, E19; §4.3 |

The rows that already existed also grew cases: T01 (E07: uppercase, unicode, backslash, trailing `/`, `./`, inner `..`,
`//`, empty), T02 (E23: no spaces, `'` inside, `1e3`, `-0.5`, digit-leading segment, `01`), T05 (E24: `Ledger:` and
` ledger:` fail closed), T09 (E31 zero fires → `[]`; E32 `(from, until]`), T14 (E02 zero nodes; manual trigger),
T15 (E11 corrupt stub kept), T16 (E16 execute-time failure), T17 (E13 first, third and last write), T18 (E22 `<%`,
U+2028, unicode), T26 (E36 `[]` and `"x"` inputs, missing mutant file) and T27 (E35 `timeout_ms` 0 and −1).

## Edge-case decisions (cases not in section 7)

- E01 nil spec or nil store: covered by T12. A typed-nil store inside the interface is out of scope: detecting it needs reflection (simple-code.md), and the only caller (S46) passes the store the app factory built.
- E02 zero nodes and a webhook trigger: covered by T14 ("no nodes, webhook").
- E03 unknown or empty kind: new row T32 (skipped, no error, like `llm`).
- E04 unsafe node ids: new row T33.
- E05 duplicate node ids: new row T34.
- E06 unsafe fixture entries: covered by T01.
- E07 ambiguous fixture paths: covered by T01 (cases added).
- E08, E09 duplicate stub paths: new row T35.
- E10 path entry with no file: new row T36 (never stubbed; the generated test fails because the file is missing, R14/R16).
- E11 corrupt existing stub: covered by T15 (kept byte for byte; the TS test fails at run time).
- E12 existing path is a folder: out of scope. `FileExists` behaviour belongs to S02's `FileStore`. A folder at a fixture path is a broken project, and S39 never writes a path that `FileExists` reports.
- E13 store failures: covered by T17.
- E14, E15 partial writes and write order: new row T37.
- E16 template failures: covered by T16 (an execute-time case was added).
- E17 nil `templateFiles`: new row T38. A nil logger is out of scope. Every service constructor in the repo takes the shared logger from `app.go` (S45 wiring), and no other constructor guards it.
- E18 `.stub.tmpl` names: covered by T43 (no embedded S39 file ends `.stub.tmpl`).
- E19 `.test.ts` and `.tmpl` under `support/`: covered by T43. A `.tmpl` under `support/` is out of scope, because T43 proves none ships.
- E20 byte-identical output: covered by T18, T20 and T21.
- E21 stale files after a spec change: out of scope. R04 only overwrites; deleting is S46's build cleanup. To be noted in `built/S39-node-test-generation.md`.
- E22 escaping in the inlined JSON: covered by T18.
- E23 assert variants: covered by T02.
- E24 `Ledger:` and ` ledger:`: covered by T05.
- E25 assert without a recording: covered by T30.
- E26 `$ref`, `oneOf` and `pattern`: out of scope. `models.JSONSchemaSubset` (`internal/models/workflow_spec.go:137`) has no such keywords. A missing upstream node is covered by T03. Cycles are refused by S05 before generation.
- E27 odd `sampleFromSchema` inputs: out of scope. Boolean schemas and an empty `enum` cannot be expressed in `JSONSchemaSubset`, and S05 lint refuses `minLength > maxLength` (D190).
- E28 bad zone or expression: covered by T10.
- E29 unusual DST zones: new row T39.
- E30 DST gap and repeat: new row T41.
- E31 more than 50 fires, and windows with 0 fires: covered by T09.
- E32 `(from, until]`: covered by T08 (fire at `from` excluded) and T09 (midnight case).
- E33 trigger node plus workflow trigger: covered by T14 (schedule and poll, with and without a trigger node).
- E34 webhook or manual trigger node: new row T40.
- E35 human `timeout_ms` 0, negative, float or NaN: covered by T27 (0 and −1). A float or NaN cannot reach `timeout_ms`, because S34 writes an integer number of milliseconds parsed from the duration (`typescript_target_definitions.go:137`), and the TS check `> 0` also fails NaN.
- E36 wait `2h` versus `timeout_ms`: covered by T29. S34 converts `timeout: 2h` to `"timeout_ms":7200000`, and T29 checks the compiled value.
- E37 map with exactly 1000 items: out of scope. The limit is S34's `maxMapItems` (`run_node.ts:211`) and is S34's to test. S39 R20 fixes the 2 and 1001 probes.
- E38 Retry-After ignored: covered by T23 (the outcome table checks the advance) and T24 (a broken wrapper fails).
- E39 `retry.max: 0`, unknown `retry.on` values, missing `effects`: `retry.on: [5xx]` is covered by T23 (the fetch node). Unknown values and missing `effects` are out of scope, because S05 validation refuses them before generation. `max: 0` takes the "not retryable" column of the §4.7 table in `expectedErrorPathOutcome`.
- E40 blank connector or operation, unknown output schema: out of scope for S39. `uses` is required and parsed by S34. An unknown output schema binds `null` (covered by T03), and the contract test skips schema validation when the schema is not set (R10).
- E41 check-node edge cases: covered by T26.
- E42 long property-failure messages: out of scope. R15 requires the inputs as JSON, and they are at most 5 items of 40 characters, so no truncation is needed.
- E43 old `schema_version` or a mismatched `node_id` in a stub: out of scope. `loadCaseFile` (§4.3) checks only that `inputs` is an object. The other fields are informational.
- E44 no real clock: covered by T08, T09, T20 and T21. Windows use the 2027 reference year, so goldens stay fixed whatever today's date is.
- E45 paths with spaces: covered by T23–T30. The project folder is `node tests project`, `cmd.Dir` is set, and each test file is passed as one argument.
- E46 Node missing or too old: covered by T23–T30 (`typeScriptNodeCommandOrSkip`; the skip is reported NOT RUN).
- E47 returned paths unique and sorted: covered by T35 and T13.
- E48 log content: covered by T19 (counts) and T42 (failure log).
- E49 parallel identifier clashes: every new package-level test name has the `testGeneration` prefix (the spec's `failOnPathFileStore` is `testGenerationFailOnPathFileStore`).
- E50 forbidden imports: covered by T22.

## Decisions taken while writing the tests

- `newNodeTestGenerators() []nodeTestGenerator` is the unexported list of the eight generators. It is a test seam for T04–T07, T11, T31 and T36. Spec §4.1 names the interface but not the function.
- Window order: offset-change windows come first, in time order, then `month 2027-01-31`, `month 2027-02-27`, `year 2027-12-31` (T08, T39, T41).
- A trigger node of a webhook or manual workflow gets `trigger: {type, "", "", windows: [], problem: ""}` (T40).
- The `node tests generated` log has the keys `nodes` (nodes that got a test file), `files` (paths returned) and `kept` (stubs kept). A failure log is at error level with `path` and `error_code` (T19, T42).
- Write order: every file is written in byte order of its path, with stubs under `tests/fixtures/` before `tests/nodes/` (T37).
- Unsafe node ids are refused as `ErrInvalidInput` `spec` before any rendering (T33). Duplicate ids are a path collision, `ErrRenderingTemplate` (T34).
- A nil `templateFiles` is refused as `ErrInvalidInput` `templateFiles` (T38).
- A fixture path entry's plan name is its file name without `.json`. An invalid entry keeps the entry as its name, with an empty path (T01).
- Goldens do not store `tests/nodes/support/*`. Those files are checked byte for byte against the embedded assets, which follows S34 D17 for the runtime (T20, T21).
- T24 sabotages the wrapper by replacing `    throw toRuntimeError(error);` in the compiled `src/forge/connector_errors.ts` with `    return {};`.
