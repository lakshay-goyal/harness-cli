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
- Exports are inline (`export const ...`); the T40 import scan only reads real `import` / `export ... from` statements.
- `SystemClock.sleep` splits waits above 2147483647 ms into several timers (Node would clamp them to 1 ms).
- White space in `parseSchedule` follows Go `unicode.IsSpace` (U+FEFF is not space, U+0085 is).
- Fire-time walk reads the zone offset only three times a day; near a zone change it resolves each minute exactly.

## Try it
`cd internal/assets/typescript/runtime && node --test` (or `make test-runtime`); `go build ./...` proves the embed.

## Results
Node suite: 129 tests, 129 pass (errors 6, clock 5, cron 14, cron_conformance 40, retry 43, llm_client 21).
`make verify`: fmt-check, vet, build, test, test-race, test-e2e, test-sidecars, test-runtime passed; cover 89.8% (minimum 60%); lint: NOT RUN (golangci-lint not installed).

## Resolved: T46 expectation
T46 expected 525600 for a New York year of `every 1 minute`. Spec R11 and Go `cron.CountFireTimes` both give 525540
(the repeated 01:00-01:59 hour on 2026-11-01 fires once). The test now expects 525540 and also asserts 525600 for UTC.
