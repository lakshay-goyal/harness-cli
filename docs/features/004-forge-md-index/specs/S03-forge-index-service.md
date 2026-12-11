# S03 · ForgeIndexService: write FORGE.md at init, grow it per phase, read it back

- **Feature:** 004-forge-md-index · **Tier:** standard · **Wave:** 2 · **Depends on:** S02 (S04 and S05 depend on this spec)
- **Requirements covered:** R04, R05, R06, R07, R11, R12
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.

## 1. Problem
S02 gives Forge a store for FORGE.md (model, repository, header asset, errors) but nothing uses it. Nothing decides
what the init file says, which files each phase adds to the index, or how a missing FORGE.md is treated
(`06-context.md` "Phases", "Agent prompts"). S04 (`InitProject`), S05 (the two decorators) and S06 (wiring) all
call one service, so the rules must live in one place: build the 15-line init text from the header asset (goal on
one line, D04/D16), keep a file the user already has (D03), add each phase's fixed index points without
duplicates and without touching user text (D06, D17, D19), and hand the file text to the prompt decorator (R09).
This spec adds the service, its pure helpers and the mapper `ToNewForgeIndex`. It adds no command, no wiring and no decorator.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R04.1 | WHEN `CreateForgeIndex(projectName, goal)` is called and `ForgeIndexExists()` is false THE SYSTEM SHALL build the index with `sharedmappers.ToNewForgeIndex`, save it with exactly one `SaveForgeIndex` call, and return `ForgeIndexWriteResult{Status: ForgeIndexWritten, Path: StorageLocation(), LineCount: <lines written>}`. |
| R04.2 | WHEN `CreateForgeIndex` is called and `FORGE.md` already exists THE SYSTEM SHALL call neither `SaveForgeIndex` nor any other write, leave the file byte for byte as it was, and return `ForgeIndexWriteResult{Status: ForgeIndexKept, Path: StorageLocation(), LineCount: 0}` and a nil error (D03). |
| R04.3 | IF `SaveForgeIndex` or `ForgeIndexExists` returns an error in `CreateForgeIndex` THEN THE SYSTEM SHALL log it at error level (init has no decorator, so the command shows the error) and return `*sharederrors.ErrWritingForgeIndex{Path: StorageLocation(), Err: <cause>}` (exit 1), and `errors.Is` SHALL reach the cause. |
| R04.4 | WHEN `ReadForgeIndexText()` is called THE SYSTEM SHALL return the file text unchanged from `FindForgeIndexText`. IF the error satisfies `errors.Is(err, fs.ErrNotExist)` THEN it SHALL return `""` and a nil error, so a project without FORGE.md runs as before. IF any other error comes back THEN it SHALL return `*sharederrors.ErrReadingForgeIndex` with the cause kept, without logging it (the profile decorator logs, D18). |
| R05.1 | WHEN `ToNewForgeIndex(projectName, goal, forgeFolderPath)` is called THE SYSTEM SHALL put the goal on the single line under the `## Goal` heading of the init text. |
| R05.2 | WHEN the goal holds a line break (`\r\n`, `\n` or `\r`) THE SYSTEM SHALL write each line break as one space, after trimming leading and trailing whitespace. It SHALL NOT wrap, collapse or cut the text (D16). |
| R05.3 | WHEN the goal is empty or only whitespace THE SYSTEM SHALL write the placeholder line ``No goal yet. Write it here, or set it with `forge intake "<goal>"`.`` instead (D04). |
| R06.1 | WHEN the init text is built THE SYSTEM SHALL normalise `forgeFolderPath` first (a blank value becomes `.forge`, then `path.Clean`, so a trailing slash goes; the rule is idempotent, so the constructor and the mapper each apply it), then fill the three header tokens `{{project_name}}`, `{{goal}}` and `{{forge_folder}}` of `assets.ForgeIndexHeaderTemplate` in a single pass of `strings.NewReplacer`, so a token typed inside the goal is never expanded. The Forge block holds exactly one point: ``<forgeFolderPath>/state.json``: `phases and gates of this project.` (`path.Join`, so `.` gives `state.json`). |
| R06.2 | THE SYSTEM SHALL provide `IndexPointsForPhase(phase, forgeFolderPath)` returning the fixed points of the table in section 4, in table order, with every Forge-folder path under `forgeFolderPath`. A phase with no row (monitor, an unknown name) SHALL give an empty, non-nil slice. |
| R06.3 | THE SYSTEM SHALL provide `ForgeFolderPathFromProjectRoot(absoluteProjectDirectory, absoluteForgeDirectory)` returning the forge folder as seen from the project root, with `/` separators (D20): `.forge` for `<root>/.forge`; `.` when both are the same folder; the absolute forge folder path (with `/` separators) when it is outside the project root, or when `filepath.Rel` fails. A blank forge folder gives `.forge`. |
| R06.4 | THE SYSTEM SHALL add no `judge`, `sessions`, `acceptance` or `evals` path segment in any point: the table's fixed names never use them (D24). A forge folder the user puts under such a path is a known limit (section 8). |
| R07.1 | THE SYSTEM SHALL keep the table at 15 points or fewer in all (init point included), so Forge's block is at most 18 lines. It SHALL apply no line check, warning or truncation to FORGE.md (D07): a 300-line file passes through `AddIndexPointsForPhase` and `ReadForgeIndexText` whole. |
| R11.1 | WHEN `CreateForgeIndex` writes the init file THE SYSTEM SHALL write exactly 15 lines and return `LineCount` 15, for an empty goal, a short goal and a 500-character goal, and for a goal made of many line breaks. With name `demo`, goal `post to X` and forge folder `.forge` the file SHALL equal the template of `05-architecture.md` "Data & files" byte for byte. |
| R12.1 | WHEN `AddIndexPointsForPhase(phase)` is called, `FORGE.md` exists and the phase has points THE SYSTEM SHALL load the index, add every point of `IndexPointsForPhase` to the Forge block, and save it with one `SaveForgeIndex` call. A new path goes at the end of the block. A point whose `Path` is already in the block SHALL replace that line in place (same position, new description), so each path stays listed once. |
| R12.2 | WHEN the Forge block already holds every point of the phase with the same description THE SYSTEM SHALL write nothing. |
| R12.3 | WHEN a block is added or changed THE SYSTEM SHALL leave `TextBeforeBlock` and `TextAfterBlock` untouched, so user text outside the block stays byte for byte (D06). |
| R12.4 | WHEN `FORGE.md` exists but holds no Forge block THE SYSTEM SHALL append a block that holds only the phase's points. It saves the index it loaded unchanged apart from `Points`, so `HasForgeBlock` stays false and S02 R12.4 adds the blank-line separator. |
| R12.5 | WHEN the phase has no points THE SYSTEM SHALL return nil without reading or writing the file. WHEN loading the index gives an `fs.ErrNotExist` error (no FORGE.md, also one removed a moment ago) THE SYSTEM SHALL write nothing and return nil (D19). The service makes no separate exists call. |
| R12.6 | IF loading the index fails for any other reason THEN `AddIndexPointsForPhase` SHALL return `*sharederrors.ErrReadingForgeIndex`, and IF saving fails THEN `*sharederrors.ErrWritingForgeIndex`. Each keeps the cause and leaves the old file as it was. The service does not log these two errors: the phase decorator (S05) logs once at warn level and returns nil (D18, `06-contracts.md`). `ReadForgeIndexText` follows the same rule (R04.4). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D03 | An existing FORGE.md is kept untouched at init and reported as `kept` | 03-answers.json Q03 / decisions.md D03 |
| D04 | Empty goal → placeholder line with how to set it | 03-answers.json Q04 / decisions.md D04 |
| D05 | Init writes 10–15 lines; Forge adds points as the project grows | 03-answers.json Q05 / decisions.md D05 |
| D06 | Forge edits only its own block; user lines kept | 03-answers.json Q05b / decisions.md D06 |
| D07 | 100 lines is guidance only: no check, no truncation | 03-answers.json Q06 / decisions.md D07 |
| D16 | Init file is the fixed 15-line template; goal on one line, breaks become spaces | decisions.md D16 |
| D13 | Block markers, heading and point line form | decisions.md D13 |
| D17 | Points come from a fixed table in `forge_index_service.go`, at most 3 per phase, never removed | decisions.md D17 |
| D18 | A FORGE.md failure after a phase or before an agent run is only a warn log; the decorator logs, so the service returns typed errors without logging on those paths | decisions.md D18, `internal/services/deploy/versioned_deploy_service.go:42-55` |
| D19 | FORGE.md missing when a phase completes → nothing written | decisions.md D19 |
| D25 | Init prints `FORGE.md: kept your existing file` and never needs the line count of a kept file | decisions.md D25 |
| D20 | Paths are seen from the project root; an outside forge folder is written as an absolute path | decisions.md D20 |
| D24 | No point names a path a builder-side profile may not read | decisions.md D24 |
| D27 | `ToNewForgeIndex` lives in `sharedmappers/forge_index_mapper.go`, owned by S03 | decisions.md D27 |
| D40 | S02's format defaults (marker pairing, header tokens, separators) | decisions.md D40 |
| D50 | S03 defaults OQ1–OQ10 (section 9) | default (recorded in decisions.md) |
| — | Logging happens here, never in the repository; errors are typed in `sharederrors` | `.golangci.yml` depguard `no-logging-in-repositories`; AGENTS.md section 9 |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. It refines `06-contracts.md`;
nothing there is renamed. Model, repository, errors and asset are S02 section 4 and are not repeated.

```go
// internal/services/shared/forge_index_service.go
package shared

// ForgeIndexService writes, grows and reads the project's FORGE.md.
type ForgeIndexService interface {
	// CreateForgeIndex writes the 15-line FORGE.md of a new project; an existing file is kept untouched (D03).
	CreateForgeIndex(projectName string, goal string) (sharedmodels.ForgeIndexWriteResult, error)
	// AddIndexPointsForPhase adds the phase's index points to the Forge block (R12).
	// No FORGE.md → nothing written (D19); no block → one is appended at the end of the file.
	AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error
	// ReadForgeIndexText returns FORGE.md's text, or "" when there is no FORGE.md (R09).
	ReadForgeIndexText() (string, error)
}

// ForgeIndexSettings holds what the service cannot find out itself.
type ForgeIndexSettings struct {
	ForgeFolderPath string // the forge folder as seen from the project root; ".forge" when blank (D20)
}

// NewForgeIndexService is the factory. The constructor does no I/O.
func NewForgeIndexService(forgeIndexRepository sharedrepositories.ForgeIndexRepository,
	settings ForgeIndexSettings, logger *slog.Logger) ForgeIndexService

// ForgeFolderPathFromProjectRoot: see R06.3. Pure; uses path/filepath and path only.
func ForgeFolderPathFromProjectRoot(absoluteProjectDirectory string, absoluteForgeDirectory string) string

// IndexPointsForPhase: see R06.2 and the table below. Pure.
func IndexPointsForPhase(phase sharedmodels.ProjectPhase, forgeFolderPath string) []sharedmodels.ForgeIndexPoint
```
The three methods are the three feature functions. Each reads as numbered steps, one call per step, with helpers below it in the same file:

```go
// CreateForgeIndex: 1. keep an existing file (exists → return kept)  2. build the index (mapper)
//                   3. save it  4. log and return written with LineCount
// AddIndexPointsForPhase: 1. find this phase's points (none → return)  2. load the index (missing → return)
//                   3. merge the points (R12.1, R12.2; nothing changed → return)  4. save  5. log at info
// ReadForgeIndexText: 1. read the text  2. missing → ""  3. other error → ErrReadingForgeIndex
```
Helpers (unexported, below the methods): `mergeIndexPoints(existing, added) (merged []ForgeIndexPoint, changed bool)`,
`countIndexLines(index) int` (`strings.Count(TextBeforeBlock, "\n")` + 3 for markers and heading + `len(Points)` + `strings.Count(TextAfterBlock, "\n")`, valid because the init text ends in `\n`), and one small function per phase for the table (the switch sits in `IndexPointsForPhase`). Each helper stays within 40 lines. Log messages are named constants. The service has no
`_guards.go` file: every branch is a "do nothing" result, and the one error branch is a typed error from `sharederrors`.

```go
// internal/mappers/sharedmappers/forge_index_mapper.go
package sharedmappers

// ToNewForgeIndex builds the index of a new project: the filled header, then a Forge block with one point.
func ToNewForgeIndex(projectName string, goal string, forgeFolderPath string) sharedmodels.ForgeIndex
// Result: TextBeforeBlock = header with tokens filled; HasForgeBlock = true;
//         Points = [{Path: path.Join(forgeFolderPath, "state.json"), Description: "phases and gates of this project."}];
//         TextAfterBlock = "".
```
Unexported constants in the mapper file: the three token strings (S02 fixes their text), `emptyGoalPlaceholder`,
`initPointFileName = "state.json"`, `initPointDescription`. Goal line: `strings.TrimSpace(goal)`; blank → the
placeholder; else replace `\r\n`, `\n`, `\r` (in this order) by one space each. The mapper imports `internal/assets`
(an embedded string, no I/O, allowed by the `pure-packages-do-no-io` rule). The name is used as given: the request has already
checked `[a-z0-9-]` (`internal/requests/init_project_request.go:11-12`).

**Index points per phase** (`<f>` = `forgeFolderPath`; join with `path.Join`; a name that ends in `/` keeps its `/`). Descriptions end in a
period, so the init point matches `05-architecture.md` byte for byte (OQ1). This table is `05-architecture.md`
"Index points per phase" in final wording; the init row is built by the mapper.

| Phase | Path | Description |
|---|---|---|
| intake | `<f>/intent.yaml` | the signed Intent Contract: goal, limits, success criteria. |
| research | `<f>/research/brief.md` | research summary. |
| research | `<f>/research/claims.jsonl` | cited facts. |
| research | `<f>/research/gaps.json` | gaps between good practice and the request, with decisions. |
| design | `<f>/spec.yaml` | the Workflow Spec, source of truth for the build. |
| design | `<f>/traceability.json` | success criteria → nodes and tests. |
| design | `<f>/data_handling.json` | where the workflow sends data. |
| build | `src/nodes/<id>/body.ts` | node code; node changes go here. (literal `<id>`) |
| build | `prompts/` | prompts of the LLM nodes. |
| build | `src/` | the compiled workflow. |
| verify | `<f>/reports/` | verify reports, one per run. |
| simulate | `<f>/sim/` | simulated runs and their ledgers. |
| deploy | `<f>/deploy/deployment.json` | where and how the workflow runs. |
| deploy | `<f>/versions/live.json` | the live version. |

The three build paths do not use `<f>`: they sit in the project store (`06-context.md` "Phases"). With the init
point that is 15 points, so Forge's block is at most 18 lines and a fully grown file has 29 lines.

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| — (no command in this spec) | — | — | — | `ErrWritingForgeIndex` 1 and `ErrReadingForgeIndex` 1, raised here, mapped by S04 and S05. Refinement of `06-contracts.md`: `ErrReadingForgeIndex` also comes from `AddIndexPointsForPhase`, where the phase decorator logs it |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/mappers/sharedmappers/forge_index_mapper.go | new | mapper | `ToNewForgeIndex`, goal line helper, constants | internal/mappers/sharedmappers/project_mapper.go:17-36 (`ToNewProjectState`) |
| 2 | internal/mappers/sharedmappers/forge_index_mapper_test.go | new | test | T01–T06 | internal/mappers/sharedmappers/project_mapper_test.go |
| 3 | internal/services/shared/forge_index_service.go | new | service | interface, settings, constructor, 3 feature functions, 2 pure exported functions, helpers, phase table | internal/services/shared/project_service.go:15-57 |
| 4 | internal/services/shared/forge_index_service_test.go | new | test | T07–T27 | internal/services/shared/phase_service_test.go:1-60 (real repository on a memory store); failing store `internal/testutil/testutil.go:33` |

No other file changes: no `app.go`, no `project_mapper.go`, no model, no error, no decorator. Row 1 is first so
the service test can use the mapper. Tests use the real S02 repository on `storage.NewMemoryFileStore()`. The
read-only, write-only and exists-only failures of T14, T22 and T26 use a small store type declared in the test file that wraps a
memory store and fails one method. A `writeCountingFileStore` there lets T10, T12, T15, T16 and T19 count writes. Lint
(`.golangci.yml`): `funlen` 60, `gocognit` 15, `nestif` 4, `gocyclo` 10. The `switch` of the phase table therefore calls one
small function per phase.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | empty goal, goal of spaces or only line breaks | placeholder line (R05.3); file still 15 lines |
| E02 | 500-character goal | one line, uncut; file 15 lines (R11.1) |
| E03 | goal with `\r\n`, `\n`, `\r` inside, and with leading/trailing breaks | edges trimmed, each inner break → one space; two breaks in a row give two spaces (OQ2) |
| E04 | goal or project name contains `{{forge_folder}}` or `{{goal}}` | written literally, not expanded (single-pass replace) |
| E05 | goal is exactly a marker line (`<!-- forge:index:end -->`) | the header lies above the block, so the real block is still the one found by S02 R12.5 after the next phase adds points |
| E06 | FORGE.md exists at init (even empty) | kept, `kept`, no write (D03) |
| E07 | `ForgeIndexExists` fails at init | `ErrWritingForgeIndex`, nothing written |
| E08 | save fails at init (disk full) | `ErrWritingForgeIndex` exit 1, cause `testutil.ErrDiskFull` reachable |
| E09 | FORGE.md missing when a phase completes | nil, nothing written, no file created (D19) |
| E10 | the same phase completes twice (a re-run) | no duplicate, second call writes nothing (R12.2) |
| E11 | a block line for the same path has an edited description | replaced in place, position kept (R12.1) |
| E12 | user-created file without a block, with or without a final newline | block appended with only this phase's points (R12.4) |
| E13 | user lines above and below the block, CRLF text, unicode | kept byte for byte (R12.3) |
| E14 | the user added their own point lines inside the block | they are valid point lines, so they stay; the service neither caps nor drops them (D07) |
| E15 | monitor phase or an unknown phase name | no read, no write, nil (R12.5) |
| E16 | 300-line FORGE.md | passes through unchanged apart from the block (R07.1) |
| E17 | forge dir outside the project root | absolute path with `/` separators in points (R06.3) |
| E18 | forge dir equals the project root | `.` → `state.json`, `reports/` without a prefix (R06.3) |
| E19 | project folder `/a/b` and forge folder `/a/bc/.forge` | outside: a prefix test on strings would wrongly say inside; `filepath.Rel` gives `../bc/.forge` → absolute |
| E20 | forge folder path with a trailing slash, or blank, from the caller | blank → `.forge`, then `path.Clean` (R06.1); no `//` in a point or the header; a test passes `ForgeIndexSettings{}` and `.forge/` |
| E21 | read fails (not a missing file) in `AddIndexPointsForPhase` | `ErrReadingForgeIndex`, file untouched, nothing logged here |
| E22 | `ReadForgeIndexText` on a missing, empty or non-empty file | `""` nil; `""` nil; the text |
| E23 | a forge folder name starting with dots, `..cache` inside the root | inside (`..cache`, not `..` or `../`) |
| E24 | FORGE.md removed between the phase and the load | the load gives `fs.ErrNotExist`: nil, nothing written (D19) |
| E25 | forge folder given with a trailing slash or as `.` | the header line reads `.forge/` once, not `.forge//`; for `.` it reads `./` (OQ8) |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R05 | unit | TestToNewForgeIndexPutsTheGoalOnTheLineUnderGoal | internal/mappers/sharedmappers/forge_index_mapper_test.go | goal text is the line after `## Goal` |
| T02 | R05 | unit | TestToNewForgeIndexWritesLineBreaksInTheGoalAsSpaces | internal/mappers/sharedmappers/forge_index_mapper_test.go | table of E03: edges trimmed, each break one space, no collapse, no cut of a 500-char goal (E02) |
| T03 | R05 | unit | TestToNewForgeIndexUsesThePlaceholderForAnEmptyGoal | internal/mappers/sharedmappers/forge_index_mapper_test.go | E01: empty, spaces, only breaks → the exact placeholder line |
| T04 | R06 | unit | TestToNewForgeIndexFillsTheForgeFolderAndTheInitPoint | internal/mappers/sharedmappers/forge_index_mapper_test.go | `.forge`, `.forge/` and blank (E20, E25: same header and point as `.forge`), `.` (E18) and an absolute path in the header line and in the `state.json` point; `HasForgeBlock` true, one point, empty `TextAfterBlock` |
| T05 | R06 | unit | TestToNewForgeIndexDoesNotExpandTokensTypedInTheGoal | internal/mappers/sharedmappers/forge_index_mapper_test.go | E04 |
| T06 | R11 | unit | TestToNewForgeIndexTextBeforeBlockHasElevenLines | internal/mappers/sharedmappers/forge_index_mapper_test.go | 11 lines for empty, short and 500-char goals, so the file is 11 + 3 + 1 = 15 |
| T07 | R06 | unit | TestForgeFolderPathFromProjectRoot | internal/services/shared/forge_index_service_test.go | table: inside, same folder, outside, `/a/b` vs `/a/bc/.forge`, `..cache`, blank, Rel error (E17–E19, E23) |
| T08 | R06 | unit | TestIndexPointsForPhaseListsTheFixedPoints | internal/services/shared/forge_index_service_test.go | exact points and order for the 7 phases with `.forge` and with a custom folder (E20); empty non-nil slice for monitor and an unknown name |
| T09 | R06, R07 | unit | TestIndexPointsNeverNameAPathAnAgentMayNotRead | internal/services/shared/forge_index_service_test.go | D24 for every phase and 3 folder paths; total points of all phases + init is 15 or fewer |
| T10 | R04, R11 | unit | TestCreateForgeIndexWritesTheFifteenLineInitFile | internal/services/shared/forge_index_service_test.go | name `demo`, goal `post to X`, with settings `.forge`, `.forge/` and `ForgeIndexSettings{}` (E20): file equals the 05 template byte for byte; result `written`, `LineCount` 15, `Path` ends in `FORGE.md`; one `WriteFile` seen by the counting store |
| T11 | R11, R05 | unit | TestCreateForgeIndexAlwaysWritesFifteenLines | internal/services/shared/forge_index_service_test.go | empty, short, 500-char and break-filled goals → 15 lines each and `LineCount` 15 (E01–E03) |
| T12 | R04 | unit | TestCreateForgeIndexKeepsAnExistingFile | internal/services/shared/forge_index_service_test.go | E06: bytes unchanged (empty file and a file with text), `kept`, `LineCount` 0, counting store saw zero writes |
| T13 | R04 | unit | TestCreateForgeIndexReturnsWritingErrorWhenSaveFails | internal/services/shared/forge_index_service_test.go | E08: `*ErrWritingForgeIndex`, exit 1, `errors.Is(err, testutil.ErrDiskFull)`, `Path` set |
| T14 | R04 | unit | TestCreateForgeIndexReturnsWritingErrorWhenTheExistsCheckFails | internal/services/shared/forge_index_service_test.go | E07, nothing written |
| T15 | R12 | unit | TestAddIndexPointsForPhaseAddsThePhasePointsAfterTheInitPoint | internal/services/shared/forge_index_service_test.go | after init, `research` → block lists state.json then the three research points in table order; one `WriteFile` |
| T16 | R12 | unit | TestAddIndexPointsForPhaseTwiceChangesNothing | internal/services/shared/forge_index_service_test.go | E10: same bytes, one point per path, second call made zero writes (R12.2) |
| T17 | R12 | unit | TestAddIndexPointsForPhaseReplacesAPointInPlace | internal/services/shared/forge_index_service_test.go | E11: a pre-edited description is replaced, position kept, no duplicate |
| T18 | R12 | unit | TestAddIndexPointsForPhaseKeepsUserTextByteForByte | internal/services/shared/forge_index_service_test.go | E13, E14: CRLF and unicode text above and below the block, user point lines stay |
| T19 | R12 | unit | TestAddIndexPointsForPhaseDoesNothingWithoutAFile | internal/services/shared/forge_index_service_test.go | E09: nil, store still has no FORGE.md, zero writes |
| T20 | R12 | unit | TestAddIndexPointsForPhaseAppendsABlockToAUserFile | internal/services/shared/forge_index_service_test.go | E12: with and without a final newline; block holds only the phase's points, one blank line before it |
| T21 | R12 | unit | TestAddIndexPointsForPhaseSkipsPhasesWithoutPoints | internal/services/shared/forge_index_service_test.go | E15: monitor and an unknown name → nil with `testutil.FailingFileStore` (its reads and writes fail), so any read or write would surface as an error |
| T22 | R12 | unit | TestAddIndexPointsForPhaseReturnsTypedErrors | internal/services/shared/forge_index_service_test.go | E21, E24: read failure → `ErrReadingForgeIndex`; write failure → `ErrWritingForgeIndex`; a missing file at load → nil; old file untouched |
| T23 | R07 | unit | TestForgeBlockAfterEveryPhaseHasAtMostEighteenLines | internal/services/shared/forge_index_service_test.go | init + 7 phases: block is 18 lines, the file 29 lines, each path once |
| T24 | R07 | unit | TestAddIndexPointsForPhaseDoesNotCutALongFile | internal/services/shared/forge_index_service_test.go | E16: 300 user lines all kept after a phase adds its points; `ReadForgeIndexText` returns all of them |
| T25 | R04 | unit | TestReadForgeIndexTextReturnsTheTextOrEmpty | internal/services/shared/forge_index_service_test.go | E22: text, empty file, missing file → `""` and nil |
| T26 | R04 | unit | TestReadForgeIndexTextReturnsReadingErrorOnOtherFailures | internal/services/shared/forge_index_service_test.go | `ErrReadingForgeIndex`, exit 1, cause kept |
| T27 | R12, R05 | unit | TestInitFileWithAMarkerLookingGoalStillGrowsOneBlock | internal/services/shared/forge_index_service_test.go | E05: goal `<!-- forge:index:end -->` and `<!-- forge:index:start -->`; after `intake` the points are in the real block, the header is unchanged |

## 8. Out of scope
- Calling `CreateForgeIndex` from `InitProject`, the init output lines and the DTO: S04.
- The phase decorator, the prompt decorator, `<project_index>` inlining and its tag neutralising, the profile-name check (D21, D22): S05.
- Building the service and the repository in `app.go`: S04 and S06. Passing `ForgeFolderPathFromProjectRoot` the two
  absolute folders at wiring time: S06 (`addProjectServices`, `05-architecture.md` Risks 5).
- Rendering, parsing and writing FORGE.md bytes, markers, separators: S02. The service never builds text itself except
  through the mapper.
- What the phase decorator does with an error (log and return nil): S05 (D18).
- Removing index points, or pointing to files that exist only in some projects (for example a custom build output folder): never removed (D17).
- Asserting log lines in tests: logs go to a discarded logger, as in the other services.
- A `FORGE_DIR` the user points at `evals` or another denied path: its points would sit there (R06.4 covers the fixed names only).
- Two Forge processes writing FORGE.md at once: phase methods run one at a time (`phase_service.go:17-18`); a user saving between the
  load and the save of `AddIndexPointsForPhase` can lose that edit (`05-architecture.md` Risks 7).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| OQ1 | `05-architecture.md` writes the init description with a final period but the phase table without one | Every description ends in a period, so the init file is byte for byte the 15-line template (R06.1, R11.1). The table above is in that form |
| OQ2 | Several line breaks in a row in the goal: collapse them? | No. Each break is one space after the edges are trimmed (D16 says breaks become spaces and nothing is cut) |
| OQ3 | `LineCount` when the file is kept | 0. S04 prints `FORGE.md: kept your existing file` and never reads it (D25) |
| OQ4 | A point whose path is already listed: replace in place or move to the end? Rewrite when nothing changed? | Replace in place (`05-architecture.md`: "an existing line for the path is replaced"); a call that changes nothing writes nothing (R12.2), so a phase re-run does not reformat a user's file |
| OQ5 | A user-made FORGE.md has no block: does the new block also list `state.json`? | No, only the completed phase's points (D19 and `05-architecture.md` interface comment: "one is appended at the end of the file") |
| OQ6 | Forge folder path edge cases the decision D20 leaves open | Blank → `.forge`; same folder as the project root → `.`; a failed `filepath.Rel` → the absolute path (R06.3) |
| OQ7 | Which typed error for a failed `ForgeIndexExists` | Only `CreateForgeIndex` calls it, a write-side step, so `ErrWritingForgeIndex` (R04.3) |
| OQ8 | The header line "never hand-edit `<folder>/`" when the forge folder is the project root | It reads `./`; accepted, since FORGE_DIR equal to the project root is unusual |
| OQ9 | No `forge_index_service_guards.go`, though `errors-and-validation.md` puts business rules in a guards file | None, because the Owns cell lists no guards file and every branch is a "do nothing" result (D03, D19), not an error guard |
| OQ10 | Does the service log phase-path errors? | No; they are returned typed and the decorator logs once at warn, as `06-contracts.md` says (D18) |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/mappers/sharedmappers/... ./internal/services/shared/...
make lint
make verify
```
