# S74 built: north-star metric (verified-and-kept rate)

## Command
`forge metrics north-star [<project-dir>...] [--json]` (exit 0 measured, 1 storage failure, 2 blank or duplicate folder,
3 folder without `.forge/state.json`). `forge metrics` alone prints help. The command is built by
`newMetricsCommand(service, defaultProjectDirectory)`; wiring it into `app.go` and `root_command.go` is left to S85.

## Files by layer
- model: `internal/models/north_star.go`
- errors: `internal/apperrors/north_star_errors.go` (`ErrNorthStarProjectNotFound`, `ErrReadingNorthStarProject`, `ErrNorthStarReadOnly`)
- request: `internal/requests/north_star_request.go` (empty list, blank and duplicate folders, field `project-dir`)
- service: `internal/services/north_star_service.go` (`MeasureNorthStar` -> `measureProject` -> checks -> `summariseNorthStar`,
  plus the pure run-index helpers), `north_star_service_guards.go` (project-exists guard and the five checks),
  `north_star_service_opener.go` (`NorthStarProjectOpener`, local opener, `NewReadOnlyFileStore`)
- dto and mapper: `internal/dtos/north_star_dto.go`, `internal/mappers/north_star_mapper.go`
- cli: `internal/cli/metrics_command.go`

## Rules
- A folder is eligible after 14 days from `deployed_at`; younger ones are `too_young`, missing deployments `not_deployed`; neither is in the rate.
- Five checks (verified, deployed_spec_matches, deployment_live, still_running, outputs_accepted); kept only if all pass.
  An unreadable input makes its check `unknown`, never a pass (fail closed).
- rate = kept / eligible; absent (`null`, "no eligible workflows yet") when nothing is eligible. Exit 0 whatever the rate.
- Projects are read through a read-only file store: write, append and delete return `ErrNorthStarReadOnly`.

## Data on disk
Nothing is written. Reads `<dir>/.forge/state.json`, `reports/verify-*.json`, `deploy/deployment.json`, `deploy/runs.jsonl`, `acceptance/labels.jsonl`.

## How to try
`go test ./internal/requests ./internal/services ./internal/mappers ./internal/cli -run 'NorthStar|Metrics|ReadOnly'`.
Once S85 wires it: `forge metrics north-star ./a ./b --json`.

## Notes
Per D39 the spec's section 5 files `north_star_service_runs.go` and `north_star_service_checks.go` are merged into
`north_star_service.go` and `north_star_service_guards.go`. The window constant is `northStarRequiredAge` because the test file owns `northStarKeepWindow`.
The opener stays in `north_star_service_opener.go` because it is the storage seam of §4.2 (D13), shared by the tests and S85's wiring.
The age rule (`not_deployed` / `too_young`) lives in `decideNorthStarEligibility` in the guards file.

Reason texts the spec's §4.5 table does not list (kept on purpose, the spec leaves these cases open):
- `deployed_spec_matches` fail: `no verify report to compare`, `a spec hash is missing, so the specs cannot be compared`
- `deployed_spec_matches` / `deployment_live` / `still_running` unknown: `could not compare: <err>`, `could not read the deployment: <err>`
- `deployment_live` fail with an empty status: `status (empty), not live`
- `still_running` pass with an unknown rate: `success rate unknown: only N finished runs (need M)`
- zero `deployed_at`: error `deployment.json has no deployed_at` (code `north_star_no_deployed_at`, exit 1)
