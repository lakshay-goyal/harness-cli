# S05 · Workflow spec: test manifest

Written by `feature-tdd` on 2026-12-09 on branch `feature/002-S05-workflow-spec`. Do not hand-edit this file. Re-run the skill instead.

Status was taken from `go test -count=1 ./internal/repositories/ ./internal/services/ ./internal/mappers/ ./internal/cli/`.
Each of the four packages fails to build because the production symbols of spec §4 do not exist yet, so every row
below is **red: compile**. As a side effect, the existing tests in those four packages (for example
`project_service_test.go` and `cli_test.go`) cannot build either until S05's production code lands.
`internal/testutil` (with `spec_fakes.go` and the 25 test-data files) builds and vets cleanly.

Coherence check (not a production change): in a throwaway copy outside the repo, a plain implementation of spec §4
made every row below pass under `go test` and `go test -race`. No row contradicts another, and none needs more
than the spec. The copy was not committed and never touched the worktree.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R25 | TestSpecTestdataHasEveryFileOfTheTable | internal/services/spec_service_testdata_test.go | red: compile (package services: undefined: SpecService, NewSpecService, models.WorkflowSpec …) |
| T02 | R01 | TestFindSpecReadsTheXPostingExample | internal/repositories/spec_repository_test.go | red: compile (undefined: SpecRepository, NewSpecRepository, models.WorkflowSpec) |
| T03 | R02, E20 | TestSaveSpecThenFindSpecReturnsTheSameSpec; TestSaveSpecThenFindSpecKeepsAnEmptyListEmpty | internal/repositories/spec_repository_test.go | red: compile (undefined: NewSpecRepository, models.WorkflowSpec) |
| T04 | R05, E02–E06, E07(finder) | TestFindSpecRejectsMalformedFiles | internal/repositories/spec_repository_test.go | red: compile (undefined: SpecDecodeError, NewSpecRepository) |
| T05 | R06, E20 | TestSaveSpecReturnsTheStorageErrorAndKeepsTheOldFile | internal/repositories/spec_repository_test.go | red: compile (undefined: NewSpecRepository) |
| T06 | R16, E10, E22 | TestSpecHashIsTheSameForTheReorderedExample | internal/services/spec_service_hash_test.go | red: compile (undefined: SpecService, models.WorkflowSpec) |
| T07 | R16, E24(finder) | TestSpecHashChangesWhenAnyValueChanges | internal/services/spec_service_hash_test.go | red: compile (undefined: models.WorkflowSpec) |
| T08 | R17, E11 | TestSpecHashReturnsUnhashableForNaNThreshold | internal/services/spec_service_hash_test.go | red: compile (undefined: apperrors.ErrSpecUnhashable) |
| T09 | R07, D07 | TestCheckSpecAcceptsTheValidAndLintFixtures | internal/services/spec_service_rules_test.go | red: compile (undefined: models.WorkflowSpec, models.SpecValidationProblem) |
| T10 | R09, W01–W08 | TestCheckSpecReportsHeaderAndTriggerProblems | internal/services/spec_service_rules_test.go | red: compile (undefined: models.SpecTrigger) |
| T11 | R14, W09–W11, E21 | TestCheckSpecReportsSchemaProblems | internal/services/spec_service_rules_test.go | red: compile (undefined: models.JSONSchemaSubset) |
| T12 | R10, W13–W16, E07, E09 | TestCheckSpecReportsNodeIdKindAndEffectProblems | internal/services/spec_service_rules_test.go | red: compile (undefined: models.SpecNode) |
| T13 | R11, W16–W19 | TestCheckSpecReportsMissingFieldsPerKind | internal/services/spec_service_rules_test.go | red: compile (undefined: models.SpecNode, models.HumanGate) |
| T14 | R12, W20–W23, E12 | TestCheckSpecReportsBindingAndOutputProblems | internal/services/spec_service_rules_test.go | red: compile (undefined: models.NodeOutput) |
| T15 | R13, W24–W31 | TestCheckSpecReportsReliabilityAndVerifyProblems | internal/services/spec_service_rules_test.go | red: compile (undefined: models.RetryPolicy) |
| T16 | R15, W12, W32, W33 | TestCheckSpecReportsEdgeAndBlankListProblems | internal/services/spec_service_rules_test.go | red: compile (undefined: models.WorkflowSpec) |
| T17 | R07, R08 | TestValidateSpecReturnsProblemsWithInvalidError | internal/services/spec_service_test.go | red: compile (undefined: apperrors.ErrSpecInvalid) |
| T18 | R03, E01 | TestSpecServiceReturnsNotFoundWhenThereIsNoSpec | internal/services/spec_service_test.go | red: compile (undefined: apperrors.ErrSpecNotFound) |
| T19 | R04, E19 | TestSpecServiceReturnsLoadingErrorWhenStorageFails | internal/services/spec_service_test.go | red: compile (undefined: apperrors.ErrLoadingSpec) |
| T20 | R05, E03 | TestSpecServiceReturnsMalformedForBadYAML | internal/services/spec_service_test.go | red: compile (undefined: apperrors.ErrSpecMalformed, repositories.SpecDecodeError) |
| T21 | R22, E14, E15 | TestSpecServiceRejectsUnsafeFilePaths | internal/services/spec_service_test.go | red: compile (undefined: SpecService) |
| T22 | R18, D14 | TestWorkflowSpecSchemaMatchesTheModel | internal/services/spec_service_schema_test.go | red: compile (undefined: assets.WorkflowSpecSchemaJSON) |
| T23 | R20, R24, E13 | TestToSpecDTOReplacesControlCharacters; TestToSpecDTOWithNoNodesHasAnEmptyNodeList; TestToSpecValidationProblemDTOsReplacesControlCharacters | internal/mappers/spec_mapper_test.go | red: compile (undefined: ToSpecDTO, ToSpecValidationProblemDTOs, dtos.SpecDTO, models.SpecDescription) |
| T24 | R20 | TestSpecShowPrintsTheSpec | internal/cli/spec_command_test.go | red: compile (undefined: newSpecCommand, services.SpecService, dtos.SpecDTO) |
| T25 | R21, E18 | TestSpecValidatePrintsOKOrProblems | internal/cli/spec_command_test.go | red: compile (undefined: newSpecCommand) |
| T26 | R19, E17 | TestSpecSchemaPrintsTheEmbeddedSchema | internal/cli/spec_command_test.go | red: compile (undefined: assets.WorkflowSpecSchemaJSON, newSpecCommand) |
| T27 | R22, R23, R03, R05, E16 | TestSpecCommandsExitCodesOnErrors | internal/cli/spec_command_test.go | red: compile (undefined: newSpecCommand) |
| T28 | R20, R21 | TestUserCanShowAndValidateTheXPostingSpec | tests/e2e/wave_01_e2e_test.go (S11) | not written here: e2e handed to wire-wave-1 (S11) |
| T29 | R19, R21 | TestSpecSchemaAndValidateExitCodesWithTheRealBinary | tests/e2e/wave_01_e2e_test.go (S11) | not written here: e2e handed to wire-wave-1 (S11) |
| T30 | R05, R08 (finder E02) | TestValidateSpecReportsEveryHeaderProblemForAnEmptyDocument | internal/services/spec_service_test.go | red: compile (undefined: SpecService, apperrors.ErrSpecInvalid) |
| T31 | R05 (finder E03, E08) | TestFindSpecRejectsValuesOfTheWrongType | internal/repositories/spec_repository_test.go | red: compile (undefined: SpecDecodeError) |
| T32 | R05, D02 (finder E04) | TestFindSpecRejectsAliasBombsAndDeepNesting | internal/repositories/spec_repository_test.go | red: compile (undefined: SpecDecodeError) |
| T33 | R05 (finder E09) | TestFindSpecHandlesByteOrderMarksLineEndingsAndBadBytes | internal/repositories/spec_repository_test.go | red: compile (undefined: NewSpecRepository) |
| T34 | W03, W12, W16–W19, W25, W32 (finder E12) | TestCheckSpecTreatsWhitespaceOnlyTextAsBlank | internal/services/spec_service_rules_test.go | red: compile (undefined: models.WorkflowSpec) |
| T35 | R16, D05 (finder E14) | TestSpecHashUsesForgeCanonicalJSON | internal/services/spec_service_hash_test.go | red: compile (undefined: models.WorkflowSpec) |
| T36 | R02 (finder E21) | TestSaveSpecWritesStableBytesAndKeepsZeroLengths | internal/repositories/spec_repository_test.go | red: compile (undefined: NewSpecRepository) |
| T37 | §4.5 (finder E22) | TestSpecServiceHandlesANilSpec | internal/services/spec_service_test.go | red: compile (undefined: SpecService, apperrors.ErrSpecUnhashable) |
| T38 | R02 (finder E22) | TestSaveSpecWithANilSpecReturnsAnErrorAndWritesNothing | internal/repositories/spec_repository_test.go | red: compile (undefined: NewSpecRepository) |
| T39 | R24 (finder E33) | TestSpecValidateReplacesControlCharactersInProblemLines | internal/cli/spec_command_test.go | red: compile (undefined: newSpecCommand) |
| T40 | R20, §4.7 (finder E34) | TestSpecShowPrintsTriggersWithoutCronAndSpecsWithoutNodes | internal/cli/spec_command_test.go | red: compile (undefined: newSpecCommand) |
| T41 | R04 (finder E36) | TestSpecServiceReturnsLoadingErrorWhenThePathIsAFolder | internal/services/spec_service_test.go | red: compile (undefined: apperrors.ErrLoadingSpec) |
| T42 | R03, §4.2 (finder E37) | TestSpecServiceReturnsNotFoundWhenTheFileVanishesBeforeTheRead | internal/services/spec_service_test.go | red: compile (undefined: apperrors.ErrSpecNotFound) |
| T43 | §4.7 `forge spec` row | TestSpecParentCommandListsItsSubcommands | internal/cli/spec_command_test.go | red: compile (undefined: newSpecCommand) |
| T44 | §5 row 13, R04 (finder E40) | TestValidateSpecLogsOnlyThePathAndProblemCount | internal/services/spec_service_test.go | red: compile (undefined: SpecService) |

Test helpers written in this stage (test paths, D16 implicit ownership): `internal/testutil/spec_fakes.go`
(`SpecTestdata`, `NewMemoryStoreWithSpec`, `UnreadableSpecFileStore`, exactly as in §4.6) and the 25 files of
`internal/testutil/testdata/specs/`, copied byte for byte from `.work/S05/appendix/testdata/` (`diff -r` is empty).

## Edge cases from edge-case-finder → plan

"Finder E<nn>" ids are the finder's list. Spec §6 ids are written "§6 E<nn>".

| finder id | decision | where |
|---|---|---|
| E01 | covered | T04 (comment only), T20, T27 (`validate malformed` → `the file is empty`) |
| E02 | new row | T30: a `{}`, `~` or `null` document is not malformed. It loads as an empty spec and gives the 5 header/node problems with `ErrSpecInvalid` (exit 2). |
| E03 | new row | T31: top-level list or scalar, `trigger: x`, `nodes: 5`, an edge given as text → `*SpecDecodeError` ("cannot unmarshal") |
| E04 | new row | T32: alias bomb (`excessive aliasing`) and nesting 20000 deep (`exceeded max depth`) → `*SpecDecodeError` |
| E05 | covered | T04, T20 |
| E06 | covered (case added) | T16 `edge with an empty endpoint` → W33 `edge names unknown node ""`. A null node: see E07 decision. |
| E07 | covered (case added) | T04 `version 2 with a new field` → malformed. An unknown field fails before W01, as R05 says. |
| E08 | covered (cases added) | Missing or 0 → W01 in T10. A string version or an overflow → malformed in T31. `version: 1.5` is out of scope: yaml.v3 truncates it to 1, and the repository never validates values (§4.2). |
| E09 | new row | T33: BOM + CRLF load the same spec. Tabs, invalid UTF-8 and NUL → `*SpecDecodeError`. A very large file is out of scope (no size limit in R05, and the file is the user's own). |
| E10 | covered (case added) | `[429]` is in T06. `timeout: 30` → W27 in T15. How yaml.v3 stringifies `1.50` and `true` is out of scope: no rule depends on it. |
| E11 | covered (cases added) | T08 adds +Inf and -Inf (unhashable) plus `DescribeSpec` with `.nan`. T15 adds Inf → W31. |
| E12 | new row | T34: blank means empty after trimming, for every "blank" rule. |
| E13 | covered (cases added) | T10 adds an id of 60 and of 61 characters. T12 adds node ids with uppercase, unicode, a leading digit or a leading `_`. T11 adds the `PostRöw` schema name. |
| E14 | new row | T35: golden canonical JSON (`<`, `&` raw, U+2028 escaped, `é` raw). Unicode in prompt and `when` text → T14. |
| E15 | covered (case added) | T12 `id used three times` → one problem per repeat. An edge to a duplicated id gives no W33. |
| E16 | covered (case added) | T16 `edges with no nodes` → W13, then W33 for each endpoint |
| E17 | covered | T12 (`unknown kind skips the kind rules`, `unknown kind still checks bindings`) |
| E18 | covered (case added) | T15 `agent step_cap negative` → W19, then W30, both at `nodes[i].step_cap` |
| E19 | out of scope | §4.3 promises equal hashes only for key order, number form, and a missing versus an empty list. `retry: {}` is a written value, so a different hash is correct (S52's diff shows it). |
| E20 | covered (test added) | T03 `TestSaveSpecThenFindSpecKeepsAnEmptyListEmpty` compares the length, not nil versus empty. §4.3 hashes both the same. |
| E21 | new row | T36: saving twice gives identical bytes, a `minLength: 0` pointer survives, and `variants/a/spec.yaml` is created on a LocalFileStore |
| E22 | new rows | T37 (`SpecHash(nil)` → `ErrSpecUnhashable`, `CheckSpec(nil)` = an empty spec's problems) and T38 (`SaveSpec(nil)` → an error, no write) |
| E23 | covered | T05 |
| E24 | covered (cases added) | T07 `the node order` and `the edge order` change the hash |
| E25 | covered (cases added) | T10: `UTC` and `Europe/London` ok. `Local`, `${user.timezone}`, `Mars/Olympus`, `../etc/passwd` → W08. `utc` and `local` are left untested on purpose, because the result depends on the file system's case rules (see decisions). |
| E26 | covered (cases added) | T10: 4 or 6 fields → W07. `@daily` → W07. Extra spaces are accepted. `every` on a schedule is already covered. |
| E27 | covered (cases added) | T15: `0`, `0s`, `-5s`, `30`, `soon`, `9999999999h` → W27. `30s`, `1h30m`, `1.5s` are ok. |
| E28 | covered (cases added) | T15: `C0` and `C01` → W26, `C99` is ok. `SC0` and `SC01` → W28. |
| E29 | covered (cases added) | T15: `route(ghost)`, `route()` and `route( store )` → W29. `route(fetch` and `ROUTE(ghost)` are free text. A route to itself is ok (S12 lint). |
| E30 | covered (cases added) | T14: `fetch.out.` and `fetch.out..a` → W21. An empty `in` key → W20. A self-binding is ok (S12). |
| E31 | covered (cases added) | T11: `items.items` on a non-array → W11 at the nested path. Array of arrays is ok. `enum: []`, a duplicate `required`, `minLength` on an integer and `properties` on a string are silent (S05 checks W09–W11 only). |
| E32 | out of scope | S05 cannot tell a literal from an env name (§9 Q11). L0-05 is S23's lint, and its fixture must pass S05. `show --json` prints `secrets` entries as written. |
| E33 | new row (partly out of scope) | T39: `validate` lines get `?` for Cc in paths, and messages never print a raw Cc. Decoder reasons printed by the shared `Execute` on stderr, and Cf/Zl/bidi characters, are out of scope: R24 and D16 cover Cc in S05-printed text only. Execute is shared code. |
| E34 | new row | T40: `manual` trigger, `poll 15m` without tz, `schedule 1h (UTC)`, and `Nodes:    0` followed directly by `Edges:` |
| E35 | covered (cases added) | T21: `a/../b.yaml`, `variants/../../x.yaml`, `spec.YAML`, `folder/` and ` spec.yaml ` are rejected. `./spec.yaml`, `a//b.yaml` and `..x/spec.yaml` are accepted. `""` (and so `--file=`) means `spec.yaml`. A NUL byte or a backslash is out of scope (not in R22; LocalFileStore returns the OS error, exit 1). |
| E36 | new row (partly out of scope) | T41: a folder named `x.yaml` → `ErrLoadingSpec` exit 1. A symlink that leaves the root is out of scope: LocalFileStore does not check containment (D10), and the user creates the link inside their own project. |
| E37 | new row | T42: `FindSpec` returning `fs.ErrNotExist` after the exists check → `ErrSpecNotFound` exit 3 |
| E38 | partly covered | T27 covers extra arguments on every subcommand. T43 covers `forge spec` alone (help, exit 0). Out of scope: unknown flags, `forge spec bogus`, `forge spec extra` on the parent and repeated `--file`. Those are Cobra and `Execute` behaviours shared by every command, owned by S11 and wiring. |
| E39 | covered / out of scope | T18 pins `Location` = `memory:///spec.yaml` (root + "/" + path). `spec` has no phase guard and needs no project (T26). FORGE_DIR spelling (trailing slash, relative) is config (S02/S11), and the "run forge design" hint text is fixed by §4.5. Both are out of scope. |
| E40 | covered + new row | T24 (show twice is identical), T25 (validate twice is identical, bytes unchanged), T44 (the log has only `path` and `problems`, no spec content, no write) |

## Decisions taken in this stage (for decisions.md; numbers to be assigned)

- D?? · 2026-12-09 · yaml.v3 silently drops a null list entry, so `nodes: [~]` loads with zero nodes and gives W13 `at least one node is required`, not the W14+W15 of spec §6 E07. An empty node built in code still gives W14+W15 (T12). This keeps D02 (no second decoder). · source: yaml.v3 v3.0.1 decode, probed in a scratch module; spec §6 E07; D02 · by: feature-tdd
- D?? · 2026-12-09 · "A node with an unknown kind skips W15–W19" means W15 is reported and W16–W19 are skipped. Every rule from W20 on still runs. · source: spec §4.4 + §4.6 `broken_unknown_kind.yaml` (1 problem, W15) + §6 E09 · by: feature-tdd
- D?? · 2026-12-09 · In W30, `<field>` is the key path after `nodes[i].`: `step_cap cannot be negative` and `verify.k cannot be negative`. An agent with a negative step_cap gives W19 and then W30, both at `nodes[i].step_cap`. · source: spec §4.4 W19, W30 (row order) · by: feature-tdd
- D?? · 2026-12-09 · "Blank" in every rule means empty after `strings.TrimSpace`. · source: default (finder E12) · by: feature-tdd
- D?? · 2026-12-09 · W07 counts cron fields split on runs of whitespace (`strings.Fields`). `@daily` and other shorthands fail W07, because shorthand belongs in `every` (S10 parses it). · source: spec D12, §9 Q07 · by: feature-tdd
- D?? · 2026-12-09 · `on_fail` is a route only when it matches `^route\((.*)\)$` exactly (case-sensitive). The text inside is not trimmed and must be an existing node id. A route to the node itself is allowed (S12 lint). Anything else is free text. · source: spec §9 Q03, D13 · by: feature-tdd
- D?? · 2026-12-09 · A `{}`, `~` or `null` document is not malformed. It loads as an empty spec and fails validation with 5 problems (version, id, intent, trigger.type, nodes), exit 2. `CheckSpec(nil)` returns the same 5 problems, `SpecHash(nil)` returns `ErrSpecUnhashable`, and `SaveSpec(nil)` returns an error and writes nothing. · source: default (finder E02, E22); yaml.v3 decodes a null document without error · by: feature-tdd
- D?? · 2026-12-09 · The `--file` guard checks the `.yaml`/`.yml` suffix case-sensitively on the raw value, so ` spec.yaml ` is rejected. `..` is refused only as a whole path segment, so `..x/` is allowed. `""` (and so `--file=`) means `spec.yaml`. · source: spec R22, §4.5 ("" means DefaultSpecPath) · by: feature-tdd
- D?? · 2026-12-09 · The `show` trigger line is the type, then the cron or every text when set, then `(<tz>)` when set, joined by single spaces: `manual`, `poll 15m`, `schedule 1h (UTC)`. A spec with no nodes prints `Nodes:    0` followed directly by `Edges:`. · source: spec §4.7 (extends the cron example) · by: feature-tdd
- D?? · 2026-12-09 · Rule messages that quote spec text (W22, W29, W33) may escape control characters (for example with `%q`) or replace them with `?`. The tests require only that no raw Cc character is printed (T39), and that paths built from spec keys print Cc as `?`. · source: spec R24, D16 · by: feature-tdd
- D?? · 2026-12-09 · W08 depends on host tzdata through `time.LoadLocation`. The tests use only `UTC` (always built in) and `Europe/London` (already required by the fixtures), and never `utc` or `local`. The build stage may blank-import the standard library's `time/tzdata` to make W08 independent of the host. · source: finder E25; spec D12 · by: feature-tdd
- D?? · 2026-12-09 · `version: 1.5` (and other non-integer numbers in int fields) is truncated by yaml.v3 and is not reported. This is out of scope because the repository never validates values (§4.2). · source: yaml.v3 v3.0.1 probe; spec §4.2 · by: feature-tdd
