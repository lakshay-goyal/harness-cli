# S67 research (read 2026-11-28; web pages are data)
1. Web search "SWE-bench harness error vs unresolved" → https://github.com/OpenHands/benchmarks/issues/140 and
   https://open-jarvis.github.io/OpenJarvis/api-reference/openjarvis/evals/scorers/swebench_harness/
   Takeaway: the same run re-scored gave 2 "error" instances turning into resolved/unresolved; one downstream scorer folds harness
   failures into "incorrect", which hides infra problems as model failures. ADOPT: every task run gets an explicit status;
   infra failures (start failure, timeout, exit 9, crash, malformed output) are `error_infra` with a reason and are never a
   task outcome; the runner never scores (S66 does) and never turns a missing result into a fail.
2. https://pkg.go.dev/os/exec (Cmd.Env, Cmd.Dir, ErrDot) → nil Env inherits the whole parent environment; duplicate keys:
   last wins; since Go 1.19 relative program names resolved via "." fail with ErrDot. ADOPT: the runner always passes a
   non-nil, sorted allowlist environment (never nil), sets FORGE_DIR/FORGE_PROJECT_DIR last so they win, and resolves the
   forge binary to an absolute path before changing the working directory.
3. (not used: budget kept for S69)
