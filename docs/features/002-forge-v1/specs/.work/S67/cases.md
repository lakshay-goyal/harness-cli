# S67 cases (condensed; the spec §2/§6/§7/§9 are the full versions)
EARS themes: R01-R05 option guards + binary lookup; R06-R09 task loading, filter, task guards; R10-R12 run id, run.json start/finish;
R13-R16 per-task isolation (folders, persona outside workspace, allowlist env, command line with `--`); R17-R20 classification
(cancel, timeout, start failure, truncation, exit-code table, JSONL check); R21-R22 artifacts + redaction; R23-R25 run status and
returned errors; R26 bounded parallelism; R27-R28 command output.
Edge checklist hits: blank/long/unicode filter; goal starting with "-"; missing tasks dir; corrupt task.yaml; bad enum; persona invalid;
duplicate filter terms; run twice (new run id each time; same id → exit 4); disk failure mid-run (task.json save fails → exit 1,
run.json attempted); wrong flags (parallel 0/9, timeout 30s/7h, absolute --out, `..` in --out, --out inside FORGE_DIR); binary
missing / relative; paths with spaces (argv, no shell); relative FORGE_CORE_SCRIPT re-anchored; fixed clock → wall 0.
Open questions (safe defaults): Q01 filter grammar → comma list exact id or category; Q02 HOME passed through for SDK/codex
login; Q03 child exit 1 → error_infra internal_error; exit 10 without our cancel → completed (scorable); Q04 defaults parallel 2
(max 8), timeout 30m (1m..6h); Q05 no --json (no DTO in Owns); Q06 --out must be relative to the project folder; Q07 no fake
credential values injected (stop-after simulate needs none; allowlist strips real ones).
Test order: isolation pure funcs → classification → repository → service guards → loading/filter → run happy → errors → command.
