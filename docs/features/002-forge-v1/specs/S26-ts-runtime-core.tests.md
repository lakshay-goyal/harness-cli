# S26 test manifest

Run: `cd internal/assets/typescript/runtime && node --test` (Node v24.22.0). Every suite fails at load with `ERR_MODULE_NOT_FOUND` because `errors.ts`, `clock.ts`, `cron.ts`, `retry.ts` and `llm_client.ts` do not exist yet. Parse and syntax are fine (type stripping reached module resolution).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | each runtime error has its name, code, fields and cause | internal/assets/typescript/runtime/errors.test.ts | red: ERR_MODULE_NOT_FOUND (errors.ts or an earlier import is missing) |
| T02 | R02 | error messages quote input and never include bodies | internal/assets/typescript/runtime/errors.test.ts | red: ERR_MODULE_NOT_FOUND (errors.ts or an earlier import is missing) |
| T03 | R03 | system clock sleeps with a real timer | internal/assets/typescript/runtime/clock.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T04 | R04 | virtual clock sleep advances time without waiting | internal/assets/typescript/runtime/clock.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T05 | R05 | virtual clock rejects bad dates, backwards moves and bad durations | internal/assets/typescript/runtime/clock.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T06 | R06 | parseSchedule reads cron fields like the Go package | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T07 | R06 | parseSchedule reads daily weekday and every shorthands | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T08 | R07 | parseSchedule rejects blank long and wrong-count expressions | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T09 | R08 | parseSchedule rejects bad fields with the Go field and kind | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T10 | R09 | day matching uses either rule only when both day fields are restricted | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T11 | R10 | nextFireTimes returns ascending whole minutes in a half-open window | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T12 | R11 | fire times move past DST gaps and fire once in repeats | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T13 | R12 | day 31 and 29 February fire only when the day exists | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T14 | R13, R14 | checkTimeZone rejects names Go rejects and fire functions check the zone | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T15 | R15 | formatInTimeZone writes RFC 3339 like Go | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T16 | R16 | the runtime passes every shared cron parse and fire case (one sub-test per case id) | internal/assets/typescript/runtime/cron_conformance.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T17 | R16 | the conformance test refuses an unknown schema version | internal/assets/typescript/runtime/cron_conformance.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T18 | R17 | withRetry returns the first success and passes attempt numbers | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T19 | R18 | withRetry retries 429 5xx and timeouts only when listed (12 sub-tests) | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T20 | R19 | withRetry rethrows non-retryable errors at once | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T21 | R20 | withRetry honours Retry-After as a lower bound | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T22 | R20 | withRetry gives up when Retry-After is above the cap | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T23 | R21 | withRetry throws RetryExhaustedError after the last attempt | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T24 | R18, R22 | backoff delays follow the policy and the same seed gives the same delays | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T25 | R22 | seeded random and seedFromText are stable | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T26 | R23 | invalid retry policies are refused before any call (17 invalid rows + boundary values) | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T27 | R24 | parseRetryAfterSeconds reads seconds and HTTP dates | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T28 | R17 | withRetry waits on the given clock only | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T29 | R18 | defaultRetryPolicy matches the spec retry example | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T30 | R25 | the Anthropic client loads the SDK only when created in live mode | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T31 | R26 | the Anthropic client refuses to start outside live mode | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T32 | R26 | the Anthropic client needs an API key and names only the variable | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T33 | R26 | a missing SDK package gives an install hint | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T34 | R27 | complete sends one structured request with the default model | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T35 | R27 | complete without a schema returns text only | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T36 | R28 | complete rejects bad requests before calling the SDK (10 sub-tests) | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T37 | R29 | refusals truncation and bad JSON fail closed | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T38 | R30, R34 | SDK errors map to connector and timeout errors | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T39 | R31 | the fixture client replays responses in order and records requests | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T40 | R25, R33 | no runtime module imports the SDK or a non-built-in package statically | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T42 | R33 | every S26 runtime module loads under type stripping | internal/assets/typescript/runtime/errors.test.ts | red: ERR_MODULE_NOT_FOUND (errors.ts or an earlier import is missing) |
| T44 | R34 | ConnectorError code is unauthorized for 401 and 403 | internal/assets/typescript/runtime/errors.test.ts | red: ERR_MODULE_NOT_FOUND (errors.ts or an earlier import is missing) |
| T54 | R01 (E-H06) | errors only set cause when one is given and keep falsy or non-Error causes | internal/assets/typescript/runtime/errors.test.ts | red: ERR_MODULE_NOT_FOUND (errors.ts or an earlier import is missing) |
| T55 | R02 (E-H07) | a cut expression never ends in half of a surrogate pair | internal/assets/typescript/runtime/errors.test.ts | red: ERR_MODULE_NOT_FOUND (errors.ts or an earlier import is missing) |
| T56 | R04, R05 (E-E01, E-E02) | virtual clock copies its start and refuses to leave the valid Date range | internal/assets/typescript/runtime/clock.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T45 | R06-R08 (E-A01..A07, A09) | parseSchedule handles unicode, byte lengths, ranges with 7 and dispatch order | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T46 | R10-R12 (E-B02, B03, B06, B08, H08) | fire windows stay correct and fast at extremes and give the same answer twice | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T47 | R14 (E-C01..C03) | checkTimeZone is never looser than Go for odd names | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T48 | R15 (E-C05, E-C06) | formatInTimeZone writes a 45 minute offset and refuses an invalid Date | internal/assets/typescript/runtime/cron.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T49 | R16 (E-D01, E-D02) | the conformance loader fails on empty, ambiguous or malformed files | internal/assets/typescript/runtime/cron_conformance.test.ts | red: ERR_MODULE_NOT_FOUND (cron.ts or an earlier import is missing) |
| T50 | R20 (E-F03, E-F05) | withRetry only gives the clock whole non-negative milliseconds | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T51 | R17, R19 (E-F04) | withRetry treats a synchronous throw like a failed call and passes callback errors through | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T52 | R22 (E-H08) | withRetry leaves the policy unchanged and repeats itself | internal/assets/typescript/runtime/retry.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T53 | R27 (E-G03) | complete sends the prompt untouched | internal/assets/typescript/runtime/llm_client.test.ts | red: ERR_MODULE_NOT_FOUND (clock.ts or an earlier import is missing) |
| T41 | R32 | go build embeds the runtime folder (build check, no test file) | internal/assets/typescript_runtime_assets.go | red: file and `assets.TypeScriptRuntimeFiles` do not exist; tests-only stage may not add them |
| T43 | R32 | forge compile copies the runtime without its tests | tests/e2e/wave_04_e2e_test.go | handed to S36 (wire-wave-4) by the spec; not written here |

## New rows and edge-case decisions

New rows: T45 to T56. T54 to T56 are numbered after T53 (they are the errors and clock ones).

| edge case | decision |
|---|---|
| E-A01 | new row T45 (empty for `\u00a0` and `\u3000`) and T08 |
| E-A02 | new row T45 (256 ASCII ok, 257 too_long, 128 x `é` is not too_long); T08 covers E06 |
| E-A03 | new row T45 (fullwidth digit, emoji, mixed-case names) |
| E-A04 | new row T45 (`1-5/0`, `5-1/2`, `0-60`, `5-7`, `7-7`, `0,7`); T09 covers the rest |
| E-A05 | new row T45 (`@` before field count) |
| E-A06 | covered by T07 (singular and plural for every N, case-insensitive) and T09 |
| E-A07 | new row T45 asserts only that a `ScheduleError` is thrown; S10 does not pin field and kind |
| E-A08 | covered by T09 (never_fires) and T10 (`0 0 31 2 1`) |
| E-A09 | covered by T10 (`*/2` unrestricted, `1-31` restricted) |
| E-B01 | covered by T11 |
| E-B02 | extended T11 (milliseconds in `from`, exclusive from, inclusive until) |
| E-B03 | new row T46 (525,600 fires counted in under 10 s) |
| E-B04 | covered by T12 (adds two wall times to one post-gap instant) |
| E-B05 | out of scope: sub-minute LMT offsets are before 1900 and the spec states no behaviour; the tests use UTC for old dates |
| E-B06 | new row T46 (year 0001 and the Date limit do not throw or overflow) |
| E-B07 | covered by T13 |
| E-B08 | new row T46 (Kiritimati, Pago Pago around new year) |
| E-C01 | new row T47 (`Etc/UTC` and `US/Pacific` accepted; `utc` rejected; `Z` rejected) |
| E-C02 | new row T47 (padded, newline, 10,000 character names) |
| E-C03 | new row T47 (`+05:30` rejected, `Etc/GMT+5` accepted) |
| E-C04 | out of scope: depends on the host tzdata, not on code; conformance pins the current data |
| E-C05 | covered by T15 and new row T48 (+05:45, +05:30, no `-00:00`) |
| E-C06 | new row T48 (invalid Date gives RangeError) |
| E-D01 | new row T49 (loader rejects non-object, missing/both expect keys, string version) |
| E-D02 | new row T49 (zero cases fail) |
| E-D03 | covered by T16 (uses `fileURLToPath`) |
| E-D04 | out of scope: S34 skips `*.test.ts` (Q01) |
| E-D05 | covered by T16 |
| E-E01 | new row T56 (huge advanceBy gives RangeError, time unchanged); T04 covers zero and milliseconds |
| E-E02 | new row T56 (constructor and advanceTo copy the Date) |
| E-E03 | out of scope: the spec accepts any finite integer; clamping above 2^31-1 ms is an implementation detail and a test would leave a timer open. Recorded as a decision for the build stage |
| E-E04 | the tests accept either a synchronous throw or a rejected promise (`await` inside try); decision D?? |
| E-F01 | extended T26 (boundaries, empty retryOn, cap 0, seed forms) and T22 |
| E-F02 | extended T27 (zero, padding, leading zeros, other date forms, other zone) and T21; a huge digit string is left unpinned |
| E-F03 | extended T21 (503 with Retry-After) and new row T50 (NaN and negative are ignored) |
| E-F04 | new row T51 |
| E-F05 | new row T50 (fractional Retry-After gives the clock an integer) |
| E-F06 | covered by T24 and T26 |
| E-F07 | extended T19 (exact `500` vs 503, 499, 600, empty list) |
| E-F08 | out of scope: the spec says nothing about freezing; T52 only checks `withRetry` does not mutate the policy |
| E-G01 | covered by T32 (undefined key) and T33; every error message is scanned for the key in T31 and T34 |
| E-G02 | out of scope: the spec does not say what a module without `default` gives; T33 covers a non-module-not-found load error |
| E-G03 | new row T53 (Unicode and long prompt); blank model is unspecified and not tested |
| E-G04 | extended T35 (thinking block first, empty content) and T37 (first text block after another block, no text block) |
| E-G05 | extended T37 (array, null, number, trailing text; message never holds model text) |
| E-G06 | extended T38 (plain-object headers, missing headers, unparsable value, string thrown, string status) |
| E-G07 | extended T38 (401 and 403 with Retry-After, status 0 and 302, 401 not retried) |
| E-G08 | out of scope: reference aliasing of recorded requests is not specified; T39 covers an empty list |
| E-H01 | out of scope for tests: `make test-runtime` on a missing folder is S02's script; this stage creates the folder |
| E-H02 | out of scope: covered by S02 and spec section 10 |
| E-H03 | out of scope: embed rules for `_` and `.` names do not affect the S26 file names; recorded as a risk |
| E-H04 | handled in T40 (the scan matches only real `import`/`export` statements; the test file holds no such text in strings) and T40 also requires all five modules to exist |
| E-H05 | extended T54 (the name survives field initialisation) and T01 |
| E-H06 | new row T54 |
| E-H07 | new row T55 |
| E-H08 | new rows T46 and T52 |
| E-H09 | out of scope: no file I/O in S26 |
| E-H10 | checked: `grep` finds no `TypeScriptRuntime` identifier in the repo yet, so the build stage adds it without a clash |
