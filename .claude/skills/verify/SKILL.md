---
name: verify
description: Runs every repo check (format, vet, build, unit, e2e, coverage, lint) and reports each one honestly as passed, failed, or NOT RUN with the reason. Use before saying any work is done.
---

# verify: honest checks

## Steps
1. Run `make verify`. If it stops early, run the remaining targets one by one so that every check gets a result:
   `make fmt-check`, `make vet`, `make build`, `make test`, `make test-e2e`, `make cover`, `make lint`.
2. Report this table, filled from the real output:
   ```
   | check      | result                | evidence (last line of output) |
   |------------|-----------------------|--------------------------------|
   | fmt-check  | passed / failed       |                                |
   | vet        |                       |                                |
   | build      |                       |                                |
   | test       |                       |                                |
   | test-e2e   |                       |                                |
   | cover      | passed (72.3% ≥ 60%)  |                                |
   | lint       | not run (golangci-lint not installed) |                |
   ```
3. If anything failed, show the first failing output. Don't summarise it away.

## Rules
- A check that didn't run is **not run**, never "passed".
- Compare against the base branch. A failure that already exists on `main` is labelled "pre-existing", and still reported.
- Never change code or tests in this skill. It only measures.
