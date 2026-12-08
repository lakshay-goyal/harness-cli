# S03 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §3, §4.5, §9 | S07 Q08 records that `AddBuildCost` (a load → add → save of `state.json`) can lose an update when runs finish in parallel, and says "S03/S11 must make the read-modify-write safe". S03 said nothing about concurrent use. A mutex in `internal/services` is not allowed by ADR 0005 (only `RunBounded`). | Added D23: `PhaseService` is used by one goroutine at a time; fan-out callers never call it (or an `EventSink` that calls `AddBuildCost`) from a `RunBounded` worker, they buffer and forward from the calling goroutine (S30 D03/R17 pattern). Doc comment on the `PhaseService` interface says the same. Added Q06 (no lock; cross-process stays Q01). |
| F02 | minor | REFINEMENTS / S38 | Checked the S38 assumption: `StartPhase` is allowed from `pending`, `passed`, `blocked`, `stale` (R07, §4.2 row 1) and from `running` as a resume (R10, §4.2 row 2), with stale marking on every success (R09). S38 R02/R17 work as written. | None needed. |
| F03 | minor | §7 | R21 (audit append failure leaves `state.json` unchanged) is tested only for `RecordGate` (T34). `BlockPhase` (`phase_blocked`) and `StartPhase` (`phases_marked_stale`) use the same write-ahead path with no failing-append test. | Left; the builder may widen T34 to a table over the three audited transitions. |
| F04 | minor (cross-spec) | §9 Q04 | Q04 says phase changes go to `events.jsonl` as S07's `phase_changed`, but S03 has no `EventSink` and no spec found that emits `phase_changed` (only S07 defines the constant). | cross-spec: S69 (pipeline orchestrator) or the phase commands should own emitting `phase_changed`; otherwise drop the event type from S07. Not edited here. |
| F05 | minor (cross-spec) | D23 | Any later fan-out that calls the core and an `EventSink` from workers must follow D23. S30 does (D03). S40 D13 defers cross-node parallelism to S54. | cross-spec: S54 must forward eval events from the calling goroutine if it fans out S40 evals with `RunBounded`. S07 Q08 can be closed by pointing at S03 D23. |

Checked and consistent: models match 06-contracts §5 S03 plus the declared additions (D01: `Attempts`, `ResumedAt`, `AuditEntry.SchemaVersion`, `ListAudit`, `PipelinePhases()`); gate per phase matches 06-contracts; exit codes 1/2/3/5 match 06-contracts §3; typed errors only in `apperrors/phase_errors.go`; §5 files are all in the S03 Owns cell; S11 wiring (`NewPhaseService(projectRepository, auditRepository, appLogger, time.Now)`) matches S11 D03; S07 `BuildCostRecorder{AddBuildCost(float64) error}` is satisfied; terminal text is sanitised (05 §8.2); migration never writes (fail closed on newer/corrupt).

check_spec: ok

VERDICT: pass
