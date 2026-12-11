# S06 brief · wire-wave-3 (copied for feature-spec stage 1)

## Task row (08-workflow.md)
| id | slug | requirements | depends on | wave | tier | files |
|---|---|---|---|---|---|---|
| S06 | wire-wave-3 | R01, R04, R08, R12 | S04, S05 | 4 | light | `internal/app/app.go` (wrap PhaseService and ProfileService), `tests/e2e/forge_md_e2e_test.go` |

ADR 0006: S06 is the only spec that adds an e2e file and the wiring spec after wave 3. It must reuse
`App.ForgeIndexService` built by S04 (D63), not build a second one.

## R-cards (02-requirements.md)
- R01 Init makes the project a git repository (must; e2e: real binary in a temp folder → `.git` exists)
- R04 Init writes FORGE.md at the project root (must; e2e: file exists after init)
- R08 Every Forge agent run gets FORGE.md as context (must; e2e with the scripted core: recorded prompt contains it)
- R12 Forge adds index points to FORGE.md as the project grows (must; e2e: after a scripted run FORGE.md lists the produced files)

## E2E rows handed to S06 (must all appear in S06's test plan)
- S02 T31 (`S02-forge-index-store.md:448`): real binary-or-wired App, FORGE.md linked to a secret file: builder prompt holds no secret, FORGE.md still a link after a phase passes, warning printed. Proves the production store keeps the link check (D44/D28).
- S04 T21 (`S04-init-git-and-index.md:287`): TestInitMakesTheProjectFolderAGitRepository, real binary, `GIT_CEILING_DIRECTORIES`, `.git` exists, stdout line 2 `Git: initialized a new repository in <dir>`, skip when git missing.
- S04 T22 (`:288`): TestInitLeavesAnExistingRepositoryAlone, `git init` first, `.git/HEAD` bytes unchanged, line 2 `Git: already inside a repository, left alone`, skip when git missing.
- S05 T20 (`S05-forge-index-decorators.md:236`): builder recorded prompt holds the project's FORGE.md inside `<project_index file="FORGE.md">`.
- S05 T21 (`:237`): after a scripted intake, FORGE.md lists `.forge/intent.yaml` once.

## Related answers and decisions
- D63: S06 uses `App.ForgeIndexService` from S04; no second build.
- D65: e2e tests need git on PATH; skip with a clear message when missing, never pass silently.
- D28/D41/D42/D74: symlinked FORGE.md refused by S02; decorators warn and do nothing; S06 may wire both decorators.
- D17/D18/D19: phase decorator after CompletePhase succeeds; warn-only failures; no FORGE.md → nothing written.
- D22: inline only for interviewer, researcher, architect, builder.

## Architecture rows (05-architecture.md)
- app: `internal/app/app.go` (repository, `ForgeIndexService`, `GitRunner`, wraps `PhaseService` and `ProfileService`).
- tests: `tests/e2e/forge_md_e2e_test.go` new; `R01–R12` covered.
- Wiring order: `ProjectService` built before `ProcessRunner` and before `AbsoluteProjectDirectory` (05-architecture Risks 5).

## Open for this spec (to be decided in cases.md)
- The scripted core matches `PromptContains` against `request.Prompt`, not the system prompt, and records nothing
  (`internal/adapters/scriptedadapters/scripted_core_adapter.go:107-113`). A "recorded system prompt" cannot be read
  from the real binary today.
- Real-binary phase completion has no user command path that is simple to script; wave_05 completes intake in-process.
