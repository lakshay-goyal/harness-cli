# S03 · Phase state machine: what was built

Spec: `specs/S03-phase-state-machine.md` · tests: `specs/S03-phase-state-machine.tests.md` · built by `feature-execute` on 2026-12-09.

S03 turns the single `phase` string of `state.json` into an explicit state machine: eight phases (now including
`monitor`), a status and attempt count per phase, a list of gate decisions, a build cost, and an append-only
audit log. Old (version 1) state files keep loading through an in-memory upgrade. `forge status` shows the new
state and gains `--json`. `PhaseService` is built but not yet wired into `app.go`: S11 (wire-wave-1) does that.

## Commands
| command | what changed |
|---|---|
| `forge status` | Same four lines word for word, then `Build cost: $<2 decimals>`, a blank line, a phase table (tabwriter, padding 2) and a `Blocked:` / `Running:` line per blocked or running phase. Stored text is cleaned of control characters (`?`) |
| `forge status --json` | Prints only `dtos.ProjectStatusDTO` as indented JSON plus `\n`; errors still go to stderr only |
| `forge init` | Writes a schema version 2 state: phase intake, eight `pending` records, `gates: []`, cost 0. Output unchanged |

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/project_state.go` | `CurrentProjectStateSchemaVersion = 2`, `PhaseMonitor`, `PhaseStatus*`, `Gate*` names, decision/decider constants, `PhaseGate`, `PipelinePhases()`, `PhaseRecord`, `GateRecord`; `ProjectState` gains `Phases`, `Gates`, `BuildCostUSD` |
| model | `internal/models/audit_entry.go` (new) | `AuditEntry`, `CurrentAuditEntrySchemaVersion = 1`, kinds `gate_decision`, `phases_marked_stale`, `phase_blocked` |
| errors | `internal/apperrors/phase_errors.go` (new) | `ErrPhaseOutOfOrder`, `ErrGateNotApproved`, `ErrPhaseNotRunning` (exit 5); `ErrUnsupportedProjectStateVersion`, `ErrProjectStateCorrupt`, `ErrAuditCorrupt`, `ErrSavingAudit`, `ErrLoadingAudit` (exit 1); `ErrAuditEntryInvalid` (exit 1, the cause inside `ErrAuditCorrupt` when a JSON line is not a version 1 entry with a kind) |
| repository | `internal/repositories/project_state_migrations.go` (new) | `UpgradeProjectState` (decode with `UseNumber`, strict version check, chain of one-step upgrades), `upgradeProjectStateFromV1ToV2` with literal v1/v2 phase lists (D07) |
| repository | `internal/repositories/project_repository.go` | `FindProjectState` = `ReadFile` → `UpgradeProjectState` → `json.Unmarshal`; a wrong field type is `ErrProjectStateCorrupt` |
| repository | `internal/repositories/audit_repository.go` (new) | `AuditRepository` (`AppendAuditEntry`, `FindAuditEntries`); a JSON line that is not a valid entry gives `ErrAuditCorrupt` wrapping `apperrors.ErrAuditEntryInvalid` |
| dto | `internal/dtos/project_status_dto.go` | `ProjectStatusDTO` (old four fields + `UpdatedAt`, `BuildCostUSD`, `Phases`, `Gates`), `PhaseStatusDTO`, `GateDecisionDTO` |
| mapper | `internal/mappers/project_mapper.go` | `ToNewProjectState` builds v2; `ToProjectStatusDTO` fills 8 rows in pipeline order with the latest decision per gate |
| service | `internal/services/phase_service.go` (new) | `PhaseService` + `NewPhaseService`; one feature function per method; the record helpers (`phaseRecordOf`, `setPhaseRecord`, `phaseIndexOf`, `gateOfPhase`, `phaseOfGate`, `latestGateRecord`, `markLaterPhasesStale`) live below them (D39: no `phase_service_records.go`) |
| service | `internal/services/phase_service_guards.go` (new) | `guardProjectExists`, `guardKnownPhase`, `guardPreviousPhasePassed`, `guardPhaseRunning`, `guardGateApprovedForCurrentRun`, `guardValidGateRecord`, `guardValidBuildCost` |
| cli | `internal/cli/status_command.go` | `--json`, `printStatusJSON`, `printStatusText`, `printPhaseTable`, `printBlockedAndRunningLines`, `statusPrintableText` |

## Rules
- Order: a phase starts only when the phase before it is `passed` (intake is exempt; `stale` is not passed). This also applies to a resume.
- Starting a `running` phase is a resume: attempts +1, `started_at` kept, `resumed_at` = now, a warning is logged.
  Any other start: attempts +1, new `started_at`, `finished_at` / `resumed_at` / `blocked_reason` cleared.
- Every successful start marks later `passed` / `running` / `blocked` phases `stale` and, when any changed, appends one
  `phases_marked_stale` entry (`design, build marked stale because research started again`, by `forge`).
- `RecordGate` needs an exact gate name, `approved`/`rejected`, `user`/`verifier`, and the gate's phase `running`. The service stamps `decided_at`.
- `CompletePhase` needs the phase `running` and the newest record of its gate to be an approval not before the run's
  `started_at` (instants compared; the last appended record wins a tie). Monitor has no gate.
- `BlockPhase` needs a non-blank reason (unicode spaces count as blank); the reason is stored trimmed.
- `AddBuildCost` accepts finite amounts ≥ 0 (and `-0`), and refuses a total that would overflow to infinity.
- Write-ahead (D13): the audit entry is appended before `state.json` is saved; if the append fails, the state is not touched.
- Every save stamps `updated_at`; every time comes from the injected clock.
- The repository classifies bytes (`ErrProjectStateCorrupt`, `ErrUnsupportedProjectStateVersion`, `ErrAuditCorrupt`); the
  service logs and wraps everything in `ErrLoadingProject` / `ErrSavingProject` / `ErrLoadingAudit` / `ErrSavingAudit`.
- `PhaseService` is single-goroutine by contract (D23); no lock.

## Data on disk
- `.forge/state.json` is schema version 2 (spec §4.3). A version 1 file is upgraded in memory on every load and is
  never rewritten by a load; the next real save writes version 2. `schema_version` must be a whole-number literal ≥ 1
  (`2.0`, `1e0`, `"1"`, missing, 0 or negative are corrupt); above 2 is refused with "install a newer forge".
- `.forge/audit.jsonl` (new): one compact JSON object per line (spec §4.4), `schema_version: 1`. Reading skips blank
  lines, accepts `\r\n` and a missing final newline, has no line-length limit, and reports the first bad line by number.

## How to try it
```bash
make build
export FORGE_DIR=$(mktemp -d)/.forge
./bin/forge init demo --goal "post to X"
./bin/forge status            # four lines, build cost, 8-row table
./bin/forge status --json     # the DTO only
printf '{"schema_version": 1, "name": "old", "goal": "g", "phase": "design", "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}' > $FORGE_DIR/state.json
./bin/forge status            # intake and research passed, the rest pending; file bytes unchanged
printf '{"schema_version": 99}' > $FORGE_DIR/state.json
./bin/forge status            # exit 1: ... schema_version 99, but this forge reads versions up to 2; install a newer forge
```
The phase transitions have no command yet; later specs (S29, S30, S37 …) call `PhaseService`.

## Tests
76 of 77 manifest rows green (T01–T46, T48–T77). T47 is an e2e row handed to S11 (wire-wave-1) by spec §7/§8.
Coverage: services 96.6 %, repositories 92.3 %, cli 89.2 %, mappers 100 %; total 85.2 %.
Review round 1 added: audit-append failure for `BlockPhase` and a stale-marking `StartPhase` (R21), §4.5 message and
error-code checks, a failing project check, a running phase without `started_at`, and trailing data after the JSON object.
Outside the Owns cell: `internal/cli/cli_test.go` (S02's T33) now compares the four old status lines as a prefix
instead of the whole output, because R25 adds lines below them (D16). The four lines are still compared word for
word and `status_command_test.go` checks the rest, so the test is not weakened.
