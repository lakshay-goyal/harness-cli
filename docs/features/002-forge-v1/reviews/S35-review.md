# S35 review (ts-simulation-harness)

## Findings

Round 1. All ten findings were fixed by the fixer in commit d034394. None were disputed.

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | sim/run_simulation.ts:553 | No test for a transcript write failing inside a workflow attempt (R28) | fixed (T63) |
| F02 | minor | fixer | sim/run_simulation.ts:388 | Malformed workflow gave a raw TypeError, exit 1 | fixed (requireValidWorkflow, T64) |
| F03 | minor | fixer | sim/fault_injector.ts:91 | Overlapping calls dropped or misplaced a planned kill | fixed (T66, T67); same-site overlap documented and recorded as a decision |
| F04 | minor | fixer | sim/run_simulation.ts:548 | Ledger or idempotency write failure counted as a fire failure | fixed (T68) |
| F05 | minor | fixer | sim/run_simulation.ts:360 | Untested option and events error branches | fixed (T65) |
| F06 | minor | fixer | sim/run_simulation.test.ts:6 | node:child_process import outside D16 | fixed (decision recorded) |
| F07 | nit | fixer | sim/run_simulation.ts:770 | Own atomic writer, 'w' open flag | fixed ('wx', decision recorded) |
| F08 | nit | fixer | sim/fault_plan.ts:30 | Duplicate nodeIdPattern and maxSeed | fixed |
| F09 | nit | fixer | sim/run_simulation.ts:404 | Fault counted before its event was written; end-of-run order undocumented | fixed (T69, built note) |
| F10 | nit | fixer | built/S35-ts-simulation-harness.md:67 | Missing sample fixture file not explained | fixed (built note, decision) |

Residual (not a finding): two overlapping calls to the same connector and operation cannot be told apart under the spec section 4.4 signatures. Recorded as a decision; S34 runs nodes one at a time.

## Checks

From my own run of `make verify` (exit 0):

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed (cached result) |
| cover | passed: total 90.4% (minimum 60%) |
| lint | not run: golangci-lint is not installed |
| extra: typescript-runtime (node --test, 615 tests, includes sim tests) | passed |
| extra: typescript-sidecar | passed |
| extra: python-sidecar (pytest from scratchpad venv) | passed |

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
