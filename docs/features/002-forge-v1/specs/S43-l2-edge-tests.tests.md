# S43 · L2 edge tests · test manifest

Go files: `internal/services/schema_compatibility_test.go` (SC), `internal/services/edge_test_service_test.go` (ES),
`internal/assets/edge_template_assets_test.go` (AS). TypeScript: `internal/assets/typescript/tests/edges/edge_harness.test.ts` (TS).
Red reasons: Go packages fail to compile (`undefined: ...`); the TS file fails with `ERR_MODULE_NOT_FOUND` for `./edge_harness.ts`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R04 | TestParseOutputBindingSplitsProducerAndPath; TestNodeInputBindingsAreSortedByInputNameAndSkipLiterals | SC | red: compile (undefined: ParseOutputBinding, NodeInputBindings, EdgeBinding) |
| T02 | R04, R10 | TestCheckEdgeCompatibilityMarksAnEdgeWithoutBindingsAsControl | SC | red: compile (undefined: CheckEdgeCompatibility) |
| T03 | R05 | TestCheckEdgeCompatibilityFailsForUnknownOrSelfEdges | SC | red: compile (undefined: CheckEdgeCompatibility) |
| T04 | R06 | TestCheckEdgeCompatibilityFailsWithoutAProducerSchema | SC | red: compile (undefined: CheckEdgeCompatibility) |
| T05 | R07, R09 | TestCheckEdgeCompatibilityFailsForUnresolvableFields; TestCheckEdgeCompatibilityListsBindingsInInputNameOrder | SC | red: compile (undefined: CheckEdgeCompatibility) |
| T06 | R08, R09 | TestCheckEdgeCompatibilityWarnsForOptionalFields | SC | red: compile (undefined: CheckEdgeCompatibility) |
| T07 | R13 | TestEdgeTemplateHasExactlyOneMarker; TestEdgeTemplateImportsTheHarnessAndTheCompiledRetryModule; TestEdgeHarnessImportsOnlyNodeBuiltIns | AS | red: compile (undefined: assets.EdgeTestTemplate, EdgeCaseMarker, EdgeHarnessTS) |
| T08 | R01, R03 | TestRunEdgeTestsReturnsSpecErrorsAndUnknownForNoEdges; TestRunEdgeTestsReturnsUnknownForASpecWithNoEdges | ES | red: compile (undefined: EdgeTestFileRunner, NewEdgeTestService) |
| T09 | R02, R14 | TestRunEdgeTestsWritesAndRunsOneTestPerDataEdgeInSpecOrder | ES | red: compile (undefined: NewEdgeTestService) |
| T10 | R10, R15 | TestRunEdgeTestsSkipsControlEdgesAndFailedCompatibility; TestRunEdgeTestsGivesUnknownWhenEveryEdgeIsAControlEdge | ES | red: compile (undefined: NewEdgeTestService) |
| T11 | R11 | TestRunEdgeTestsMarksEdgesErrorInfraWhenNodeIsMissing | ES | red: compile (undefined: NewEdgeTestService) |
| T12 | R12, R13 | TestRunEdgeTestsReportsErrorInfraWhenTheHarnessCannotBeWritten; TestRunEdgeTestsReportsErrorInfraWhenOneEdgeFileCannotBeWritten | ES | red: compile (undefined: NewEdgeTestService) |
| T13 | R13, R22 | TestEdgeTestFileHoldsTheEdgeCaseAsEscapedJSON; TestEdgeTestFileEscapesHostileAndUnicodeSchemaText | ES | red: compile (undefined: NewEdgeTestService) |
| T14 | R14, R15 | TestRunEdgeTestsCombinesEdgeAndLayerStatuses; TestRunEdgeTestsListsCompatibilityFailuresBeforeRunFailures | ES | red: compile (undefined: NewEdgeTestService) |
| T15 | R16 | TestRunEdgeTestsReturnsTheContextErrorWhenCancelledBeforeTheRun; TestRunEdgeTestsReturnsTheContextErrorWhenCancelledDuringAnEdge | ES | red: compile (undefined: NewEdgeTestService) |
| T16 | R23, R22 | TestRunEdgeTestsLogsStatusesButNotTestOutput | ES | red: compile (undefined: NewEdgeTestService) |
| T17 | R21 | generateSample (5 tests: valid for 50 seeds, same seed, variant lengths, objects, formats, sampleVariant) | TS | red: ERR_MODULE_NOT_FOUND edge_harness.ts |
| T18 | R18 | validateValue: reports each broken rule with its path; wrong type once; quotes at most 200 characters; uri and email shapes | TS | red: ERR_MODULE_NOT_FOUND edge_harness.ts |
| T19 | R19 | selectPath and buildInputs (3 tests) | TS | red: ERR_MODULE_NOT_FOUND edge_harness.ts |
| T20 | R17, R18, R19 | checkEdgeSample: good pair, producer error, producer output, consumer error, consumer output, infra marker kept | TS | red: ERR_MODULE_NOT_FOUND edge_harness.ts |
| T21 | R20 | evalNodeWithMain: defaults, ok, node_error, error_infra, last line wins, harness problems, timeout | TS | red: ERR_MODULE_NOT_FOUND edge_harness.ts |
| T22 | R21 | checkEdgeSample: the same edge gives the same inputs on every run | TS | red: ERR_MODULE_NOT_FOUND edge_harness.ts |
| T23 | R14, R17 | (handed to wire-wave-5 / S45, tests/e2e/wave_05_e2e_test.go) | - | not written here: owned by S45 |
| T24 | R01 (E03) | TestRunEdgeTestsReturnsACorruptSpecErrorUnchanged | ES | red: compile (undefined: NewEdgeTestService) |
| T25 | R02 (E05) | TestRunEdgeTestsKeepsReversedPairsAsDifferentEdges; TestCheckEdgeCompatibilityTreatsTheReversedPairAsADifferentEdge | ES, SC | red: compile |
| T26 | R08 (E10) | TestCheckEdgeCompatibilityWarnsOncePerOptionalFieldOnAPath | SC | red: compile (undefined: CheckEdgeCompatibility) |
| T27 | R07 (E12) | TestCheckEdgeCompatibilityPassesAWholeOutputBindingOfANonObjectSchema | SC | red: compile |
| T28 | R07, R08 (E13) | TestCheckEdgeCompatibilityHandlesSchemasWithoutPropertiesAndStrayRequiredNames | SC | red: compile |
| T29 | R11, R12 (E23) | TestRunEdgeTestsWritesNoHarnessWhenEveryEdgeFailsCompatibility | ES | red: compile |
| T30 | R16 (E18, E24) | TestRunEdgeTestsReturnsTheContextErrorWhenCancelledInsideCheckVersionOrAFileWrite | ES | red: compile |
| T31 | R14 (E19) | TestRunEdgeTestsTurnsARunnerErrorIntoErrorInfraForThatEdgeOnly | ES | red: compile |
| T32 | R14 (E20) | TestRunEdgeTestsHandlesUnusualRunResults | ES | red: compile |
| T34 | R13 (§4.1) | TestEdgeTestFilePathAndDefaultSettings | ES | red: compile (undefined: EdgeTestFilePath) |
| T36 | R18, R21 (E29) | validateValue: length rules count code points, not UTF-16 units | TS | red: ERR_MODULE_NOT_FOUND |
| T37 | R13 (E15, E30) | TestEdgeTestFileEmitsEmptyListsAndOnlyBindingInputs | ES | red: compile |
| T38 | R13 (E31) | TestEdgeTestFileKeepsATextThatContainsTheMarker | ES | red: compile |
| T39 | R21 (E25, E32) | TestRunEdgeTestsGivesTheSameResultsAndFilesOnEveryRun | ES | red: compile |
| T40 | §4.1 (E33) | TestRunEdgeTestsUsesTheConfiguredNumberOfSamples | ES | red: compile |
| T41 | R01 (E34) | TestRunEdgeTestsReadsTheSpecFromTheConfiguredPath | ES | red: compile |
| T42 | R19, R20 (E14) | checkEdgeSample: a consumer binding to a producer without a node or schema gives a clear infra message | TS | red: ERR_MODULE_NOT_FOUND |
| T45 | R20 (E37) | evalNodeWithMain: null output; ok without output; wrong node id; noise after result; over 8 MiB | TS | red: ERR_MODULE_NOT_FOUND |
| T46 | R18 (E40) | validateValue: date-time accepts offsets and fractions, rejects dates, bad months, leap seconds | TS | red: ERR_MODULE_NOT_FOUND |

Green-before: none.

## Edge-case decisions (step 2)
| edge case | decision |
|---|---|
| E01, E02, E04, E06, E07, E08, E09, E12, E13, E17, E21, E22 (finder numbering) | covered by spec rows (spec E01-E28, T08, T09, T10, T11, T12, T13, T14, T15, T20, T21) |
| E03 corrupt YAML / old version | new T24 (corrupt YAML). Version checking is not in GetSpec, so "old version" is out of scope here (S05 owns it) |
| E05 reversed pair | new T25 |
| E10 several optional fields | new T26: one warning per optional field, in path order |
| E11 binding shapes | folded into T01 (named table cases) |
| E12 non-object whole output | new T27 |
| E13 no properties / stray required | new T28 |
| E14 other producer missing | new T42 |
| E15 non-binding inputs | new T37 (Go: left out of JSON) and T19 (TS: buildInputs gives only bound inputs) |
| E16 trigger / unsupported producer | covered by T21 (`error_infra` status gives `[forge-infra]`) |
| E18 cancel at CheckVersion / write | new T30 |
| E19 RunTestFile Go error | new T31: that edge becomes `error_infra`, other edges run |
| E20 unusual NodeResult | new T32 |
| E23 harness with no testable edge | new T29 |
| E24 cancel mid write | new T30 (context error wins) |
| E25 layer notes | T14 pins `node <v>`, `tested 2 data edges` order; T10 pins `tested 0 data edges`; compat-failed edges are not counted |
| E26 empty version string | out of scope: version text is S42's runner contract |
| E27 hostile ids / collisions | out of scope: node ids are shape-checked by S05/S12 (lowercase id rule); T34 pins the path format only |
| E28 unicode | folded into T13 (emoji, RTL, astral, U+2028/9) |
| E29 UTF-16 vs code points | new T36: lengths count code points |
| E30 null vs [] | new T37 |
| E31 marker in text | new T38 |
| E32 identical bytes | new T39 |
| E33 SamplesPerEdge | new T40 (0 and negative give 3); a cap is out of scope (not in spec) |
| E34 SpecPath | new T41 |
| E35 project root with spaces | folded into T09 (runner gets the relative path) and T21 (temp project folder with spaces) |
| E36 stale or missing compile | out of scope: S34 and S54 own compile freshness; missing main.ts is T21 |
| E37 main.ts problems | new T45 plus T21 |
| E38 hang / per-file timeout | T21 covers the 60 s guard; per-file timeout is S42's |
| E39 unsatisfiable schemas | out of scope: spec lint (S12) rejects them; one-member enum and maxLength 0 are in T17 |
| E40 date-time forms | new T46; quote cut is T18 |
