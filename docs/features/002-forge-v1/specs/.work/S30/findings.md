# S30 findings (code at d8d6c6d, read 2026-11-28 by the S30 writer)

Nothing from waves 0–3 exists in code yet. Their names come only from 06-contracts.md (cited as §5 Sxx).

## Shapes to copy
- F01 `internal/services/project_service.go:24-29` interface with one doc comment per method.
- F02 `internal/services/project_service.go:31-35` unexported struct; `:39-49` constructor `NewProjectService(repository, logger, currentTime func() time.Time)`.
- F03 `internal/services/project_service.go:52-66` guard → map → save → on failure `logger.Error` **and** return typed error (`:60-61`), then `logger.Info` (`:64`).
- F04 `internal/services/project_service_guards.go:6-16` a guard is a method on the service returning a typed error; a storage failure inside a guard is wrapped (`:9-10`).
- F05 `internal/repositories/project_repository.go:15` file name as a named constant; `:18-24` interface; `:36-42` `json.MarshalIndent(state, "", "  ")` then `fileStore.WriteFile`; `:46-57` read + `json.Unmarshal`; `:60-62` exists via `FileExists`.
- F06 `internal/repositories/project_repository.go:1-4` repositories do no decisions, logging or validation.
- F07 `internal/models/project_state.go:8-10` schema version constant with a "bump it and add a migration" comment; `:27-34` struct with json tags.
- F08 `internal/apperrors/project_errors.go:5-20` one struct + `NewErrXxx` + `Error()` + `ExitCode()` + `ErrorCode()`; wrapping errors add `Unwrap()` (`:53`, `:71`).
- F09 `internal/apperrors/error_interfaces.go:10-18` `ExitCoder`, `ErrorCoder`.
- F10 `internal/apperrors/exit_codes.go:16-27` `ExitCodeFor` uses `errors.As` on `ExitCoder`, so the outermost typed error decides the exit code.
- F11 `internal/apperrors/exit_codes.go:6-12` only 0–4 today; S02 adds 5–10 (06-contracts §3).

## Storage
- F12 `internal/storage/file_store.go:15-21` FileStore today: ReadFile, WriteFile, FileExists, RootDirectory. S02 adds AppendFile, ListFiles, DeleteFile (06-contracts §5 S02).
- F13 `internal/storage/file_store.go:13-14` a missing file read returns an error matching `fs.ErrNotExist`.
- F14 `internal/storage/memory_file_store.go:10-13` map + mutex; `:26-35` returns copies; safe for concurrent use from RunBounded workers.
- F15 `internal/storage/local_file_store.go:39` WriteFile is atomic (temp file + rename), so a crash never leaves a half-written file.

## Tests
- F16 `internal/services/project_service_test.go:16-19` test helper builds the real service on a real repository over any FileStore.
- F17 `internal/services/project_service_test.go:21-35` arrange / act / assert with `testutil.FixedClock()` and `testutil.FixedTime`.
- F18 `internal/testutil/testutil.go:14` FixedTime 2026-11-28 09:00 UTC; `:22` DiscardLogger; `:31-43` FailingFileStore (S02 extends it).
- F19 `.claude/rules/testing.md` fakes live in the test file or `internal/testutil/<domain>_fakes.go`; S30 owns no testutil file, so its fakes live in its test files.

## Rules that constrain the design
- F20 `.claude/rules/simple-code.md` no goroutines, channels or `sync` (except MemoryFileStore) unless a spec/ADR says why; ADR 0005 (S01) allows goroutines only inside `services.RunBounded` (05-architecture §6). So facet workers must not share mutable state: each worker writes only its own slot and its own file.
- F21 `.claude/rules/go-layers.md` services depend on repository interfaces through constructors; logging only in services.
- F22 `.claude/rules/errors-and-validation.md` no `fmt.Errorf` for domain failures; service logs and returns.
- F23 05-architecture §7: models carry yaml and json tags; JSON writes atomic; every stored format has `schema_version`.
- F24 05-architecture §3.1: the services package is shared by every wave-4 spec (S29 intake_*, S31 quote_verifier_*, S32, S33, S34). Package-level identifiers must not collide; methods on `*researchFacetService` cannot collide.

## Contracts used (06-contracts.md)
- F25 §5 S02 `RunBounded(ctx, tasks []func(context.Context) error, workerLimit int) []error`, errors[i] for tasks[i].
- F26 §5 S03 `PhaseService.CurrentState() (*models.ProjectState, error)`, `AddBuildCost(costUSD float64) error`; `ProjectState.Gates []GateRecord`; `GateRecord{Gate GateName; Decision "approved|rejected"; ...}`; gate `intent_signed`.
- F27 §5 S04 `IntentContract{... Signature *IntentSignature}`; `IntentSignature.ContentHash` sha256 of canonical intent.
- F28 §5 S06 `Claim{ID, Facet, Claim, Level, Sources, Corroboration, Confidence, Status, AppliesTo, CheckedAt, Stale}`; `ClaimSource{URL, Quote, Retrieved, Published, Primary}`; `ResearchRepository.AppendClaims/FindClaims/ReplaceClaims`.
- F29 §5 S07 `AgentRunRequest{RunID, ProfileName, SystemPrompt, Prompt, Model, AllowedTools, WriteAllowlist, MaxTurns, TokenBudget, OutputSchemaJSON, ResumeSessionID, WorkingDirectory}`; `AgentRunResult{SessionID, FinalText, StructuredOutputJSON, Usage, StopReason}`; `EventSink.Emit`.
- F30 §5 S08 `AgentProfile{Name, Model, SystemPromptFile, Mode, AllowedTools, WriteAllowlist, ReadDenylist, MaxTurns, TokenBudget, ExternalWrites}`; `ProfileRepository.FindProfile(name)`.
- F31 §8 claim ids `C1…`; run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`.
- F32 §2 `research/facets.json` owner S30, reader S30 only.
