# S03 · Phase state machine

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 1 · **Depends on:** S02
- **Requirements covered:** REQ-C01, REQ-NF01, REQ-F03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge tracks a single `phase` string today (`internal/models/project_state.go:27-34`, schema version 1 at `:10`).
It has no per-phase status, no record of gate decisions, no build cost and no `monitor` phase (`:16-24`).
The PRD needs an explicit state machine: intake → research → design → build → verify → simulate → deploy →
monitor. Each transition has a gate, and the state lives in `.forge/state.json`, so `forge resume` can pick up
after a crash (PRD §6 "Phase orchestrator", §15 "Resumability"). Re-running a phase must mark later phases
stale (PRD §13 command surface, `06-contracts.md` §1). Gap overrides must land in an audit log (PRD §9.3).

Every later phase service calls this one in the same way (`05-architecture.md` §9: `StartPhase` → … →
`RecordGate` → `CompletePhase` or `BlockPhase`), so its rules must be exact. Existing `state.json` files
(version 1) must keep loading, which needs a versioned up-migration (`.claude/skills/migration/SKILL.md`).
`forge status` must show the new state (`internal/cli/status_command.go:26-29` prints four lines today).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL save `.forge/state.json` as JSON with `schema_version: 2` and the fields `name`, `goal`, `phase`, `phases` (one record per phase), `gates` (list), `build_cost_usd`, `created_at` and `updated_at`, exactly as in §4.3. |
| R02 | WHEN `forge init` creates a project THE SYSTEM SHALL write a version 2 state with `phase: intake`, all eight phases `pending` with 0 attempts, an empty gate list and a build cost of 0. |
| R03 | WHEN a `state.json` with `schema_version: 1` is loaded THE SYSTEM SHALL upgrade it in memory to version 2. Every phase before the v1 `phase` becomes `passed`. The v1 `phase` and every later phase become `pending`. `gates` becomes empty and `build_cost_usd` becomes 0. Name, goal and both times are kept. |
| R04 | WHEN a state file is loaded or upgraded THE SYSTEM SHALL NOT write it back. A version 2 file passes through the upgrade unchanged, byte for byte. |
| R05 | IF `state.json` has a `schema_version` greater than 2 THEN THE SYSTEM SHALL fail with `ErrUnsupportedProjectStateVersion` (exit 1), naming the found and the supported version, and leave the file unchanged. |
| R06 | IF `state.json` is not a JSON object, or its `schema_version` is missing, not a whole number or below 1, or a version 1 file has a `phase` that version 1 did not know, THEN THE SYSTEM SHALL fail with `ErrProjectStateCorrupt` (exit 1) and say why. |
| R07 | WHEN `StartPhase(phase)` is called and the phase is `intake` or the phase before it is `passed` THE SYSTEM SHALL set the phase to `running`, add 1 to `attempts`, set `phase` of the project to it, and save. A phase that was `pending`, `passed`, `blocked` or `stale` gets a new `started_at` and loses `finished_at`, `resumed_at` and `blocked_reason`. |
| R08 | IF `StartPhase(phase)` is called for a phase other than `intake` and the phase before it is not `passed` THEN THE SYSTEM SHALL return `ErrPhaseOutOfOrder` (exit 5), naming both phases and the status of the earlier one, and save nothing. |
| R09 | WHEN `StartPhase(phase)` succeeds THE SYSTEM SHALL mark every later phase whose status is `passed`, `running` or `blocked` as `stale`. When at least one phase changed, it SHALL first append one `phases_marked_stale` audit entry that names them. |
| R10 | WHILE a phase is `running` WHEN `StartPhase` is called for that same phase (resume after a crash) THE SYSTEM SHALL keep its `started_at`, add 1 to `attempts`, set `resumed_at` to now and log a warning. An approval recorded earlier in that run still counts. |
| R11 | WHEN `RecordGate(gate)` is called with a known gate name, a decision of `approved` or `rejected`, `decided_by` of `user` or `verifier`, and the gate's phase is `running`, THE SYSTEM SHALL stamp `decided_at` with the service clock. It SHALL then append a `gate_decision` audit entry and only after that add the record to `gates` and save. |
| R12 | IF `RecordGate` gets an unknown gate, an unknown decision or an unknown `decided_by` THEN THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) naming the field (`gate`, `decision` or `decided_by`), and save nothing. |
| R13 | IF `RecordGate` is called while the gate's phase is not `running` THEN THE SYSTEM SHALL return `ErrPhaseNotRunning` (exit 5) and save nothing. |
| R14 | WHEN `CompletePhase(phase)` is called for a `running` phase THE SYSTEM SHALL check its gate. If the phase has no gate (`monitor`), or the latest record of its gate has decision `approved` and a `decided_at` that is not before the phase's `started_at`, the phase becomes `passed` with `finished_at` set to now, and the state is saved. |
| R15 | IF `CompletePhase(phase)` finds no approval for the current run THEN THE SYSTEM SHALL return `ErrGateNotApproved` (exit 5), naming the gate, the phase and the latest decision. The latest decision is `none` when there is no record, `rejected` when the newest record is a rejection, or `approved before this run started`. It SHALL save nothing. |
| R16 | IF `CompletePhase` or `BlockPhase` is called for a phase that is not `running` THEN THE SYSTEM SHALL return `ErrPhaseNotRunning` (exit 5), naming the phase and its status, and save nothing. |
| R17 | WHEN `BlockPhase(phase, reason)` is called for a `running` phase with a non-blank reason THE SYSTEM SHALL append a `phase_blocked` audit entry, then set the phase to `blocked` with the trimmed reason and `finished_at` set to now, and save. |
| R18 | IF `BlockPhase` gets a blank reason THEN THE SYSTEM SHALL return `ErrInvalidInput` for field `reason` (exit 2). |
| R19 | WHEN `AddBuildCost(costUSD)` is called with a finite amount of 0 or more THE SYSTEM SHALL add it to `build_cost_usd` and save. IF the amount is negative, NaN or infinite THEN THE SYSTEM SHALL return `ErrInvalidInput` for field `cost_usd` (exit 2). |
| R20 | WHEN `AppendAudit(entry)` is called with a non-blank `kind` and `by` THE SYSTEM SHALL set `at` to now and `schema_version` to 1, then append the entry as one JSON line to `.forge/audit.jsonl`. IF `kind` or `by` is blank THEN it SHALL return `ErrInvalidInput` (exit 2). |
| R21 | IF appending to `audit.jsonl` fails THEN THE SYSTEM SHALL log the error and return `ErrSavingAudit` (exit 1) with the cause kept. A transition that needed that entry SHALL leave `state.json` unchanged. |
| R22 | WHEN `ListAudit()` is called THE SYSTEM SHALL return every audit entry in file order. A missing file gives an empty list. IF a line is not a valid entry THEN it SHALL return `ErrLoadingAudit` (exit 1) that wraps `ErrAuditCorrupt`, naming the line number. |
| R23 | IF any phase service method runs with no project THEN THE SYSTEM SHALL return `ErrProjectNotFound` (exit 3). IF the phase name is not one of the eight phases THEN it SHALL return `ErrInvalidInput` for field `phase` (exit 2). |
| R24 | IF saving `state.json` fails THEN THE SYSTEM SHALL log and return `ErrSavingProject` (exit 1). IF loading it fails THEN it SHALL log and return `ErrLoadingProject` (exit 1). Both keep the cause, including `ErrUnsupportedProjectStateVersion` and `ErrProjectStateCorrupt`. |
| R25 | WHEN the user runs `forge status` THE SYSTEM SHALL print the four existing lines (`Project: `, `Goal:    `, `Phase:   `, `Created: `) unchanged, then `Build cost: $<2 decimals>`, then a table of all eight phases in pipeline order with status, attempts, gate and latest decision, as in §4.6. |
| R26 | WHILE a phase is `blocked` or `running` WHEN `forge status` runs THE SYSTEM SHALL add a `Blocked:` line with the reason, or a `Running:` line with the start time, the attempt number and the resume hint from §4.6. |
| R27 | WHEN the user runs `forge status --json` THE SYSTEM SHALL print only the `ProjectStatusDTO` as indented JSON (§4.6) on stdout and exit 0. |
| R28 | WHEN `forge status` prints text that came from stored data (goal, reasons, notes) THE SYSTEM SHALL replace control characters with `?`, so stored text cannot send terminal escape sequences. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The v2 model is the one in `06-contracts.md` §5 S03, with these additions: `PhaseRecord.Attempts`, `PhaseRecord.ResumedAt`, `AuditEntry.SchemaVersion`, the method `PhaseService.ListAudit`, and the table `models.PipelinePhases()`. Nothing in the contract is renamed. | 06-contracts.md §5 ("Owners add methods, fields") |
| D02 | The up-migration lives in `internal/repositories/project_state_migrations.go`, not in `internal/migrations/` as the migration skill suggests. | 08-workflow.md S03 Owns cell |
| D03 | The version 1 fixture is a string constant in `project_state_migrations_test.go`, not a file in `tests/fixtures/`. | 08-workflow.md S03 Owns (only `.go` files); migration skill step 5 adapted |
| D04 | The upgrade runs on every load and never writes the file. The new version reaches disk at the next save that a real change triggers. | `.claude/skills/migration/SKILL.md` "Never runs against real user data"; research #3 (`.work/S03/research.md`) |
| D05 | A missing, zero or fractional `schema_version` is corrupt, not "version 0". Every v1 writer set version 1. | `internal/mappers/project_mapper.go:21`; 05-architecture.md §8.1 (fail closed) |
| D06 | A newer version than the code knows fails with a typed error, exit 1. | `.claude/skills/migration/SKILL.md` step 3 |
| D07 | The migration step uses its own literal list of v1 phase names, not the `models` constants. A merged migration must never change, even if the constants do. | `.claude/skills/migration/SKILL.md` "never removed or edited once merged" |
| D08 | Order guard: a phase can start only when the phase before it is `passed`. `intake` is exempt. A `stale` earlier phase is not `passed`. | 06-contracts.md §5 S03 (`StartPhase` comment) |
| D09 | Every successful `StartPhase` marks later `passed`, `running` and `blocked` phases `stale`. `pending` and `stale` phases stay as they are. | 06-contracts.md §1 (re-run marks later phases stale); PRD §13 ("downstream artifacts are marked stale") |
| D10 | Starting a `running` phase is a resume. It keeps `started_at`, counts an attempt and sets `resumed_at`, so an approval recorded before a crash still counts. | research #2 (Temporal: a step in flight when the crash hit is retried; completed steps are not); REQ-NF01 |
| D11 | `CompletePhase` counts only an approval whose `decided_at` is not before the phase's current `started_at`. A re-run must pass its gate again. | 06-contracts.md §1 (re-run semantics) + §5 (`CompletePhase` "guard: the phase's gate approved"); PRD §6 ("Each transition has a gate") |
| D12 | A gate can be recorded only while its phase is `running`. | 05-architecture.md §9 steps 5–6 (the gate is decided inside the phase run) |
| D13 | The audit entry is appended **before** the state that applies the decision is saved. If the append fails, the state is not touched. | research #1 (write-ahead ordering); REQ-F03 ("the override is logged") |
| D14 | The service stamps every time itself (`started_at`, `decided_at`, audit `at`) with its injected clock. Caller values are ignored. | `internal/services/project_service.go:39-49` (injected clock); `.claude/rules/testing.md` (FixedClock) |
| D15 | The phase order and the gate per phase live in one function, `models.PipelinePhases()`, that returns a fresh slice. It is not a package variable that someone could change. | `.claude/rules/go-layers.md` (models: structs + constants); `.claude/rules/simple-code.md` (no global mutable state) |
| D16 | `forge status` keeps its four existing lines word for word and adds the new output below them. | `internal/cli/cli_test.go:42-46` (not owned; asserts `Project: demo`, `Phase:   intake`) |
| D17 | `NewProjectRepository`, `NewProjectService` and `newStatusCommand(projectService services.ProjectService)` keep their signatures. `forge status` keeps calling `ProjectService.GetProjectStatus`. | `internal/app/app.go:37-40`; decisions.md D05; 05-architecture.md §3.2 (app.go and root_command.go are not ours) |
| D18 | Order, gate and not-running errors use exit 5. Load, save, corrupt and unsupported-version errors use exit 1. | 06-contracts.md §3 rows 1 and 5 |
| D19 | The text table is printed with `text/tabwriter` (standard library). | ADR 0002 (Cobra + standard library only) |
| D20 | `monitor` has no gate. `CompletePhase(monitor)` needs no approval. | 06-contracts.md §5 S03 gate table ("monitor→(none)") |
| D21 | Stored text is cleaned of control characters only in the terminal text. JSON output escapes them by itself. | 05-architecture.md §8.2 (untrusted text is data); research note https://cwe.mitre.org/data/definitions/150.html (S04 research #4) |
| D22 | Audit kinds written by S03: `gate_decision`, `phases_marked_stale`, `phase_blocked`. Other specs add their own kinds (S37 adds gap overrides) through `AppendAudit`. | 06-contracts.md §2 (`audit.jsonl` readers S37, S38, S63); REQ-F03 |
| D23 | `PhaseService` is used by one goroutine at a time. Every method is a load → change → save of `state.json` (`AddBuildCost` included), so two calls at the same time could lose an update. No mutex is added: ADR 0005 allows `sync` in `internal/services` only inside `RunBounded`. A caller that fans out with `RunBounded` never calls `PhaseService` (or an `EventSink` that calls `AddBuildCost`) from a worker; it buffers per worker and forwards from the calling goroutine after `RunBounded` returns. | 05-architecture.md §6 (ADR 0005); S07 Q08 (lost-update risk); S30 D03, R17 (buffer-then-forward pattern) |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined.

### 4.1 Models: `internal/models/project_state.go` (changed) and `internal/models/audit_entry.go` (new)
```go
// CurrentProjectStateSchemaVersion is the version of the state.json file format.
const CurrentProjectStateSchemaVersion = 2

type ProjectPhase string
const (
    PhaseIntake   ProjectPhase = "intake"
    PhaseResearch ProjectPhase = "research"
    PhaseDesign   ProjectPhase = "design"
    PhaseBuild    ProjectPhase = "build"
    PhaseVerify   ProjectPhase = "verify"
    PhaseSimulate ProjectPhase = "simulate"
    PhaseDeploy   ProjectPhase = "deploy"
    PhaseMonitor  ProjectPhase = "monitor" // new in v2
)

type PhaseStatus string
const (
    PhaseStatusPending PhaseStatus = "pending"
    PhaseStatusRunning PhaseStatus = "running"
    PhaseStatusPassed  PhaseStatus = "passed"
    PhaseStatusBlocked PhaseStatus = "blocked"
    PhaseStatusStale   PhaseStatus = "stale"
)

type GateName string
const (
    GateIntentSigned       GateName = "intent_signed"
    GateGapsAcknowledged   GateName = "gaps_acknowledged"
    GateVariantPicked      GateName = "variant_picked"
    GateBuildCompiled      GateName = "build_compiled"
    GateVerifyThresholds   GateName = "verify_thresholds"
    GateSimulationAccepted GateName = "simulation_accepted"
    GateCanarySLO          GateName = "canary_slo"
)

const (
    GateDecisionApproved = "approved"
    GateDecisionRejected = "rejected"
    GateDeciderUser      = "user"
    GateDeciderVerifier  = "verifier"
)

// PhaseGate pairs a phase with the gate that must be approved before the phase can pass.
// Gate is "" for a phase without a gate (monitor).
type PhaseGate struct {
    Phase ProjectPhase
    Gate  GateName
}

// PipelinePhases lists every phase in pipeline order with its gate.
// It is a function, not a variable, so no caller can change the shared table.
func PipelinePhases() []PhaseGate {
    return []PhaseGate{
        {Phase: PhaseIntake, Gate: GateIntentSigned},
        {Phase: PhaseResearch, Gate: GateGapsAcknowledged},
        {Phase: PhaseDesign, Gate: GateVariantPicked},
        {Phase: PhaseBuild, Gate: GateBuildCompiled},
        {Phase: PhaseVerify, Gate: GateVerifyThresholds},
        {Phase: PhaseSimulate, Gate: GateSimulationAccepted},
        {Phase: PhaseDeploy, Gate: GateCanarySLO},
        {Phase: PhaseMonitor, Gate: ""},
    }
}

// ProjectState is what Forge saves in .forge/state.json.
type ProjectState struct {
    SchemaVersion int                          `json:"schema_version"`
    Name          string                       `json:"name"`
    Goal          string                       `json:"goal"`
    Phase         ProjectPhase                 `json:"phase"` // the phase started most recently (intake for a new project)
    Phases        map[ProjectPhase]PhaseRecord `json:"phases"`
    Gates         []GateRecord                 `json:"gates"` // every decision ever recorded, oldest first
    BuildCostUSD  float64                      `json:"build_cost_usd"`
    CreatedAt     time.Time                    `json:"created_at"`
    UpdatedAt     time.Time                    `json:"updated_at"`
}

// PhaseRecord is the status of one phase.
type PhaseRecord struct {
    Status        PhaseStatus `json:"status"`
    Attempts      int         `json:"attempts"`                 // how many times StartPhase ran for it
    StartedAt     *time.Time  `json:"started_at,omitempty"`     // start of the current run
    ResumedAt     *time.Time  `json:"resumed_at,omitempty"`     // last resume of a running phase
    FinishedAt    *time.Time  `json:"finished_at,omitempty"`    // when it passed or was blocked
    BlockedReason string      `json:"blocked_reason,omitempty"`
}

// GateRecord is one gate decision.
type GateRecord struct {
    Gate      GateName  `json:"gate"`
    Decision  string    `json:"decision"`   // approved | rejected
    DecidedBy string    `json:"decided_by"` // user | verifier
    DecidedAt time.Time `json:"decided_at"`
    Note      string    `json:"note,omitempty"`
}
```
```go
// internal/models/audit_entry.go
const CurrentAuditEntrySchemaVersion = 1

const (
    AuditKindGateDecision      = "gate_decision"
    AuditKindPhasesMarkedStale = "phases_marked_stale"
    AuditKindPhaseBlocked      = "phase_blocked"
)

// AuditEntry is one line of .forge/audit.jsonl: a decision someone or something made.
type AuditEntry struct {
    SchemaVersion int       `json:"schema_version"`
    At            time.Time `json:"at"`
    Kind          string    `json:"kind"`    // gate_decision | phases_marked_stale | phase_blocked | kinds added by later specs
    Subject       string    `json:"subject"` // the gate or phase it is about
    Detail        string    `json:"detail"`
    By            string    `json:"by"`      // user | verifier | forge
}
```

### 4.2 Transitions (what each service method does)
| method | allowed from | result | audit entry (appended before the save) |
|---|---|---|---|
| `StartPhase(p)` | `pending`, `passed`, `blocked`, `stale` (the phase before `p` must be `passed`, except for intake) | `running`, attempts +1, new `started_at`, clears `finished_at`/`resumed_at`/`blocked_reason`, `state.Phase = p`; later `passed`/`running`/`blocked` → `stale` | `phases_marked_stale` when at least one later phase changed: subject `p`, detail `design, build marked stale because research started again`, by `forge` |
| `StartPhase(p)` | `running` (resume) | stays `running`, attempts +1, `started_at` kept, `resumed_at = now`; the stale rule above applies too | same rule as above |
| `RecordGate(g)` | gate's phase `running` | record added to `gates` with `decided_at = now` | `gate_decision`: subject `g.Gate`, detail `approved by user: <note>` (no `: <note>` when the note is blank), by `g.DecidedBy` |
| `CompletePhase(p)` | `running` + approval for this run (none needed for monitor) | `passed`, `finished_at = now` | none |
| `BlockPhase(p, r)` | `running` | `blocked`, `blocked_reason = trim(r)`, `finished_at = now` | `phase_blocked`: subject `p`, detail = trimmed reason, by `forge` |
| `AddBuildCost(c)` | any project | `build_cost_usd += c` | none |

Every saving method sets `updated_at = now`. A phase missing from `state.Phases` counts as `pending` with 0 attempts. Any other status string found in the file counts as "not passed". Before writing, the service creates the map if it is nil.

### 4.3 `state.json` version 2 (example after intake passed and research was started twice)
```json
{
  "schema_version": 2,
  "name": "demo",
  "goal": "post to X",
  "phase": "research",
  "phases": {
    "build": { "status": "pending", "attempts": 0 },
    "deploy": { "status": "pending", "attempts": 0 },
    "design": { "status": "pending", "attempts": 0 },
    "intake": { "status": "passed", "attempts": 1, "started_at": "2026-11-28T09:00:00Z", "finished_at": "2026-11-28T09:05:00Z" },
    "monitor": { "status": "pending", "attempts": 0 },
    "research": { "status": "running", "attempts": 2, "started_at": "2026-11-28T09:06:00Z", "resumed_at": "2026-11-28T09:40:00Z" },
    "simulate": { "status": "pending", "attempts": 0 },
    "verify": { "status": "pending", "attempts": 0 }
  },
  "gates": [
    { "gate": "intent_signed", "decision": "approved", "decided_by": "user", "decided_at": "2026-11-28T09:04:00Z" }
  ],
  "build_cost_usd": 0.42,
  "created_at": "2026-11-28T09:00:00Z",
  "updated_at": "2026-11-28T09:40:00Z"
}
```
Version 1 (input of the migration), as `forge init` wrote it before this spec:
```json
{ "schema_version": 1, "name": "demo", "goal": "post to X", "phase": "intake",
  "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z" }
```

### 4.4 `audit.jsonl` (one JSON object per line, `\n` after each)
```
{"schema_version":1,"at":"2026-11-28T09:04:00Z","kind":"gate_decision","subject":"intent_signed","detail":"approved by user","by":"user"}
{"schema_version":1,"at":"2026-11-28T10:00:00Z","kind":"phases_marked_stale","subject":"research","detail":"design, build marked stale because research started again","by":"forge"}
```

### 4.5 Repositories, migration, service, errors
```go
// internal/repositories/project_state_migrations.go
// UpgradeProjectState turns the bytes of any supported state.json into current-version JSON.
// A current-version file is returned unchanged. It never writes anything.
func UpgradeProjectState(data []byte) ([]byte, error)
// private: upgradeProjectStateOneStep(document map[string]any, fromVersion int) error
//          upgradeProjectStateFromV1ToV2(document map[string]any) error

// internal/repositories/project_repository.go: interface and constructor unchanged.
// FindProjectState now runs ReadFile → UpgradeProjectState → json.Unmarshal.

// internal/repositories/audit_repository.go
const auditLogFileName = "audit.jsonl"
type AuditRepository interface {
    AppendAuditEntry(entry models.AuditEntry) error  // json.Marshal + "\n" through FileStore.AppendFile
    FindAuditEntries() ([]models.AuditEntry, error)  // file order; missing file → empty slice; blank lines skipped
}
func NewAuditRepository(fileStore storage.FileStore) AuditRepository

// internal/services/phase_service.go
// PhaseService moves the project through its phases. It is used by one goroutine at a time (D23):
// each method loads, changes and saves state.json, so callers never call it from RunBounded workers.
type PhaseService interface {
    CurrentState() (*models.ProjectState, error)
    StartPhase(phase models.ProjectPhase) error
    RecordGate(gate models.GateRecord) error
    CompletePhase(phase models.ProjectPhase) error
    BlockPhase(phase models.ProjectPhase, reason string) error
    AddBuildCost(costUSD float64) error
    AppendAudit(entry models.AuditEntry) error
    ListAudit() ([]models.AuditEntry, error)
}
func NewPhaseService(
    projectRepository repositories.ProjectRepository,
    auditRepository repositories.AuditRepository,
    logger *slog.Logger,
    currentTime func() time.Time,
) PhaseService
```
Typed errors, all in `internal/apperrors/phase_errors.go`. Each has `Error()`, `ExitCode()` and `ErrorCode()`. Wrapping errors also have `Unwrap()`. Fields are plain strings and ints, so `apperrors` does not import `models`.

| error | constructor | exit | error code | message |
|---|---|---|---|---|
| `ErrPhaseOutOfOrder{Phase, RequiredPhase, RequiredPhaseStatus string}` | `NewErrPhaseOutOfOrder(phase, requiredPhase, requiredPhaseStatus string)` | 5 `ExitCodeGateNotPassed` | `phase_out_of_order` | `cannot start phase "build": phase "design" must pass first (it is stale)` |
| `ErrGateNotApproved{Gate, Phase, LatestDecision string}` | `NewErrGateNotApproved(gate, phase, latestDecision string)` | 5 | `gate_not_approved` | `cannot complete phase "intake": gate "intent_signed" is not approved (latest decision: rejected)` |
| `ErrPhaseNotRunning{Phase, Status string}` | `NewErrPhaseNotRunning(phase, status string)` | 5 | `phase_not_running` | `phase "verify" is not running (it is pending)` |
| `ErrUnsupportedProjectStateVersion{FoundVersion, SupportedVersion int}` | `NewErrUnsupportedProjectStateVersion(foundVersion, supportedVersion int)` | 1 | `project_state_version_unsupported` | `state.json has schema_version 3, but this forge reads versions up to 2; install a newer forge` |
| `ErrProjectStateCorrupt{Reason string}` | `NewErrProjectStateCorrupt(reason string)` | 1 | `project_state_corrupt` | `state.json is corrupt: schema_version is missing or not a whole number` |
| `ErrAuditCorrupt{LineNumber int; Err error}` | `NewErrAuditCorrupt(lineNumber int, err error)` | 1 | `audit_corrupt` | `audit.jsonl line 3 is not a valid audit entry: <cause>` |
| `ErrSavingAudit{Err error}` | `NewErrSavingAudit(err error)` | 1 | `audit_save_failed` | `could not append to the audit log: <cause>` |
| `ErrLoadingAudit{Err error}` | `NewErrLoadingAudit(err error)` | 1 | `audit_load_failed` | `could not read the audit log: <cause>` |

Reused without changes: `ErrProjectNotFound` (3), `ErrSavingProject` (1), `ErrLoadingProject` (1) from `internal/apperrors/project_errors.go`, and `ErrInvalidInput` (2) from `validation_errors.go`. The repository returns `ErrProjectStateCorrupt`, `ErrUnsupportedProjectStateVersion` and `ErrAuditCorrupt`. These are classifications of bytes, as the migration skill asks. Every other repository error is raw. The service wraps them in `ErrLoadingProject`, `ErrSavingProject`, `ErrLoadingAudit` or `ErrSavingAudit`, and logs with `logger.Error`.

`ErrGateNotApproved.LatestDecision` is one of `none`, `rejected` or `approved before this run started`.
`ErrInvalidInput` reasons: `phase` → `unknown phase "review"`; `gate` → `unknown gate "x"`; `decision` → `must be approved or rejected`; `decided_by` → `must be user or verifier`; `reason` / `kind` / `by` → `is required`; `cost_usd` → `must be a finite amount of 0 or more`.

### 4.6 `forge status` output
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge status` | none | `--json` (bool, default false) | text below, or the DTO as JSON | 0; 3 no project; 1 load failure / corrupt / newer version |

DTO (`internal/dtos/project_status_dto.go`, replaces the old struct and keeps its four fields):
```go
type ProjectStatusDTO struct {
    Name         string            `json:"name"`
    Goal         string            `json:"goal"`
    Phase        string            `json:"phase"`
    CreatedAt    string            `json:"created_at"` // "2006-01-02 15:04 MST", as today
    UpdatedAt    string            `json:"updated_at"`
    BuildCostUSD float64           `json:"build_cost_usd"`
    Phases       []PhaseStatusDTO  `json:"phases"` // always 8, pipeline order
    Gates        []GateDecisionDTO `json:"gates"`  // every record, oldest first; [] when none
}
type PhaseStatusDTO struct {
    Phase          string `json:"phase"`
    Status         string `json:"status"`
    Attempts       int    `json:"attempts"`
    Gate           string `json:"gate"`            // "" for monitor
    LatestDecision string `json:"latest_decision"` // "approved by user" | "rejected by verifier" | "none"; "" for monitor
    StartedAt      string `json:"started_at"`      // display format, "" when unset
    ResumedAt      string `json:"resumed_at"`
    FinishedAt     string `json:"finished_at"`
    BlockedReason  string `json:"blocked_reason"`
}
type GateDecisionDTO struct {
    Gate      string `json:"gate"`
    Decision  string `json:"decision"`
    DecidedBy string `json:"decided_by"`
    DecidedAt string `json:"decided_at"`
    Note      string `json:"note"`
}
```
`mappers.ToProjectStatusDTO(state *models.ProjectState) dtos.ProjectStatusDTO` keeps its name and signature.
`LatestDecision` is the newest record of that gate at any time. The table is informational. Only `CompletePhase` decides whether an approval counts.

Text output for a new project (tabwriter: min width 0, tab width 0, padding 2, pad char space, flags 0):
```
Project: demo
Goal:    post to X
Phase:   intake
Created: 2026-11-28 09:00 UTC
Build cost: $0.00

PHASE     STATUS   ATTEMPTS  GATE                 LATEST DECISION
intake    pending  0         intent_signed        none
research  pending  0         gaps_acknowledged    none
design    pending  0         variant_picked       none
build     pending  0         build_compiled       none
verify    pending  0         verify_thresholds    none
simulate  pending  0         simulation_accepted  none
deploy    pending  0         canary_slo           none
monitor   pending  0         -                    -
```
Then, one line per `blocked` phase and per `running` phase, in pipeline order:
```
Blocked: verify - fix budget spent on node draft
Running: research since 2026-11-28 09:06 UTC (attempt 2). If no forge command is still running, it stopped early; run the phase command again to resume.
```
Goal, blocked reasons and notes pass through `statusPrintableText` (in `status_command.go`) before printing. It replaces every rune below 0x20, 0x7f and 0x80–0x9f with `?`. `--json` prints `json.MarshalIndent(dto, "", "  ")` plus `\n`, and nothing else.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/models/project_state.go` | changed | model | v2 struct, `PhaseMonitor`, statuses, gates, decision constants, `PhaseGate`, `PipelinePhases()`, `PhaseRecord`, `GateRecord` | itself |
| 2 | `internal/models/audit_entry.go` | new | model | `AuditEntry`, kinds, schema version | `internal/models/project_state.go` |
| 3 | `internal/apperrors/phase_errors.go` | new | errors | the 8 errors of §4.5 | `internal/apperrors/project_errors.go` |
| 4 | `internal/repositories/project_state_migrations.go` | new | repository | `UpgradeProjectState` + v1→v2 step (literal v1 phase list) | migration skill step 2 |
| 5 | `internal/repositories/project_state_migrations_test.go` | new | test | v1 fixture constant + upgrade tests | `internal/repositories/project_repository_test.go` |
| 6 | `internal/repositories/project_repository.go` | changed | repository | `FindProjectState` calls `UpgradeProjectState` before `json.Unmarshal` | itself |
| 7 | `internal/repositories/project_repository_test.go` | changed | test | round-trip at v2; v1 load; newer version | itself |
| 8 | `internal/repositories/audit_repository.go` | new | repository | append + find on `audit.jsonl` | `internal/repositories/project_repository.go` |
| 9 | `internal/repositories/audit_repository_test.go` | new | test | append/find/corrupt line | `internal/repositories/project_repository_test.go` |
| 10 | `internal/mappers/project_mapper.go` | changed | mapper | `ToNewProjectState` builds v2 (8 pending records, `[]GateRecord{}`); `ToProjectStatusDTO` fills the new DTO | itself |
| 11 | `internal/mappers/project_mapper_test.go` | changed | test | new-state shape, DTO rows and decisions | itself |
| 12 | `internal/dtos/project_status_dto.go` | changed | dto | the three DTOs of §4.6 | itself |
| 13 | `internal/services/phase_service.go` | new | service | interface, constructor, the 8 methods (each ≤ 40 lines; load → guards → audit → mutate → save) | `internal/services/project_service.go` |
| 14 | `internal/services/phase_service_guards.go` | new | service | `guardProjectExists` (on `*phaseService`), `guardKnownPhase`, `guardPreviousPhasePassed`, `guardPhaseRunning`, `guardGateApprovedForCurrentRun`, `guardValidGateRecord`, `guardValidBuildCost` | `internal/services/project_service_guards.go` |
| 15 | `internal/services/phase_service_records.go` | new | service | small helpers: `phaseRecordOf`, `setPhaseRecord`, `phaseIndexOf`, `gateOfPhase`, `phaseOfGate`, `latestGateRecord`, `markLaterPhasesStale` (returns the changed phases) | — |
| 16 | `internal/services/phase_service_test.go` | new | test | service rows of §7, fakes `writeFailingFileStore` and `appendFailingFileStore` (embed `*storage.MemoryFileStore`) | `internal/services/project_service_test.go` |
| 17 | `internal/services/project_service_test.go` | changed | test | v2 init, v1 status upgrade, newer-version error | itself |
| 18 | `internal/cli/status_command.go` | changed | cli | `--json`; text printer with tabwriter; `statusPrintableText` | itself |
| 19 | `internal/cli/status_command_test.go` | new | test | command rows of §7 via `runCommandForTest` | `internal/cli/cli_test.go` |
| 20 | `docs/features/002-forge-v1/built/S03-phase-state-machine.md` | new | docs | what was built: model v2, migration, PhaseService, audit, status output | — |

`internal/services/project_service.go` does not need a change: it already builds new state through the mapper (`:57`) and wraps load errors (`:74-78`). It stays in the Owns cell in case the builder must touch a comment.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `state.json` is version 1 (written by the old `forge init`) | `forge status` shows the v2 view (intake `pending`, all others `pending`); file bytes unchanged; exit 0 |
| E02 | v1 file with `phase: design` | intake and research `passed` (no timestamps, no gate records), design and later `pending` |
| E03 | `schema_version: 99` | `Error: could not load the project: state.json has schema_version 99, but this forge reads versions up to 2; install a newer forge`, exit 1, file unchanged |
| E04 | file truncated by hand (`{"schema_version": 2, "na`) | `ErrLoadingProject` wrapping `ErrProjectStateCorrupt` (`not valid JSON: …`), exit 1 |
| E05 | `schema_version` missing, `0`, `"1"`, `1.5`, or the file is a JSON array | `ErrProjectStateCorrupt`, exit 1 |
| E06 | v1 file with `phase: monitor` or `phase: foo` | `ErrProjectStateCorrupt` (`version 1 phase "monitor" is unknown`), exit 1 |
| E07 | v2 file without `phases` (hand edit) | every phase shows `pending`; `StartPhase(intake)` creates the map and works (no panic) |
| E08 | v2 file with status `done` for intake | `StartPhase(research)` → `ErrPhaseOutOfOrder` (`it is done`); status table shows `done` |
| E09 | the process dies while research is `running` | next `forge status` shows `running`, attempts 1, and the `Running:` hint; `StartPhase(research)` resumes (attempts 2, same `started_at`) |
| E10 | crash after the audit line was appended but before `state.json` was saved | the audit has the entry, the state does not; retrying appends a second entry; `state.json` is never half-written (atomic `WriteFile`) |
| E11 | the audit append fails (disk full) during `RecordGate` | `ErrSavingAudit`, exit 1, `gates` unchanged on disk |
| E12 | `state.json` save fails after the audit append | `ErrSavingProject`, exit 1, cause `disk full` kept |
| E13 | `CompletePhase` twice | second call: `ErrPhaseNotRunning` (`it is passed`), exit 5, nothing changes |
| E14 | gate approved, then rejected | latest is rejected → `ErrGateNotApproved` (`latest decision: rejected`) |
| E15 | intake approved in run 1, intake re-run | the old approval does not count → `ErrGateNotApproved` (`approved before this run started`) until a new approval |
| E16 | re-run research while design `passed`, build `running`, verify `pending` | design and build → `stale`, verify stays `pending`; one audit entry names `design, build` |
| E17 | `StartPhase(intake)` when nothing later has started | no stale audit entry is written |
| E18 | `AddBuildCost(-0.1)`, `NaN`, `+Inf` | `invalid cost_usd: must be a finite amount of 0 or more`, exit 2, cost unchanged |
| E19 | `BlockPhase(verify, "   ")` | `invalid reason: is required`, exit 2 |
| E20 | block reason or gate note with a newline or `\x1b[2J` | stored as is; `audit.jsonl` stays one line per entry (JSON escapes it); text status prints `?` for each control character |
| E21 | `audit.jsonl` has a blank line, or its last line has no `\n` | blank lines are skipped; the last line still parses |
| E22 | `audit.jsonl` line 2 is `not json` | `ListAudit` → `could not read the audit log: audit.jsonl line 2 is not a valid audit entry: …`, exit 1 |
| E23 | any method before `forge init` | `ErrProjectNotFound`, exit 3 |
| E24 | `StartPhase("review")`, `RecordGate{Gate: "x"}` | `invalid phase: unknown phase "review"` / `invalid gate: unknown gate "x"`, exit 2 |
| E25 | `forge status --json` | stdout parses as JSON, has 8 phases, stderr empty, exit 0 |
| E26 | times in a non-UTC clock | stored with their offset by `encoding/json`; displayed with `2006-01-02 15:04 MST` (tests use `testutil.FixedTime`, UTC) |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R03 | unit | TestUpgradeProjectStateFromVersionOneMarksEarlierPhasesPassed | internal/repositories/project_state_migrations_test.go | table: v1 `intake`, `design`, `deploy` → right passed/pending split, `gates` `[]`, cost 0, version 2, name/goal/times kept (E01, E02) |
| T02 | R04 | unit | TestUpgradeProjectStateLeavesVersionTwoUnchanged | internal/repositories/project_state_migrations_test.go | returned bytes equal the input |
| T03 | R05 | unit | TestUpgradeProjectStateRejectsANewerVersion | internal/repositories/project_state_migrations_test.go | `ErrUnsupportedProjectStateVersion{3, 2}` via `errors.As` (E03) |
| T04 | R06 | unit | TestUpgradeProjectStateRejectsCorruptFiles | internal/repositories/project_state_migrations_test.go | table: not JSON, array, missing, 0, `"1"`, 1.5, v1 `monitor`, v1 `foo`, v1 without phase → `ErrProjectStateCorrupt` (E04–E06) |
| T05 | R01 | unit | TestProjectRepositorySavesAndFindsTheSameState | internal/repositories/project_repository_test.go | v2 round-trip incl. phases, pointer times, gates, cost |
| T06 | R03, R04 | unit | TestProjectRepositoryUpgradesAVersionOneFileOnLoad | internal/repositories/project_repository_test.go | v1 bytes in memory store → v2 model; stored bytes unchanged after find |
| T07 | R05 | unit | TestProjectRepositoryFindReturnsUnsupportedVersionError | internal/repositories/project_repository_test.go | typed error from `FindProjectState` |
| T08 | R20 | unit | TestAuditRepositoryAppendsOneLinePerEntry | internal/repositories/audit_repository_test.go | two entries → two `\n`-ended lines in order; a detail with `\n` stays on one line (E20) |
| T09 | R22 | unit | TestAuditRepositoryFindReturnsEmptyListWithoutFile | internal/repositories/audit_repository_test.go | no file → empty, nil error |
| T10 | R22 | unit | TestAuditRepositoryFindSkipsBlankLinesAndReportsCorruptLine | internal/repositories/audit_repository_test.go | table: blank line + missing final `\n` parse (E21); `not json` on line 2 → `ErrAuditCorrupt{LineNumber: 2}` (E22) |
| T11 | R02 | unit | TestToNewProjectStateStartsInTheIntakePhase | internal/mappers/project_mapper_test.go | v2, 8 pending records with 0 attempts, empty non-nil gates, cost 0 |
| T12 | R25 | unit | TestToProjectStatusDTOListsEveryPhaseInPipelineOrder | internal/mappers/project_mapper_test.go | 8 rows in order, monitor gate "", latest decision text, missing record → pending (E07), unknown status kept (E08) |
| T13 | R25 | unit | TestToProjectStatusDTOFormatsTheDate | internal/mappers/project_mapper_test.go | `2026-11-28 09:30 UTC` kept; started/finished formatted; unset → "" |
| T14 | R07 | unit | TestStartPhaseIntakeOnANewProjectSetsItRunning | internal/services/phase_service_test.go | running, attempts 1, started_at = FixedTime, `state.Phase` intake, saved |
| T15 | R08 | unit | TestStartPhaseBeforePreviousPhasePassedReturnsPhaseOutOfOrder | internal/services/phase_service_test.go | table: intake pending/running/blocked/stale/`done` → exit 5, stored bytes unchanged (E08) |
| T16 | R07, R09 | unit | TestStartPhaseAgainMarksLaterPhasesStaleAndAuditsIt | internal/services/phase_service_test.go | E16: design + build stale, verify pending, one `phases_marked_stale` entry, research attempts 2, new started_at, finished_at cleared |
| T17 | R09 | unit | TestStartPhaseWithNothingLaterStartedWritesNoAuditEntry | internal/services/phase_service_test.go | E17: `ListAudit` empty |
| T18 | R10 | unit | TestStartPhaseOnARunningPhaseResumesAndKeepsTheApproval | internal/services/phase_service_test.go | E09: new service on the same store (simulated crash), attempts 2, started_at kept, resumed_at set, approval from before the crash lets `CompletePhase` pass |
| T19 | R10, R26 | unit | TestCurrentStateReportsAPhaseLeftRunningAfterACrash | internal/services/phase_service_test.go | a fresh service instance reads `running` with attempts and started_at |
| T20 | R11 | unit | TestRecordGateWhilePhaseRunningSavesTheDecisionAndAuditsIt | internal/services/phase_service_test.go | gate appended with decided_at = FixedTime (caller time ignored), `gate_decision` entry with detail `approved by user: looks good` |
| T21 | R12 | unit | TestRecordGateRejectsInvalidInput | internal/services/phase_service_test.go | table: gate `x`, decision `maybe`, decided_by `bot` → `ErrInvalidInput` with the right `Field` |
| T22 | R13 | unit | TestRecordGateWhenItsPhaseIsNotRunningReturnsPhaseNotRunning | internal/services/phase_service_test.go | `intent_signed` while intake pending → exit 5, no audit entry |
| T23 | R14 | unit | TestCompletePhaseWithApprovedGateMarksItPassed | internal/services/phase_service_test.go | passed, finished_at = now |
| T24 | R15 | unit | TestCompletePhaseWithoutApprovalForThisRunReturnsGateNotApproved | internal/services/phase_service_test.go | table: no record (`none`), rejected, approved-then-rejected (E14), approved in an earlier run (E15, clock function that advances) → exit 5, nothing saved |
| T25 | R14 | unit | TestCompletePhaseMonitorNeedsNoGate | internal/services/phase_service_test.go | monitor passes with no gate record |
| T26 | R16 | unit | TestCompleteOrBlockPhaseWhenNotRunningReturnsPhaseNotRunning | internal/services/phase_service_test.go | table: complete pending, complete passed (E13), block pending → exit 5 |
| T27 | R17 | unit | TestBlockPhaseRecordsTheReasonAndAuditsIt | internal/services/phase_service_test.go | blocked, trimmed reason, finished_at, `phase_blocked` entry |
| T28 | R18 | unit | TestBlockPhaseWithBlankReasonReturnsInvalidInput | internal/services/phase_service_test.go | E19, field `reason` |
| T29 | R07 | unit | TestStartPhaseAfterBlockClearsTheReason | internal/services/phase_service_test.go | blocked → running, reason "", attempts 2 |
| T30 | R19 | unit | TestAddBuildCostAddsUp | internal/services/phase_service_test.go | 0.25 + 0.5 = 0.75 saved |
| T31 | R19 | unit | TestAddBuildCostRejectsInvalidAmounts | internal/services/phase_service_test.go | table: -0.1, NaN, +Inf → field `cost_usd`, cost unchanged (E18) |
| T32 | R20 | unit | TestAppendAuditStampsTimeAndSchemaVersion | internal/services/phase_service_test.go | at = FixedTime, schema_version 1, caller `At` ignored |
| T33 | R20 | unit | TestAppendAuditRejectsBlankKindOrBy | internal/services/phase_service_test.go | table: kind "", by "  " → `ErrInvalidInput` |
| T34 | R21 | unit | TestRecordGateWhenAuditAppendFailsLeavesStateUnchanged | internal/services/phase_service_test.go | `appendFailingFileStore` → `ErrSavingAudit`, `errors.Is(err, testutil.ErrDiskFull)`, stored state bytes unchanged (E11) |
| T35 | R24 | unit | TestPhaseServiceReturnsSavingErrorWhenStateWriteFails | internal/services/phase_service_test.go | `writeFailingFileStore` after init → `ErrSavingProject`, cause kept (E12) |
| T36 | R24 | unit | TestPhaseServiceWrapsCorruptStateInLoadingError | internal/services/phase_service_test.go | corrupt bytes → `ErrLoadingProject` + `errors.As` `ErrProjectStateCorrupt`, exit 1 |
| T37 | R22 | unit | TestListAuditReturnsEntriesInOrderOrLoadingError | internal/services/phase_service_test.go | table: two entries in order; corrupt line → `ErrLoadingAudit` exit 1 |
| T38 | R23 | unit | TestPhaseServiceWithoutProjectReturnsProjectNotFound | internal/services/phase_service_test.go | table over all 8 methods → exit 3 (E23) |
| T39 | R23 | unit | TestPhaseServiceRejectsUnknownPhase | internal/services/phase_service_test.go | table: Start/Complete/Block with `review` → field `phase` (E24) |
| T40 | R02 | unit | TestInitProjectCreatesAVersionTwoStateWithEveryPhasePending | internal/services/project_service_test.go | stored JSON has `schema_version: 2` and 8 phases |
| T41 | R03, R04 | unit | TestGetProjectStatusUpgradesAVersionOneFileWithoutRewritingIt | internal/services/project_service_test.go | v1 bytes → v2 state; bytes unchanged |
| T42 | R05, R24 | unit | TestGetProjectStatusWithNewerSchemaReturnsLoadingError | internal/services/project_service_test.go | `ErrLoadingProject` wrapping `ErrUnsupportedProjectStateVersion`; `ExitCodeFor` = 1 |
| T43 | R25 | command | TestStatusPrintsPhaseTableGatesAndBuildCost | internal/cli/status_command_test.go | four old lines verbatim, `Build cost: $0.75`, header row, 8 rows (fields via `strings.Fields`), `approved by user` on intake |
| T44 | R26, R28 | command | TestStatusShowsBlockedReasonAndResumeHint | internal/cli/status_command_test.go | `Blocked: verify - …`, `Running: research since … (attempt 2)`, a `\x1b` in the reason prints as `?` (E20) |
| T45 | R27 | command | TestStatusJSONPrintsOnlyTheStatusDTO | internal/cli/status_command_test.go | stdout unmarshals into `dtos.ProjectStatusDTO`, 8 phases, `gates` is `[]`, stderr empty, exit 0 (E25) |
| T46 | R23, R24 | command | TestStatusExitCodesForMissingAndUnreadableState | internal/cli/status_command_test.go | table: no project → 3; `schema_version: 99` → 1 with the §6 E03 message |
| T47 | R03, R25, R27 | e2e (handed to wire-wave-1) | TestStatusShowsPhaseTableAndUpgradesOldStateFile | tests/e2e/wave_01_e2e_test.go (S11) | real binary: `init` then `status --json` has 8 phases; a hand-written v1 `state.json` in `FORGE_DIR` → `status` exit 0 with the table and the file bytes unchanged; `schema_version: 99` → exit 1 |

## 8. Out of scope
- Wiring (S11, wire-wave-1): build `repositories.NewAuditRepository(fileStore)` and
  `services.NewPhaseService(projectRepository, auditRepository, appLogger, time.Now)` in `internal/app/app.go`,
  and expose `PhaseService services.PhaseService` on `App` for later commands. `forge status` needs no new
  wiring: `newStatusCommand(projectService)` keeps its signature. S11 also adds row T47.
- Phase commands that call `StartPhase` and the others (S29 intake, S30 research, S37, S38, S46, S54, S44, S51, S55), and `forge resume` / `forge new` (S69).
- A lock against two forge processes changing `state.json` at the same time (Q01).
- Redacting secrets from audit details (S13 adds the redacting log handler; callers must not put secrets in `detail`).
- Rewriting old `state.json` files on disk, and down-migrations (the migration skill says none are needed).
- Gap override rules (S37). S37 writes its override entries through `AppendAudit`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Two forge commands changing `state.json` at once: lock or not? | No lock in v1. Each write is atomic and the last writer wins. S69 may add a lock file. |
| Q02 | When v1 is migrated, should the v1 current phase be `running` and earlier phases get gate records? | The current phase becomes `pending`. Earlier phases become `passed` with no timestamps and no gate records (nothing is invented). |
| Q03 | Should `--json` times use RFC 3339 instead of the display format? | Keep the display format `2006-01-02 15:04 MST` (`internal/mappers/project_mapper.go:16`) for both text and JSON. |
| Q04 | Should phase start and completion also go into `audit.jsonl`? | No. Audit holds decisions (gates, stale marking, blocks). Phase changes go to `events.jsonl` (S07 `phase_changed`). |
| Q05 | Should "waiting for a gate" be its own status? | No. The contract's five statuses stay. A phase waiting for its gate is `running`, and the `Running:` hint covers both cases. |
| Q06 | `AddBuildCost` under parallel runs could lose an update (S07 Q08). Lock in the service? | No lock (D23). The one-goroutine rule is the contract; S30 already forwards events after the fan-out, and any later fan-out that calls the core (for example S54 running S40 evals across nodes) must do the same. Cross-process writes stay Q01. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/models/... ./internal/repositories/... ./internal/mappers/... ./internal/services/... ./internal/cli/...
make verify
```

## 11. Research notes
- Audit entry before the state save (write-ahead ordering); state only through atomic `WriteFile` → D13. See `.work/S03/research.md` #1.
- A running phase resumes with its start time kept; a passed phase is never re-run silently → D10. See #2.
- Upgrade on read through a chain of one-step migrations, no write-back, fail closed on a missing version → D04, D05. See #3.
