# S48 · L4 holistic judge

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 6 · **Depends on:** S04, S06, S18, S21, S35, S44
- **Requirements covered:** REQ-F08, REQ-C05
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §10.4 asks for a holistic judge at L4: "a review subagent with a strict JSON schema gets the Intent Contract, the
research gaps the user adopted, and the simulation ledger. It answers per criterion and lists any unstated expectation
risks". PRD §10.5 adds the honesty rules: the judge never sees the builder's history, infrastructure errors are retried
and are `error(infra)`, never a pass or a fail, every judge run keeps its full trace, and judge–human agreement is
reported (the §10.6 example shows `"judge_human_agreement":0.88`). Today Forge has only the `project` domain
(`06-context.md`; `internal/services/project_service.go:24-51`). S18 gives a `JudgeAdapter` (codex first, a
fresh-context Claude judge as fallback with `FellBack`), S35 writes `sim/<run-id>/ledger.jsonl`, `transcript.jsonl`
and `summary.json`, and S21 gives the `LayerResult` shape, but nothing builds the judge's materials, checks its
verdict, retries infra failures or computes agreement. `forge verify` (S54) needs one service for that.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `JudgeSimulation(ctx, simulationRunID)` is called THE SYSTEM SHALL check the run id with S44's `requests.ValidateSimulationRunID(simulationRunID)`; IF it returns an error THEN it SHALL return that `ErrInvalidInput` (field `run_id`, exit 2) unchanged and read nothing. |
| R02 | WHEN the run id is valid THE SYSTEM SHALL load, in this order, the intent (`IntentService.GetIntent`), the gap list (`ResearchRepository.FindGaps`), the simulation summary, ledger and transcript (one `SimulationOutputReader.FindOutputs(simulationRunID)` call, S44 §4.5), and the human labels (`HumanLabelSource.FindHumanLabels`), and SHALL read no other file (never `sessions/`, `events.jsonl`, profiles or any builder output). |
| R03 | IF the intent has no success criteria THEN THE SYSTEM SHALL not call the judge and SHALL return a layer with status `unknown` and the single note `the intent has no success criteria, so there is nothing to judge`. |
| R04 | IF the summary's `status` is not `completed` THEN THE SYSTEM SHALL return `ErrSimulationNotCompleted` (exit 5) and not call the judge; IF the summary's `run_id` differs from the requested id THEN it SHALL return S44's `*apperrors.ErrSimulationOutputUnreadable{File: "sim/<id>/summary.json", Line: 0, Reason: "run_id is <found>"}` (exit 1); a `schema_version` other than 1 is already refused by the S44 reader. |
| R05 | IF `FindOutputs` returns an error matching `fs.ErrNotExist` (no `summary.json`) THEN THE SYSTEM SHALL return `ErrSimulationOutputNotFound` (exit 3) naming `sim/<id>/summary.json`; a missing `ledger.jsonl` or `transcript.jsonl` SHALL count as no entries or events (the S44 reader returns them empty); a missing `gaps.json` SHALL count as no adopted gaps with `"gaps_recorded": false` in the materials. |
| R06 | IF `FindOutputs` returns `*apperrors.ErrSimulationOutputUnreadable` (a bad line, with its file and 1-based line) THEN THE SYSTEM SHALL return it unchanged (exit 1); any other reader error SHALL become `ErrLoadingSimulationOutput` (exit 1); intent errors and S06 `ErrResearchFileCorrupt` / `ErrUnsupportedResearchVersion` SHALL be returned unchanged and other gap read errors SHALL become `ErrLoadingResearch`; a label-source error SHALL be returned unchanged. |
| R07 | WHEN materials are built THE SYSTEM SHALL produce the §4.4 JSON object: the intent's goal, autonomy, constraints and success criteria; only gaps whose decision is `adopted`; the summary; the selected ledger outputs; the failures as outputs; and the transcript excerpt — and SHALL never put a human label's verdict or reason in it. |
| R08 | WHEN the ledger has more than 200 entries THE SYSTEM SHALL select 200: every labelled `ledger:<n>` output first (lowest line first), then evenly spread lines `1 + i*total/200` (integer division, `i` from 0) not yet chosen, until 200; the selection SHALL be listed in line order and SHALL be the same for the same files. |
| R09 | WHEN a ledger entry's JSON (`json.Marshal` of the S44 `models.LedgerEntry`, HTML escaping off) is longer than 4096 bytes THE SYSTEM SHALL put `{"output_id","truncated":true,"entry_bytes":<n>,"entry_prefix":<first bytes up to 4096 that form valid UTF-8>}` in place of the entry. |
| R10 | WHEN the transcript excerpt is built THE SYSTEM SHALL keep, in `seq` order, the first 100 events of type `fault_injected`, `process_killed`, `process_restarted`, `approval_decided`, and `fire_finished` whose `data.status` (S44 `FireFinishedData.Status`) is `failed`; other events SHALL be left out. |
| R11 | WHEN the judge is called THE SYSTEM SHALL send `JudgeRequest{RunID: <new run id>, RubricText: assets.HolisticJudgeRubric, MaterialsJSON: <§4.4>, OutputSchemaJSON: assets.HolisticVerdictSchemaJSON, Model: ""}`; the run id SHALL be `run-<UTC yyyymmddThhmmss>-<6 hex>` from the injected clock and `crypto/rand`, made once per call and reused for every attempt. |
| R12 | WHEN the judge answers THE SYSTEM SHALL accept the verdict only if `ParseHolisticVerdict` finds it valid by every rule of §4.5; an invalid verdict SHALL count as a retryable infra failure of that attempt. |
| R13 | IF an attempt fails with an error whose exit code is 9 (S18 `ErrJudgeFailed`, `ErrJudgeTimedOut`, `ErrJudgeVerdictInvalid`, sidecar errors), with S18 `ErrPreparingJudge`, or with an invalid verdict THEN THE SYSTEM SHALL log a warning and try again, at most 3 attempts in all, with no wait; IF the error is `ErrJudgeUnavailable` or `ErrNoJudgeAvailable` THEN it SHALL not try again. |
| R14 | IF no attempt gives a valid verdict because of R13 failures THEN THE SYSTEM SHALL return, with a nil error, a layer whose status and every criterion status are `error_infra`, each criterion note `the holistic judge could not run: <last error, at most 200 runes>`, and the note `holistic judge: error_infra after <n> attempt(s): <same text>` (never `pass`, never `fail`). |
| R15 | IF an attempt fails with any other error THEN THE SYSTEM SHALL stop and return it unchanged; IF `ctx` is done before or between attempts THEN it SHALL return `ctx.Err()`. |
| R16 | WHEN the verdict is valid THE SYSTEM SHALL return a layer whose `Criteria` holds one `CriterionResult` per intent criterion in intent order with the judge's verdict as status and, for a non-pass verdict, its `evidence` (at most 300 runes, cut with `…`) as note; whose `Status` is `CombineCheckStatuses` of those statuses plus `warn` when at least one unstated expectation risk is listed; and whose `Notes` follow §4.6. |
| R17 | WHEN human labels exist THE SYSTEM SHALL compare each label (first label per output id) whose output the judge rated: agreement is the share of compared labels where the judge's `acceptable` equals the human's `Accepted`, rounded to 2 decimals, in `JudgeHumanAgreement`; IF none can be compared THEN `JudgeHumanAgreement` SHALL be nil and the note SHALL say the agreement is unknown. |
| R18 | WHEN the judge result has `FellBack` true THE SYSTEM SHALL set `HolisticJudgeOutcome.FellBack` and add the note `the judge fell back to the core judge (<model family>) because codex is missing`. |
| R19 | WHEN at least one attempt was made THE SYSTEM SHALL save the §4.7 record to `judge/holistic/<simulation run id>.json` (atomic write), whatever the outcome, including R14, R15 and cancellation; IF the save fails THEN it SHALL log an error and return `ErrSavingHolisticJudgeRecord` (exit 1) instead of the result. |
| R20 | WHEN `JudgeWorkflow(ctx, simulationRunID)` is called THE SYSTEM SHALL return `JudgeSimulation(...).Layer` and the same error. |
| R21 | WHEN a call ends THE SYSTEM SHALL log one info line `holistic judge finished` with `simulation_run_id`, `judge_run_id`, `status`, `attempts`, `fell_back` and `model_family`, and SHALL never log materials, verdict text or label reasons. |
| R22 | WHEN `SaveVerdictRecord` is called THE SYSTEM SHALL write the given bytes to `judge/holistic/<id>.json` with `FileStore.WriteFile` and return a raw store error unchanged; S48 SHALL read no simulation file itself (S44's `SimulationOutputReader` is the one reader). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Keep `JudgeWorkflow(ctx, simulationRunID) (models.LayerResult, error)` exactly; add `JudgeSimulation` returning `HolisticJudgeOutcome`, because S54 must also know `FellBack` and the model family to set `VerifyReport.JudgeFellBack`, and `LayerResult` has no such field. | 06-contracts.md §5 "Later services"; S21 §4.1 `JudgeFellBack`; decisions.md D03 |
| D02 | The judge is always reached through `adapters.JudgeAdapter`; the service takes no `CoreAdapter`, session, event or profile dependency, so it cannot pass builder history even by mistake. | 05-architecture.md §5, §8.5; PRD §10.5 self-preference row; S32 §4.2 (same isolation shape) |
| D03 | Materials are intent, adopted gaps and simulation output only. Labels are used after the verdict, never shown to the judge, so agreement measures the judge blind. | PRD §10.4; SPEC-NOTES S48; https://arxiv.org/pdf/2606.00093 (research.md #3) |
| D04 | Everything read from files or produced by models goes inside the materials JSON, which S18's prompt wraps in a `<data>` block marked as untrusted. | 05-architecture.md §8.2; S18 §4.4 |
| D05 | Verdict per criterion is `pass`, `warn` or `fail` (3-level, written definitions in the rubric), or `unknown` when the materials hold no evidence; no numeric scores. | PRD §10.2 "Each criterion is binary or 3-level with a written definition. No rate 1–10"; PRD §10.4 (unknown) |
| D06 | The output schema is strict: every object has `additionalProperties: false` and lists every key in `required`; Go checks the same rules again. | https://developers.openai.com/codex/noninteractive (research.md #1); S18 §4.3 `--output-schema` |
| D07 | Infra failures (exit 9 errors, `ErrPreparingJudge`, invalid verdicts) are retried up to 3 attempts, then the layer is `error_infra`; a missing judge (`ErrJudgeUnavailable`, `ErrNoJudgeAvailable`) is not retried. | PRD §10.5 "Infrastructure errors trigger a retry and never count as a fail or a pass"; S18 §4.7 |
| D08 | Every judge run is stored in `judge/holistic/<run id>.json`, even when it fails. | PRD §10.5 "Every verifier run stores its full trace, even when it crashes"; 06-contracts.md §2 `judge/` (owner S48) |
| D09 | Judge–human agreement is the share of matching thumbs over labelled outputs the judge rated; the record keeps the 2×2 counts for a later chance-corrected statistic. | PRD §10.5 "report judge–human agreement", §10.6; https://arize.com/blog/measuring-human-llm-judge-alignment/ (research.md #2) |
| D10 | Labels come through a `HumanLabelSource` port defined here, because S49 (which writes `acceptance/labels.jsonl`) is in the same wave; wire-wave-6 adapts S49's repository to it. | 05-architecture.md §3.1, §3.3; 06-contracts.md §2 (`acceptance/labels.jsonl` readers S48) |
| D11 | Output ids are `ledger:<1-based line>` for ledger entries and `failure:<fire_run_id>` for summary failures. | S27 §4 ledger lines; S35 §4.6 `failures[].fire_run_id` |
| D12 | The holistic judge needs a completed simulation (L4 runs only after L3); an aborted one is exit 5. | REQ-C13 (`02-requirements.md:69`); PRD §10 "A layer runs only after the layers below it pass"; 06-contracts.md §3 code 5 |
| D13 | The S35/S44 files are read only through S44's exported `repositories.SimulationOutputReader` (`ledger:<n>` = `Ledger[n-1]`); a small repository only saves the judge record, and the errors live in their own apperrors file; both need an Owns extension (Q01). | S44 §4.5 ("S48 and S49 reuse it; nobody else decodes these files"); CROSS-SPEC.md (S44/S48/S49 one reader); AGENTS.md §3; 06-contracts.md §3 |

## 4. Contracts

### 4.1 Assets (`internal/assets/holistic_judge_assets.go`, `rubrics/holistic.md`, `schemas/holistic_verdict.schema.json`)
```go
package assets

// HolisticJudgeRubric is the rubric the L4 holistic judge applies. Builders never see it (PRD §10.5).
//go:embed rubrics/holistic.md
var HolisticJudgeRubric string

// HolisticVerdictSchemaJSON is the strict JSON Schema of the holistic judge's answer.
//go:embed schemas/holistic_verdict.schema.json
var HolisticVerdictSchemaJSON []byte
```
`rubrics/holistic.md` (exact text):
```markdown
# Holistic judge rubric (Forge L4)

You check whether a simulated workflow meets what its user asked for.
The materials hold the user's Intent Contract, the research gaps the user adopted, and what the workflow did
in a simulation: ledger outputs, failures and a transcript excerpt.

For every success criterion, answer once:
- pass: the outputs show the criterion is met, and nothing in the materials contradicts it.
- warn: the criterion is mostly met, but at least one output falls short; say which and how many.
- fail: the outputs show the criterion is not met.
- unknown: the materials hold no evidence either way. Never guess a pass.
Give evidence for every verdict that is not pass, citing output ids such as ledger:3.

List unstated expectation risks: things the user is likely to expect but did not write down, which the outputs
put at risk. Example: "user asked for a professional tone; 2 of 12 drafts use slang".

For every output, say whether the user would find it acceptable, with a one-sentence reason.
Judge only the materials. Adopted gaps are part of what the user expects.
```
`schemas/holistic_verdict.schema.json` (exact text):
```json
{
  "$schema": "http://json-schema.org/draft-07/schema#",
  "type": "object",
  "additionalProperties": false,
  "required": ["criteria", "unstated_expectation_risks", "outputs"],
  "properties": {
    "criteria": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["id", "verdict", "evidence", "output_ids"],
        "properties": {
          "id": { "type": "string" },
          "verdict": { "type": "string", "enum": ["pass", "warn", "fail", "unknown"] },
          "evidence": { "type": "string" },
          "output_ids": { "type": "array", "items": { "type": "string" } }
        }
      }
    },
    "unstated_expectation_risks": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["risk", "evidence", "output_ids"],
        "properties": {
          "risk": { "type": "string" },
          "evidence": { "type": "string" },
          "output_ids": { "type": "array", "items": { "type": "string" } }
        }
      }
    },
    "outputs": {
      "type": "array",
      "items": {
        "type": "object",
        "additionalProperties": false,
        "required": ["output_id", "acceptable", "reason"],
        "properties": {
          "output_id": { "type": "string" },
          "acceptable": { "type": "boolean" },
          "reason": { "type": "string" }
        }
      }
    }
  }
}
```

### 4.2 Repository (`internal/repositories/holistic_judge_repository.go`, Owns extension Q01)
```go
package repositories

// HolisticJudgeRecordDirectory is the judge record folder inside FORGE_DIR (06-contracts.md §2).
const HolisticJudgeRecordDirectory = "judge/holistic"

// HolisticJudgeRepository saves holistic judge records. Simulation files are read with S44's SimulationOutputReader.
type HolisticJudgeRepository interface {
	SaveVerdictRecord(simulationRunID string, record []byte) error // judge/holistic/<id>.json; raw store error
}

// NewHolisticJudgeRepository creates a HolisticJudgeRepository on the FORGE_DIR file store.
func NewHolisticJudgeRepository(fileStore storage.FileStore) HolisticJudgeRepository
```
The repository never validates run ids (the service does, R01) and never logs. Simulation file paths in messages are
built in the service as `sim/<id>/<file>`.

### 4.3 Service (`internal/services/holistic_judge_service.go`, `holistic_judge_service_verdict.go`, `judge_materials.go`)
```go
package services

// HolisticJudgeService runs the L4 holistic judge on one completed simulation (PRD §10.4).
type HolisticJudgeService interface {
	JudgeWorkflow(ctx context.Context, simulationRunID string) (models.LayerResult, error)
	JudgeSimulation(ctx context.Context, simulationRunID string) (HolisticJudgeOutcome, error)
}

// HolisticJudgeOutcome is the judge's L4 layer part plus what the report needs about the judge.
type HolisticJudgeOutcome struct {
	Layer       models.LayerResult // Status, Criteria, Notes, JudgeHumanAgreement
	FellBack    bool
	ModelFamily string // adapters.ModelFamilyOpenAI | ModelFamilyAnthropic | "" when the judge never answered
	Attempts    int
	RecordPath  string // "judge/holistic/<id>.json"; "" when the judge was not called
	Usage       adapters.Usage
}

// HumanLabel is one human thumbs-up or thumbs-down on a simulation output.
type HumanLabel struct {
	OutputID string // ledger:<n> or failure:<fire_run_id>
	Accepted bool
}

// HumanLabelSource gives the human labels of one simulation run; none gives an empty list and no error.
type HumanLabelSource interface {
	FindHumanLabels(simulationRunID string) ([]HumanLabel, error)
}

// HolisticVerdict is a checked judge answer.
type HolisticVerdict struct {
	Criteria []HolisticCriterionVerdict
	Risks    []UnstatedExpectationRisk
	Outputs  []HolisticOutputRating
}
type HolisticCriterionVerdict struct { ID string; Status models.CheckStatus; Evidence string; OutputIDs []string }
type UnstatedExpectationRisk struct { Risk, Evidence string; OutputIDs []string }
type HolisticOutputRating struct { OutputID string; Acceptable bool; Reason string }

// NewHolisticJudgeService builds the service. It takes no core, session or event dependency on purpose (D02).
func NewHolisticJudgeService(
	intentService IntentService,
	researchRepository repositories.ResearchRepository,
	simulationOutputReader repositories.SimulationOutputReader, // S44
	holisticJudgeRepository repositories.HolisticJudgeRepository,
	humanLabelSource HumanLabelSource,
	judgeAdapter adapters.JudgeAdapter,
	logger *slog.Logger,
	currentTime func() time.Time,
) HolisticJudgeService

// ParseHolisticVerdict checks a verdict against §4.5 and returns it with criteria in intent order.
func ParseHolisticVerdict(verdictJSON []byte, criterionIDs []string, outputIDs []string) (HolisticVerdict, error)
```
Named constants: `holisticJudgeAttempts = 3`, `maxJudgedLedgerEntries = 200`, `maxJudgedEntryBytes = 4096`,
`maxTranscriptExcerptEvents = 100`, `maxJudgedFailures = 50`, `maxVerdictTextRunes = 1000`, `maxVerdictRisks = 20`,
`maxCriterionNoteRunes = 300`, `maxInfraDetailRunes = 200`. Run ids are checked by S44 `requests.ValidateSimulationRunID` (R01); no second pattern.
`ParseHolisticVerdict` returns an unexported `holisticVerdictProblem{reason string}` (never leaves the service).
`judge_materials.go` holds `buildJudgeMaterials(inputs judgeInputs) ([]byte, error)`, `selectLedgerLines(total int, labelled []int) []int`,
`ledgerOutput(line int, entry models.LedgerEntry) (any, error)`, `transcriptExcerpt(events []models.TranscriptEvent) ([]models.TranscriptEvent, int)`,
`adoptedGaps(gapList *models.GapList) []judgedGap`. Materials are encoded with `encoding/json`, HTML escaping off.

### 4.4 Materials (example, keys in this order)
```json
{
  "workflow": "x_posting",
  "simulation_run_id": "run-20261130T000000-a1b2c3",
  "intent": {
    "goal": "Post three times each weekday about my product",
    "autonomy": "L1",
    "constraints": ["never post on weekends"],
    "success_criteria": [
      { "id": "SC1", "text": "no post is published twice", "check": "deterministic", "rubric": "" },
      { "id": "SC2", "text": "drafts keep a professional tone", "check": "judge", "rubric": "rubric/voice.md" }
    ]
  },
  "gaps_recorded": true,
  "adopted_gaps": [
    { "id": "G2", "severity": "must", "request_says": "post at 9:00", "practice_says": "honor X rate limits (C7)" }
  ],
  "simulation": {
    "summary": { "status": "completed", "window": "7d", "fires": { "planned": 15, "succeeded": 14, "failed": 1 }, "restarts": 1 },
    "ledger_total": 15,
    "ledger_shown": 15,
    "outputs": [
      { "output_id": "ledger:1", "entry": { "schema_version": 1, "at": "2026-11-30T09:00:30Z", "run_id": "run-20261130T090000-5f0c3e", "node_id": "publish", "connector": "x", "operation": "posts.create", "effects": "external_write", "payload": { "text": "Shipping v2 today." }, "idempotency_key": "9f2c" } }
    ],
    "failures": [
      { "output_id": "failure:run-20261202T130000-9a41d2", "reason": "retry_exhausted", "message": "RetryExhaustedError: gave up after 4 attempts" }
    ],
    "transcript_total": 3,
    "transcript_excerpt": [
      { "schema_version": 1, "seq": 3, "at": "2026-11-30T09:00:00Z", "type": "fault_injected", "data": { "kind": "429" } }
    ]
  }
}
```
`summary` keeps only `status`, `window`, `fires` and `restarts`. `failures` keeps the first 50 summary failures.

### 4.5 Verdict rules (`ParseHolisticVerdict`, first failing rule is the reason)
| # | rule | example reason |
|---|---|---|
| 1 | one JSON object with exactly the keys `criteria`, `unstated_expectation_risks`, `outputs` | `unknown key "score"` |
| 2 | each `criteria[i]` has exactly `id`, `verdict`, `evidence`, `output_ids`; `verdict` is pass/warn/fail/unknown | `criteria[1].verdict must be pass, warn, fail or unknown` |
| 3 | every intent criterion id appears exactly once; no other id | `criteria is missing SC3` / `criteria[2].id "SC9" is not a success criterion` |
| 4 | `evidence` is not blank when the verdict is not pass; every text ≤ 1000 runes | `criteria[0].evidence is required for verdict fail` |
| 5 | every `output_ids` entry and every `outputs[i].output_id` is an id from the materials; each output rated at most once | `outputs[4].output_id "ledger:99" was not in the materials` |
| 6 | at most 20 risks; each `risk` not blank | `unstated_expectation_risks[0].risk is required` |

### 4.6 Layer notes (in this order, each only when it applies)
1. `unstated expectation risk: <risk> (<evidence>)` per risk, judge order.
2. `the judge fell back to the core judge (<model family>) because codex is missing`.
3. `the judge saw <shown> of <total> ledger entries` when `shown < total`.
4. `research/gaps.json is missing, so no adopted gaps were given to the judge`.
5. `judge–human agreement <0.88> over <n> labelled outputs`, or `no human labels could be compared for this run, so judge–human agreement is unknown`.

### 4.7 Judge record (`judge/holistic/<simulation run id>.json`, two-space JSON + `\n`)
```json
{
  "schema_version": 1,
  "simulation_run_id": "run-20261130T000000-a1b2c3",
  "judge_run_id": "run-20261130T120000-0c9e21",
  "workflow": "x_posting",
  "rubric_sha256": "<64 lowercase hex of assets.HolisticJudgeRubric>",
  "materials_sha256": "<64 lowercase hex of the materials bytes>",
  "status": "judged",
  "model_family": "openai",
  "fell_back": false,
  "attempts": [ { "attempt": 1, "outcome": "verdict", "error": "" } ],
  "verdict": { "criteria": [], "unstated_expectation_risks": [], "outputs": [] },
  "agreement": { "compared": 8, "both_accept": 6, "both_reject": 1, "judge_accept_human_reject": 1, "judge_reject_human_accept": 0, "value": 0.88 },
  "usage": { },
  "judged_at": "2026-11-30T12:00:00Z"
}
```
`status`: `judged` | `error_infra` | `error` | `cancelled`. `attempts[].outcome`: `verdict` | `invalid_verdict` |
`infra_error` | `error` | `cancelled`. `verdict` is the accepted verdict JSON or `null`; `agreement.value` is `null`
when nothing was compared; `usage` is the last `JudgeResult.Usage` with S07's JSON tags. Only Go types in `services`
build it (unexported `holisticJudgeRecord`); the repository stores the bytes.

### 4.8 Errors (`internal/apperrors/holistic_judge_errors.go`, Owns extension Q01)
| error | constructor | exit | error code | message |
|---|---|---|---|---|
| `ErrSimulationOutputNotFound{RunID, File string}` | `NewErrSimulationOutputNotFound(runID, file string)` | 3 | `simulation_output_not_found` | `no simulation output at sim/run-…/ledger.jsonl (run forge simulate first)` |
| `ErrLoadingSimulationOutput{File string; Err error}` | `NewErrLoadingSimulationOutput(file string, err error)` | 1 | `simulation_output_load_failed` | `could not load sim/run-…/transcript.jsonl: <cause>` |
| `ErrSimulationNotCompleted{RunID, Status string}` | `NewErrSimulationNotCompleted(runID, status string)` | 5 | `simulation_not_completed` | `simulation run-… is aborted, not completed; the holistic judge needs a completed simulation` |
| `ErrSavingHolisticJudgeRecord{Path string; Err error}` | `NewErrSavingHolisticJudgeRecord(path string, err error)` | 1 | `holistic_judge_record_save_failed` | `could not save the judge record judge/holistic/run-….json: <cause>` |

`ErrLoadingSimulationOutput` and `ErrSavingHolisticJudgeRecord` implement `Unwrap()`. Reused unchanged:
`ErrInvalidInput` (2), S44 `ErrSimulationOutputUnreadable` (1), S04 intent errors, S06 research errors, S18 judge errors (only inside the record and notes).

### 4.9 Commands
None. `forge verify` (S54) calls `JudgeSimulation` in L4 with the run id from `SimulationService.Simulate` (S44).

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/apperrors/holistic_judge_errors.go | new | errors | §4.8 (Owns extension, Q01) | internal/apperrors/project_errors.go |
| 2 | internal/assets/rubrics/holistic.md | new | asset | §4.1 rubric text | S32's `internal/assets` rubric file |
| 3 | internal/assets/schemas/holistic_verdict.schema.json | new | asset | §4.1 schema | S32's `internal/assets` schema file |
| 4 | internal/assets/holistic_judge_assets.go | new | asset | two `//go:embed` vars | S32's assets file |
| 5 | internal/repositories/holistic_judge_repository.go | new | repository | §4.2 `SaveVerdictRecord`, R22 (Owns extension, Q01) | internal/repositories/project_repository.go |
| 6 | internal/repositories/holistic_judge_repository_test.go | new | test | T02 | internal/repositories/project_repository_test.go |
| 7 | internal/services/judge_materials.go | new | service | §4.4 materials, R07–R10 | internal/services/project_service_guards.go |
| 8 | internal/services/judge_materials_test.go | new | test | T06–T09 | internal/services/project_service_test.go |
| 9 | internal/services/holistic_judge_service_verdict.go | new | service | `ParseHolisticVerdict`, layer mapping, agreement (R12, R16–R18) | internal/services/project_service_guards.go |
| 10 | internal/services/holistic_judge_service_verdict_test.go | new | test | T10–T11, T15–T16 | internal/services/project_service_test.go |
| 11 | internal/services/holistic_judge_service.go | new | service | interface, structs, constructor, load, retries, record, logging (R01–R06, R11, R13–R15, R19–R21) | internal/services/project_service.go |
| 12 | internal/services/holistic_judge_service_test.go | new | test | T01, T03–T05, T12–T14, T17–T21; in-file fakes | internal/services/project_service_test.go |
| 13 | docs/features/002-forge-v1/built/S48-l4-holistic-judge.md | new | docs | what was built, checks run | docs/features/001-project-init/ |

In-file fakes (`holistic_judge_service_test.go`): `recordingJudgeAdapter` (returns queued `JudgeResult`/errors in
order, keeps every `JudgeRequest`), `fixedHumanLabelSource`, `readRecordingFileStore` (wraps a memory store, records
every path read), `writeFailingFileStore`; fixtures `writeSimulationFixture(t, store, runID, ledgerLines, transcriptLines, summaryJSON)` (read back through the real
`repositories.NewSimulationOutputReader(store)`)
and `newHolisticTestIntent()` (SC1 deterministic, SC2 judge). Tests use `storage.NewMemoryFileStore()`,
`testutil.FixedClock()`, `testutil.DiscardLogger()` or a buffer `slog` handler, and the real S04/S06 services and repositories.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | run id `""`, `../x`, `run-1` | `ErrInvalidInput{run_id}` from `ValidateSimulationRunID`, exit 2, no read |
| E02 | summary `status: aborted` | `ErrSimulationNotCompleted`, exit 5, judge not called, no record |
| E03 | summary `run_id` different / `schema_version: 2` | S44 `ErrSimulationOutputUnreadable` for `summary.json`, exit 1 |
| E04 | summary missing / ledger missing | `ErrSimulationOutputNotFound` naming `summary.json`, exit 3 / judge called with `ledger_total: 0` |
| E05 | transcript missing | `transcript_total: 0`, empty excerpt; judge still called |
| E06 | gaps.json missing | `"gaps_recorded": false`, `adopted_gaps: []`, note 4 |
| E07 | ledger line 3 is `[1]` / blank line between objects | S44 `ErrSimulationOutputUnreadable` line 3 returned unchanged, exit 1 |
| E08 | 0 ledger entries, 0 failures | judge called; `outputs: []`; agreement unknown |
| E09 | 1 500 ledger entries, labels on lines 7 and 1 400 | 200 shown incl. 7 and 1 400; note `the judge saw 200 of 1500 ledger entries`; same selection on a second call |
| E10 | ledger entry of 10 000 bytes with a multi-byte rune at byte 4 095 | truncated form; prefix ends before the split rune |
| E11 | transcript with 150 `fault_injected` events and `fire_finished` `succeeded` | first 100 faults kept; successes dropped; `transcript_total` 150 |
| E12 | planted `sessions/s1.json` and `events.jsonl` holding `BUILDER-SECRET-MARKER` | marker absent from `MaterialsJSON`; read log has no `sessions/`, `events.jsonl`, `profiles/` path |
| E13 | label reason `LABEL-REASON-MARKER` | marker absent from materials; no `accepted` key in materials |
| E14 | verdict misses SC2 / repeats SC1 / names SC9 / `score` key / blank evidence on fail / unknown output id | invalid → retried; after 3 invalid answers layer `error_infra` |
| E15 | `ErrJudgeTimedOut`, then a valid verdict | attempt 2 used; record has 2 attempts; warn log line |
| E16 | `ErrJudgeFailed` 3 times | layer and every criterion `error_infra`; nil error; record `status: error_infra` |
| E17 | `ErrNoJudgeAvailable` | 1 attempt only; layer `error_infra` |
| E18 | judge returns `ErrInvalidInput` | returned unchanged (exit 2); record `status: error` |
| E19 | ctx cancelled before the call / during attempt 1 | `context.Canceled`; no read before; record `cancelled` after |
| E20 | `FellBack: true`, family `anthropic` | outcome `FellBack`; note 2 |
| E21 | verdict SC1 pass, SC2 warn with evidence, one risk | SC2 note = evidence; layer `warn`; note 1 first |
| E22 | all pass, no risks | layer `pass`, criterion notes empty |
| E23 | 8 comparable labels, 7 match; 2 labels on unrated outputs; duplicate label | agreement 0.88 (7/8 = 0.875 → 0.88), duplicate ignored; counts in record |
| E24 | no labels | `JudgeHumanAgreement` nil; note 5 second form |
| E25 | intent with zero criteria | layer `unknown`, single note, judge not called, no record |
| E26 | record save fails | `ErrSavingHolisticJudgeRecord`, exit 1; error log |
| E27 | evidence of 500 runes | note cut to 300 runes ending with `…` |
| E28 | label source returns an error | returned unchanged; judge not called |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R02, R05, R22 | unit | TestJudgeSimulationReadsOutputsOnlyThroughTheSimulationOutputReader | internal/services/holistic_judge_service_test.go | fixture read via `NewSimulationOutputReader`: output id `ledger:3` is `Ledger[2]`; missing ledger → `ledger_total: 0` and judge called; read log holds only `sim/<id>/` paths and `research/gaps.json` |
| T02 | R22 | unit | TestSaveVerdictRecordWritesTheGivenBytes | internal/repositories/holistic_judge_repository_test.go | path `judge/holistic/<id>.json`; raw write error returned unchanged |
| T03 | R01 | unit | TestJudgeSimulationRejectsBadRunIdentifiersBeforeReading | internal/services/holistic_judge_service_test.go | table E01; read log empty |
| T04 | R04, R05, R06 | unit | TestJudgeSimulationReportsMissingCorruptAndIncompleteSimulations | internal/services/holistic_judge_service_test.go | table E02, E03, E04, E07, raw read error → `ErrLoadingSimulationOutput`; exit codes 5/1/3/1; judge never called |
| T05 | R03 | unit | TestJudgeSimulationWithoutCriteriaIsUnknownAndCallsNoJudge | internal/services/holistic_judge_service_test.go | E25 |
| T06 | R07, R05 | unit | TestBuildJudgeMaterialsHoldsIntentAdoptedGapsAndSimulationOnly | internal/services/judge_materials_test.go | §4.4 bytes for a fixture; only adopted gaps; E05, E06 |
| T07 | R08 | unit | TestSelectLedgerLinesKeepsLabelledLinesAndSpreadsTheRest | internal/services/judge_materials_test.go | E09, ≤ 200 total unchanged, repeatable |
| T08 | R09 | unit | TestLedgerOutputTruncatesLargeEntriesOnARuneBoundary | internal/services/judge_materials_test.go | E10; ≤ 4096 bytes kept whole |
| T09 | R10 | unit | TestTranscriptExcerptKeepsFaultsAndFailuresOnly | internal/services/judge_materials_test.go | E11 |
| T10 | R12 | unit | TestParseHolisticVerdictEnforcesTheStrictShape | internal/services/holistic_judge_service_verdict_test.go | table of every §4.5 rule with its reason; valid verdict returned in intent order |
| T11 | R12 | unit | TestHolisticVerdictSchemaIsStrict | internal/services/holistic_judge_service_verdict_test.go | decode `assets.HolisticVerdictSchemaJSON`: every object has `additionalProperties: false` and `required` equal to its property names; rubric not blank |
| T12 | R02, R07, R11 | unit | TestJudgeSimulationNeverShowsTheJudgeBuilderSessionsOrLabels | internal/services/holistic_judge_service_test.go | E12, E13; request `RubricText`, `OutputSchemaJSON`, `Model ""`, run id pattern, same id on every attempt |
| T13 | R13, R14 | unit | TestJudgeSimulationRetriesInfraFailuresThenReportsErrorInfra | internal/services/holistic_judge_service_test.go | table E14, E15, E16, E17: attempts count, layer statuses, nil error, notes text |
| T14 | R15 | unit | TestJudgeSimulationReturnsOtherErrorsAndCancellation | internal/services/holistic_judge_service_test.go | E18, E19, E28 |
| T15 | R16, R18 | unit | TestJudgeSimulationMapsTheVerdictToTheL4Layer | internal/services/holistic_judge_service_verdict_test.go | E20, E21, E22, E27; note order §4.6 |
| T16 | R17 | unit | TestJudgeHumanAgreementCountsOnlyComparedLabels | internal/services/holistic_judge_service_verdict_test.go | E23, E24 |
| T17 | R19 | unit | TestJudgeSimulationSavesARecordForEveryAttemptedRun | internal/services/holistic_judge_service_test.go | record §4.7 fields for `judged`, `error_infra`, `error`, `cancelled`; sha256 values; `testutil.FixedClock` time |
| T18 | R19 | unit | TestJudgeSimulationReturnsSavingErrorWhenTheRecordCannotBeWritten | internal/services/holistic_judge_service_test.go | E26 with `writeFailingFileStore`; `errors.Is(err, testutil.ErrDiskFull)`; error log |
| T19 | R20 | unit | TestJudgeWorkflowReturnsTheOutcomeLayer | internal/services/holistic_judge_service_test.go | equal to `JudgeSimulation(...).Layer`, same error on E02 |
| T20 | R21 | unit | TestJudgeSimulationLogsOneSummaryLineWithoutMaterials | internal/services/holistic_judge_service_test.go | buffer handler: one info line with the six attributes; no ledger payload, verdict evidence or label text in the log |
| T21 | R02, R06 | unit | TestJudgeSimulationPassesIntentAndGapErrorsThrough | internal/services/holistic_judge_service_test.go | intent missing → `ErrIntentNotFound` exit 3; corrupt gaps → `ErrResearchFileCorrupt`; raw gaps read error → `ErrLoadingResearch` |
| T22 | R11, R18 | e2e (handed to wire-wave-7) | forge verify runs the holistic judge on the scripted judge and marks a fallback | tests/e2e/wave_07_e2e_test.go | with `FORGE_JUDGE=codex`, no codex on `PATH` and the scripted core, `forge verify` writes `.forge/judge/holistic/<run id>.json` with `fell_back: true`, and the saved report has `judge_fell_back: true` and L4 criteria from the scripted verdict |

## 8. Out of scope
- Choosing outputs for the user and collecting thumbs (S49); turning labels into eval cases (S40).
- Merging this layer part with traceability (S47) and acceptance (S49) into the final L4 layer, and setting
  `VerifyReport.JudgeFellBack` from `HolisticJudgeOutcome.FellBack`: S54.
- Judging long runs in segments (PRD §10.2 "Long traces") and agent-judges with tools for high-stakes criteria
  (PRD §10.5): one call with a capped, deterministic sample here (Q04).
- Re-scoring production traces for drift (PRD §8 phase 7): S55 can call the same service later.
- Wiring: wire-wave-6 (S53) builds `repositories.NewHolisticJudgeRepository(<FORGE_DIR FileStore>)`, passes S45's
  simulation repository (or `repositories.NewSimulationOutputReader(forgeFileStore)`) as `simulationOutputReader`, an adapter from
  S49's acceptance repository to `services.HumanLabelSource`, and `services.NewHolisticJudgeService(intentService,
  researchRepository, simulationOutputReader, holisticJudgeRepository, humanLabelSource, judgeAdapter, logger, clock)` with the S18 judge from
  `adapters.NewJudgeAdapterFromConfig`. wire-wave-7 (S61) hands it to S54 and adds T22.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Owns has no repository or apperrors file, but the judge record must be saved through a repository and errors live in `internal/apperrors/`. | §5 rows 1, 5, 6 add new files `internal/apperrors/holistic_judge_errors.go` and `internal/repositories/holistic_judge_repository*` (no other spec writes them); the orchestrator should extend S48's Owns. |
| Q02 | Criterion rubrics such as `rubric/voice.md` name files that no spec writes yet. Should their text be sent? | The rubric reference is sent as written in the intent (§4.4); the holistic rubric tells the judge to apply it by meaning. A later spec can resolve the files into the materials. |
| Q03 | How do S49's labels name outputs? | `ledger:<line>` and `failure:<fire_run_id>` (D11); S53's adapter maps S49's label fields to `HumanLabel`, and S49 should use the same ids. |
| Q04 | How should runs with more than 200 ledger entries be judged? | One call over a deterministic sample with labelled outputs first, plus a note saying how many were shown (R08). |
| Q05 | Should retries wait between attempts? | No wait (simple code, no clock sleep); S18's codex timeout already bounds each attempt to 10 minutes. |
| Q06 | Should judge–human agreement use Cohen's kappa? | No: the PRD field is a plain share; the record keeps the 2×2 counts so kappa can be added later (D09). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test -run 'Holistic|JudgeMaterials|JudgeSimulation|JudgeWorkflow|LedgerLines|LedgerOutput|TranscriptExcerpt|JudgeHuman' ./internal/services/... ./internal/repositories/...
go test ./internal/...
make verify
```

## 11. Research notes
- Strict schema with all keys required and `additionalProperties: false` (D06) · percent agreement with 2×2 counts kept (D09) · only compared labels count, none → unknown (R17). Details in `.work/S48/research.md`.
