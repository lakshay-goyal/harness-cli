# S44 · L3 simulation service (`forge simulate`, ledger assertions, fault plans)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 5 · **Depends on:** S04, S10, S21, S34, S35
- **Requirements covered:** REQ-F07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
S35 gives the generated project a simulation harness (`node src/main.ts --simulate …`) that runs the workflow on a
virtual clock and writes `ledger.jsonl`, `transcript.jsonl` and `summary.json` under `.forge/sim/<run-id>/`
(S35 §4.3–§4.6). Nothing in Forge starts that harness, writes its fault plan, or judges what it wrote. The PRD's
phase 5 (§8, "Simulate & accept", 00-prd.md:409-443) promises "a week runs on a virtual clock in seconds", a ledger
that shows "15 posts · 0 dup · 0 weekend", and a readable forecast: "On Tue 13:00 it would post: …". PRD §10.3
(:628-632) asks for fault injection and three checks afterwards (no duplicates, no lost items, every failure
notified) plus ledger assertions such as "≤ 3 posts per weekday". PRD §12 (:742) makes "a 7-day simulation yields
exactly 15 posts on weekdays and 0 on weekends" the key check of the X-posting example. Today the repo has only the
`project` domain (06-context.md: `internal/services/project_service.go:24`), so this is all new.

This spec adds the Go side of L3: `SimulationService` (run the harness through S34's `NodeRunner`, read its outputs,
evaluate ledger assertions, return an S21 `LayerResult`), a seeded fault-plan builder, a repository for the
simulation files, and the `forge simulate` command. S54 (verify ladder) calls `Simulate` for its L3 layer; the
command calls `SimulatePhase`, which also moves the `simulate` phase (S03).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `SimulateRequest.Validate()` runs THE SYSTEM SHALL accept a window `<n>h` or `<n>d` (n a whole number without sign, spaces or leading zero) of at least 1 hour and at most 90 days, and a seed from 0 to 4294967295. |
| R02 | IF the window or the seed breaks R01 THEN THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) naming the field (`window` or `seed`) and the rule, and SHALL start nothing. |
| R03 | IF `SimulationSettings.ProjectDirectory` or `StateDirectory` is not absolute, or `StateDirectory` is not `<ProjectDirectory>/.forge` after `filepath.Clean`, or `RandomSource` is nil THEN THE SYSTEM SHALL return `ErrSimulationMisconfigured` (exit 2) naming the setting, and SHALL start nothing. |
| R04 | WHEN a simulation starts THE SYSTEM SHALL load the spec with `SpecService.GetSpec("")` and the intent with `IntentService.GetIntent()` and pass their typed errors through unchanged (for example `ErrSpecNotFound`, `ErrIntentNotFound`, exit 3). |
| R05 | IF the project root has no `src/main.ts` THEN THE SYSTEM SHALL return `ErrSimulationNotBuilt` (exit 5) naming the path and `forge build`, and SHALL not compile anything. |
| R06 | IF `NodeRunner.CheckVersion` fails THEN THE SYSTEM SHALL log at error level and return S34's `apperrors.ErrNodeVersionUnreadable` unchanged when that is the error (exit 9), else S34's `ErrNodeNotInstalled` (exit 9) that keeps the cause; IF the version is below 22.18.0 (S34's `guardNodeVersion`) THEN it SHALL return S34's `ErrNodeTooOld` (exit 9). |
| R07 | WHEN choosing the time zone THE SYSTEM SHALL use the spec's `trigger.tz`, else the intent's `owner_timezone`, else `UTC`, loaded with `cron.LoadZone`; IF loading fails THEN it SHALL return `ErrSimulationMisconfigured` (exit 2) naming `time_zone`. |
| R08 | WHEN a simulation starts THE SYSTEM SHALL make the run id `run-<UTC yyyymmddThhmmss>-<6 lowercase hex>` from the clock and three bytes of `RandomSource`, and the start time as the clock's time in UTC cut to the whole minute; IF reading the random source fails THEN it SHALL return `ErrPreparingSimulation` (exit 1). |
| R09 | WHEN the harness is run THE SYSTEM SHALL call `NodeRunner.Run` once with `Directory` = `ProjectDirectory`, `Timeout` = `HarnessTimeout` (default 10 minutes when ≤ 0) and exactly the arguments of §4.5, adding `--faults <absolute plan path>` only when faults are on. |
| R10 | THE SYSTEM SHALL always pass `--seed` (default 1), so the same seed, clock and inputs give the same fault plan and the same harness arguments. |
| R11 | WHEN `Faults` is true THE SYSTEM SHALL build the plan with `BuildFaultPlan(seed, plannedFires)` (§4.4), where `plannedFires` is `cron.CountFireTimes` of the spec trigger over (start, end] in the chosen zone (0 when the trigger has no schedule or it does not parse), and save it to `sim/fault-plans/<run-id>.json` before the harness starts. |
| R12 | WHEN `BuildFaultPlan` runs THE SYSTEM SHALL return the same plan for the same input: a `429` rule (probability 0.2, Retry-After 30 s), a `timeout` rule (probability 0.05, 20 s), and, only when `plannedFires > 0`, one `kill` rule at fire `1 + seed mod plannedFires`, call `1 + (seed div plannedFires) mod 2`; the JSON SHALL pass S35's plan rules P01–P11. |
| R13 | IF `NodeRunner.Run` returns an error and the caller's context is cancelled THEN THE SYSTEM SHALL return `ErrSimulationCancelled` (exit 10); IF it returns an error otherwise THEN the layer status SHALL be `error_infra` with a note naming the error. |
| R14 | WHEN the harness exits 1 THE SYSTEM SHALL set the layer status `error_infra` with the note `simulation aborted: <last stderr line>`; WHEN it exits 2 THE SYSTEM SHALL set `unknown` with `the harness refused the input: <last stderr line>`; WHEN it exits with any other non-zero code THE SYSTEM SHALL set `error_infra` naming the code. No assertion runs in these cases. |
| R15 | WHEN the harness exits 0 THE SYSTEM SHALL read `summary.json`, `ledger.jsonl` and `transcript.jsonl` of the run; IF `summary.json` is missing, any file is not valid JSON (per line for JSONL), or any `schema_version` is not 1 THEN the layer status SHALL be `error_infra` with a note naming the file (and line), and no assertion runs. A missing `ledger.jsonl` or `transcript.jsonl` is read as empty. |
| R16 | IF `summary.status` is `aborted` THEN the layer status SHALL be `error_infra` with the note `simulation aborted: <summary.error>`. |
| R17 | WHEN the outputs are read THE SYSTEM SHALL evaluate `no_duplicate_effects`: it fails when any idempotency key occurs on more than one ledger entry (a replay-safe repeat included), when `summary.ledger.duplicate_keys` is not empty, or when any entry has a blank key or `summary.ledger.entries_without_key > 0`. |
| R18 | WHEN the outputs are read THE SYSTEM SHALL evaluate `no_lost_items`: it fails when `fires.planned ≠ fires.succeeded + fires.failed`, or when some fire 1…planned has no `fire_finished` transcript event with status `succeeded` or `failed`. |
| R19 | WHEN the outputs are read THE SYSTEM SHALL evaluate `failures_notified`: it passes with `0/0` when there are no failures; it passes when every failure has a ledger entry whose `run_id` is the failure's `fire_run_id` and whose `connector` is the notify connector; it fails naming the first failure without one; and it is `unknown` when there are failures but no notify connector (R20). |
| R20 | WHEN finding the notify connector THE SYSTEM SHALL take the text before the first `:` of the spec's `on_error.notify`, else of the intent's `failure_policy.notify`, trimmed; IF that text does not match `^[a-z][a-z0-9_-]*$` THEN there is no notify connector. |
| R21 | WHEN `ParseLedgerRules(text)` runs THE SYSTEM SHALL lower-case the text, replace `≤` and `no more than` by `at most`, collapse spaces, split it on ` and `, and recognise each clause with exactly one pattern of §4.3; IF any clause matches no pattern THEN it SHALL return `false`. |
| R22 | WHEN the intent has a success criterion with check `simulated-clock` THE SYSTEM SHALL turn it into one assertion (id = the criterion id) over the external-write entries of the nodes whose `covers` lists that id, or, when no node covers it, over every external-write entry not sent to the notify connector; IF its text is not recognised THEN the assertion and the criterion SHALL be `unknown` with the note `not a recognised ledger assertion`. |
| R23 | WHEN an intent constraint is recognised by R21 THE SYSTEM SHALL add the assertion `constraint_<n>` (n from 1, in file order) with the same scope as an uncovered criterion; an unrecognised constraint SHALL add no assertion and no note. |
| R24 | WHEN a node's `verify.assert` entry starts with `ledger:` THE SYSTEM SHALL add the assertion `node_<node id>_<n>` over that node's ledger entries (any effect class); IF the text after the prefix is not recognised THEN that assertion SHALL be `unknown`. |
| R25 | WHEN the assertions are evaluated THE SYSTEM SHALL return an S21 `LayerResult` whose `Status` is `CombineCheckStatuses` of every assertion status, whose `Simulation` holds the run id, the window, the metrics of §4.6 and one `CheckFailure` per failed assertion, and whose `Criteria` holds one `CriterionResult` per simulated-clock criterion. |
| R26 | WHEN entries are counted per day, per weekday, per week, on weekends or by time of day THE SYSTEM SHALL use each entry's `at` converted to the chosen zone; "exactly per day/weekday" SHALL check only local days that lie wholly inside (start, end]. |
| R27 | WHEN a run finishes with outputs THE SYSTEM SHALL build one timeline entry per ledger entry, in file order, with the local time `Mon 02 Jan 15:04`, node, connector, operation and a payload preview (compact JSON, at most 120 characters then `…`). |
| R28 | WHEN `Simulate` or `SimulatePhase` gets a harness outcome (any exit code, a runner error that is not a cancel, or unreadable outputs) THE SYSTEM SHALL save the `SimulationRun` to `sim/<run-id>/result.json` and then `sim/latest.json` atomically, log one info line with the run id and status, and return it; IF saving fails THEN it SHALL log at error level and return `ErrSavingSimulation` (exit 1). |
| R29 | WHEN `FindLatestSimulation()` runs THE SYSTEM SHALL return the run that `sim/latest.json` names; IF there is none THEN `ErrSimulationNotFound` (exit 3); IF a file cannot be read or decoded THEN `ErrLoadingSimulation` (exit 1). WHEN `requests.ValidateSimulationRunID(runID)` gets a run id not in R08's format THEN it SHALL return `ErrInvalidInput{Field: "run_id"}`. |
| R30 | WHEN `SimulatePhase` runs THE SYSTEM SHALL call `PhaseService.StartPhase(simulate)` first and pass its error through unchanged (for example `ErrPhaseOutOfOrder`, exit 5) before anything else runs. |
| R31 | WHEN the layer status of `SimulatePhase` is `fail` THE SYSTEM SHALL call `BlockPhase(simulate, "L3 simulation failed: <n> assertion(s)")` and return the run with `ErrSimulationFailed` (exit 6); WHEN it is `unknown` it SHALL block the phase with the first note and return the run with `ErrSimulationInconclusive` (exit 7). |
| R32 | WHEN the layer status of `SimulatePhase` is `error_infra` THE SYSTEM SHALL return the run with `ErrSimulationInfrastructure` (exit 9) and SHALL not block the phase; WHEN it is `pass` or `warn` it SHALL return the run with no error and leave the phase `running` for `forge accept` (S49). |
| R33 | IF `BlockPhase` fails THEN `SimulatePhase` SHALL return the run with that error unchanged. |
| R34 | WHEN the user runs `forge simulate [--window W] [--faults] [--seed N]` THE SYSTEM SHALL build the request (defaults `7d`, off, 1), call `Validate()`, call `SimulatePhase` once, and print the text of §4.7 (at most 50 timeline lines, then `… and <k> more in .forge/sim/<run-id>/ledger.jsonl`). |
| R35 | WHEN `--json` is given THE SYSTEM SHALL print one `SimulationDTO` as indented JSON with every timeline line, and nothing else on stdout. |
| R36 | WHEN `SimulatePhase` returns a run together with an error THE SYSTEM SHALL print the run first and then return the error, so the user sees the forecast and the single `Error:` line, and the process exits with the error's code. Printed text SHALL replace control characters with `?`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | `SimulationService` keeps the contract method `Simulate(ctx, request) (models.LayerResult, string, error)` for S54, and adds `SimulatePhase` (moves the phase) and `FindLatestSimulation` (for S48, S49). `Simulate` never touches the phase, because verify runs it while the `verify` phase is running. | 06-contracts.md §5 (Later services); 05-architecture.md §9 |
| D02 | Run-time problems of the harness (abort, timeout, unreadable outputs) become `error_infra` in the layer, never an error return from `Simulate`; only preconditions (input, settings, missing artifacts, node missing, cancel, save) are errors. Unknown and infra are never pass. | 05-architecture.md §8.1; S21 §4 `CombineCheckStatuses` |
| D03 | The harness is run as `node src/main.ts --simulate --window --start --run-id --seed --project [--faults]` with the exit codes 0 completed, 1 aborted, 2 refused. `NodeRunner` runs `[nodeCommand, Arguments…]`, so the arguments start with `src/main.ts`; S34's `main.ts` hands `--simulate` to S35's `runSimulationFromArguments`. | S35 §4.3 (S35 spec :198), S35 D14; S34 R33 (S34 spec :54), §4.9 (:352) |
| D04 | Forge writes the fault plan in S35's format; the default plan is seeded and pure (`BuildFaultPlan`); `--seed` defaults to 1 and is always passed. | S35 §4.4; .work/S44/research.md #2; Q02 |
| D05 | A second ledger entry with the same idempotency key is a duplicate even when the node is `replay: safe`: the PRD's check is "no duplicates" in the ledger, and S35 leaves this choice to S44. | PRD §10.3 (00-prd.md:631); S35 Q10 (:467); .work/S44/research.md #1; Q04 |
| D06 | Assertions are checked by Go over the files after the run (an oracle separate from the harness), not by comparing transcripts to a golden file. | .work/S44/research.md #1 |
| D07 | Ledger assertions come from three places: simulated-clock success criteria, intent constraints, and `ledger:` entries in node verify blocks, all in one small grammar (§4.3). An unrecognised simulated-clock criterion is `unknown`, never pass. | PRD §10.3 examples; S04 §4 `CriterionCheckSimulatedClock`; S05 §4 `NodeVerify.Assert`, `SpecNode.Covers`; 05-architecture.md §8.1; Q03, Q06 |
| D08 | "Failure notified" means the ledger holds an entry on the notify connector carrying the failed fire's run id; the connector is the scheme before `:` of `on_error.notify`, else of `failure_policy.notify`. | S35 §4.2 (ledger run_id is the fire run id, :138); S05 §4 `SpecErrorPolicy`; S04 D18 (failure policy required); Q05 |
| D09 | Simulation does not compile. With no `src/main.ts` it stops with exit 5 and points at `forge build`: compiling an unbuilt project would simulate template stubs, not builder-written bodies (S34 writes `.stub.tmpl` bodies only when absent, so the stubs would be what runs). | S34 spec (body stubs from `.stub.tmpl`, written only when absent); 06-contracts.md §1 (`forge build` S46); Q01 |
| D10 | The harness writes only its run directory `<project>/.forge/sim/<run-id>/` (S34 makes that directory the runtime's state folder, never the live `.forge/`), so `FORGE_DIR` must be `<project>/.forge`; the service refuses other settings instead of reading the wrong folder. S44 reads only `summary.json`, `ledger.jsonl` and `transcript.jsonl` there, and relies on S34's simulation-only `rethrowRuntimeErrors` for the `retry_exhausted`/`unresolved` failure reasons in the summary. | S35 R05 (:25), D09 (:66); Q08 |
| D11 | New files (all JSON, `schema_version: 1`, atomic writes): `sim/fault-plans/<run-id>.json`, `sim/<run-id>/result.json`, `sim/latest.json`. | 05-architecture.md §7; 06-contracts.md §2 (refined) |
| D12 | Day buckets, weekends and times of day use the entry time in the workflow's zone (spec `tz`, else owner time zone, else UTC). | PRD §7.2 (trigger `tz`); S04 §4 `OwnerTimezone`; S10 `LoadZone` |
| D13 | Command constructor `newSimulateCommand(simulationService services.SimulationService)`; wiring is S45's. | decisions.md D05; 05-architecture.md §3.3–3.4 |
| D15 | L3 puts its per-criterion results in `LayerResult.Criteria` (S21 marks the field L4, but says a layer sets only the fields it uses), so S47 can trace an SC id to a ledger assertion. | S21 §4 (`LayerResult` comment); SPEC-NOTES S47 (SC → ledger assertions) |
| D14 | The harness timeout is 10 minutes by default (the PRD shows "7 days in ~4 s"; 10 minutes leaves room for 90-day windows of 10 000 fires). | PRD §8 phase 5 (00-prd.md:411); S35 `maxFires`; Q07 |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. It refines 06-contracts.md §5
(`SimulationService`) and §2 (three new files).

### 4.1 Models (`internal/models/simulation.go`)
```go
package models

// CurrentSimulationSchemaVersion is the version of every simulation file Forge reads or writes.
const CurrentSimulationSchemaVersion = 1

// Simulation file locations, relative to the .forge FileStore.
const (
    SimulationDirectory        = "sim"
    SimulationLatestFile       = "sim/latest.json"
    SimulationFaultPlanFolder  = "sim/fault-plans"
    SimulationResultFileName   = "result.json"
    SimulationSummaryFileName  = "summary.json"
    SimulationLedgerFileName   = "ledger.jsonl"
    SimulationTranscriptFileName = "transcript.jsonl"
    CompiledEntryFile          = "src/main.ts" // relative to the project root FileStore
)

// Harness summary statuses (S35 §4.6) and fire outcomes (S35 §4.5).
const (
    SimulationStatusCompleted = "completed"
    SimulationStatusAborted   = "aborted"
    FireStatusSucceeded       = "succeeded"
    FireStatusFailed          = "failed"
    TranscriptFireFinished    = "fire_finished"
)

// Effect classes as they appear in ledger entries (S27 §4).
const (
    EffectWrite         = "write"
    EffectExternalWrite = "external_write"
)

// Fault kinds of an S35 fault plan.
const (
    FaultKindTooManyRequests = "429"
    FaultKindTimeout         = "timeout"
    FaultKindKill            = "kill"
)

// Assertion sources and built-in assertion ids.
const (
    AssertionSourceBuiltIn    = "builtin"
    AssertionSourceCriterion  = "criterion"
    AssertionSourceConstraint = "constraint"
    AssertionSourceNodeVerify = "node_verify"
    AssertionNoDuplicateEffects = "no_duplicate_effects"
    AssertionNoLostItems        = "no_lost_items"
    AssertionFailuresNotified   = "failures_notified"
)

// LedgerEntry is one line of sim/<run-id>/ledger.jsonl (S27 §4).
type LedgerEntry struct {
    SchemaVersion  int             `json:"schema_version"`
    At             time.Time       `json:"at"`
    RunID          string          `json:"run_id"` // the fire run id
    NodeID         string          `json:"node_id"`
    Connector      string          `json:"connector"`
    Operation      string          `json:"operation"`
    Effects        string          `json:"effects"`
    Payload        json.RawMessage `json:"payload"`
    IdempotencyKey string          `json:"idempotency_key"`
}

// TranscriptEvent is one line of sim/<run-id>/transcript.jsonl (S35 §4.5). Data stays raw; S44 reads fire_finished only.
type TranscriptEvent struct {
    SchemaVersion int             `json:"schema_version"`
    Seq           int             `json:"seq"`
    At            time.Time       `json:"at"`
    Type          string          `json:"type"`
    Data          json.RawMessage `json:"data"`
}

// FireFinishedData is the data of a fire_finished transcript event.
type FireFinishedData struct {
    Fire      int    `json:"fire"`
    FireRunID string `json:"fire_run_id"`
    Attempt   int    `json:"attempt"`
    Status    string `json:"status"`
}

// SimulationSummary is sim/<run-id>/summary.json (S35 §4.6). Unknown fields are ignored.
type SimulationSummary struct {
    SchemaVersion   int                   `json:"schema_version"`
    RunID           string                `json:"run_id"`
    Workflow        string                `json:"workflow"`
    WorkflowVersion string                `json:"workflow_version"`
    Status          string                `json:"status"`
    Window          string                `json:"window"`
    Start           time.Time             `json:"start"`
    End             time.Time             `json:"end"`
    TimeZone        string                `json:"time_zone"`
    Seed            int64                 `json:"seed"`
    Fires           SimulationFireCounts  `json:"fires"`
    Restarts        int                   `json:"restarts"`
    FaultsInjected  map[string]int        `json:"faults_injected"`
    Ledger          SimulationLedgerStats `json:"ledger"`
    Failures        []SimulationFailure   `json:"failures"`
    Error           string                `json:"error"`
}
type SimulationFireCounts struct {
    Planned   int `json:"planned"`
    Succeeded int `json:"succeeded"`
    Failed    int `json:"failed"`
}
type SimulationLedgerStats struct {
    Entries           int      `json:"entries"`
    EntriesWithoutKey int      `json:"entries_without_key"`
    DuplicateKeys     []string `json:"duplicate_keys"`
}
type SimulationFailure struct {
    Fire        int       `json:"fire"`
    FireRunID   string    `json:"fire_run_id"`
    ScheduledAt time.Time `json:"scheduled_at"`
    Reason      string    `json:"reason"` // workflow_failed retry_exhausted unresolved uncaught_error restart_limit
    Message     string    `json:"message"`
}

// SimulationOutputs is everything the harness wrote for one run.
type SimulationOutputs struct {
    Summary    SimulationSummary
    Ledger     []LedgerEntry
    Transcript []TranscriptEvent
}

// FaultPlan is the file passed to the harness with --faults (S35 §4.4). Forge never writes approvals.
type FaultPlan struct {
    SchemaVersion int         `json:"schema_version"`
    Seed          int64       `json:"seed"`
    Faults        []FaultRule `json:"faults"`
}
type FaultRule struct {
    Kind              string  `json:"kind"`
    Probability       float64 `json:"probability,omitempty"`
    Fire              int     `json:"fire,omitempty"`
    Call              int     `json:"call,omitempty"`
    Connector         string  `json:"connector,omitempty"`
    Operation         string  `json:"operation,omitempty"`
    RetryAfterSeconds int     `json:"retry_after_seconds,omitempty"`
    TimeoutSeconds    int     `json:"timeout_seconds,omitempty"`
}

// LedgerAssertionResult is the outcome of one ledger assertion.
type LedgerAssertionResult struct {
    ID          string      `json:"id"`     // no_duplicate_effects, SC2, constraint_1, node_publish_1
    Source      string      `json:"source"` // builtin criterion constraint node_verify
    Text        string      `json:"text"`
    NodeID      string      `json:"node_id,omitempty"`
    Status      CheckStatus `json:"status"`
    Observed    string      `json:"observed,omitempty"`
    Message     string      `json:"message,omitempty"`
}

// TimelineEntry is one "On Tue 01 Dec 13:00 it would …" line, already in the workflow's zone.
type TimelineEntry struct {
    At             time.Time `json:"at"`
    LocalTime      string    `json:"local_time"` // "Tue 01 Dec 13:00"
    NodeID         string    `json:"node_id"`
    Connector      string    `json:"connector"`
    Operation      string    `json:"operation"`
    Effects        string    `json:"effects"`
    PayloadPreview string    `json:"payload_preview"`
}

// SimulationRun is sim/<run-id>/result.json: what Forge concluded about one harness run.
type SimulationRun struct {
    SchemaVersion   int                     `json:"schema_version"`
    RunID           string                  `json:"run_id"`
    Window          string                  `json:"window"`
    Start           time.Time               `json:"start"`
    End             time.Time               `json:"end"`
    TimeZone        string                  `json:"time_zone"`
    Seed            int64                   `json:"seed"`
    Faults          bool                    `json:"faults"`
    FaultPlanPath   string                  `json:"fault_plan_path,omitempty"`
    HarnessExitCode int                     `json:"harness_exit_code"`
    Layer           LayerResult             `json:"layer"`
    Assertions      []LedgerAssertionResult `json:"assertions"`
    Timeline        []TimelineEntry         `json:"timeline"`
    CreatedAt       time.Time               `json:"created_at"`
}

// LatestSimulation is sim/latest.json: a pointer to the newest SimulationRun.
type LatestSimulation struct {
    SchemaVersion int       `json:"schema_version"`
    RunID         string    `json:"run_id"`
    CreatedAt     time.Time `json:"created_at"`
}
```

### 4.2 Files (refines 06-contracts §2)
| path (under `.forge/`) | format | writer | readers |
|---|---|---|---|
| `sim/fault-plans/<run-id>.json` | `FaultPlan`, two-space indent, final `\n` | S44 | S35 harness |
| `sim/<run-id>/result.json` | `SimulationRun` | S44 | S48, S49, S54, S69 |
| `sim/latest.json` | `LatestSimulation` | S44 | S48, S49 |

Example `sim/fault-plans/run-20261128T090000-0a1b2c.json` (`BuildFaultPlan(1, 15)`):
```json
{
  "schema_version": 1,
  "seed": 1,
  "faults": [
    {
      "kind": "429",
      "probability": 0.2,
      "retry_after_seconds": 30
    },
    {
      "kind": "timeout",
      "probability": 0.05,
      "timeout_seconds": 20
    },
    {
      "kind": "kill",
      "fire": 2,
      "call": 1
    }
  ]
}
```
Example `sim/latest.json`:
```json
{
  "schema_version": 1,
  "run_id": "run-20261128T090000-0a1b2c",
  "created_at": "2026-11-28T09:00:00Z"
}
```

### 4.3 Ledger assertion grammar (`internal/services/ledger_assertions.go`)
Normalisation (R21): lower-case; `≤` → `at most `; `no more than` → `at most`; runs of spaces → one space; trim;
split on ` and `. `<words>` is zero or more words of `[a-z'-]` (the noun, ignored; scope comes from `covers`).
N is 0…10000.

| kind constant | pattern (whole clause) | passes when (local zone, R26) | example |
|---|---|---|---|
| `LedgerRuleAtMostPerDay` | `at most N <words> per day` | every local day has ≤ N entries | "at most 3 posts per day" |
| `LedgerRuleAtMostPerWeekday` | `at most N <words> per weekday` | every Mon–Fri local day has ≤ N | "≤ 3 posts per weekday" |
| `LedgerRuleAtMostPerWeek` | `at most N <words> per week` | every 7-day block from start has ≤ N | "at most 10 emails per week" |
| `LedgerRuleExactlyPerDay` | `exactly N <words> per day` | every whole local day in the window has N; partial days ≤ N | "exactly 1 digest per day" |
| `LedgerRuleExactlyPerWeekday` | `exactly N <words> per weekday` | every whole Mon–Fri day has N; Sat/Sun not checked | "exactly 3 posts per weekday" |
| `LedgerRuleExactlyOnWeekdays` | `exactly N <words> on weekdays` | the count of Mon–Fri entries is N | "exactly 15 posts on weekdays" |
| `LedgerRuleExactlyInTotal` | `exactly N <words> (in total\|in the window)` | the count of entries is N | "exactly 15 posts in total" |
| `LedgerRuleNoneOnWeekends` | `(no\|0\|never) <words> on weekends?` | no entry falls on a local Sat or Sun | "0 on weekends", "never post on weekends" |
| `LedgerRuleByLocalTime` | `<words> by HH:MM( local)?` (HH 00–23, MM 00–59) | every entry's local time of day ≤ HH:MM | "daily digest arrives by 08:30 local" |

"exactly 15 posts on weekdays and 0 on weekends" → two rules, both must pass.

```go
// LedgerRule is one recognised clause of a ledger assertion.
type LedgerRule struct {
    Kind   string // one of the LedgerRule* constants
    Count  int
    Hour   int // LedgerRuleByLocalTime only
    Minute int
}
// SimulationWindow is the simulated span and the zone used for day buckets.
type SimulationWindow struct {
    Start, End time.Time
    Location   *time.Location
}
// LedgerRuleOutcome is the result of all rules of one assertion over its entries.
type LedgerRuleOutcome struct {
    Status   models.CheckStatus
    Observed string // "max 3 per weekday", "15 on weekdays", "0 on weekends", "latest 18:00"
    Message  string // first violation: "Sat 05 Dec has 1 entry (expected 0)"
}
// ParseLedgerRules returns the rules of a text, or false when any clause is not recognised.
func ParseLedgerRules(text string) ([]LedgerRule, bool)
// EvaluateLedgerRules checks every rule over the entries; the first failing rule decides the message.
func EvaluateLedgerRules(rules []LedgerRule, entries []models.LedgerEntry, window SimulationWindow) LedgerRuleOutcome
```
Patterns are package-level `regexp.MustCompile` constants built once (a `var` block of compiled patterns, never changed).

### 4.4 Fault plan (`internal/services/fault_plan.go`)
```go
const (
    DefaultSimulationSeed            int64 = 1
    defaultTooManyRequestsProbability      = 0.2
    defaultRetryAfterSeconds               = 30
    defaultTimeoutProbability              = 0.05
    defaultTimeoutSeconds                  = 20
)
// BuildFaultPlan returns the default seeded fault plan for a run with plannedFires fires. It is pure.
func BuildFaultPlan(seed int64, plannedFires int) models.FaultPlan
```

### 4.5 Repository and service
```go
// internal/repositories/simulation_repository.go
// SimulationOutputReader is the one Go reader of S35's harness files (summary.json, ledger.jsonl,
// transcript.jsonl) and of S44's result.json / latest.json. S48 and S49 reuse it; nobody else decodes these files.
type SimulationOutputReader interface {
    FindOutputs(runID string) (*models.SimulationOutputs, error) // summary missing → fs.ErrNotExist; bad JSON/version → *apperrors.ErrSimulationOutputUnreadable
    FindRun(runID string) (*models.SimulationRun, error)         // sim/<run-id>/result.json; missing → fs.ErrNotExist
    FindLatestRun() (*models.SimulationRun, error)               // via sim/latest.json; none → fs.ErrNotExist
}
// SimulationRepository is the reader plus the writes only S44 makes.
type SimulationRepository interface {
    SimulationOutputReader
    CompiledEntryExists() (bool, error)                                  // project store: src/main.ts
    SaveFaultPlan(runID string, plan models.FaultPlan) (string, error)   // returns the .forge-relative path
    SaveRun(run *models.SimulationRun) error                             // result.json, then latest.json
}
func NewSimulationRepository(forgeFileStore storage.FileStore, projectFileStore storage.FileStore) SimulationRepository
// NewSimulationOutputReader reads only the .forge store (same struct, no project store).
func NewSimulationOutputReader(forgeFileStore storage.FileStore) SimulationOutputReader
```
JSONL reading (ledger and transcript): the file is split on `\n`; the empty piece after the final `\n` is ignored; any other
blank or invalid line, or a `schema_version` other than 1, is `*apperrors.ErrSimulationOutputUnreadable{File, Line}` (1-based).
So `SimulationOutputs.Ledger[i]` is ledger line `i+1` (S48's `ledger:<line>` ids rely on this), and order is file order.
The reader does not validate (repositories only load and save). A caller that takes a run id from a user (S48, S49) first
calls `requests.ValidateSimulationRunID` (below); ids read from `sim/latest.json` or made by R08 are already valid.
```go

// internal/requests/simulate_request.go
type SimulateRequest struct {
    Window string // "7d", "36h"
    Faults bool
    Seed   int64
}
const (
    DefaultSimulationWindow = "7d"
    maxSimulationWindowHours = 90 * 24
    maxSimulationSeed int64 = 4294967295
)
func (request SimulateRequest) Validate() error // ErrInvalidInput("window"|"seed", reason)
func (request SimulateRequest) WindowDuration() time.Duration // valid requests only
// ValidateSimulationRunID returns ErrInvalidInput("run_id", …) unless runID matches ^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$ (R08, S35 R03).
func ValidateSimulationRunID(runID string) error

// internal/services/simulation_service.go
type SimulationService interface {
    Simulate(ctx context.Context, request requests.SimulateRequest) (models.LayerResult, string, error)
    SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*models.SimulationRun, error)
    FindLatestSimulation() (*models.SimulationRun, error)
}
type SimulationDependencies struct {
    PhaseService         PhaseService
    SpecService          SpecService
    IntentService        IntentService
    SimulationRepository repositories.SimulationRepository
    NodeRunner           adapters.NodeRunner
}
type SimulationSettings struct {
    ProjectDirectory string        // absolute FORGE_PROJECT_DIR
    StateDirectory   string        // absolute FORGE_DIR; must be <ProjectDirectory>/.forge
    HarnessTimeout   time.Duration // ≤ 0 → DefaultSimulationHarnessTimeout
    RandomSource     io.Reader     // crypto/rand.Reader in wiring; a fixed reader in tests
    NodeCommand      string        // FORGE_NODE_COMMAND, used only in node error messages; blank → "node"
}
const DefaultSimulationHarnessTimeout = 10 * time.Minute
// internal/cli/simulate_command.go keeps its own: const maxTimelineLinesInText = 50
func NewSimulationService(dependencies SimulationDependencies, settings SimulationSettings, logger *slog.Logger, currentTime func() time.Time) SimulationService
```
Harness arguments (R09), in this order: `src/main.ts`, `--simulate`, `--window`, `<window>`, `--start`,
`<start RFC 3339 UTC, e.g. 2026-11-28T09:00:00Z>`, `--run-id`, `<run id>`, `--seed`, `<seed>`, `--project`,
`<ProjectDirectory>`, then `--faults`, `<StateDirectory>/sim/fault-plans/<run-id>.json` when faults are on.
`Environment` is nil (the runner's default). Service steps: Validate → guard settings → load spec, intent →
compiled entry → `CheckVersion` → zone → run id + start → fault plan → `Run` → outcome (R13–R16) → read outputs →
assertions → layer → timeline → save (R28). Guards live in `simulation_service_guards.go`; assertion assembly
(`buildLedgerAssertions`, `evaluateBuiltInAssertions`) in `ledger_assertions.go`; no function over 40 lines.

### 4.6 Layer metrics (`SimulationResult.Ledger`, text values)
| key | value example | meaning |
|---|---|---|
| `entries` | `15` | ledger lines |
| `external_writes` | `15` | entries with effects `external_write` |
| `weekend_entries` | `0` | entries on a local Sat/Sun |
| `duplicate_keys` | `0` | keys seen more than once |
| `entries_without_key` | `0` | blank keys (Go count, or the summary's when larger) |
| `fires_planned` · `fires_succeeded` · `fires_failed` | `15` · `14` · `1` | from the summary |
| `failures_notified` | `1/1` | notified failures / failures |
| `restarts` | `1` | from the summary |
| `faults_injected` | `429=3 kill=1 timeout=1` | sorted by kind, empty text when none |

`Simulation.Window` is the request window; `Simulation.RunID` the run id. `Notes` start with
`zone <name> · seed <n> · faults on|off`.

### 4.7 Errors (`internal/apperrors/simulation_errors.go`)
| error | fields | exit | ErrorCode | message |
|---|---|---|---|---|
| `ErrSimulationMisconfigured` | `Setting, Reason` | 2 | `simulation_misconfigured` | `cannot simulate: <setting> <reason>` (e.g. `FORGE_DIR must be <project>/.forge for simulate`) |
| `ErrSimulationNotBuilt` | `Path` | 5 | `simulation_not_built` | `no compiled project at <path> (run "forge build" first)` |
| `ErrSimulationCancelled` | `Err` (Unwrap) | 10 | `simulation_cancelled` | `simulation cancelled: <err>` |
| `ErrPreparingSimulation` | `Err` (Unwrap) | 1 | `simulation_prepare_failed` | `could not prepare the simulation: <err>` |
| `ErrSavingSimulation` | `Err` (Unwrap) | 1 | `simulation_save_failed` | `could not save the simulation: <err>` |
| `ErrLoadingSimulation` | `Err` (Unwrap) | 1 | `simulation_load_failed` | `could not load the simulation: <err>` |
| `ErrSimulationNotFound` | — | 3 | `simulation_not_found` | `no simulation has run yet (run "forge simulate")` |
| `ErrSimulationOutputUnreadable` | `File, Line int, Reason` | 1 | `simulation_output_unreadable` | `cannot read <file> line <n>: <reason>` (no line part when Line is 0) |
| `ErrSimulationFailed` | `RunID, FailedAssertions int` | 6 | `simulation_failed` | `simulation <run id> failed <n> ledger assertion(s)` |
| `ErrSimulationInconclusive` | `RunID, Reason` | 7 | `simulation_inconclusive` | `simulation <run id> is inconclusive: <reason>` |
| `ErrSimulationInfrastructure` | `RunID, Reason` | 9 | `simulation_infra_error` | `simulation <run id> could not finish: <reason> (retry)` |

Reused unchanged: `ErrInvalidInput` (2), S03 phase errors, S04 intent errors, S05 spec errors, and S34's `ErrNodeNotInstalled` / `ErrNodeTooOld` (9) through S34's unexported `guardNodeVersion(nodeCommand, versionText)` (same package `services`, S34 §4.5 :161).

### 4.8 Command, DTO, mapper
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge simulate` | none | `--window string` (default `7d`), `--faults` (bool), `--seed int64` (default 1), `--json` | text below, or one `SimulationDTO` | 0, 2, 3, 5, 6, 7, 9, 10, 1 |

Text output (x-posting, 7 days from Sat 28 Nov 2026 09:00 UTC, Europe/London):
```
Simulation run-20261128T090000-0a1b2c · window 7d · zone Europe/London · seed 1 · faults off
15 fires: 15 succeeded, 0 failed · 15 ledger entries · 0 duplicates · 0 on weekends
On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {"text":"Shipping notes for week 49"}
On Mon 30 Nov 13:00 it would call x.posts.create (node publish): {"text":"Launch recap"}
(13 more lines)
Ledger assertions:
  pass  no_duplicate_effects  0 duplicate keys
  pass  no_lost_items         15/15 fires finished
  pass  failures_notified     0/0
  pass  SC1                   max 3 per weekday
  pass  SC2                   15 on weekdays; 0 on weekends
L3 simulation: pass · files in .forge/sim/run-20261128T090000-0a1b2c/
Next: review the outputs, then run "forge accept"
```
Failed assertions print their message on the next line, indented four spaces. The last line is omitted unless the status is pass or warn.

```go
// internal/dtos/simulation_dto.go
type SimulationDTO struct {
    RunID          string                  `json:"run_id"`
    Window         string                  `json:"window"`
    TimeZone       string                  `json:"time_zone"`
    Seed           int64                   `json:"seed"`
    Faults         bool                    `json:"faults"`
    Status         string                  `json:"status"`
    Metrics        map[string]string       `json:"metrics"`
    Timeline       []string                `json:"timeline"` // "On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {…}"
    Assertions     []SimulationAssertionDTO `json:"assertions"`
    Notes          []string                `json:"notes"`
    Directory      string                  `json:"directory"` // ".forge/sim/<run-id>/"
}
type SimulationAssertionDTO struct {
    ID, Status, Text, Observed, Message string // json: id status text observed message
}
// internal/mappers/simulation_mapper.go
func ToSimulationDTO(run *models.SimulationRun) dtos.SimulationDTO // replaces control characters with '?'
func ToTimelineLine(entry models.TimelineEntry) string
// internal/cli/simulate_command.go
func newSimulateCommand(simulationService services.SimulationService) *cobra.Command
```

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/simulation.go | new | model | §4.1 structs and constants | internal/models/project_state.go |
| 2 | internal/apperrors/simulation_errors.go | new | errors | the 11 errors of §4.7 | internal/apperrors/project_errors.go |
| 3 | internal/repositories/simulation_repository.go (+ `_test.go`) | new | repository | §4.5 interface; JSONL line reader; atomic writes | internal/repositories/project_repository.go |
| 4 | internal/requests/simulate_request.go (+ `_test.go`) | new | request | `Validate`, `WindowDuration` | internal/requests/init_project_request.go |
| 5 | internal/services/fault_plan.go (+ `_test.go`) | new | service | `BuildFaultPlan` | — (pure function) |
| 6 | internal/services/ledger_assertions.go (+ `_test.go`) | new | service | grammar, evaluation, built-in assertions, metrics | — (pure functions) |
| 7 | internal/services/simulation_service.go, simulation_service_guards.go (+ `simulation_service_test.go`) | new | service | `Simulate`, `SimulatePhase`, `FindLatestSimulation`, timeline | internal/services/project_service.go + project_service_guards.go |
| 8 | internal/dtos/simulation_dto.go | new | dto | §4.8 | internal/dtos/project_status_dto.go |
| 9 | internal/mappers/simulation_mapper.go (+ `_test.go`) | new | mapper | `ToSimulationDTO`, `ToTimelineLine` | internal/mappers/project_mapper.go |
| 10 | internal/cli/simulate_command.go (+ `_test.go`) | new | cli | the command, text and JSON printing | internal/cli/init_command.go (S02 shape) |
| 11 | docs/features/002-forge-v1/built/S44-l3-simulation-service.md | new | docs | what was built, test counts, NOT RUN lines | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--window 0d`, `91d`, `2161h`, `7`, `1w`, `" 7d"`, `07d` | exit 2, field `window`, nothing run, no file written |
| E02 | `--seed -1` or `4294967296` | exit 2, field `seed` |
| E03 | `FORGE_DIR` relative, or `/p/state` while the project is `/p` | exit 2 `ErrSimulationMisconfigured` naming `FORGE_DIR`; harness not started |
| E04 | no `src/main.ts` | exit 5, message names `forge build`; no compile, no harness |
| E05 | `node` missing, or `node --version` prints `v20.11.1` | `ErrNodeNotInstalled` (cause kept) or `ErrNodeTooOld`, exit 9; phase stays `running`; harness not started |
| E06 | spec or intent missing | their exit 3 errors unchanged |
| E07 | spec `tz` blank, intent `owner_timezone` `Europe/London` | zone `Europe/London`; both blank → `UTC`; `Mars/Base` → exit 2 naming `time_zone` |
| E08 | random source fails | exit 1 `ErrPreparingSimulation`; nothing written |
| E09 | Ctrl-C during the run (ctx cancelled) | exit 10; no result saved |
| E10 | harness exits 1 | layer `error_infra`, note with the last stderr line (control chars → `?`, ≤ 200 chars); result saved; command exit 9 |
| E11 | harness exits 2 (`no_fire_times`, webhook without events) | layer `unknown`; phase blocked; exit 7 |
| E12 | harness exits 0 but `summary.json` missing, or line 3 of `ledger.jsonl` is not JSON | layer `error_infra` note `cannot read ledger.jsonl line 3: …`; exit 9 |
| E13 | `summary.json` `schema_version: 2` | `error_infra`, note names the file and version |
| E14 | `summary.status` `aborted` | `error_infra` with `summary.error` |
| E15 | kill after the effect, `replay: safe`, second entry with the same key | `no_duplicate_effects` fails (D05): `key 5f0c… appears 2 times (nodes publish)`; exit 6; phase blocked |
| E16 | an `external_write` entry with a blank key | `no_duplicate_effects` fails: `1 entry without an idempotency key` |
| E17 | fire 7 has no `fire_finished` event | `no_lost_items` fails: `fire 7 has no finished event` |
| E18 | 1 failure, ledger has a `slack` entry with that fire run id, `on_error.notify: "slack:#ops"` | `failures_notified` pass `1/1` |
| E19 | 1 failure, no entry on the notify connector | fail `fire 7 (run-20261202T130000-9a41d2) failed with retry_exhausted and nothing was sent to slack` |
| E20 | failures and notify `"me@example.com"` (no scheme) | `failures_notified` `unknown`; layer `unknown`; exit 7 |
| E21 | criterion SC4 "replies feel human" with check `simulated-clock` | SC4 `unknown`, note `not a recognised ledger assertion`; exit 7 |
| E22 | "exactly 15 posts on weekdays and maybe more" | second clause unrecognised → whole criterion `unknown` |
| E23 | cron `0 9,13,18 * * *` (also weekends) vs SC2 "… and 0 on weekends" | the window (Sat 28 Nov 09:00, Sat 05 Dec 09:00] holds the Sat 28 Nov 13:00 and 18:00 posts, so SC2 fails with `Sat 28 Nov has 2 entries (expected 0)`; layer `fail`; exit 6 |
| E24 | entry at `2026-12-04T23:30:00Z`, zone `Asia/Tokyo` | counts as Sat 05 Dec local → weekend |
| E25 | "exactly 1 digest per day" and the window starts at 09:00 | first and last partial days checked as ≤ 1 only |
| E26 | DST change inside the window (`Europe/London`, 29 Mar 2026) | buckets use local dates; no day is counted twice |
| E27 | payload with a newline and 500 characters | preview is compact JSON, 120 characters + `…`; printed with control chars → `?` |
| E28 | webhook trigger with `--faults` | no kill rule (0 planned fires); plan has 429 + timeout |
| E29 | saving `result.json` fails | exit 1 `ErrSavingSimulation`, cause kept; `latest.json` unchanged |
| E30 | `forge simulate` before verify passed | `ErrPhaseOutOfOrder` exit 5; harness not started |
| E31 | 120 ledger entries in text mode | 50 timeline lines then `… and 70 more in .forge/sim/<run-id>/ledger.jsonl`; `--json` has all 120 |
| E32 | same request, same clock, same random bytes twice | same run id, same plan bytes, same arguments (the second harness call would refuse `run_exists`, exit 2 → unknown) |
| E33 | unrecognised constraint "no scraping" | no assertion, no note |
| E34 | project path with spaces (`/tmp/my project`) | passed as one argument; no shell involved |

## 7. Test plan (TDD order)
All service tests use `storage.NewMemoryFileStore()` for both stores, `testutil.FixedClock()` (Sat 28 Nov 2026
09:00 UTC), `testutil.DiscardLogger()`, `bytes.NewReader([]byte{0x0a, 0x1b, 0x2c})` as the random source, and
fakes in the test file: `fakeSimulationNodeRunner` (records the request; on `Run` writes S35-shaped outputs into the
forge store under `sim/<run id from --run-id>/`; configurable exit code, error and files), `fakePhaseService`,
`fakeSpecService`, `fakeIntentService` (each embeds the interface and overrides the methods used). The x-posting
fixture builds a spec with trigger `cron: "0 9,13,18 * * 1-5"`, `tz: Europe/London`, node `publish`
(`effects: external_write`, `covers: [SC1, SC2]`), `on_error.notify: "slack:#ops"`, and an intent with SC1
"≤ 3 posts per weekday" and SC2 "exactly 15 posts on weekdays and 0 on weekends" (both `simulated-clock`) and SC3
(judge). The fake runner writes 15 entries Mon 30 Nov – Fri 4 Dec at 09:00/13:00/18:00 UTC with keys `post-1…15`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | unit | TestSimulateRequestValidateChecksWindowAndSeed | internal/requests/simulate_request_test.go | table: E01, E02 rejected with the right field; `7d`, `36h`, `90d`, `2160h`, seed 0 and 4294967295 accepted; `WindowDuration` |
| T35 | R29 | unit | TestValidateSimulationRunIDAcceptsOnlyTheRunIDFormat | internal/requests/simulate_request_test.go | `run-20261128T090000-0a1b2c` ok; `../../etc`, `run-2026-x`, uppercase hex, blank → `ErrInvalidInput{Field: "run_id"}`, exit 2 |
| T02 | R21 | unit | TestParseLedgerRulesRecognisesEachPattern | internal/services/ledger_assertions_test.go | table: every row of §4.3, `≤`, `no more than`, extra spaces, "and" split |
| T03 | R21 | unit | TestParseLedgerRulesRejectsUnrecognisedClauses | internal/services/ledger_assertions_test.go | table: E21, E22, "at most -1 per day", "by 25:00", empty text |
| T04 | R26 | unit | TestEvaluateLedgerRulesUsesLocalDaysOfTheWorkflowZone | internal/services/ledger_assertions_test.go | table: per day/weekday/week pass and fail with messages, E23, E24, E25, E26 |
| T05 | R12 | unit | TestBuildFaultPlanIsSeededAndPure | internal/services/fault_plan_test.go | `BuildFaultPlan(1,15)` equals §4.2 example; same input twice equal; seed 16 → kill fire 2 call 2 |
| T06 | R12 | unit | TestBuildFaultPlanWithoutFiresHasNoKillRule | internal/services/fault_plan_test.go | E28 |
| T07 | R11, R28 | unit | TestSimulationRepositorySavesFaultPlanAndRunAtomically | internal/repositories/simulation_repository_test.go | §4.2 bytes, paths, latest.json after result.json |
| T08 | R15, R29 | unit | TestSimulationRepositoryFindOutputsReadsTheThreeFiles | internal/repositories/simulation_repository_test.go | missing ledger/transcript → empty; missing summary → fs.ErrNotExist; bad line 3 → `ErrSimulationOutputUnreadable{Line: 3}`; blank middle line → unreadable with its line; final `\n` ignored and `Ledger[i]` = line i+1; version 2 → unreadable; `NewSimulationOutputReader` on the same store returns the same outputs and `FindRun` returns a saved run, missing → fs.ErrNotExist |
| T09 | R29 | unit | TestSimulationRepositoryFindLatestRunAndCompiledEntry | internal/repositories/simulation_repository_test.go | none → fs.ErrNotExist; saved run returned; `CompiledEntryExists` true/false on the project store |
| T10 | R04, R07, R09, R10, R22, R25, R26, R27, R28 | unit | TestSimulateXPostingWeekForecastsFifteenWeekdayPostsAndNoWeekendPosts | internal/services/simulation_service_test.go | the PRD §12 check: layer pass, `external_writes` 15, `weekend_entries` 0, SC1/SC2 pass, SC3 absent, exact §4.5 arguments, timeline line 1 `Mon 30 Nov 09:00`, result.json + latest.json saved |
| T11 | R08 | unit | TestSimulateMakesRunIDFromClockAndRandomSource | internal/services/simulation_service_test.go | `run-20261128T090000-0a1b2c`; start `2026-11-28T09:00:00Z`; E32 |
| T12 | R11 | unit | TestSimulateWithFaultsWritesSeededPlanAndPassesItToTheHarness | internal/services/simulation_service_test.go | plan saved before `Run`; `--faults /abs/.forge/sim/fault-plans/<run>.json`; kill fire from 15 planned fires |
| T13 | R17 | unit | TestSimulateDuplicateIdempotencyKeyFailsNoDuplicateEffects | internal/services/simulation_service_test.go | table: E15, E16, summary `duplicate_keys` only |
| T14 | R18 | unit | TestSimulateMissingFireFinishedFailsNoLostItems | internal/services/simulation_service_test.go | E17 and planned ≠ succeeded + failed |
| T15 | R19, R20 | unit | TestSimulateChecksEveryFailureWasNotified | internal/services/simulation_service_test.go | table: E18 pass, E19 fail, E20 unknown, 0 failures `0/0`, intent notify used when spec has none |
| T16 | R22 | unit | TestSimulateUnrecognisedSimulatedClockCriterionIsUnknown | internal/services/simulation_service_test.go | E21: criterion and layer `unknown` |
| T17 | R22, R26 | unit | TestSimulateWeekendPostsFailTheNoWeekendCriterion | internal/services/simulation_service_test.go | E23 with a daily cron; failure in `Simulation.Failures` with node `publish` |
| T18 | R23, R24 | unit | TestSimulateAddsConstraintAndVerifyBlockAssertions | internal/services/simulation_service_test.go | "never post on weekends" → `constraint_1`; `ledger: at most 3 per day` on `publish` → `node_publish_1`; E33; bad `ledger:` text → unknown |
| T19 | R13, R14, R15, R16 | unit | TestSimulateHarnessProblemsBecomeErrorInfraOrUnknown | internal/services/simulation_service_test.go | table: run error → error_infra; exit 1 → error_infra; exit 2 → unknown; exit 3 → error_infra; E12, E13, E14; result still saved |
| T20 | R13 | unit | TestSimulateCancelledContextReturnsCancelled | internal/services/simulation_service_test.go | E09: exit 10, no result.json |
| T21 | R03, R05, R06, R07, R08 | unit | TestSimulatePreconditionsStopBeforeTheHarness | internal/services/simulation_service_test.go | table: E03 (2), nil random (2), E04 (5), E05 (S34's `ErrNodeNotInstalled`, `ErrNodeTooOld` and an unchanged `ErrNodeVersionUnreadable`, exit 9, cause kept), E07 bad zone (2), E08 (1); runner `Run` never called |
| T22 | R04 | unit | TestSimulatePassesSpecAndIntentErrorsThrough | internal/services/simulation_service_test.go | E06: `errors.As` finds the S04/S05 errors, exit 3 |
| T23 | R28 | unit | TestSimulateReturnsSavingErrorWhenStorageFails | internal/services/simulation_service_test.go | E29 with `testutil.FailingFileStore`: exit 1, cause kept |
| T24 | R30 | unit | TestSimulatePhaseStartsThePhaseFirst | internal/services/simulation_service_test.go | E30: `ErrPhaseOutOfOrder` unchanged; no runner call |
| T25 | R31, R32, R33 | unit | TestSimulatePhaseMapsLayerStatusToPhaseAndError | internal/services/simulation_service_test.go | table: pass → nil, no block; fail → block + exit 6; unknown → block + exit 7; error_infra → exit 9, no block; BlockPhase error passed through; run returned in every row |
| T26 | R29 | unit | TestFindLatestSimulationReturnsNotFoundOrLoadingError | internal/services/simulation_service_test.go | none → exit 3; corrupt latest.json → exit 1 |
| T27 | R27, R36 | unit | TestSimulationMapperBuildsTimelineLinesAndCleansText | internal/mappers/simulation_mapper_test.go | `On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {…}`; E27 |
| T28 | R34 | command | TestSimulateCommandPrintsForecastAndAssertions | internal/cli/simulate_command_test.go | defaults sent (`7d`, false, 1); §4.8 text lines; E31 cap; exit 0 |
| T29 | R35 | command | TestSimulateCommandWithJSONPrintsOneDTO | internal/cli/simulate_command_test.go | valid JSON, all timeline lines, nothing else on stdout |
| T30 | R02, R34 | command | TestSimulateCommandWithBadWindowExitsWithInvalidInput | internal/cli/simulate_command_test.go | exit 2, service not called |
| T31 | R36 | command | TestSimulateCommandPrintsRunThenReturnsFailure | internal/cli/simulate_command_test.go | fake returns run + `ErrSimulationFailed`: forecast printed, exit 6 |
| T32 | R09, R15, R25 | e2e (handed to wire-wave-5) | TestSimulateCompiledXPostingWeekShowsFifteenWeekdayPosts | tests/e2e/wave_05_e2e_test.go (S45) | real binary + real node on the compiled x-posting example: exit 0, `.forge/sim/<run>/` has the three S35 files + result.json; output has 15 `it would call` lines and `0 on weekends`; skipped when node < 22.18 |
| T33 | R11, R17, R19 | e2e (handed to wire-wave-5) | TestSimulateWithFaultsKeepsLedgerFreeOfDuplicates | tests/e2e/wave_05_e2e_test.go (S45) | `forge simulate --faults --seed 42`: plan file written, `no_duplicate_effects` pass, `failures_notified` shown |
| T34 | R05, R30 | e2e (handed to wire-wave-5) | TestSimulateBeforeBuildExitsWithGateNotPassed | tests/e2e/wave_05_e2e_test.go (S45) | exit 5, no `.forge/sim/` |

## 8. Out of scope
- Writing the harness, the fault injector, the transcript or summary (S35); generated `main.ts` and node wrappers (S34).
- Compiling or building the project (S34, S46); this spec refuses when it is not built (D09).
- Data-aware assertions such as "no email to an unsubscribed address" or "tracker row for every surfaced job"
  (they need fixture data joins); the holistic judge reads the ledger for those (S48).
- The `simulation_accepted` gate and rating samples (S49, `forge accept`); the HTML report (S50).
- Mapping `Simulate` errors (for example exit 9 when node is missing) to an L3 `error_infra` inside verify: S54 does it with `errors.As`.
- **Wiring (S45):** build `repositories.NewSimulationRepository(forgeFileStore, projectFileStore)` and
  `services.NewSimulationService(services.SimulationDependencies{PhaseService, SpecService, IntentService,
  SimulationRepository, NodeRunner: the S34 `NewNodeRunner(nodeConfig.Command, adapters.NewProcessRunner(), time.Now)`}, services.SimulationSettings{ProjectDirectory: abs(FORGE_PROJECT_DIR),
  StateDirectory: abs(FORGE_DIR), RandomSource: crypto/rand.Reader, NodeCommand: nodeConfig.Command}, logger, time.Now)`; register
  `newSimulateCommand(simulationService)`; add e2e rows T32–T34 (and S27's T50, S35's T39).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | SPEC-NOTES says "compile if needed". Should `forge simulate` compile when `src/main.ts` is missing? | No: exit 5 pointing at `forge build` (D09), so stub bodies are never simulated. |
| Q02 | What should the default fault plan contain? | 429 p 0.2 with Retry-After 30 s, timeout p 0.05 of 20 s, one kill chosen by the seed; no connector filter. |
| Q03 | Is an unrecognised simulated-clock criterion unknown (blocks) or skipped? | `unknown` (fail closed, 05-architecture §8.1); S47/S48 may cover it elsewhere. |
| Q04 | Is a replay-safe repeat in the ledger a duplicate? | Yes (D05). |
| Q05 | How is "every failure notified" observed? | A ledger entry on the notify connector with the failed fire's run id (D08). |
| Q06 | How does a verify block declare a ledger assertion? | `verify.assert` entries starting with `ledger:`; S05 accepts any assert text, S39 must skip these. |
| Q07 | Harness timeout? | 10 minutes, not configurable yet (no env var in 06-contracts §4). |
| Q08 | May `FORGE_DIR` differ from `<project>/.forge`? | No for simulate: exit 2 (D10). |
| Q09 | Where does the window start? | The clock's time cut to the minute (deterministic with a fixed clock). |
| Q10 | How many timeline lines in text mode? | 50, then a pointer to the ledger file; `--json` has all. |
| Q11 | Do verify's L3 runs update `sim/latest.json`? | Yes: the latest simulation is the latest evidence S48/S49 should see. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/requests/... ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
make test-runtime   # S35 harness tests; prints NOT RUN when Node < 22.18
make verify
```

## 11. Research notes
- Oracle over the history, effect-level duplicate check per idempotency key (D05, D06): `.work/S44/research.md` #1.
- One seed, always passed, pure plan builder (R10, R12): `.work/S44/research.md` #2.
- S35's DST/seeded-fault research reused, not repeated: `.work/S44/research.md` #3.
