# S26 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §7 T43 | e2e row first pointed at S28 with a Go test reading the embed FS, which is not a real-binary scenario | moved to wire-wave-4 (S36) as a `forge compile` check (no *.test.ts copied) — fixed |
| F02 | minor | §2 R23 | the 0–10 cap on maxRetries has no source | recorded as Q02 with default 10 — kept |
| F03 | minor | risk | Node ICU tz data and Go's embedded time/tzdata may differ for future rule changes | conformance cases are historical/2026; drift shows up as a conformance failure, which is the intended alarm — noted for report |
| F04 | ok | 06-contracts §7 | all §7 names kept (Clock, SystemClock, VirtualClock advanceTo/now, parseSchedule, nextFireTimes, withRetry(operation, policy, clock), ConnectorError{status, retryAfterSeconds}, TimeoutError, MalformedResponseError, LlmClient, createAnthropicLlmClient) | — |
| F05 | ok | Owns | every file in §5 matches `{clock,cron,retry,errors,llm_client}*.ts` or the Go embed file, plus built note | — |
| F06 | ok | safety §8 | fail closed: unknown retryOn token, unknown zone, refusal/max_tokens, non-live LLM; secrets: key never in messages (T32/E35) | — |
Re-ran check_spec after F01: ok.
