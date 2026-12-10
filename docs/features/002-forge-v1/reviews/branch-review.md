# Branch review (002-forge-v1)

## Findings

Round 1. Fix commits: 1a3757e, 7b671ac, f9adc0a, f73172e, 43c0945, 31c3961, ede433d, 2d3c0c3, 65545f3, dac43fa, ded1d73, 22fd5a9, ea87f54. Docs commit: a5fe33f.

| ID | Dimension | Severity | Owner | Summary | Status |
|---|---|---|---|---|---|
| B01 | correctness | blocker | fixer | First workflow version never recorded or promoted | fixed (1a3757e, versioned deploy decorator, wired app.go:1048) |
| B02 | correctness | blocker | fixer | Fix loop edits a deployed workflow in place | fixed (7b671ac, guardNoActiveDeployment, exit 4) |
| B03 | spec-coverage | blocker | human | Same gap as B01 (S61 Q02 flag) | fixed by B01; decision recorded (closes S61 Q02) |
| B04 | correctness | major | fixer | SIGINT/SIGTERM never become a context cancel | fixed (f9adc0a, signal.NotifyContext in execute.go) |
| B05 | layers | major | fixer | Commands print models without DTO | partly fixed: adopt and update via DTOs (f73172e); accept, history, compile, eval labels, bench run, new are text-only printers, deferred by recorded decision |
| B06 | layers | major | fixer | Business decision and path guard in app factory | fixed (43c0945) |
| B07 | docs | major | docs | 002 README still a build log | fixed (a5fe33f) |
| B08 | docs | major | docs | AGENTS.md says skeleton | fixed (a5fe33f) |
| B09 | docs | major | docs | Glossary missing terms | fixed (a5fe33f, 22 terms) |
| B10 | docs | major | docs | Overview layer map missing packages | fixed (a5fe33f) |
| B11 | docs | major | docs | 001 README wrong on state.json | fixed (a5fe33f) |
| B12 | spec-coverage | major | human | Python text-extractor branch unreachable | human-owned, open (see For the human) |
| B13 | correctness | minor | fixer | Research started three times | fixed (31c3961) |
| B14 | correctness | minor | fixer | Deploy phase stuck running | fixed (ede433d) |
| B15 | correctness | minor | fixer | Intake starts before config check | disputed: S29 R07/T07 pin it; needs human decision |
| B16 | correctness | minor | fixer | Bad FORGE_NODE_COMMAND breaks every command | disputed: S36 R03 pins exit 1; needs human decision |
| B17 | correctness | minor | fixer | Usage errors exit inconsistently | fixed (2d3c0c3) |
| B18 | layers | minor | fixer | Request structs live in services | deferred to a refactor spec (signatures pinned by specs) |
| B19 | layers | minor | human | Superseded command constructors remain | human-owned, open |
| B20 | layers | minor | fixer | Duplicated cli output helpers | fixed (65545f3) |
| B21 | layers | minor | fixer | make test-e2e has no timeout | fixed (dac43fa, 30m) |
| B22 | tests | minor | human | No e2e for the approval flow | human-owned, open |
| B23 | tests | minor | fixer | Approval service error paths untested | fixed (ded1d73) |
| B24 | tests | minor | fixer | Deploy and version errors untested | fixed (22fd5a9) |
| B25 | tests | minor | fixer | Skipped sidecar tests reported as passed | fixed (ea87f54) |
| B26 | docs | minor | docs | Stale open flags in 002 README | fixed (a5fe33f) |
| B27 | docs | minor | docs | Wrong exit codes and flags in command table | fixed (a5fe33f); 06-contracts section 1 left untouched |
| B28 | docs | minor | docs | design-patterns lists built patterns as planned | fixed (a5fe33f) |
| B29 | docs | minor | docs | Stale "future pieces" section | fixed (a5fe33f) |
| B30 | docs | minor | docs | ErrRunCancelled example does not exist | fixed (a5fe33f) |
| B31 | docs | minor | docs | Features index status | fixed (a5fe33f) |
| B32 | docs | minor | docs | Docs index lacks polyglot-sidecars | fixed (a5fe33f) |
| B33 | docs | minor | docs | Testing strategy lacks golden files | fixed (a5fe33f) |
| B34 | spec-coverage | minor | fixer | update shows a rollback message | fixed by 1a3757e (message is now neutral, pinned by tests) |
| B35 | correctness | nit | fixer | Replaced constructors kept for tests | open (same root as B19) |
| B36 | layers | nit | fixer | Probe command duplicates storage layout | open |
| B37 | layers | nit | fixer | cli files break naming rule | open |
| B38 | layers | nit | fixer | recipe_promotion_service_rules.go split | open |
| B39 | tests | nit | fixer | Near-tautology e2e test | open |
| B40 | tests | nit | fixer | Fixed 300 ms sleep in sidecar test | open |
| B41 | tests | nit | fixer | Hard-coded approval dates in e2e | open (expires against the real clock after 2026-12-11) |
| B42 | spec-coverage | nit | fixer | Stale S69 comment in app.go | open |
| B43 | spec-coverage | nit | docs | No index of renamed manifest tests | open |
| B44 | spec-coverage | nit | docs | Wiring status table skips waves 4-6 | open |
| B45 | spec-coverage | nit | docs | 06-contracts heading about env vars | open (specs and contracts are not hand-edited) |

Residual notes: 0 blockers and 0 majors are open in code. B05 is a major whose remainder (text-only printers, no JSON contract) was deferred by a recorded fixer decision; the lead accepts that reading but the human may disagree. The lead read the cited places for B01, B02, B04 (decorator wired at app.go:1048, guardNoActiveDeployment at deploy_service_guards.go:50, NotifyContext at execute.go:42); the fixers' own e2e tests cover them.

## For the human

Human-owned findings:
- B12: S31 R07 / D02 says text.extract lives in the Python host, but the shipped binary builds the extractor with a nil sidecar client. Decide whether to wire the Python sidecar or amend the decision.
- B19 and B35: superseded command constructors (newDeployCommand, newRunsCommand, newMonitorCommand, newDesignCommand, newVerifyCommand) remain with their tests. Decide whether to delete them with their tests.
- B22: add an e2e test for `forge approvals`, `forge approve` and `forge logs` using S81's fake-node technique.
- B15 and B16: the current behaviour matches S29 R07 and S36 R03. Changing it needs a spec change.
- B05 remainder and B18: refactor spec for DTOs and `internal/requests` moves.

Known open items (unchanged):
1. A deployed run-once is always live, no fixture mode (S53 T16, S73 journey steps 5-6 NOT RUN).
2. The PRD/S05 x-posting example's `out.scheduled_for <= now()` assert and calendar.csv fixture fail closed at L1 under S39's grammar (forge build exits 6).
3. S67 saves an empty stdout.jsonl for a timed-out task.
4. S70's zero tolerance on wall time makes identical builds regress by clock noise.

Decision lines to record: the fixers' D?? lines (B01, B02, B04, B05, B06, B13, B14, B17, B20, B21, B25) and the docs D?? lines (B26, B27).

## Checks

Run by the lead in the worktree: `make verify` with the pytest virtualenv on PATH, exit 0 (log: scratchpad lead-verify.log).

- fmt-check: passed
- vet (including -tags e2e): passed
- build: passed
- test: passed
- test-race: passed
- test-e2e: passed
- test-sidecars: typescript-sidecar passed (4 skipped: NOT RUN, conformance transcripts need agent.run / the SDK); python-sidecar passed (1 skipped: NOT RUN)
- test-runtime: passed
- cover: passed (total 93.8%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)

Verdict: ready to merge
