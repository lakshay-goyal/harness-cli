# S21 built: Verification report model, fail-closed verdict and report repository

No command. `forge verify` (S54) and `forge report` (S50) use these pieces; wiring comes with S61 (wire-wave-7).

## What was built, by layer
- **models**: `internal/models/verify_report.go`: the six `CheckStatus` values (`pass`, `fail`, `warn`,
  `error_infra`, `unknown`, `skipped`), the five verdicts, layer ids `L0`…`L5`, `VerifyReport`, `ReportCost`,
  `LayerResult`, `NodeResult`, `EdgeResult`, `SimulationResult`, `CriterionResult`, `CheckFailure`.
  `internal/models/traceability.go`: `TraceabilityMatrix`, `TracedCriterion`, `CoverRef`, cover kinds
  `test`/`judge`/`node`. Both formats are `schema_version` 1.
- **services**: `internal/services/verdict_aggregation.go`: five pure functions shared by every service that
  needs a verdict: `NormalizeCheckStatus`, `CombineCheckStatuses`, `EffectiveLayerStatus`,
  `AggregateCriterionStatus`, `AggregateVerdict`. No struct, no logging, no dependency.
- **repositories**: `internal/repositories/report_repository.go`: `ReportRepository` with `SaveReport`,
  `FindLatestReport`, `FindReport` on any `storage.FileStore`.
- **apperrors**: `internal/apperrors/report_errors.go`: `ErrReportNotFound` (exit 3), `ErrSavingReport`,
  `ErrLoadingReport`, `ErrUnsupportedReportVersion` (exit 1). Only the last is returned by the repository; the
  other three are for the calling services (S54, S50).
- **testutil** (written in feature-tdd): `internal/testutil/report_fakes.go`: canonical report and matrix,
  canonical and PRD §10.6 texts.

## Rules
- Unknown status text is `unknown`, never `pass` or `fail`. `error_infra` is never a pass or a fail.
- Combining: `fail` > `error_infra` > `unknown` > `warn` > `pass`; `skipped` is ignored; nothing left is `unknown`.
- A layer's effective status includes its nodes, edges and criteria; a layer without a status is `unknown`;
  a skipped layer stays skipped.
- A criterion is met only by `test` or `judge` covers; `node` covers alone give `unknown`.
- Verdict (first match wins): no mandatory layer → `blocked`; any fail → `fail`; mandatory `error_infra` →
  `error`; mandatory unknown/skipped/missing → `blocked`; mandatory warn or optional warn/unknown/error_infra →
  `pass_with_warnings`; else `pass`.

## Data on disk
`<FORGE_DIR>/reports/verify-<CreatedAt in UTC, 2006-01-02T15-04>.json`, pretty JSON (two-space indent), written
atomically through `FileStore.WriteFile`. A second report in the same minute gets `-2` … `-99`; all 99 taken
gives `fs.ErrExist`; nothing is overwritten. `FindLatestReport` only recognises names the repository could
have written (valid stamp, number 2–99 without sign or leading zero), picks the newest stamp then the highest
number, and never falls back to an older report when the newest one is corrupt. A `schema_version` other
than 1 gives `ErrUnsupportedReportVersion` naming the path.

## How to try it
```bash
go test ./internal/services/ -run 'Verdict|CheckStatus|Criterion|Layer' -v
go test ./internal/repositories/ -run 'Report|Traceability|JudgeHuman' -v
```

## Checks
`make verify` exit 0: fmt-check, vet, build, test, test-race, test-e2e, test-sidecars (TypeScript 288 pass,
Python 227 pass) and cover (89.6%) passed; test-runtime NOT RUN (no runtime tests yet); lint NOT RUN
(golangci-lint not installed). Manifest: 29/29 owned rows green; T24 is handed to S61.

## Known limit
Two processes saving in the same minute can race on the free-name check (FileStore has no exclusive create).
Closing it needs a new S02 FileStore method.
