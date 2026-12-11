# Architecture · forge init: git init and the FORGE.md index

Binding for every spec of 004. Exact shapes live in `06-contracts.md`; facts about today's code live in
`06-context.md`. Decisions referenced as Dnn are in `decisions.md`.

The design in one paragraph: `ProjectService.InitProject` stays the one feature function of `forge init`
and gains two steps, "make sure the folder is a git repository" (through a new `processadapters.GitRunner`)
and "write FORGE.md" (through a new `ForgeIndexService`). Everything after init is done by **two
decorators built once in `app.go`**: one around `PhaseService.CompletePhase` adds each phase's index
points to FORGE.md (R12), one around `ProfileService.GetSystemPrompt` inlines FORGE.md into the system
prompt of every builder-side agent (R08). No phase service, judge or prompt builder changes.

## System map

```mermaid
flowchart TB
    subgraph cli
        initCmd["sharedcommands/init_command.go (changed)"]
        newCmd["pipelinecommands/new_command.go (unchanged)"]
    end
    subgraph services_shared["services/shared"]
        project["project_service.go (changed)"]
        index["forge_index_service.go (NEW)"]
        phaseDeco["forge_index_phase_service.go (NEW decorator)"]
        profileDeco["forge_index_profile_service.go (NEW decorator)"]
        phase["phase_service.go (unchanged)"]
        profile["profile_service.go (unchanged)"]
    end
    pipeline["services/pipeline/pipeline_service.go (changed: one call)"]
    phases["intake … deploy services (unchanged)"]
    gitRunner["adapters/processadapters/git_runner.go (NEW)"]
    processRunner["processadapters/process_runner.go (unchanged)"]
    indexRepo["sharedrepositories/forge_index_repository.go (NEW)"]
    projectStore[("ProjectFileStore: FORGE.md")]
    initCmd --> project
    newCmd --> pipeline --> project
    project --> gitRunner --> processRunner
    project --> index
    phases --> phaseDeco --> phase
    phaseDeco --> index
    phases --> profileDeco --> profile
    profileDeco --> index
    index --> indexRepo --> projectStore
    classDef new fill:#e6f4ea,stroke:#2e7d32;
    class index,phaseDeco,profileDeco,gitRunner,indexRepo new;
```

## Layer by layer

| Layer | New files | Changed files | Why (requirements) |
|---|---|---|---|
| cli | — | `internal/cli/sharedcommands/init_command.go` (passes `command.Context()`, prints 3 lines from `ProjectInitDTO`) | R10 |
| requests | — | — (`InitProjectRequest` unchanged; goal ≤ 500 chars, newlines allowed) | — |
| services | `internal/services/shared/forge_index_service.go` (service, phase → index point table, `ForgeFolderPathFromProjectRoot`), `forge_index_phase_service.go` (decorator), `forge_index_profile_service.go` (decorator) + tests | `internal/services/shared/project_service.go` (`InitProject(ctx, …)` with git + FORGE.md steps, new constructor parameters), `internal/services/pipeline/pipeline_service.go:283` (passes ctx, ignores the outcome) | R01–R09, R11, R12 |
| adapters | `internal/adapters/processadapters/git_runner.go` (`GitRunner` over `ProcessRunner`) + test | — | R01–R03 |
| repositories | `internal/repositories/sharedrepositories/forge_index_repository.go` (FORGE.md ⇄ `ForgeIndex`, on the project store) + test | — | R04, R06, R12 |
| models | `internal/models/sharedmodels/forge_index.go` (`ForgeIndex`, `ForgeIndexPoint`, `ForgeIndexWriteResult`), `internal/models/sharedmodels/project_init_outcome.go` (`ProjectInitOutcome`, `GitSetupResult`, status constants) | — | R01–R05, R10 |
| dtos | `internal/dtos/shareddtos/project_init_dto.go` | — | R10 |
| mappers | — | `internal/mappers/sharedmappers/project_mapper.go` (+ `ToNewForgeIndex`, `ToProjectInitDTO`) | R05, R10, R11 |
| apperrors | `internal/apperrors/sharederrors/forge_index_errors.go` (`ErrWritingForgeIndex`, `ErrReadingForgeIndex`), `internal/apperrors/sharederrors/git_errors.go` (`ErrGitCommandFailed`) | — | R03, R04 |
| assets | `internal/assets/forgeindex/forge_md_header.md`, `internal/assets/forge_index_assets.go` | — | R06, R11 |
| app | — | `internal/app/app.go` (repository, `ForgeIndexService`, `GitRunner`, wraps `PhaseService` and `ProfileService`) | all |
| testutil | `internal/testutil/git_fakes.go` (`FakeGitRunner`) | — | tests |
| tests | `tests/e2e/forge_md_e2e_test.go` | `internal/cli/cli_test.go` (T34 at :168-192 now expects exactly `FORGE.md` in the project store, because R04 puts it there; `newTestApp` sets `ProjectDirectory` per D26), every `newTestProjectService` / `InitProject` test call site (`06-context.md`) | R01–R12 |
| docs | — | `docs/features/004-forge-md-index/README.md`, `docs/architecture/overview.md` (FORGE.md), `docs/glossary.md` (done in A4) | DoD |

**Requirement → layer:** R01, R02, R03 → adapters + `project_service.go`; R04, R05, R11 → `forge_index_service.go`
+ repository + asset + mapper; R06, R07, R12 → `forge_index_service.go` table + phase decorator; R08, R09 →
profile decorator; R10 → mapper + DTO + command.

## Interfaces

```go
// internal/adapters/processadapters/git_runner.go
// GitRunner runs the two git commands forge init needs. It holds no business rules (like NodeRunner).
type GitRunner interface {
	// IsInsideRepository runs `git rev-parse --is-inside-work-tree` in directory: true for exit 0 and "true",
	// false for a non-zero exit whose stderr says "not a git repository", an error for anything else (D12).
	IsInsideRepository(ctx context.Context, directory string) (bool, error)
	// InitRepository runs `git init` in directory; a non-zero exit is *sharederrors.ErrGitCommandFailed.
	InitRepository(ctx context.Context, directory string) error
}
func NewGitRunner(processRunner ProcessRunner) GitRunner // gitCommand = "git", gitCallTimeout = 10 s (D14)

// internal/repositories/sharedrepositories/forge_index_repository.go
const ForgeIndexFileName = "FORGE.md"
type ForgeIndexRepository interface {
	ForgeIndexExists() (bool, error)
	FindForgeIndexText() (string, error)               // raw text; an fs.ErrNotExist error when missing
	FindForgeIndex() (*sharedmodels.ForgeIndex, error) // split into user text and the Forge block (D13)
	SaveForgeIndex(index sharedmodels.ForgeIndex) error // rendered, written atomically
	StorageLocation() string                           // FORGE.md's path, for messages
}
func NewForgeIndexRepository(projectFileStore storage.FileStore) ForgeIndexRepository

// internal/services/shared/forge_index_service.go
type ForgeIndexService interface {
	// CreateForgeIndex writes the 15-line FORGE.md of a new project; an existing file is kept untouched (D03).
	CreateForgeIndex(projectName string, goal string) (sharedmodels.ForgeIndexWriteResult, error)
	// AddIndexPointsForPhase adds the phase's index points to the Forge block, one line per path (R12).
	// No FORGE.md → nothing written (D19); no block → one is appended at the end of the file.
	AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error
	// ReadForgeIndexText returns FORGE.md's text, or "" when there is no FORGE.md (R09).
	ReadForgeIndexText() (string, error)
}
type ForgeIndexSettings struct {
	ForgeFolderPath string // the forge folder as seen from the project root, ".forge" by default (D20)
}
func NewForgeIndexService(forgeIndexRepository sharedrepositories.ForgeIndexRepository,
	settings ForgeIndexSettings, logger *slog.Logger) ForgeIndexService
func ForgeFolderPathFromProjectRoot(absoluteProjectDirectory string, absoluteForgeDirectory string) string
func IndexPointsForPhase(phase sharedmodels.ProjectPhase, forgeFolderPath string) []sharedmodels.ForgeIndexPoint

// internal/services/shared/forge_index_phase_service.go — CompletePhase: inner, then AddIndexPointsForPhase;
// an index failure is logged at warn and nil is returned (D18). Every other method passes through.
func NewForgeIndexingPhaseService(inner PhaseService, forgeIndexService ForgeIndexService, logger *slog.Logger) PhaseService

// internal/services/shared/forge_index_profile_service.go — GetSystemPrompt: inner, then for the four
// builder-side profile names (D22) appends the project_index block (D21). Other methods pass through.
func NewForgeIndexProfileService(inner ProfileService, forgeIndexService ForgeIndexService, logger *slog.Logger) ProfileService

// internal/services/shared/project_service.go (changed)
type ProjectService interface {
	InitProject(ctx context.Context, request requests.InitProjectRequest) (sharedmodels.ProjectInitOutcome, error)
	GetProjectStatus() (*sharedmodels.ProjectState, error)
}
func NewProjectService(projectRepository sharedrepositories.ProjectRepository, forgeIndexService ForgeIndexService,
	gitRunner processadapters.GitRunner, projectDirectory string, logger *slog.Logger, currentTime func() time.Time) ProjectService
```

`InitProject` reads as one story (D15):

```go
// 1. A folder holds one project.            service.guardProjectDoesNotExist()
// 2. Make sure the folder is under git.     gitResult := service.makeSureFolderIsGitRepository(ctx)   // never an error (D01)
// 3. Write FORGE.md, or keep the user's.    indexResult, err := service.forgeIndexService.CreateForgeIndex(name, goal)
// 4. Save state.json (the "initialized" marker).
// 5. Log and return ProjectInitOutcome{State, Git: gitResult, ForgeIndex: indexResult}.
```

`makeSureFolderIsGitRepository` and its two helpers sit below `InitProject` in the same file
(`.claude/rules/simple-code.md` "Features read like a story").

## Patterns used

All from `docs/architecture/design-patterns.md`; nothing new.

| Pattern | Where in 004 |
|---|---|
| Decorator | `NewForgeIndexingPhaseService`, `NewForgeIndexProfileService`; shape copied from `NewVersionedDeployService` (log, don't fail, after the inner call) |
| Adapter | `GitRunner` over `ProcessRunner`, like `NodeRunner` |
| Repository | `ForgeIndexRepository` on the project store |
| Data mapper | `ToNewForgeIndex`, `ToProjectInitDTO` |
| Guard clause | `guardProjectDoesNotExist` (existing), first step of `InitProject` |
| Factory / DI | `app.go` builds the service, the runner and both decorators once |

## Data & files

**No stored model changes.** `state.json` keeps schema version 2; no migration. FORGE.md is user-owned
Markdown with no schema version; Forge recognises only its block.

**FORGE.md at init: always 15 lines (R11, D16).** Header from the embedded asset, then Forge's block:

```markdown
# FORGE.md · demo

Start here. Forge and its agents read this file first. It points to files; it does not copy them.
Keep it under 100 lines. Edit anything outside the Forge block; Forge rewrites only that block.

## Goal
post to X

## Where changes go
- Change the workflow through Forge (`forge update "<change>"`); never hand-edit `.forge/`.

<!-- forge:index:start -->
## Index (kept by Forge)
- `.forge/state.json`: phases and gates of this project.
<!-- forge:index:end -->
```

Empty goal → line 7 is ``No goal yet. Write it here, or set it with `forge intake "<goal>"`.`` (D04). Line
breaks in the goal become spaces (D16). `.forge` is the forge folder path of D20.

**Index points per phase (R12, D17, D24).** Added by the phase decorator after `CompletePhase` succeeds;
the same path is never listed twice (an existing line for the path is replaced). `<f>` = forge folder path.

| Phase | Index points |
|---|---|
| (init) | `<f>/state.json`: phases and gates of this project |
| intake | `<f>/intent.yaml`: the signed Intent Contract: goal, limits, success criteria |
| research | `<f>/research/brief.md`: research summary · `<f>/research/claims.jsonl`: cited facts · `<f>/research/gaps.json`: gaps between good practice and the request, with decisions |
| design | `<f>/spec.yaml`: the Workflow Spec, source of truth for the build · `<f>/traceability.json`: success criteria → nodes and tests · `<f>/data_handling.json`: where the workflow sends data |
| build | `src/nodes/<id>/body.ts`: node code; node changes go here · `prompts/`: prompts of the LLM nodes · `src/`: the compiled workflow |
| verify | `<f>/reports/`: verify reports, one per run |
| simulate | `<f>/sim/`: simulated runs and their ledgers |
| deploy | `<f>/deploy/deployment.json`: where and how the workflow runs · `<f>/versions/live.json`: the live version |

At most 15 points, so Forge's block never passes 18 lines and a Forge-written FORGE.md stays near 30
lines (R07; the 100-line limit stays guidance only, D07). The monitor phase never calls `CompletePhase`
and adds nothing.

**Prompt shape (D21).** `<profile prompt>\n\n<project_index file="FORGE.md">\n<text>\n</project_index>\n<data line>`.

## Errors & exit codes

No new exit code.

| Error | File | Exit | Error code | Reaches the user? |
|---|---|---|---|---|
| `ErrWritingForgeIndex{Path, Err}` | `sharederrors/forge_index_errors.go` | 1 internal | `forge_index_write_failed` | yes, from `forge init` / `forge new`; only logged by the phase decorator |
| `ErrReadingForgeIndex{Path, Err}` | `sharederrors/forge_index_errors.go` | 1 internal | `forge_index_read_failed` | no: logged by the profile decorator (D18) |
| `ErrGitCommandFailed{Command, ExitCode, Stderr}` | `sharederrors/git_errors.go` | 9 dependency unavailable | `git_command_failed` | no: becomes the init warning line (D01, D25) |

## Reuse

| What | Where | How |
|---|---|---|
| Run a program, fakeable | `internal/adapters/processadapters/process_runner.go:38-43` | `GitRunner` calls `Run` and `LookPath` |
| Runner-over-ProcessRunner shape | `internal/adapters/processadapters/node_runner.go:37-55` | copy for `git_runner.go` |
| Project root store | `internal/app/app.go:65-67,164` | `ForgeIndexRepository` is built on it |
| Atomic writes | `internal/storage/local_file_store.go` `WriteFile` | `SaveForgeIndex` |
| "Read, keep user lines, add ours" | `internal/repositories/sharedrepositories/credentials_repository.go:76` (`ignoreCredentialsInGit`) | shape for block-preserving rewrite |
| Decorator, log-don't-fail | `internal/services/deploy/versioned_deploy_service.go:24-55` | both decorators |
| The one "phase passed" point | `internal/services/shared/phase_service.go:135-160` | phase decorator wraps it |
| The one builder prompt seam | `internal/services/shared/profile_service.go:115` | profile decorator wraps it |
| Tag neutralising | `internal/services/shared/use_policy_service.go:458` | copy for `<project_index>` |
| Typed error shape | `internal/apperrors/sharederrors/project_errors.go:41-56` | new errors |
| `//go:embed` area file | `internal/assets/profile_assets.go:1-8` | `forge_index_assets.go` |
| Outcome struct precedent | `internal/models/designmodels/design_variant.go:77` (`DesignOutcome`) | `ProjectInitOutcome` |

## Boundaries (must NOT touch)

- No phase service (intake, research, design, build, verify, simulate, deploy, monitor, adopt) and no
  prompt builder changes: the decorators are the only way FORGE.md gets in or grows.
- Judges (`internal/adapters/judgeadapters/*`), the use-policy classifier and the golden-case generator
  never get FORGE.md (D08, D11).
- `ProcessRunner`, `ProfileService` and `PhaseService` implementations and interfaces stay as they are.
- `state.json` shape, `forge status` and `forge new` output stay as they are (D23).
- No first commit, no `.gitignore` written by init (D10).
- FORGE.md is not added to the S63 update-workspace copy lists (`internal/repositories/monitorrepositories/update_workspace_repository.go:27-31`).
- No new dependency, no new adapter kind folder, no new exit code.

## Risks

1. **Prompt injection through a user-edited file.** FORGE.md reaches builder system prompts. Mitigation: tag
   neutralising and the data line (D21); the tool-call gate and profile allowlists still bound what agents do.
2. **Token cost.** A user may grow FORGE.md past 100 lines; it is inlined as is into every builder call (D07).
3. **Test churn.** `InitProject` and `NewProjectService` change shape: about 25 test call sites across
   `shared`, `intake`, `research`, `bench`, `deploy`, `pipeline` and `cli`, many in hand-copied
   `*_helpers_copied_test.go` files. cli_test T34 changes on purpose (R04). Test helpers must give the
   FORGE.md repository its own memory store, or `assertNothingWritten` (`event_log_service_test.go:150-155`) and
   T34 see an extra file.
4. **Real git in tests.** With `config.Config{}` the App would run git in the package folder; D26 points it
   at a temp folder. e2e tests that assert the `Git: initialized` line need git on PATH and must say so.
5. **Wiring order.** `ProjectService` is built at `app.go:368`, before `ProcessRunner` (`app.go:498`) and
   before `AbsoluteProjectDirectory` (`app.go:584`); the wiring must build the `GitRunner` and both absolute
   paths inside `addProjectServices`.
6. **Unclear git answers** (for example `safe.directory` refusals) skip git with a warning rather than risk a
   nested repository (D12).
7. **Lost user edits.** A user saving FORGE.md during a phase's read-modify-write can lose that edit; phase
   methods run one at a time (`phase_service.go:17-18`), so Forge never races itself.
