# 004 · forge init: git init and the FORGE.md index

> Status: **done** · Built with the full lifecycle (specs S01–S06 in 4 waves) · Branch review:
> [`reviews/branch-review.md`](reviews/branch-review.md) · RFC: [`09-rfc.md`](09-rfc.md)

## What it does

`forge init` now also prepares the project folder: it makes the folder a git repository and writes a short
index file, **FORGE.md**. As phases pass, Forge adds the files each phase produced to FORGE.md. Forge's builder-side
agents get FORGE.md in their system prompt.

| Command | Result |
|---|---|
| `forge init <name> [--goal "…"]` | As before, it creates `.forge/state.json`. First it runs `git init` in the project folder, unless the folder is already inside a git repository. Then it writes `FORGE.md` at the project root, unless a FORGE.md is already there. It prints three lines (below). A git problem is only a warning |
| `forge new "<goal>"` | Same project creation (through `InitProject`), so it also runs git and writes FORGE.md. Output unchanged |
| every phase command that passes a phase | After `CompletePhase`, Forge adds that phase's index points to the Forge block of FORGE.md. A failure here is a warn log on stderr, never a failed command |
| every agent run of the interviewer, researcher, architect or builder | The system prompt gets FORGE.md inside a `<project_index file="FORGE.md">` data block. Judge, verifier and spec reviewer prompts are unchanged |

`forge init` output, one line each (from a real run):

```text
Created forge project "demo" (phase: intake)
Git: initialized a new repository in /abs/path/to/project
FORGE.md: written (15 lines)
```

| Line | Other forms |
|---|---|
| 2 (git) | `Git: already inside a repository, left alone` · `Warning: git skipped (<reason>); run "git init" yourself` (reason: the first line of the git error, at most 200 characters, control characters shown as `?`; also logged at warn level on stderr) |
| 3 (FORGE.md) | `FORGE.md: kept your existing file` |

Forge never commits, never adds files and never sets git config (Q09).

### User-visible changes beyond init

| Change | What the user sees |
|---|---|
| Atomic writes use a random temporary name (S02, D46/D47) | Every file write (`LocalFileStore.WriteFile`) now goes through `.write-<random>.tmp` in the target folder, not `<file>.tmp`. If Forge crashes in the middle of a write, the file left behind is `.write-<random>.tmp`, so delete those, not `<file>.tmp`. A raw write error that comes from opening the temporary file names `.write-<random>.tmp` (S02 review F09); the typed errors, such as `ErrWritingForgeIndex`, still name the target file. The write also no longer follows a symbolic link at the temporary path, and the saved file gets the store's file mode |
| Git-dependent tests | Tests that need real git skip with `NOT RUN (git missing)` when git is not on PATH |

## Files, by layer

| Layer | File |
|---|---|
| command | `internal/cli/sharedcommands/init_command.go` (passes `command.Context()`, prints three lines) |
| service | `internal/services/shared/project_service.go` (`InitProject`: guard → git → cancel guard → FORGE.md → state), `project_service_guards.go` (`guardInitNotCancelled`) |
| service | `internal/services/shared/forge_index_service.go` (`ForgeIndexService`: `CreateForgeIndex`, `AddIndexPointsForPhase`, `ReadForgeIndexText`; index points per phase) |
| service (decorators) | `internal/services/shared/forge_index_phase_service.go` (`NewForgeIndexingPhaseService`), `internal/services/shared/forge_index_profile_service.go` (`NewForgeIndexProfileService`) |
| service (caller) | `internal/services/pipeline/pipeline_service.go` (`forge new` passes its context to `InitProject`) |
| repository | `internal/repositories/sharedrepositories/forge_index_repository.go` (parses and renders FORGE.md; refuses to read through a link) |
| storage | `internal/storage/local_file_store.go` (`WriteFile` with a random temporary name), `internal/storage/link_check.go` (`LinkCheckingFileStore`) |
| adapter | `internal/adapters/processadapters/git_runner.go` (`GitRunner`: `rev-parse --is-inside-work-tree`, `git init`; `LC_ALL=C`, inherited `GIT_*` stripped, 10 s limit) |
| model | `internal/models/sharedmodels/forge_index.go`, `internal/models/sharedmodels/project_init_outcome.go` |
| DTO / mapper | `internal/dtos/shareddtos/project_init_dto.go`, `internal/mappers/sharedmappers/project_mapper.go` (`ToProjectInitDTO`), `internal/mappers/sharedmappers/forge_index_mapper.go` (`ToNewForgeIndex`) |
| errors | `internal/apperrors/sharederrors/forge_index_errors.go`, `git_errors.go`, `project_errors.go` (`ErrProjectInitCancelled`) |
| assets | `internal/assets/forge_index_assets.go`, `internal/assets/forgeindex/forge_md_header.md` |
| wiring | `internal/app/app.go` (`addProjectServices`, `useLiveForgeIndex`, `wrapPhaseServiceToGrowForgeIndex`, ProfileService wrap before the tool gate; `addUpdateService` hands update candidates the live ForgeIndexService) |
| test helpers | `internal/testutil/git_fakes.go` (`FakeGitRunner`) |

## Rules it enforces

| Rule | Where | Error | Exit |
|---|---|---|---|
| can't init twice; git and FORGE.md are not touched | `guardProjectDoesNotExist` (runs first) | `ErrProjectAlreadyInitialized` | 4 |
| git is run only outside any repository (`rev-parse`) | `InitProject` → `GitRunner.IsInsideRepository` | — | 0 |
| git missing, failing or timing out is a warning | `InitProject`, `gitSkipReason` | `ErrGitCommandFailed` (logged, not returned) | 0 |
| Ctrl-C after the git step stops before any file is written | `guardInitNotCancelled` | `ErrProjectInitCancelled` | 10 |
| an existing FORGE.md is kept byte for byte at init | `ForgeIndexService.CreateForgeIndex` | — | 0 |
| FORGE.md can't be written → no `state.json` either | `InitProject` | `ErrWritingForgeIndex` | 1 |
| `state.json` can't be written after FORGE.md | `InitProject` | `ErrSavingProject` | 1 |
| only the Forge block is rewritten; user text is kept byte for byte; each path appears once | `ForgeIndexRepository`, `AddIndexPointsForPhase` | — | — |
| no FORGE.md → phases add nothing and prompts are unchanged | `AddIndexPointsForPhase`, `NewForgeIndexProfileService` | — | — |
| a FORGE.md that is a symbolic link is never read into a prompt and never rewritten | `ForgeIndexRepository` (`storage.ErrSymbolicLink`) | `ErrReadingForgeIndex` / `ErrWritingForgeIndex` (logged only) | — |
| a failed FORGE.md update after a phase never fails the phase | `NewForgeIndexingPhaseService` | warn log | — |
| `<project_index` tags inside FORGE.md are neutralised before inlining | `NewForgeIndexProfileService` | — | — |
| an update candidate reads the live FORGE.md for prompts but never writes it | `app.go` (`useLiveForgeIndex`; candidate PhaseService unwrapped) | — | — |
| 100 lines is guidance, not a check (D07) | nowhere, on purpose | — | — |

No new exit code. `ErrGitCommandFailed` maps to 9 through `Unwrap` (its `ExitCode` field holds git's own code), but
init never returns it.

## Data

`<project root>/FORGE.md` (project root = `FORGE_PROJECT_DIR`, default `.`). It is user-owned Markdown with no
schema version and no migration. A new project (a real run, 15 lines):

```markdown
# FORGE.md · demo

Start here. Forge and its agents read this file first. It points to files; it does not copy them.
Keep it under 100 lines. Edit anything outside the Forge block; Forge rewrites only that block.

## Goal
post my content calendar to X 3x a day

## Where changes go
- Change the workflow through Forge (`forge update "<change>"`); never hand-edit `.forge/`.

<!-- forge:index:start -->
## Index (kept by Forge)
- `.forge/state.json`: phases and gates of this project.
<!-- forge:index:end -->
```

With no goal, the Goal line is a placeholder that says to write the goal there or set it with `forge intake`. Paths
start with the forge folder as seen from the project root (`ForgeFolderPathFromProjectRoot`). An absolute folder
outside the project stays absolute.

Index points added when a phase passes (`IndexPointsForPhase`; `<f>` = the forge folder):

| Phase | Points |
|---|---|
| intake | `<f>/intent.yaml` |
| research | `<f>/research/brief.md`, `<f>/research/claims.jsonl`, `<f>/research/gaps.json` |
| design | `<f>/spec.yaml`, `<f>/traceability.json`, `<f>/data_handling.json` |
| build | `src/nodes/<id>/body.ts`, `prompts/`, `src/` |
| verify | `<f>/reports/` |
| simulate | `<f>/sim/` |
| deploy | `<f>/deploy/deployment.json`, `<f>/versions/live.json` |
| monitor | none |

`.forge/state.json` is unchanged (schema version 2). `.git/` is git's own folder.

## Tests

| Behaviour | Test |
|---|---|
| init runs `git init` outside a repository | `TestInitProjectRunsGitInitWhenTheFolderIsNotARepository`, e2e `TestInitMakesTheProjectFolderAGitRepository` |
| init leaves an existing repository alone | `TestInitProjectLeavesAnExistingRepositoryAlone`, e2e `TestInitLeavesAnExistingRepositoryAlone` |
| git failure is a warning, exit 0 | `TestInitProjectSkipsGitWithAWarningWhenGitFails`, `TestInitCommandExitsZeroWhenGitIsMissing` |
| the skip reason is one short printable line | `TestInitProjectGitSkipReasonIsOneShortLine` |
| Ctrl-C after git writes nothing (exit 10) | `TestInitProjectStopsWithCancelledErrorWhenCtxEndsDuringGit`, `TestInitCommandPassesTheCommandContextToGit` |
| three output lines | `TestInitCommandPrintsThreeLines` |
| FORGE.md at the project root with the goal, 15 lines | `TestInitProjectWritesForgeIndexIntoTheProjectStore`, `TestCreateForgeIndexWritesTheFifteenLineInitFile`, e2e `TestInitWritesForgeMdAtTheProjectRootWithTheGoal` |
| an existing FORGE.md is kept | `TestInitProjectKeepsAnExistingForgeIndex`, `TestCreateForgeIndexKeepsAnExistingFile` |
| FORGE.md write fails → exit 1, no state | `TestInitProjectReturnsWritingErrorAndSavesNoStateWhenForgeIndexFails`, `TestInitCommandExitsOneWhenForgeIndexCannotBeWritten` |
| init twice touches neither git nor FORGE.md | `TestInitProjectTwiceTouchesNeitherGitNorForgeIndex`, `TestInitCommandTwiceExitsFourAndTouchesNothing` |
| git runner commands, environment, errors | `TestGitRunnerIsInsideRepositoryRunsRevParseInTheFolder`, `TestGitRunnerBuildsTheGitEnvironment`, `TestGitRunnerInitRepositoryReturnsErrGitCommandFailedOnNonZeroExit`, `TestGitRunnerWithRealGitInitializesAndDetectsARepository` |
| parse and render keep user text byte for byte | `TestForgeIndexRepositoryRoundTripKeepsEveryByte`, `TestAddIndexPointsForPhaseKeepsUserTextByteForByte` |
| a phase adds its points once, in place | `TestAddIndexPointsForPhaseAddsThePhasePointsAfterTheInitPoint`, `TestAddIndexPointsForPhaseTwiceChangesNothing`, `TestForgeIndexingPhaseServiceAddsIndexPointsAfterThePhasePasses` |
| a failed update never fails the phase | `TestForgeIndexingPhaseServiceKeepsThePhasePassedWhenForgeIndexCannotBeWritten` |
| builder-side prompts carry FORGE.md, others don't | `TestForgeIndexProfileServiceInlinesForgeIndexForBuilderSideProfiles`, `TestForgeIndexProfileServiceLeavesOtherProfilesUnchanged`, e2e `TestBuilderPromptFromTheWiredAppCarriesForgeMd`, `TestJudgeAndVerifierPromptsCarryNoForgeMd` |
| a linked FORGE.md is neither inlined nor rewritten | `TestForgeIndexRepositoryRefusesToReadFORGEmdThroughALink`, e2e `TestForgeMdLinkedToASecretIsNeitherInlinedNorRewritten` |
| the wired app grows FORGE.md (direct, and through `forge intent sign`) | e2e `TestCompletingIntakeListsTheIntentFileOnceInForgeMd`, `TestSigningTheIntentThroughTheBinaryListsTheIntentFileInForgeMd` |
| update candidates read but never write the live FORGE.md | `TestCandidateBuilderPromptCarriesTheLiveForgeMd`, `TestCandidatePhaseLeavesTheLiveForgeMdByteIdentical`, `TestCandidateNeverReadsALinkedLiveForgeMd` |
| atomic write with a random temporary name | `TestLocalWriteFileNeverWritesThroughALinkAtTheTemporaryPath`, `TestLocalWriteFileLeavesNoTemporaryFileWhenItFails`, `TestLocalWriteFileTemporaryNamesAreSkippedByListFiles` |

The full row lists are in the six manifests `specs/S0x-*.tests.md` (139 rows). Changed-statement coverage is 98.6%.

## Not done (open items)

| Item | Where |
|---|---|
| `AppendFile` still follows a symbolic link at a log path; hardening is a follow-up storage feature | D49, D93 |
| The tag-neutralising loop is copied from `use_policy_service.go`; merge both into one helper | D73 |
| Duplications: a third `filepath.Abs` copy (D63), the printable-text rule (D100), `cleanForgeFolderPath` twice (branch review L01) | D63, D100 |
| `forge new` cancel path is not aligned with `forge init`'s exit 10 | D89 (OQ3) |
| Other review items left for a human (misleading skip reason for a missing project folder, timeout text, `` `: `` in a forge path, no-goal placeholder text, two e2e rows, one manifest row) | [`reviews/branch-review.md`](reviews/branch-review.md) "Open for the human" |

## Lifecycle files

| # | Stage | Output |
|---|---|---|
| 1–3 | Explain, requirements, product decisions (gate) | [`01-explain.md`](01-explain.md), [`02-requirements.md`](02-requirements.md), [`03-questions.md`](03-questions.md), [`03-answers.json`](03-answers.json) |
| 4–8 | Domain, diagrams, architecture, context, insight | `docs/glossary.md`, [`04-diagrams.md`](04-diagrams.md), [`05-architecture.md`](05-architecture.md), [`06-context.md`](06-context.md), [`06-contracts.md`](06-contracts.md), [`07-insight.html`](07-insight.html) |
| 9–11 | Build order, specs, RFC (gate) | [`08-workflow.md`](08-workflow.md), `specs/`, [`09-rfc.md`](09-rfc.md) |
| 12 | Per spec: tests, code, review, insight | `specs/*.tests.md`, `reviews/S0x-review.md`, `insight/` |
| 13 | Whole-feature review | [`reviews/branch-review.md`](reviews/branch-review.md) |
| 14 | Final docs | this README |
