# S29 findings (code at d8d6c6d; read 2026-11-28)

No code of waves 1–3 exists yet in the checkout, and `specs/` holds no earlier spec. Everything S29 needs from
S03, S04, S07, S08, S14, S19, S24, S25 is therefore taken **only** from `06-contracts.md` §5 (binding). Facts below are
the reference code S29 copies.

## Command shape
- F01 `internal/cli/init_command.go:16` reference command; steps 1–4 at `:24-41` (request → Validate → one service call → DTO print); flag registration `:45`.
- F02 `internal/cli/init_command.go:40` prints with `fmt.Fprintf(command.OutOrStdout(), …)`.
- F03 `internal/cli/execute.go:48` `printErrorAndGetExitCode` is the single place errors are printed (`Error: %v`), exit code from `apperrors.ExitCodeFor`.
- F04 `internal/cli/root_command.go:20-24` the one `AddCommand` list (wiring spec only, 05 §3.2).
- F05 `internal/cli/root_command.go:15-17` `SilenceErrors`/`SilenceUsage` are set on the root, so sub-commands return errors and never print them.
- F06 `internal/cli/cli_test.go:23` old `runForge` helper; 06-contracts §5 S02 replaces it for new tests with `runCommandForTest(t, command, standardInput, arguments...) commandTestResult` in `internal/cli/command_test_helpers_test.go`.

## Request and validation
- F07 `internal/requests/init_project_request.go:12-15` limits as named constants; `maxProjectGoalLength = 500` at `:14`.
- F08 `internal/requests/init_project_request.go:24-38` `Validate()` chains validators with early returns.
- F09 `internal/validators/string_validators.go:19` `RequireNotBlank`, `:27` `RequireMaxLength` (counts runes, `:28`).
- F10 `internal/apperrors/validation_errors.go:6-21` `ErrInvalidInput{Field, Reason}` → exit 2, message `invalid <field>: <reason>`.

## Service shape
- F11 `internal/services/project_service.go:24-29` interface with doc comments; `:31-35` unexported struct; `:39-49` constructor takes every dependency plus `currentTime func() time.Time`.
- F12 `internal/services/project_service.go:52-66` guard → map → save → on failure `logger.Error` **and** return typed error (`:60-61`) → `logger.Info` on success (`:64`).
- F13 `internal/services/project_service_guards.go:6-16` guard reads through the repository, wraps a storage error in a typed loading error (`:9-10`).
- F14 `internal/services/project_service.go:57` services call mappers to build models (request → model).

## Errors
- F15 `internal/apperrors/project_errors.go:5-20` one struct per failure, `NewErrXxx` constructor, `Error()`, `ExitCode()`, `ErrorCode()` (snake_case code).
- F16 `internal/apperrors/project_errors.go:39-55` wrapping error keeps the cause and implements `Unwrap()` (`:53`).
- F17 `internal/apperrors/exit_codes.go:16-27` `ExitCodeFor(err)` uses `errors.As` on `ExitCoder` and returns 1 for errors without a code; codes 0–4 at `:6-12` today, 5–10 added by S02 (06-contracts §3).
- F18 `internal/apperrors/error_interfaces.go:10` `ExitCoder`, `:16` `ErrorCoder`.

## Mapper / DTO
- F19 `internal/mappers/project_mapper.go:19-28` `ToNewProjectState(request, createdAt)` request → model; `:31-38` model → DTO; `:16` display time format constant.
- F20 `internal/dtos/project_status_dto.go:9-14` DTO with json tags, no model inside.
- F21 `internal/mappers` is imported by `internal/services` (`project_service.go:17`), so mappers must never import services (import cycle).

## Storage and tests
- F22 `internal/storage/file_store.go:15-21` FileStore; S02 adds `AppendFile`, `ListFiles`, `DeleteFile` (06-contracts §5 S02).
- F23 `internal/storage/memory_file_store.go:16` memory store for tests.
- F24 `internal/testutil/testutil.go:14` `FixedTime` 2026-11-28 09:00 UTC, `:17` `FixedClock`, `:22` `DiscardLogger`, `:31` `FailingFileStore`.
- F25 `internal/services/project_service_test.go:16` test builds the service with a helper `newTestProjectService(fileStore)`.

## Contracts relied on (06-contracts.md §5, no code yet)
- F26 S03 `PhaseService` methods; `GateRecord{Gate, Decision approved|rejected, DecidedBy user|verifier, DecidedAt, Note}`; `ProjectState.Phases map[ProjectPhase]PhaseRecord`, `PhaseRecord.Status pending|running|passed|blocked|stale`; gate intake → `intent_signed`.
- F27 S04 `IntentContract` fields incl. `Assumptions []Assumption`, `RegulatedDomain`, `RecipeID`, `Signature *IntentSignature{SignedBy, SignedAt, ContentHash}`; `IntentRepository{SaveIntent, FindIntent, IntentExists}`; `IntentService.ValidateIntent() ([]models.ValidationProblem, error)`, `ValidationProblem{Path, Message}`.
- F28 S07 `CoreAdapter.Run(ctx, AgentRunRequest, EventSink) (AgentRunResult, error)`; `AgentRunRequest{RunID, ProfileName, SystemPrompt, Prompt, Model, AllowedTools, WriteAllowlist, MaxTurns, TokenBudget, OutputSchemaJSON, ResumeSessionID, WorkingDirectory}`; `AgentRunResult{SessionID, FinalText, StructuredOutputJSON, Usage, StopReason completed|max_turns|budget|aborted|error}`; `Event{At, RunID, Type, Data json.RawMessage}` with types `question`, `answer`; `EventSink.Emit(Event) error`.
- F29 S08 `AgentProfile{Name, Model, SystemPromptFile, Mode, AllowedTools, WriteAllowlist, ReadDenylist, MaxTurns, TokenBudget, ExternalWrites}`; `ProfileRepository.FindProfile(name)`; profile name `interviewer`.
- F30 S14 `Recipe{ID, Version, …, Slots []RecipeSlot}`; `RecipeSlot{ID, Question, Options, Default, Leverage, Required, IntentField}`; `RecipeRepository.FindRecipe(id)`; `RecipeService.MatchRecipe(goal) (*models.RecipeSummary, error)`, `PinRecipe(id, version) error` (writes forge.lock).
- F31 S19 `Question{ID, Slot, Text, Kind single_choice|multi_choice|free_text|confirm, Options, Default, Recommended, Why}`; `Answer{QuestionID, Values, UsedDefault}`; `Prompter.Ask(question) (Answer, error)` in package services; `cli.NewTerminalPrompter(in, out)`; `adapters.NewAnswerFilePrompter(path)`.
- F32 S24 `PolicyVerdict{Decision allow|refuse|allow_with_conditions, Category, Reasons, Alternatives, ForcedAutonomy, RegulatedDomain}`; `UsePolicyService.ClassifyRequest(ctx, goal)`.
- F33 S25 `SlotState{Slot RecipeSlot, Filled, Value, Confidence high|low, Assumed}`; `SlotEngine{OpenSlots(intent, recipe), AmbiguityScore(states) int, NextQuestions(states, budgetLeft) []Question, ApplyAnswer(intent, slot, answer) error, UntestableCriteria(intent) []string}`.
- F34 06-contracts §5 "Later services": `IntakeService` `RunIntake(ctx, request, prompter) (*models.IntentContract, error)`; `SignIntent() error`.
- F35 06-contracts §8: run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`; criteria ids `SC1…`.
