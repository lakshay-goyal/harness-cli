# S03 brief · phase-state-machine

## Task row (08-workflow.md)
| S03 | phase-state-machine | REQ-C01, REQ-NF01, REQ-F03 | S02 | 1 | deep | `int/models/{project_state,audit_entry}.go`, `int/repositories/{project_repository,project_state_migrations,audit_repository}*.go`, `int/services/{phase_service*,project_service}.go`, `int/services/project_service_test.go`, `int/apperrors/phase_errors.go`, `int/mappers/project_mapper*.go`, `int/dtos/project_status_dto.go`, `int/cli/status_command{,_test}.go` |
Plus `docs/features/002-forge-v1/built/S03-phase-state-machine.md`.

Note: `internal/services/project_service_guards.go` and `internal/apperrors/project_errors.go` are NOT owned. Reuse, never edit.

## REQ cards (02-requirements.md)
- REQ-C01 · §6 phase orchestrator · Explicit phase state machine with a gate on every transition · `ProjectState` v2, PhaseService, gates, stale marking, audit log.
- REQ-NF01 · §15, §6 · Resumability: every phase resumes after a crash from `.forge/state.json` · Phase state machine v2 with per-phase status; `forge resume` (S69); durable facet progress (S30) · Crash-mid-phase tests (state reloaded, phase resumed).
- REQ-F03 · §9.3 · Gap analysis … a rejected must blocks unless overridden, and the override is logged · S03 part: the audit log (`audit.jsonl`, `AppendAudit`) · Guard tests: override writes audit entry (S37 writes the override entry through S03's AppendAudit).

## Answers / decisions that apply
- decisions.md D04 (parallel safety, wiring one wave later), D05 (commands take service interfaces), D06 (no goroutines here).
- 05-architecture.md §3 (Owns only; never edit app.go/root_command.go/cli_test.go/testutil.go/exit_codes.go), §7 (every stored format has schema_version; JSONL appended with AppendFile; everything else atomic WriteFile; migration skill), §9 (phase run shape: StartPhase → … → RecordGate → CompletePhase | BlockPhase).

## Contracts owned / depended on (06-contracts.md)
- §1 `forge status [--json]` · S03 changes output: phase table, gates, build cost. "Re-running a phase command whose phase already passed marks every later phase stale (S03's StartPhase)."
- §2 `state.json` JSON schema_version 2 (S03 writes, everyone reads); `audit.jsonl` JSONL AuditEntry (S03; readers S37, S38, S63).
- §3 exit codes: 1 internal, 2 invalid input, 3 not found, 5 gate not passed (`ErrGateNotApproved`, `ErrPhaseOutOfOrder`).
- §5 S03: ProjectPhase (8 incl. monitor), PhaseStatus (pending running passed blocked stale), GateName (7), ProjectState, PhaseRecord, GateRecord, AuditEntry, PhaseService (7 methods). Gate per phase table.
- §5 S02 (depend): FileStore.AppendFile/ListFiles/DeleteFile; runCommandForTest(t, command, stdin, args...) commandTestResult{Stdout, Stderr, ExitCode}; command constructors take service interfaces (status → `newStatusCommand(projectService services.ProjectService)`).

## Existing code facts (06-context.md)
- models/project_state.go:10 schema v1; :16-24 phases (no monitor); :27-34 struct.
- repositories/project_repository.go:15 file name, :36 save, :46 find.
- services/project_service.go:24 interface, :39 constructor with clock, :52 InitProject.
- mappers/project_mapper.go:19 ToNewProjectState, :31 ToProjectStatusDTO; dtos/project_status_dto.go:9.
- cli/status_command.go:26-29 prints Project/Goal/Phase/Created.
