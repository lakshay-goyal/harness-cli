# S75 review (bench-ablations)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | human | internal/services/secret_scanner_test.go:422 | `TestRedactTextHandlesLargeTexts` 30s wall-clock limit fails under `-race` on a loaded machine; pre-existing, outside the Owns cell | disputed: not caused by S75 (scanner and test untouched; fails the same on the base branch); `make verify` exited 0 in the lead's run, so it did not reproduce. Orchestrator may add a race-aware limit in the integration branch |
| F02 | minor | fixer | internal/services/bench_ab_service.go:148 | RunAB hid the ablated-run relabel/refuse rule | fixed (comments in RunAB, cfe3fea) |
| F03 | minor | fixer | internal/services/gap_service_ablation.go:90 | Untested error paths and `LoadSavedGaps` | fixed (new tests in gap_service_ablation_test.go) |
| F04 | minor | human | internal/services/ablation_plan.go:270 | Spec R21 vs E26 disagree on the block reason for pass report plus error | open (minor, product decision; R21 reading pinned by an earlier D?? decision) |
| F05 | nit | fixer | internal/services/ablation_plan.go:228 | l1-only wrapper did not log failures | fixed (`logL1OnlyFailure`, tests added) |
| F06 | nit | fixer | internal/services/bench_ab_service_ablation_test.go:1 | Test files named after production files that do not exist | fixed (file comments added) |
| F07 | nit | human | docs/features/002-forge-v1/built/S07-core-adapter-contract.md:11 | S07 doc says twelve event types, now thirteen | open (outside Owns cell; for S85 closeout) |
| F08 | nit | human | internal/adapters/scripted_script.go:166 | `notAllowedTypes` lacks `ablation_applied` | open (outside Owns cell; for S85) |

Round 1 only. Open: 0 blockers, 0 majors (F01 closed by dispute, citing that S75 does not touch the file and the run passes), minors/nits F04, F07, F08.

## Checks

From the lead's own run of `make verify` (exit 0), with the pyvenv on PATH:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.4%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: passed (test-race, typescript-sidecar, python-sidecar 243 passed / 1 skipped, typescript-runtime)

## Verdict

ready. 0 blockers and 0 majors open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
