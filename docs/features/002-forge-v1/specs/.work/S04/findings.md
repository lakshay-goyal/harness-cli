# S04 findings (code at d8d6c6d, read 2026-11-28)

- internal/repositories/project_repository.go:15 file-name const; :18-24 interface (Save/Find/Exists/StorageLocation); :31 constructor on FileStore; :36-42 marshal + WriteFile; :46-57 ReadFile + unmarshal, raw errors returned (no typed errors, no logging).
- internal/apperrors/project_errors.go:5-37 non-wrapping errors (Error/ExitCode/ErrorCode); :39-73 wrapping errors with Unwrap (ErrSavingProject, ErrLoadingProject → exit 1).
- internal/apperrors/validation_errors.go:6-21 ErrInvalidInput{Field, Reason} exit 2, code invalid_input.
- internal/services/project_service.go:24-29 interface; :31-35 struct (repository, logger, clock); :39-49 constructor; :69-80 guard → find → log + typed error.
- internal/services/project_service_guards.go:19-28 guardProjectExists: exists check, load error → ErrLoadingProject, missing → ErrProjectNotFound(StorageLocation()).
- internal/cli/init_command.go:16-47 command shape: request → Validate → one service call → mapper → Fprintf to OutOrStdout.
- internal/cli/status_command.go:13-33 read-only command printing aligned labels.
- internal/cli/execute.go:48 printErrorAndGetExitCode prints `Error: <err>` once, exit from ExitCode().
- internal/dtos/project_status_dto.go:9-14 DTO with json tags; internal/mappers/project_mapper.go:31 ToProjectStatusDTO.
- internal/models/project_state.go:8-10 schema-version const pattern; :27-34 struct with json tags.
- internal/validators/string_validators.go:16 simple-name pattern; :19 RequireNotBlank; :27 RequireMaxLength.
- internal/testutil/testutil.go:14 FixedTime; :17 FixedClock; :22 DiscardLogger; :31-43 FailingFileStore (ReadFile fails, FileExists=false → cannot test read failure after exists=true; S04 adds its own fake in intent_fakes.go).
- internal/storage/local_file_store.go:39 atomic write; memory_file_store.go:16 memory store.
- No internal/assets/ package yet (S02 adds the doc file, 06-context / SPEC-NOTES S02). go.mod:5 Cobra only; yaml.v3 arrives with S02 (D01).
- 06-contracts §5 S02: runCommandForTest(t, command, stdin, args...) commandTestResult{Stdout, Stderr, ExitCode}.
- S05 (same wave) uses the same canonical-JSON hash recipe (64 lowercase hex, no prefix) and its own SpecValidationProblem.
- S25 §4.4 writes Goal, OwnerTimezone, Trigger.Type/Every/Cron, Autonomy (models.AutonomyLevel), CanaryRuns, Constraints, Assumptions; says "S04's ValidateIntent checks schedule text".
- S24 §4 defines models.RegulatedDomainFinance etc. in models/policy.go and owns the regulated-domain autonomy guard (exit 8): S04 must not declare those names.
