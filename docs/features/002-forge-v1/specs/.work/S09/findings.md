# S09 findings (checked 2026-11-28 at d8d6c6d)

## Errors
- internal/apperrors/exit_codes.go:6-12 codes 0-4 today; S02 adds 9 `ExitCodeDependencyUnavailable` and 10 `ExitCodeCancelled` (06-contracts §3).
- internal/apperrors/exit_codes.go:16 `ExitCodeFor` uses errors.As on `ExitCoder`, so wrapped typed errors keep their code.
- internal/apperrors/error_interfaces.go:10 `ExitCoder`, :16 `ErrorCoder`.
- internal/apperrors/project_errors.go:6-20 shape to copy: struct, `NewErrXxx`, `Error()`, one-line `ExitCode()`/`ErrorCode()`; wrapping errors add `Unwrap()` (:40-55).
- internal/apperrors/validation_errors.go:6 `ErrInvalidInput{Field, Reason}` exit 2 — reused for bad config values and bad ProcessSpec.

## Config
- internal/config/config.go:13-23 defaults and env-name constants; :37 `Load()`; :44 invalid value → `NewErrInvalidInput(envName, reason)`;
  :50 `readEnvOrDefault` is unexported, so sidecar_config.go has its own small reader (or reads os.Getenv directly).
- internal/config/config_test.go:5 tests use `t.Setenv` — copy for sidecar_config_test.go.
- 05-architecture §3.5: per-domain `internal/config/<domain>_config.go` with `Load<Domain>Config()`; config.go is not edited.

## Logging, version
- internal/logger/logger.go:19 `NewWithWriter(writer, level)` — tests capture sidecar stderr forwarding in a bytes.Buffer at debug.
- internal/testutil/testutil.go:22 `DiscardLogger()`.
- internal/version/version.go:7 `Version = "dev"` — sent as `forge_version` in sidecar.hello.

## Build and tests
- go.mod:3 Go 1.24 → `exec.Cmd.Cancel`/`WaitDelay` (Go 1.20) and `context.AfterFunc` are available; no new dependency needed.
- Makefile:25-26 `make test` = `go test ./...` without `-race`; S09 cannot edit Makefile (05 §3.2) → race run is in §10 and handed over.
- Makefile:32 coverage over ./internal/... — internal/sidecar counts toward the 60% gate.
- No internal/sidecar, sidecars/ or internal/config/sidecar_config.go exist today (ls internal/, ls repo root).

## Neighbours (contracts only, same or later wave)
- 06-contracts §5 S07: `AgentRunRequest{RunID, ProfileName, SystemPrompt, Prompt, Model; AllowedTools, WriteAllowlist; MaxTurns, TokenBudget;
  OutputSchemaJSON; ResumeSessionID, WorkingDirectory}`, `AgentRunResult{SessionID, FinalText, StructuredOutputJSON, Usage, StopReason}`,
  `Usage{Model, InputTokens, OutputTokens, CacheReadTokens, CacheWriteTokens, CostUSD}`, `Event{At, RunID, Type, Data}`.
- 06-contracts §5 S08: `ToolCallRequest{Phase, ProfileName, ToolName, InputJSON, TargetPath, EffectClass}`, `ToolCallDecision{Allow, Capture, Reason}`.
- 06-contracts §5 S17: `NewSidecarCoreAdapter(client sidecar.Client, decider ToolCallDecider)` — consumer of this package.
- 08-workflow.md:54 S31 owns `sidecars/python/forge_sidecar/text_extract*.py` → Python package name `forge_sidecar`.
