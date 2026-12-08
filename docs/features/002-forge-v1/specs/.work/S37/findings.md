# S37 findings (current code at d8d6c6d plus contracts of earlier waves)

## Code that exists today
- `internal/services/project_service.go:24` interface + `:31` private struct + `:39` constructor taking repository, logger, clock: the shape GapService copies.
- `internal/services/project_service.go:52-66` guard → map → save → `logger.Error` + typed error → `logger.Info`: the method shape.
- `internal/services/project_service_guards.go:6-16` guard method on the service struct returning a typed error: copy for `guardGapsExist`, `guardHasVerifiedClaims`.
- `internal/apperrors/project_errors.go:39-55` wrapping error with `Err`, `Unwrap`, `ExitCode`, `ErrorCode`: copy for `ErrGapAnalysisFailed`, `ErrSavingGaps`.
- `internal/apperrors/project_errors.go:5-20` plain error with a field: copy for `ErrMustGapRejected`.
- `internal/apperrors/validation_errors.go:6-21` `ErrInvalidInput{Field, Reason}` exit 2: reused for bad gap answers.
- `internal/apperrors/exit_codes.go:16-27` `ExitCodeFor` uses `errors.As` on `ExitCoder`, so the outermost error that implements `ExitCode` decides; a wrapper that wants to keep an inner code must ask the inner error itself.
- `internal/apperrors/error_interfaces.go:10` `ExitCoder`, `:16` `ErrorCoder`.
- `internal/cli/init_command.go:16-47` command steps 1–4; `:45` flag registration.
- `internal/cli/status_command.go:25-29` printing with `command.OutOrStdout()`.
- `internal/cli/execute.go:48-51` errors are printed once as `Error: %v` and mapped to an exit code.
- `internal/mappers/project_mapper.go:31` `ToProjectStatusDTO`: pure model→DTO mapper; `:16` display time format constant.
- `internal/dtos/project_status_dto.go:9-14` DTO with json tags.
- `internal/repositories/project_repository.go:36-42` JSON `MarshalIndent` then `WriteFile`.
- `internal/storage/file_store.go:15-21` FileStore (S02 adds AppendFile, ListFiles, DeleteFile).
- `internal/testutil/testutil.go:14` `FixedTime` 2026-11-28 09:00 UTC; `:17` `FixedClock`; `:22` `DiscardLogger`; `:31` `FailingFileStore`.
- `internal/services/project_service_test.go:16` test constructor helper on a memory store.
- `internal/cli/cli_test.go:23` old `runForge` helper; S02 adds `runCommandForTest` (06-contracts §5 S02).

## Contracts from earlier waves this spec relies on (06-contracts.md)
- §5 S03: `PhaseService{CurrentState, StartPhase, RecordGate, CompletePhase, BlockPhase, AddBuildCost, AppendAudit}`; `GateRecord{Gate, Decision, DecidedBy, DecidedAt, Note}`; `AuditEntry{At, Kind, Subject, Detail, By}`; gate per phase research→gaps_acknowledged; `PhaseRecord.Status` pending|running|passed|blocked|stale.
- §5 S04: `IntentRepository{FindIntent, IntentExists}`; `IntentContract{Goal, Trigger, Inputs, Outputs, Autonomy, Constraints, SuccessCriteria, …}`.
- §5 S06: `Claim{ID, Facet, Claim, Level, Sources, Status, AppliesTo, …}`; `ReferenceWorkflow{Steps}`; `ReferenceStep{Order, Text, ClaimIDs}`; `Gap{ID, Severity, RequestSays, PracticeSays, ClaimIDs, Decision, Reason, Override}`; `GapList{SchemaVersion, Gaps}`; `ResearchRepository{FindClaims, SaveReference, FindReference, SaveGaps, FindGaps, SaveBrief}`.
- §5 S07: `CoreAdapter.Run(ctx, AgentRunRequest, EventSink) (AgentRunResult, error)`; `AgentRunRequest{RunID, ProfileName, SystemPrompt, Prompt, Model, AllowedTools, WriteAllowlist, MaxTurns, TokenBudget, OutputSchemaJSON, …}`; `AgentRunResult{SessionID, FinalText, StructuredOutputJSON, Usage, StopReason}`; `Usage.CostUSD`.
- §5 S08: `ProfileRepository.FindProfile(name)`; `AgentProfile{Name, Model, SystemPromptFile, Mode, AllowedTools, WriteAllowlist, MaxTurns, TokenBudget}`. The profile holds a prompt *file* name; the system prompt text itself is S08's (the spec assumes S08 or S17 resolves it; this spec passes `ProfileName` and leaves `SystemPrompt` empty when the profile has no loaded text — see Q05).
- §5 S19: `Question{ID, Slot, Text, Kind, Options, Default, Recommended, Why}`, `QuestionOption` (fields not listed), `Answer{QuestionID, Values, UsedDefault}`, `Prompter.Ask`; `cli.NewTerminalPrompter(in, out)`, `adapters.NewAnswerFilePrompter(path)`.
- 05-architecture §8.2: fetched or model-produced text is data inside a delimited block; §8.1 fail closed.
- 05-architecture §9: phase shape StartPhase → load → adapters → save → gate → RecordGate/CompletePhase or BlockPhase.
- 05-architecture §3.2: may not edit app.go, root_command.go, cli_test.go, e2e file, exit_codes.go, testutil.go.

## Gaps in what earlier specs define
- `QuestionOption` fields are not in 06-contracts (assumed `Value`, `Label`; Q04).
- Return value of `ResearchRepository.FindClaims` when `claims.jsonl` is missing is not defined (handled both ways: empty slice or `fs.ErrNotExist`).
- `AgentProfile.SystemPromptFile` resolution is not defined (Q05).
