# S67 brief · bench-runner
Task row (08-workflow.md:92): S67 | bench-runner | REQ-F13 | depends S18, S59 | wave 8 | deep |
Owns: int/services/{bench_runner_service,bench_isolation}*, int/models/bench_run.go, int/repositories/bench_run_repository*,
int/cli/bench_command*, int/apperrors/bench_errors.go. Wiring: S68 (wire-wave-8). Later: S70 A/B reuses the runner per arm.
SPEC-NOTES S67: `forge bench run`: per-task isolated dir, fake creds, stubbed connectors, runs `forge exec --json --persona …
--stop-after simulate` (S72 contract only; tests fake exec via ProcessRunner), bounded parallelism, per-task timeout,
artifacts .forge-bench/runs/<run>/<task>/, infra classification; run summary (scorecard is S66).
REQ-F13 (02-requirements.md:27): ForgeBench personas + A/B; "runner over forge exec".
PRD §11.1 (00-prd.md:668-672): "Run: forge exec --json in an isolated container per task. Credentials are fakes and all
connectors are stubbed." §11.2 metrics incl. cost and wall time (S66 computes). §11.3 paired runs (S70).
Contracts: 06 §1 `forge bench run [--tasks dir] [--filter] [--out dir]` (S67); `forge exec --json [--answers] [--persona file]
[--output-schema] [--stop-after phase] "<goal>"` (S72, wave 10 — only this line + "JSONL events on stdout, logs on stderr,
same exit codes" exists). §3 exit codes 0–10. §4 env vars FORGE_DIR, FORGE_PROJECT_DIR, FORGE_CORE…, FORGE_DEPLOYER (fake).
§8 run ids run-<UTC yyyymmddThhmmss>-<6 hex>.
S18 §4: adapters.ProcessRunner{Run(ctx, ProcessRequest) (ProcessResult, error); LookPath}, ProcessRequest{Command, WorkingDirectory,
Env, Stdin, Timeout, MaxOutputBytes}, ProcessResult{ExitCode(-1 signal), Stdout, Stderr, *Truncated}; timeout → error matching
context.DeadlineExceeded; ctx end → ctx.Err().
S02: services.RunBounded(ctx, tasks, workerLimit) []error; FileStore AppendFile/ListFiles/DeleteFile; runCommandForTest.
S51 §4: services.NewLiveRunID(now, randomSource) (string, error), LiveRunIDPattern.
05-arch §6: RunBounded allowed for bench tasks. §8.1 infra error is error_infra never pass/fail. §3 hot spots.
S59: NOT WRITTEN (only .work brief). Names assumed → §9.
