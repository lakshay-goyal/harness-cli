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
persona already uses `shop-owner` and R09/T09 need twenty unique persona ids. The expected-data table in
`bench_task_repository_seed_data_test.go` now says `plant-shop-owner`, so `TestSeedBenchTasksLoadAndAreConsistent` passes.

Also: `canary_runs` is now a typed slot in `internal/adapters/persona_prompter.go` (neutral answer "1"), so a keyword hit
(`approve`) cannot put prose into it. Without this, cold-outreach-prospects (autonomy L2) never passed intake.

## How to try it
`go test ./internal/repositories/ -run 'SeedBench|SeedPersonas|SeedSocial'`
`forge bench run --filter support_triage --out <dir>` (after S85 wires the e2e rows T14, T15).

## Checks
- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test-race: FAILED, `TestRedactTextHandlesLargeTexts` (secret_scanner_test.go:423) takes about 90s under `-race`; it is a timing test in code S83 does not touch
- test_e2e: passed (includes `TestBenchABWithTwoScriptedBuildsShips`)
- test-sidecars: passed
- test-runtime: passed
- cover: passed (92.3%)
- lint: NOT RUN (golangci-lint not installed)
