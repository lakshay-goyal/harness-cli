# S04 brief · init-git-and-index

## Task row (08-workflow.md)
| S04 | init-git-and-index | R01, R02, R03, R04, R05, R10 | S01, S03 | 3 | deep | `internal/services/shared/project_service{,_test}.go`, `internal/models/sharedmodels/project_init_outcome.go`, `internal/dtos/shareddtos/project_init_dto.go`, `internal/mappers/sharedmappers/project_mapper.go`, `internal/cli/sharedcommands/init_command{,_test}.go`, `internal/services/pipeline/pipeline_service.go`, `internal/app/app.go` (ProjectService constructor only), `internal/cli/cli_test.go` (T32, T34, `newTestApp` per D26), every `InitProject` / `newTestProjectService` test call site listed in `06-context.md` |
Hot-spot rule (ADR 0006): in wave 3 only S04 edits app.go and cli_test.go. Caller scope: app.go = ProjectService, GitRunner, ForgeIndexService construction only; decorators wired by S06.
D27: `ToNewForgeIndex` is in `sharedmappers/forge_index_mapper.go` (S03), not `project_mapper.go`.

## R-cards
- R01 Init makes the project a git repository (must): not in a repo → `git init` in project root before writing anything else; output says so.
- R02 Init leaves an existing repository alone (must): inside a repo (parent included) → no changing git command; output says so.
- R03 Git missing or failing (must): typed outcome; per D01 warn, skip, finish.
- R04 FORGE.md at project root (must): written atomically, listed in output; existing kept (D03).
- R05 Goal in FORGE.md (must): via S03 CreateForgeIndex (mapper).
- R10 Init output (should): one line git, one line FORGE.md.

## Answers / decisions
Q01/D01 warn+skip+finish · Q02/D02 parent repo counts · Q03/D03 keep existing FORGE.md · Q04/D04 placeholder · Q09/D10 no commit.
D12 inside check semantics · D14 GitRunner on ProcessRunner · D15 order guard → git → FORGE.md → state.json · D16 15 lines · D18 init FORGE.md write failure = typed error exit 1 · D23 forge new also runs git + FORGE.md, output unchanged · D25 output lines · D26 newTestApp ProjectDirectory = t.TempDir().
D30 (OPEN for the human, do not decide: translated git message → skip with warning) · D31 stderr ≤500, S04 prints one line ≤200 · D32 blank folder → ErrInvalidInput · D33 env vars stripped.
D50 OQ3 LineCount 0 when kept; OQ7 exists failure → ErrWritingForgeIndex; CreateForgeIndex logs at error.

## Architecture rows (05-architecture.md)
- cli: init_command.go passes `command.Context()`, prints 3 lines from ProjectInitDTO.
- services: project_service.go `InitProject(ctx, …)` with git + FORGE.md steps, new constructor params; pipeline_service.go:283 passes ctx, ignores outcome.
- models: project_init_outcome.go (ProjectInitOutcome, GitSetupResult, status constants).
- dtos: project_init_dto.go. mappers: project_mapper.go + ToProjectInitDTO.
- app: ProjectService constructor; GitRunner + both absolute paths inside addProjectServices (Risk 5).
- tests: cli_test T32/T34, newTestApp ProjectDirectory; every newTestProjectService / InitProject site; helpers give FORGE.md repo its own memory store (Risk 3).
- Interface: `NewProjectService(projectRepository, forgeIndexService ForgeIndexService, gitRunner processadapters.GitRunner, projectDirectory string, logger, currentTime) ProjectService`.
- InitProject story: 1 guard; 2 gitResult := makeSureFolderIsGitRepository(ctx) never an error; 3 CreateForgeIndex; 4 save state.json; 5 log + return outcome. Helpers below in same file.
- Contracts: GitSetupResult{Status initialized|already_repository|skipped, Directory, Warning}; ProjectInitOutcome{State, Git, ForgeIndex}; ProjectInitDTO{Name, Phase, GitLine, ForgeIndexLine}; ToProjectInitDTO(outcome).
- Output lines (06-contracts): `Git: initialized a new repository in <absolute project dir>` | `Git: already inside a repository, left alone` | `Warning: git skipped (<reason>); run "git init" yourself`; `FORGE.md: written (15 lines)` | `FORGE.md: kept your existing file`. reason = first line of git error ≤200 chars; skip also logged at warn.
- Exit codes: 0 (git problems included) · 2 · 4 (nothing touched) · 1 FORGE.md or state.json write failure. forge new: +1 when FORGE.md cannot be written.
