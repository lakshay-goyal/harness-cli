# S40 test manifest · LLM node evals

Spec §7 rows T01–T30 plus new rows T31–T44 from the edge-case review (step 2). T29 is an e2e row handed to wire-wave-5,
so no test file here has it. Every Go row below is in package `services` or `repositories`. Both packages fail to compile
today because the spec's §4 names do not exist yet, so every row is **red: compile**. The `undefined:` names in each
row are the first missing names that row's test uses.

**Assertion red, checked separately:** a throwaway copy of the worktree in the session scratchpad got empty stubs of
every §4 name (models, errors, repository, assets, services). There `go vet` is clean and each of the 43 tests fails
when run alone:
- The service, generator and repository tests panic on the nil stub constructors.
- The check and asset tests fail on assertions.
- T30 and T43 run real node v24.22.0 and fail with `exit 2 … ./eval_runner.ts is not part of this project`.

No row is green before the change. The stubs were never in the worktree.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R17 | TestCheckOutputSchemaReportsTypeRequiredEnumAndLengthProblems | internal/services/eval_deterministic_checks_test.go | red: compile (undefined: CheckOutputSchema) |
| T02 | R17 | TestCheckCanaryTokenIgnoresCase | internal/services/eval_deterministic_checks_test.go | red: compile (undefined: CheckCanaryToken) |
| T03 | R17 | TestCheckLinksTrimsTrailingPunctuationAndFailsUnknownLinks | internal/services/eval_deterministic_checks_test.go | red: compile (undefined: FindLinks, CheckLinks) |
| T04 | R23 | TestDownstreamFieldsReadsOtherNodesBindings | internal/services/eval_deterministic_checks_test.go | red: compile (undefined: DownstreamFields, HasDownstreamFields) |
| T05 | R07 | TestFindEvalCasesReportsTheBadLine | internal/repositories/eval_repository_test.go | red: compile (undefined: NewEvalRepository, EvalDecodeError) |
| T06 | R08, R26 | TestSaveEvalCasesAndResultsRoundTrip | internal/repositories/eval_repository_test.go | red: compile (undefined: NewEvalRepository, models.EvalCase, models.EvalResults) |
| T07 | R14 | TestWriteCaseFileUsesTheJudgeFolderAndDeleteRemovesIt | internal/repositories/eval_repository_test.go | red: compile (undefined: NewEvalRepository) |
| T08 | R09 | TestGenerateEvalSetSendsOneVerifierRunWithDataBlock | internal/services/eval_set_generator_test.go | red: compile (undefined: NewEvalSetGenerator, EvalGenerationRequest, GoldenCaseCount) |
| T09 | R10, R12 | TestGenerateEvalSetKeepsValidUniqueCasesAndHoldsOutEveryFourth | internal/services/eval_set_generator_test.go | red: compile (undefined: NewEvalSetGenerator, models.EvalCategoryGolden) |
| T10 | R11 | TestGenerateEvalSetWithFailedCoreRunReturnsGoldenCasesUnavailable | internal/services/eval_set_generator_test.go | red: compile (undefined: apperrors.ErrGoldenCasesUnavailable, apperrors.ErrNoValidGoldenCases) |
| T11 | R13 | TestGenerateEvalSetBuildsTheSevenAdversarialCases | internal/services/eval_set_generator_test.go | red: compile (undefined: OversizedTextLength, models.EvalSourceAdversarial) |
| T12 | R01, R02, R03 | TestEvaluateNodeRejectsBadNodeIdentifierKAndKind | internal/services/llm_eval_service_test.go | red: compile (undefined: NewLLMEvalService, MaxEvalSamples, apperrors.ErrEvalNodeKindUnsupported, apperrors.ErrEvalNodeNotFound) |
| T13 | R04, R05 | TestEvaluateNodeWithMissingIntentOrBadEvalSetPathReturnsTypedErrors | internal/services/llm_eval_service_test.go | red: compile (undefined: apperrors.ErrEvalInputMissing, apperrors.ErrLoadingEvalInputs) |
| T14 | R06, R07 | TestEvaluateNodeUsesTheExistingEvalSetWithoutCallingTheCore | internal/services/llm_eval_service_test.go | red: compile (undefined: apperrors.ErrEvalSetCorrupt, models.EvalCase) |
| T15 | R08, R29 | TestEnsureEvalSetGeneratesAndSavesVisibleAndHeldOutCases | internal/services/llm_eval_service_test.go | red: compile (undefined: models.EvalSet, LLMEvalService) |
| T16 | R14 | TestEvaluateNodeRunsEachCaseKTimesWithTheContractArguments | internal/services/llm_eval_service_test.go | red: compile (undefined: DefaultSampleTimeout, NewLLMEvalService) |
| T17 | R15 | TestEvaluateNodeRetriesInfraFailuresOnceThenRecordsErrorInfra | internal/services/llm_eval_service_test.go | red: compile (undefined: MaxInfraAttempts, models.EvalSample) |
| T18 | R16, R18 | TestEvaluateNodeRecordsNodeErrorsAndDeterministicFailuresWithoutJudging | internal/services/llm_eval_service_test.go | red: compile (undefined: models.EvalCase, NewLLMEvalService) |
| T19 | R19, R20 | TestEvaluateNodeSendsRubricCriteriaAndVerdictSchemaToTheJudge | internal/services/llm_eval_service_test.go | red: compile (undefined: assets.LLMNodeRubricMarkdown, assets.EvalVerdictSchemaJSON, models.CriterionScaleBinary) |
| T20 | R21 | TestEvaluateNodeTreatsInvalidVerdictsAsInfraAfterOneRetry | internal/services/llm_eval_service_test.go | red: compile (undefined: models.CriterionVerdict, MaxInfraAttempts) |
| T21 | R22 | TestEvaluateNodeWithMissingRubricFileReturnsUnknown | internal/services/llm_eval_service_test.go | red: compile (undefined: NewLLMEvalService) |
| T22 | R23 | TestEvaluateNodeComputesRatesAndPassHatK | internal/services/llm_eval_service_test.go | red: compile (undefined: NewLLMEvalService, models.EvalCase) |
| T23 | R24, R25 | TestThresholdStatusesFailClosed | internal/services/llm_eval_service_test.go | red: compile (undefined: MaxReportedFailures, NewLLMEvalService) |
| T24 | R26 | TestEvaluateNodeSavesResultsWithoutHeldOutOutputs | internal/services/llm_eval_service_test.go | red: compile (undefined: models.CurrentEvalResultsSchemaVersion, apperrors.ErrSavingEvalResults) |
| T25 | R27 | TestEvaluateNodeTurnsMissingNodeRuntimeAndGenerationFailuresIntoNodeResults | internal/services/llm_eval_service_test.go | red: compile (undefined: apperrors.NewErrGoldenCasesUnavailable, apperrors.NewErrNoValidGoldenCases) |
| T26 | R28 | TestEvaluateNodeStopsWhenTheContextIsCancelled | internal/services/llm_eval_service_test.go | red: compile (undefined: apperrors.ErrEvalCancelled) |
| T27 | R30 | TestLLMEvalAssetsAreEmbeddedAndStrict | internal/services/llm_eval_service_test.go | red: compile (undefined: assets.LLMNodeRubricMarkdown, assets.EvalVerdictSchemaJSON, assets.EvalRunnerTemplate) |
| T28 | R31 | TestEvalRunnerTemplateExportsRunEvalCommandAndClassifiesInfraErrors | internal/services/llm_eval_service_test.go | red: compile (undefined: assets.EvalRunnerTemplate) |
| T29 | R14, R31 | TestVerifyLayerL1EvaluatesTheDraftNodeWithAFixtureLLM | tests/e2e/wave_05_e2e_test.go | handed to wire-wave-5 (feature specs write no e2e tests); not written here |
| T30 | R31 | TestEvalRunnerInACompiledProjectReportsOkNodeErrorAndInfra | internal/services/llm_eval_service_node_test.go | red: compile (package `services` does not build; this file itself uses only existing names). Against stubs it is red on an assertion: exit 2, `./eval_runner.ts is not part of this project` (node v24.22.0 is installed, so it does not skip) |
| T31 | R02 (E02) | TestEvaluateNodeChecksTheSpecKAgainstTheSampleLimit | internal/services/llm_eval_service_test.go | red: compile (undefined: DefaultEvalSamples, NewLLMEvalService) |
| T32 | R05 (E05, E28) | TestEvaluateNodeRejectsEscapingEvalSetAndRubricPaths | internal/services/llm_eval_service_test.go | red: compile (undefined: NewLLMEvalService) |
| T33 | R06, R23 (E10) | TestEvaluateNodeWithAnEmptyEvalSetReturnsUnknown | internal/services/llm_eval_service_test.go | red: compile (undefined: NewLLMEvalService) |
| T34 | R08, R13 (E11) | TestEvalCasesWithAVeryLongLineRoundTrip | internal/repositories/eval_repository_test.go | red: compile (undefined: NewEvalRepository, models.EvalCategoryOversized) |
| T35 | R14 (E17) | TestWriteCaseFileReplacesAStaleFile | internal/repositories/eval_repository_test.go | red: compile (undefined: NewEvalRepository) |
| T36 | R06, R07, R08 (E12) | TestEvaluateNodeWithCorruptOrOrphanHeldOutFile | internal/services/llm_eval_service_test.go | red: compile (undefined: models.EvalSet, apperrors.ErrEvalSetCorrupt) |
| T37 | R08 (E14, E15) | TestEnsureEvalSetSavesHeldOutFirstAndReportsSaveFailures | internal/services/llm_eval_service_test.go | red: compile (undefined: apperrors.ErrSavingEvalResults, models.EvalSet) |
| T38 | R28 (E16, E26) | TestEvaluateNodeReturnsCancelledWhenTheRunnerJudgeOrCoreSeesACancel | internal/services/llm_eval_service_test.go | red: compile (undefined: apperrors.ErrEvalCancelled, apperrors.NewErrGoldenCasesUnavailable) |
| T39 | R06, R07 (E10) | TestFindEvalCasesReadsCRLFBlankLinesAndRejectsAByteOrderMark | internal/repositories/eval_repository_test.go | red: compile (undefined: NewEvalRepository, EvalDecodeError) |
| T40 | R10 (E29) | TestGenerateEvalSetDropsCanonicalRepeatsAndInputsFailingTheProducerSchema | internal/services/eval_set_generator_test.go | red: compile (undefined: NewEvalSetGenerator) |
| T41 | R10, R13 (E30) | TestGenerateEvalSetForANodeWithoutInputs | internal/services/eval_set_generator_test.go | red: compile (undefined: NewEvalSetGenerator, EvalGenerationRequest) |
| T42 | R13 (E31) | TestGenerateEvalSetBuildsDeterministicAdversarialCases | internal/services/eval_set_generator_test.go | red: compile (undefined: NewEvalSetGenerator) |
| T43 | R31 (E39) | TestEvalRunnerReportsBadFixturesAndInputsAsInfraAndThrownStringsAsNodeErrors | internal/services/llm_eval_service_node_test.go | red: compile (package `services` does not build). Against stubs it is red on an assertion: exit 2, eval runner missing |
| T44 | R23, R24 (E32) | TestEvaluateNodeThresholdEdgeValuesFailClosed | internal/services/llm_eval_service_test.go | red: compile (undefined: NewLLMEvalService) |

Shared fakes and helpers:
- `internal/services/llm_eval_service_fakes_test.go` holds `llmEvalFakeNodeRunner`, `llmEvalFakeJudge`, `llmEvalFakeGenerator`, `llmEvalFaultyStore` and `llmEvalTestRig`.
- `evalGeneratorFakeCore` is in `eval_set_generator_test.go`.

Every new package-level name starts with `llmEval`, `evalChecks`, `evalGenerator`, `evalRepository` or `llmEvalNode`.

## How to run

```bash
go test ./internal/services/ ./internal/repositories/ -run 'Eval|LLMEval|CheckOutputSchema|CheckCanaryToken|CheckLinks|DownstreamFields|ThresholdStatuses|EnsureEvalSet|GenerateEvalSet|WriteCaseFile|FindEvalCases|SaveEvalCases'
```

T30 and T43 need node ≥ 22.18; they call `t.Skip("node ≥ 22.18 not available")` without it.

## Edge cases not in spec §6 (step 2 decisions)

| edge | decision | row |
|---|---|---|
| E01 very long or unicode id | Covered. Unicode is in T12's table. A long id that matches the regex is an unknown node, exit 3 (T12 "unknown node"). | T12 |
| E02 `verify.k` above 20 or negative | New row. `verify.k` > 20 gives `ErrInvalidInput{k}`. `verify.k` ≤ 0 counts as unset (5). An explicit k wins. | T31 |
| E03, E04 | Covered by spec rows. | T12 |
| E05 backslash, `./`, empty, `.JSONL` | New row. `\..\` and `.JSONL` are rejected. `./tests/…` is accepted. An empty `eval_set` is "not set" (YAML omitempty), so the default path is used (T14 "default path"). | T32, T14 |
| E06 spaces / relative settings | Covered for spaces: the rig's project folder is `/work/x posting`, and T16 asserts the exact arguments and absolute case path. Relative settings are out of scope: §4.5 says both are absolute and wire-wave-5 builds them. | T16 |
| E07 | Covered. | T13 |
| E08 claims file missing | Covered by a T19 subcase. A missing claims file means no claims (no claim criteria), not an error. | T19 |
| E09 wrong node_id, category, source, input array/null/text, blank id | Covered. Each has its own subtest in T14's corrupt table. | T14 |
| E10 empty file, blank lines, no final newline, CRLF, BOM | New rows. Zero cases gives status `unknown`, assertion `eval_set` (T33). The repository skips blank lines and keeps physical line numbers. It accepts CRLF and a missing final newline, and rejects a BOM as a decode error on line 1 (T39). | T33, T39 |
| E11 line over 64 KiB | New row: round trip of a ~230 KB line. | T34 |
| E12 corrupt held-out, orphan held-out | New row. A corrupt held-out file is `ErrEvalSetCorrupt` naming `judge/draft/held_out.jsonl`. An orphan held-out file is replaced when the set is generated. | T36 |
| E13 | Covered. | T14, T15 |
| E14 half-saved set | New row. The held-out file is saved first. If it fails, no visible file is written and the next call regenerates. | T37 |
| E15 eval-set save failure | New row: `ErrSavingEvalResults` keeps the cause, exit 1. | T37 |
| E16 cancel during core, judge, retry, or before the first sample | New row. Every case gives `ErrEvalCancelled`, with no retry, no results and no case file left. | T38 |
| E17 stale case file | New row: `WriteCaseFile` overwrites it. | T35 |
| E18 case id with path characters | Covered by T14 subtest "path in id". | T14 |
| E19 blank stdout, schema_version 2, node_error without error, unknown status, non-JSON | Covered. Each has its own subtest in T17's table. | T17 |
| E20 multibyte cut | Covered. T18 cuts 600 `é` to 500 code points and checks `utf8.ValidString`. | T18 |
| E21 null output | Covered by a T01 row ("null output", "array output"). | T01 |
| E22 canary in a key | Covered by a T02 row ("used as a key"). | T02 |
| E23 case, scheme, query, fragment, markdown links | Covered by T03 rows. | T03 |
| E24 | Covered (including a held-out case). | T18 |
| E25 duplicate id, invalid verdict, unparseable, empty criteria | Covered by T20 rows. | T20 |
| E26 judge not JSON, or cancelled during retry | Covered: T20 "not JSON" and T38 "inside a judge call". | T20, T38 |
| E27 duplicate covers, claim id equal to a fixed criterion | Covered by T19 subcases. | T19 |
| E28 rubric path escape, rubric read error, empty rubric | Path escape: T32. Read error: T13 "unreadable rubric". An empty rubric file is valid text, so nothing is appended (no new behaviour, no row). | T32, T13 |
| E29 key order or whitespace repeats, input failing the producer schema | New row. | T40 |
| E30 zero `in` keys | New row. | T41 |
| E31 nested strings, key order, `maxLength: 0` | New row. Nested strings are also proven by T11 (draft's `row.text`). | T42, T11 |
| E32 downstream_fit with no bindings, threshold outside 0..1 or NaN | New row. | T44 |
| E33 null field, nested binding | Covered by T04 subcases. | T04 |
| E34 | Covered. | T23 |
| E35 old but readable node | Out of scope for a new row. R27 reacts only to a `CheckVersion` error. An old node then fails its runs, which T17 already proves become `error_infra` after one retry. The node version policy is owned by S34/S07. | T17 |
| E36 visible row with `held_out: true` | Covered by T14 subtest. Such a row is `ErrEvalSetCorrupt`. | T14 |
| E37 clock in another zone | Covered by T24 subtest: `created_at` is saved in UTC. | T24 |
| E38 `<`, `>`, `&` | Covered by the T06 assertions. | T06 |
| E39 missing or corrupt fixture, `inputs` array, thrown string | New row. | T43 |
| E40 same-node concurrent runs | Out of scope. D13 runs samples one after another. S54 runs each node at most once per ladder with `RunBounded`. Two concurrent `EvaluateNode` calls on one node are not a supported call pattern (the Forge project lock serialises commands). Goroutines in a service test would need an ADR 0005 case. | — |

## Deviations from the §7 "proves" column

- **T30, publish:** in simulate mode, S27's effect gate answers an `external_write` from the ledger and never asks the connector registry (`internal/assets/typescript/project/src/forge/run_node.ts:94-112`). So the connector case uses the read action `next_post` (`callConnector` → `connectors.get`, run_node.ts:86-87), which is the node that really hits `connector_not_configured`.
- **T30, non-JSON fixture:** the S26 fixture client returns `json` as given (`internal/assets/typescript/runtime/llm_client.ts:244-258`), so a non-JSON answer is not a node error. The `node_error` case uses an empty fixture list instead, which throws `LlmOutputError` `fixture_exhausted`.
- **T30 and T43, `case_id`:** `case_id` is asserted as "" wherever the case file has none. Those are the infra cases whose order of checks the spec leaves open. Only valid case files are expected to echo their `case_id`.
