# S18 built: codex judge adapter

No command is added. S20 (wire-wave-2) wires the factory into `internal/app/app.go`.

## Files by layer
- errors: `internal/apperrors/judge_errors.go` (six judge errors, exit 9 except `ErrPreparingJudge`, exit 1).
- config: `internal/config/judge_config.go` (`LoadJudgeConfig`: `FORGE_JUDGE`, `FORGE_CODEX_COMMAND`, `FORGE_JUDGE_FALLBACK_MODEL`, `FORGE_CORE_SCRIPT`).
- adapters: `process_runner.go` (+ `_unix.go`, `_other.go`), `codex_judge_adapter.go` (+ `_events.go`),
  `core_judge_adapter.go`, `judge_adapter_factory.go`, all in `internal/adapters/`.

## Rules
- `ProcessRunner` runs a program with no shell, in its own process group (unix), caps each output stream
  (16 MiB default), kills on cancel or timeout and stops waiting 2 s later. A non-zero exit is data.
- Codex judge: private `0700` temp folder with `materials.json`, `rubric.md`, `verdict.schema.json` (`0600`), removed on every path.
  Command line: `codex exec --json --sandbox read-only --cd <tmp> --skip-git-repo-check --ephemeral --ignore-user-config --color never --output-schema <tmp>/verdict.schema.json --output-last-message <tmp>/verdict.json [--model M] -`, prompt on stdin.
  The verdict comes from the verdict file; stdout JSONL gives usage (summed over `turn.completed`) and failure events.
- Core judge: fresh context, no tools, no resume, empty temp folder, discarding event sink.
- Fallback: codex missing (LookPath fails, or start fails with not found) means the core judge on the fallback model with `FellBack=true`.
  Codex installed but failing is `ErrJudgeFailed` (no fallback). Exit 9 `ErrNoJudgeAvailable` only when the core is nil or `ErrSidecarUnavailable`.

## How to try it
`go test ./internal/adapters/... ./internal/config/... ./internal/apperrors/...`. No test needs codex, Node or Python.
T25 (e2e) is handed to S20.

## Note
`ErrJudgeFailed` has a field `ExitCode` (the judge program's exit code), which Go does not allow next to an
`ExitCode()` method. It unwraps to a small error that carries Forge's exit 9, so `apperrors.ExitCodeFor` still returns 9.
