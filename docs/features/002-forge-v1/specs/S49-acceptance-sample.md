# S49 · Acceptance sample

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 6 · **Depends on:** S19, S21, S35, S40, S44
- **Requirements covered:** REQ-F08
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.4 (00-prd.md:638-639) asks Forge to show the user 5–10 representative outputs and 2 edge cases from the
simulation, and to keep each thumbs-up or thumbs-down with its reason as labeled data that calibrates the judge and
extends the eval set. PRD §8 phase 5 (00-prd.md:409-444) makes "the user accepts the sample" the gate of the
`simulate` phase, and shows the outputs as "On Tue 13:00 it would post: …". Today nothing reads a simulation run:
S35 writes `.forge/sim/<run-id>/ledger.jsonl`, `transcript.jsonl` and `summary.json` (S35 §4.5–4.6), S03 defines the
`simulation_accepted` gate (S03 spec :113), and S19 gives a `Prompter` (06-contracts §5 S19), but no service picks
samples, asks the user, records `acceptance/labels.jsonl` (06-contracts §2 :74) or decides the gate. The code today
has only the `project` domain (06-context; `internal/services/project_service.go:39-49`), so this spec adds the whole
acceptance domain, copying that shape. Without it the deploy gate (S51 needs `simulation_accepted`) can never pass.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `CollectAcceptance` is called with a blank simulation run id THE SYSTEM SHALL load the latest verify report with `ReportRepository.FindLatestReport()` and use `Layers["L3"].Simulation.RunID`. |
| R02 | IF no verify report exists (`fs.ErrNotExist`), or the latest report has no `L3` layer, no `Simulation`, or a blank `RunID`, THEN THE SYSTEM SHALL return `ErrNoSimulationRun` (exit 3) and change nothing; IF loading the report fails otherwise THEN it SHALL return `ErrLoadingAcceptanceInput{What: "verify report"}` (exit 1) keeping the cause. |
| R03 | IF S44's `requests.ValidateSimulationRunID(runID)` refuses the run id (given or from the report) THEN THE SYSTEM SHALL return that `apperrors.ErrInvalidInput{Field: "run_id"}` (exit 2) unchanged before any file is read. |
| R04 | IF the prompter is nil THEN THE SYSTEM SHALL return `apperrors.ErrInvalidInput{Field: "prompter"}` (exit 2) before any file is read. |
| R05 | WHEN the run id is valid THE SYSTEM SHALL read the run with one `SimulationOutputReader.FindOutputs(runID)` call (S44 §4.5, the one reader of S35's files); IF it returns an error matching `fs.ErrNotExist` (no `summary.json`) THEN it SHALL return `ErrSimulationRunNotFound{RunID}` (exit 3). |
| R06 | IF `FindOutputs` returns `*apperrors.ErrSimulationOutputUnreadable` (a file or line that is not a JSON object, or a `schema_version` other than 1) THEN THE SYSTEM SHALL return it unchanged (exit 1); IF the summary's `run_id` differs from the requested one THEN it SHALL return `&apperrors.ErrSimulationOutputUnreadable{File: "sim/<id>/summary.json", Line: 0, Reason: "run_id is <found>"}` (exit 1); in both cases it SHALL change nothing. |
| R07 | IF the summary's `status` is not `completed` THEN THE SYSTEM SHALL return `ErrAcceptanceRunIncomplete{RunID, Status, Message: summary.error}` (exit 6) and change nothing. |
| R08 | WHEN the summary is usable THE SYSTEM SHALL use the ledger and transcript from the same `FindOutputs` result (a missing file is empty, S44), and SHALL read `acceptance/labels.jsonl` (missing = no labels). |
| R09 | IF a labels line is not a valid `AcceptanceLabel` (unknown field, wrong schema version) THEN it SHALL return `ErrAcceptanceLabelsCorrupt{Path, Line}` (exit 1). Nothing is changed. |
| R10 | IF reading any input file fails for another reason THEN THE SYSTEM SHALL return `ErrLoadingAcceptanceInput{What}` (exit 1) keeping the cause. |
| R11 | WHEN representative samples are chosen THE SYSTEM SHALL use every ledger entry in file order as the pool, group the pool into strata by (`node_id`, `connector`, `operation`) in first-seen order, and set the target count to `min(pool size, clamp(stratum count, 5, 10))`. |
| R12 | WHEN the target is shared out THE SYSTEM SHALL give each stratum `target / strata` picks, give one more to the first `target % strata` strata, cap each stratum at its size, and then hand the picks left over one at a time, in stratum order, to strata that still have unpicked entries, until the target is reached. |
| R13 | WHEN `q` picks are taken from a stratum of `n` entries THE SYSTEM SHALL take the entries at positions `(j*n)/q + (seed % (n/q))` for `j = 0…q-1` (integer maths, 0-based, `seed` from `summary.json`), so the same run always gives the same sample and the picks are spread over the window; representatives SHALL be presented in ledger order. |
| R14 | WHEN edge samples are chosen THE SYSTEM SHALL walk these rules in order, take at most one candidate per rule, skip candidates already chosen, and stop at 2 edges: (1) the first `summary.failures` entry (`failed_fire`); (2) the second ledger occurrence of the first key in `summary.ledger.duplicate_keys` (`duplicate_key`); (3) the first ledger entry with a blank `idempotency_key` (`missing_key`); (4) the first ledger entry whose fire had a `fault_injected` or `process_killed` transcript event (`faulted_fire`); (5) the entry with the longest compact payload, earliest on ties (`largest_output`); (6) the entry with the shortest compact payload, earliest on ties (`smallest_output`). |
| R15 | WHEN a transcript event is matched to a ledger entry THE SYSTEM SHALL decode `fire` and `fire_run_id` from the S44 `TranscriptEvent.Data`, map the event's `fire` to the `fire_run_id` of that fire's `fire_started` events and compare it with the entry's `run_id`; an event whose data does not decode SHALL be ignored. |
| R16 | IF no representative and no edge sample can be chosen THEN THE SYSTEM SHALL return `ErrNoAcceptanceSamples{RunID}` (exit 7), ask nothing and change nothing. |
| R17 | WHEN a sample is shown THE SYSTEM SHALL build its "would happen" line: for a ledger entry `<Mon 2006-01-02 15:04 MST> · <node_id> would call <connector>.<operation>: <preview>`; for a failed fire `<time> · fire <n> would fail: <reason>: <message>`; times SHALL be in the summary's `time_zone`, or UTC when that zone cannot be loaded. |
| R18 | WHEN payload or message text is shown or saved THE SYSTEM SHALL first redact it with `services.RedactText(text, secretScanner)`; the preview SHALL be at most 500 characters (runes) of the redacted compact JSON followed by ` … (truncated)` when cut; the saved `output` SHALL be at most 65536 bytes, cut on a rune boundary and followed by ` … (truncated)` when cut. |
| R19 | WHEN samples are ready THE SYSTEM SHALL read `PhaseService.CurrentState()` (its error, for example `ErrProjectNotFound` exit 3, returned unchanged) and, if the `simulate` phase is not `running`, call `PhaseService.StartPhase(simulate)` and return its error unchanged (for example `ErrPhaseOutOfOrder`, exit 5) before asking anything. |
| R20 | WHEN each sample is presented THE SYSTEM SHALL first check `ctx.Err()` (a non-nil error returns `ErrAcceptanceCancelled`, exit 10), then ask the §4.4 verdict question (single choice `pass` / `fail`, no default) and the §4.4 reason question (free text, no default); a blank reason SHALL be refused by the prompter. |
| R21 | WHEN every sample is labeled THE SYSTEM SHALL ask the §4.4 decision question (confirm, default `no`, recommended `yes` only when every verdict is `pass`). |
| R22 | IF the prompter returns an error THEN THE SYSTEM SHALL return that error unchanged, save no label and record no gate; the phase stays `running`. |
| R23 | WHEN the decision is answered THE SYSTEM SHALL write every label of this session in one `AppendFile` call to `acceptance/labels.jsonl` (one compact JSON object and `\n` per label), with `output_id` `ledger:<1-based ledger line>` or `failure:<fire_run_id>` (the S48 output ids), `accepted` true exactly when the verdict is `pass`, `session` one more than the highest session already stored for this run (1 when none), `labeled_at` from the clock and `labeled_by` `user`; IF the append fails THEN it SHALL return `ErrSavingAcceptanceLabels` (exit 1) keeping the cause and record no gate. |
| R24 | WHEN the decision is `yes` THE SYSTEM SHALL call `RecordGate{Gate: simulation_accepted, Decision: approved, DecidedBy: user, Note: "<passed> of <total> samples passed; run <run-id>"}` and then `CompletePhase(simulate)`, returning their errors unchanged, and return the `AcceptanceResult` with `Decision` `approved`. |
| R25 | WHEN the decision is `no` THE SYSTEM SHALL call `RecordGate` with `Decision: rejected` and the same note, then `BlockPhase(simulate, "user rejected simulation <run-id>: <failed> of <total> samples failed")`, and return the `AcceptanceResult` with `Decision` `rejected` together with `ErrSimulationRejected` (exit 7). |
| R26 | THE SYSTEM SHALL log (service only) one info line when samples are chosen (run id, representative count, edge count), one when labels are saved (count, session) and one with the decision; a save failure SHALL be logged at error level before it is returned. Logs SHALL hold no payload or reason text. |
| R27 | WHEN the user runs `forge accept` THE SYSTEM SHALL use `adapters.NewAnswerFilePrompter(file)` when `--answers <file>` is given, else `cli.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout())`, pass `--run` (default empty) and call `CollectAcceptance` once. |
| R28 | WHEN `CollectAcceptance` returns a result THE SYSTEM SHALL print the two result lines of §4.6 to `command.OutOrStdout()`, also when it returns `ErrSimulationRejected`; the command SHALL then return the error so `cli.Execute` prints it once and exits with its code. |
| R29 | IF `adapters.NewAnswerFilePrompter` fails THEN the command SHALL return its error unchanged (for example `ErrAnswerFileNotFound`, exit 3) without calling the service. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Samples come from the simulation's own files (ledger, transcript, summary) in the Forge store; nothing is re-run and nothing leaves the machine. | PRD §8 phase 5 (00-prd.md:438); 06-contracts §2 :73 (S49 reads sim output); 05-architecture §8 (no live writes before deploy) |
| D02 | The default run is the L3 simulation of the latest verify report, so the user accepts the run that verify judged (S44's `sim/latest.json` may name a later stand-alone `forge simulate` run); `--run` overrides it. | S21 spec :154-159 (SimulationResult.RunID), :38-39; S54 R14 (L4 judges the L3 run id); Q03 |
| D03 | Representative picks are stratified by node and operation and spread evenly over time with a seed offset; no random generator is used. | research.md #2 (stratified review beats random); SPEC-NOTES S49 ("deterministic, seeded rules"); PRD §10.4 (5–10 outputs) |
| D04 | Edge cases come from a fixed priority list (failed fire, duplicate key, missing key, faulted fire, largest, smallest), at most one per rule, at most 2. | PRD §10.4 ("2 edge cases"); S35 §4.6 (failures, duplicate_keys); S35 §4.5 (fault events); 00-prd.md:430-436 (example edges) |
| D05 | Verdicts are stored as `pass` / `fail` (shown as "Thumbs up" / "Thumbs down"), the same words as S40's binary criterion verdicts, and a reason is required for every sample. | PRD §10.4 ("thumbs-up or thumbs-down with a reason"); research.md #1 (binary verdict + critique); S40 spec :102-104 |
| D06 | The gate is decided by one final confirm question with default `no`; a thumbs-down does not reject by itself, because the PRD example deploys after a ✖ that tightens the rubric. | PRD 00-prd.md:430-438; 05-architecture §8.1 (fail closed → default no); Q02 |
| D07 | Rejection records the gate as rejected, blocks the phase and exits 7 ("needs a human"), like a rejected must gap. | 06-contracts §3 (exit 7); S37 `ErrMustGapRejected` (REFINEMENTS S37); S03 spec :204 (BlockPhase) |
| D08 | Labels are written all at once after the decision, so a cancelled or broken session leaves no half-labeled run; re-running appends a new `session` and readers use the highest session per run. | 05-architecture.md:117 (JSONL appended); S02 R02-R03 (AppendFile, no partial line); Q04 |
| D09 | Payload, failure messages and reasons are redacted with S13 before they are shown, saved or logged; logs carry counts only. | 05-architecture §8.3; S13 spec :119-125 |
| D10 | Shown text is untrusted data: it goes through the prompter, which replaces control and bidi characters (S19 R15); it is never interpreted. | 05-architecture §8.2; S19 R15 |
| D11 | Labels are not turned into S40 eval cases here: an S40 `EvalCase` needs the node's input, which neither the ledger (payload only) nor the trace (`inputs_hash` only) records. The label keeps everything else a consumer needs. | S40 spec :113-121, :462; S27 spec :110-127, :224-235; Q01 |
| D12 | No request struct: the only free inputs are the run id (checked by a service guard) and the answers path (checked by S19). | 08-workflow.md:72 Owns (no requests file); S37 D16 (same precedent) |
| D13 | Simulation files are read only through S44's exported `repositories.SimulationOutputReader` into S44's models (`SimulationOutputs`, `SimulationSummary`, `LedgerEntry`, `TranscriptEvent`; `Ledger[i]` is line i+1); S49 adds no simulation read type and no second decoder. Its own errors avoid S48's names (`ErrSimulationNotCompleted`) because both live in package `apperrors`. | S44 §4.5 (wave 5: "S48 and S49 reuse it"); CROSS-SPEC.md (S44/S48/S49 one reader); D16 |
| D14 | The terminal prompter and answer-file prompter are chosen in the command, exactly as S37 does. | S37 R27; S19 §4 (`NewAnswerFilePrompter`, `NewTerminalPrompter`) |
| D15 | Each label carries `simulation_run_id`, `output_id` (`ledger:<line>` / `failure:<fire_run_id>`) and `accepted`, so wire-wave-6 can adapt `FindAcceptanceLabels` to S48's `HumanLabelSource.FindHumanLabels(runID) []HumanLabel{OutputID, Accepted}` by filtering one run and its highest session. | S48 spec D10, D11, §4 (:198-206); coordinator note 2026-11-28 |

## 4. Contracts
Refines 06-contracts §5 `AcceptanceService` (S49) and §2 `acceptance/labels.jsonl`. Nothing in 06-contracts is
renamed. New exported names: everything in §4.1–§4.5.

### 4.1 Models — `internal/models/acceptance.go`
```go
package models

// AcceptanceLabelsFile is the Forge-store path of the labels file.
const AcceptanceLabelsFile = "acceptance/labels.jsonl"

// CurrentAcceptanceLabelSchemaVersion is the schema version of one labels line.
const CurrentAcceptanceLabelSchemaVersion = 1

// Sample kinds.
const (
    AcceptanceSampleKindRepresentative = "representative"
    AcceptanceSampleKindEdge           = "edge"
)

// Why an edge sample was chosen (R14 order).
const (
    AcceptanceEdgeReasonFailedFire     = "failed_fire"
    AcceptanceEdgeReasonDuplicateKey   = "duplicate_key"
    AcceptanceEdgeReasonMissingKey     = "missing_key"
    AcceptanceEdgeReasonFaultedFire    = "faulted_fire"
    AcceptanceEdgeReasonLargestOutput  = "largest_output"
    AcceptanceEdgeReasonSmallestOutput = "smallest_output"
)

// Verdicts and decisions.
const (
    AcceptanceVerdictPass    = "pass"
    AcceptanceVerdictFail    = "fail"
    AcceptanceLabeledByUser  = "user"
    AcceptanceDecisionApproved = "approved"
    AcceptanceDecisionRejected = "rejected"
)

// AcceptanceSample is one output shown to the user (not saved as is).
type AcceptanceSample struct {
    ID          string // S01, S02 … in presentation order
    OutputID    string // ledger:<LedgerIndex+1> or failure:<FireRunID> (S48 D11)
    Kind        string
    EdgeReason  string
    LedgerIndex int    // 0-based ledger position; -1 for a failed fire
    Fire        int    // failed fire number; 0 for a ledger entry
    FireRunID   string
    NodeID      string
    Connector   string
    Operation   string
    At          time.Time
    Output      string // redacted compact payload, capped (R18); "" for a failed fire
    Shown       string // the "would happen" line (R17)
}

// AcceptanceLabel is one line of acceptance/labels.jsonl.
type AcceptanceLabel struct {
    SchemaVersion   int       `json:"schema_version"`
    SimulationRunID string    `json:"simulation_run_id"`
    Session         int       `json:"session"`
    Workflow        string    `json:"workflow"`
    WorkflowVersion string    `json:"workflow_version"`
    SampleID        string    `json:"sample_id"`
    OutputID        string    `json:"output_id"` // ledger:<1-based line> | failure:<fire_run_id> (S48 D11)
    Kind            string    `json:"kind"`
    EdgeReason      string    `json:"edge_reason,omitempty"`
    FireRunID       string    `json:"fire_run_id,omitempty"`
    NodeID          string    `json:"node_id,omitempty"`
    Connector       string    `json:"connector,omitempty"`
    Operation       string    `json:"operation,omitempty"`
    At              time.Time `json:"at"`
    Output          string    `json:"output,omitempty"`
    Shown           string    `json:"shown"`
    Verdict         string    `json:"verdict"` // pass | fail
    Accepted        bool      `json:"accepted"` // true exactly when Verdict is pass
    Reason          string    `json:"reason"`  // trimmed, redacted
    LabeledAt       time.Time `json:"labeled_at"`
    LabeledBy       string    `json:"labeled_by"` // user
}

// AcceptanceResult is what CollectAcceptance returns.
type AcceptanceResult struct {
    SimulationRunID     string
    Session             int
    Decision            string // approved | rejected
    RepresentativeCount int
    EdgeCount           int
    PassedCount         int
    FailedCount         int
    LabelsPath          string // AcceptanceLabelsFile
}
```

### 4.2 Labels file — `.forge/acceptance/labels.jsonl` (one line per label, compact, `\n` after each)
```json
{"schema_version":1,"simulation_run_id":"run-20261130T000000-a1b2c3","session":1,"workflow":"x_posting","workflow_version":"v0.1.0","sample_id":"S05","output_id":"ledger:9","kind":"representative","fire_run_id":"run-20261204T130000-77ab01","node_id":"publish","connector":"x","operation":"create_post","at":"2026-12-04T13:00:00Z","output":"{\"text\":\"lol this meme is us on release day\"}","shown":"Fri 2026-12-04 13:00 GMT · publish would call x.create_post: {\"text\":\"lol this meme is us on release day\"}","verdict":"fail","accepted":false,"reason":"off-voice: we never post memes","labeled_at":"2026-11-28T09:00:00Z","labeled_by":"user"}
{"schema_version":1,"simulation_run_id":"run-20261130T000000-a1b2c3","session":1,"workflow":"x_posting","workflow_version":"v0.1.0","sample_id":"S06","output_id":"failure:run-20261202T130000-9a41d2","kind":"edge","edge_reason":"failed_fire","fire_run_id":"run-20261202T130000-9a41d2","at":"2026-12-02T13:00:00Z","shown":"Wed 2026-12-02 13:00 GMT · fire 7 would fail: retry_exhausted: RetryExhaustedError: gave up after 4 attempts","verdict":"pass","accepted":true,"reason":"giving up after retries is right","labeled_at":"2026-11-28T09:00:00Z","labeled_by":"user"}
```
Decoding is strict (unknown fields rejected). `summary.json`, ledger and transcript are decoded by S44's reader, never here.

### 4.3 Repository — `internal/repositories/acceptance_repository.go`
```go
// AcceptanceRepository reads and appends acceptance labels. Nothing else (simulation files: S44 SimulationOutputReader).
type AcceptanceRepository interface {
    FindAcceptanceLabels() ([]models.AcceptanceLabel, error)                        // missing → empty; strict; *AcceptanceDecodeError
    AppendAcceptanceLabels(labels []models.AcceptanceLabel) error                   // one AppendFile call; empty slice → no call
}

// AcceptanceDecodeError marks a file or line that is not valid. Line 0 means the whole file.
type AcceptanceDecodeError struct { Path string; Line int; Err error }
func (decodeError *AcceptanceDecodeError) Error() string // "<path>: line <n>: <err>" or "<path>: <err>"
func (decodeError *AcceptanceDecodeError) Unwrap() error

func NewAcceptanceRepository(forgeFileStore storage.FileStore) AcceptanceRepository
```
The labels file is split on `\n`; one empty piece after the final `\n` is ignored; any other empty or whitespace-only line
is a decode error. A line whose `schema_version` is not 1 is a decode error (`unsupported schema_version <n>`).

### 4.4 Service — `internal/services/acceptance_service.go`, `acceptance_service_guards.go`, `acceptance_sample_selector.go`
```go
// AcceptanceService shows the user a sample of a simulation's outputs and records their labels and the gate.
type AcceptanceService interface {
    CollectAcceptance(ctx context.Context, simulationRunID string, prompter Prompter) (models.AcceptanceResult, error)
}

func NewAcceptanceService(
    phaseService PhaseService,
    reportRepository repositories.ReportRepository,
    simulationOutputReader repositories.SimulationOutputReader, // S44
    acceptanceRepository repositories.AcceptanceRepository,
    secretScanner SecretScanner, // nil → NewSecretScanner() inside RedactText
    logger *slog.Logger,
    currentTime func() time.Time,
) AcceptanceService

// SelectAcceptanceSamples picks representatives (R11-R13) and edges (R14-R15) without redaction or text;
// the service fills Output and Shown. Pure and deterministic.
func SelectAcceptanceSamples(run models.SimulationOutputs) []models.AcceptanceSample

const (
    minimumRepresentativeSamples = 5
    maximumRepresentativeSamples = 10
    maximumEdgeSamples           = 2
    maximumPreviewRunes          = 500
    maximumStoredOutputBytes     = 65536
    truncationSuffix             = " … (truncated)"
)
// Run ids are checked with S44's requests.ValidateSimulationRunID; no second pattern here.
```
`SelectAcceptanceSamples` returns representatives first (ledger order), then edges (rule order), with `ID` already set
(`S01`…). Questions (S19 `models.Question`; every `Slot` equals its `ID` so an answer file key never matches two
questions):

| id | kind | text | options | default | recommended | why |
|---|---|---|---|---|---|---|
| `acceptance.S01.verdict` | single_choice | `S01 (1 of 7, representative): <shown>` (edge: `edge, <edge reason>`) | `pass` "Thumbs up" "this is what I want"; `fail` "Thumbs down" "this is not what I want" | — | — | `Your rating becomes a labeled example that calibrates the judge.` |
| `acceptance.S01.reason` | free_text | `Why? One sentence about S01.` | — | — | — | `The reason tells the judge what to look for.` |
| `acceptance.decision` | confirm | `Accept simulation <run-id> (<passed> of <total> thumbs up) and allow deploy?` | — | `no` | `yes` when all pass, else `no` | `Accepting passes the simulation_accepted gate.` |

Answer file example (S19 format): `{"schema_version":1,"answers":{"acceptance.S01.verdict":"pass","acceptance.S01.reason":"on voice",…,"acceptance.decision":"yes"}}`.

### 4.5 Errors — `internal/apperrors/acceptance_errors.go`
Every error has a `NewErrXxx(…) error` constructor with the fields in table order, `ExitCode()` and `ErrorCode()`;
errors with `Err` have `Unwrap()`. Copies `internal/apperrors/project_errors.go`. Reused: S44
`ErrSimulationOutputUnreadable` (1), `ErrInvalidInput` (2), S03 phase errors, S19 prompter errors.

| error | fields | exit | code | message |
|---|---|---|---|---|
| `ErrNoSimulationRun` | — | 3 | `no_simulation_run` | `no simulation run to accept: the latest verify report has no L3 simulation; run forge verify, or pass --run <run-id>` |
| `ErrSimulationRunNotFound` | `RunID string` | 3 | `simulation_run_not_found` | `simulation run %q not found (no sim/%s/summary.json)` |
| `ErrAcceptanceRunIncomplete` | `RunID, Status, Message string` | 6 | `acceptance_run_incomplete` | `simulation run %q did not complete (status %q): %s; run forge simulate again` |
| `ErrNoAcceptanceSamples` | `RunID string` | 7 | `no_acceptance_samples` | `simulation run %q produced no outputs or failures to review` |
| `ErrLoadingAcceptanceInput` | `What string; Err error` | 1 | `loading_acceptance_input_failed` | `could not read %s: %v` |
| `ErrAcceptanceLabelsCorrupt` | `Path string; Line int; Err error` | 1 | `acceptance_labels_corrupt` | `acceptance labels %s are not valid (line %d): %v` |
| `ErrSavingAcceptanceLabels` | `Err error` | 1 | `saving_acceptance_labels_failed` | `could not save acceptance labels: %v` |
| `ErrSimulationRejected` | `RunID string; PassedCount, TotalCount int` | 7 | `simulation_rejected` | `simulation run %q was not accepted (%d of %d samples passed); fix the workflow and run forge simulate again` |
| `ErrAcceptanceCancelled` | `Err error` | 10 | `acceptance_cancelled` | `acceptance was cancelled: %v` |

### 4.6 Command — `internal/cli/accept_command.go`
```go
// newAcceptCommand builds `forge accept`. The wiring spec registers it.
func newAcceptCommand(acceptanceService services.AcceptanceService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge accept` | none (`cobra.NoArgs`) | `--answers <file>` (S19 answer file), `--run <run-id>` (default: L3 run of the latest verify report) | prompts (terminal only), then `Simulation <run-id> accepted: <passed> of <total> samples thumbs up (<r> representative, <e> edge).` (or `rejected`) and `Labels saved to .forge/acceptance/labels.jsonl (session <n>).` | 0 · 1 (disk, corrupt files) · 2 (bad `--run`, bad answer) · 3 (no run, run missing, answer file missing) · 5 (verify not passed) · 6 (simulation aborted) · 7 (rejected, nothing to review) · 10 (input closed, cancelled) |

The result lines are built by `formatAcceptanceResult(result models.AcceptanceResult) string` inside the command
file; there is no `--json` and no DTO (Q06).

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/acceptance.go | new | model | §4.1 constants and structs | internal/models/project_state.go |
| 2 | internal/apperrors/acceptance_errors.go | new | errors | §4.5 nine errors | internal/apperrors/project_errors.go |
| 3 | internal/repositories/acceptance_repository.go | new | repository | §4.3 labels read (strict JSONL), one AppendFile | internal/repositories/project_repository.go |
| 4 | internal/repositories/acceptance_repository_test.go | new | test | T03–T05 | internal/repositories/project_repository_test.go |
| 5 | internal/services/acceptance_sample_selector.go | new | service | `SelectAcceptanceSamples` + stratify/quota/spread/edge helpers, each ≤ 40 lines | internal/services/project_service.go (style) |
| 6 | internal/services/acceptance_sample_selector_test.go | new | test | T02, T06–T13 (table-driven) | internal/services/project_service_test.go |
| 7 | internal/services/acceptance_service_guards.go | new | service | run id, prompter, summary status, samples-present guards | internal/services/project_service_guards.go |
| 8 | internal/services/acceptance_service.go | new | service | resolve run, load, select, text + redaction, ask, save, gate, log | internal/services/project_service.go |
| 9 | internal/services/acceptance_service_fakes_test.go | new | test | fake PhaseService, fake ReportRepository, scripted prompter, fake scanner | — |
| 10 | internal/services/acceptance_service_test.go | new | test | T01, T14–T30; simulation fixtures written to a memory store and read with the real `repositories.NewSimulationOutputReader` | internal/services/project_service_test.go |
| 11 | internal/cli/accept_command.go | new | cli | §4.6 constructor, prompter choice, result lines | internal/cli/init_command.go; S37 gaps command (prompter choice) |
| 12 | internal/cli/accept_command_test.go | new | test | T31–T35 via `runCommandForTest` | internal/cli/cli_test.go |
| 13 | docs/features/002-forge-v1/built/S49-acceptance-sample.md | new | docs | what was built, test list, deviations | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--run ../../etc` or `--run run-1` | `ErrInvalidInput` field `run_id` (from `ValidateSimulationRunID`), exit 2; no file read |
| E02 | no `--run`, no `reports/` | `ErrNoSimulationRun`, exit 3 |
| E03 | latest report has `L3` with `Simulation: nil` (L3 skipped) | `ErrNoSimulationRun`, exit 3 |
| E04 | `sim/<id>/summary.json` missing | `ErrSimulationRunNotFound`, exit 3 |
| E05 | summary `status: aborted`, `error: "disk full"` | `ErrAcceptanceRunIncomplete` with the message, exit 6; nothing asked, state unchanged |
| E06 | summary `run_id` differs from the folder | S44 `ErrSimulationOutputUnreadable` for `summary.json`, line 0, exit 1 |
| E07 | ledger missing, one failure in summary | pool empty; 0 representatives; 1 edge `failed_fire`; prompts asked |
| E08 | ledger line 3 is `{bad` | S44 `ErrSimulationOutputUnreadable{Line: 3}` returned unchanged, exit 1 |
| E09 | transcript missing | no `faulted_fire` candidate; everything else works |
| E10 | ledger empty and no failures | `ErrNoAcceptanceSamples`, exit 7; no phase change |
| E11 | 3 ledger entries, 1 stratum | target 3 (pool smaller than 5); edges from rules 5/6 find nothing (all chosen) |
| E12 | 15 entries in 2 strata (12 `publish`, 3 `tracker`), seed 42 | target 5; quotas 3 and 2; positions in `publish`: step 4, offset 42 % 4 = 2 → 2, 6, 10; `tracker`: step 1, offset 0 → 0, 2 |
| E13 | 40 entries in 12 strata | target 10; first 10 strata get one each; strata 11–12 get none |
| E14 | stratum with 2 entries gets quota 3 | capped at 2; the spare pick goes to the next stratum with spare entries |
| E15 | seed 0 / seed 4294967295 | offsets `0` / `seed % step`; positions stay inside `[0, n)` |
| E16 | duplicate key `k1` on entries 4 and 9 | edge rule 2 picks entry 9 (the second occurrence) unless already a representative, then rule 3 is tried |
| E17 | payload holds a secret and an ANSI escape | shown and saved text has `[REDACTED]`; the prompter replaces the escape with a space (S19 R15); logs have no payload |
| E18 | payload of 1 MB | preview 500 runes + ` … (truncated)`; saved output ≤ 65536 bytes + suffix, valid UTF-8 |
| E19 | `time_zone` is `Mars/Base` | times shown in UTC (`UTC` abbreviation); no error |
| E20 | answer file lacks `acceptance.S03.reason` | S19 `ErrAnswerMissing` exit 2; no label saved; no gate; phase stays running |
| E21 | terminal input ends at sample 4 | `ErrPromptInputClosed` exit 10; nothing written |
| E22 | context cancelled before sample 2 | `ErrAcceptanceCancelled` exit 10; nothing written |
| E23 | `AppendFile` fails (disk full) | `ErrSavingAcceptanceLabels` exit 1, cause kept, error logged; no gate recorded |
| E24 | labels file has a line with an unknown field | `ErrAcceptanceLabelsCorrupt` exit 1; nothing asked |
| E25 | run already labeled in session 1 | new labels get `session: 2`; old lines untouched |
| E26 | one ✖ and decision `yes` | gate approved, phase completed, exit 0; the ✖ label is saved with its reason |
| E27 | all ✔ and decision `no` | gate rejected, phase blocked, result printed, `ErrSimulationRejected` exit 7 |
| E28 | verify phase not passed | `StartPhase(simulate)` → `ErrPhaseOutOfOrder` exit 5; nothing asked |
| E29 | simulate phase already running | `StartPhase` not called (no extra attempt) |
| E30 | `RecordGate` fails after labels were saved | its error returned; labels stay; re-running appends session 2 (D08) |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R05, R08 | unit | TestCollectAcceptanceReadsTheRunOnlyThroughTheSimulationOutputReader | internal/services/acceptance_service_test.go | S35 fixture files read via `NewSimulationOutputReader`: summary missing → `ErrSimulationRunNotFound` exit 3; ledger missing → E07; sample `OutputID` `ledger:3` is `Ledger[2]`; the acceptance repository is never asked for a `sim/` path |
| T02 | R15 | unit | TestSelectAcceptanceSamplesIgnoresTranscriptEventsWithUndecodableData | internal/services/acceptance_sample_selector_test.go | `fault_injected` with `data: "x"` → no `faulted_fire` edge, no panic |
| T03 | R09 | unit | TestFindAcceptanceLabelsRejectsUnknownFields | internal/repositories/acceptance_repository_test.go | E24; missing file → empty |
| T04 | R23 | unit | TestAppendAcceptanceLabelsWritesOneLinePerLabelInOneCall | internal/repositories/acceptance_repository_test.go | counting store sees one AppendFile; lines decode back equal to §4.2; empty slice → no call |
| T05 | R10, R23 | unit | TestAcceptanceRepositoryReturnsStoreErrorsUnchanged | internal/repositories/acceptance_repository_test.go | `testutil.FailingFileStore` → `errors.Is(err, testutil.ErrDiskFull)` |
| T06 | R11 | unit | TestSelectAcceptanceSamplesSetsTargetFromStrata | internal/services/acceptance_sample_selector_test.go | table: 3 entries/1 stratum → 3 (E11); 30/1 → 5; 7 strata → 7; 12 strata → 10 (E13) |
| T07 | R12 | unit | TestSelectAcceptanceSamplesSharesQuotasAndRedistributesSpare | internal/services/acceptance_sample_selector_test.go | E12 quotas 3+2; E14 cap and hand-over |
| T08 | R13 | unit | TestSelectAcceptanceSamplesSpreadsPicksWithTheSeedOffset | internal/services/acceptance_sample_selector_test.go | E12 exact positions; E15 seeds stay in range; same input twice → equal output |
| T09 | R13 | unit | TestSelectAcceptanceSamplesOrdersRepresentativesByLedgerThenEdges | internal/services/acceptance_sample_selector_test.go | ids S01…; representatives in ledger order, edges after |
| T10 | R14 | unit | TestSelectAcceptanceSamplesPicksEdgesInRuleOrder | internal/services/acceptance_sample_selector_test.go | table: failure first; duplicate key second occurrence (E16); missing key; largest/smallest ties earliest; at most 2; at most one per rule |
| T11 | R14, R15 | unit | TestSelectAcceptanceSamplesFindsFaultedFiresThroughFireStarted | internal/services/acceptance_sample_selector_test.go | `fault_injected{fire:3}` + `fire_started{fire:3, fire_run_id:X}` → entry with run_id X; E09 no transcript → rule skipped |
| T12 | R14 | unit | TestSelectAcceptanceSamplesSkipsEdgeCandidatesAlreadyChosen | internal/services/acceptance_sample_selector_test.go | E11: no edge when every entry is a representative and there are no failures |
| T13 | R16 | unit | TestSelectAcceptanceSamplesReturnsNothingForAnEmptyRun | internal/services/acceptance_sample_selector_test.go | empty ledger + no failures → empty slice (E10 input) |
| T14 | R04 | unit | TestCollectAcceptanceWithNilPrompterReturnsInvalidInput | internal/services/acceptance_service_test.go | field `prompter`, exit 2, no repository call |
| T15 | R03 | unit | TestCollectAcceptanceRejectsMalformedRunIDs | internal/services/acceptance_service_test.go | table E01 (`../../etc`, `run-1`, upper-case hex) → field `run_id`, exit 2, no file read |
| T16 | R01, R02 | unit | TestCollectAcceptanceUsesTheL3RunOfTheLatestReport | internal/services/acceptance_service_test.go | fake report repo with L3 run id → that run's summary read; E02, E03 → `ErrNoSimulationRun` exit 3; other error → `ErrLoadingAcceptanceInput` exit 1 |
| T17 | R05, R06, R07 | unit | TestCollectAcceptanceRefusesMissingCorruptOrAbortedRuns | internal/services/acceptance_service_test.go | table E04 exit 3, E06 exit 1 (S44 error), E05 exit 6 `ErrAcceptanceRunIncomplete` with message; phase fake records no call |
| T18 | R09, R10 | unit | TestCollectAcceptanceMapsDecodeAndReadErrors | internal/services/acceptance_service_test.go | E08 → S44 `ErrSimulationOutputUnreadable{Line:3}` unchanged; E24 → `ErrAcceptanceLabelsCorrupt`; FailingFileStore → `ErrLoadingAcceptanceInput` |
| T19 | R16 | unit | TestCollectAcceptanceWithNothingToReviewReturnsNoSamples | internal/services/acceptance_service_test.go | E10 exit 7; prompter never asked; no StartPhase |
| T20 | R17, R19 | unit | TestCollectAcceptanceShowsWhatWouldHappenInTheRunTimeZone | internal/services/acceptance_service_test.go | Europe/London: `Fri 2026-12-04 13:00 GMT · publish would call x.create_post: {"text":…}`; failure line; E19 UTC fallback |
| T21 | R18 | unit | TestCollectAcceptanceRedactsAndCapsShownAndSavedText | internal/services/acceptance_service_test.go | fake scanner marks `FAKE-SECRET-VALUE` → `[REDACTED]` in shown, output and reason; E18 caps and suffix; saved output valid UTF-8 |
| T22 | R19 | unit | TestCollectAcceptanceStartsTheSimulatePhaseOnlyWhenNotRunning | internal/services/acceptance_service_test.go | pending → StartPhase once; running → none (E29); `ErrPhaseOutOfOrder` returned unchanged, nothing asked (E28) |
| T23 | R20, R21 | unit | TestCollectAcceptanceAsksVerdictReasonAndDecisionQuestions | internal/services/acceptance_service_test.go | scripted prompter sees §4.4 ids, kinds, options, slots = ids, default `no`, recommended `yes`/`no` |
| T24 | R20, R22 | unit | TestCollectAcceptanceStopsWithoutSavingWhenCancelledOrPromptFails | internal/services/acceptance_service_test.go | E21 `ErrPromptInputClosed` unchanged; E20 `ErrAnswerMissing` unchanged; E22 → `ErrAcceptanceCancelled` exit 10; no append, no gate |
| T25 | R23 | unit | TestCollectAcceptanceSavesEveryLabelOfTheSessionOnce | internal/services/acceptance_service_test.go | labels equal §4.2 shape; `output_id` `ledger:9` / `failure:<id>`; `accepted` matches verdict; `labeled_at` = `testutil.FixedTime`; session 1; E25 → session 2 |
| T26 | R23, R26 | unit | TestCollectAcceptanceReturnsSavingErrorWhenAppendFails | internal/services/acceptance_service_test.go | E23 exit 1, cause kept, error logged (captured handler), no RecordGate |
| T27 | R24 | unit | TestCollectAcceptanceApprovesTheGateAndCompletesTheSimulatePhase | internal/services/acceptance_service_test.go | E26: RecordGate approved by user with note `6 of 7 samples passed; run …`, then CompletePhase(simulate); result counts |
| T28 | R25 | unit | TestCollectAcceptanceRejectedReturnsResultAndSimulationRejected | internal/services/acceptance_service_test.go | E27: RecordGate rejected, BlockPhase reason text, result Decision rejected and `ErrSimulationRejected` exit 7 |
| T29 | R24 | unit | TestCollectAcceptanceReturnsGateErrorsUnchangedAfterSaving | internal/services/acceptance_service_test.go | E30: RecordGate error returned; labels already appended |
| T30 | R26 | unit | TestCollectAcceptanceLogsCountsButNoOutputText | internal/services/acceptance_service_test.go | captured log has run id and counts; no payload, reason or secret |
| T31 | R27 | command | TestAcceptCommandUsesTheAnswerFilePrompterWithAnswersFlag | internal/cli/accept_command_test.go | temp answer file; fake service receives `*adapters.AnswerFilePrompter` and `--run` value |
| T32 | R27 | command | TestAcceptCommandUsesTheTerminalPrompterWithoutAnswers | internal/cli/accept_command_test.go | fake service receives `*cli.TerminalPrompter`; blank run id |
| T33 | R28 | command | TestAcceptCommandPrintsTheResultLines | internal/cli/accept_command_test.go | exact two §4.6 lines on stdout, exit 0 |
| T34 | R25, R28 | command | TestAcceptCommandPrintsResultAndExitsSevenWhenRejected | internal/cli/accept_command_test.go | `rejected` line on stdout, error once on stderr, exit 7 |
| T35 | R29 | command | TestAcceptCommandWithMissingAnswerFileExitsNotFound | internal/cli/accept_command_test.go | exit 3, service not called |
| T36 | R01, R23, R24 | e2e (handed to wire-wave-6) | TestAcceptAfterSimulationApprovesTheGate | tests/e2e/wave_06_e2e_test.go (owned by wire-wave-6) | real binary, fixture project with verify report + S35 run dir: `forge accept --answers a.json` exits 0, labels file has 7 lines, `forge status` shows `simulation_accepted` approved |
| T37 | R25 | e2e (handed to wire-wave-6) | TestAcceptRejectedBlocksTheSimulatePhase | tests/e2e/wave_06_e2e_test.go (owned by wire-wave-6) | decision `no` → exit 7, labels saved, `forge status` shows simulate blocked |

## 8. Out of scope
- Running the simulation or choosing its window, faults and seed (S44). Holistic judging and judge–human agreement
  from these labels (S48 reads `acceptance/labels.jsonl`). Deploy and its gate check (S51).
- Turning labels into S40 eval cases (D11, Q01). The mapping a follow-up should use, for review: `id`
  `acceptance-<run-id>-<sample-id>`, `node_id` = the producing node, `category` `golden` (representative) or
  `boundary` (edge), `source` `user_example`, `expectation` `User accepted this output.` or `User rejected this
  output: <reason>`, `input` = the producing node's input (needs the trace to record inputs).
- Showing or reviewing earlier sessions; deleting labels.
- The S48 adapter (wire-wave-6): `FindHumanLabels(runID)` = labels of that run in its highest session, mapped to
  `HumanLabel{OutputID: label.OutputID, Accepted: label.Accepted}` (D15).
- Wiring (wire-wave-6): build `NewAcceptanceRepository(forgeFileStore)`, then `NewAcceptanceService(phaseService,
  reportRepository, simulationOutputReader (S45's simulation repository or `repositories.NewSimulationOutputReader(forgeFileStore)`), acceptanceRepository, services.NewSecretScanner(), logger, clock)`; register
  `newAcceptCommand(acceptanceService)` in `root_command.go`; add e2e rows T36–T37.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | How does a label become an S40 eval case when no file records a node's input? | S49 writes labels only (D11); proposed mapping in §8 for S40/S48 follow-up. |
| Q02 | Does a thumbs-down reject the gate by itself? | No; one final confirm question decides, default `no`, recommended `no` when any sample failed (D06). |
| Q03 | Which run is accepted when `--run` is not given? | The L3 run of the latest verify report (D02); `--run` added as a flag refinement of 06-contracts §1. |
| Q04 | What happens when the same run is labeled again? | A new `session` is appended; readers use the highest session per run (D08). |
| Q05 | Which exit code means "user rejected the simulation"? | 7, like a rejected must gap (D07). |
| Q06 | Should `forge accept` offer `--json`? | No; two text lines, no DTO, because the Owns cell has no DTO or mapper file. |
| Q07 | Should S44's simulation types and acceptance read types be merged? | Yes, resolved in review: S49 reads through S44's `SimulationOutputReader` and models (D13). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/repositories/... ./internal/services/... ./internal/cli/... -run 'Acceptance|Accept'
make test
make verify
```

## 11. Research notes
- Binary pass/fail verdicts with a required reason, as judge-calibration data (see `.work/S49/research.md` #1).
- Stratified, evenly spread representative samples instead of random picks (see `.work/S49/research.md` #2).
