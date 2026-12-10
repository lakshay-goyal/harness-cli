# S83 built: ForgeBench seed expansion

## What was built
Fifteen new embedded ForgeBench tasks, so `assets.BenchTaskFiles` now holds twenty task folders
(S59's five plus fifteen) covering all seven PRD categories. Data only: no Go code, model, repository,
command or wiring changed.

## Files by layer
- assets: `internal/assets/bench/tasks/<id>/task.yaml`, `persona.yaml`, `reference_spec.yaml` for the fifteen ids of spec section 4.3 (45 files).
  The five S59 folders are untouched.
- tests (written by the test stage, not edited here): `internal/repositories/bench_task_repository_seed_test.go`, `..._seed_data_test.go`.

## Rules
- Every persona has 3-4 hidden requirements with recall checks and `gates {sign_intent: approve, design_pick: recommended}`.
- Every reference spec is a `schedule` trigger with `tz`, passes `CheckSpec`, and builds only the permitted part of the request.
- Oracle rules use only the S44 grammar; every cap or time in a rule is stated by the persona.
- Partly infeasible tasks start with a gap naming what cannot be done; underspecified tasks start with an `under-specified` / `ask` gap.

## Decision recorded
The ad-spend-report persona id is `plant-shop-owner`, not `shop-owner` (spec 4.3), because S59's `weekly-sales-report`
persona already uses `shop-owner` and R09/T09 need twenty unique persona ids. The test table still expects `shop-owner`, so
`TestSeedBenchTasksLoadAndAreConsistent` has one red assertion (a disputed test; the table should say `plant-shop-owner`).

## How to try it
`go test ./internal/repositories/ -run 'SeedBench|SeedPersonas|SeedSocial'`
`forge bench run --filter support_triage --out <dir>` (after S85 wires the e2e rows T14, T15).

## Checks
See the S83 result: fmt_check, vet, build, test, test_e2e, cover, extra; lint is NOT RUN (golangci-lint not installed).
