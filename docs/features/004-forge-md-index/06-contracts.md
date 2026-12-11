# 06 · Contracts (binding for every spec of 004)

Both sides of every seam the feature touches. "exists" = today's contract (cited); "new" / "changed" =
what 004 defines (from `05-architecture.md`). A spec may refine a contract here (add a field) but must not
rename or contradict one.

## Commands & flags

| command | args | flags | output (stdout) | exit codes |
|---|---|---|---|---|
| `forge init` (changed) | `<name>` (simple name, ≤ 60) | `--goal` (≤ 500, may be empty) | 3 lines, see below | 0 ok (git problems included, D01) · 2 invalid input · 4 already initialized (nothing touched) · 1 FORGE.md or state.json could not be written |
| `forge new` (behaviour changed, output unchanged) | as today | as today | as today (`internal/cli/pipelinecommands/new_command.go:90`) | as today, plus 1 when FORGE.md cannot be written while creating the project |
| every phase command that completes a phase | — | — | unchanged; a failed FORGE.md update is only a warn log on stderr (D18) | unchanged |

`forge init` stdout, one line each, in this order (D25):

```text
Created forge project "demo" (phase: intake)            ← unchanged, init_command.go:41
Git: initialized a new repository in <absolute project dir>
  | Git: already inside a repository, left alone
  | Warning: git skipped (<reason>); run "git init" yourself
FORGE.md: written (15 lines)
  | FORGE.md: kept your existing file
```

`<reason>`: the first line of the git error, at most 200 characters (for example
`exec: "git": executable file not found in $PATH`). The skip is also logged at warn level on stderr.

## Files

| path | format | schema version | writer | readers |
|---|---|---|---|---|
| `<project root>/FORGE.md` (new) | Markdown; Forge block between `<!-- forge:index:start -->` and `<!-- forge:index:end -->`; index point line ``- `<path>`: <description>`` (D13) | none (user-owned; no migration) | `ForgeIndexRepository.SaveForgeIndex`, called by `ForgeIndexService.CreateForgeIndex` (init, only when missing) and `AddIndexPointsForPhase` (phase decorator, only when present) | `ForgeIndexService.ReadForgeIndexText` (profile decorator); the user; agents with Read tools |
| `<project root>/.git/` (new, git's) | git | — | `git init` via `GitRunner.InitRepository`, only when outside any repository (D02, D12) | git, the user |
| `<forge dir>/state.json` (exists) | JSON | 2 (unchanged) | `ProjectRepository.SaveProjectState` (`sharedrepositories/project_repository.go:16`) | unchanged |

Init content of FORGE.md: the 15-line template in `05-architecture.md` "Data & files". Index points per
phase: the table in the same section. Path prefix `<f>` = `ForgeFolderPathFromProjectRoot` (D20).

## Go interfaces

### Existing (unchanged; the seams 004 wraps or calls)

```go
// internal/adapters/processadapters/process_runner.go:38-43
type ProcessRunner interface {
	Run(ctx context.Context, request ProcessRequest) (ProcessResult, error)
	LookPath(program string) (string, error)
}
// internal/services/shared/profile_service.go:27-36
type ProfileService interface {
	GetProfile(name string) (*sharedmodels.AgentProfile, error)
	ListProfiles() ([]sharedmodels.AgentProfile, error)
	GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error)
	GetToolCatalog() (*sharedmodels.ToolCatalog, error)
}
// internal/services/shared/phase_service.go:19-36
type PhaseService interface {
	CurrentState() (*sharedmodels.ProjectState, error)
	StartPhase(phase sharedmodels.ProjectPhase) error
	RecordGate(gate sharedmodels.GateRecord) error
	CompletePhase(phase sharedmodels.ProjectPhase) error
	BlockPhase(phase sharedmodels.ProjectPhase, reason string) error
	AddBuildCost(costUSD float64) error
	AppendAudit(entry sharedmodels.AuditEntry) error
	ListAudit() ([]sharedmodels.AuditEntry, error)
}
```

### Changed

```go
// internal/services/shared/project_service.go (was :15-20, :30-34)
type ProjectService interface {
	InitProject(ctx context.Context, request requests.InitProjectRequest) (sharedmodels.ProjectInitOutcome, error)
	GetProjectStatus() (*sharedmodels.ProjectState, error) // unchanged
}
func NewProjectService(projectRepository sharedrepositories.ProjectRepository, forgeIndexService ForgeIndexService,
	gitRunner processadapters.GitRunner, projectDirectory string, logger *slog.Logger, currentTime func() time.Time) ProjectService
```

### New

```go
// internal/adapters/processadapters/git_runner.go
type GitRunner interface {
	IsInsideRepository(ctx context.Context, directory string) (bool, error)
	InitRepository(ctx context.Context, directory string) error
}
func NewGitRunner(processRunner ProcessRunner) GitRunner

// internal/repositories/sharedrepositories/forge_index_repository.go
const ForgeIndexFileName = "FORGE.md"
type ForgeIndexRepository interface {
	ForgeIndexExists() (bool, error)
	FindForgeIndexText() (string, error)
	FindForgeIndex() (*sharedmodels.ForgeIndex, error)
	SaveForgeIndex(index sharedmodels.ForgeIndex) error
	StorageLocation() string
}
func NewForgeIndexRepository(projectFileStore storage.FileStore) ForgeIndexRepository

// internal/services/shared/forge_index_service.go
type ForgeIndexService interface {
	CreateForgeIndex(projectName string, goal string) (sharedmodels.ForgeIndexWriteResult, error)
	AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error
	ReadForgeIndexText() (string, error)
}
type ForgeIndexSettings struct{ ForgeFolderPath string }
func NewForgeIndexService(forgeIndexRepository sharedrepositories.ForgeIndexRepository, settings ForgeIndexSettings, logger *slog.Logger) ForgeIndexService
func ForgeFolderPathFromProjectRoot(absoluteProjectDirectory string, absoluteForgeDirectory string) string
func IndexPointsForPhase(phase sharedmodels.ProjectPhase, forgeFolderPath string) []sharedmodels.ForgeIndexPoint

// internal/services/shared/forge_index_phase_service.go and forge_index_profile_service.go
func NewForgeIndexingPhaseService(inner PhaseService, forgeIndexService ForgeIndexService, logger *slog.Logger) PhaseService
func NewForgeIndexProfileService(inner ProfileService, forgeIndexService ForgeIndexService, logger *slog.Logger) ProfileService

// internal/models/sharedmodels/forge_index.go
type ForgeIndexPoint struct{ Path, Description string }
type ForgeIndex struct {
	TextBeforeBlock string // every byte above the start marker, kept as is
	HasForgeBlock   bool
	Points          []ForgeIndexPoint
	TextAfterBlock  string // every byte below the end marker, kept as is
}
type ForgeIndexWriteResult struct {
	Status    string // ForgeIndexWritten = "written" | ForgeIndexKept = "kept"
	Path      string
	LineCount int
}

// internal/models/sharedmodels/project_init_outcome.go
type GitSetupResult struct {
	Status    string // GitInitialized = "initialized" | GitAlreadyRepository = "already_repository" | GitSkipped = "skipped"
	Directory string
	Warning   string // set only when Status is GitSkipped
}
type ProjectInitOutcome struct {
	State      *ProjectState
	Git        GitSetupResult
	ForgeIndex ForgeIndexWriteResult
}

// internal/dtos/shareddtos/project_init_dto.go
type ProjectInitDTO struct{ Name, Phase, GitLine, ForgeIndexLine string }
// internal/mappers/sharedmappers/project_mapper.go (added)
func ToNewForgeIndex(projectName string, goal string, forgeFolderPath string) sharedmodels.ForgeIndex
func ToProjectInitDTO(outcome sharedmodels.ProjectInitOutcome) shareddtos.ProjectInitDTO

// internal/assets/forge_index_assets.go
var ForgeIndexHeaderTemplate string // //go:embed forgeindex/forge_md_header.md

// internal/testutil/git_fakes.go
type FakeGitRunner struct { /* InsideRepository bool; InsideError, InitError error; recorded directories */ }

// internal/app/app.go (added field)
// App.ForgeIndexService shared.ForgeIndexService; App.PhaseService and App.ProfileService hold the decorators.
```

## Errors

| type | exit code | error code | raised by | reaches the user |
|---|---|---|---|---|
| `ErrWritingForgeIndex{Path, Err}` (new, `sharederrors/forge_index_errors.go`) | 1 | `forge_index_write_failed` | `ForgeIndexService` | yes for init / new; logged only after a phase |
| `ErrReadingForgeIndex{Path, Err}` (new, same file) | 1 | `forge_index_read_failed` | `ForgeIndexService.ReadForgeIndexText` | no (profile decorator logs it) |
| `ErrGitCommandFailed{Command, ExitCode, Stderr}` (new, `sharederrors/git_errors.go`) | 9 | `git_command_failed` | `GitRunner` | no (init warning line) |
| `ErrProjectAlreadyInitialized` (exists, `sharederrors/project_errors.go`) | 4 | unchanged | guard, before any git or FORGE.md step | yes, unchanged |
| `ErrSavingProject` (exists, `sharederrors/project_errors.go:41-56`) | 1 | `project_save_failed` | `InitProject` | yes, unchanged |

Exit codes 0–10 stay as listed in `internal/apperrors/sharederrors/exit_codes.go:7-17`; none is added.
