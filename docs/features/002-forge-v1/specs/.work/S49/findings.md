# S49 findings (code facts, path:line, plus contracts of earlier-wave specs)

## Code today
- `internal/cli/init_command.go:16` command constructor shape; read → Validate → service → map → print `:24-41`; flag `:45`.
- `internal/cli/execute.go:48` errors printed once as `Error: %v`; exit from `apperrors.ExitCodeFor` (`internal/apperrors/exit_codes.go:16`).
- `internal/apperrors/validation_errors.go:6-21` `ErrInvalidInput{Field, Reason}` exit 2, `NewErrInvalidInput(field, reason)` `:12`.
- `internal/apperrors/project_errors.go:6-20` typed error shape (struct, NewErr…, Error, ExitCode, ErrorCode); `:40-55` wrapping error with `Unwrap`, exit 1.
- `internal/apperrors/error_interfaces.go:10,16` ExitCoder / ErrorCoder.
- `internal/services/project_service.go:39-49` constructor with injected deps; `:59-62` log + typed error.
- `internal/services/project_service_guards.go` guard file shape.
- `internal/repositories/project_repository.go` load/save over FileStore, nothing else.
- `internal/storage/file_store.go:15-21` FileStore; S02 adds AppendFile, ListFiles (files only, non-recursive), DeleteFile.
- `internal/storage/memory_file_store.go:16` NewMemoryFileStore; `internal/testutil/testutil.go:14` FixedTime 2026-11-28 09:00 UTC, `:22` DiscardLogger, `:31` FailingFileStore.
- `internal/models/project_state.go` plain structs with json tags.

## Earlier-wave contracts relied on (spec §4 lines)
- S03 spec :92 PhaseSimulate, :113 GateSimulationAccepted, :118-120 GateDecisionApproved/Rejected, GateDeciderUser; :204 RecordGate needs phase running else ErrPhaseNotRunning (5); :29 StartPhase guard ErrPhaseOutOfOrder (5); CompletePhase needs approval.
- S19 spec :73-87 Question kinds, ConfirmAnswerYes/No; :169-176 CheckQuestion (id not blank, free_text has no options); R15 control chars replaced on output; R20 missing answer with no default → ErrAnswerMissing (2); :137 ErrPromptInputClosed (10).
- S37 spec R27: command picks prompter: `--answers` → adapters.NewAnswerFilePrompter, else cli.NewTerminalPrompter(InOrStdin, OutOrStdout).
- S21 spec :154-159 SimulationResult{RunID, Window, Ledger, Failures}; :38-39 FindLatestReport → fs.ErrNotExist when none.
- S35 spec :254-276 transcript line {schema_version, seq, at, type, data}; fire_started{fire, fire_run_id}; fault_injected{fire}; process_killed{fire}. :278-304 summary.json {run_id, status completed|aborted, time_zone, seed, fires, ledger{duplicate_keys}, failures[{fire, fire_run_id, scheduled_at, reason, message}]}. :66 run dir `.forge/sim/<run-id>/`.
- S27 spec :110-127 LedgerEntry {schema_version, at, run_id (fire run id), node_id, connector, operation, effects, payload, idempotency_key}.
- S13 spec :119-125 SecretScanner, NewSecretScanner, RedactText.
- S40 spec :77-121 EvalCase; source enum closed (R07 rejects unknown source); :462 acceptance labels → eval set not in S40.
- ListFiles cannot list directories (S02 R04), so the latest simulation run cannot be found by listing `sim/`.
