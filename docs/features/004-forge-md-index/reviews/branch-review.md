# 004 · forge-md-index · branch review

- **Worktree:** `../harness_cli-worktrees/004-branch` · **branch:** `feature/004-branch-review`, cut from `feature/004-forge-md-index` at `9add994`
- **Diff base:** `df747fc...HEAD`, not `main`. `main` lacks feature 003, and `df747fc` is the 003 tip that 004 branched from. 126 files, +13578 −123.
- **Round:** 1. Five `code-reviewer` checks ran in parallel (correctness, layers, tests, docs, spec coverage). Then one `code-fixer` fixed every finding with owner `fixer` (commit `4db28ad`). The lead then ran `make verify`.

## Findings
Ids carry the prefix of the check that found them: C correctness, L layers, TC tests, DC docs, SC spec coverage. No two checks reported the same problem.

| id | severity | where | finding | owner | status |
|---|---|---|---|---|---|
| C01 | major | `internal/cli/cli_test.go` `waveNineNewScriptedApp`, `waveTwelveNewScriptedApp` | Both helpers built the App with `config.Config{}`, so `exec` tests reached `InitProject` and ran real git in the package source folder. A PATH shim showed `rev-parse` running in `internal/cli`. In a checkout without `.git`, the test would create `internal/cli/.git` | fixer | fixed in 4db28ad (`ProjectDirectory: t.TempDir()` plus `GIT_CEILING_DIRECTORIES`) |
| C02 | minor | `git_runner.go:110-116` with `project_service.go:101-113` | A missing `FORGE_PROJECT_DIR` prints `Warning: git skipped (fork/exec …/git: no such file or directory)` on darwin, which reads as "git is not installed" | human | open (S01 behaviour change; needs a spec row) |
| C03 | nit | `process_runner.go:133-139` through `git_runner.go:100-107` | A git timeout shows only `context deadline exceeded`, with no "timed out after 10s" | human | open (needs a spec row) |
| C04 | nit | `forge_index_repository.go:167-183` with `forge_index_service.go:154-169` | A forge folder whose absolute path holds `` `: `` breaks point parsing, so later points are dropped as duplicates (silent loss, exotic path) | human | open (spec change) |
| L01 | minor | `forge_index_mapper.go:21-22,50-57` and `forge_index_service.go:27-28,197-204` | `cleanForgeFolderPath` and `defaultForgeFolderPath` exist twice; if one copy changes, the init point and the phase points can get different prefixes | human | open (changes the mapper's tests; needs a decision; same family as D63/D100) |
| L02 | minor | `internal/app/app.go:195` `newApplication` | 51 lines (it was 47 before 004, already over 40); lint's funlen limit of 60 lets it pass | human | open (wiring refactor; only a wire spec may edit `app.go`, ADR 0006) |
| L03 | nit | `git_runner.go:75-82` | `stderrText` also held stdout text | fixer | fixed in 4db28ad (`failureText`) |
| L04 | nit | `project_service.go:127-151` | Making the skip reason printable is a printing concern sitting in the service. R03.2 and D62 put it there on purpose | human | open (revisit with the D100 merge) |
| L05 | nit | `internal/storage/link_check.go:9` | The doc comment named one domain user | fixer | fixed in 4db28ad |
| TC01 | major | `project_service_test.go` T05 | Deleting the `\r` cut (`project_service.go:129`) left every test green, so R03.2 was not proved | fixer | fixed in 4db28ad (`"a\rb"` case; proved red against the mutant) |
| TC02 | minor | T05; `git_runner_test.go` table | No case had fewer characters than the limit but more bytes; a `len(text)` mutant survived in both cutters | fixer | fixed in 4db28ad (`日`×100, `é`×400; each proved red, a slice-bounds panic) |
| TC03 | minor | `tests/e2e` | No e2e row re-runs init on the real stack and checks that FORGE.md and `.git/HEAD` stay byte-identical | human | open (new S06 e2e row, feature-tdd) |
| TC04 | minor | `tests/e2e` | No e2e row runs the binary without git on PATH; every row calls `requireGit` | human | open (new S06 e2e row, feature-tdd) |
| TC05 | nit | `git_runner_test.go:525` | The skip text was not `NOT RUN (…)` | fixer | fixed in 4db28ad |
| TC06 | nit | `git_errors_test.go` | `gitCommandFailedProcessExit.Error()` was the only uncovered changed statement not already accepted | fixer | fixed in 4db28ad |
| TC07 | nit | `app_forge_index_test.go` T10 | A second act and assert sat after the main assertions | fixer | fixed in 4db28ad (own `t.Run`) |
| TC08 | nit | `forge_md_e2e_test.go` `wiredForgeIndexApplication` | `config.Load()` read inherited `FORGE_*` variables | fixer | fixed in 4db28ad. The lead also made the helper check the error from `os.Unsetenv` (AGENTS.md §2) |
| DC01 | major | `docs/features/004-forge-md-index/README.md` | The feature README was still a placeholder | human (docs-writing) | fixed by the docs-writing stage |
| DC02 | major | `docs/features/001-project-init/README.md` rules table | The init exit codes added by 004 were missing (1 FORGE.md, 10 cancel, git is only a warning) | human (docs-writing) | fixed by the docs-writing stage |
| DC03 | minor | `docs/features/001-project-init/README.md` | Ten stale paths from before the phase-folder move | fixer | fixed in 4db28ad |
| DC04 | minor | `docs/architecture/design-patterns.md` | The Decorator row lacked the two 004 decorators | fixer | fixed in 4db28ad |
| DC05 | nit | same file | The Adapter row lacked `GitRunner` | fixer | fixed in 4db28ad |
| DC06 | minor | `docs/architecture/overview.md` | "Two file stores" did not say that FORGE.md and git live in `FORGE_PROJECT_DIR` | fixer | fixed in 4db28ad |
| DC07 | nit | same file | The adapters list lacked git | fixer | fixed in 4db28ad |
| DC08 | minor | `docs/architecture/errors-and-validation.md` | The `ExitCode`-field exception (unwrap to a code-carrying type) was undocumented, and the new errors were missing from the examples | fixer | fixed in 4db28ad (no new exit code) |
| DC09 | minor | `docs/testing/testing-strategy.md` | Git-dependent tests skipping as `NOT RUN (git missing)` was not documented | fixer | fixed in 4db28ad |
| DC10 | minor | `docs/forge-explained.html` folder tree | `FORGE.md` and `.git/` were missing | fixer | fixed in 4db28ad |
| DC11 | minor | `docs/forge-explained.html` CompletePhase, ProfileService | They described the behaviour from before 004 | fixer | fixed in 4db28ad |
| DC12 | minor | `docs/forge-explained.html` `FILES`, `GRAPH`, counts | The file list and service graph date from `df747fc`; the 14 new files are missing | human (docs-writing) | fixed by the docs-writing stage (`FILES`, `TESTS` and `GRAPH` regenerated from HEAD: 668 files, 529 test files, plus the 004 seams in `GRAPH`) |
| DC13 | nit | `docs/glossary.md` FORGE.md | It did not say `forge new` writes the file or that the block grows | fixer | fixed in 4db28ad |
| DC14 | nit | `docs/onboarding.md` | The init walk-through lacked the git runner and the FORGE.md files | fixer | fixed in 4db28ad |
| DC15 | nit | `AGENTS.md` assets row | It lacked the FORGE.md template | fixer | fixed in 4db28ad |
| DC16 | nit | `.claude/skills/feature-spec/golden-example.md` | It calls itself "the existing `forge init`", but shows the init from 001 | human | open (skill file; a format example) |
| SC01 | minor | `forge_index_mapper.go:20` (text pinned by S03 R05.3) | The no-goal placeholder says to set the goal with `forge intake`, but nothing rewrites the `## Goal` line afterwards | human | open (product choice: reword the text or fill the Goal line; a spec re-run) |
| SC02 | minor | `internal/cli/cli_test.go:223` | `TestInitMakesARelativeProjectFolderAbsolute` (added for S04 review F01) had no manifest row and reused the id T17 | fixer (comment) + human (row) | comment fixed in 4db28ad; the manifest row is open (S04 feature-tdd re-run) |

**Count:** 0 blockers. 4 majors, all closed: C01 and TC01 in 4db28ad, DC01 and DC02 by the docs-writing stage. 15 minors and 16 nits. 11 findings are open for the human (C02–C04, L01, L02, L04, TC03, TC04, DC16, SC01, and the SC02 manifest row), none of them blocker or major.

## What the checks found
- **Correctness:**
  - Every runner error becomes a skip line.
  - `ErrGitCommandFailed` reaches exit 9 through `Unwrap`.
  - Init runs in the order: existing-project guard, git, cancel guard, FORGE.md, `state.json`. A re-run stops at exit 4 before git.
  - The PhaseService wrap comes before every consumer, and the ProfileService wrap comes before the tool gate.
  - A candidate App reads the live FORGE.md for prompts only and never writes it.
  - A symbolic-link FORGE.md is kept, refused when read, and its target is never written.
  - Temp files ending in `.tmp` are still skipped by `ListFiles`.
- **Layers:**
  - `make lint` reports 0 issues, and depguard is clean.
  - No `fmt.Errorf` is used for a domain error, and no generics, `init()`, goroutines or `panic` were added.
  - Every new interface has at least two implementations.
- **Tests:**
  - Changed-statement coverage is 98.6% (426 of 432). The uncovered statements are the accepted `filepath.Abs` error returns, `git_errors.go:42` (now covered, TC06) and the accepted D47/E46 `errors.Join`.
  - Total coverage is 93.4%.
  - Of 17 mutants, 13 were killed. The 4 survivors became TC01 and TC02, and one had no effect.
  - Three shuffled runs and seven runs of the suspect packages were all green.
- **Spec coverage:**
  - Every top-level R01–R12, and every spec-local sub-id, is built and proved by a named test that passes.
  - All 139 manifest rows (130 unit, 9 e2e) exist and pass, with 0 skipped.
  - Nothing was built outside a spec or decision, and every 03-answers.json choice is honoured. SC01 is the one caveat.
- **Flaky test (from the S05 note):** no FAIL appeared in any run of this review: three shuffled runs, seven targeted runs, the coverage runs, and the lead's `make verify`. The failure did not reproduce, so no test can be named.

## Open for the human (not fixed here, by request)
- **D93 / D49:** harden `AppendFile` against symbolic links. This is a follow-up storage feature.
- **D73:** merge the copied tag-neutralising loop (`neutraliseGoalTags` and the S05 copy).
- **D63 / D100 duplications:** the third `filepath.Abs` copy and the `printableGitText` rule. L01 (`cleanForgeFolderPath` twice) and L04 belong to the same cleanup.
- **D89:** align the `forge new` cancel path (OQ3).
- C02, C03, C04, L02, TC03, TC04, DC16, SC01, and the SC02 manifest row, as listed above.

## Checks (lead: `GOFLAGS=-count=1 make verify` on 4db28ad, exit 0, last line `verify: all checks above ran`)
| check | result | evidence |
|---|---|---|
| fmt-check | passed | no `Not formatted` output |
| vet | passed | `go vet ./...` and `go vet -tags e2e ./...` printed nothing |
| build | passed | `bin/forge` built at 4db28ad |
| test | passed | 81 packages `ok`, 0 FAIL |
| test-race | passed | 80 packages `ok`, 0 FAIL, no `DATA RACE` |
| test-e2e | passed | `ok harness_cli/tests/e2e 171.124s` |
| test-sidecars typescript | passed, 4 subtests NOT RUN | `tests 292 · pass 288 · fail 0 · skipped 4`; `typescript-sidecar: passed (4 skipped: NOT RUN)` |
| test-sidecars python | NOT RUN | `python-sidecar: NOT RUN (pytest is not installed)` |
| test-runtime | passed | `tests 860 · pass 860 · fail 0`; `typescript-runtime: passed` |
| cover | passed | `coverage: total 93.4% (minimum 60%)` |
| lint | passed | `0 issues.` |
| git missing on PATH (real binary) | NOT RUN | git is installed here; only fake-runner tests cover it (TC04) |
| Windows symlink and permission behaviour | NOT RUN | macOS only |

## Verdict
**ready to merge.** 0 blockers and 0 majors are open: C01 and TC01 were fixed in 4db28ad, and the docs-writing stage closed DC01 and DC02. `make verify` is green, except the Python sidecar suite, which is NOT RUN because pytest is not installed. 004 touches no Python.
Whether to open a PR or merge into `main` is for the human to decide. This stage did not ask, push or merge.
