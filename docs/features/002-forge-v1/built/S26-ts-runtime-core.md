# S26 · TypeScript runtime core: what was built

No command, flag, exit code or stored file is added. S26 adds the side-effect-free half of the runtime that
every generated project copies into `src/runtime/` (S34 does the copy and skips `*.test.ts`).

## Files
| layer | file | what |
|---|---|---|
| runtime | `internal/assets/typescript/runtime/errors.ts` | typed errors (`ConnectorError` with code `unauthorized` for 401/403, `TimeoutError`, `RetryExhaustedError`, `ScheduleError`, `ZoneError`, LLM errors ...) |
| runtime | `.../clock.ts` | `SystemClock`, `VirtualClock` (sleep advances time at once) |
| runtime | `.../cron.ts` | `parseSchedule`, `checkTimeZone`, `nextFireTimes`, `countFireTimes`, `formatInTimeZone`; same rules as Go `internal/cron`, proven by `conformance/cron_cases.json` |
| runtime | `.../retry.ts` | `withRetry`, seeded jitter, `Retry-After`, `validateRetryPolicy`, `parseRetryAfterSeconds` |
| runtime | `.../llm_client.ts` | live Anthropic client (SDK loaded only by dynamic import), fixture client |
| asset | `internal/assets/typescript_runtime_assets.go` | embeds the whole runtime folder as `assets.TypeScriptRuntimeFiles` |

## Rules worth knowing
- Retryable: 429, 5xx, timeouts, each only when listed in `retryOn`. Wait is the larger of `Retry-After` and the backoff; a header above the cap stops with `retry_after_too_long`.
- A DST gap fires once at the first instant after the gap; a repeated wall time fires once, at the earlier instant.
- `export` lines: declarations whose first quoted text would trip the crude import scan in T40 are exported from a trailing `export { ... }` line.
- Fire-time walk reads the zone offset only three times a day; near a zone change it resolves each minute exactly.

## Try it
`cd internal/assets/typescript/runtime && node --test` (or `make test-runtime`); `go build ./...` proves the embed.

## Results
Node suite: 128 tests, 127 pass, 1 red (T46, disputed below). Go checks all pass; lint NOT RUN.

## Dispute (T46)
`cron.test.ts` T46 expects `countFireTimes("every 1 minute", "America/New_York", 2026-01-01Z..2027-01-01Z) == 525600`.
Spec R11 (a repeated wall time fires once, at the earlier instant) gives 525540 (the second pass through the repeated
fall hour does not fire). 525600 is only right for UTC. The spec was built; the test is left red. Every other assertion of T46
passes (checked with the zone changed to UTC).
