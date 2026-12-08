# S04 · Intent contract: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S04-intent-contract` (base `feature/002-forge-v1`).
Rows T01–T30 come from spec §7. Rows T31–T40 are new and come from the edge-case-finder list (step 2, below).
"red: compile" means the package does not build, so every test in it fails. The missing names are in brackets.

Every owned package first fails through `internal/testutil/intent_fakes.go`
(`undefined: models.IntentContract`, `models.IntentTrigger`, `models.NamedSource` …). Once the models exist, each
package fails on its own missing names. These were checked by type-checking a throwaway copy of the repo in the
session scratchpad with stubs of the §4 signatures. That copy is deleted, and no stub reached the worktree.
- `internal/repositories`: `NewIntentRepository`, `IntentDecodeError`
- `internal/services`: `IntentService`, `NewIntentService`, `apperrors.ErrIntent*`, `assets.IntentSchemaJSON`
- `internal/mappers`: `ToIntentDTO`, `ToValidationProblemDTOs`, `models.IntentDescription`
- `internal/cli`: `services.IntentService`, `newIntentCommand`, `dtos.IntentDTO`

Against those stubs, every test file compiled and passed `go vet`.

Collateral: until `internal/models/intent_contract.go` exists, every package whose tests import `testutil` fails to
build. That covers the existing tests in `storage`, `repositories`, `services`, `mappers` and `cli`. This is expected
in the red stage, and it clears as soon as feature-execute adds the models. `apperrors`, `config`, `requests` and
`validators` stay green.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestFindIntentReadsThePRDJobSearchExample | `internal/repositories/intent_repository_test.go` | red: compile (testutil models; undefined: NewIntentRepository) |
| T02 | R02 | TestSaveIntentThenFindIntentReturnsTheSameContract | `internal/repositories/intent_repository_test.go` | red: compile (undefined: NewIntentRepository, models.IntentSignature …) |
| T03 | R05 | TestFindIntentRejectsMalformedFiles | `internal/repositories/intent_repository_test.go` | red: compile (undefined: IntentDecodeError, NewIntentRepository) |
| T04 | R06 | TestSaveIntentReturnsTheStorageErrorAndKeepsTheOldFile | `internal/repositories/intent_repository_test.go` | red: compile (undefined: NewIntentRepository) |
| T05 | R19 | TestIntentHashIsTheSameForEquivalentFiles | `internal/services/intent_service_hash_test.go` | red: compile (undefined: IntentService, NewIntentService, repositories.NewIntentRepository) |
| T06 | R19 | TestIntentHashChangesWhenAnyFieldChanges | `internal/services/intent_service_hash_test.go` | red: compile (undefined: IntentService) |
| T07 | R20 | TestIntentHashReturnsUnhashableForNaNSettings | `internal/services/intent_service_hash_test.go` | red: compile (undefined: apperrors.ErrIntentUnhashable, IntentService) |
| T08 | R07 | TestValidateIntentAcceptsTheJobSearchExample | `internal/services/intent_service_test.go` | red: compile (undefined: IntentService) |
| T09 | R09, R10 | TestCheckIntentReportsHeaderAndTriggerProblems | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService, models.ValidationProblem) |
| T10 | R11 | TestCheckIntentReportsNamedSourceProblems | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService) |
| T11 | R12 | TestCheckIntentReportsAutonomyAndCanaryProblems | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService, models.AutonomyApproveFirstRuns) |
| T12 | R13 | TestCheckIntentRefusesL3ForIrreversibleFinancialActions | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService, models.IrreversibleActionsSlot) |
| T13 | R14 | TestCheckIntentReportsBlankConstraintsAndActions | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService) |
| T14 | R15 | TestCheckIntentReportsUntestableSuccessCriteria | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService) |
| T15 | R16 | TestCheckIntentReportsBudgetAndFailurePolicyProblems | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService) |
| T16 | R17 | TestCheckIntentReportsBadAssumptionSlots | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService) |
| T17 | R18, R20 | TestCheckIntentReportsSignatureProblems | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService, models.IntentSignature) |
| T18 | R07, R08 | TestValidateIntentReturnsEveryProblemInOrderWithInvalidError | `internal/services/intent_service_test.go` | red: compile (undefined: apperrors.ErrIntentInvalid, IntentService) |
| T19 | R03 | TestIntentServiceReturnsNotFoundWhenThereIsNoIntent | `internal/services/intent_service_test.go` | red: compile (undefined: apperrors.ErrIntentNotFound, IntentService) |
| T20 | R04 | TestIntentServiceReturnsLoadingErrorWhenStorageFails | `internal/services/intent_service_test.go` | red: compile (undefined: apperrors.ErrLoadingIntent, NewIntentService; testutil.UnreadableIntentFileStore in a non-building package) |
| T21 | R05 | TestIntentServiceReturnsMalformedForBadYAML | `internal/services/intent_service_test.go` | red: compile (undefined: apperrors.ErrIntentMalformed, repositories.IntentDecodeError) |
| T22 | R20 | TestDescribeIntentReturnsHashAndSignatureMatch | `internal/services/intent_service_test.go` | red: compile (undefined: IntentService, apperrors.ErrIntentUnhashable) |
| T23 | R21 | TestIntentSchemaMatchesTheModel | `internal/services/intent_service_schema_test.go` | red: compile (undefined: assets.IntentSchemaJSON) |
| T24 | R26 | TestToIntentDTOReplacesControlCharacters | `internal/mappers/intent_mapper_test.go` | red: compile (undefined: ToIntentDTO, ToValidationProblemDTOs, models.IntentDescription) |
| T25 | R22 | TestIntentShowPrintsTheContract | `internal/cli/intent_command_test.go` | red: compile (undefined: newIntentCommand, services.IntentService) |
| T26 | R23 | TestIntentShowJSONPrintsOnlyTheDTO | `internal/cli/intent_command_test.go` | red: compile (undefined: dtos.IntentDTO, newIntentCommand) |
| T27 | R24 | TestIntentValidatePrintsOKOrProblems | `internal/cli/intent_command_test.go` | red: compile (undefined: newIntentCommand) |
| T28 | R25, R03, R05 | TestIntentCommandsExitCodesOnErrors | `internal/cli/intent_command_test.go` | red: compile (undefined: newIntentCommand) |
| T29 | R22, R24 | TestUserCanShowAndValidateAHandWrittenIntent | `tests/e2e/wave_01_e2e_test.go` (S11) | not written here: e2e handed to wire-wave-1 (S11), as `.claude/rules/testing.md` requires |
| T30 | R03, R08 | TestIntentValidateExitCodesWithTheRealBinary | `tests/e2e/wave_01_e2e_test.go` (S11) | not written here: e2e handed to wire-wave-1 (S11) |
| T31 | R01 (finder E06) | TestFindIntentReadsWindowsLineEndingsAndAByteOrderMark | `internal/repositories/intent_repository_test.go` | red: compile (undefined: NewIntentRepository) |
| T32 | R01 (E09, E10, finder E12) | TestFindIntentSplitsTheJudgeShorthand | `internal/repositories/intent_repository_test.go` | red: compile (undefined: NewIntentRepository) |
| T33 | R02 (finder E36) | TestSaveIntentWritesTheSameBytesEveryTime | `internal/repositories/intent_repository_test.go` | red: compile (undefined: NewIntentRepository) |
| T34 | R02, R19 (finder E10, E32) | TestIntentHashSurvivesSaveAndLoadOfUnusualSettings | `internal/services/intent_service_hash_test.go` | red: compile (undefined: IntentService, repositories.NewIntentRepository) |
| T35 | R16, R20 (finder E11) | TestCheckIntentReportsANonFiniteBudgetAsBudgetAndHashProblems | `internal/services/intent_service_rules_test.go` | red: compile (undefined: IntentService) |
| T36 | R22, R23 (finder E31) | TestToIntentDTOPrintsSignedAtInUTC | `internal/mappers/intent_mapper_test.go` | red: compile (undefined: ToIntentDTO, models.IntentSignature) |
| T37 | §4.6 `forge intent` (finder E40) | TestIntentWithoutSubcommandPrintsHelp | `internal/cli/intent_command_test.go` | red: compile (undefined: newIntentCommand) |
| T38 | R23, R24 (finder E39, E41) | TestIntentCommandsRejectUnknownFlags | `internal/cli/intent_command_test.go` | red: compile (undefined: newIntentCommand) |
| T39 | R26 (finder E42) | TestIntentValidateReplacesControlCharactersInProblemLines | `internal/cli/intent_command_test.go` | red: compile (undefined: newIntentCommand, models.IrreversibleAction) |
| T40 | R22 (E31, finder E44) | TestIntentShowPrintsTheLocationAsGiven | `internal/cli/intent_command_test.go` | red: compile (undefined: newIntentCommand) |

No row is green before production code.

Shared helper (spec §4.6, row 13 of §5): `internal/testutil/intent_fakes.go` holds `JobSearchIntentYAML` (the §4.2 read
form, byte for byte), `NewJobSearchIntent()` and `UnreadableIntentFileStore`. It is written in this stage because
`internal/testutil/**` is a test path. The production-only guard of feature-execute would refuse it.

## Edge cases from edge-case-finder (step 2)

| finder id | decision | where |
|---|---|---|
| E01 missing file | covered | T19, T28 |
| E02 empty or comment-only file | covered; the wording is pinned loosely | T03: `IntentDecodeError`, `errors.Is(err, ErrEmptyYAMLDocument)`, and the reason contains "empty" (see decision 1) |
| E03 second document or trailing `---` | covered; extra case added | T03: "a second document" and "a trailing document marker", `errors.Is(err, ErrMultipleYAMLDocuments)`, and the reason contains "document" |
| E04 unknown or duplicate key wording | covered | T03: substrings `field autonmy not found` + `line 11` and `already defined at line 2` (probed on yaml.v3 v3.0.1) |
| E05 bare scalar, binary, tab | covered; cases added | T03: "a bare scalar instead of a mapping", "binary bytes", "tab indentation" (`line 3`) |
| E06 corrupt UTF-8, BOM, CRLF | new row + covered | T31 (CRLF and BOM load the fixture). T03 "invalid UTF-8" |
| E07 alias bomb, very large file | covered + out of scope | T03 "alias bomb in settings" (exit 2 through the service mapping). A size limit is out of scope: the spec sets none, and the codec's alias limit bounds expansion |
| E08 two keys, null, list, number, boolean, not-a-mapping entry, `inputs: []` | covered; cases added | T03 has every failure shape. T10 "no inputs and no outputs pass" |
| E09 `- resume: ""` | covered; case added | T10 "input with an empty text value" gives V10 |
| E10 non-text keys, timestamps, big numbers | new row + covered | T07 "mapping with a non-text key" gives `ErrIntentUnhashable`. T34: a timestamp, a float, a huge number and nested settings keep the hash across save and load |
| E11 `.nan`/`.inf` budget gives V26 and V32 | new row | T35: exactly two problems, V26 then V32 |
| E12 nested parentheses, `judge()` | new row | T32 (outer parentheses only; `judge()` loads with a blank rubric). V23 for the blank rubric is in T14 and T18 |
| E13 shorthand vs explicit rubric | covered | T03 (different rubrics), T32 (same rubric loads), T14 (V24) |
| E14 schema version 0, 2, negative | covered; case added | T09 |
| E15 timezone `UTC`, `Local`, `""`, template, blank, padded | covered; cases added | T09 ("blank time zone", "padded time zone"). On a host without zoneinfo, Go falls back to `$GOROOT/lib/time/zoneinfo.zip`. Embedding tzdata is Q05 (out of scope) |
| E16 cron whitespace, blank `every` | covered; cases added | T09: blank `every` counts as no `every` (V05). Fields are counted with whitespace splitting, so extra spaces pass (decision 3) |
| E17 unknown trigger type plus `every` | covered; case added | T09 "unknown trigger type with every reports only the type" (decision 4) |
| E18 unicode, digit-first, empty names; cross-list duplicate | covered; cases added | T10. The same name in inputs and outputs passes (V09 is per list) |
| E19 empty autonomy | covered; case added | T11 |
| E20 L2 with negative canary runs | covered; case added | T11: V12 then V13 |
| E21 L3, financial, no answer | covered; case added | T12: V14 then V15 |
| E22 assumed default is not an answer | covered | T12 |
| E23 several financial actions under L3 | covered; case added | T12: one V14 per financial action, in list order (decision 5) |
| E24 `SC01`, `SC0`, `sc3`, duplicate | covered; case added | T14 ("leading zero", "SC10 passes") |
| E25 rubric `..` forms, backslash, `a..b.md`, `C:\x` | covered + out of scope | T14: `../x`, `a/../../x`, `..\x` and `a..b.md` are all V25 (decision 6). `C:\x` is out of scope: `filepath.IsAbs` depends on the host OS, and Forge v1 targets macOS and Linux |
| E26 unicode or long criterion text | covered | T24 (unicode unchanged), T05 (unicode hash stable). Length limits belong to S29 (spec §8) |
| E27 event case, dash, space, duplicates | covered + out of scope | T15 has the bad-name cases. Duplicate events are out of scope: no §4.4 row forbids them, so no test pins either way |
| E28 slots | covered | T16 |
| E29 signature forms | covered | T17 (upper-case, 63 characters, empty, wrong-but-well-formed, correct) |
| E30 hand edit after signing | covered | T17, T22, T25 |
| E31 `signed_at` in `+05:30` | new row | T36 (`2026-11-28T03:30:00Z`). The hash ignores the signature (T05) |
| E32 `5` vs `5.0` | covered; case added | T05 "5 and 5.0 in settings" gives the same hash. A yaml.v3 probe shows `5.0` decodes to float64 5 and JSON prints both as `5`. T34 checks the same after a round trip |
| E33 missing vs empty list | covered; case added | T05 "a missing list and an empty list" |
| E34 failed write keeps old file | covered | T04 |
| E35 both value and settings writes nothing | covered | T04 (decision 7) |
| E36 identical bytes on re-save | new row | T33 |
| E37 `FileExists` or `ReadFile` fails | covered; case added | T20 "checking for the file fails" (a tiny fake in the test file) and "reading the file fails", plus an `level=ERROR` log check |
| E38 commands are read-only | covered | T27 (validate twice, same output, file unchanged, one file in the store) |
| E39 unknown flags, `--json=maybe` | new row | T38: the exit code is non-zero and stdout is empty. The exact code is not pinned, because Cobra's flag errors are plain errors and their mapping belongs to the root command/wiring (S11) |
| E40 bare `forge intent`; unknown subcommand | new row + out of scope | T37 (help, exit 0). An unknown subcommand under a non-root parent is decided by Cobra and the root command (S11). Not pinned here |
| E41 `validate --json` | new row | T38 |
| E42 control characters in `validate` problem lines | new row + covered | T39 (command level). T24 "validation problems" (mapper level) |
| E43 `--json` nil lists, empty stderr | covered | T24, T26 |
| E44 `FORGE_DIR` relative or absolute, spaces | new row + out of scope | T40 (the location is printed as given, spaces included). Relative vs absolute resolution belongs to `config` (S02) and the e2e tests (S11) |
| E45 hash does not depend on the clock | covered | T05 (a signature with any time does not change the hash). S04 reads no clock |

## Decisions taken in this stage

- D?? · 2026-12-09 · Codec sentinel errors stay in the `IntentDecodeError` chain. Tests check `errors.Is(err, repositories.ErrEmptyYAMLDocument)` / `ErrMultipleYAMLDocuments` and a loose substring ("empty", "document"), not the exact §6 E02/E05 wording. Both the codec's text and the spec's text therefore pass, and spec D02 ("wraps every codec error") holds · source: spec D02, §6 E02/E05; internal/repositories/yaml_codec.go:12,15 · by: feature-tdd
- D?? · 2026-12-09 · Problems in a list come entry by entry, in list order. Within one entry they follow the §4.4 V-row order. Inputs come before outputs (for example E18 gives V20@1, V19@2, V19@3) · source: spec §6 E18 listing order, §4.4 "order of checking = order of problems" · by: feature-tdd
- D?? · 2026-12-09 · V05: a blank (whitespace-only) `every` counts as missing. V06 counts cron fields with whitespace splitting (`strings.Fields`), so extra or leading spaces between 5 fields pass. V06 is checked for any trigger type that sets `cron`, before V07 · source: spec D13 ("every not blank"), §4.4 V05–V07 · by: feature-tdd
- D?? · 2026-12-09 · An unknown `trigger.type` reports only V04. V05 and V07 apply only to their known types. A poll trigger with `cron` is reported at path `trigger` with a message starting "a poll trigger " (exact tail left to the builder) · source: spec §4.4 V04–V07 (V05 says "schedule", V07 names poll/webhook/manual) · by: feature-tdd
- D?? · 2026-12-09 · V14 is reported once per financial irreversible action, in list order, each naming its action · source: spec §4.4 V14 message names one `<action>` · by: feature-tdd
- D?? · 2026-12-09 · V25 follows the spec text literally: any rubric that is absolute or contains the substring `..` is refused, including `a..b.md` and `..\x.md`. This is the conservative choice. Windows drive paths are out of scope · source: spec R15, §4.4 V25 ("contains `..`") · by: feature-tdd
- D?? · 2026-12-09 · `SaveIntent` refuses a `NamedSource` with both a value and settings with a plain (untyped) repository error naming the entry, as spec §4.2 says. This is an accepted exception to AGENTS.md §9: the repository layer has no typed errors, and S29 wraps save failures in `ErrSavingIntent` · source: spec §4.2, §6 E30; finder note E35 · by: feature-tdd
- D?? · 2026-12-09 · R21's "additionalProperties: false on every object" is tested as "every schema node with fixed `properties` is closed". One-key source entries (`propertyNames` + min/maxProperties 1) and free-form settings necessarily allow dynamic keys. Enums are found through `anyOf`/`oneOf`/`allOf` and local `$ref`s, so the `check` property may also accept the `judge(...)` shorthand by pattern. Only top-level `required` is pinned · source: spec R21, D15, §5 row 4 · by: feature-tdd
- D?? · 2026-12-09 · The command tests check the positional-argument error as "Error: invalid arguments: " plus "intent show takes no arguments", so a builder may hard-code "forge intent show" (§6 E26) or derive it from the command path. A unit test's root command is `intent`, not `forge` · source: spec §6 E26, R25; internal/cli/command_test_helpers_test.go:31 · by: feature-tdd
- D?? · 2026-12-09 · `internal/testutil/intent_fakes.go` (spec §5 row 13) is written in feature-tdd, not feature-execute, because it is a test path. Until the S04 models exist, every package whose tests import `testutil` fails to build · source: .claude/scripts/check_changed_paths.sh (production-only refuses internal/testutil/*); spec §4.6 · by: feature-tdd
