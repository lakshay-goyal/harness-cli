# S04 · forge init: git init and FORGE.md

- **Feature:** 004-forge-md-index · **Tier:** deep · **Wave:** 3 · **Depends on:** S01 (GitRunner, FakeGitRunner), S03 (ForgeIndexService); S06 builds on this spec
- **Requirements covered:** R01, R02, R03, R04, R05, R10
- **Amended after the RFC gate:** D92 replaces D30 (no translated-message skip cause, D67); `App.ForgeIndexService` notes follow S06 D94 and D98
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.

## 1. Problem
`forge init` only saves `.forge/state.json` and prints one line (`internal/services/shared/project_service.go:43-57`,
`internal/cli/sharedcommands/init_command.go:34-41`). It never puts the folder under git and never writes FORGE.md,
although S01 built a git runner and S03 a FORGE.md service for exactly that. This spec adds both steps to the one
feature function `InitProject`, in the order of D15, and changes init's output to three lines (D25). It also builds
the git runner and the FORGE.md service in `app.go`, passes the context from `forge init` and `forge new`, and moves
every test that calls `InitProject` or `NewProjectService` to the new shape. The two decorators that grow and inline
FORGE.md after init are S05 and S06.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01.1 | WHEN `InitProject(ctx, request)` runs for a new project and `GitRunner.IsInsideRepository(ctx, projectDirectory)` returns false THE SYSTEM SHALL call `GitRunner.InitRepository(ctx, projectDirectory)` once and return `Git: GitSetupResult{Status: GitInitialized, Directory: projectDirectory}`. |
| R01.2 | THE SYSTEM SHALL run the steps of `InitProject` in this order: guard (no `state.json`), git, cancel check, FORGE.md, `state.json` (D15). The git step SHALL finish before FORGE.md is checked or written, and `state.json` SHALL be saved last. |
| R01.5 | IF `ctx` is done (`ctx.Err() != nil`, for example Ctrl-C) when the git step returns THEN THE SYSTEM SHALL return `*sharederrors.ErrProjectInitCancelled` (exit 10, `project_init_cancelled`) without checking or writing FORGE.md and without saving `state.json`, so `forge init` can simply run again (D61). A git call's own 10 s timeout does not end `ctx` and stays a skip (R03.1). |
| R01.3 | WHEN `forge init` runs THE SYSTEM SHALL pass `command.Context()` to `InitProject`. WHEN `forge new` creates a missing project THE SYSTEM SHALL pass the run's `ctx` to `InitProject` and ignore the outcome (D23). |
| R01.4 | WHEN the App is built THE SYSTEM SHALL build one `GitRunner` over a `processadapters.NewProcessRunner()` and one `ForgeIndexService` over `builtRepositories.forgeIndexRepository` (on `App.ProjectFileStore`) inside `addProjectServices`, give `NewProjectService` the absolute project folder, and set `App.ForgeIndexService`. IF either folder cannot be made absolute THEN building the App SHALL fail with `ErrBuildingApplication` for that folder's environment variable. |
| R02.1 | WHEN `IsInsideRepository` returns true (the folder or a parent is a repository, D02) THE SYSTEM SHALL NOT call `InitRepository` and SHALL return `Git: GitSetupResult{Status: GitAlreadyRepository, Directory: projectDirectory}`. |
| R02.2 | IF `state.json` already exists, or the check for it fails THEN THE SYSTEM SHALL return the guard's error (exit 4, or `ErrLoadingProject`) without calling the git runner and without checking or writing FORGE.md. |
| R03.1 | IF `IsInsideRepository` or `InitRepository` returns any error (git missing, the 10 s timeout, a cancelled context (then R01.5 applies right after), `*sharederrors.ErrGitCommandFailed`, `*sharederrors.ErrInvalidInput`, or any answer that is neither of the two known ones, D12) THEN THE SYSTEM SHALL log it once at warn level with the attributes `directory` (the project folder) and `error`, return `Git: GitSetupResult{Status: GitSkipped, Directory: projectDirectory, Warning: <reason>}`, and go on with FORGE.md and `state.json` unless R01.5 applies; init SHALL then exit 0 (D01). |
| R03.2 | WHEN git is skipped THE SYSTEM SHALL set `Warning` to the first line of the error text (cut at the first `\n` or `\r`), trimmed, then with every other control character (below U+0020, and U+007F) replaced by `?` (the rule of S01's `ErrGitCommandFailed.Error()`), cut to at most 200 characters (never inside a character), and trimmed again; a blank result SHALL be `unknown error`. |
| R04.1 | WHEN the git step is done THE SYSTEM SHALL call `ForgeIndexService.CreateForgeIndex(request.Name, request.Goal)` once and put its result in `ProjectInitOutcome.ForgeIndex` (a kept user file gives `ForgeIndexKept`, D03). |
| R04.2 | IF `CreateForgeIndex` returns an error THEN THE SYSTEM SHALL return that error unchanged (`*sharederrors.ErrWritingForgeIndex`, exit 1, already logged by S03), SHALL NOT save `state.json`, and SHALL leave the git result in place, so `forge init` can run again (D15). |
| R04.3 | IF saving `state.json` fails THEN THE SYSTEM SHALL log and return `*sharederrors.ErrSavingProject` as today; the FORGE.md just written stays, and the next `forge init` reports it as kept (D03, D15). |
| R04.4 | WHEN the App runs `forge init` THE SYSTEM SHALL write FORGE.md into `App.ProjectFileStore` only and `state.json` into the forge store only; FORGE.md's `state.json` point SHALL use `shared.ForgeFolderPathFromProjectRoot(<absolute project folder>, <absolute forge folder>)` (D20). |
| R05.1 | THE SYSTEM SHALL pass the request's name and goal to `CreateForgeIndex` exactly as given (no trimming here), so the goal line and the empty-goal placeholder are S03's (D04, D16). |
| R10.1 | WHEN `forge init` succeeds THE SYSTEM SHALL print exactly three lines on stdout: `Created forge project "<name>" (phase: <phase>)`; then `Git: initialized a new repository in <absolute project dir>` or `Git: already inside a repository, left alone` or `Warning: git skipped (<reason>); run "git init" yourself`; then `FORGE.md: written (<n> lines)` or `FORGE.md: kept your existing file` (D25). Nothing about git or FORGE.md SHALL go to the command's stderr; the skip reaches stderr only through the warn log. |
| R10.2 | WHEN `forge new` creates a project THE SYSTEM SHALL print nothing new: its output stays as today (D23); a git skip appears only in the warn log. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Git missing or failing → warn, skip git, finish init (exit 0) | 03-answers.json Q01 / decisions.md D01 |
| D02 | Inside any repository, parent included → no `git init` | 03-answers.json Q02 / decisions.md D02 |
| D03 | Existing FORGE.md at init → kept untouched, said so | 03-answers.json Q03 / decisions.md D03 |
| D04 | Empty goal → placeholder line (S03 builds it) | 03-answers.json Q04 / decisions.md D04 |
| D10 | No first commit; init only runs `git init` | 03-answers.json Q09 / decisions.md D10 |
| D12 | Only "exit 0 + `true`" and "`not a git repository`" are answers; anything else is an error, so git is skipped | decisions.md D12 |
| D15 | Order guard → git → FORGE.md → `state.json`; `state.json` is the "initialized" marker | decisions.md D15 |
| D16 | Init FORGE.md is 15 lines | decisions.md D16 |
| D18 | A FORGE.md write failure at init is a typed error, exit 1 | decisions.md D18 |
| D20 | FORGE.md paths are seen from the project root | decisions.md D20 |
| D23 | `forge new` runs git and FORGE.md through `InitProject`; its output does not change | decisions.md D23, `internal/services/pipeline/pipeline_service.go:283` |
| D25 | The three init lines and their wording; the skip is also logged at warn | decisions.md D25, `06-contracts.md` "Commands & flags" |
| D26 | Tests that run `init` through the App set `Config.ProjectDirectory` to `t.TempDir()`; unit tests use a fake GitRunner | decisions.md D26 |
| D27 | `ToNewForgeIndex` is S03's (`forge_index_mapper.go`); this spec adds only `ToProjectInitDTO` to `project_mapper.go` | decisions.md D27 |
| D92 | The git runner runs both git calls with `LC_ALL=C` (S01 R04, D34), so "not a git repository" is English on any system language and a translated message is no longer an expected skip cause. This replaces D30. Nothing in this spec sets a locale: it only reads the runner's answer | decisions.md D92, D34 (S01 R04) |
| D31 | The printed reason is one line of at most 200 characters | decisions.md D31 |
| D50 | `CreateForgeIndex` logs its own write error at error level, so `InitProject` does not log it again; `LineCount` is 0 for a kept file | decisions.md D50 (OQ3, OQ7, OQ10) |
| D60–D66 | This spec's open-question defaults (section 9) | default (recorded in decisions.md) |
| D67 | Amendment record (not an open question): how this spec follows D92 and S06 | decisions.md D67 (D92, D91, S06 D94, D98) |
| D91, D94, D98 | S06's update-candidate wiring and PhaseService wrap move; S04 builds PhaseService unwrapped and changes nothing for them | decisions.md D91, D94, D98 |
| — | Ctrl-C ends a command with its cancelled error, exit 10, and a cancelled `forge new` leaves no project behind; init follows both | `internal/cli/execute.go:38-39`, `internal/services/pipeline/pipeline_service.go:270-271` |
| — | Hot spots: in wave 3 only S04 edits `app.go` (ProjectService, GitRunner, ForgeIndexService) and `cli_test.go`; S06 later wraps ProfileService and, for the live App only, PhaseService in `wrapPhaseServiceToGrowForgeIndex` (D98, replacing D80's planned place in `addProjectServices`); S04 builds PhaseService unwrapped | ADR 0006, 08-workflow.md |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. It matches `05-architecture.md`
"Interfaces" and `06-contracts.md`; S01 section 4 (`GitRunner`, `FakeGitRunner`, `ErrGitCommandFailed`), S02 section 4
(`ForgeIndexWriteResult`, `ForgeIndexWritten`, `ForgeIndexKept`, `NewForgeIndexRepository`, `ErrWritingForgeIndex`) and S03
section 4 (`ForgeIndexService`, `ForgeIndexSettings`, `NewForgeIndexService`, `ForgeFolderPathFromProjectRoot`) are used
exactly as written there and not repeated. **Refinement of `06-contracts.md`:** adds `ErrProjectInitCancelled` (exit 10,
`project_init_cancelled`) and exit 10 to `forge init` and `forge new` (D61); exit code 10 already exists, so no new exit code.

```go
// internal/models/sharedmodels/project_init_outcome.go
package sharedmodels

// GitInitialized, GitAlreadyRepository and GitSkipped are the values of GitSetupResult.Status.
const (
	GitInitialized       = "initialized"
	GitAlreadyRepository = "already_repository"
	GitSkipped           = "skipped"
)

// GitSetupResult says what forge init did about git.
type GitSetupResult struct {
	Status    string // GitInitialized | GitAlreadyRepository | GitSkipped
	Directory string // the absolute project folder git was asked about (set for every status)
	Warning   string // the one-line reason; set only when Status is GitSkipped
}

// ProjectInitOutcome is everything forge init did (shape of designmodels.DesignOutcome).
type ProjectInitOutcome struct {
	State      *ProjectState
	Git        GitSetupResult
	ForgeIndex ForgeIndexWriteResult
}
```

```go
// internal/services/shared/project_service.go (changed)
package shared

// ProjectService creates a project and reads its status.
type ProjectService interface {
	// InitProject puts the folder under git, writes FORGE.md and saves state.json, in that order (D15).
	InitProject(ctx context.Context, request requests.InitProjectRequest) (sharedmodels.ProjectInitOutcome, error)
	GetProjectStatus() (*sharedmodels.ProjectState, error) // unchanged
}

// NewProjectService is the factory. projectDirectory is the absolute project folder that git is run in.
func NewProjectService(projectRepository sharedrepositories.ProjectRepository, forgeIndexService ForgeIndexService,
	gitRunner processadapters.GitRunner, projectDirectory string, logger *slog.Logger, currentTime func() time.Time) ProjectService

// struct projectService gains: forgeIndexService ForgeIndexService; gitRunner processadapters.GitRunner; projectDirectory string.

const maxGitSkipReasonLength = 200          // characters of the printed reason (D31)
const gitSkipControlCharacterReplacement = "?" // replaces control characters in the reason (R03.2)
const unknownGitSkipReason = "unknown error" // reason when the error text is blank (D62)
```
`InitProject` reads as one story; helpers sit below it in the same file, in the order it calls them:
```go
// 1. A folder holds one project: stop before git or FORGE.md.   service.guardProjectDoesNotExist()
// 2. Make sure the folder is under git; never an error (D01).   gitResult := service.makeSureFolderIsGitRepository(ctx)
//    Stop when the user cancelled meanwhile (D61).              service.guardInitNotCancelled(ctx) → ErrProjectInitCancelled
// 3. Write FORGE.md, or keep the user's (D03).                  forgeIndexResult, err := service.forgeIndexService.CreateForgeIndex(request.Name, request.Goal)
//                                                               err → return ProjectInitOutcome{}, err (unchanged, not logged again)
// 4. Save state.json last: it marks the project initialized.    ToNewProjectState → SaveProjectState → on error log + NewErrSavingProject
// 5. Log "project initialized" (info) with project, git status and FORGE.md status; return the outcome.
//
// makeSureFolderIsGitRepository(ctx) sharedmodels.GitSetupResult  — IsInsideRepository; error → skippedGitResult;
//     true → already_repository; InitRepository; error → skippedGitResult; else initialized.
// skippedGitResult(err error) sharedmodels.GitSetupResult         — logs once at warn ("git skipped", "directory", "error"),
//     returns GitSkipped with Warning = gitSkipReason(err).
// gitSkipReason(err error) string                                 — R03.2: first line, trim, control characters → "?",
//     cut to ≤ 200 runes, trim again, blank → unknownGitSkipReason.
```

```go
// internal/services/shared/project_service_guards.go (added)
// guardInitNotCancelled returns ErrProjectInitCancelled when ctx is done, so nothing is written after Ctrl-C (D61).
func (service *projectService) guardInitNotCancelled(ctx context.Context) error

// internal/apperrors/sharederrors/project_errors.go (added; shape of ErrPolicyCheckCancelled, policy_errors.go:54-70)
// ErrProjectInitCancelled means the user cancelled forge init after the git step; nothing else was written.
type ErrProjectInitCancelled struct {
	Err error // ctx.Err()
}
func NewErrProjectInitCancelled(err error) error // returns *ErrProjectInitCancelled
// Error(): "project creation cancelled after the git step; nothing else was written: <Err>" · Unwrap() = Err · ExitCode() = ExitCodeCancelled (10) · ErrorCode() = "project_init_cancelled"
```
On every error return the outcome is the zero `ProjectInitOutcome{}`. Guards: the existing `guardProjectDoesNotExist`
(`project_service_guards.go:6-16`) and the new `guardInitNotCancelled`; the git branches are results, not errors.

```go
// internal/dtos/shareddtos/project_init_dto.go
package shareddtos

// ProjectInitDTO is what forge init prints: the created line's fields and one ready line each for git and FORGE.md.
type ProjectInitDTO struct {
	Name           string
	Phase          string
	GitLine        string
	ForgeIndexLine string
}

// internal/mappers/sharedmappers/project_mapper.go (added)
// ToProjectInitDTO turns the init outcome into the three printed lines' contents. A nil State gives an empty Name and Phase.
func ToProjectInitDTO(outcome sharedmodels.ProjectInitOutcome) shareddtos.ProjectInitDTO
// GitLine:        GitInitialized       → "Git: initialized a new repository in <Directory>"
//                 GitAlreadyRepository → "Git: already inside a repository, left alone"
//                 any other status     → `Warning: git skipped (<Warning>); run "git init" yourself`
// ForgeIndexLine: ForgeIndexKept       → "FORGE.md: kept your existing file"
//                 any other status     → "FORGE.md: written (<LineCount> lines)"
// The five texts are unexported named constants (format strings for the three with a value).
```

```go
// internal/cli/sharedcommands/init_command.go (changed body; constructor unchanged)
func NewInitCommand(projectService shared.ProjectService) *cobra.Command
// RunE: request.Validate() → outcome, err := projectService.InitProject(command.Context(), request)
//       → initDTO := sharedmappers.ToProjectInitDTO(outcome) → print three lines to command.OutOrStdout():
//       "Created forge project %q (phase: %s)\n", then initDTO.GitLine + "\n", then initDTO.ForgeIndexLine + "\n".

// internal/services/pipeline/pipeline_service.go:283 (changed)
// _, err := service.dependencies.ProjectService.InitProject(ctx, request)   // outcome ignored (D23)

// internal/app/app.go (changed)
// App gains: ForgeIndexService shared.ForgeIndexService // the project's FORGE.md service, built once in addProjectServices
func addProjectServices(application *App, builtRepositories repositorySet) error // was: no return value
// 1. projectDirectory, err := absoluteProjectDirectory(application.Config)   // new helper, shape of absoluteForgeDirectory (:730-736),
//                                                                             // error → NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)
// 2. forgeDirectory, err := absoluteForgeDirectory(application.Config)
// 3. application.ForgeIndexService = shared.NewForgeIndexService(
//        builtRepositories.forgeIndexRepository,   // repositorySet gains forgeIndexRepository =
//                                                  // sharedrepositories.NewForgeIndexRepository(projectFileStore) in newRepositorySet
//        shared.ForgeIndexSettings{ForgeFolderPath: shared.ForgeFolderPathFromProjectRoot(projectDirectory, forgeDirectory)},
//        application.Logger)
// 4. gitRunner := processadapters.NewGitRunner(processadapters.NewProcessRunner())   // its own runner (D63)
// 5. application.ProjectService = shared.NewProjectService(builtRepositories.projectRepository,
//        application.ForgeIndexService, gitRunner, projectDirectory, application.Logger, application.CurrentTime)
// 6. LoginService and PhaseService exactly as today; return nil.
func absoluteProjectDirectory(appConfig config.Config) (string, error)
// It is a third copy of filepath.Abs(Config.ProjectDirectory) (newToolGateSettings app.go:418, addUsePolicyService :580);
// merging them would edit app.go beyond the construction this spec may touch, so it is left to a later clean-up (D63).
// newApplication: `if err := addProjectServices(application, builtRepositories); err != nil { return nil, err }`
```

| command | args | flags | output (stdout) | exit codes |
|---|---|---|---|---|
| `forge init` (changed) | `<name>` | `--goal` | 3 lines (R10.1); example: `Created forge project "demo" (phase: intake)` / `Git: initialized a new repository in /home/me/demo` / `FORGE.md: written (15 lines)` | 0 ok, git problems included (D01) · 2 invalid input (no git, no FORGE.md) · 4 already initialized (nothing touched) · 10 cancelled after the git step (`project_init_cancelled`, D61) · 1 `ErrWritingForgeIndex` (`forge_index_write_failed`) or `ErrSavingProject` (`project_save_failed`) · 1 `ErrLoadingProject` as today |
| `forge new` (behaviour changed) | as today | as today | unchanged (D23) | as today, plus 1 when FORGE.md cannot be written while the project is created, and 10 (`ErrProjectInitCancelled`, passed through unchanged) when Ctrl-C comes during the git step |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/sharedmodels/project_init_outcome.go | new | model | `GitSetupResult`, `ProjectInitOutcome`, three status constants | internal/models/designmodels/design_variant.go:77 |
| 2 | internal/dtos/shareddtos/project_init_dto.go | new | dto | `ProjectInitDTO` | internal/dtos/shareddtos/project_status_dto.go |
| 3 | internal/mappers/sharedmappers/project_mapper.go | changed | mapper | `ToProjectInitDTO`, five line constants | same file, `ToProjectStatusDTO` (:39) |
| 4 | internal/mappers/sharedmappers/project_mapper_test.go | changed | test | T01 | same file |
| 5 | internal/apperrors/sharederrors/project_errors.go | changed | errors | `ErrProjectInitCancelled`, `NewErrProjectInitCancelled` | internal/apperrors/sharederrors/policy_errors.go:54-70 |
| 5a | internal/apperrors/sharederrors/project_errors_test.go | new | test | T23 | internal/apperrors/sharederrors/login_errors_test.go |
| 5b | internal/services/shared/project_service_guards.go | changed | service | `guardInitNotCancelled` | same file, `guardProjectDoesNotExist` |
| 5c | internal/services/shared/project_service.go | changed | service | interface, constructor, struct fields, `InitProject(ctx, …)` story, 3 helpers below it | 05-architecture.md "InitProject reads as one story" |
| 6 | internal/services/shared/project_service_test.go | changed | test | test fixture (forge store, separate project store, `testutil.FakeGitRunner`, `/test/project`); `existsFailingFileStore` (wraps a memory store, `FileExists` returns `testutil.ErrDiskFull`); a `cancellingGitRunner` (cancels the test's ctx inside `IsInsideRepository`); existing tests on the new signature; T02–T10, T24 | same file; internal/services/shared/phase_service_test.go |
| 7 | internal/cli/sharedcommands/init_command.go | changed | cli | pass `command.Context()`, map with `ToProjectInitDTO`, print 3 lines | same file |
| 8 | internal/cli/sharedcommands/init_command_test.go | new | test | T11–T15 with `clitest.RunCommand`; builder `newInitTestProjectService(forgeFileStore, projectFileStore storage.FileStore, gitRunner processadapters.GitRunner, projectDirectory string) shared.ProjectService` in this file; `contextRecordingGitRunner` for T15 | internal/cli/sharedcommands/status_command_test.go |
| 9 | internal/services/pipeline/pipeline_service.go | changed | service | `InitProject(ctx, request)` at :283 | — |
| 10 | internal/app/app.go | changed | wiring | `repositorySet.forgeIndexRepository` (built in `newRepositorySet`), `App.ForgeIndexService`, `addProjectServices` returns error and builds ForgeIndexService, GitRunner, ProjectService; `absoluteProjectDirectory` helper; `newApplication` checks the error | `absoluteForgeDirectory` (app.go:730-736) |
| 11 | internal/cli/cli_test.go | changed | test | `newTestApp` sets `ProjectDirectory: t.TempDir()` (D26); T16 (T32), T17 (T34); call sites :141, :1044-1045, :1266-1267 on the new shapes | same file |
| 12 | test call sites (D64 helper shape) | changed | test | `newTestProjectService` in `internal/cli/sharedcommands_helpers_copied_test.go:13-15`, `internal/cli/sharedcommands/command_test_helpers_test.go:52-55` (+ T29 expected stdout, T19 here), `intake/shared_helpers_copied_test.go:77-79`, `research/shared_helpers_copied_test.go:146-148`, `bench/shared_helpers_copied_test.go:86-88`, `deploy/shared_helpers_copied_test.go:64-66`; `InitProject(context.Background(), …)` at `sharedcommands/status_command_test.go:30`, `shared/phase_service_test.go:43`, `intake/…:36`, `research/…:40`, `bench/…:31`, `deploy/…:29`; `pipeline/pipeline_service_fakes_test.go:109,177,344-350` (fixture gains a `projectFileStore` memory store of its own and `gitRunner: &testutil.FakeGitRunner{InsideRepository: true}`, folder `/test/project`; the recording wrapper takes the new signature and records the ctx) and `bench/pipeline_helpers_copied_test.go:95,267-273` (same) | each helper by hand (`docs/architecture/overview.md:60-61`) |
| 13 | internal/services/pipeline/pipeline_service_test.go | changed | test | T18 (extend `TestRunNewInitsProjectOnlyWhenNoneExists`, :162) | same file |
| 14 | tests/e2e/wave_01_e2e_test.go | changed | test | T20: T07 (:133-157) now expects the missing project folder to be created with FORGE.md (D60) | same file |
| 15 | docs/architecture/overview.md (:63-81), docs/architecture/design-patterns.md (:14), docs/features/001-project-init/README.md (:9), docs/forge-explained.html (:332, :338, :507, :1144) | changed | docs | new `InitProject` / `NewProjectService` shape and the 3-line output | — |

Rows 4, 5, 5a, 5b, 13, 14 and 15 and the `app.go` work beyond "ProjectService constructor only" (repository, ForgeIndexService,
GitRunner, `App.ForgeIndexService`, the `addProjectServices` and `newApplication` signatures) widen the 08-workflow.md Owns
cell (D66); the `app.go` part is the construction the caller assigned to S04. Lint limits (`.golangci.yml`): `funlen` 60
for `InitProject`, 40 for the helpers; `addProjectServices` stays under 40 lines by using `absoluteProjectDirectory`.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | plain folder, git present | `git init` once, `Git: initialized a new repository in <dir>` |
| E02 | folder inside a parent repository | no `git init`, `already inside a repository` (D02) |
| E03 | git not installed (start error) | skipped, reason = the start error's first line, exit 0, warn log |
| E04 | `git init` fails (`ErrGitCommandFailed`, read-only folder) | skipped, `Warning: git skipped (git command failed: git init (exit 128): …)` cut to 200 characters |
| E05 | git answer unclear (neither exit 0 with `true` nor `not a git repository`, D12) | skipped with a warning. A translated message is not expected: the runner forces `LC_ALL=C` (D92) |
| E06 | a git call hits its own 10 s timeout | skipped with a warning, init goes on and exits 0 (D12) |
| E06b | Ctrl-C (ctx cancelled) during the git step | git result is a skip (logged), then `ErrProjectInitCancelled`, exit 10; no FORGE.md, no `state.json`; `forge init` can run again (D61) |
| E06c | Ctrl-C during the git step of `forge new` | the run ends with `ErrProjectInitCancelled` (exit 10) through `endPipelineRun` (`pipeline_service.go:167-168`), without the cancelled step event `stopWhenCancelled` emits (`:534-541`); aligning the two cancel paths of `forge new` is left open (S06 D89, OQ3), not part of 004 |
| E07 | error text of 300 characters, with `\n`, `\r\n`, a tab, an ESC sequence or multi-byte characters | one line, control characters as `?`, trimmed, at most 200 characters, no broken character (R03.2) |
| E08 | error with blank text | reason `unknown error` (D62) |
| E09 | `forge init` twice | second run exit 4; the fake git runner saw no call; FORGE.md bytes unchanged (R02.2) |
| E10 | the `state.json` check fails | `ErrLoadingProject`, no git call, FORGE.md not checked |
| E11 | invalid name | exit 2 from `Validate()` in the command, before the service: no git, no FORGE.md |
| E12 | FORGE.md already there (user file, even empty) | `FORGE.md: kept your existing file`, bytes unchanged, exit 0 |
| E13 | FORGE.md cannot be written (disk full) | exit 1 `ErrWritingForgeIndex`, no `state.json`, git result left as is; after the cause is gone `forge init` succeeds |
| E14 | `state.json` cannot be saved | exit 1 `ErrSavingProject`; FORGE.md stays; the next init prints `kept` |
| E15 | empty or multi-line goal | passed through unchanged; S03 writes the placeholder or one line; still `written (15 lines)` |
| E16 | project folder path with spaces | printed as is in the `Git: initialized` line |
| E17 | `FORGE_PROJECT_DIR` names a folder that does not exist | git cannot start there (skipped, warning); FORGE.md's write creates the folder (`local_file_store.go:44-49`); exit 0 (D60) |
| E18 | App test with `config.Config{}` | the project folder would be the package folder; `newTestApp` and T34 set `ProjectDirectory` to `t.TempDir()` (D26) |
| E19 | test helpers that pass one memory store | FORGE.md goes to the helper's own second memory store, so no other test sees a root file (Risk 3) |
| E20 | S63 candidate App | builds its own ProjectService and git runner but never calls `InitProject`, so git never runs there. After S06 D94 its `App.ForgeIndexService` is the live project's (read only), while its ProjectService keeps the candidate-folder service built here, so no FORGE.md is created |
| E21 | relative `FORGE_DIR` / `FORGE_PROJECT_DIR` | both made absolute in `addProjectServices`; the `state.json` point is relative to the project root (D20) |
| E22 | e2e run without git on PATH | the warn log reaches stderr; `TestInvalidCoreSettingDoesNotBreakVersion` (`wave_01_e2e_test.go:322-344`) expects empty stderr after init, so it needs git, and so does `make verify` (D65) |
| E23 | `TMPDIR` inside a git work tree (CI, a dotfiles repo) | real-git tests set `GIT_CEILING_DIRECTORIES` to the temp folder's parent (S01 D33 does not strip it) |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R10 | unit | TestToProjectInitDTOBuildsTheGitAndForgeIndexLines | internal/mappers/sharedmappers/project_mapper_test.go | table: 3 git statuses × written/kept → exact `GitLine` and `ForgeIndexLine`; Name, Phase from State; nil State gives empty Name and Phase |
| T02 | R01 | unit | TestInitProjectRunsGitInitWhenTheFolderIsNotARepository | internal/services/shared/project_service_test.go | fake outside → `InsideCheckDirectories` and `InitDirectories` are `[/test/project]`; outcome `initialized`, Directory set; `state.json` saved |
| T03 | R02 | unit | TestInitProjectLeavesAnExistingRepositoryAlone | internal/services/shared/project_service_test.go | fake inside → `InitDirectories` empty; outcome `already_repository` (E02) |
| T04 | R03 | unit | TestInitProjectSkipsGitWithAWarningWhenGitFails | internal/services/shared/project_service_test.go | table: inside-check start error, `ErrGitCommandFailed` from init, `context.Canceled` returned by the fake while the test's ctx stays live (so the error value alone does not stop init; T24 covers a done ctx), `ErrInvalidInput` → `skipped`, Warning = first line, nil error, FORGE.md and `state.json` both written; a logger on a buffer (`logger.NewWithWriter`, level warn) holds exactly one `git skipped` line with `directory=/test/project` and an `error=` attribute (E03–E06) |
| T05 | R03 | unit | TestInitProjectGitSkipReasonIsOneShortLine | internal/services/shared/project_service_test.go | table: 300 characters → 200; `a\nb` and `a\r\nb` → `a`; `a\tb\x1b[31m` → `a?b?[31m`; `abc\t` → `abc`; multi-byte text cut at a character; blank → `unknown error` (E07, E08) |
| T06 | R04, R05 | unit | TestInitProjectWritesForgeIndexIntoTheProjectStore | internal/services/shared/project_service_test.go | FORGE.md only in the project store, 15 lines, goal line `post to X`; `state.json` only in the forge store; outcome `written`, `LineCount` 15; empty goal gives the placeholder (E15) |
| T07 | R04 | unit | TestInitProjectKeepsAnExistingForgeIndex | internal/services/shared/project_service_test.go | pre-made FORGE.md (empty and with text) unchanged; outcome `kept` (E12) |
| T08 | R04, R01 | unit | TestInitProjectReturnsWritingErrorAndSavesNoStateWhenForgeIndexFails | internal/services/shared/project_service_test.go | project store `testutil.FailingFileStore` → `*ErrWritingForgeIndex`, exit 1, `errors.Is(err, testutil.ErrDiskFull)`, git already asked (order), no `state.json`; a second run on a working store succeeds (E13) |
| T09 | R04, R01 | unit | TestInitProjectReturnsSavingErrorAfterWritingForgeIndex | internal/services/shared/project_service_test.go | forge store `FailingFileStore` → `*ErrSavingProject`, FORGE.md already in the project store, git asked (order, R01.2); outcome is zero (E14) |
| T10 | R02 | unit | TestInitProjectTwiceTouchesNeitherGitNorForgeIndex | internal/services/shared/project_service_test.go | second call exit 4, fake saw one call set only, FORGE.md bytes unchanged; a forge store `existsFailingFileStore` (its `FileExists` fails; `testutil.FailingFileStore.FileExists` returns `(false, nil)`, `testutil.go:42`) gives `ErrLoadingProject` with no git call (E09, E10) |
| T11 | R10, R01 | command | TestInitCommandPrintsThreeLines | internal/cli/sharedcommands/init_command_test.go | table initialized / already / skipped × written / kept: exact stdout, exit 0, empty stderr (E16 with a folder `/my project`) |
| T12 | R03 | command | TestInitCommandExitsZeroWhenGitIsMissing | internal/cli/sharedcommands/init_command_test.go | fake inside-check error `exec: "git": executable file not found in $PATH` → line 2 `Warning: git skipped (exec: "git": executable file not found in $PATH); run "git init" yourself`, exit 0 |
| T13 | R04 | command | TestInitCommandExitsOneWhenForgeIndexCannotBeWritten | internal/cli/sharedcommands/init_command_test.go | failing project store → exit 1, stderr `Error: could not write FORGE.md …`, empty stdout, no `state.json` |
| T14 | R02 | command | TestInitCommandTwiceExitsFourAndTouchesNothing | internal/cli/sharedcommands/init_command_test.go | exit 4, fake git runner calls unchanged after the second run, FORGE.md unchanged |
| T15 | R01 | command | TestInitCommandPassesTheCommandContextToGit | internal/cli/sharedcommands/init_command_test.go | `command.SetContext(context.WithValue(…))`; a small context-recording GitRunner in the test file sees that value in both calls |
| T16 | R10 | command | TestInitCommandBuiltFromAServiceCreatesTheProject (T32, changed) | internal/cli/cli_test.go | exact stdout `Created forge project "demo" (phase: intake)\nGit: already inside a repository, left alone\nFORGE.md: written (15 lines)\n` with the D64 helper; `state.json` saved |
| T17 | R04, R01 | command | TestInitWritesStateIntoTheForgeStoreNotTheProjectStore (T34, changed) | internal/cli/cli_test.go | `t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(<tmp>))` (E23); App with `ForgeDirectory: <tmp>/.forge`, `ProjectDirectory: <tmp>`: project store lists exactly `FORGE.md`, holding ``- `.forge/state.json`: ``; `state.json` only in the forge store; `App.ForgeIndexService` not nil; line 2 is `Git: initialized a new repository in <tmp>` and `<tmp>/.git` exists when `exec.LookPath("git")` works, else it starts with `Warning: git skipped (` (E18, E21) |
| T18 | R01, R10 | unit | TestRunNewInitsProjectOnlyWhenNoneExists (changed) | internal/services/pipeline/pipeline_service_test.go | the recording wrapper sees the ctx given to the run (a context value); events and printed output as before; FORGE.md in the fixture's own project store (R10.2) |
| T19 | R10 | command | TestRunCommandForTestCapturesOutputAndExitCode (T29, changed) | internal/cli/sharedcommands/command_test_helpers_test.go | the success stdout is the three lines of T16 (name `demo`, no goal); stderr empty |
| T20 | R04, R03 | e2e | TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir (T07, changed) | tests/e2e/wave_01_e2e_test.go | `FORGE_PROJECT_DIR=<tmp>/missing`: exit 0, `.forge/state.json`, `<tmp>/missing/FORGE.md` exists, stdout has `FORGE.md: written (15 lines)` and a line starting `Warning: git skipped (` (E17, D60) |
| T21 | R01 | e2e (handed to wire-wave-3, S06) | TestInitMakesTheProjectFolderAGitRepository | tests/e2e/forge_md_e2e_test.go | real binary in a temp folder with `GIT_CEILING_DIRECTORIES` set: `.git` exists, stdout line 2 `Git: initialized a new repository in <dir>`; skips with a message when `exec.LookPath("git")` fails |
| T22 | R02 | e2e (handed to wire-wave-3, S06) | TestInitLeavesAnExistingRepositoryAlone | tests/e2e/forge_md_e2e_test.go | `git init` run first by the test; after `forge init` the `.git/HEAD` bytes are unchanged and line 2 is `Git: already inside a repository, left alone`; skips with a message without git |
| T23 | R01 | unit | TestErrProjectInitCancelledExposesCodesAndMessage | internal/apperrors/sharederrors/project_errors_test.go | exit 10, `project_init_cancelled`, `errors.Is(err, context.Canceled)`, message `project creation cancelled after the git step; nothing else was written: context canceled` |
| T24 | R01 | unit | TestInitProjectStopsWithCancelledErrorWhenCtxEndsDuringGit | internal/services/shared/project_service_test.go | `cancellingGitRunner` cancels the ctx: `*ErrProjectInitCancelled` exit 10, no FORGE.md, no `state.json`; a second run with a live ctx succeeds (E06b) |

R01.4's error path (a folder that cannot be made absolute) gets no row: `filepath.Abs` fails only when `os.Getwd` fails,
which a test cannot cause safely; `absoluteForgeDirectory` (app.go:730-736) has no test for the same reason. A `forge new`
cancel needs no new row: `createProjectWhenMissing` returns `InitProject`'s error unchanged (`pipeline_service.go:283-284`)
and T24 proves the error.

## 8. Out of scope
- The phase decorator, the prompt decorator and wiring them around PhaseService and ProfileService (S05, S06).
- Writing the new e2e file `tests/e2e/forge_md_e2e_test.go` (T21, T22 are handed to S06).
- Merging the three `filepath.Abs(Config.ProjectDirectory)` copies in `app.go` (D63).
- Setting a git locale here (the runner does it, D92), a first commit, `.gitignore`, `git config` (D10).
- Moving `App.AbsoluteProjectDirectory` out of `addUsePolicyService` (it stays; this spec computes the same value earlier).
- Printing anything new from `forge new` (D23); `forge status` output.
- `request.Validate()` inside `InitProject`: the command and the pipeline validate today and keep doing so.
- `docs/features/004-forge-md-index/README.md` and the glossary (docs-writing at the end of the feature).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| D60 | `FORGE_PROJECT_DIR` names a missing folder; 002's T39 asserts init does not create it, but FORGE.md now goes there | The FORGE.md write creates the folder (R04; 002 E31 said "not created until something writes there"); git is skipped with a warning because it ran first (D15 order kept); e2e T07 is changed on purpose, like T34 (T20) |
| D61 | Ctrl-C (context cancelled) during the git step: stop init or go on? | Stop: after the git step, a done `ctx` returns `ErrProjectInitCancelled` (exit 10) before FORGE.md and `state.json`, matching `execute.go:38-39` (Ctrl-C → cancelled error, exit 10) and `pipeline_service.go:270-271` (a cancelled `forge new` leaves no project). A git call's own timeout is still a skip (D12). Approved at the RFC gate (D90, item 8); the other reading of D01 ("git never fails init": go on, exit 0) was not chosen |
| D62 | Reason text when the error's text is blank | `unknown error` |
| D63 | Which ProcessRunner the git runner uses, given ProjectService is built before `App.ProcessRunner` (Risk 5) | Its own stateless `processadapters.NewProcessRunner()` inside `addProjectServices`; `addProjectServices` now returns an error for a folder that cannot be made absolute; the FORGE.md repository joins `repositorySet`; ForgeIndexService and its folder path are built here, so S06 reuses `App.ForgeIndexService` and must not build a second one (superseding S03 section 8's note); the new `absoluteProjectDirectory` is a third `filepath.Abs` copy, merged later |
| D64 | What the `newTestProjectService` copies give the new constructor | Same signature `(fileStore)`; FORGE.md on a fresh memory store of its own; `&testutil.FakeGitRunner{InsideRepository: true}`; folder `/test/project`. So no test outside S04's own sees a root file or a `git init` |
| D65 | e2e `TestInvalidCoreSettingDoesNotBreakVersion` expects empty stderr after init; without git the warn log breaks it | Leave the test unchanged, so `make test-e2e` and `make verify` need git on PATH. Approved at the RFC gate (D90, item 9); not chosen: skip only its `bad core, init` case with a message when `exec.LookPath("git")` fails (06-context.md "Open", testing.md `t.Skip`) |
| D66 | Files outside the Owns cell's literal list | Widened to section 5 rows 4, 5, 5a, 5b, 13, 14, 15, and in `app.go` to the FORGE.md repository, ForgeIndexService, GitRunner, `App.ForgeIndexService` and the `addProjectServices` / `newApplication` signatures (assigned to S04 by the caller) |
| D67 | (Amendment record, not open) How this spec follows D92 (replaces D30) and S06's D91, D94, D98 | S04 changes no code for D92: the runner (S01 R04) forces `LC_ALL=C`, so S04 only drops the translated-message skip cause. The `App.ForgeIndexService` doc comment and the Hot spots row now say what S06 does with it. `addProjectServices` keeps building PhaseService unwrapped, as S06 D98 expects |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/apperrors/... ./internal/mappers/sharedmappers/... ./internal/services/shared/... ./internal/cli/... ./internal/services/pipeline/... ./internal/services/intake/... ./internal/services/research/... ./internal/services/bench/... ./internal/services/deploy/... ./internal/app/...
make test-e2e   # T20; needs git on PATH for wave_01 T13 (D65)
make lint
make verify
```
