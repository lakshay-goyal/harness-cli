# Validation of slice 1b (helper call cost), commit 909efd2c

Method: own detached copy, real `forge` binary with the repo's fake SDK, and both real sidecar hosts with the real Agent
SDK and the real Claude Code binary (2.1.332) against a local stand-in for OpenRouter. No live call. Spent: 0 USD.
The lab scripts are in /private/tmp/claude-501/s/280198371554/scratchpad/lab (mock.py, drive.py, s3.py, s4.py, probe.py).

## Verdict per ledger row

| Row | Verdict | Command and deciding output |
|---|---|---|
| S08-003 | PASS, with a test gap (N2) | `grep PriceUsage/PerMillionUSD` over production code: the only formula is `price_calculation.go:37-41`. Runs, spans and the projection (`cost_service.go:314,324`) call it. The monitor (`monitor_service_guards.go:341`) turns a budget into a token limit, which is not a price. |
| S08-007 | PASS | Recomputed from `forge-demo/.forge/events.jsonl`: `total 4.679 1.587 gap 3.092 searches 32 fetch 53`, x2.45 to x3.36 per run, as in the spec. The 86 percent part is a conclusion, not a measurement, and the spec says so. |
| S08-076 | PASS on the mechanism; the live numbers are the author's | Real SDK, both hosts: every helper id the mock served came back once. `go test -tags e2e -run HelperCallCost`: PASS, run cost 0.00005 from `openrouter_cost`. The five live figures were not repeated. |

## Findings

### Major

**M1. Turning telemetry on changes what the user's and the administrator's own telemetry does.**
`sidecars/typescript/src/telemetry_receiver.ts:22,31`, `sidecars/python/forge_sidecar/telemetry_receiver.py:27,72`.
Only the process environment is checked. Two other places set these variables for the SDK's child process:

a) Managed settings with `OTEL_*` and without `CLAUDE_CODE_ENABLE_TELEMETRY` (the case D50 names). Worse than D50 says:
   not only does the cost stay an estimate. Forge switches the telemetry on, and logs and metrics go to the
   administrator's collector, which got nothing before. With `OTEL_LOG_USER_PROMPTS=1` there, the prompt text goes too.
   - with the receiver: `managed_off helper_calls 0 collector paths {'/v1/logs': 2, '/v1/metrics': 2} ... prompt text seen: True`
   - receiver off (as before the slice): `collector paths {}`
   - Shown with the TypeScript host and a private copy of the CLI whose managed folder was pointed at the lab, because
     the real folder needs root. Not run with the Python host; it sends the same variables to the same CLI version.

b) The `env` block of `~/.claude.json`. This one is not named by the author. Both hosts, unmodified CLI:
   - telemetry on: the user's collector loses all log events. Before `{'/v1/logs': 1, '/v1/metrics': 1}`, now only
     `/v1/metrics`. This contradicts "it is never redirected" (`docs/architecture/overview.md:189`).
   - variables set but telemetry not on: metrics are now sent to the user's collector; before, nothing.

Not affected: shell variables (with and without the enable variable), `~/.claude/settings.json`, project settings. Forge
loads no settings files, so those two had no effect before either.

Can the sidecar detect it? Mostly. TypeScript: the SDK's `resolveSettings({settingSources: []})` returned the managed
`env` in 19 ms without starting the CLI (marked alpha; it does not run a `policyHelper`). Python has no such function:
it can read `managed-settings.json` and `managed-settings.d`, but not MDM profiles. Both can read `env` in
`~/.claude.json`. When any `OTEL_*` or the enable variable is found: start no receiver, as for shell variables.
Likelihood is low (few users), but it sends data to a place that did not get it before, so it should be fixed or
accepted by the user explicitly.

### Minor

**N1. A known helper call can be left out while the run is marked exact.** `internal/services/shared/helper_call_cost.go:22,35`
with `run_cost_service.go:34-35`. When the SDK's totals do not hold the helper's tokens, the cost is dropped (or was never
found) and no tokens are left to estimate, so the source stays `openrouter_cost`.
Unit probe: main loop $0.20, helper record $0.05, totals = main loop only gives `$0.200000 openrouter_cost`. The same with
a missing record. I could not cause it with the real SDK: in every run the totals held the helper's tokens. Fix: when a
helper call was seen and its cost is not in the sum, mark the run as an estimate.

**N2. No test notices a second price formula in the cost projection.** `internal/services/shared/cost_service.go:314,324`.
I replaced both `PriceUsage` calls with an own formula: all of `./tests/internal/services/...` still passed.
Not a failure of S08-003 (the code is right), but the slice changed this code, so AGENTS.md section 8 rule 1 asks for a test.

**N3. The wait adds up.** The limit is 15 s per run with helper calls (`generation_cost_reader.go:20`), not per command.
`forge intake` with three such runs took 45.7 s when OpenRouter answered 404, 429, 500, hung or was unreachable, and 0.7 s
without a wait. Nothing tells the user why. A normal record is 6 to 11 s late, so every such run waits that long.

**N4. One missing record uses up the time of the others.** `generation_cost_reader.go:72`: the calls are asked in order, so
a first record that never appears leaves all later ones an estimate. Safe, only less exact.

**N5. The hosts differ in small ways.** Same id with another model: TypeScript keeps one, Python keeps two (`telemetry_receiver.py:54`
compares the whole entry, the README says "each id once"). An export without `Content-Length` (chunked): TypeScript reads
it, Python answers 200 and drops it (`:105`). GET and PUT: TypeScript 200, Python 501. The current CLI sends
`Content-Length`, so none of this shows today. Go does not remove a double id itself.

**N6. No test for a port that cannot open**, in either host (`telemetry_receiver.ts:36-39`, `telemetry_receiver.py:74-77`). The
behaviour is right, see below.

## What held

- Two runs at once with three searches each, both hosts: no id in both runs, all six seen.
- Resumed session: only the new helper call is sent; run and session cost add up (unit probe $0.25 and $0.50, exact).
- Cancelled run: ids are in the abort answer, the cost is an estimate. Ctrl+C during the lookup ended Forge in 0.07 s.
- Run without a helper call: no ids, so no lookup.
- Sent twice: counted once (both hosts).
- 401, 404, 429, 500, bad JSON, hang, closed port, redirect, null cost, own provider key: the run finished with exit 0 and
  its result, cost $0.000060 as an estimate. 401 comes from the author's e2e test, the rest from mine.
- Port cannot open: forced with a macOS sandbox rule that denies every bind. Both real hosts finished the run, without
  `helper_calls`. No test in the repo covers this case (minor, N6).
- Receiver: 127.0.0.1 only (`lsof`, and the LAN address refused), wrong path 404, 5 MiB 413, closed after the run and after
  an abort.
- Key: not in events, logs (debug level), process list or output; only in `credentials.json`. Redirects are refused.
- Generation ids and telemetry text: in no saved file.

## Repo checks on the untouched commit

- fmt-check, vet, build, unit tests: passed. Lint: `0 issues` (second try; the first was blocked by another lint run).
- TypeScript sidecar: 328 passed, 7 skipped (NOT RUN). Python sidecar: 287 passed.
- Full e2e and race: passed (`ok harness_cli/tests/e2e 625.808s`; race: the shared service and adapter packages only)

## Not checked

- No live call; the author's five live amounts are taken from the documents.
- Page reading itself (`web_fetch_apply`): I used the web search helper with the real SDK, page reads only with the fake SDK.
- Managed settings from MDM or from the server; the managed case with the Python host.
- Linux and Windows. `make cover` and `make test-runtime`.
