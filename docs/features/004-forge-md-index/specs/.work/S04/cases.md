# S04 cases

## EARS (spec §2)
- R01.1 WHEN init runs in a folder outside any repo (fresh project) THE SYSTEM SHALL ask GitRunner.IsInsideRepository(ctx, projectDirectory) then InitRepository(ctx, projectDirectory), before FORGE.md and state.json; outcome Git initialized + Directory.
- R01.2 order guard → git → FORGE.md → state.json (D15).
- R01.3 ctx = command.Context() (init) / run ctx (forge new).
- R02.1 inside (parent included) → no InitRepository; already_repository.
- R02.2 project already initialized → exit 4, no git call, no FORGE.md write.
- R03.1 any git error (start error, timeout, cancel, ErrGitCommandFailed, ErrInvalidInput) → skipped + Warning reason, logged warn, init continues, exit 0.
- R03.2 reason = first line, trimmed, ≤200 chars, rune-safe (D31, 06-contracts).
- R04.1 CreateForgeIndex(name, goal) after git; outcome ForgeIndex result.
- R04.2 ErrWritingForgeIndex returned unchanged, exit 1, state.json not saved (rerun possible, D15); not logged again (S03 logs).
- R04.3 ErrSavingProject after FORGE.md: FORGE.md stays; rerun keeps it (D03, D15).
- R04.4 app wiring: FORGE.md on ProjectFileStore; forge folder path from the two absolute folders.
- R05.1 goal reaches FORGE.md through CreateForgeIndex(request.Name, request.Goal) unchanged.
- R10.1 three stdout lines exactly (D25, 06-contracts); stderr has no git line (only the log).
- R10.2 forge new output unchanged; outcome ignored (D23).

## Edge cases (checklist)
- empty goal → placeholder (S03), 15 lines
- name invalid → exit 2 before service (command Validate), no git, no FORGE.md
- init twice → exit 4, nothing touched (no git call)
- guard load error → ErrLoadingProject, nothing touched
- FORGE.md write fails (disk full) → exit 1, no state.json, git already ran (left as is); rerun works
- state.json save fails → exit 1, FORGE.md written; rerun → kept
- FORGE.md exists (user file, even empty) → kept line, bytes unchanged
- git missing → warning, exit 0
- git error multi-line / 300 chars / multi-byte → one line ≤200 runes
- error message blank → reason "unknown error" ?? (no source → OQ; default: fixed text)
- ctx cancelled during git → skip with warning (D12 "any other answer … timeout") — OQ
- project dir with spaces → printed as is
- project dir missing (FORGE_PROJECT_DIR=<tmp>/missing): git start fails (chdir) → warning; FORGE.md write creates the folder → e2e T07 (wave_01:133-157) assertion "not created" fails → OQ, default: folder is created (R04 + 002 E31 "not created until something writes there"); T07 updated on purpose like T34
- git missing in e2e: T13 wave_01:322-344 asserts empty stderr after init; warn log → fails without git → OQ, default leave test; git required for make test-e2e
- translated git message (D30, open for the human, unchanged): skip with warning
- tests with config.Config{}: project dir = cwd (inside harness repo) → D26: newTestApp + T34 set ProjectDirectory t.TempDir()
- shared memory store in helpers → FORGE.md in its own memory store (Risk 3)
- candidate App (S63) builds a ProjectService too; it never calls InitProject → no git there
- Abs failure at wiring → ErrBuildingApplication (same as addUsePolicyService)
- time: fixed clock unchanged

## Test plan (TDD order)
mapper T01 → service T02–T10 → command T11–T15 → cli_test T16,T17 → pipeline T18 → helpers compile → e2e T19 (existing T07 updated)

## Open questions → defaults
- OQ1 missing project folder → created by the FORGE.md write; git skipped with warning (ran first); T07 updated
- OQ2 cancelled ctx during git → skip with warning, init continues
- OQ3 git error with a blank message → reason `unknown error`
- OQ4 git runner over its own NewProcessRunner() in addProjectServices (not App.ProcessRunner, built later; not the candidate's shared runner)
- OQ5 helpers' default fake: InsideRepository true, directory `/test/project`, separate memory store for FORGE.md
- OQ6 e2e T13 needs git on PATH (leave unchanged)
- OQ7 Owns widened: command_test_helpers_test.go T29, sharedcommands_helpers_copied_test.go, pipeline_service_test.go, wave_01_e2e_test.go T07, project_mapper_test.go
- D30 stays open for the human (not decided here)
