# S04 · init-git-and-index · review

Written by `feature-review` on 2026-12-11 in worktree `../harness_cli-worktrees/004-S04`
(branch `feature/004-S04-init-git-and-index`, diff base `feature/004-forge-md-index`).
Round 1 of at most 2: `code-reviewer` (7 findings), then `code-fixer` (all 7 owner: fixer), then the lead's own `make verify`.

## Findings
| id | severity | file:line | problem | fix | owner | status |
|---|---|---|---|---|---|---|
| F01 | major | internal/app/app.go:764-770, internal/cli/cli_test.go:171 | Nothing proved the project folder is made absolute (R01.4, E21): with `filepath.Abs` removed every test still passed; the default `FORGE_PROJECT_DIR` is `.`, so init would print `… repository in .` | New `TestInitMakesARelativeProjectFolderAbsolute` (cli_test.go:223): `t.Chdir(tmp)`, `Config{ProjectDirectory: ".", ForgeDirectory: ".forge"}`, line 2 = `Git: initialized a new repository in <os.Getwd()>`, FORGE.md points at `.forge/state.json`. The fixer confirmed it fails with `filepath.Abs` removed | fixer | fixed |
| F02 | minor | internal/services/shared/project_service_test.go:347 | T04 did not check the log level of `git skipped` (R03.1 says warn) | asserts `level=WARN` on the matched line | fixer | fixed |
| F03 | minor | internal/services/shared/project_service.go:94-95 | the `project initialized` info log (project, git, forge_index) was untested | T02 asserts `git=initialized`, `forge_index=written`; T07 asserts `forge_index=kept` | fixer | fixed |
| F04 | nit | internal/services/shared/project_service_guards.go:38 | `guardInitNotCancelled` logged at error level, unlike the other cancel guards (`research_facet_service_guards.go:234`, `bench_scorecard_service_guards.go:56`); a Ctrl-C printed an extra stderr line | log removed; the guard only returns the typed error | fixer | fixed |
| F05 | nit | internal/services/pipeline/pipeline_service_test.go:184-185 | T18 matched "git" anywhere ("digit" would trip it) and appended into the sink's backing array | fresh slice; looks for `FORGE.md`, `Git:`, `git skipped` | fixer | fixed |
| F06 | nit | internal/services/shared/project_service_test.go:581 | awkward T10 comment; reused `existsFailingFileStore` returns `fs.ErrPermission`, not `ErrDiskFull` (harmless, D101) | comment reworded | fixer | fixed |
| F07 | nit | internal/services/shared/project_service.go:28 | `ProjectService` doc comment not the spec's; `replaceControlCharacters` copies S01's `printableGitText` (accepted, D100) | doc comment updated; the copy is left for a later clean-up | fixer | fixed (copy left, D100) |

Reviewer's extra checks: changed-line coverage 93.9% (123/131; the 8 missed lines are the `filepath.Abs` error branches that
spec section 7 says cannot be tested); every manifest row passes; scratch mutations showed T24 guards the cancel step,
T08/T09 guard the order, T04 guards the single warn log, T05 the trim-before-replace order, T15/T18 the ctx; the source tree
stays clean after the tests (no FORGE.md, no nested `.git`). Scope: PhaseService and ProfileService are built unwrapped
(D98); no S05 file is touched.

## Checks
From the lead's own run after the fixes: `GOFLAGS=-count=1 make verify` → exit 0.

| check | result |
|---|---|
| fmt-check | passed |
| vet (`./...` and `-tags e2e`) | passed |
| build | passed |
| test (`go test ./...`) | passed |
| test-race (`go test -race ./internal/...`) | passed |
| test-e2e | passed (`ok harness_cli/tests/e2e 201.835s`; git 2.56.0 on PATH, D65) |
| test-sidecars · typescript | passed (4 subtests skipped by the host: NOT RUN) |
| test-sidecars · python | NOT RUN (pytest is not installed) |
| test-runtime | passed |
| cover | passed (total 93.4%, minimum 60%) |
| lint | passed (0 issues) |
| owned tests | 26/26 green: 25 unit/command test functions (incl. F01's new one) + T20 e2e; T21/T22 handed to S06, not run here |
| changed-line coverage (reviewer) | 93.9% (≥ 80%) |
| source tree clean after tests | passed (`git status --untracked-files=all` shows only the fixer's 5 edited files before commit) |

The fixer's own report matched: gofmt, vet, `go test ./internal/...` and lint passed; it did not run e2e, race, sidecars,
runtime or cover (the lead's run above covers them).

## Verdict
ready: 0 blockers and 0 majors open, `make verify` green. Merging `feature/004-S04-init-git-and-index` into
`feature/004-forge-md-index` is for the human to decide (not done here).
