# S79 · Acceptance labels become eval cases

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 12 · **Depends on:** S27, S35, S40, S44, S49, S53
- **Requirements covered:** REQ-C20
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.4 (00-prd.md:639) says the user's thumbs-up or thumbs-down with a reason "becomes labeled data, which calibrates
the judge and extends the eval set". PRD §8 phase 5 (00-prd.md:438, :441) adds that a ✖ such as "off-voice" "becomes a
labeled example that tightens the voice rubric" and that "those ratings become new golden examples". S49 records the labels
in `.forge/acceptance/labels.jsonl` (S49 §4.2), but it could not turn them into S40 eval cases (S49 D11, Q01,
specs/S49-acceptance-sample.md:63, :369): an S40 `EvalCase` needs the node's **input**, and no file records it. The
ledger keeps only the effect payload (S44 §4.1 `LedgerEntry`), and the trace keeps only `inputs_hash`
(S27 §4.4, specs/S27-ts-runtime-effects.md:229). The repo today has only the `project` domain
(`internal/services/project_service.go:24-69`), and nothing reads labels into eval sets.

This spec closes the gap in two steps. First, in simulate mode only, the TypeScript runtime records each node's input
in a judge-only folder the builder cannot read (`.forge/judge/sim-inputs/`). Second, a new Go service maps each label to an S40 eval case of the llm node behind the output. It marks
the case as user-labelled, never duplicates it, keeps held-out cases in the judge-only folder, and is safe to re-run.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `startSpan(details, now)` is called THE SYSTEM SHALL keep `details.inputs` unchanged on the returned `OpenSpan` as `inputs`, and `finishSpan` SHALL copy it onto the returned `Span` as `inputs`. Every other `OpenSpan` and `Span` field SHALL keep its S27 value. |
| R02 | WHEN `appendSpan(path, span)` writes the trace line THE SYSTEM SHALL leave out the `inputs` key, so `trace.jsonl` lines are byte-identical to S27's format in every mode, and `readTrace` never returns `inputs`. |
| R03 | WHEN `appendSpan(path, span)` has appended the trace line, AND `span.status` is not `skipped`, AND `readRunRecord(join(dirname(path), "run.json"))` returns a record whose `mode` is `simulate`, AND `nodeInputsPathForTrace(path)` returns a path (the trace lies at `<forge>/sim/<simulation-run-id>/runs/<fire-run-id>/trace.jsonl`), THE SYSTEM SHALL append one `NodeInputRecord` (§4.1) to `<forge>/judge/sim-inputs/<simulation-run-id>/<fire-run-id>/inputs.jsonl`, creating the folders. In every other case (live mode, no `run.json`, skipped span, a trace path of any other shape) it SHALL write no input file, and it SHALL never write an input file under `<forge>/sim/`. |
| R04 | WHEN a `NodeInputRecord` is built THE SYSTEM SHALL copy `run_id`, `node_id`, `started_at` and `inputs_hash` from the span. It SHALL set `inputs_status` `recorded` with `inputs` when `JSON.stringify(inputs)` gives a string of at most `nodeInputMaxBytes` (65536) UTF-8 bytes. It SHALL set `truncated` with `inputs_bytes` and no `inputs` when the string is longer. It SHALL set `unserializable` with no `inputs` when `JSON.stringify` throws or returns `undefined`. |
| R05 | WHEN `readNodeInputs(path)` is called THE SYSTEM SHALL return the records in file order, return `[]` for a missing file, and throw S27's `TraceError` for a line that is not a JSON object or has a `schema_version` other than 1. |
| R06 | WHEN `SimulationNodeInputReader.FindNodeInputs(simulationRunID, fireRunID)` is called THE SYSTEM SHALL read `judge/sim-inputs/<simulationRunID>/<fireRunID>/inputs.jsonl` from the Forge store and return its records in file order. It SHALL return an empty slice and nil when the file is missing. |
| R07 | IF an inputs line is blank (other than the empty piece after the final `\n`), is not JSON, has an unknown field, or has a `schema_version` other than 1, THEN `FindNodeInputs` SHALL return `*apperrors.ErrSimulationOutputUnreadable{File, Line, Reason}` (exit 1) with the 1-based line. Other read errors SHALL be returned unchanged. |
| R08 | WHEN `ExtendEvalSets` finds no acceptance labels (missing or empty file) THE SYSTEM SHALL return an empty `LabelEvalCaseResult` and nil, read no spec, and write nothing. |
| R09 | IF `FindAcceptanceLabels` returns `*repositories.AcceptanceDecodeError` THEN THE SYSTEM SHALL return `apperrors.ErrAcceptanceLabelsCorrupt{Path, Line}` (S49, exit 1). For any other error it SHALL return `ErrLoadingLabelEvalInputs{What: "acceptance labels"}` (exit 1), keeping the cause. In both cases nothing is written. |
| R10 | WHEN labels are read THE SYSTEM SHALL keep, for each `simulation_run_id`, only the labels of that run's highest `session`, in file order. It SHALL count every label in `LabelsRead` and the kept ones in `LabelsUsed`. |
| R11 | WHEN at least one label is kept THE SYSTEM SHALL load the spec with `SpecService.GetSpec("")` and return its errors unchanged (for example `ErrSpecNotFound`, exit 3), writing nothing. |
| R12 | IF a kept label's `output_id` does not start with `ledger:`, or its `node_id` or `fire_run_id` is blank, THEN THE SYSTEM SHALL skip it with reason `no_output`. IF its `verdict` is not `pass`/`fail`, or its `kind` is not `representative`/`edge`, THEN it SHALL skip it with reason `invalid_label`. |
| R13 | IF `requests.ValidateSimulationRunID` refuses the label's `simulation_run_id` or its `fire_run_id` THEN THE SYSTEM SHALL skip the label with reason `invalid_run_id` and SHALL read no file for it. |
| R14 | WHEN a label passes R12–R13 THE SYSTEM SHALL find the target node as follows. If the label's `node_id` (the producer) is not in the spec, it SHALL skip with `node_not_in_spec`. If the producer's kind is `llm`, the producer is the target. Otherwise it SHALL walk upstream through `in` bindings one level at a time (§4.4). The first level that holds an llm node decides: one llm node there is the target; two or more mean skip `ambiguous_llm_node`; no such level means skip `no_llm_node`. |
| R15 | WHEN the target is known THE SYSTEM SHALL call `FindNodeInputs(label.simulation_run_id, label.fire_run_id)` once per label and keep the records whose `node_id` is the target. It SHALL return a reader error as R07 says, or wrapped as `ErrLoadingLabelEvalInputs{What: "node inputs"}` (exit 1), writing nothing. |
| R16 | IF no record is kept THEN THE SYSTEM SHALL skip the label with `no_recorded_input`. IF the kept records hold more than one distinct `inputs_hash` THEN it SHALL skip with `ambiguous_input`. IF the first kept record's `inputs_status` is not `recorded` THEN it SHALL skip with `input_unavailable`. IF its `inputs` is not a JSON object THEN it SHALL skip with `input_not_object`. |
| R17 | WHEN an input is used THE SYSTEM SHALL decode it with `UseNumber`, replace every string value (not keys) at every depth with `services.RedactText(value, secretScanner)`, and encode it as canonical JSON: keys sorted, no spaces, no HTML escaping, no trailing newline. |
| R18 | WHEN a case is built THE SYSTEM SHALL compute `digest = sha256(targetNodeID + "\n" + canonicalInput)`. It SHALL set `id` to `acceptance-` plus the first 12 lowercase hex characters of the digest, and SHALL mark the case held out exactly when `digest[0] % 4 == 0`. |
| R19 | WHEN a case is built THE SYSTEM SHALL set `schema_version` 1, `node_id` = the target, `category` `golden` for a `representative` label and `boundary` for an `edge` label, `source` `user_example`, `input` = the canonical input, `held_out` per R18, `expectation` per §4.5, and `label` = an `EvalCaseLabel` copied from the label (reason redacted again). |
| R20 | IF two or more kept labels give the same case id THEN THE SYSTEM SHALL keep the one with the latest `labeled_at`, then the higher `session`, then the later file position. It SHALL skip the others with reason `superseded`. |
| R21 | WHEN a target node's cases are merged THE SYSTEM SHALL use the node's `verify.eval_set` as the visible path when it is set, and `evals/<node-id>/cases.jsonl` otherwise. IF the set path is absolute, has a `..` element, or does not end in `.jsonl`, THEN it SHALL return `apperrors.ErrInvalidInput{Field: "nodes.<id>.verify.eval_set"}` (exit 2) and write nothing. |
| R22 | IF the visible eval set file does not exist THEN THE SYSTEM SHALL skip every case of that node with `no_eval_set`. It SHALL not create the file, so S40 still generates the set. IF the visible file or the held-out file returns `*repositories.EvalDecodeError` THEN it SHALL return `apperrors.ErrEvalSetCorrupt{Path, Line, Reason}` (exit 2). For any other read error it SHALL return `ErrLoadingLabelEvalInputs{What: <path>}` (exit 1). In every one of these cases nothing is written. |
| R23 | WHEN a case's id already exists in the node's visible or held-out cases THE SYSTEM SHALL keep the case in the file where it already is and set `held_out` to match that file. If the stored case is equal to the new case (§4.5 equality), the case counts as `Unchanged`. Otherwise the new case replaces it at the same position and counts as `Updated`. |
| R24 | WHEN a case's id is new and an existing case of the node (any id, either file) has the same canonical input THE SYSTEM SHALL skip the label with `duplicate_input` and leave that case untouched. Otherwise it SHALL append the case to the end of the held-out cases when R18 holds it out, else to the visible cases, and count it as `Added` (and `AddedHeldOut` when held out). A held-out case SHALL never be written to the visible file. |
| R25 | IF `ctx.Err()` is not nil when every node is planned and before the first write THEN THE SYSTEM SHALL return `ErrLabelEvalCasesCancelled` (exit 10) and write nothing. |
| R26 | WHEN planning is done THE SYSTEM SHALL write, in spec node order, the visible file with `SaveEvalCases(path, cases)` only when it changed, and then the held-out file with `SaveHeldOutCases(nodeID, cases)` only when it changed. IF a save fails THEN it SHALL log at error level and return `ErrSavingLabelEvalCases{NodeID}` (exit 1), keeping the cause. Files already saved stay saved. |
| R27 | THE SYSTEM SHALL log, in the service only, one info line with the number of distinct simulation runs among the labels, labels read, labels used, added, added held out, updated, unchanged and skipped counts. Logs SHALL hold no input, output, reason or case id text. |
| R28 | WHEN `ExtendEvalSets` succeeds THE SYSTEM SHALL return the counts, one `LabelEvalCaseSkip` per skipped label (run id, sample id, reason) in label file order, and one `LabelEvalCaseNodeChange` per node with at least one added or updated case, in spec node order. |
| R29 | WHEN the user runs `forge eval labels` THE SYSTEM SHALL call `ExtendEvalSets(command.Context())` once and print the §4.7 lines to `command.OutOrStdout()`. The lines SHALL hold counts, node ids, the visible path, run ids, sample ids and skip reasons only, and never a case's input, expectation or id. |
| R30 | WHEN the result has `LabelsRead` 0 THE SYSTEM SHALL print `eval labels: no acceptance labels; nothing to add` and exit 0. |
| R31 | IF `ExtendEvalSets` returns an error THEN the command SHALL print nothing to stdout and return the error unchanged, so `cli.Execute` prints it once and exits with its code. IF `forge eval labels` gets a positional argument THEN Cobra SHALL refuse it (`cobra.NoArgs`, exit 2). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Inputs are recorded by `tracing.ts` because it is the one place every node already passes its inputs (`startSpan(details.inputs)`). The generated `run_workflow.ts` (S34) is not changed. | specs/S27-ts-runtime-effects.md:253; specs/S34-ts-compiler-scaffold.md:366-367; 08-workflow.md:106 Owns (tracing, not S34 templates) |
| D02 | "Simulation only" is decided from data: the `run.json` beside the trace must say `mode: "simulate"`. Live runs and folders without a run record get no input file (fail closed for personal data). | GAP-BRIEF S79 ("sim mode only"); S27 §4.4 `RunRecord.mode`; specs/S34-ts-compiler-scaffold.md:366 (RunRecord written before the first node); 05-architecture.md §8.1 |
| D03 | Inputs go to a separate `inputs.jsonl`, not into trace lines, and live under `.forge/judge/sim-inputs/<run-id>/<fire-run-id>/` (D18), not beside `trace.jsonl`. Trace readers (S48, S51, S55) and the trace format stay unchanged. | S34 D20 (sim state folder = S35 run dir, specs/S34-ts-compiler-scaffold.md:80); S27 R23; D28 ("extend, never rename") |
| D04 | Inputs are stored raw in the local Forge folder. Secrets are redacted in Go when an input is copied into an eval case, as S27 already does for trace outputs. | GAP-BRIEF S79 ("stay local in the forge folder, redacted for secrets (S13)"); specs/S27-ts-runtime-effects.md:517; S13 §4 `RedactText` |
| D05 | Inputs over 65536 bytes or not serialisable are marked (`truncated` / `unserializable`), not stored, which is the same limit as S27's span outputs. | S27 R22 (`spanOutputMaxBytes = 65536`) |
| D06 | The Go reader is a new one-method interface `SimulationNodeInputReader` on S44's repository struct, so the existing `SimulationOutputReader` / `SimulationRepository` interfaces and their test fakes in S44, S48 and S49 do not change. | S44 §4.5; 05-architecture.md §3 (parallel safety); D28 |
| D07 | The labels used per run are the highest session's, like the S48 label source. | S49 D08; specs/S53-wire-wave-6.md:232-243 |
| D08 | Only `ledger:` labels map to cases. A `failure:` label has no node output to evaluate. | S49 §4.1 `OutputID`; S40 §4.1 (`EvalCase.Input` is required) |
| D09 | The case belongs to the nearest llm node upstream of the ledger node, found through `in` bindings. S40 only evaluates `llm` nodes, and the PRD's ✖ on a post tightens the *voice* rubric of the drafting node, not the publishing node. | S40 R03 (specs/S40-llm-node-evals.md:20); PRD 00-prd.md:438; S05 :114, :183 (`publish.in.text: draft.out.text`); Q01 |
| D10 | Labelled cases use S40's existing values: `source` `user_example`, `category` `golden` (representative) or `boundary` (edge). S49 §8's expectation wording is the start of the expectation. A new optional `label` block marks the case as user-labelled and links it to its source label. | S49 §8 (specs/S49-acceptance-sample.md:355-359); S40 §4.1; REQ-C20 ("marked as user-labelled"); research.md R1 (dataset items link back to their source trace) |
| D11 | The case id comes from the node and the redacted canonical input, so the same input labelled again (a new session or a new run) maps to the same case and is never duplicated. | REQ-C20 ("never duplicated", "idempotent re-run"); research.md R1 (dedupe before adding) |
| D12 | The held-out split is a stable hash split with S40's 1-in-4 share, and a stored case is never moved between files. A held-out case can never reach the visible file, and re-runs never reshuffle. | S40 R12, `HeldOutEveryNth = 4` (specs/S40-llm-node-evals.md:30, :284); research.md R2; PRD §10.5 (00-prd.md:645); 05-architecture.md §8.5 |
| D13 | When the visible eval set does not exist yet, the node is skipped. Creating the file would stop S40 from generating its golden and adversarial set (S40 R06/R08), and calling the core here would cost money without being asked. | S40 R06, R08 (specs/S40-llm-node-evals.md:24, :26); Q04 |
| D14 | Everything is read and planned before the first write. Each file is written whole and atomically, and only when it changed. A re-run with no new labels writes nothing. | 05-architecture.md §7 (atomic writes); S40 §4.2 `SaveEvalCases` (`WriteFile`); REQ-C20 (idempotent re-run) |
| D15 | The command is `forge eval labels` (new parent `eval`), built as `newEvalCommand(service)` adding `labels`, like `newClaimsCommand` and `newGapsCommand`. It prints text lines and offers no `--json`, because the Owns cell has no DTO or mapper. | 08-workflow.md:106 Owns (`eval_labels_command*`); S65 §4, S37 §4 constructor pattern; S49 Q06 precedent |
| D16 | Errors this spec adds live in `internal/apperrors/acceptance_labels_eval_cases_errors.go`. It reuses S49's `ErrAcceptanceLabelsCorrupt`, S40's `ErrEvalSetCorrupt`, S44's `ErrSimulationOutputUnreadable` and S02's `ErrInvalidInput` unchanged. | decisions.md D16; `.claude/rules/errors-and-validation.md` |
| D18 | Recorded inputs are held-out material: some become held-out cases (R18). S08 denies `.forge/judge/**` to every profile except the judge but lets the builder read `.forge/sim/**`, so the file goes to `.forge/judge/sim-inputs/` (`sim-inputs` has a hyphen, so it can never be a node id of S40's `judge/<node-id>/` folders) and is never written under `.forge/sim/`. The path is derived from the trace path and written only when its shape matches (fail closed). This is the one write of the simulation runtime outside its run folder (S34 D20 keeps run records and stores inside it; D28 lets S79 change the TS tracing and sim files). No S08 change is needed. | PRD §10.5 (00-prd.md:645, "the builder sees … not … held-out cases"); S08 D06 and §4.4 builder `read_denylist` (specs/S08-agent-profiles-tool-gate.md:54, :248); S40 D02 (held-out under `.forge/judge/<node-id>/`); S05 R10 node id pattern; decisions.md D28; CROSS-SPEC wave 12 (S79 Q07) |
| D17 | String values are redacted after decoding, not in the raw JSON text, so a match can never break JSON quoting, and `UseNumber` keeps large integers exact. | S13 R11 (`RedactText` is idempotent); 05-architecture.md §8.3 |

## 4. Contracts
Refines 06-contracts §1 (new command `forge eval labels`), §2 (new file `judge/sim-inputs/<run-id>/<fire-run-id>/inputs.jsonl`),
S27 §4.4, S40 §4.1, S44 §4.1/§4.5. Nothing is renamed. New exported names are everything below marked *new*.

### 4.1 TypeScript — `internal/assets/typescript/runtime/tracing.ts` (changed)
```ts
// changed: one new field each; every S27 field keeps its meaning
export interface OpenSpan { run_id: string; node_id: string; version: string; inputs_hash: string; started_at: string;
  startedAtMilliseconds: number; inputs: unknown }            // inputs: details.inputs, kept as given (R01)
export interface Span { /* every S27 §4.4 field */ inputs?: unknown }   // in memory only; never written to trace.jsonl (R02)

// new
export type NodeInputStatus = "recorded" | "truncated" | "unserializable";
export interface NodeInputRecord {
  schema_version: 1;
  run_id: string;              // the fire run id (simulation) — same as the span's run_id
  node_id: string;
  started_at: string;          // the span's started_at
  inputs_hash: string;         // the span's inputs_hash (64 lowercase hex)
  inputs_status: NodeInputStatus;
  inputs?: unknown;            // only when inputs_status is "recorded"
  inputs_bytes?: number;       // only when inputs_status is "truncated"
}
export const nodeInputMaxBytes = 65536;
// nodeInputsPathForTrace maps <forge>/sim/<sim-run>/runs/<fire>/trace.jsonl to <forge>/judge/sim-inputs/<sim-run>/<fire>/inputs.jsonl;
// it returns undefined when the parent folders are not named `runs` and `sim` in those places (then nothing is written).
export function nodeInputsPathForTrace(tracePath: string): string | undefined;
export function buildNodeInputRecord(span: Span): NodeInputRecord;               // R04
export function appendNodeInput(path: string, record: NodeInputRecord): void;   // same JSONL append helper as appendSpan
export function readNodeInputs(path: string): NodeInputRecord[];                 // R05
```
`appendSpan(path, span)` order: (1) append `span` without its `inputs` key (S27 R23, unchanged bytes); (2) if
`span.status !== "skipped"`, read `readRunRecord(join(dirname(path), "run.json"))`; (3) if it returns a record with
`mode === "simulate"` and `nodeInputsPathForTrace(path)` is defined, `appendNodeInput(<that path>, buildNodeInputRecord(span))`. Errors from
`readRunRecord` and from the append are thrown as S27 throws trace write errors (nothing is caught and ignored).

`inputs.jsonl` line (simulation `run-20261130T000000-a1b2c3`, fire `run-20261204T130000-77ab01`: `.forge/judge/sim-inputs/run-20261130T000000-a1b2c3/run-20261204T130000-77ab01/inputs.jsonl`):
```json
{"schema_version":1,"run_id":"run-20261204T130000-77ab01","node_id":"draft","started_at":"2026-12-04T13:00:00.000Z","inputs_hash":"4be1c2d09a7f3e5b6c8d1a2f3e4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b","inputs_status":"recorded","inputs":{"row":{"row_id":"r9","text":"Our release-day meme","link":"https://example.com/r9","status":"queued"}}}
{"schema_version":1,"run_id":"run-20261204T130000-77ab01","node_id":"publish","started_at":"2026-12-04T13:00:02.000Z","inputs_hash":"0c9d8e7f6a5b4c3d2e1f0a9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c9d","inputs_status":"recorded","inputs":{"text":"lol this meme is us on release day","link":"https://example.com/r9"}}
{"schema_version":1,"run_id":"run-20261204T130000-77ab01","node_id":"enrich","started_at":"2026-12-04T13:00:01.000Z","inputs_hash":"9e8d7c6b5a4f3e2d1c0b9a8f7e6d5c4b3a2f1e0d9c8b7a6f5e4d3c2b1a0f9e8d","inputs_status":"truncated","inputs_bytes":70211}
```
`internal/assets/typescript/runtime/sim/**`: no production change. A new test (§7 T05) runs `runSimulation` with a fake
workflow that follows S34's `runWorkflowOnce` shape (write `run.json` with `mode: "simulate"`, then
`startSpan → finishSpan → appendSpan(runTracePath(dirname(context.runtime.traceFile), context.runId))`), and proves the input files land
in `.forge/judge/sim-inputs/<run>/<fire>/` and nothing named `inputs.jsonl` is under `.forge/sim/`.

### 4.2 Go models — `internal/models/simulation.go` (changed) and `internal/models/eval_case.go` (changed)
```go
// simulation.go — new
const (
    SimulationNodeInputsFolder    = "judge/sim-inputs" // judge/sim-inputs/<run-id>/<fire-run-id>/ (Forge store; judge-only, D18)
    SimulationNodeInputsFileName  = "inputs.jsonl"
    NodeInputStatusRecorded       = "recorded"
    NodeInputStatusTruncated      = "truncated"
    NodeInputStatusUnserializable = "unserializable"
)

// NodeInputRecord is one line of judge/sim-inputs/<run-id>/<fire-run-id>/inputs.jsonl, written by the TS runtime in simulate mode.
type NodeInputRecord struct {
    SchemaVersion int             `json:"schema_version"`
    RunID         string          `json:"run_id"` // the fire run id
    NodeID        string          `json:"node_id"`
    StartedAt     time.Time       `json:"started_at"`
    InputsHash    string          `json:"inputs_hash"`
    InputsStatus  string          `json:"inputs_status"`
    Inputs        json.RawMessage `json:"inputs,omitempty"`
    InputsBytes   int             `json:"inputs_bytes,omitempty"`
}
```
```go
// eval_case.go — changed: one new optional field on EvalCase
type EvalCase struct {
    // … every S40 §4.1 field unchanged …
    Label *EvalCaseLabel `json:"label,omitempty"` // set only on cases made from acceptance labels (S79)
}

// eval_case.go — new
const AcceptanceEvalCaseIDPrefix = "acceptance-"

// EvalCaseLabel links a case made from a user's acceptance label back to that label.
type EvalCaseLabel struct {
    SimulationRunID string    `json:"simulation_run_id"`
    Session         int       `json:"session"`
    SampleID        string    `json:"sample_id"`
    OutputID        string    `json:"output_id"`        // ledger:<line>
    FireRunID       string    `json:"fire_run_id"`
    ProducerNodeID  string    `json:"producer_node_id"` // the ledger node, e.g. publish
    Verdict         string    `json:"verdict"`          // pass | fail
    Reason          string    `json:"reason"`           // redacted
    LabeledAt       time.Time `json:"labeled_at"`
}

// Why a label did not become a case.
const (
    LabelSkipNoOutput          = "no_output"
    LabelSkipInvalidLabel      = "invalid_label"
    LabelSkipInvalidRunID      = "invalid_run_id"
    LabelSkipNodeNotInSpec     = "node_not_in_spec"
    LabelSkipNoLLMNode         = "no_llm_node"
    LabelSkipAmbiguousLLMNode  = "ambiguous_llm_node"
    LabelSkipNoRecordedInput   = "no_recorded_input"
    LabelSkipAmbiguousInput    = "ambiguous_input"
    LabelSkipInputUnavailable  = "input_unavailable"
    LabelSkipInputNotObject    = "input_not_object"
    LabelSkipSuperseded        = "superseded"
    LabelSkipNoEvalSet         = "no_eval_set"
    LabelSkipDuplicateInput    = "duplicate_input"
)

// LabelEvalCaseSkip is one label that did not become a case.
type LabelEvalCaseSkip struct {
    SimulationRunID string
    SampleID        string
    Reason          string
}

// LabelEvalCaseNodeChange counts what changed in one node's eval set.
type LabelEvalCaseNodeChange struct {
    NodeID         string
    VisiblePath    string // project-store path, e.g. evals/draft/cases.jsonl
    VisibleAdded   int
    VisibleUpdated int
    HeldOutAdded   int
    HeldOutUpdated int
}

// LabelEvalCaseResult is what ExtendEvalSets returns.
type LabelEvalCaseResult struct {
    LabelsRead   int
    LabelsUsed   int // labels of each run's highest session
    Added        int
    AddedHeldOut int // part of Added
    Updated      int
    Unchanged    int
    Skipped      []LabelEvalCaseSkip
    Nodes        []LabelEvalCaseNodeChange
}
```
Labelled case line (visible `evals/draft/cases.jsonl`, appended after S40's cases; one line):
```json
{"schema_version":1,"id":"acceptance-5c1e0b7a92d4","node_id":"draft","category":"golden","source":"user_example","input":{"row":{"link":"https://example.com/r9","row_id":"r9","status":"queued","text":"Our release-day meme"}},"expectation":"User rejected this output: off-voice: we never post memes\nOutput shown: {\"text\":\"lol this meme is us on release day\"}","label":{"simulation_run_id":"run-20261130T000000-a1b2c3","session":1,"sample_id":"S05","output_id":"ledger:9","fire_run_id":"run-20261204T130000-77ab01","producer_node_id":"publish","verdict":"fail","reason":"off-voice: we never post memes","labeled_at":"2026-11-28T09:00:00Z"}}
```
A held-out labelled case has the same shape with `"held_out":true` and lives only in `.forge/judge/draft/held_out.jsonl`.

### 4.3 Repositories
```go
// internal/repositories/simulation_repository.go — new (the S44 struct implements it too)
// SimulationNodeInputReader reads the node inputs the TS runtime recorded during a simulation.
type SimulationNodeInputReader interface {
    // FindNodeInputs reads judge/sim-inputs/<simulationRunID>/<fireRunID>/inputs.jsonl. Missing file → empty, nil.
    // Bad line → *apperrors.ErrSimulationOutputUnreadable{File, Line, Reason}. Ids are not validated here (callers do).
    FindNodeInputs(simulationRunID string, fireRunID string) ([]models.NodeInputRecord, error)
}
// NewSimulationNodeInputReader reads only the .forge store.
func NewSimulationNodeInputReader(forgeFileStore storage.FileStore) SimulationNodeInputReader
```
Line rules are S44's JSONL rules (specs/S44-l3-simulation-service.md:395-396): split on `\n`, ignore the one empty piece
after the final `\n`, decode each line strictly (`DisallowUnknownFields`), and require `schema_version` 1. `File` is the
Forge-relative path. `SimulationOutputReader`, `SimulationRepository` and their constructors are unchanged.

`internal/repositories/eval_repository.go`: no signature change. Strict decoding now accepts the `label` field because
it is part of `EvalCase`. `SaveEvalCases` / `SaveHeldOutCases` write it with `omitempty`, so S40 cases without a label
are written byte for byte as before.

### 4.4 Service — `internal/services/label_eval_case_service.go` (+ `_guards.go`, `_mapping.go`, `_merge.go`)
```go
// LabelEvalCaseService turns the user's acceptance labels into eval cases of the llm node behind each output.
type LabelEvalCaseService interface {
    ExtendEvalSets(ctx context.Context) (models.LabelEvalCaseResult, error)
}

func NewLabelEvalCaseService(
    specService SpecService,                                     // S05
    acceptanceRepository repositories.AcceptanceRepository,     // S49
    nodeInputReader repositories.SimulationNodeInputReader,     // §4.3
    evalRepository repositories.EvalRepository,                 // S40
    secretScanner SecretScanner,                                 // S13; nil → NewSecretScanner() inside RedactText
    logger *slog.Logger,
) LabelEvalCaseService

const (
    acceptanceCaseIDHexLength    = 12
    labelHeldOutModulus          = 4 // same share as S40 HeldOutEveryNth
    maximumExpectationTextRunes  = 500
    expectationTruncationSuffix  = " … (truncated)"
    defaultEvalSetFolder         = "evals"
    defaultEvalSetFileName       = "cases.jsonl"
)
```
File split (each function ≤ 40 lines, ≤ 2 nesting levels):
- `label_eval_case_service.go`: interface, constructor, `ExtendEvalSets` (read labels → newest sessions → spec → plan each
  label → pick winners → merge per node → cancel check → write → log → result).
- `label_eval_case_service_guards.go`: `guardLabelUsable(label) string` (R12–R13, returns a skip reason or ""),
  `evalSetPathForNode(node models.SpecNode) (string, error)` (R21).
- `label_eval_case_service_mapping.go`: `findTargetLLMNode(spec, producerID) (string, string)` (target, skip reason),
  `pickNodeInput(records, targetID) (json.RawMessage, string)` (R16), `redactJSONStrings(value any, scanner) any`,
  `canonicalJSON(raw json.RawMessage, scanner) ([]byte, error)` (R17), `acceptanceCaseIdentity(nodeID, canonical) (string, bool)` (R18),
  `buildExpectation(label) string` (§4.5), `buildLabelledCase(...) models.EvalCase` (R19).
- `label_eval_case_service_merge.go`: `pickWinningCases` (R20), `mergeNodeCases` (R23–R24), `casesEqual` (§4.5).

Upstream walk (R14): `level = [producer]`, `visited = {producer}`. Repeat: `next` = for each node in `level`, for each
`in` key in sorted order, the binding's node id (the text before the first `.out`), when it is in the spec and not yet
visited, in first-seen order. If `next` is empty → `no_llm_node`. Let `llms` = nodes in `next` with kind `llm`: exactly
one → target; more → `ambiguous_llm_node`; none → `level = next` and repeat. Example (`x_posting_valid.yaml`):
`publish.in = {text: draft.out.text, link: draft.out.link}` → level 1 = [`draft`] (kind llm) → target `draft`.

### 4.5 Expectation and equality
- `expectation` = `User accepted this output: <reason>` (verdict `pass`) or `User rejected this output: <reason>` (verdict
  `fail`), where `<reason>` is `RedactText(label.Reason)` cut to 500 runes. When `label.Output` is not blank, it is followed by
  `\nOutput shown: <RedactText(label.Output) cut to 500 runes>`. A cut text ends with ` … (truncated)`.
- `EvalCaseLabel.Reason` = `RedactText(label.Reason)` (not cut). `LabeledAt`, `Session`, `SampleID`, `OutputID`, `FireRunID`,
  `Verdict` are copied. `ProducerNodeID` = `label.NodeID`.
- Equality (R23): two cases are equal when `json.Marshal` of both gives the same bytes after each one's `Input` is replaced
  by its canonical form (R17 encoding without redaction for the stored case).
- Duplicate input (R24): an existing case's canonical input (R17 encoding, no redaction) equals the new canonical input.

### 4.6 Errors — `internal/apperrors/acceptance_labels_eval_cases_errors.go` (copies `internal/apperrors/project_errors.go`)
| error | fields | exit | code | message |
|---|---|---|---|---|
| `ErrLoadingLabelEvalInputs` | What, Err | 1 | `label_eval_load_failed` | `could not read <what> for labelled eval cases: <cause>` |
| `ErrSavingLabelEvalCases` | NodeID, Err | 1 | `label_eval_save_failed` | `could not save eval cases of node "<id>": <cause>` |
| `ErrLabelEvalCasesCancelled` | Err | 10 | `label_eval_cancelled` | `adding labelled eval cases was cancelled` |
Each has `Error`, `ExitCode`, `ErrorCode`, and `Unwrap` (returns `Err`). Reused unchanged: `ErrAcceptanceLabelsCorrupt`
(S49, exit 1), `ErrEvalSetCorrupt` (S40, exit 2), `ErrSimulationOutputUnreadable` (S44, exit 1), `ErrInvalidInput` (S02,
exit 2), S05 spec errors (`ErrSpecNotFound` exit 3, `ErrLoadingSpec` exit 1, `ErrSpecMalformed`).

### 4.7 Command — `internal/cli/eval_labels_command.go`
```go
// newEvalCommand groups eval sub-commands; it adds "labels".
func newEvalCommand(labelEvalCaseService services.LabelEvalCaseService) *cobra.Command      // Use: "eval"
// newEvalLabelsCommand turns acceptance labels into eval cases.
func newEvalLabelsCommand(labelEvalCaseService services.LabelEvalCaseService) *cobra.Command // Use: "labels", Args: cobra.NoArgs
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge eval labels` | none | none | lines below | 0, 1, 2, 3, 10 |

Output on success (one summary line, then one line per changed node, then one line per skip):
```
eval labels: 7 labels read, 7 used · 2 added (1 held out) · 1 updated · 1 unchanged · 3 skipped
  draft: evals/draft/cases.jsonl +1 visible, 0 visible updated, +1 held out, 1 held out updated
  skipped run-20261130T000000-a1b2c3 S06: no_output
  skipped run-20261130T000000-a1b2c3 S07: duplicate_input
  skipped run-20261130T000000-a1b2c3 S02: superseded
```
With no labels: `eval labels: no acceptance labels; nothing to add`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/assets/typescript/runtime/tracing.ts | changed | asset (TS) | §4.1: `inputs` on OpenSpan/Span, input record, `appendSpan` steps | S27 `appendSpan` / R22 marker helper in the same file |
| 2 | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | new | test (TS) | T01–T04 | S27 `tracing.test.ts` |
| 3 | internal/assets/typescript/runtime/tracing.test.ts | changed only if needed | test (TS) | where an S27 test compares a whole `OpenSpan` or `Span` with `deepStrictEqual`, add the `inputs` key to the expected value (D28); nothing else | — |
| 4 | internal/assets/typescript/runtime/sim/node_inputs.test.ts | new | test (TS) | T05 | S35 `sim/*.test.ts` |
| 5 | internal/models/simulation.go | changed | model | §4.2 constants + `NodeInputRecord` | internal/models/project_state.go |
| 6 | internal/models/eval_case.go | changed | model | `EvalCase.Label`, `EvalCaseLabel`, skip reasons, result types | internal/models/project_state.go |
| 7 | internal/apperrors/acceptance_labels_eval_cases_errors.go | new | errors | §4.6 | internal/apperrors/project_errors.go |
| 8 | internal/repositories/simulation_repository.go | changed | repository | `SimulationNodeInputReader`, `FindNodeInputs`, constructor | internal/repositories/project_repository.go |
| 9 | internal/repositories/simulation_repository_test.go, eval_repository_test.go | changed | test | T06–T08 | internal/repositories/project_repository_test.go |
| 10 | internal/services/label_eval_case_service_mapping.go, label_eval_case_service_guards.go | new | service | R12–R19, R21 helpers | internal/services/project_service_guards.go |
| 11 | internal/services/label_eval_case_service_merge.go | new | service | R20, R23, R24 | internal/services/project_service.go |
| 12 | internal/services/label_eval_case_service.go | new | service | R08–R11, R15, R22, R25–R28 | internal/services/project_service.go |
| 13 | internal/services/label_eval_case_service_test.go, label_eval_case_service_mapping_test.go | new | test | T09–T33 | internal/services/project_service_test.go |
| 14 | internal/cli/eval_labels_command.go | new | cli | §4.7 | internal/cli/init_command.go (constructor takes the service interface) |
| 15 | internal/cli/eval_labels_command_test.go | new | test | T34–T37 via `runCommandForTest` (S02) | internal/cli/cli_test.go |
| 16 | docs/features/002-forge-v1/built/S79-acceptance-labels-eval-cases.md | new | docs | what was built | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | no `acceptance/labels.jsonl` | exit 0, `eval labels: no acceptance labels; nothing to add`; spec not read; no write |
| E02 | labels line 3 is `{bad` | `ErrAcceptanceLabelsCorrupt{Path: "acceptance/labels.jsonl", Line: 3}`, exit 1; no write |
| E03 | labels exist, no `spec.yaml` | `ErrSpecNotFound`, exit 3; no write |
| E04 | label `output_id` `failure:run-…` (failed fire) | skip `no_output` |
| E05 | label `fire_run_id` `../../etc` | skip `invalid_run_id`; `FindNodeInputs` not called |
| E06 | label producer `post_v1` no longer in the spec | skip `node_not_in_spec` |
| E07 | producer `publish` (action), `in` from `draft` (llm) | target `draft` |
| E08 | producer `merge` with `in` from llm nodes `a` and `b` on the same level | skip `ambiguous_llm_node` |
| E09 | producer whose upstream has no llm node (only a trigger/transform) | skip `no_llm_node` |
| E10 | simulation run made before this spec (no `inputs.jsonl`) | skip `no_recorded_input` |
| E11 | two `draft` records in one fire with different hashes (fan-out); or with the same hash (attempt 2 after a kill) | `ambiguous_input`; same hash → first record used |
| E12 | `draft` record `truncated` or `unserializable` | skip `input_unavailable` |
| E13 | `inputs.jsonl` line 2 has `"schema_version":2` | `ErrSimulationOutputUnreadable{File: "judge/sim-inputs/<run>/<fire>/inputs.jsonl", Line: 2}`, exit 1; no write |
| E14 | input `{"token":"sk-ant-api03-…","count":12345678901234567890}` | case input has `"token":"[REDACTED]"`, the integer is kept exactly, JSON stays valid |
| E15 | `evals/draft/cases.jsonl` does not exist | skip `no_eval_set`; the file is not created |
| E16 | `draft.verify.eval_set: ../x.jsonl` | `ErrInvalidInput{Field: "nodes.draft.verify.eval_set"}`, exit 2; no write |
| E17 | visible eval set line 4 is not JSON | `ErrEvalSetCorrupt{Path, Line: 4}`, exit 2; no write |
| E18 | `forge eval labels` run twice with the same labels | second run: 0 added, 0 updated, all unchanged; no `WriteFile` call; files byte-identical |
| E19 | session 2 of the same run flips S05 from `fail` to `pass` | same case id updated in place in its file; `Updated` 1; no new line |
| E20 | the same `draft` input labelled in two runs | one case; the newest `labeled_at` wins; the other `superseded` |
| E21 | an S40 golden case already has the exact same input | skip `duplicate_input`; golden case untouched |
| E22 | new case whose digest says held out | appended only to `.forge/judge/draft/held_out.jsonl` with `held_out: true`; visible file unchanged; stdout shows counts only |
| E23 | a labelled case whose digest says visible was moved by hand into `held_out.jsonl`, and a newer label updates it | the update is written in `held_out.jsonl` with `held_out: true`; the case is never moved back to the visible file |
| E24 | saving `draft`'s visible file fails (disk full) | error logged, `ErrSavingLabelEvalCases{NodeID: "draft"}` exit 1; earlier nodes' files stay saved; a re-run finishes the rest |
| E25 | context cancelled before writing | `ErrLabelEvalCasesCancelled`, exit 10; no write |
| E26 | unicode reason `trop formel — 😕` 700 runes long | expectation keeps the unicode without `\u` HTML escapes and is cut to 500 runes + ` … (truncated)`; `label.reason` is kept whole |
| E27 | live run (`run.json` `mode: "live"`) | no `inputs.jsonl`; trace line unchanged |
| E28 | span appended in a folder with no `run.json` (S40 `--eval-node` runs) | no `inputs.jsonl` |
| E29 | `skipped` span in a simulation | no input record for it |
| E36 | `run.json` says `simulate` but the trace is not at `<forge>/sim/<run>/runs/<fire>/trace.jsonl` | no input file anywhere (fail closed); trace line unchanged |
| E37 | the builder agent reads or greps the recorded inputs during a later fix loop | denied `read_denied` by S08's builder `read_denylist` (`.forge/judge/**`); held-out inputs stay hidden (D18) |
| E30 | inputs of 70 211 bytes | record `truncated`, `inputs_bytes` 70211, no `inputs` |
| E31 | inputs holding a `BigInt` or a cycle | record `unserializable`, no `inputs`; the span is still appended |
| E32 | simulated span | `trace.jsonl` line has no `inputs` key |
| E33 | label verdict `maybe`, or kind `other` | skip `invalid_label` |
| E34 | labels of session 1 and session 2 for one run | only session 2 labels used; `LabelsUsed` counts them |
| E35 | label reason holds a secret S49's scanner missed but today's catches | redacted again in `expectation` and `label.reason` |

## 7. Test plan (TDD order)
Go tests use `storage.NewMemoryFileStore()`, `testutil.DiscardLogger()` (or a captured `slog` text handler for T31),
`testutil.FailingFileStore` or a small failing store in the test file, real repositories, and a real S05 spec service
(`services.NewSpecService(repositories.NewSpecRepository(store), logger)`) on `testutil.NewMemoryStoreWithSpec` with
`x_posting_valid.yaml`, as S40 §7 does (specs/S40-llm-node-evals.md:453). Spec variants for E08/E09 are small YAML strings in
the test file. Labels are written with S49's `AcceptanceRepository.AppendAcceptanceLabels`. TS tests use only `node:test`,
`node:assert/strict`, `node:fs`, `node:path`, `node:os`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | unit (TS) | startSpan keeps inputs and appendSpan leaves them out of the trace | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | `open.inputs` and `span.inputs` are the given object; trace line has no `inputs` (E32); `readTrace` returns no `inputs` |
| T02 | R03 | unit (TS) | appendSpan records inputs only in simulate mode | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | table: run.json `simulate` → one record in `judge/sim-inputs/<run>/<fire>/inputs.jsonl` and none beside the trace; trace path of another shape (E36) → no file; `live` (E27), no run.json (E28), `skipped` span (E29) → no `inputs.jsonl` |
| T03 | R04 | unit (TS) | buildNodeInputRecord marks large and unserializable inputs | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | 65 536 bytes → recorded; 70 211 → truncated with bytes (E30); BigInt, cycle, undefined → unserializable (E31); hash and ids copied |
| T04 | R05 | unit (TS) | readNodeInputs reads records and refuses bad lines | internal/assets/typescript/runtime/tracing_node_inputs.test.ts | file order; missing → []; `{bad` and `schema_version` 2 → TraceError |
| T05 | R03 | unit (TS) | a simulation writes node inputs to the judge-only folder | internal/assets/typescript/runtime/sim/node_inputs.test.ts | `runSimulation` with a fake S34-shaped workflow under a temp `<project>/.forge`: `.forge/judge/sim-inputs/<run>/<fire>/inputs.jsonl` has one record per node per fire; no `inputs.jsonl` anywhere under `.forge/sim/`; ledger and summary unchanged |
| T06 | R06 | unit | TestFindNodeInputsReadsRecordsInFileOrder | internal/repositories/simulation_repository_test.go | path `judge/sim-inputs/<run>/<fire>/inputs.jsonl`; order; missing → empty, nil |
| T07 | R07 | unit | TestFindNodeInputsRejectsBadLines | internal/repositories/simulation_repository_test.go | table: `{bad`, blank middle line, unknown field, version 2 → `ErrSimulationOutputUnreadable` with line (E13); storage error returned unchanged |
| T08 | R19, R24 | unit | TestEvalRepositoryRoundTripsTheLabelBlock | internal/repositories/eval_repository_test.go | visible and held-out lines with `label` round-trip; a case without a label is written byte for byte as before |
| T09 | R17 | unit | TestCanonicalJSONRedactsStringValuesAndKeepsNumbers | internal/services/label_eval_case_service_mapping_test.go | E14: sorted keys, `[REDACTED]`, big integer exact, unicode not escaped, keys not redacted |
| T10 | R18 | unit | TestAcceptanceCaseIdentityIsStableAndSplitsOneInFour | internal/services/label_eval_case_service_mapping_test.go | fixed input → fixed id and held-out flag; over 400 generated inputs the held-out share is between 15% and 35%; ids 12 hex |
| T11 | R14 | unit | TestFindTargetLLMNodeWalksInBindingsUpstream | internal/services/label_eval_case_service_mapping_test.go | table: llm producer → itself; publish → draft (E07); two llms same level → ambiguous (E08); none → no_llm_node (E09); a cycle ends |
| T12 | R16 | unit | TestPickNodeInputSkipsMissingAmbiguousAndUnavailableInputs | internal/services/label_eval_case_service_mapping_test.go | table: none, two hashes, same hash twice (E11), truncated, unserializable (E12), array input |
| T13 | R19 | unit | TestBuildLabelledCaseSetsCategorySourceExpectationAndLabel | internal/services/label_eval_case_service_mapping_test.go | representative → golden, edge → boundary; `user_example`; both expectation forms; 500-rune cut (E26); reason redacted again (E35) |
| T14 | R08 | unit | TestExtendEvalSetsWithoutLabelsDoesNothing | internal/services/label_eval_case_service_test.go | E01: empty result; spec store without spec.yaml is never read; no file written |
| T15 | R09 | unit | TestExtendEvalSetsWithCorruptLabelsReturnsLabelsCorrupt | internal/services/label_eval_case_service_test.go | E02 exit 1; failing store → `ErrLoadingLabelEvalInputs` exit 1 |
| T16 | R10 | unit | TestExtendEvalSetsUsesOnlyTheNewestSessionOfEachRun | internal/services/label_eval_case_service_test.go | E34: counts `LabelsRead`/`LabelsUsed`; session-1 labels make no case |
| T17 | R11 | unit | TestExtendEvalSetsReturnsSpecErrorsUnchanged | internal/services/label_eval_case_service_test.go | E03 `ErrSpecNotFound` exit 3; nothing written |
| T18 | R12, R13 | unit | TestExtendEvalSetsSkipsUnusableLabels | internal/services/label_eval_case_service_test.go | table: failure label (E04), blank node, bad verdict/kind (E33), bad run id and fire id (E05, reader fake counts zero calls) |
| T19 | R14 | unit | TestExtendEvalSetsSkipsLabelsWhoseNodeIsGoneOrHasNoLLMNode | internal/services/label_eval_case_service_test.go | E06 `node_not_in_spec`; E09 `no_llm_node` |
| T20 | R15 | unit | TestExtendEvalSetsReturnsNodeInputReadErrors | internal/services/label_eval_case_service_test.go | E13 unreadable returned unchanged; storage error → `ErrLoadingLabelEvalInputs{What: "node inputs"}`; nothing written |
| T21 | R16 | unit | TestExtendEvalSetsSkipsLabelsWithoutARecordedInput | internal/services/label_eval_case_service_test.go | E10 `no_recorded_input` |
| T22 | R17, R18, R19, R24 | unit | TestExtendEvalSetsAddsARejectedOutputAsAVisibleCaseOfTheDraftNode | internal/services/label_eval_case_service_test.go | the §4.2 example: one line appended after the existing cases of `evals/draft/cases.jsonl`, exact JSON |
| T23 | R24 | unit | TestExtendEvalSetsKeepsHeldOutCasesOutOfTheVisibleFile | internal/services/label_eval_case_service_test.go | E22: an input whose digest is held out lands only in `judge/draft/held_out.jsonl`; visible file bytes unchanged |
| T24 | R23 | unit | TestExtendEvalSetsTwiceWritesNothingTheSecondTime | internal/services/label_eval_case_service_test.go | E18: counting store sees zero `WriteFile` calls; bytes identical; `Unchanged` = cases |
| T25 | R23 | unit | TestExtendEvalSetsUpdatesACaseInPlaceWhenANewerSessionChangesTheVerdict | internal/services/label_eval_case_service_test.go | E19: same id, same position, same file; held-out case stays held out (E23) |
| T26 | R20 | unit | TestExtendEvalSetsKeepsTheNewestLabelForTheSameInput | internal/services/label_eval_case_service_test.go | E20: winner by `labeled_at`, then session, then position; loser `superseded` |
| T27 | R24 | unit | TestExtendEvalSetsSkipsAnInputThatAnExistingCaseAlreadyHas | internal/services/label_eval_case_service_test.go | E21 `duplicate_input`; golden line untouched |
| T28 | R21, R22 | unit | TestExtendEvalSetsHandlesMissingInvalidAndCorruptEvalSets | internal/services/label_eval_case_service_test.go | E15 `no_eval_set` and file not created; E16 exit 2; E17 `ErrEvalSetCorrupt` exit 2; custom `verify.eval_set` path used |
| T29 | R25 | unit | TestExtendEvalSetsWithCancelledContextWritesNothing | internal/services/label_eval_case_service_test.go | E25 exit 10 |
| T30 | R26 | unit | TestExtendEvalSetsReturnsSavingErrorWhenTheEvalSetCannotBeWritten | internal/services/label_eval_case_service_test.go | E24: store failing on `WriteFile` → `ErrSavingLabelEvalCases{NodeID: "draft"}` exit 1, cause kept |
| T31 | R27 | unit | TestExtendEvalSetsLogsCountsButNoText | internal/services/label_eval_case_service_test.go | captured log has the counts; no input, reason, output or case id |
| T32 | R28 | unit | TestExtendEvalSetsReportsSkipsAndNodeChangesInOrder | internal/services/label_eval_case_service_test.go | skips in label order; node changes in spec order; only changed nodes |
| T33 | R22 | unit | TestExtendEvalSetsReturnsLoadingErrorWhenTheEvalSetCannotBeRead | internal/services/label_eval_case_service_test.go | a store failing on `ReadFile` for the eval set → `ErrLoadingLabelEvalInputs{What: path}` exit 1 |
| T33a | R03, R06 (D18) | unit | TestBuilderProfileCannotReadRecordedNodeInputs | internal/services/label_eval_case_service_test.go | S08's real embedded builder profile through `NewToolGateService` (as S08 T23): `Read` and `Grep` of `.forge/judge/sim-inputs/<run>/<fire>/inputs.jsonl` → deny `read_denied` (E37); the path is built from `models.SimulationNodeInputsFolder`, so moving the file out of `judge/` fails this test |
| T34 | R29 | command | TestEvalLabelsCommandPrintsCountsNodeLinesAndSkips | internal/cli/eval_labels_command_test.go | fake service result → exact §4.7 lines; no case id or input text |
| T35 | R30 | command | TestEvalLabelsCommandWithoutLabelsPrintsNothingToAdd | internal/cli/eval_labels_command_test.go | exact line, exit 0 |
| T36 | R31 | command | TestEvalLabelsCommandReturnsServiceErrorsWithTheirExitCode | internal/cli/eval_labels_command_test.go | table: `ErrEvalSetCorrupt` → exit 2, `ErrLabelEvalCasesCancelled` → 10; stdout empty; error printed once |
| T37 | R31 | command | TestEvalLabelsCommandRefusesArguments | internal/cli/eval_labels_command_test.go | `forge eval labels extra` → exit 2; service not called |
| T38 | R03, R22, R24, R29 | e2e (handed to wire-wave-12) | TestEvalLabelsAfterAcceptAddsTheRejectedOutputToTheEvalSet | tests/e2e/wave_12_e2e_test.go (owned by S85) | real binary: fixture project with a compiled workflow, `forge simulate --window 1d` (fixture LLM), an existing `evals/draft/cases.jsonl`, `forge accept --answers a.json` with one `fail`; `forge eval labels` exits 0; the draft eval set or held-out file gains one `acceptance-` case with `source` `user_example` |
| T39 | R23 | e2e (handed to wire-wave-12) | TestEvalLabelsTwiceIsIdempotent | tests/e2e/wave_12_e2e_test.go (owned by S85) | second run prints `0 added` and both eval files are byte-identical |

## 8. Out of scope
- Running the simulation or recording anything in live runs (live traces keep `inputs_hash` only). Changing S34's
  generated templates, S40's evaluation or generation, S41 agent-node evals, or S48's judge calibration (it already reads
  the labels through S53's label source).
- Running `forge eval labels` automatically after `forge accept` (Q05). Deleting or editing labelled cases. A `--json` output (Q11).
- Changing S08's profiles: not needed, because the inputs are written under `.forge/judge/**` (D18, Q07).
- **Wiring (S85, wire-wave-12):** build `repositories.NewSimulationNodeInputReader(forgeFileStore)`, reuse the existing
  `NewAcceptanceRepository(forgeFileStore)` (S53) and `NewEvalRepository(projectFileStore, forgeFileStore)` (S45/S53 wiring of
  S40), then `services.NewLabelEvalCaseService(application.SpecService, acceptanceRepository, simulationNodeInputReader,
  evalRepository, services.NewSecretScanner(), logger)`. Expose it on `App` as `LabelEvalCaseService` and register
  `newEvalCommand(application.LabelEvalCaseService)` in `root_command.go`. Add e2e rows T38–T39 to
  `tests/e2e/wave_12_e2e_test.go`. Add `forge eval labels` to the docs command table and `.forge/judge/sim-inputs/<run>/<fire>/inputs.jsonl` to the files table.
  This spec adds no DeployService decorator.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Which node does a label's case belong to, when the ledger node (for example `publish`) is not an llm node? | The nearest upstream llm node through `in` bindings. A tie on one level, or no llm node, means the label is skipped and reported (D09, R14). |
| Q02 | Do labelled cases go to the visible set, to the held-out set, or to both? | A stable 1-in-4 hash split, the same share as S40. A stored case is never moved between files (D12). |
| Q03 | What does the judge see as the expectation of a labelled case? | S49 §8's wording plus the reason and the output the user saw, each cut to 500 runes (§4.5). |
| Q04 | What happens when the node has no visible eval set yet? | Skip with `no_eval_set`. The file is not created and the core is not called. The user runs `forge verify` (S40 generates the set) and then re-runs `forge eval labels` (D13). |
| Q05 | Should labels become cases automatically after `forge accept`? | No. `forge eval labels` is a separate, idempotent command. Calling it from `forge accept` or the pipeline would change S49/S69 files, which this spec does not own. |
| Q06 | Should labels from a simulation of an older spec version be used? | Yes. There is no version filter. Labels are skipped only when their node is gone, has no llm upstream, or has no recorded input. |
| Q07 | The builder profile can read `.forge/sim/**`; raw node inputs there would show the builder the inputs of held-out cases. | Closed (review 2026-12-09): inputs are written only under `.forge/judge/sim-inputs/`, which S08 denies to every profile except the judge (D18, R03, T33a). Left open for the RFC: recorded inputs are not deleted when a simulation run folder is removed (local personal data retention, Q10). |
| Q08 | Does "never duplicated" mean exact or semantic duplicates? | Exact: the same node and the same redacted canonical input (D11, R24). There is no clustering (research.md R1). |
| Q09 | Is there a limit on labelled cases per node (cost of S40 runs)? | No limit. Each acceptance session adds at most 12 labels (S49: 10 + 2). |
| Q10 | Personal data in inputs beyond secrets? | Kept local (the `.forge/` folder and the project's `evals/` file). Only S13 secrets are redacted, because there is no PII scrubber in the sources. |
| Q11 | Should `forge eval labels` offer `--json`? | No. It prints text lines, because the Owns cell has no DTO or mapper (S49 Q06 precedent). |
| Q12 | Should unknown fields in `inputs.jsonl` be ignored for forward compatibility? | No. Decoding is strict, and a format change bumps `schema_version` (05-architecture.md §7). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/repositories/... ./internal/services/... ./internal/cli/... -run 'NodeInputs|EvalRepository|LabelEvalCase|ExtendEvalSets|CanonicalJSON|AcceptanceCaseIdentity|FindTargetLLMNode|PickNodeInput|BuildLabelledCase|EvalLabels'
node --test internal/assets/typescript/runtime/tracing_node_inputs.test.ts internal/assets/typescript/runtime/tracing.test.ts internal/assets/typescript/runtime/sim/node_inputs.test.ts
make test-runtime
make test
make verify
```

## 11. Research notes
- Each labelled case keeps a link back to its source label and run, the way feedback-driven datasets link items to their
  trace. Duplicates are removed before cases are added (see `.work/S79/research.md` R1).
- The held-out split hashes an invariant key, so new labels never reshuffle existing cases (see `.work/S79/research.md` R2).
