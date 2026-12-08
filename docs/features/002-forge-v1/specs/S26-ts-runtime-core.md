# S26 · TypeScript runtime core (clock, cron, retry, errors, LLM client)

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 3 · **Depends on:** S10
- **Requirements covered:** REQ-F06, REQ-C11
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge compiles a workflow into a TypeScript project (`06-contracts.md` §7), and every generated project copies a small
runtime library from `internal/assets/typescript/runtime/`. Today that folder does not exist: `internal/` has no
`assets/` package at all (`06-context.md`, "Build and checks"; S02 creates `internal/assets/assets.go`). Without a
runtime, a generated trigger cannot compute its fire times, a connector call cannot retry a 429 correctly, and an `llm`
node has no client. PRD §6 (00-prd.md:214) asks that triggers "fire correctly under a fake clock, including timezone and
DST edges", PRD §8 phase 5 (00-prd.md:411) runs "7 days in ~4 s" on a virtual clock, and PRD §10 (00-prd.md:612) needs
429 handling that "honors Retry-After, backs off". REQ-C11 also requires that the TypeScript schedule rules equal the Go
rules of S10 exactly, proven by the shared file `internal/assets/conformance/cron_cases.json`.

S26 builds the side-effect-free half of the runtime: `clock.ts`, `cron.ts`, `retry.ts`, `errors.ts` and `llm_client.ts`,
each with a `node --test` suite that needs no npm package, plus the Go file that embeds the runtime folder. S27 builds the
effect half (idempotency, effect gate, ledger, tracing, connectors, approvals) in the same wave.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL export from `errors.ts` the error classes of §4.1. Each SHALL extend `Error`, set `name` to its class name, carry a fixed `code` string (for `ConnectorError` the code depends on the status, R34) and the fields listed, and keep any cause in the standard `cause` property. |
| R02 | THE SYSTEM SHALL build every runtime error message from fixed text plus names, numbers and `JSON.stringify`-quoted input. A message SHALL never contain a response body, a prompt, model output or a secret value. |
| R03 | WHEN `SystemClock.now()` is called THE SYSTEM SHALL return the current time, and WHEN `SystemClock.sleep(ms)` is called it SHALL resolve after about `ms` milliseconds using a timer. |
| R04 | WHEN `VirtualClock.sleep(ms)` is called THE SYSTEM SHALL advance the virtual time by exactly `ms` and resolve without waiting for real time. `advanceBy(ms)` SHALL do the same synchronously, and `advanceTo(instant)` SHALL set the virtual time to `instant`. `now()` SHALL return a new `Date` each call, so a caller cannot change the clock by mutating it. |
| R05 | IF `VirtualClock` is built with an invalid `Date`, OR `advanceTo` gets an invalid date or an instant earlier than `now()`, OR `sleep`/`advanceBy` gets a negative, non-finite or non-integer number of milliseconds THEN THE SYSTEM SHALL throw a `RangeError` and leave the virtual time unchanged. `SystemClock.sleep` SHALL throw the same `RangeError` for the same bad inputs. |
| R06 | WHEN `parseSchedule(expression)` is called THE SYSTEM SHALL accept exactly the language of S10 R01–R04: five crontab fields (with `*`, values, ranges, steps, lists, three-letter month and day names in any case, Sunday as 0 or 7), `daily H:MM` / `daily HH:MM`, `weekday HH:MM`, and `every N minute(s)` / `every N hour(s)` for N in the S10 R04 lists. It SHALL return a `Schedule` (§4.3) whose `form`, `canonical`, sorted unique value lists and restricted flags equal the Go `cron.Schedule` for the same input. |
| R07 | IF the expression is blank, longer than 256 UTF-8 bytes after trimming, or has a field count other than five and is not a shorthand THEN `parseSchedule` SHALL throw a `ScheduleError` with field `expression` and kind `empty`, `too_long` or `field_count`. |
| R08 | IF a cron field or shorthand is invalid THEN `parseSchedule` SHALL throw a `ScheduleError` with the same `field` and `kind` that S10 §6 E03–E12 and E20 give for the same text (`syntax`, `out_of_range`, `reversed_range`, `never_fires`, `uneven_interval`). The `uneven_interval` reason SHALL list the allowed values. |
| R09 | WHILE matching days THE SYSTEM SHALL use the crontab rule of S10 R10: when both day of month and day of week are restricted (their text does not start with `*`), a day matches if either matches; otherwise both must match. |
| R10 | WHEN `nextFireTimes(schedule, timeZone, from, until)` is called THE SYSTEM SHALL return, in ascending order and without duplicates, every instant `t` with `from < t ≤ until` at which the schedule fires in `timeZone`, each on a whole minute. IF `until` is not after `from` THEN it SHALL return an empty array. |
| R11 | WHEN a matching local wall-clock time falls in a DST gap THE SYSTEM SHALL fire at the first instant after the gap, and matches that move to the same instant SHALL fire once. WHEN a matching wall-clock time happens twice THE SYSTEM SHALL fire once, at the earlier instant. These rules SHALL hold for gaps of any size, including 30-minute shifts and a skipped calendar day. |
| R12 | WHEN a schedule names day 31 or 29 February THE SYSTEM SHALL fire only in months that have that day (29 February only in leap years, so not in 2100). `countFireTimes` SHALL return exactly `nextFireTimes(...).length`. |
| R13 | IF `from` or `until` is an invalid `Date` THEN `nextFireTimes` and `countFireTimes` SHALL throw a `RangeError`. |
| R14 | WHEN `checkTimeZone(name)` gets an IANA name or `UTC` that the Node `Intl` time-zone data knows THE SYSTEM SHALL return the name. IF the name is blank, is `Local`, is unknown to `Intl`, or differs from the name `Intl` resolves only by letter case THEN it SHALL throw a `ZoneError`. `nextFireTimes` and `countFireTimes` SHALL call `checkTimeZone` first. |
| R15 | WHEN `formatInTimeZone(instant, timeZone)` is called THE SYSTEM SHALL return the instant as RFC 3339 text in that zone with seconds and the offset in effect (`2026-03-08T03:00:00-04:00`), and with `Z` when the offset is zero, exactly as Go's `t.In(location).Format(time.RFC3339)` writes it. |
| R16 | THE SYSTEM SHALL pass every parse case and every fire case in `internal/assets/conformance/cron_cases.json` (S10 §4, `schema_version` 1), reading exactly S10's keys: top level `schema_version`, `rules`, `parse_cases`, `fire_cases`; a parse case `id`, `expression` and exactly one of `expect_canonical` (compared with `canonical`) or `expect_error` (`{field, kind}`, compared with the `ScheduleError` field and kind); a fire case `id`, `expression`, `timezone`, `from`, `until` (RFC 3339 with offset), `expect_count` (compared with `countFireTimes` and the `nextFireTimes` length) and, when present, `expect_fire_times` (compared instant by instant and as `formatInTimeZone` text). IF the file's `schema_version` is not 1 THEN the conformance test SHALL fail and name the version. |
| R17 | WHEN `withRetry(operation, policy, clock)` runs THE SYSTEM SHALL call `operation(attempt)` with `attempt` starting at 1, and return its result as soon as one call succeeds. It SHALL make at most `policy.maxRetries + 1` calls. |
| R18 | WHEN a call fails with an error that `isRetryableError(error, policy.retryOn)` accepts and calls remain THE SYSTEM SHALL wait `clock.sleep(delay)` and call again, where `delay` follows `policy.backoff` (§4.4). Only these errors SHALL be retryable: `ConnectorError` with status 429 (token `429`), status 500–599 (token `5xx`, or the exact code such as `503`), and `TimeoutError` (token `timeout`), each only when its token is in `retryOn`. |
| R19 | IF a call fails with any other error (a 4xx other than 429, a `MalformedResponseError`, a plain `Error`, a non-`Error` value) THEN `withRetry` SHALL rethrow that same error at once without waiting. |
| R20 | WHEN `policy.respectRetryAfter` is true and a retryable error has `retryAfterSeconds` THE SYSTEM SHALL wait the larger of `retryAfterSeconds × 1000` and the backoff delay. IF `retryAfterSeconds` is greater than `policy.maxRetryAfterSeconds` THEN it SHALL stop at once and throw `RetryExhaustedError` with reason `retry_after_too_long`. |
| R21 | WHEN every allowed call failed with retryable errors THE SYSTEM SHALL throw `RetryExhaustedError` with reason `attempts_exhausted`, `attempts` = the number of calls made, and `lastError` (also its `cause`) = the last error. |
| R22 | WHEN two `withRetry` runs use policies with the same `seed` and see the same failures THE SYSTEM SHALL wait the same delays. Jitter SHALL come only from `createSeededRandom(policy.seed)`, never from `Math.random`. |
| R23 | IF a policy has an unknown `backoff`, a `retryOn` token other than `429`, `5xx`, `timeout` or a code `500`–`599`, a `maxRetries` that is not an integer from 0 to 10, a non-positive or non-integer `baseDelayMilliseconds` (when backoff is not `none`), a `maxDelayMilliseconds` below the base, a negative `maxRetryAfterSeconds`, or a non-integer `seed` THEN `withRetry` and `validateRetryPolicy` SHALL throw `RetryPolicyError` naming the field, before calling the operation. |
| R24 | WHEN `parseRetryAfterSeconds(value, now)` gets a header value THE SYSTEM SHALL return the seconds for a non-negative integer, the whole seconds from `now` (rounded up, at least 0) for an IMF-fixdate HTTP date, and `undefined` for anything else, including a missing value. |
| R25 | WHEN `createAnthropicLlmClient(options)` is called with `mode` `live`, a non-blank API key in `options.environment.ANTHROPIC_API_KEY` and a loadable SDK THE SYSTEM SHALL load `@anthropic-ai/sdk` only at that moment (dynamic `import`), build the SDK client with `maxRetries: 0`, and return an `LlmClient`. No runtime module SHALL import the SDK statically. |
| R26 | IF `mode` is not `live` THEN `createAnthropicLlmClient` SHALL throw `LlmConfigurationError` with reason `not_live` without loading the SDK. IF the API key is missing or blank THEN it SHALL throw reason `missing_api_key`, naming the variable and never a value. IF the SDK cannot be loaded THEN it SHALL throw reason `sdk_missing` with the install hint and the load error as `cause`. |
| R27 | WHEN `LlmClient.complete(request)` is called THE SYSTEM SHALL send one `messages.create` call with `model` = `request.model`, else the client's model, else `claude-opus-5-5`; `max_tokens`; one user message holding `request.prompt`; `system` when given; and, when `request.outputSchema` is given, `output_config: { format: { type: "json_schema", schema } }`. It SHALL return text, parsed JSON (when a schema was given), model, stop reason and token counts. |
| R28 | IF the request has a blank prompt, a `maxTokens` that is not a positive integer, or an `outputSchema` whose root is not `type: "object"` with `additionalProperties: false` THEN `complete` SHALL throw `LlmRequestError` naming the field, without calling the SDK. |
| R29 | IF the response stop reason is `refusal` or `max_tokens` THEN `complete` SHALL throw `LlmOutputError` with that stop reason. IF a schema was given and the first text block is missing, is not valid JSON, or is not a JSON object THEN it SHALL throw `MalformedResponseError`. |
| R30 | IF the SDK call throws an error with a numeric `status` THEN `complete` SHALL throw `ConnectorError` (connector `anthropic`, operation `messages.create`) with that status and `retryAfterSeconds` from the `retry-after` header. IF it throws an error named `APIConnectionTimeoutError` THEN it SHALL throw `TimeoutError`. Any other error SHALL be rethrown unchanged. The original error SHALL be the `cause`. |
| R31 | WHEN `createFixtureLlmClient(responses)` is used THE SYSTEM SHALL answer each `complete` call with the next recorded response, record every request, and throw `LlmOutputError` with reason `fixture_exhausted` when no response is left. |
| R32 | THE SYSTEM SHALL embed the whole `internal/assets/typescript/runtime/` folder in the Go binary as `assets.TypeScriptRuntimeFiles`, with no hand-kept file list, so S27 and S35 add modules by adding files. |
| R33 | THE SYSTEM SHALL keep every runtime module runnable by Node ≥ 22.18 type stripping: only erasable TypeScript syntax, `.ts` import specifiers, `import type` for type-only imports, and only `node:` built-ins in tests. |
| R34 | WHEN a `ConnectorError` is built with status 401 or 403 THE SYSTEM SHALL set its `code` to `unauthorized`; for every other status the `code` SHALL be `connector_error`. This holds for every producer, including `complete` (R30). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The runtime uses only erasable syntax: no `enum` (string-literal unions instead), no parameter properties (fields are declared and assigned in the constructor), no namespaces, no decorators. Imports use `./name.ts` and `import type`. | research.md #1 (nodejs.org/api/typescript.html); decisions.md D07 |
| D02 | Tests are `*.test.ts` files next to the modules and run with `node --test` from `internal/assets/typescript/runtime`, with no file list, through S02's `make test-runtime`. They use only `node:test`, `node:assert/strict`, `node:fs` and `node:url`. | S02 spec D17, D19 and §4.9 (`run_or_not_run.sh typescript-runtime internal/assets/typescript/runtime node 22.18 node --test`); decisions.md D07 |
| D03 | Wall clock to instant copies S10 D04 with `Intl.DateTimeFormat`: read the zone offset at the naive time minus 12 h and plus 12 h, keep the candidates whose local reading equals the wall clock, take the earliest. With no candidate it is a gap: binary-search, at minute resolution, for the first minute whose offset is the later offset; that instant is "the first instant after the gap". | S10 spec D03, D04; `.work/S26/findings.md` (prototype reproduced every S10 fire case, 224 ms) |
| D04 | Days are scanned from the local date of `from` minus one day to the local date of `until` plus one day, and the window filter `from < t ≤ until` decides. This catches a match on a skipped day (Apia) that moves into the window. | S10 spec R11, `rules.window`; `.work/S26/findings.md` (Apia case) |
| D05 | `checkTimeZone` is stricter than `Intl`, so TS never accepts a name Go rejects: blank, `Local`, unknown, and case-only variants (`america/new_york`) all throw `ZoneError`. Names normally reach the runtime after Go's `cron.LoadZone` has accepted them at lint time. | S10 spec R16, D06 (`""` and `Local` rejected); 05-architecture.md §8.1 (fail closed) |
| D06 | The TS `Schedule` mirrors Go `cron.Schedule` field by field in camelCase, and the error fields and kinds use the same strings as Go (`day_of_month`, `out_of_range` …). Only `field` and `kind` must match Go; the `reason` text may differ. | S10 spec §4 (Schedule; field and kind constants in `internal/cron/schedule.go`; `apperrors.ErrInvalidSchedule` / `ErrInvalidTimeZone` codes `invalid_schedule` / `invalid_time_zone` in `internal/apperrors/cron_errors.go`); 06-contracts.md §7 (`cron.ts` passes the shared file) |
| D07 | The runtime retry policy mirrors the spec's `retry` block (`on` → `retryOn`, `max` → `maxRetries`, `backoff`, `respect_retry_after` → `respectRetryAfter`), adding timing fields and a seed. `maxRetries` counts retries, so `max: 3` means up to four calls. | S05 spec :136-141 (RetryPolicy, `max` ≥ 0); PRD §7.2 (00-prd.md:527) |
| D08 | Retryable means 429, 5xx and timeouts only. Other 4xx, malformed bodies and unknown errors are never retried. Retry happens at one point only: the Anthropic SDK client is built with `maxRetries: 0` and the node wrapper (S34) wraps calls in `withRetry`. | SPEC-NOTES S26; research.md #3 (SDK retries 408/409/429/5xx twice by default, `maxRetries: 0` disables) and #4 (retry at a single point, don't retry client errors) |
| D09 | Exponential backoff uses full jitter: `delay = floor(random() × min(maxDelay, base × 2^(retry−1)))`. `fixed` waits `base` with no jitter; `none` waits 0. The random source is `createSeededRandom(seed)` (mulberry32). S34 derives the seed per run and node with `seedFromText(runId + ":" + nodeId)` (32-bit FNV-1a), so a replayed run waits the same delays. | research.md #4 (capped exponential backoff plus jitter); 06-contracts.md §7 (`exponential backoff with jitter (seeded)`) |
| D10 | When `Retry-After` is honoured, the wait is the larger of the header and the backoff. A header above `maxRetryAfterSeconds` (default 300) ends the retries with `retry_after_too_long` instead of blocking a run for hours. A header that does not parse is ignored. | PRD §10 (00-prd.md:612, "honors Retry-After, backs off"); research.md #5 (RFC 9110 §10.2.3); Q03 |
| D11 | `withRetry` has one type parameter, `withRetry<T>`, so the caller gets the operation's result type without casts. It is the only generic in S26. | 06-contracts.md §7 (`withRetry(operation, policy, clock)`); simple-code.md ("unless a spec says why") |
| D12 | The Anthropic client is built only in live mode, only by a dynamic `import()`, through an injectable `loadSdk` option. Tests inject a fake SDK module, so no npm package is needed and the real SDK is never loaded in a test. | decisions.md D07; research.md #3 (`import Anthropic from "@anthropic-ai/sdk"`, `new Anthropic({ apiKey, maxRetries, timeout })`) |
| D13 | Structured output uses `output_config.format` with `type: "json_schema"`, and the JSON is read from the first text block. Before sending, the client checks only that the schema root is an object with `additionalProperties: false`; the API rejects the other unsupported keywords itself. Stop reasons `refusal` and `max_tokens` fail closed. | research.md #2 (platform.claude.com structured-outputs) |
| D14 | SDK errors map by their documented shape: a numeric `status` plus `headers.get("retry-after")` → `ConnectorError`; `APIConnectionTimeoutError` → `TimeoutError`. The match is on `status` and `name`, not on `instanceof`, because the SDK class is never imported statically. | research.md #3 (SDK "Handling errors" and "Timeouts") |
| D15 | The default model is `claude-opus-5-5`; a request or client option may override it. The API key is read from `options.environment` (the caller passes `process.env`), so tests never touch the real environment. | 05-architecture.md §4 (default models); SPEC-NOTES S26 |
| D16 | The Go side is one file, `internal/assets/typescript_runtime_assets.go`, embedding the folder `typescript/runtime` as an `embed.FS`. A folder pattern needs no list, and Go refuses to build if the folder is empty, so `go build` proves the embed. | 05-architecture.md:31 and :68-70 (embed only; discover by directory); go.mod:3 (`go 1.24`) |
| D17 | `VirtualClock.sleep` advances time and resolves at once. A 7-day simulation then runs in seconds, and a retry test with a 300-second `Retry-After` finishes instantly. | PRD §8 phase 5 (00-prd.md:411, "7 days in ~4 s"); 06-contracts.md §7 (`VirtualClock (advanceTo, now)`) |
| D18 | `ConnectorError.code` is `unauthorized` for HTTP 401 and 403, so a credential failure has a code of its own. S34 carries the code into the span and `RunSummary.error_code`, and S55's auth monitor matches `unauthorized` (and S51's `secret_missing`). Other statuses keep `connector_error`; the retry rules (R18–R19) do not change, so 401 and 403 are still not retried. | S55 R10; S34 (cross-spec); cross-spec S26 |

## 4. Contracts
All files live in `internal/assets/typescript/runtime/`. They are copied verbatim into `<project>/src/runtime/` by S34
(`06-contracts.md` §7). The exports below refine the §7 table. No name there is renamed.

### 4.1 `errors.ts`
```ts
export class ConnectorError extends Error {
  readonly name: string;                         // "ConnectorError"
  readonly code: string;                         // "unauthorized" when status is 401 or 403, else "connector_error" (R34)
  readonly connector: string;                    // "anthropic", "gmail" …
  readonly operation: string;                    // "messages.create", "send" …
  readonly status: number;                       // HTTP status
  readonly retryAfterSeconds: number | undefined;
  constructor(details: { connector: string; operation: string; status: number; retryAfterSeconds?: number; cause?: unknown });
}   // message: `anthropic.messages.create failed with status 429`

export class TimeoutError extends Error {        // code "timeout"
  readonly connector: string; readonly operation: string; readonly timeoutMilliseconds: number | undefined;
  constructor(details: { connector: string; operation: string; timeoutMilliseconds?: number; cause?: unknown });
}   // message: `anthropic.messages.create timed out` (+ ` after 20000 ms` when known)

export class MalformedResponseError extends Error {  // code "malformed_response"
  readonly connector: string; readonly operation: string; readonly reason: string;
  constructor(details: { connector: string; operation: string; reason: string; cause?: unknown });
}   // message: `anthropic.messages.create returned a malformed response: output is not valid JSON`

export type RetryStopReason = "attempts_exhausted" | "retry_after_too_long";
export class RetryExhaustedError extends Error {     // code "retry_exhausted"
  readonly attempts: number; readonly reason: RetryStopReason; readonly lastError: unknown;
  constructor(details: { attempts: number; reason: RetryStopReason; lastError: unknown });   // cause = lastError
}   // message: `gave up after 4 attempts: anthropic.messages.create failed with status 503`

export class RetryPolicyError extends Error {        // code "invalid_retry_policy"
  readonly field: string; readonly reason: string;
  constructor(field: string, reason: string);
}   // message: `invalid retry policy: maxRetries: must be an integer from 0 to 10`

export type ScheduleErrorField = "expression" | "minute" | "hour" | "day_of_month" | "month" | "day_of_week" | "time" | "interval";
export type ScheduleErrorKind = "empty" | "too_long" | "field_count" | "syntax" | "out_of_range" | "reversed_range" | "never_fires" | "uneven_interval";
export class ScheduleError extends Error {           // code "invalid_schedule" (same as Go apperrors.ErrInvalidSchedule.ErrorCode)
  readonly expression: string; readonly field: ScheduleErrorField; readonly kind: ScheduleErrorKind; readonly reason: string;
  constructor(expression: string, field: ScheduleErrorField, kind: ScheduleErrorKind, reason: string);
}   // message: `invalid schedule "60 * * * *": minute: 60 is outside 0-59`  (expression JSON-quoted, cut to 80 chars + "…")

export class ZoneError extends Error {               // code "invalid_time_zone" (same as Go apperrors.ErrInvalidTimeZone.ErrorCode)
  readonly timeZone: string; readonly reason: string;
  constructor(timeZone: string, reason: string, cause?: unknown);
}   // message: `invalid time zone "Mars/Base": unknown time zone`

export type LlmConfigurationReason = "not_live" | "missing_api_key" | "sdk_missing";
export class LlmConfigurationError extends Error {   // code "llm_not_configured"
  readonly reason: LlmConfigurationReason;
  constructor(reason: LlmConfigurationReason, message: string, cause?: unknown);
}
export class LlmRequestError extends Error {         // code "invalid_llm_request"
  readonly field: string; readonly reason: string;
  constructor(field: string, reason: string);
}
export class LlmOutputError extends Error {          // code "llm_output_unusable"
  readonly stopReason: string; readonly reason: string;  // reason: "refusal" | "max_tokens" | "fixture_exhausted"
  constructor(stopReason: string, reason: string);
}
```
Fields are declared in the class body and assigned in the constructor (no parameter properties, D01). Each
constructor calls `super(message, { cause })` when a cause is given.

### 4.2 `clock.ts`
```ts
export interface Clock {
  now(): Date;
  sleep(milliseconds: number): Promise<void>;
}
export class SystemClock implements Clock {
  now(): Date;                                   // new Date()
  sleep(milliseconds: number): Promise<void>;    // setTimeout; 0 resolves on the next timer turn
}
export class VirtualClock implements Clock {
  constructor(start: Date);                      // RangeError on an invalid date
  now(): Date;                                   // a fresh Date each call
  sleep(milliseconds: number): Promise<void>;    // advanceBy, then resolve at once
  advanceBy(milliseconds: number): void;
  advanceTo(instant: Date): void;                // RangeError if earlier than now(); equal is allowed
}
export function requireSleepMilliseconds(milliseconds: number): void;  // RangeError unless a finite integer ≥ 0
```
S27 modules take `now: () => Date` and never import `clock.ts`; S34 passes `() => clock.now()`.

### 4.3 `cron.ts`
```ts
export type ScheduleForm = "cron" | "daily" | "weekday" | "every_minutes" | "every_hours";
export interface Schedule {
  expression: string;            // trimmed, words joined by single spaces
  form: ScheduleForm;
  canonical: string;             // valid 5-field crontab line, names upper-cased
  minutes: number[];             // sorted, unique, 0–59
  hours: number[];               // 0–23
  daysOfMonth: number[];         // 1–31
  months: number[];              // 1–12
  daysOfWeek: number[];          // 0–6 (7 folded into 0)
  dayOfMonthRestricted: boolean; // day-of-month text does not start with "*"
  dayOfWeekRestricted: boolean;
}
export const maxExpressionBytes = 256;
export function parseSchedule(expression: string): Schedule;                                        // throws ScheduleError
export function checkTimeZone(timeZone: string): string;                                           // throws ZoneError
export function nextFireTimes(schedule: Schedule, timeZone: string, from: Date, until: Date): Date[];
export function countFireTimes(schedule: Schedule, timeZone: string, from: Date, until: Date): number;
export function formatInTimeZone(instant: Date, timeZone: string): string;                         // RFC 3339, "Z" at offset 0
```
Unexported helpers (each ≤ 40 lines), named after the Go helpers of S10 §4 so the two read alike:
`parseCronFields`, `parseField`, `parseFieldPart`, `parseFieldValue`, `parseDailyOrWeekday`, `parseEvery`,
`guardScheduleCanFire`, `readWallClock(instantMilliseconds, timeZone)` (via one cached
`Intl.DateTimeFormat("en-US", { timeZone, hourCycle: "h23", year, month, day, hour, minute, second: "numeric" })`
per zone), `zoneOffsetMilliseconds(instantMilliseconds, timeZone)`, `resolveWallClock(year, month, day, hour, minute,
timeZone)`, `findFirstMinuteAfterGap(...)`, `dayMatches(schedule, year, month, day)`.

`parseSchedule` dispatch is S10's, step by step: trim → `empty` / `too_long` (byte length via `TextEncoder`) → split on
whitespace → `daily`/`weekday` (case-insensitive, exactly two words) → `every` (exactly three words) → a first word
starting with `@` is `syntax` on `expression` → five words → `parseCronFields` then `guardScheduleCanFire` → otherwise
`field_count`. A value is one or two ASCII digits or a three-letter name (`/^[0-9]{1,2}$/`, never `Number()` alone, which
accepts `+5`, `0x5` and `1e1`).

`checkTimeZone(name)` order: blank after trim → `ZoneError` reason `time zone is blank`; exactly `Local` → reason
`"Local" depends on the host; name an IANA zone`; `new Intl.DateTimeFormat("en-US", { timeZone: name })` throws →
reason `unknown time zone` with the `RangeError` as cause; `resolvedOptions().timeZone` equals the name ignoring case but
not exactly → reason `time zone names are case-sensitive; use "<resolved>"`; else return `name`.

### 4.4 `retry.ts`
```ts
import type { Clock } from "./clock.ts";
export type RetryBackoff = "exponential" | "fixed" | "none";
export interface RetryPolicy {
  retryOn: string[];               // "429" | "5xx" | "timeout" | "500"…"599"
  maxRetries: number;              // retries after the first call, 0–10
  backoff: RetryBackoff;
  respectRetryAfter: boolean;
  baseDelayMilliseconds: number;   // > 0 unless backoff is "none"
  maxDelayMilliseconds: number;    // ≥ baseDelayMilliseconds
  maxRetryAfterSeconds: number;    // ≥ 0
  seed: number;                    // integer; 32-bit unsigned after `>>> 0`
}
export const defaultRetryPolicy: RetryPolicy;   // { retryOn: ["429","5xx","timeout"], maxRetries: 3, backoff: "exponential",
                                                //   respectRetryAfter: true, baseDelayMilliseconds: 1000,
                                                //   maxDelayMilliseconds: 60000, maxRetryAfterSeconds: 300, seed: 1 }
export interface RetryRecord { attempt: number; delayMilliseconds: number; error: Error }   // the failed attempt and the wait after it
export function validateRetryPolicy(policy: RetryPolicy): void;                              // throws RetryPolicyError
export function isRetryableError(error: unknown, retryOn: string[]): boolean;
export function backoffDelayMilliseconds(retryNumber: number, policy: RetryPolicy, random: () => number): number;  // retryNumber ≥ 1
export function createSeededRandom(seed: number): () => number;   // mulberry32, values in [0, 1)
export function seedFromText(text: string): number;              // FNV-1a 32-bit over UTF-8 bytes
export function parseRetryAfterSeconds(value: string | null | undefined, now: Date): number | undefined;
export async function withRetry<T>(
  operation: (attempt: number) => Promise<T>,
  policy: RetryPolicy,
  clock: Clock,
  onRetry?: (record: RetryRecord) => void,     // called before each wait; S34 turns it into a trace attribute
): Promise<T>;
```
`withRetry` loop (one function ≤ 40 lines; the delay choice is a helper `chooseDelayMilliseconds`):
`validateRetryPolicy` → `random = createSeededRandom(seed)` → for attempt 1…maxRetries+1: try `operation(attempt)`;
on error: not retryable → rethrow; last attempt → `RetryExhaustedError(attempts_exhausted)`; Retry-After above the cap →
`RetryExhaustedError(retry_after_too_long)`; else `onRetry`, `await clock.sleep(delay)`.

Delay table (`base` 1000, `max` 60000):

| backoff | retry 1 | retry 2 | retry 3 | retry 7 |
|---|---|---|---|---|
| exponential | `floor(r × 1000)` | `floor(r × 2000)` | `floor(r × 4000)` | `floor(r × 60000)` (capped) |
| fixed | 1000 | 1000 | 1000 | 1000 |
| none | 0 | 0 | 0 | 0 |

`parseRetryAfterSeconds` accepts `/^[0-9]+$/` after trim, or an IMF-fixdate matching
`/^(Mon|Tue|Wed|Thu|Fri|Sat|Sun), [0-9]{2} (Jan|…|Dec) [0-9]{4} [0-9]{2}:[0-9]{2}:[0-9]{2} GMT$/`, parsed with
`Date.parse`. Example: `"120"` → 120; `"Sat, 28 Nov 2026 12:00:30 GMT"` with `now` 12:00:00 GMT → 30; a past date → 0;
`"soon"`, `"-1"`, `"1.5"`, `""`, `null` → `undefined`.

### 4.5 `llm_client.ts`
```ts
export type RuntimeMode = "live" | "simulate";
export const defaultLlmModel = "claude-opus-5-5";
export const anthropicApiKeyVariable = "ANTHROPIC_API_KEY";
export const anthropicSdkPackage = "@anthropic-ai/sdk";
export const anthropicConnectorName = "anthropic";
export const anthropicOperationName = "messages.create";

export interface LlmRequest {
  prompt: string;
  maxTokens: number;
  system?: string;
  model?: string;
  outputSchema?: Record<string, unknown>;    // JSON Schema, root { type: "object", additionalProperties: false, … }
}
export interface LlmResponse {
  text: string;            // text blocks joined with "\n"
  json: unknown;           // parsed object when outputSchema was given, else undefined
  model: string;
  stopReason: string;      // "end_turn", "stop_sequence", …
  inputTokens: number;
  outputTokens: number;
}
export interface LlmClient { complete(request: LlmRequest): Promise<LlmResponse>; }

// The small part of the SDK the client uses, so tests can pass a fake module.
export interface AnthropicMessage {
  content: Array<{ type: string; text?: string }>;
  model: string;
  stop_reason: string | null;
  usage: { input_tokens: number; output_tokens: number };
}
export interface AnthropicSdkClient { messages: { create(parameters: Record<string, unknown>): Promise<AnthropicMessage> } }
export interface AnthropicSdkModule {
  default: new (options: { apiKey: string; maxRetries: number; timeout: number }) => AnthropicSdkClient;
}
export interface AnthropicClientOptions {
  mode: RuntimeMode;
  environment: Record<string, string | undefined>;   // the caller passes process.env
  model?: string;
  timeoutMilliseconds?: number;                        // default 600000 (the SDK default, research.md #3)
  loadSdk?: () => Promise<AnthropicSdkModule>;         // default: () => import(anthropicSdkPackage)
}
export async function createAnthropicLlmClient(options: AnthropicClientOptions): Promise<LlmClient>;

export interface FixtureLlmClient extends LlmClient { readonly requests: LlmRequest[] }
export function createFixtureLlmClient(responses: LlmResponse[]): FixtureLlmClient;
```
The request sent for a structured call (example):
```json
{ "model": "claude-opus-5-5", "max_tokens": 1024,
  "system": "You write one post.",
  "messages": [ { "role": "user", "content": "<prompt text>" } ],
  "output_config": { "format": { "type": "json_schema",
    "schema": { "type": "object", "properties": { "text": { "type": "string" } }, "required": ["text"], "additionalProperties": false } } } }
```
`system` and `output_config` are left out when not given. The `sdk_missing` message is
`live mode needs the npm package @anthropic-ai/sdk in the generated project; run npm install`.
The `missing_api_key` message is `live mode needs ANTHROPIC_API_KEY to be set`.

### 4.6 Go embed
```go
// internal/assets/typescript_runtime_assets.go
package assets

import "embed"

// TypeScriptRuntimeDirectory is the folder inside TypeScriptRuntimeFiles that holds the runtime modules.
const TypeScriptRuntimeDirectory = "typescript/runtime"

// TypeScriptRuntimeFiles holds the TypeScript runtime library that every generated project copies into src/runtime/.
//
//go:embed typescript/runtime
var TypeScriptRuntimeFiles embed.FS
```
No command, flag, exit code, environment variable or stored file is added. `ANTHROPIC_API_KEY` is read only inside a
generated project in live mode; Forge itself never reads it here.

## 5. Changes in build order
All paths below are in the Owns cell (`internal/assets/typescript/runtime/{clock,cron,retry,errors,llm_client}*.ts`,
`internal/assets/typescript_runtime_assets.go`).

| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/assets/typescript/runtime/errors.ts | new | runtime | §4.1 classes | `internal/apperrors/validation_errors.go` (one type per failure, fixed message) |
| 2 | internal/assets/typescript/runtime/errors.test.ts | new | test | T01–T02, T44 | — |
| 3 | internal/assets/typescript/runtime/clock.ts | new | runtime | §4.2 | `internal/testutil` fixed clock idea |
| 4 | internal/assets/typescript/runtime/clock.test.ts | new | test | T03–T05 | — |
| 5 | internal/assets/typescript/runtime/cron.ts | new | runtime | §4.3, the algorithm of S10 §4 and D03–D05 | `internal/cron/*.go` (S10), helper for helper |
| 6 | internal/assets/typescript/runtime/cron.test.ts | new | test | T06–T15 | `internal/cron/*_test.go` (S10) |
| 7 | internal/assets/typescript/runtime/cron_conformance.test.ts | new | test | T16–T17; reads `new URL("../../conformance/cron_cases.json", import.meta.url)` | `internal/cron/cron_conformance_test.go` (S10) |
| 8 | internal/assets/typescript/runtime/retry.ts | new | runtime | §4.4 | — |
| 9 | internal/assets/typescript/runtime/retry.test.ts | new | test | T18–T29 | — |
| 10 | internal/assets/typescript/runtime/llm_client.ts | new | runtime | §4.5 | — |
| 11 | internal/assets/typescript/runtime/llm_client.test.ts | new | test | T30–T40, fake SDK module defined in the test file | — |
| 12 | internal/assets/typescript_runtime_assets.go | new | asset | §4.6 | S10's `internal/assets/conformance_assets.go` |
| 13 | docs/features/002-forge-v1/built/S26-ts-runtime-core.md | new | docs | what was built, test counts, NOT RUN lines | — |

Import graph (no cycles): `errors.ts` ← `clock.ts` (none), `cron.ts` → `errors.ts`; `retry.ts` → `errors.ts`, `clock.ts`
(type only); `llm_client.ts` → `errors.ts`, `retry.ts` (`parseRetryAfterSeconds`). No S26 module imports an S27 module.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `new VirtualClock(new Date("x"))` | `RangeError`, message `start must be a valid date` |
| E02 | `advanceTo` an instant 1 ms before `now()` | `RangeError` `time cannot go backwards`; `now()` unchanged |
| E03 | `sleep(-1)`, `sleep(NaN)`, `sleep(1.5)`, `sleep(Infinity)` on either clock | `RangeError`; virtual time unchanged |
| E04 | caller mutates the `Date` from `now()` | the next `now()` is unchanged |
| E05 | each S10 §6 E01–E13 and E20 expression | the same `field` and `kind` as Go; E10/E11/E13 the same lists and flags |
| E06 | a 257-byte expression made of 129 two-byte letters (`é`) | `too_long` (bytes, not UTF-16 units) |
| E07 | `+5 * * * *`, `0x5 * * * *`, `1e1 * * * *` | minute / `syntax` |
| E08 | `checkTimeZone("")`, `("  ")`, `("Local")`, `("Mars/Base")`, `("../etc/passwd")`, `("america/new_york")` | `ZoneError`; unknown names keep the `RangeError` cause; the case-only name's reason names `America/New_York` |
| E09 | `nextFireTimes` with `until` equal to or before `from` | `[]`; `countFireTimes` 0 |
| E10 | `from` at 08:59:30 UTC, `daily 09:00` UTC | 09:00:00 included |
| E11 | `nextFireTimes` with `new Date("bad")` | `RangeError` |
| E12 | Apia 2011 skipped day, NY/Berlin gaps, Lord Howe 30-minute shift | the S10 §4 table instants and offset texts |
| E13 | `formatInTimeZone` for a UTC instant and for Europe/London in winter | `…T09:00:00Z` for both (offset 0 → `Z`, like Go) |
| E14 | conformance file with `schema_version: 2` | the conformance test fails with `unsupported cron_cases.json schema_version 2` |
| E15 | 503 twice then success, `maxRetries: 3` | result returned; 3 calls; 2 sleeps; `onRetry` called twice |
| E16 | 404 on the first call | the same `ConnectorError` rethrown; 1 call; no sleep |
| E17 | 429 with `retryAfterSeconds: 120`, `respectRetryAfter: true` | waits 120000 ms (more than any backoff ≤ 1000) |
| E18 | 429 with `retryAfterSeconds: 3600`, cap 300 | `RetryExhaustedError` `retry_after_too_long`, attempts 1, no sleep |
| E19 | 429 with Retry-After and `respectRetryAfter: false` | waits the backoff only |
| E20 | always 500, `maxRetries: 0` | `RetryExhaustedError` `attempts_exhausted`, attempts 1, no sleep |
| E21 | `retryOn` without `timeout`, operation throws `TimeoutError` | rethrown at once |
| E22 | `retryOn: ["4xx"]`, `["401"]`, `["network"]`; `maxRetries: -1`, `11`, `1.5`; `backoff: "linear"`; `seed: 0.5` | `RetryPolicyError` naming `retryOn`, `maxRetries`, `backoff` or `seed`; the operation is never called |
| E23 | operation throws a string or `undefined` | rethrown unchanged (not retryable) |
| E24 | `Retry-After` `"Sat, 28 Nov 2026 11:59:00 GMT"` with `now` 12:00:00 | 0 |
| E25 | `createAnthropicLlmClient({ mode: "simulate", … })` | `LlmConfigurationError` `not_live`; `loadSdk` never called |
| E26 | key missing, `""` or `"   "` | `missing_api_key`; the message has the variable name only |
| E27 | `loadSdk` rejects (`ERR_MODULE_NOT_FOUND`) | `sdk_missing`, install hint, original error as `cause` |
| E28 | SDK constructor options | exactly `{ apiKey, maxRetries: 0, timeout: 600000 }` |
| E29 | schema `{ type: "object", properties: {…} }` without `additionalProperties: false`; schema `{ type: "array" }` | `LlmRequestError` field `outputSchema`; SDK not called |
| E30 | stop reason `refusal`; `max_tokens` | `LlmOutputError` with that stop reason |
| E31 | schema given, text `"not json"`, `"[1]"`, `"null"`, or no text block | `MalformedResponseError`; the message does not contain the model text |
| E32 | SDK throws `{ status: 429, headers: Headers{"retry-after": "7"} }` | `ConnectorError` 429, `retryAfterSeconds` 7, cause kept |
| E33 | SDK throws `{ name: "APIConnectionTimeoutError" }` | `TimeoutError` with connector `anthropic` |
| E34 | SDK throws an error with no status, e.g. an abort | rethrown unchanged |
| E35 | API key value appears in any thrown message or in `LlmResponse` | never (test scans every message of T30–T40) |
| E36 | fixture client called more times than responses | `LlmOutputError` `fixture_exhausted` |
| E37 | `internal/assets/typescript/runtime/` holds files from S27/S35 too | all embedded, no Go change |
| E38 | `ConnectorError` built with status 401, 403, 400, 429; SDK throws `{ status: 401 }` | codes `unauthorized`, `unauthorized`, `connector_error`, `connector_error`; the SDK case throws `ConnectorError` 401 with code `unauthorized`; no retry for 401/403 |

## 7. Test plan (TDD order)
TS tests use `node:test` (`describe`/`test`) and `node:assert/strict`, run by `node --test` in the runtime folder. The
test name column is the `test(...)` title. No npm package, no network, no real timers except T03.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit (TS) | each runtime error has its name, code, fields and cause | internal/assets/typescript/runtime/errors.test.ts | table over every §4.1 class |
| T02 | R02 | unit (TS) | error messages quote input and never include bodies | internal/assets/typescript/runtime/errors.test.ts | `ScheduleError` with `"\n"` is JSON-escaped and cut to 80 chars; `ConnectorError` message has no body field |
| T03 | R03 | unit (TS) | system clock sleeps with a real timer | internal/assets/typescript/runtime/clock.test.ts | `sleep(20)` takes ≥ 15 ms; `now()` near `Date.now()` |
| T04 | R04 | unit (TS) | virtual clock sleep advances time without waiting | internal/assets/typescript/runtime/clock.test.ts | `sleep(7 days)` resolves in < 100 ms real time; `advanceBy`, `advanceTo`, E04 |
| T05 | R05 | unit (TS) | virtual clock rejects bad dates, backwards moves and bad durations | internal/assets/typescript/runtime/clock.test.ts | E01–E03 on both clocks; time unchanged |
| T06 | R06 | unit (TS) | parseSchedule reads cron fields like the Go package | internal/assets/typescript/runtime/cron.test.ts | lists, names, Sunday 7, restricted flags (E05 E10 E11 E13) |
| T07 | R06 | unit (TS) | parseSchedule reads daily weekday and every shorthands | internal/assets/typescript/runtime/cron.test.ts | forms and canonical lines of S10 R03–R04 |
| T08 | R07 | unit (TS) | parseSchedule rejects blank long and wrong-count expressions | internal/assets/typescript/runtime/cron.test.ts | `empty`, `too_long` incl. E06, `field_count` |
| T09 | R08 | unit (TS) | parseSchedule rejects bad fields with the Go field and kind | internal/assets/typescript/runtime/cron.test.ts | table of S10 §6 E03–E09, E12, E20 and E07 here |
| T10 | R09 | unit (TS) | day matching uses either rule only when both day fields are restricted | internal/assets/typescript/runtime/cron.test.ts | `30 4 1,15 * 5` December 2026 → 6; `0 0 31 2 1` fires on February Mondays |
| T11 | R10 | unit (TS) | nextFireTimes returns ascending whole minutes in a half-open window | internal/assets/typescript/runtime/cron.test.ts | E09, E10, adjacent windows add up |
| T12 | R11 | unit (TS) | fire times move past DST gaps and fire once in repeats | internal/assets/typescript/runtime/cron.test.ts | E12 (NY, Berlin, Lord Howe, Apia) |
| T13 | R12 | unit (TS) | day 31 and 29 February fire only when the day exists | internal/assets/typescript/runtime/cron.test.ts | 7 day-31 fires in 2026; 2096 and 2104 but not 2100; count = length |
| T14 | R13, R14 | unit (TS) | checkTimeZone rejects names Go rejects and fire functions check the zone | internal/assets/typescript/runtime/cron.test.ts | E08, E11 |
| T15 | R15 | unit (TS) | formatInTimeZone writes RFC 3339 like Go | internal/assets/typescript/runtime/cron.test.ts | E13, `-04:00`, `+10:30`, `+14:00` |
| T16 | R16 | unit (TS) | the runtime passes every shared cron parse and fire case | internal/assets/typescript/runtime/cron_conformance.test.ts | one sub-test per case id; instants and offset text |
| T17 | R16 | unit (TS) | the conformance test refuses an unknown schema version | internal/assets/typescript/runtime/cron_conformance.test.ts | E14 (the loader is a small exported-in-test function fed a version-2 object) |
| T18 | R17 | unit (TS) | withRetry returns the first success and passes attempt numbers | internal/assets/typescript/runtime/retry.test.ts | E15; attempts 1, 2, 3 |
| T19 | R18 | unit (TS) | withRetry retries 429 5xx and timeouts only when listed | internal/assets/typescript/runtime/retry.test.ts | table: 429, 500, 503 exact token, 599, timeout; E21 |
| T20 | R19 | unit (TS) | withRetry rethrows non-retryable errors at once | internal/assets/typescript/runtime/retry.test.ts | 400, 401, 404, 408, 422, `MalformedResponseError`, plain `Error`, E23 |
| T21 | R20 | unit (TS) | withRetry honours Retry-After as a lower bound | internal/assets/typescript/runtime/retry.test.ts | E17, E19 |
| T22 | R20 | unit (TS) | withRetry gives up when Retry-After is above the cap | internal/assets/typescript/runtime/retry.test.ts | E18 |
| T23 | R21 | unit (TS) | withRetry throws RetryExhaustedError after the last attempt | internal/assets/typescript/runtime/retry.test.ts | E20 and `maxRetries: 3` → 4 calls, `lastError` = 4th error |
| T24 | R18, R22 | unit (TS) | backoff delays follow the policy and the same seed gives the same delays | internal/assets/typescript/runtime/retry.test.ts | §4.4 table with a fixed `random`; two runs with seed 42 equal; seed 43 differs; all delays within `[0, cap)` |
| T25 | R22 | unit (TS) | seeded random and seedFromText are stable | internal/assets/typescript/runtime/retry.test.ts | first three values of `createSeededRandom(1)` pinned; `seedFromText("run-1:publish")` pinned; values in `[0,1)` |
| T26 | R23 | unit (TS) | invalid retry policies are refused before any call | internal/assets/typescript/runtime/retry.test.ts | E22 table; operation call count 0 |
| T27 | R24 | unit (TS) | parseRetryAfterSeconds reads seconds and HTTP dates | internal/assets/typescript/runtime/retry.test.ts | §4.4 examples, E24 |
| T28 | R17 | unit (TS) | withRetry waits on the given clock only | internal/assets/typescript/runtime/retry.test.ts | `VirtualClock` time advanced by the sum of delays; real time < 100 ms |
| T29 | R18 | unit (TS) | defaultRetryPolicy matches the spec retry example | internal/assets/typescript/runtime/retry.test.ts | values of §4.4; passes `validateRetryPolicy` |
| T30 | R25 | unit (TS) | the Anthropic client loads the SDK only when created in live mode | internal/assets/typescript/runtime/llm_client.test.ts | fake `loadSdk` called once; E28 options |
| T31 | R26 | unit (TS) | the Anthropic client refuses to start outside live mode | internal/assets/typescript/runtime/llm_client.test.ts | E25 |
| T32 | R26 | unit (TS) | the Anthropic client needs an API key and names only the variable | internal/assets/typescript/runtime/llm_client.test.ts | E26, E35 |
| T33 | R26 | unit (TS) | a missing SDK package gives an install hint | internal/assets/typescript/runtime/llm_client.test.ts | E27 |
| T34 | R27 | unit (TS) | complete sends one structured request with the default model | internal/assets/typescript/runtime/llm_client.test.ts | parameters equal the §4.5 JSON; model override order; JSON parsed; token counts |
| T35 | R27 | unit (TS) | complete without a schema returns text only | internal/assets/typescript/runtime/llm_client.test.ts | no `output_config`; `json` undefined; two text blocks joined |
| T36 | R28 | unit (TS) | complete rejects bad requests before calling the SDK | internal/assets/typescript/runtime/llm_client.test.ts | blank prompt, `maxTokens` 0 / 1.5, E29; create call count 0 |
| T37 | R29 | unit (TS) | refusals truncation and bad JSON fail closed | internal/assets/typescript/runtime/llm_client.test.ts | E30, E31 |
| T38 | R30, R34 | unit (TS) | SDK errors map to connector and timeout errors | internal/assets/typescript/runtime/llm_client.test.ts | E32, E33, E34; E38 SDK `{ status: 401 }` → code `unauthorized` |
| T39 | R31 | unit (TS) | the fixture client replays responses in order and records requests | internal/assets/typescript/runtime/llm_client.test.ts | E36 |
| T40 | R25, R33 | unit (TS) | no runtime module imports the SDK or a non-built-in package statically | internal/assets/typescript/runtime/llm_client.test.ts | reads every `*.ts` in the folder; no `from "@` and no bare package specifier other than `node:` |
| T41 | R32 | build | go build embeds the runtime folder | internal/assets/typescript_runtime_assets.go | `go build ./... && go vet ./internal/assets/` pass (an empty or missing folder fails the build) |
| T42 | R33 | unit (TS) | every runtime module loads under type stripping | internal/assets/typescript/runtime/errors.test.ts | dynamic `import()` of each S26 module succeeds on Node ≥ 22.18 |
| T43 | R32 | e2e (handed to wire-wave-4, S36, after S34) | forge compile copies the runtime without its tests | tests/e2e/wave_04_e2e_test.go (S36) | the real binary compiles a fixture spec; `src/runtime/` holds `clock.ts`, `cron.ts`, `retry.ts`, `errors.ts`, `llm_client.ts` and no `*.test.ts` |
| T44 | R34 | unit (TS) | ConnectorError code is unauthorized for 401 and 403 | internal/assets/typescript/runtime/errors.test.ts | E38 constructor table (401, 403, 400, 429) |

## 8. Out of scope
- Idempotency, the effect gate, the ledger, tracing, connector clients and approvals (S27). S27 modules take
  `now: () => Date` and do not import S26; the S34 node wrapper joins them (it passes `() => clock.now()` and wraps
  connector calls in `withRetry`).
- Copying the runtime into a generated project, `package.json`, the `npm install` of `@anthropic-ai/sdk` for live
  mode, and the node wrappers that call `withRetry` (S34). **S34 must skip `*.test.ts` files** when it copies
  `assets.TypeScriptRuntimeFiles` (see Q01), and derive the retry seed with `seedFromText(runId + ":" + nodeId)` (D09).
- The simulation driver and fault plans (S35); LLM-written node bodies and prompt quoting of untrusted text (S46).
- Per-attempt timeouts inside `withRetry`: a connector or the SDK throws `TimeoutError`; `withRetry` only decides.
- Streaming LLM responses, tool use, and token-bucket retry budgets (research.md #4, rejected).
- Wiring: S26 has no command and no service, so wire-wave-3 (S28) registers nothing for it. The binary-level check (T43) needs `forge compile`, so it goes to wire-wave-4 (S36).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should runtime `*.test.ts` files ship inside generated projects? `cron_conformance.test.ts` reads `../../conformance/cron_cases.json`, which exists only in the Forge repo. | No. They are embedded (a folder embed cannot exclude them) but S34 skips names ending in `.test.ts` when copying. |
| Q02 | What is the largest allowed `maxRetries`? The spec format only says `max` ≥ 0. | 10. Larger values are a `RetryPolicyError`, which S34 reports as a compile error. |
| Q03 | How long may a `Retry-After` make a run wait? | 300 s (`maxRetryAfterSeconds`); longer ends the retries with `retry_after_too_long`. |
| Q04 | Are 408, 409 and connection errors retryable (the SDK's own default retries them)? | No. SPEC-NOTES say "4xx not"; only 429, 5xx and timeouts. A connection error without a status is rethrown unchanged. |
| Q05 | When both Retry-After and backoff apply, which wait wins? | The larger one. |
| Q06 | Should S26 ship a fixture LLM client, or leave it to S35/S39? | Ship `createFixtureLlmClient`; it is 20 lines and lets S35 and S39 replay recorded LLM output without the SDK. |

## 10. Verification
```bash
go build ./... && go vet ./internal/assets/
(cd internal/assets/typescript/runtime && node --test)
make test-runtime        # prints "typescript-runtime: NOT RUN (<reason>)" when node < 22.18 is missing
make verify
```
The cron conformance test needs S10's `internal/assets/conformance/cron_cases.json`, which merges in wave 2, before
this wave. The built note lists every TS test count and says NOT RUN for any suite that did not run.

## 11. Research notes
- Only erasable syntax, `.ts` specifiers and `import type` (research.md #1).
- Structured output via `output_config.format`, root `additionalProperties: false`, fail closed on `refusal`/`max_tokens` (research.md #2).
- SDK client with `maxRetries: 0`; SDK errors mapped by `status`, `headers.get("retry-after")` and `APIConnectionTimeoutError` (research.md #3).
- Capped exponential backoff with full jitter, a single retry layer, no retry of client errors (research.md #4).
- `Retry-After` as delay-seconds or IMF-fixdate (research.md #5).
- See `.work/S26/research.md`.
