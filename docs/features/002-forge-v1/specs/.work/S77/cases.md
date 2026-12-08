# S77 cases (the spec's §2, §6, §7 and §9 are the full versions; this is the working outline)

## EARS outline (R01–R32)
- Effect gate probe mode: R01 build (no connector/ledger, else invalid_probe_gate), R02 refuse every perform, R03 old modes unchanged.
- runtime/probe.ts: R04 target selection, R05 read-only registry (allowlist + idempotency key → gate), R06 run (one call,
  no retry, trigger seeds, chained inputs in memory), R07 classify (401 auth_failed, 403 scope_missing, missing_input
  skipped, gate → write_refused, else error; code pattern; never message), R08 overall status, R09 no outputs, no files.
- src/probe.ts / runProbeMain: R10 run + one JSON line + exit 0/1, R11 usage exit 2 / crash exit 1 without stdout.
- Go: R12 request shape, R13 live node checks vs spec, R14 preflight (entry, connectors.json, secrets names), R15 runner
  call, R16 strict decode + consistency + infra errors (bad exit, bad report, timeout, start error, cancel), R17 record
  saved, R18 passed vs ErrLiveProbeFailed, R19 logging, R20 workspace probe, R21 constructor nil checks, R22 repository.
- Deploy: R23 pass-through, R24 DeployWithProbe order. Commands: R25 forge probe, R26 deploy --probe, R27 no prober → 9.
- Update: R28 probing stage scope, R29 pass/fail mapping, R30 untouched without the check, R31 nil dependency.
- R32 secrets never stored (names only, patterns, RedactText).

## Edge cases (checklist: empty, boundary, invalid, missing file, corrupt, concurrency, cancel, timeout, partial
## failure, secrets, injection, ordering, idempotency, large input)
empty workflow of reads; only write nodes; --node on write node; unknown node; duplicate --node; chained read whose
upstream failed; read input from an llm node (never run → skipped); MCP package missing in workspace; connectors.json
missing; connector missing from connectors.json; secret missing / blank; 401 vs 403 vs 429 vs 500; tool_error
without status; body attempts write through registry (other op / idempotency key); probe gate given a connector; mode
"Probe"; report with unknown field / extra line / 2 MiB / exit 0 with failed / exit 3; stderr holds a key-shaped
string; timeout; ctx cancel; save failure; deploy --probe already deployed (probe first, then exit 4); deploy
without --probe output unchanged; update plan without probe; connector_change only on write nodes; reinstall mode;
probe concurrent with a scheduled run (no lock; reads only); old compiled project without src/probe.ts.

## Test plan outline
TS first (effect gate, probe runtime, main), then Go bottom-up: request, repository, service (constructor, guards,
runner, decode, record, workspace, logs), decorator, mapper, commands, update stage, real-node test, e2e hand-overs.

## Open questions (safe defaults)
Q01 retries → none, one call per read node. Q02 timeout → 120 s constant. Q03 connector change only on write nodes
→ probe not run, Info log, update continues. Q04 S34 goldens outside Owns → refresh with `-update` in S77's worktree.
Q05 run lock → not taken. Q06 connectors.json for update probe → live project's. Q07 MCP tool_error auth failures
→ `error` with S27 code. Q08 probe before deploy guards → accepted (read-only, cheap).
