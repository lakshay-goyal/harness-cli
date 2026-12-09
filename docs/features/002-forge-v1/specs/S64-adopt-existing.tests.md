# S64 adopt-existing: test manifest

All rows are red for one reason: the production code does not exist yet. The `internal/services` test package fails to
compile (`undefined: AdoptDependencies`, `AdoptRequest`, `AdoptService`, `AdoptKind*`, `AdoptNodeID`, `AdoptSpecID`,
`ImportN8nWorkflow`, `ParseN8nNodeTypeCatalog`, `ScriptLanguage`, `ValidateAdoptRequest`, `NewAdoptService`,
`adoptScriptProposalSchemaJSON`, `maxAdopt*`, `models.Adopt*`, `apperrors.ErrAdopt*`, `ErrSavingAdoption`,
`ErrLoadingAdoptSource`). The `internal/cli` test package fails to compile (`undefined: models.AdoptOutcome`,
`services.AdoptRequest`, `services.AdoptKindN8n`, `newAdoptCommand`). Status below: "red: compile" means that error.
Before handing over, the tests were also type-checked against a throw-away stub copy outside the repo (no stub is in the repo).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02 | TestValidateAdoptRequestRejectsBadShapes | internal/services/adopt_service_guards_test.go | red: compile (undefined: AdoptRequest, ValidateAdoptRequest) |
| T02 | R24 | TestNewAdoptServiceWithNilDependencyReturnsMisconfigured | internal/services/adopt_service_test.go | red: compile (undefined: AdoptDependencies, NewAdoptService) |
| T03 | R07 | TestAdoptNodeIDMakesUniqueSnakeIDs | internal/services/n8n_importer_test.go | red: compile (undefined: AdoptNodeID) |
| T04 | R06 | TestImportN8nWorkflowRejectsInvalidExports | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T05 | R07, R10, R13 | TestImportN8nWorkflowMapsLeadReplyFixture | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T06 | R07, R10 | TestImportN8nWorkflowMapsEachNodeTypeByTable, TestImportN8nWorkflowMapsTriggerTypes, TestImportN8nWorkflowMapsXPostingFixture | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T07 | R08 | TestImportN8nWorkflowChoosesOneTrigger, TestImportN8nWorkflowAddsManualTriggerWhenThereIsNone | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T08 | R09 | TestImportN8nWorkflowConvertsScheduleRules | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T09 | R11 | TestImportN8nWorkflowMapsConnections | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T10 | R12 | TestImportN8nWorkflowMapsRetryOnFail | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T11 | R13 | TestImportN8nWorkflowRedactsPromptsAndAttachesModel | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T11a | R26 | TestImportN8nWorkflowNeverCopiesExpressions | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T12 | R14 | TestInferSpecFromScriptSendsRedactedSourceInDataBlock, TestInferSpecFromScriptEscapesTheClosingTag, TestScriptLanguageNamesTheLanguage | internal/services/script_inference_test.go | red: compile (undefined: adoptScriptProposalSchemaJSON, ScriptLanguage, adoptService) |
| T13 | R15 | TestInferSpecFromScriptRepairsOnceThenFails | internal/services/script_inference_test.go | red: compile (undefined: AdoptDependencies, maxAdoptProblemsShown) |
| T14 | R16 | TestInferSpecFromScriptForcesIDAndExternalWrites | internal/services/script_inference_test.go | red: compile (undefined: adoptService) |
| T15 | R03, R04, R05 | TestAdoptGuardsRefuseUnsafeStarts, TestAdoptAcceptsKindOverrideAndUpperCaseExtensions | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest, maxAdoptN8nBytes) |
| T16 | R17, R18 | TestAdoptRefusesInvalidSpecOrIntent | internal/services/adopt_service_test.go | red: compile (undefined: apperrors.ErrAdoptedSpecInvalid) |
| T17 | R01, R18, R20 | TestAdoptSavesFilesMarksAssumptionsAndRunsL0 | internal/services/adopt_service_test.go | red: compile (undefined: models.AdoptOutcome) |
| T18 | R19 | TestAdoptSaveFailureDeletesWrittenFiles | internal/services/adopt_service_test.go | red: compile (undefined: apperrors.ErrSavingAdoption) |
| T19 | R21 | TestAdoptReturnsL0ErrorAndKeepsFiles | internal/services/adopt_service_test.go | red: compile (undefined: AdoptService) |
| T20 | R23 | TestAdoptCancelledBeforeSaveWritesNothing | internal/services/adopt_service_test.go | red: compile (undefined: apperrors.ErrAdoptCancelled) |
| T21 | R25 | TestAdoptLogsWithoutSourceText, TestAdoptLogsNothingSecretForN8nFiles | internal/services/adopt_service_test.go | red: compile (undefined: AdoptService) |
| T22 | R02 | TestAdoptCommandRejectsBadArguments, TestAdoptCommandPassesFlagsToTheService, TestAdoptCommandDefaultsToAutoKind | internal/cli/adopt_command_test.go | red: compile (undefined: models.AdoptOutcome, services.AdoptRequest, newAdoptCommand) |
| T23 | R01, R22 | TestAdoptCommandPrintsSummaryAndJSON | internal/cli/adopt_command_test.go | red: compile (undefined: newAdoptCommand) |
| T24 | R21, R22 | TestAdoptCommandPrintsOutcomeBeforeL0Error, TestAdoptCommandPrintsNothingWhenThereIsNoOutcome | internal/cli/adopt_command_test.go | red: compile (undefined: newAdoptCommand, apperrors.NewErrAdoptWouldOverwrite) |
| T25 | R01, R21 | TestAdoptN8nWorkflowOnRealBinary | tests/e2e/wave_08_e2e_test.go | not written here: handed to wire-wave-8 (spec §7, §8). Fixture `lead_reply.n8n.json` is ready in `internal/services/testdata/adopt/` |
| T26 | R02, E02 (new) | TestValidateAdoptRequestRejectsBadShapes (cases "backslash ...") | internal/services/adopt_service_guards_test.go | red: compile (undefined: ValidateAdoptRequest) |
| T27 | R05, E07 (new) | TestAdoptAcceptsKindOverrideAndUpperCaseExtensions (cases `.JSON`, `.PY`) | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T28 | R02, E04, E05 (new) | TestAdoptSpecIDMakesValidIDs | internal/services/n8n_importer_test.go | red: compile (undefined: AdoptSpecID) |
| T29 | R06, E03, E08, E09 (new) | TestAdoptRefusesFilesThatAreNotN8nExports | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T30 | R04, E11 (new) | TestAdoptReadFailureReturnsLoadingError | internal/services/adopt_service_test.go | red: compile (undefined: apperrors.ErrLoadingAdoptSource) |
| T31 | R04, E10 (new) | TestAdoptAcceptsSourcesOfExactlyTheLimit | internal/services/adopt_service_test.go | red: compile (undefined: maxAdoptN8nBytes, maxAdoptScriptBytes) |
| T32 | R03, E13 (new) | TestAdoptPassesStateLoadErrorsThrough | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T33 | R19, E15 (new) | TestAdoptCanBeRetriedAfterAFailedSave | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T34 | R19, E17 (new) | TestAdoptSaveFailureWithFailingCleanupStillReturnsSavingError | internal/services/adopt_service_test.go | red: compile (undefined: apperrors.ErrSavingAdoption) |
| T35 | R20, E18 (new) | TestAdoptAuditFailureKeepsFilesAndSkipsL0 | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T37 | R06, E22 (new) | TestImportN8nWorkflowSurvivesBrokenNodeEntries | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T38 | R07, E23 (new) | TestAdoptNodeIDKeepsCollidingLongNamesUniqueAndShort | internal/services/n8n_importer_test.go | red: compile (undefined: AdoptNodeID) |
| T39 | R08, E24 (new) | TestImportN8nWorkflowKeepsIDsUniqueWhenAddingManualTrigger | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T40 | R06, E25 (new) | TestImportN8nWorkflowAcceptsExactly200Nodes | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T41 | R11, E26 (new) | TestImportN8nWorkflowToleratesOddConnections | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T42 | R12, E28 (new) | TestImportN8nWorkflowChecksMaxTries | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T43 | R09, E29 (new) | TestImportN8nWorkflowSurvivesOddScheduleValues | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T44 | §4.3 row 10, E30 (new) | TestImportN8nWorkflowChecksWaitAmounts | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T45 | §4.3 row 5, §8.2, E31 (new) | TestImportN8nWorkflowKeepsOnlyTheHostInDataEgress | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T46 | §8.2, E32 (new) | TestImportN8nWorkflowRedactsSecretsInNodeNames | internal/services/n8n_importer_test.go | red: compile (undefined: ImportN8nWorkflow) |
| T47 | R16, D05, E34 (new) | TestInferSpecFromScriptRedactsSecretsInTheProposal | internal/services/script_inference_test.go | red: compile (undefined: adoptService) |
| T48 | R16, E35 (new) | TestInferSpecFromScriptRejectsPromptPathsOutsidePromptsFolder | internal/services/script_inference_test.go | red: compile (undefined: adoptService) |
| T49 | R15, E36 (new) | TestInferSpecFromScriptRejectsBadPromptEntries | internal/services/script_inference_test.go | red: compile (undefined: adoptService) |
| T50 | §4.5, R18, E39 (new) | TestAdoptSavesAnIntentForAnAwkwardWorkflowName | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T51 | §4.5, E40 (new) | TestAdoptChoosesOwnerTimezoneFromTheFile | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T52 | R02, §4.1 (new) | TestAdoptUsesTheNameFlagAsSpecID | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T53 | R01, R14, R16, R18 (new) | TestAdoptSavesAScriptThroughTheArchitect | internal/services/adopt_service_test.go | red: compile (undefined: AdoptRequest) |
| T54 | R22, E42 (new) | TestAdoptCommandJSONPrintsEmptyListsAsArrays | internal/cli/adopt_command_test.go | red: compile (undefined: models.AdoptOutcome, newAdoptCommand) |

No row is green before the change. T36 is not used (E36 maps to T18 and T49).

## Decisions on the edge cases of step 1

| edge case | decision |
|---|---|
| E01 | covered: T01 (NUL, blank, absolute, `..`) |
| E02 | new row T26: a backslash is treated as a path separator, so `..\x.json` is a `path` error. A symlink inside the project is out of scope for tests: the guard cannot see it without real files, and the FileStore interface is the seam (reviewer: check `LocalFileStore` rejects symlinks that leave the root) |
| E03 | new row T29: an empty file is `ErrAdoptSourceInvalid` (R06 "not one JSON object"). A directory read is covered by T30 (any read error is exit 1) |
| E04 | new row T28: `AdoptSpecID` for spaces, unicode, blank; and E41/T50 for the id of a normal file |
| E05 | new row T28 (60 character cut, digit start, emoji only gives `adopted-workflow`); T50 checks the id end to end |
| E06 | covered: T01, T22 |
| E07 | new row T27 (upper case extensions) and T15 (no extension, `.txt`, `.yaml`) |
| E08 | new row T29 (`--kind n8n` on a `.py` is `ErrAdoptSourceInvalid`). `--kind script` on a `.json` file just sends the JSON text to the model: no extra test, nothing to guard |
| E09 | new row T29 (a BOM gives `ErrAdoptSourceInvalid`). Invalid UTF-8 in a script: out of scope, the text goes to the redactor and the model unchanged (open item for review) |
| E10 | new row T31 (exact limit accepted) |
| E11 | new row T30 (exit 1 `ErrLoadingAdoptSource`, nothing written). A file removed between guard and read is the same read error |
| E12 | covered: T15 |
| E13 | new row T32 (S03's load error passes through unchanged) |
| E14 | covered by T15 "intake already passed" and by T25 in wire-wave-8 |
| E15 | new row T33 (retry works after a cleaned-up failed save) |
| E16 | out of scope: the spec says nothing about a re-check at save time, and `WriteFile` is atomic. Recorded as an open item for review |
| E17 | new row T34 (cleanup failure still returns `ErrSavingAdoption`, exit 1, naming the failed path). The wording "nothing was kept" being false is an open item for review |
| E18 | new row T35. Decision (safe default): the audit error is returned unchanged, the saved files are kept, L0 does not run |
| E19 | covered: T19 (an L0 error such as a cancel is returned unchanged and the files stay) |
| E20 | covered inside T20: a deadline during inference maps to `ErrAdoptCancelled` (exit 10) |
| E21 | out of scope: duplicate names resolve to the first node; the spec gives no rule. Ids stay unique through T03 and T38 |
| E22 | new row T37 (no panic; a defined result: either `ErrAdoptSourceInvalid` or ids for every node) |
| E23 | new row T38 (ids stay at most 64 characters after the `_2` suffix, so S05's id rule holds) |
| E24 | new row T39 |
| E25 | new row T40 (the 200 limit counts the file's nodes, so 200 plus the added trigger works) |
| E26 | new row T41 (null and empty output lists). Cycles and self-loops are out of scope: S05 and the L0 rules own them |
| E27 | out of scope: the first linked model wins; no spec rule. Open item for review |
| E28 | new row T42 (only a positive whole number is used; else 3) |
| E29 | new row T43 |
| E30 | new row T44 |
| E31 | new row T45 |
| E32 | new row T46 for node names; T21 for logs. Parameters other than prompt text that reach findings are the host or the node name only |
| E33 | covered: T11a |
| E34 | new row T47 |
| E35 | new row T48 |
| E36 | new row T49 (prompt for a non-llm node, duplicate prompt). A prompt of exactly 20000 characters is out of scope: it is the schema's own limit |
| E37 | covered: T13 |
| E38 | covered: T12 |
| E39 | new row T50 |
| E40 | new row T51 |
| E41 | covered: T17 (the prompt goes to the project store, intent and spec to the Forge store, and `WrittenFiles` are relative) |
| E42 | new row T54 |
| E43 | covered: T02 |
| E44 | handled by naming: every new package-level test name has the `adopt` prefix (`adoptFakePhaseService`, `adoptFakeVerifyService`, `adoptFakeProfileService`, `adoptFakeSecretScanner`, `adoptFakeCoreAdapter`, ...). The exported names the spec itself defines are unchanged |

## Notes for the execute stage

- The spec's `fakePhaseService` etc. are named `adoptFake...` (E44). The script core is `adoptFakeCoreAdapter`, a recording fake, instead of `adapters.NewScriptedCoreAdapter`: the tests need to read each request. The fixtures `script_proposal*.json` are used as its answers.
- Tests assume the Go names of the error fields are the ones in spec §4.7 (`Path`, `Size`, `Limit`, `Extension`, `Reason`, `Problems`, `Err`, `Dependency`), and `NewErrAdoptWouldOverwrite(path)`.
- `AdoptDependencies` field names are the dependency names `ErrAdoptMisconfigured.Dependency` must carry (T02).
- Where the spec leaves a point open, a test pins the safest simple choice: T26, T35, T37, T38, T42, T43, T44, T46, T48, T49. Each is a new row so the execute stage can see it.
