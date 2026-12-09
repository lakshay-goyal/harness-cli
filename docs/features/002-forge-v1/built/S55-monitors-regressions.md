# S55 built: monitors and regression capture

`forge monitor` reads what the deployed workflow did since it was deployed (`deploy/runs.jsonl` and `runs/<id>/`).
It saves every new failed run as a regression fixture, then runs five checks: success rate, latency, LLM cost against
the budget, judge drift on sampled outputs, and auth. It writes one alert per new trip or failure to `alerts.jsonl`
and exits 6 when a check tripped.

The command, service, repositories, DTO, mapper, assets and errors exist and are tested, but they are **not wired**
yet. `internal/app/app.go` and `internal/cli/root_command.go` belong to wire-wave-7 (S61). S61 builds
`NewAlertRepository`, `NewRegressionFixtureRepository` and `NewMonitorService(…, DefaultMonitorThresholds())` with the
S18 judge adapter and `NewSecretScanner()`, registers `newMonitorCommand(monitorService)`, and adds e2e row T21.

## Command
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge monitor` | none | `--json` | the §4.6 text (header, one line per check, captured fixtures, notes, `alerts written: n`) or the DTO as indented JSON | 0 nothing tripped · 1 load/save failure or corrupt file · 2 extra argument or unknown flag · 3 nothing deployed or no intent · 6 a monitor tripped · 10 cancelled |

The report is printed whenever one came back, so a trip prints the report and then exits 6. An `unknown` check shows
its message in the value column.

## Files, by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/monitor.go`, `alert.go` | `MonitorReport`, `MonitorCheck`, `RegressionFixture`, `RegressionSpan`, `Alert`, the check and status names |
| errors | `internal/apperrors/monitor_errors.go` | the 10 errors of §4.5 |
| repository | `internal/repositories/alert_repository.go` | `AlertRepository`: `alerts.jsonl`, one compact line per alert (one `AppendFile`), HTML escaping off |
| repository | `internal/repositories/alert_repository_regressions.go` | `RegressionFixtureRepository`: `regressions/<run-id>.json`, indented, atomic `WriteFile`; unsafe run ids are refused |
| assets | `internal/assets/monitor_assets.go` | `MonitorDriftRubricMarkdown`, `MonitorDriftVerdictSchemaJSON` (strict draft-07) |
| service | `internal/services/monitor_service.go` | `MonitorService`, `MonitorDependencies`, `MonitorSettings`, `MonitorThresholds`, `DefaultMonitorThresholds`, `NewMonitorService`, the feature function `CheckMonitors` and its steps, `BuildRegressionFixture`, `TruncateUTF8` (§5's `regression_capture.go` is merged in, D39) |
| service | `internal/services/monitor_service_guards.go` | the constructor guards and the pure checks `CheckSuccessRate`, `CheckLatency`, `CheckLLMCost`, `CheckAuth`, `ScoreDriftVerdict`, `CheckJudgeDrift`, `BaselinePassRate`, `PercentileNearestRank`, `IsAuthFailureErrorCode` (§5's `monitor_checks.go` is merged in, D39) |
| dto | `internal/dtos/monitor_dto.go` | `MonitorReportDTO`, `MonitorCheckDTO` |
| mapper | `internal/mappers/monitor_mapper.go` | `ToMonitorReportDTO` (RFC 3339 UTC, nil lists become `[]`, `Tripped`) |
| command | `internal/cli/monitor_command.go` | `newMonitorCommand` |

## Rules worth knowing
- **Order of one call:** deployment (must be `canary` or `live`) → intent → runs since deploy → regression capture →
  the five checks (only judge_drift calls the judge) → alerts → `ErrMonitorTripped` when a check tripped.
- **Runs:** the last index line of each run id wins (file order); runs that started before `DeployedAt` are ignored;
  the rest are ordered by start time, then run id. A run is finished when it `succeeded` or `failed`.
- **Capture:** each failed run without a fixture is saved before any check or alert, oldest first, at most 20 per
  call (note `<n> more failed runs will be captured on the next check`). Fixtures are never rewritten. Reasons and
  outputs are redacted with `RedactText` and each output is cut to 16384 bytes on a rune boundary with `…[truncated]`.
- **Checks (D04):** success rate ≥ 0.95 over the last 20 finished runs (needs 5); nearest-rank p95 ≤ 0.8 × run
  timeout; month-to-date LLM cost trips above the budget and warns above 80% or on a 720-hour projection above it;
  drift trips on a drop of more than 0.10 below the latest verify report's L4 pass rate; auth trips when the newest
  `unauthorized` or `secret_missing` run started after the newest success. Comparisons allow 1e-9 of float noise.
- **Statuses:** `ok`, `warn`, `tripped`, `unknown`. Only `tripped` writes an alert and gives exit 6.
- **Drift judge:** one call with run id `drift-<12 hex of sha256(sorted sample ids)>`, the drift rubric and schema,
  and materials holding only the criteria (id, text) and the last span output of the last 5 succeeded runs. A judge
  error is `unknown`; a cancel is exit 10. A sampled run with no spans or an empty last output is skipped; a sampled
  run whose trace cannot be read makes the check `unknown` naming the run (like E15 for llm_cost), with no judge call.
  An invalid verdict is `unknown` with `judge verdict invalid: <reason>` (E23).
- **Trace reads:** each run's `trace.jsonl` is read at most once per call and shared by capture, the cost sum and the
  drift sample, so all three see the same spans.
- **Alerts:** `run_failure:<run-id>` for every failed run that has a fixture, then `<check>:<UTC date>` per tripped
  check; keys already in `alerts.jsonl` are skipped, so a repeated call writes nothing new.
- **Cancel:** checked before each fixture save, before the judge call and before the alerts. Saved fixtures stay.
- **Logs:** `monitors checked` (statuses, fixture and alert counts), a warning per tripped or unknown check, errors on
  save failures. Run reasons, outputs and secrets are never logged.

## Data on disk (under `FORGE_DIR`)
| file | written by | format |
|---|---|---|
| `alerts.jsonl` | `AlertRepository.AppendAlert` | one compact JSON line per alert, `schema_version: 1` |
| `regressions/<run-id>.json` | `RegressionFixtureRepository.SaveRegressionFixture` | indented JSON, `schema_version: 1` |

## Tests
The manifest Go rows T01–T20 and the extra rows T22–T26 are green:
- `internal/repositories`: T01–T02 (`alert_repository_test.go`), T03–T04 and T24 (`alert_repository_regressions_test.go`).
- `internal/services`: T05 (`regression_capture_test.go`), T06–T10 (`monitor_checks_test.go`), T11–T18, T22, T23,
  T25 and T26 (`monitor_service_test.go`, fakes in `monitor_service_fakes_test.go`).
- `internal/mappers`: T19 (`monitor_mapper_test.go`).
- `internal/cli`: T20 (`monitor_command_test.go`).

T21 is an e2e row handed to wire-wave-7 (S61, `tests/e2e/wave_07_e2e_test.go`). It was not written here.

## Checks
| check | result |
|---|---|
| fmt-check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test-race | passed |
| test-e2e | passed (the existing e2e suite only) |
| test-sidecars | passed (TypeScript and Python) |
| test-runtime | passed |
| cover | passed: total 91.9% (minimum 60%) |
| lint | NOT RUN (golangci-lint is not installed) |
| e2e T21 | NOT RUN (handed to S61, wire-wave-7) |

## Cross-spec items
- `internal/cli/monitor_command.go` reuses helpers named for other commands: `requireNoDeployArguments`,
  `printDeployJSON` and `deployFlagError` (`deploy_command.go`) and `statusPrintableText` (`status_command.go`).
  These files are outside S55's Owns cell. A later spec that owns them should move them to a shared cli helper file
  and name them for what they do (for example `requireNoArguments`, `printIndentedJSON`, `flagError`,
  `printableText`).

## How to try it
The command is not registered until S61. The behaviour is covered by the tests:
```bash
go test ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/... \
  -run 'Monitor|Alert|Regression|SuccessRate|Latency|LLMCost|Auth|Drift|Baseline'
```
