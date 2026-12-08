# S26 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major (CROSS-SPEC line) | R16 | CROSS-SPEC: name the exact `cron_cases.json` keys (S10 §4). R16 also compared "each instant" even though `expect_fire_times` is optional in S10. | R16 now lists S10's keys: `schema_version`, `rules`, `parse_cases` (`id`, `expression`, one of `expect_canonical`/`expect_error{field,kind}`), `fire_cases` (`id`, `expression`, `timezone`, `from`, `until`, `expect_count`, optional `expect_fire_times`). It also says what each key is compared with, keeps the `schema_version` 1 check, and compares instants only when `expect_fire_times` is present. |
| F2 | minor | D06 / §4.1 | S10 moved its typed cron errors to `internal/apperrors/cron_errors.go` (`ErrInvalidSchedule`, `ErrInvalidTimeZone`), and its field and kind constants are in `internal/cron/schedule.go`. D06 still cited "cron_errors.go constants". | Updated the D06 source and the §4.1 comments. Codes checked: TS `ScheduleError.code` `invalid_schedule` and `ZoneError.code` `invalid_time_zone` equal the Go `ErrorCode()` values (S10 §4). |
| F3 | minor | §4.1 / T02 | The TS `ScheduleError` message cuts the expression to 80 characters; Go cuts to 80 bytes. | No change: D06 says only `field` and `kind` must match Go, and conformance compares only those. |

Checked and found consistent: S10 rules (256-byte limit, every-N lists, DST gap/repeat rules, window `(from, until]`, blank/`Local`/unknown zone rejection); the conformance file path relative to the runtime folder; S02's `make test-runtime` (node ≥ 22.18, no file list); D08 helper/builder models. The folder embed needs no file list, so S27 and S35 need no Go change. The real-binary row T43 goes to S36 (`wave_04`), as the settled handover says. No secrets go into messages, API keys are read only from `options.environment`, and the SDK is loaded only in live mode with `maxRetries: 0` (retry happens at one point). No S27 import, so the same wave is safe. §5 matches the Owns cell. Dependency S10 is in wave 2. The REFINEMENTS notes (S34 skips `*.test.ts`, seed derivation) are already in §8.

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| ConnectorError `unauthorized` (R10 cross-spec) | R01, R34, D18, §4.1, E38, T38, T44, §5 row 2 | `ConnectorError.code` is `unauthorized` for HTTP 401/403 and `connector_error` otherwise, for every producer including `complete`. Retry rules unchanged (401/403 still not retried). T44 (errors.test.ts) and T38 (llm_client.test.ts) prove it. Feeds S34 span/`RunSummary.error_code` and S55's auth monitor (with S51's `secret_missing`). |

VERDICT: pass
