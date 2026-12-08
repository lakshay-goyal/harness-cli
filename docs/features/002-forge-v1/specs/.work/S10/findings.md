# S10 findings (checked 2026-11-28 at d8d6c6d)

## Nothing to reuse yet
- No `internal/cron/` and no `internal/assets/` today (`ls internal/`). S02 (wave 0) creates the `assets` package doc file;
  S10 adds only `conformance_assets.go` + `conformance/cron_cases.json` to it.
- No time-zone or schedule code anywhere in `internal/` (grep "LoadLocation|cron" finds nothing).

## Errors and exit codes
- `internal/apperrors/exit_codes.go:9` `ExitCodeInvalidInput = 2` (the code a bad schedule maps to).
- `internal/apperrors/exit_codes.go:16` `ExitCodeFor` uses `errors.As` on `ExitCoder`, so any error type in any package that
  implements `ExitCode() int` is printed with the right code (`internal/apperrors/error_interfaces.go:10`, `:16` ErrorCoder).
- `internal/apperrors/validation_errors.go:6-21` `ErrInvalidInput{Field, Reason}` shape: struct + `NewErr…` + Error/ExitCode/ErrorCode.
  S10's `ScheduleError` copies this shape. S10 does not own `apperrors/`, so the error lives in `internal/cron/` (D07).
- `internal/apperrors/project_errors.go:1-40` reference error file shape (doc comment, constructor, one-line methods).

## Tests
- `internal/testutil/testutil.go:14` `FixedTime` = 2026-11-28 09:00 UTC; `:17` `FixedClock()`. Cron tests use explicit instants
  instead (DST dates in March/November 2026), but T-rows that need "now" use `testutil.FixedTime`.
- Rules: table-driven for 3+ cases, arrange/act/assert (`.claude/rules/testing.md`).

## Toolchain
- `go.mod:3` Go 1.24 → `time.Time.ZoneBounds` (Go 1.19) and `time/tzdata` (Go 1.15) are available; `//go:embed` (Go 1.16).
- `go.mod:5` only Cobra direct dependency; S10 adds none (stdlib `time`, `strings`, `strconv`, `sort`, `encoding/json` in tests).

## Contract facts
- `06-contracts.md:252-258` the four exported names S10 must keep exactly.
- `06-contracts.md:412` S26 `cron.ts` must pass the same `cron_cases.json` → the file format is a cross-language contract.
- `06-contracts.md:168` S04 `IntentTrigger{Type, Every, Cron}`; `00-prd.md:202` spec trigger has `cron` + `tz`.
- `05-architecture.md:32` internal/cron: pure functions, no I/O. `05-architecture.md:31` assets: embed files only.

## Go time facts (research.md #3)
- `time.Date` at a gap/repeat picks either zone, unspecified → resolve explicitly.
- `time.Date(..., nil)` panics → NextFireTimes must guard nil location.
- `time.LoadLocation("Local")` = host zone → non-deterministic, reject in LoadZone.
