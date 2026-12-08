# S24 findings (checked 2026-11-28 at d8d6c6d)

## Code that exists today
- `internal/services/project_service.go:24` interface `ProjectService`; `:31-35` private struct with injected dependencies; `:39-49` constructor `NewProjectService(repository, logger, currentTime)` returns the interface. S24 copies this shape for `UsePolicyService`.
- `internal/services/project_service.go:59-62` on failure: `logger.Error(...)` then return a typed error wrapping the cause. `:64` success logs at Info.
- `internal/services/project_service_guards.go:6` guards are private methods `guardXxx() error` on the service. S24 copies this in `use_policy_guards.go`.
- `internal/apperrors/project_errors.go:5-20` error struct + `NewErrXxx` + `Error()/ExitCode()/ErrorCode()`; `:39-55` wrapping error with `Unwrap()`. S24 copies this in `policy_errors.go`.
- `internal/apperrors/error_interfaces.go:10` `ExitCoder`, `:16` `ErrorCoder`.
- `internal/apperrors/exit_codes.go:6-12` only codes 0–4 exist today; `:16` `ExitCodeFor` uses `errors.As` on `ExitCoder`, so the outermost typed error decides the exit code. Codes 8, 9 and 10 are added by S02 (06-contracts.md §3, decisions.md D10).
- `internal/apperrors/validation_errors.go:6` `ErrInvalidInput{Field, Reason}`, `:12` `NewErrInvalidInput(field, reason)` → exit 2.
- `internal/validators/string_validators.go:19` `RequireNotBlank(field, value) error` returns `ErrInvalidInput`.
- `internal/repositories/project_repository.go:8,37,53` JSON is encoded/decoded with `encoding/json` (stdlib).
- `internal/models/project_state.go:27-34` models are plain structs with json tags, constants for enums at `:16-24`.
- `internal/testutil/testutil.go:14` `FixedTime` 2026-11-28 09:00 UTC, `:17` `FixedClock()`, `:22` `DiscardLogger()`.
- `internal/services/project_service_test.go:16` test helper builds the real service; `:21-35` arrange/act/assert layout; `:43-46` `errors.As` on the typed error; `:58` `errors.Is` keeps the cause.
- `internal/app/app.go:40` services are built in the factory with `time.Now`; S24 does not edit it (05-architecture.md §3.2).
- `internal/cli/execute.go:48` `printErrorAndGetExitCode` prints `Error: <err.Error()>` once, so the refusal message (with alternatives) must be inside `Error()`.
- `go.mod:5` only Cobra; no `golang.org/x/text` (so no NFKC normalisation; ADR 0002).
- There is no `internal/assets/` package yet; S02 creates `internal/assets/assets.go` (08-workflow.md S02 Owns). 06-contracts.md §5 S04 shows the pattern `internal/assets/intent_schema_assets.go: var IntentSchemaJSON []byte`.

## Contracts from earlier waves that S24 relies on (06-contracts.md, no spec text yet)
- §5 S04: `models.IntentContract{ … Autonomy AutonomyLevel /*L0..L3*/; … RegulatedDomain string … }`. The constant names of `AutonomyLevel` are not published, so S24 converts with `models.AutonomyLevel("L1")` and compares `string(intent.Autonomy)`.
- §5 S07: `adapters.CoreAdapter.Run(ctx, AgentRunRequest, EventSink) (AgentRunResult, error)`; `AgentRunRequest{RunID, ProfileName, SystemPrompt, Prompt, Model string; AllowedTools, WriteAllowlist []string; MaxTurns, TokenBudget int; OutputSchemaJSON []byte; ResumeSessionID, WorkingDirectory string}`; `AgentRunResult{SessionID, FinalText string; StructuredOutputJSON []byte; Usage Usage; StopReason string /*completed|max_turns|budget|aborted|error*/}`; `EventSink{Emit(Event) error}`.
- §4: `FORGE_HELPER_MODEL` default `claude-haiku-5-5` is loaded by S07's `internal/config/core_config.go`; S24 receives the model name through its constructor.
- §3: exit 8 `ExitCodePolicyRefused` (`ErrRequestRefused`), 9 `ExitCodeDependencyUnavailable`, 10 `ExitCodeCancelled`, 1 `ExitCodeInternalError`.
- §8: run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`.
- 05-architecture.md §1: services depend on adapter interfaces through constructors; adapters return raw errors and never log; §8.1 fail closed; §8.2 untrusted text is quoted in a delimited data block.
- 05-architecture.md §7 + WRITER-BRIEF §4: YAML is parsed only in repositories; S24 owns no repository, so its embedded rule file is JSON decoded with `encoding/json` (the same way the service must decode `StructuredOutputJSON`).
