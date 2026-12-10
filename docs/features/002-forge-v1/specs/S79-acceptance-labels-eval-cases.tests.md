# S79 test manifest

Go rows are red because their package's test build fails on the missing S79 names. Each package was also
type-checked against throwaway stubs in a scratch copy outside the worktree. Against those stubs, every
service, mapping, command and error row failed by assertion. The exceptions are marked "stub-green" below:
they guard behaviour that existing code already gives once the new names compile.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | startSpan keeps inputs and appendSpan leaves them out of the trace | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | red: module load (SyntaxError: './tracing.ts' does not provide an export named 'appendNodeInput') |
| T02 | R03 | appendSpan records inputs only in simulate mode | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | red: module load (same SyntaxError) |
| T03 | R04 | buildNodeInputRecord marks large and unserializable inputs | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | red: module load (same SyntaxError) |
| T04 | R05 | readNodeInputs reads records and refuses bad lines | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | red: module load (same SyntaxError) |
| T05 | R03 | a simulation writes node inputs to the judge-only folder | internal/assets/typescript/runtime/sim/node_inputs.test.ts | red: assertion (the simulation exits 0, but `.forge/judge/sim-inputs/<run>/<fire>/inputs.jsonl` does not exist) |
| T06 | R06 | TestFindNodeInputsReadsRecordsInFileOrder | internal/repositories/simulation_repository_test.go | red: compile (undefined: NewSimulationNodeInputReader, models.SimulationNodeInputsFolder, models.NodeInputStatusRecorded) |
| T07 | R07 | TestFindNodeInputsRejectsBadLines | internal/repositories/simulation_repository_test.go | red: compile (undefined: NewSimulationNodeInputReader) |
| T08 | R19, R24 | TestEvalRepositoryRoundTripsTheLabelBlock | internal/repositories/eval_repository_test.go | red: compile (undefined: models.EvalCaseLabel; EvalCase has no field Label). Stub-green: once the model field exists, the existing repository round-trips it (§4.3 "no signature change") |
| T09 | R17 | TestCanonicalJSONRedactsStringValuesAndKeepsNumbers | internal/services/label_eval_case_service_mapping_test.go | red: compile (undefined: canonicalJSON) |
| T10 | R18 | TestAcceptanceCaseIdentityIsStableAndSplitsOneInFour | internal/services/label_eval_case_service_mapping_test.go | red: compile (undefined: acceptanceCaseIdentity) |
| T11 | R14 | TestFindTargetLLMNodeWalksInBindingsUpstream | internal/services/label_eval_case_service_mapping_test.go | red: compile (undefined: findTargetLLMNode, models.LabelSkipNoLLMNode) |
| T12 | R16 | TestPickNodeInputSkipsMissingAmbiguousAndUnavailableInputs | internal/services/label_eval_case_service_mapping_test.go | red: compile (undefined: pickNodeInput, models.NodeInputRecord) |
| T13 | R19 | TestBuildLabelledCaseSetsCategorySourceExpectationAndLabel | internal/services/label_eval_case_service_mapping_test.go | red: compile (undefined: buildLabelledCase) |
| T14 | R08 | TestExtendEvalSetsWithoutLabelsDoesNothing | internal/services/label_eval_case_service_test.go | red: compile (undefined: NewLabelEvalCaseService, LabelEvalCaseService). Stub-green: doing nothing is the required behaviour |
| T15 | R09 | TestExtendEvalSetsWithCorruptLabelsReturnsLabelsCorrupt | internal/services/label_eval_case_service_test.go | red: compile (undefined: apperrors.ErrLoadingLabelEvalInputs) |
| T16 | R10 | TestExtendEvalSetsUsesOnlyTheNewestSessionOfEachRun | internal/services/label_eval_case_service_test.go | red: compile (undefined: NewLabelEvalCaseService) |
| T17 | R11 | TestExtendEvalSetsReturnsSpecErrorsUnchanged | internal/services/label_eval_case_service_test.go | red: compile (undefined: NewLabelEvalCaseService) |
| T18 | R12, R13 | TestExtendEvalSetsSkipsUnusableLabels | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelSkipNoOutput, models.LabelSkipInvalidLabel, models.LabelSkipInvalidRunID) |
| T19 | R14 | TestExtendEvalSetsSkipsLabelsWhoseNodeIsGoneOrHasNoLLMNode | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelSkipNodeNotInSpec) |
| T20 | R15 | TestExtendEvalSetsReturnsNodeInputReadErrors | internal/services/label_eval_case_service_test.go | red: compile (undefined: apperrors.ErrLoadingLabelEvalInputs) |
| T21 | R16 | TestExtendEvalSetsSkipsLabelsWithoutARecordedInput | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelSkipNoRecordedInput) |
| T22 | R17, R18, R19, R24 | TestExtendEvalSetsAddsARejectedOutputAsAVisibleCaseOfTheDraftNode | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelEvalCaseNodeChange) |
| T23 | R24 | TestExtendEvalSetsKeepsHeldOutCasesOutOfTheVisibleFile | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelEvalCaseNodeChange) |
| T24 | R23 | TestExtendEvalSetsTwiceWritesNothingTheSecondTime | internal/services/label_eval_case_service_test.go | red: compile (undefined: NewLabelEvalCaseService) |
| T25 | R23 | TestExtendEvalSetsUpdatesACaseInPlaceWhenANewerSessionChangesTheVerdict | internal/services/label_eval_case_service_test.go | red: compile (EvalCase has no field Label; undefined: models.EvalCaseLabel) |
| T26 | R20 | TestExtendEvalSetsKeepsTheNewestLabelForTheSameInput | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelSkipSuperseded) |
| T27 | R24 | TestExtendEvalSetsSkipsAnInputThatAnExistingCaseAlreadyHas | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelSkipDuplicateInput) |
| T28 | R21, R22 | TestExtendEvalSetsHandlesMissingInvalidAndCorruptEvalSets | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelSkipNoEvalSet) |
| T29 | R25 | TestExtendEvalSetsWithCancelledContextWritesNothing | internal/services/label_eval_case_service_test.go | red: compile (undefined: apperrors.ErrLabelEvalCasesCancelled) |
| T30 | R26 | TestExtendEvalSetsReturnsSavingErrorWhenTheEvalSetCannotBeWritten | internal/services/label_eval_case_service_test.go | red: compile (undefined: apperrors.ErrSavingLabelEvalCases) |
| T31 | R27 | TestExtendEvalSetsLogsCountsButNoText | internal/services/label_eval_case_service_test.go | red: compile (undefined: NewLabelEvalCaseService) |
| T32 | R28 | TestExtendEvalSetsReportsSkipsAndNodeChangesInOrder | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.LabelSkipNoOutput) |
| T33 | R22 | TestExtendEvalSetsReturnsLoadingErrorWhenTheEvalSetCannotBeRead | internal/services/label_eval_case_service_test.go | red: compile (undefined: apperrors.ErrLoadingLabelEvalInputs) |
| T33a | R03, R06 (D18) | TestBuilderProfileCannotReadRecordedNodeInputs | internal/services/label_eval_case_service_test.go | red: compile (undefined: models.SimulationNodeInputsFolder). Stub-green: S08's builder denylist already denies `.forge/judge/**`; the row guards the folder choice |
| T34 | R29 | TestEvalLabelsCommandPrintsCountsNodeLinesAndSkips | internal/cli/eval_labels_command_test.go | red: compile (undefined: newEvalCommand, models.LabelEvalCaseResult) |
| T35 | R30 | TestEvalLabelsCommandWithoutLabelsPrintsNothingToAdd | internal/cli/eval_labels_command_test.go | red: compile (undefined: newEvalLabelsCommand) |
| T36 | R31 | TestEvalLabelsCommandReturnsServiceErrorsWithTheirExitCode | internal/cli/eval_labels_command_test.go | red: compile (undefined: apperrors.ErrLabelEvalCasesCancelled, apperrors.ErrSavingLabelEvalCases) |
| T37 | R31 | TestEvalLabelsCommandRefusesArguments | internal/cli/eval_labels_command_test.go | red: compile (undefined: newEvalCommand) |
| T38 | R03, R22, R24, R29 | TestEvalLabelsAfterAcceptAddsTheRejectedOutputToTheEvalSet | tests/e2e/wave_12_e2e_test.go (owned by S85) | handed to wire-wave-12 (S85); not written here |
| T39 | R23 | TestEvalLabelsTwiceIsIdempotent | tests/e2e/wave_12_e2e_test.go (owned by S85) | handed to wire-wave-12 (S85); not written here |
| T40 | R11 (finder E03) | TestExtendEvalSetsReturnsMalformedAndUnreadableSpecErrorsUnchanged | internal/services/label_eval_case_service_test.go | red: compile (undefined: NewLabelEvalCaseService) |
| T41 | §4.7 (finder E06) | TestEvalCommandWithoutSubcommandPrintsHelp | internal/cli/eval_labels_command_test.go | red: compile (undefined: newEvalCommand). Stub-green: a Cobra parent without RunE prints help and exits 0 |
| T42 | §4.5 (finder E08) | TestBuildLabelledCaseCutsReasonAndOutputAtExactly500Runes | internal/services/label_eval_case_service_mapping_test.go | red: compile (undefined: buildLabelledCase) |
| T43 | §4.1 appendSpan order (finder E18, E19) | appendSpan throws run record and input write errors after writing the trace line | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | red: module load (same SyntaxError as T01) |
| T44 | §4.1 nodeInputsPathForTrace (finder E22, E23) | nodeInputsPathForTrace maps only the simulation trace shape | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | red: module load (same SyntaxError as T01) |
| T45 | R21 (finder E37) | TestEvalSetPathForNodeAcceptsAndRefusesPathForms | internal/services/label_eval_case_service_mapping_test.go | red: compile (undefined: evalSetPathForNode) |
| T46 | R22, R24 (finder E38) | TestExtendEvalSetsAddsToAnEmptyOrUnterminatedEvalSet | internal/services/label_eval_case_service_test.go | red: compile (undefined: NewLabelEvalCaseService) |
| T47 | §4.6 | TestLabelEvalCaseErrorsKeepTheirContract | internal/apperrors/acceptance_labels_eval_cases_errors_test.go | red: compile (undefined: ErrLoadingLabelEvalInputs, ErrSavingLabelEvalCases, ErrLabelEvalCasesCancelled) |

S27's `tracing.test.ts` does not compare a whole `OpenSpan` or `Span` with `deepEqual`, so §5 row 3 needs no change. It passes today: 29 of 29.

## Edge-case decisions (edge-case-finder E01–E45)

- E01 -> T14 (missing and empty labels file), T35. E02 -> T15. E11 -> T13. E16 -> T03. E25, E26, E27, E28 -> T18. E32 -> T12. E33 -> T26. E41 -> T30. E42 -> R22, T28 (no_eval_set skips the node, including its held-out cases). E43 -> T29. E44 -> T24 (T39 at e2e). E45 -> T31, T34.
- E03 -> new row T40 (ErrSpecMalformed and ErrLoadingSpec come back unchanged; source R11, §4.6).
- E04 -> out of scope. The spec defines no phase guard for ExtendEvalSets. A folder with no `.forge/` has no labels, so it takes the R08 path (exit 0). See decision D?? (phase).
- E05 -> T37, extended with `labels --json` (exit 2, no service call).
- E06 -> new row T41 (source §4.7: a parent command with sub-commands).
- E07 -> out of scope. §4.5 fixes the text literally, and a blank reason gives `User accepted this output: ` with a trailing space. S49 requires a reason for fail labels.
- E08 -> new row T42 (500 and 501 runes, emoji, output cut). Grapheme clusters (ZWJ and combining marks) are out of scope: §4.5 says runes.
- E09 -> out of scope. Labels arrive through `encoding/json`, which already turns invalid UTF-8 into U+FFFD, so canonical JSON stays valid.
- E10 -> covered by T09: a key that holds a secret is kept, as R17 says. The leak risk is noted for the RFC; see decision D?? (keys).
- E12 -> T09, extended: `2.50` keeps its literal text. Equal numbers written differently are different inputs (exact match, Q08).
- E13 -> T12, extended with null, a string and a recorded record with no inputs (all input_not_object).
- E14 -> out of scope. Input is limited to 64 KiB, and Go's decoder caps nesting at 10000, so recursion depth is bounded.
- E15 -> T03, extended with a multibyte input over the limit in bytes but under it in characters.
- E17 -> out of scope. R01 keeps the same reference by design, and the S34 nodes do not change their inputs.
- E18, E19 -> new row T43 (source §4.1 appendSpan order: errors are thrown after the trace line).
- E20 -> covered by T07 (partial last line -> unreadable) and T20 (returned unchanged, exit 1). This is the R07/R15 policy.
- E21 -> T07, extended with a missing schema_version and a started_at that is not a time. Checking hash shape is out of scope (no spec rule).
- E22, E23 -> new row T44 (a path with spaces, position only, relative paths with fewer parents return undefined).
- E24 -> out of scope for unit tests. Go and TypeScript agree on the location only through a real run: T38 (S85 e2e).
- E29 -> T11, extended with a literal binding and a self-binding. An `in` from the trigger has no spec node, so it is ignored (literal case).
- E30 -> T11, extended (an agent node is not an llm target, so the label is skipped as no_llm_node).
- E31 -> out of scope (Q06: no version filter).
- E34 -> T26, extended (a `+05:30` labeled_at is compared as an instant), and T24 (a `+05:30` label stays unchanged on the re-run).
- E35 -> not an issue: the service reads no clock.
- E36 -> out of scope. The spec has no rule for two nodes sharing one eval_set path. Noted for the RFC; see decision D?? (shared eval set).
- E37 -> new row T45 (`a..b.jsonl`, spaces, `../`, nested `..`, absolute, `.JSONL`, `.json`). `./x.jsonl` and backslashes are out of scope (no spec rule; the FileStore cleans paths).
- E38 -> new row T46 (an empty visible file, and one with no final newline).
- E39 -> T28, extended (held-out line 1 corrupt -> ErrEvalSetCorrupt).
- E40 -> out of scope. A 48-bit id collision is negligible, and one id in both files only happens by hand-editing, for which the spec has no rule.
- §4.6 error contract (no finder id) -> new row T47.

## Decisions (D?? to be numbered by the orchestrator)

- D?? (helper signatures): §4.4 leaves some helper signatures open, so the tests fix them as `canonicalJSON(raw json.RawMessage, secretScanner SecretScanner) ([]byte, error)`, `acceptanceCaseIdentity(nodeID string, canonicalInput []byte) (string, bool)`, `findTargetLLMNode(spec *models.WorkflowSpec, producerID string) (string, string)` (it also returns `node_not_in_spec`), `pickNodeInput(records []models.NodeInputRecord, targetID string) (json.RawMessage, string)`, `buildLabelledCase(label models.AcceptanceLabel, targetNodeID string, canonicalInput []byte, secretScanner SecretScanner) models.EvalCase` (it computes the id and held_out itself) and `evalSetPathForNode(node models.SpecNode) (string, error)`.
- D?? (log keys): the R27 info line uses the keys `simulation_runs`, `labels_read`, `labels_used`, `added`, `added_held_out`, `updated`, `unchanged`, `skipped`.
- D?? (exit 2 for arguments): plain `cobra.NoArgs` and Cobra's unknown-flag error give exit 1 in this repo, because they are not typed. R31 and §4.7 require exit 2, so `forge eval labels` needs an Args function and a flag error function that return `ErrInvalidInput`, as `claims recheck` and `deploy` do.
- D?? (phase): ExtendEvalSets has no phase guard (none in the spec). It works on any spec.yaml that loads.
- D?? (keys): R17 redacts string values only. A secret used as a JSON object key stays in the case (T09). Recorded for the RFC.
- D?? (shared eval set): two llm nodes with the same verify.eval_set path are not handled (no spec rule). Recorded for the RFC: S05/S40 lint could refuse a shared eval set path.
