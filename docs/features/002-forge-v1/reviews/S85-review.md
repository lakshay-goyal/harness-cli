# S85 review (wire-wave-12)

## Findings

Round 1. Fix commit e4e9a1c.

| ID | Severity | Owner | Summary | Status |
|---|---|---|---|---|
| F01 | blocker | fixer | Older verify rows red after S84 lint wired (seeded built projects had no generated tests) | fixed |
| F02 | blocker | fixer | Wave 8/9 root rows expected bench [ab run score] | fixed |
| F03 | blocker | fixer | T10 north-star: FORGE_DIR outside project folder | fixed |
| F04 | blocker | fixer | T12 bench contribute missing valid flags | fixed |
| F05 | blocker | fixer | T13 wrong message and unreachable E05 path | fixed (E05 proven in internal/app) |
| F06 | blocker | fixer | T17 research files assertion contradicted S75 T40 | fixed |
| F07 | blocker | fixer | T19 label looked up in wrong file | fixed |
| F08 | blocker | fixer | T21 seeded intent had no hidden requirement | fixed |
| F09 | blocker | fixer | T24 missing fake secrets | fixed |
| F10 | blocker | fixer | T29/T30 wrong eval folder | fixed |
| F11 | blocker | fixer | T32 spec never changed | fixed |
| F12 | blocker | fixer | T35/T37 never enabled 3_consecutive_failures | fixed |
| F13 | blocker | fixer | T42 deleted a test that was not the only SC1 cover | fixed (decision recorded) |
| F14 | major | human | App-layer adapter lintBuildStateReader | fixed (settled by a recorded decision naming the layer exception) |
| F15 | minor | fixer | Double error wrapping in addAblationServices | fixed |
| F16 | minor | fixer | readFileOrFail lacked prefix | fixed |
| F17 | minor | fixer | Docs overstated wave 12 results | fixed |
| F18 | nit | fixer | newDesignDependencies parameter cleanup | fixed |

Residual notes from the fixer (not findings): T17 e2e no longer asserts "no facet run" (covered by S75 unit row T09); T37 expects reject exit 0 plus "run failed", matching S51.

## Checks

Run by the lead in the worktree: `make verify` with the pytest virtualenv on PATH, exit 0.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.7%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (Node typescript-runtime suite 857 tests pass, 0 fail; Python sidecar suite ran inside make verify)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
