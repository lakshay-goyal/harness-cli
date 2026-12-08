# S55 cases
EARS → spec §2 R01–R22. Checks: success_rate (≥0.95, min 5 of last 20 finished runs since deploy), latency (p95 ≤ 0.8×RunTimeout),
llm_cost (MTD vs budget: >100% tripped, projected >100% or MTD >80% warn), judge_drift (score < baseline−0.10 tripped), auth (latest
auth-coded failure newer than latest success → tripped). Status ok|warn|tripped|unknown; exit 6 only tripped; unknown shown, exit 0.
Regression capture: every failed final run since deploy without fixture → regressions/<run-id>.json (immutable) BEFORE alerts; alert
run_failure per run referencing fixture. Alerts keyed (check + UTC day, or run id) → at most once. Edge: no deployment (3), undeployed (3),
zero runs, all running, runs before deploy ignored, multiple index lines per run (last wins), negative durations, missing spans, corrupt
alerts.jsonl (1), fixture exists (skip), disk full mid-capture (1, no alerts), ctx cancel (10), judge error (unknown), no verify report
(drift unknown), budget 0 (unknown), cap 20 fixtures/run, unicode/secret in reason redacted, output >16 KiB truncated for judge.
Open: Q01 credential expiry date source; Q02 thresholds as settings defaults; Q03 notify channel; Q04 DTO/mapper Owns; Q05 unknown exit 0.
