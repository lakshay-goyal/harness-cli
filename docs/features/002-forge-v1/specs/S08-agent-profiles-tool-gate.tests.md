# S08 · Agent profiles and the tool-call gate: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S08-agent-profiles-tool-gate` (base `feature/002-forge-v1`).
Rows T01–T25 come from spec §7. Rows T26–T33 are new. T26–T32 come from the edge-case-finder list (step 2, below), and T33 comes from the §4.11 error contract.
"red: compile" means the package does not build, so every test in it fails. The missing names are given in brackets.
Every test package that imports `internal/testutil` is also red, because `internal/testutil/profile_fakes.go` (spec §4.12) needs the §4.1/§4.2 models. See D?? below.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R09 | TestFindToolCatalogReturnsTheEmbeddedSDKTools | `internal/repositories/profile_repository_test.go` | red: compile (undefined: NewProfileRepository, assets.ProfileFiles; testutil: undefined models.ToolCatalog) |
| T02 | R01 | TestFindProfileReturnsEmbeddedProfileWhenNoOverride | `internal/repositories/profile_repository_test.go` | red: compile (undefined: NewProfileRepository, models.ProfileBuilder, models.ProfileSourceEmbedded) |
| T03 | R03 | TestFindProfileReturnsOverrideWhenFileExists | `internal/repositories/profile_repository_test.go` | red: compile (undefined: NewProfileRepository, models.ProfileSourceOverride) |
| T04 | R04 | TestFindProfileWithUnknownKeyReturnsDecodeError | `internal/repositories/profile_repository_test.go` | red: compile (undefined: ProfileDecodeError, NewProfileRepository) |
| T05 | R05 | TestFindProfileWithUnknownNameReturnsNotExist | `internal/repositories/profile_repository_test.go` | red: compile (undefined: NewProfileRepository) |
| T06 | R07 | TestFindSystemPromptPrefersOverrideFolderThenEmbedded | `internal/repositories/profile_repository_test.go` | red: compile (undefined: NewProfileRepository, testutil.TestProfileFiles builds on missing models) |
| T07 | R01 | TestListProfilesReturnsTheSevenEmbeddedProfilesSorted | `internal/services/profile_service_test.go` | red: compile (undefined: ProfileService, NewProfileService, repositories.NewProfileRepository, assets.ProfileFiles) |
| T08 | R02 | TestEmbeddedProfilesHaveTheDocumentedPermissions | `internal/services/profile_service_test.go` | red: compile (undefined: NewProfileService …) |
| T09 | R08 | TestEveryEmbeddedSystemPromptHasTheUntrustedDataSentence | `internal/services/profile_service_test.go` | red: compile (undefined: NewProfileService …). Also checks the §4.4 rule of 15–40 lines |
| T10 | R04 | TestGetProfileRejectsInvalidProfiles | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrInvalidProfile, NewProfileService). 32 cases: every §4.3 rule, E01, E03, E04, E05, finder E07–E09, E11, E12 |
| T11 | R05 | TestGetProfileWithUnknownNameReturnsProfileNotFound | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrProfileNotFound) |
| T12 | R04 | TestListProfilesRejectsOverrideWithUnknownName | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrInvalidProfile, apperrors.ErrProfileNotFound) |
| T13 | R06 | TestGetProfileReturnsLoadingErrorWhenStorageFails | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrLoadingProfile). Uses a small in-file fake whose FileExists is true or fails (finder E01) |
| T14 | R07 | TestGetSystemPromptReturnsLoadingErrorWhenFileMissing | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrLoadingSystemPrompt) |
| T15 | R09 | TestGetToolCatalogRejectsInvalidCatalog | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrLoadingToolCatalog) |
| T16 | R14, R17, R18 | TestMatchPathPatternHandlesStarsAndDoubleStars | `internal/services/tool_gate_service_paths_test.go` | red: compile (undefined: matchPathPattern). Fails by assertion against a stub (checked in a scratch copy) |
| T17 | R14 | TestClassifyTargetPathMapsForgeAndProjectPaths | `internal/services/tool_gate_service_paths_test.go` | red: compile (undefined: classifyTargetPath, ToolGateSettings). Fails by assertion against a stub |
| T18 | R15 | TestResolveExistingPathFollowsSymlinksOfExistingPrefix | `internal/services/tool_gate_service_paths_test.go` | red: compile (undefined: ResolveExistingPath) |
| T19 | R10–R19 | TestDecideToolCallDecisionTable | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService, ToolGateSettings, ProfileService, models.Rule*). 83 rows |
| T20 | R13 | TestDecideToolCallNeverAllowsLiveExternalWriteOutsideDeploy | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService). 7 profiles × 3 policies × 10 phases × 2 tools |
| T21 | R11 | TestDecideToolCallDeniesWhenProfileServiceFails | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService, apperrors.NewErrLoadingToolCatalog …) |
| T22 | R15 | TestDecideToolCallDeniesWhenResolverFails | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService) |
| T23 | R02, R18 | TestEmbeddedProfilesThroughTheGate | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService, NewProfileService) |
| T24 | R20 | TestDecideToolCallLogsDecisionWithoutInput | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService) |
| T25 | R21 | TestToolCallRequestAndDecisionUseWireFieldNames | `internal/services/tool_gate_service_test.go` | red: compile (undefined: models.ToolCallRequest, models.ToolCallDecision). Has no logic of its own: it passes against the §4.2 model alone (checked in a scratch copy) |
| T26 | R03 | TestListOverrideFileNamesReturnsBareYAMLNamesOnly | `internal/repositories/profile_repository_test.go` | red: compile (undefined: NewProfileRepository). Source: finder E02, E03, E05 |
| T27 | R06 | TestListProfilesReturnsLoadingErrorWhenOverrideFolderCannotBeListed | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrLoadingProfile). Source: finder E01, E04 |
| T28 | R04 | TestListProfilesRejectsOverrideFileNameVariants | `internal/services/profile_service_test.go` | red: compile (undefined: apperrors.ErrInvalidProfile). Source: finder E06 |
| T29 | R04 | TestGetProfileTreatsNullEmptyAndMissingListsTheSame | `internal/services/profile_service_test.go` | red: compile (undefined: NewProfileService, models.ProfileInterviewer). Source: finder E10 |
| T30 | R15 | TestResolveExistingPathHandlesBrokenAndOddTrees | `internal/services/tool_gate_service_paths_test.go` | red: compile (undefined: ResolveExistingPath). Source: finder E25, E27 |
| T31 | R10 (D16) | TestDecideToolCallIsSafeForConcurrentCalls | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService). Runs its calls with `RunBounded` (ADR 0005), so the test starts no goroutine itself. Meaningful under `go test -race`. Source: finder E40 |
| T32 | R03 (D16) | TestDecideToolCallRereadsTheProfileOnEveryCall | `internal/services/tool_gate_service_test.go` | red: compile (undefined: NewToolGateService). Source: finder E40 |
| T33 | R04–R07, R09 (§4.11) | TestProfileErrorsHaveTheirContractExitCodesAndMessages | `internal/apperrors/profile_errors_test.go` | red: compile (undefined: NewErrProfileNotFound, NewErrInvalidProfile, NewErrLoadingProfile, NewErrLoadingSystemPrompt, NewErrLoadingToolCatalog). Source: spec §4.11 |

No e2e row. The spec adds no command (§7).

Commands run (2026-12-09):
- `go test` on `./internal/apperrors/`, `./internal/repositories/`, `./internal/services/`: all fail to build, with the missing names above.
- `go test ./...`: `internal/cli`, `internal/storage` and `internal/testutil` also fail to build (testutil, D?? below). `config`, `mappers`, `requests`, `validators` and `tests/scripts` pass.
- `go build ./cmd/forge` passes. `go build ./...` fails on `internal/testutil` only. `go vet -tags e2e ./tests/...` passes. `gofmt -l .` prints nothing.
- `.claude/scripts/check_changed_paths.sh tests-only feature/002-forge-v1` prints `check_changed_paths: ok (tests-only)`.
- Type check: in a scratch copy outside the repo, I added stubs with the §4 signatures and the helper signatures of D?? below. `go vet ./...` was clean, T25 passed, and T16/T17 failed by assertion. I also probed the T10 YAML fixtures with `decodeYAMLStrict`. The stubs are not in this branch.

Not run: `make verify`, `make test-race`, `make lint` (golangci-lint is not installed, so it would print NOT RUN). These belong to feature-execute.

Side effect for feature-execute: until `internal/models/agent_profile.go` and `tool_call.go` exist, `internal/testutil` does not build. So `internal/cli`, `internal/storage`, `internal/services`, `internal/repositories` and `internal/apperrors` tests are red, and `go build ./...` fails. Build the two model files first (spec §5 rows 1–2).

## Edge cases found in step 1 and not in spec §7 (step 2)

"finder E.." are the edge-case-finder ids. "E.." alone are the spec §6 ids.

| finder id | edge case | decision | row / reason |
|---|---|---|---|
| E01 | `FailingFileStore.FileExists` is `(false, nil)`, so `GetProfile` never fails | new fake + new row | T13 uses an in-file `unreadableOverrideFileStore` (FileExists true, or an error). T27 covers the ListFiles side with `FailingFileStore` itself. T21 "real service on failing storage" covers the gate side (E07) |
| E02 | `ListFiles` returns `profiles/x.yaml` and the names must be bare | new row | T26 |
| E03 | missing `.forge/profiles/` gives zero overrides | covered + new row | T07 (memory store, no folder), T26 "missing folder" |
| E04 | `.forge/profiles` is a file | new row | T27 (`storage.ErrNotDirectory` kept, exit 1) |
| E05 | `.yml`, `.bak`, `.txt`, `.md`, sub-folder in the override folder | new row | T26: only `*.yaml` directly inside count. A `.yml` typo is silently ignored, as the spec says ("keeps names ending in `.yaml`") |
| E06 | `Builder.yaml`, `builder.yaml.yaml` | new row | T28: both are unknown names, so `ListProfiles` rejects them (exit 2). On a case-insensitive disk `FindProfile("builder")` may still read `Builder.yaml`, but the `ListProfiles` check catches the mismatch |
| E07 | empty or whitespace-only override | covered (T10 rows added) | T10 "empty file", "whitespace only" give `ErrInvalidProfile` (decode problem `the document is empty`) |
| E08 | corrupt YAML, duplicate keys, two documents, anchors | covered (T10 rows added) + out of scope | T10 "corrupt yaml", "duplicate key", "two documents". Anchors are out of scope: S02's codec already bounds aliasing (S02 T22) |
| E09 | `schema_version` missing, a string, 2 | covered (T10 rows added) | T10 "schema version 2", "schema version missing" (`schema_version 0`), "schema version is a string" |
| E10 | null vs `[]` vs missing lists | new row | T29 |
| E11 | tool names differing only in case (`read`) | covered (rows added) | T10 "tool name in the wrong case", T19 "tool name in the wrong case" (`tool_not_in_catalog`) |
| E12 | blank, absolute, `..`, `a//b`, `[`, backslash, trailing slash, `***` | covered (T10 rows added) + out of scope | T10 has rows for each, except `***` and a backslash in the middle. A trailing backslash is a bad `path.Match` pattern, so it has a row. `***` and `src\x` are valid `path.Match` patterns, and the spec does not forbid them (`***` behaves like `*`), so they are out of scope |
| E13 | Unicode: very long names, emoji, NFC/NFD, case folding (`ſ`, `İ`) | covered (rows added) + out of scope | Folding: T16 "deny folds the long s like APFS" and T19 "long s folds to s like APFS" (D?? below). Very long input is out of scope: S09 bounds message size and there is no length rule in the spec. NFC/NFD is out of scope: every deny and protected pattern is ASCII, and normalisation only changes accented letters |
| E14 | huge, deeply nested or duplicate-key `input_json` | out of scope | Go `encoding/json`, JS `JSON.parse` and Python `json` all keep the last duplicate key, so the gate checks the path the tool uses. Too-deep nesting is a decode error, so it gets `invalid_input` (step 8) |
| E15 | missing `input_json` | covered (T19 rows added) | T19 "WebSearch with no input" (allowed, step 7), "input is missing for a path tool" (`invalid_input`) |
| E16 | `file_path: ""` or only spaces | covered (T19 rows added) | T19 "required path empty", "required path only spaces" give `missing_target_path` (D?? below) |
| E17 | write to `.` | covered (T19 row added) | T19 "write to the project root" gives `write_not_allowlisted` |
| E18 | `./src/a.ts` vs `src/a.ts`; absolute vs relative `target_path` | covered (T19 rows added) | "target path agrees after cleaning" (allowed). "target path relative while input is absolute" gives `target_path_mismatch`, following spec §4.10 step 9 literally (D?? below) |
| E19 | absolute path inside the project | covered | T17 "absolute project file", T19 "absolute path inside the project" |
| E20 | forge folder outside the project | covered | T17 "forge folder elsewhere …" rows, T19 E23 row |
| E21 | forge folder inside the project under another name | covered (T17 rows added) | T17 "renamed forge folder …": the forge folder is checked first |
| E22 | trailing slash, spaces or `..` in the settings | covered (T17 rows added) | T17 "settings with trailing slashes …", "folders with spaces". The gate cleans its settings (D?? below) |
| E23 | blank forge folder; `ProjectDirectory` is `/` | covered (T19 rows added) + out of scope | T19 "blank forge folder", "relative forge folder". `/` is absolute, so it is a valid setting. R19 forbids only blank and relative paths, and deny rules and protected paths still apply |
| E24 | macOS `/var` → `/private/var` root | covered | T19 E13 row, T18 (real `t.TempDir()`, which sits under `/var` on macOS) |
| E25 | dangling link, link loop, permission-denied prefix | new row + out of scope | T30 (loop is an error; dangling link never comes back as the written path). Permission-denied is out of scope: tests may run as root, and any resolver error already gives `path_unresolvable` (T22) |
| E26 | link inside the project to another project folder | covered (T19 row added) | T19 "link inside the project to another project folder" gives `path_through_symlink` |
| E27 | entirely missing tree; a file in the middle of the path | new row | T30 "an entirely missing tree", "a file in the middle of the path" |
| E28 | allowlist is case-sensitive; `.FORGE/...` must still be protected | covered (T19 rows added) | T19 "allowlist keeps case", "protected state.json in another case", T16 "allow keeps case …" |
| E29 | protected path in another case (`.forge/Judge/x`) | covered (T19 row added) | T19 "protected judge in another case" (D?? below) |
| E30 | write to a protected folder itself (`.forge/profiles`) | covered (T16 + T19 rows added) | `**` matches zero segments (D15), so `.forge/profiles/**` covers `.forge/profiles`. T16 "protected folder itself …", T19 "protected profiles folder itself" |
| E31 | non-string `pattern`/`glob`; absent `glob` | covered (T19 rows added) | T19 "Glob pattern is a number", "Grep glob is a list" (`invalid_input`). An absent glob is fine: "Glob inside src is fine" and the Grep rows |
| E32 | brace `{..,a}` and `~` in glob patterns | covered (T19 rows added) + out of scope | T19 "brace alternative climbs out first/later" give `pattern_escapes` (D?? below). `~` is out of scope: the SDK's glob matching does not expand `~`, and a `~` segment is a plain name |
| E33 | Grep `path: .forge`; deny pattern with an empty fixed prefix | covered (T19 rows added) + out of scope | T19 "Grep over the forge folder", "Glob over the acceptance folder". A deny pattern that starts with `**` is out of scope: none of the defaults has one, and only `.` is a prefix of an empty fixed prefix |
| E34 | `effect_class` in another case or padded | covered (T19 rows added) | T19 "effect class in title case / with a space / in upper case" give `invalid_request` |
| E35 | `effect_class` `unknown` or empty is ignored | covered | T19 "unknown effect class is ignored", and every row without an effect class |
| E36 | phase `Deploy`, `DEPLOY`, padded | covered (T20 phases added) | T20 includes `Deploy`, `DEPLOY`, `" deploy"` and `"deploy "`: none is the deploy phase, so none runs an external write live |
| E37 | allow profile in deploy with a plain `read` | covered (T19 row added) | T19 "allow profile in deploy with a plain read" |
| E38 | deploy-phase builder with `capture` | covered | T23 "builder external write in deploy is still captured" |
| E39 | profile service returns `(nil, nil)` | covered (T21 rows added) | T21 "profile is nil without an error" gives `profile_unavailable`, and "catalog is nil without an error" gives `catalog_unavailable` |
| E40 | same call twice; calls at once; override edited mid-run | new rows | T31 (concurrent calls, `-race`), T32 (re-read on every call) |

## Decisions taken in this stage

- D?? · 2026-12-09 · `internal/testutil/profile_fakes.go` (spec §4.12, S08 Owns cell) is written in this tests-only stage, because the production-only guard of feature-execute counts `internal/testutil/*` as test code. Until the §4.1/§4.2 models exist, `internal/testutil` does not build, so `go build ./...` and every test package that imports testutil are red. `go build ./cmd/forge` still passes. feature-execute builds the two model files first · source: 08-workflow.md row S08 (Owns `int/testutil/profile_fakes.go`); .claude/scripts/check_changed_paths.sh; precedent D60 · by: feature-tdd
- D?? · 2026-12-09 · The path helpers in `tool_gate_service_paths.go` are `matchPathPattern(pattern string, patternPath string, ignoreCase bool) bool` and `classifyTargetPath(settings ToolGateSettings, targetPath string) (patternPath string, inside bool)`. The spec names these tests but not the helper signatures. `classifyTargetPath` cleans both settings folders first (trailing `/` and `..` removed). The forge folder itself maps to `.forge` · source: spec §7 T16/T17, §4.10 "Classifying a path"; finder E21, E22 · by: feature-tdd
- D?? · 2026-12-09 · The error constructors are `NewErrProfileNotFound(name string)`, `NewErrInvalidProfile(name, source string, problems []string)`, `NewErrLoadingProfile(name string, cause error)`, `NewErrLoadingSystemPrompt(profileName, fileName string, cause error)` and `NewErrLoadingToolCatalog(cause error)`, each returning `error`. Their messages are exactly those of §4.11 (T33) · source: spec §4.11; AGENTS.md §6 (NewErr<What>) · by: feature-tdd
- D?? · 2026-12-09 · "Without regard to letter case" (D14) for deny patterns **and protected paths** means Unicode simple case folding, as `strings.EqualFold` does, so `ſ` matches `s` and `K` (Kelvin) matches `k`, as on APFS. Plain lower-casing would miss these. Allow patterns stay case-sensitive · source: spec D14, §4.6, R17; .work/S08/research.md R3; finder E13, E28, E29 · by: feature-tdd
- D?? · 2026-12-09 · A required path field that is `""` or only whitespace is missing (`missing_target_path`). A whitespace-only `phase`, `profile_name` or `tool_name` is blank (`invalid_request`). Phase values are compared exactly, with no trimming and no case folding, so `Deploy` and `" deploy"` are not the deploy phase · source: spec R10, R14, §4.10 step 9; finder E16, E36 · by: feature-tdd
- D?? · 2026-12-09 · `target_path` and the input path are compared after `filepath.Clean` only, as §4.10 step 9 says. An absolute input with a relative `target_path` is `target_path_mismatch` (fail closed). S15/S17 must send `target_path` in the same form as the input, or leave it out · source: spec §4.10 step 9; finder E18 · by: feature-tdd
- D?? · 2026-12-09 · The pattern-escape check (step 11) also splits on brace syntax (`{`, `}`, `,`), so `{..,src}/x` and `src/{a,..}/x` are `pattern_escapes`. The SDK's glob engines expand braces, which `path.Match` does not · source: spec R16, §4.10 step 11; finder E32 · by: feature-tdd
- D?? · 2026-12-09 · `ResolveExistingPath` returns an error for a symbolic-link loop. For a dangling link it returns an error or the link's target, never the written path, because a write through a dangling link creates the target. A path whose middle part is a file never hangs · source: spec R15, D13; finder E25, E27 · by: feature-tdd
- D?? · 2026-12-09 · Profile problem texts name the offending field or value (a bad pattern is quoted in its problem). A decode failure of an override becomes `ErrInvalidProfile` with one problem holding the decode message. `GetSystemPrompt` treats a blank prompt file like a missing one (`ErrLoadingSystemPrompt`) · source: spec R04, R07, §4.3, D18 · by: feature-tdd
- D?? · 2026-12-09 · A null, empty or missing list in a profile is a valid empty list. Override file names in another case (`Builder.yaml`) or with a double extension (`builder.yaml.yaml`) are unknown names, so `ListProfiles` returns `ErrInvalidProfile`. An override folder that cannot be listed (storage failure, or `.forge/profiles` is a file) makes `ListProfiles` return `ErrLoadingProfile` · source: spec R01, R04, R06, Q07; finder E04, E06, E10 · by: feature-tdd
- D?? · 2026-12-09 · `testutil.TestProfileFiles` keys are plain file names (`builder.yaml`, `builder.md`, `tools.yaml`), stored under `profiles/`. `TestAgentProfile` defaults to `external_writes: deny`, budgets 10/1000 and source `embedded`. `DenyAllToolCallDecider` answers with rule `tool_not_allowed` · source: spec §4.12 · by: feature-tdd
- D?? · 2026-12-09 · The concurrency test T31 runs its calls through `services.RunBounded`, so no new goroutine appears outside the places ADR 0005 lists · source: ADR 0005; spec D16 · by: feature-tdd
