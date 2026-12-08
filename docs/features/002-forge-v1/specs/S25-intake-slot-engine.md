# S25 · Intake slot engine

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 3 · **Depends on:** S04, S14, S19
- **Requirements covered:** REQ-F01
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge has no way to know what it still needs to ask before an intent can be signed. Today the code has
only the project domain (`internal/models/project_state.go:27`). There is no slot, intent, recipe or question code.
The PRD (§8 phase 0) asks for an interview that "follows a slot checklist drawn from the Intent Contract schema
plus the matched recipe's domain questions". It also asks for an **ambiguity score** ("the number of required slots
still unfilled or low-confidence"), a **question budget** ("at most about 8 questions in round one … autonomy,
irreversible actions, accounts" first), "use defaults" recorded as `assumed: true`, and success criteria that can
be tested (§7.1: vague items like "high quality" must be rewritten).

This spec builds the **deterministic** part of that interview: a pure service, `SlotEngine`, plus the embedded
base checklist `intent_slots.yaml`. It uses no model, no clock and no files. S29 (wave 4) runs the actual
interview: it calls this engine, asks through the `Prompter` (S19), and uses the LLM only to pre-fill slots and
rewrite vague criteria.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `LoadIntentSlotCatalog` is given a valid catalog document THE SYSTEM SHALL return a `models.IntentSlotCatalog` whose slots keep the file order and whose vague terms keep the file order. |
| R02 | IF the catalog document is not valid JSON, has a key the model does not know, has `schema_version` other than 1, has no slots, has a slot whose id does not match `^[a-z][a-z0-9_]*$` or repeats an earlier id, has a blank question, names an `intent_field` outside the field table (§4.4), has a default that is not one of its non-empty options, has a negative leverage, or has a blank vague term THEN THE SYSTEM SHALL return `apperrors.ErrInvalidInput` (exit 2) with field `intent_slots.yaml` and a reason that names the slot index or id. |
| R03 | THE SYSTEM SHALL embed `internal/assets/intent_slots.yaml` as `assets.IntentSlotsYAML`; it SHALL load without error, contain exactly the base slots of §4.3, and its three highest-leverage slots SHALL be `autonomy`, `irreversible_actions`, `accounts`, in that order. |
| R04 | WHEN `OpenSlots` is given a recipe THE SYSTEM SHALL return the base slots in catalog order followed by the recipe's new slots in recipe order; a recipe slot whose id matches a base slot SHALL replace that slot's question, options, default and leverage (only the ones it sets), SHALL keep the base `intent_field`, and SHALL make the slot required if either one is required; recipe slots with a blank id SHALL be skipped and a repeated recipe id SHALL keep the first one. WHEN the recipe is nil THE SYSTEM SHALL return the base slots only. |
| R05 | WHEN `OpenSlots` builds a state THE SYSTEM SHALL set `Filled`, `Value`, `Assumed` and `Confidence` from the intent by the field table (§4.4) and the intent's `Assumptions`: `Confidence` is `high` for a filled slot and `low` for an unfilled one; `Assumed` is true only when the slot is filled and its assumption entry has `assumed: true`. WHEN the intent is nil THE SYSTEM SHALL treat every slot as unfilled. |
| R06 | WHEN `AmbiguityScore` is called THE SYSTEM SHALL return the number of states whose slot is required and that are unfilled or whose confidence is not `high`. |
| R07 | WHEN `NextQuestions` is called THE SYSTEM SHALL return one question per open state (unfilled, or filled with confidence not `high`), required slots before optional ones, then by leverage from high to low, then by slot id A→Z, and at most `min(budgetLeft, RoundOneQuestionBudget)` questions, where `RoundOneQuestionBudget = 8`. IF `budgetLeft` is 0 or less THEN THE SYSTEM SHALL return an empty list. |
| R08 | WHEN `NextQuestions` builds a question THE SYSTEM SHALL set `ID` and `Slot` to the slot id, `Text` to the slot question, `Kind` to `single_choice` when the slot has options and `free_text` otherwise, one option per slot option, `Default` to the slot default, `Recommended` to the current value for a filled low-confidence slot and to the slot default otherwise, and `Why` to the fixed text of §4.6. |
| R09 | WHEN `ApplyAnswer` gets a valid answer THE SYSTEM SHALL write the value into the slot's intent field (§4.4) and SHALL add or replace exactly one `Assumption{Slot: <slot id>, Value: <values joined by ", ">, Assumed: <answer.UsedDefault>}` in `intent.Assumptions`. |
| R10 | WHEN the answer has `UsedDefault: true` THE SYSTEM SHALL use the slot's default as the only value, ignore `Values`, and record the assumption with `Assumed: true`. |
| R11 | IF `ApplyAnswer` gets a nil intent, a slot with a blank id, an answer whose `QuestionID` is set and differs from the slot id, `UsedDefault` for a slot with no default, no non-blank value, a value that is not one of the slot's options, or more than one value for a single-value field THEN THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) naming the field of §4.5 and SHALL leave the intent unchanged. |
| R12 | IF the value for `autonomy` is not `L0`–`L3`, the value for `trigger.type` is not `schedule`, `webhook`, `poll` or `manual`, the value for `canary_runs` is not a whole number of at least 1, or the slot's `intent_field` is not in the field table THEN `ApplyAnswer` SHALL return `ErrInvalidInput` (exit 2) and SHALL leave the intent unchanged. |
| R13 | WHEN `AssumeDefaults` is called THE SYSTEM SHALL apply `Answer{QuestionID: <slot id>, UsedDefault: true}` to every unfilled state whose slot has a non-blank default, in state order, and return those slot ids; unfilled slots without a default SHALL stay unfilled. IF one apply fails THEN THE SYSTEM SHALL stop and return that error. |
| R14 | WHEN `FindUntestableCriteria` is called THE SYSTEM SHALL return, in intent order, one `UntestableCriterion` for each success criterion that has blank text (`empty_text`), a blank check (`missing_check`), a check other than `deterministic`, `judge` or `simulated-clock` (`unknown_check`), check `judge` with a blank rubric (`judge_without_rubric`), or a non-judge check whose text contains a vague term from the catalog (`vague_term`), using the first rule that matches; `UntestableCriteria` SHALL return the ids of that list. A blank criterion id SHALL be reported as `success_criteria[<index>]`. A nil intent SHALL give an empty list. |
| R15 | THE SYSTEM SHALL compute every engine result only from its arguments and the catalog (no files, clock, randomness or logging), return the same result for the same input, and never reorder or change the `states` slice it is given. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The base checklist is data in `internal/assets/intent_slots.yaml`, embedded with `//go:embed`; the engine is built from it once. | 08-workflow.md S25 Owns; 05-architecture.md §2 (`internal/assets` holds `//go:embed` files only) |
| D02 | `intent_slots.yaml` is written in JSON syntax, which is valid YAML 1.2, and is decoded with `encoding/json` (with unknown keys rejected) in `services`. No yaml.v3 import outside repositories. A later spec may move decoding into a repository with yaml.v3 without changing the file. | decisions.md D01; https://yaml.org/spec/1.2.2/ (research.md §2); open question Q01 |
| D03 | Ambiguity = required slots that are unfilled or not `high` confidence. Assumed defaults count as filled with high confidence, so "use defaults" can bring the score to 0. | PRD §8 phase 0 ("required slots still unfilled or low-confidence"; diagram: ambiguity 0 with "1 assumed") |
| D04 | The engine never marks a value low-confidence itself. Values from the intent file or from an answer are `high`. S29 sets `Confidence: low` on states it pre-filled from free text, before it calls `AmbiguityScore`/`NextQuestions`. A low-confidence slot is asked again as a confirmation question. | 06-contracts.md §5 (`Confidence string /*high|low*/` on `SlotState`, the engine's own model); research.md §3 |
| D05 | Question budget constant `RoundOneQuestionBudget = 8`; order = required first, then leverage high→low, then id A→Z. Base leverage puts autonomy (100), irreversible actions (95), accounts (90) first. | PRD §8 phase 0 ("at most about 8 … autonomy, irreversible actions, accounts"); 06-contracts.md §5 S14 (`Leverage int /*higher asked first*/`) |
| D06 | Every applied answer is also recorded in `intent.Assumptions` as one entry per slot, with `Assumed` = whether the default was used. That is how slots without a structured intent field (accounts, outputs, budget …) are remembered, and how the defaults show up as `assumed: true`. | 06-contracts.md §5 S04 (`Assumption{Slot, Value, Assumed bool}`); PRD §8 ("Defaults are stated explicitly and recorded as assumed: true") |
| D07 | The engine writes only intent fields whose Go names are fixed in 06-contracts.md (§4.4 table). Slots for `inputs`, `outputs`, `budget` and failure notification have an empty `intent_field` and are kept in `Assumptions` only. | 06-contracts.md §5 S04 (inner fields of `NamedSource`, `IntentBudget`, `FailurePolicy` not defined); open question Q04 |
| D08 | A recipe slot can change how a base slot is asked, but it can never make a required slot optional, and it cannot move the base slot to another intent field. | PRD §8 ("a recipe adds domain-specific slots"); 05-architecture.md §8.1 (fail closed) |
| D09 | `ApplyAnswer` checks everything before it changes the intent, so a failed answer leaves the intent as it was. | .claude/rules/simple-code.md "Production-ready"; edge-case checklist "failure halfway through" |
| D10 | Untestable-criterion detection is a fixed lexical dictionary of vague terms (stored in the catalog), matched as whole words, case-insensitive. A vague term is acceptable only when the criterion is checked by a judge with a rubric. | PRD §7.1 ("either a deterministic check or a judge rubric"; "high quality"); research.md §1 (ISO 29148 smells, ARM/QuARS dictionaries) |
| D11 | All engine errors are `apperrors.ErrInvalidInput` (exit 2). S25 owns no `apperrors` file. | 08-workflow.md S25 Owns; `internal/apperrors/validation_errors.go:6`; open question Q02 |
| D12 | The engine is a pure decision component: no logger. Its caller (S29's `IntakeService`) logs and returns the typed error, so the logging rule holds at the service boundary. | `internal/services/project_service.go:60` (log at the service boundary); 05-architecture.md §9 (the phase service does steps 1–6) |
| D13 | The `autonomy` default is `L1` (approve every external effect). The `irreversible_actions` default is "treat every external write as irreversible". Both are the fail-closed choice. | PRD §14 (L1 definition); 05-architecture.md §8.1; open question Q05 |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. It refines 06-contracts.md §5
"S25 · slot engine" by adding `LoadIntentSlotCatalog`, `NewSlotEngine`, `AssumeDefaults`, `FindUntestableCriteria`,
`RoundOneQuestionBudget` and the models `IntentSlotCatalog`, `IntentSlotDefinition`, `UntestableCriterion`.
Nothing in 06-contracts.md is renamed.

### 4.1 Models (`internal/models/slot_state.go`)
```go
// CurrentIntentSlotCatalogSchemaVersion is the version of intent_slots.yaml.
const CurrentIntentSlotCatalogSchemaVersion = 1

// Slot confidence values.
const (
    SlotConfidenceHigh = "high"
    SlotConfidenceLow  = "low"
)

// Codes of UntestableCriterion.Code.
const (
    UntestableCodeEmptyText          = "empty_text"
    UntestableCodeMissingCheck       = "missing_check"
    UntestableCodeUnknownCheck       = "unknown_check"
    UntestableCodeJudgeWithoutRubric = "judge_without_rubric"
    UntestableCodeVagueTerm          = "vague_term"
)

// SlotState is one checklist slot and how far the interview has filled it (06-contracts.md §5).
type SlotState struct {
    Slot       RecipeSlot `json:"slot"`
    Filled     bool       `json:"filled"`
    Value      string     `json:"value"`
    Confidence string     `json:"confidence"` // high | low
    Assumed    bool       `json:"assumed"`
}

// IntentSlotCatalog is the decoded intent_slots.yaml: the base checklist and the vague-term dictionary.
type IntentSlotCatalog struct {
    SchemaVersion int                    `json:"schema_version"`
    Slots         []IntentSlotDefinition `json:"slots"`
    VagueTerms    []string               `json:"vague_terms"`
}

// IntentSlotDefinition is one base slot as written in intent_slots.yaml.
type IntentSlotDefinition struct {
    ID          string   `json:"id"`
    Question    string   `json:"question"`
    Options     []string `json:"options"`
    Default     string   `json:"default"`
    Leverage    int      `json:"leverage"`
    Required    bool     `json:"required"`
    IntentField string   `json:"intent_field"`
}

// UntestableCriterion names one success criterion that cannot be tested yet, and why.
type UntestableCriterion struct {
    ID     string `json:"id"`     // SC id, or success_criteria[<index>] when blank
    Code   string `json:"code"`   // one of the UntestableCode… constants
    Term   string `json:"term"`   // the vague term found; empty for other codes
    Reason string `json:"reason"` // plain-English sentence, see §4.7
}
```
The engine's own models use their own json tags, so S25 does not depend on the tags S14 chose for `RecipeSlot`.

### 4.2 Service (`internal/services/slot_engine*.go`)
```go
// RoundOneQuestionBudget is the most questions the first interview round may ask (PRD §8 phase 0).
const RoundOneQuestionBudget = 8

// SlotEngine is the deterministic part of intake: which slots are open, how ambiguous the intent is,
// what to ask next, how an answer lands in the intent, and which criteria are untestable.
type SlotEngine interface {
    OpenSlots(intent *models.IntentContract, recipe *models.Recipe) []models.SlotState
    AmbiguityScore(states []models.SlotState) int
    NextQuestions(states []models.SlotState, budgetLeft int) []models.Question
    ApplyAnswer(intent *models.IntentContract, slot models.RecipeSlot, answer models.Answer) error
    UntestableCriteria(intent *models.IntentContract) []string
    // added by S25:
    AssumeDefaults(intent *models.IntentContract, states []models.SlotState) ([]string, error)
    FindUntestableCriteria(intent *models.IntentContract) []models.UntestableCriterion
}

type slotEngine struct {
    baseSlots  []models.RecipeSlot // converted from the catalog, catalog order
    vagueTerms [][]string          // each term split into lower-case words
}

// LoadIntentSlotCatalog decodes and checks an intent_slots.yaml document (R01, R02).
func LoadIntentSlotCatalog(document []byte) (models.IntentSlotCatalog, error)

// NewSlotEngine builds the engine from a catalog that LoadIntentSlotCatalog returned.
func NewSlotEngine(catalog models.IntentSlotCatalog) SlotEngine
```
Wiring (S28) does: `catalog, err := services.LoadIntentSlotCatalog(assets.IntentSlotsYAML)`; on error it returns
the error from app construction (Q07); then `slotEngine := services.NewSlotEngine(catalog)`, which S36 hands to S29's
`IntakeService`.

### 4.3 Embedded asset (`internal/assets/intent_slots.yaml`, `internal/assets/intent_slot_assets.go`)
```go
// internal/assets/intent_slot_assets.go
// IntentSlotsYAML is the base intake checklist and vague-term dictionary (decoded by services.LoadIntentSlotCatalog).
//go:embed intent_slots.yaml
var IntentSlotsYAML []byte
```
The file is JSON syntax (valid YAML 1.2, D02). Its full content, which the builder writes exactly:
```json
{
  "schema_version": 1,
  "slots": [
    {"id": "autonomy", "question": "How much may the workflow do without asking you? L0: drafts only. L1: you approve every external effect. L2: you approve the first runs, then it runs on its own with monitors. L3: fully automatic with monitors and a kill switch.", "options": ["L0", "L1", "L2", "L3"], "default": "L1", "leverage": 100, "required": true, "intent_field": "autonomy"},
    {"id": "irreversible_actions", "question": "Which of its actions cannot be undone, such as sending email, posting, paying or deleting?", "options": [], "default": "treat every external write as irreversible", "leverage": 95, "required": true, "intent_field": ""},
    {"id": "accounts", "question": "Which accounts or services will it use, and whose accounts are they?", "options": [], "default": "", "leverage": 90, "required": true, "intent_field": ""},
    {"id": "goal", "question": "In one sentence, what should the workflow achieve?", "options": [], "default": "", "leverage": 80, "required": true, "intent_field": "goal"},
    {"id": "schedule", "question": "When should it run? For example: weekday 08:00, daily 09:30, every 2 hours.", "options": [], "default": "", "leverage": 70, "required": true, "intent_field": "trigger.every"},
    {"id": "outputs", "question": "Where should the results go?", "options": [], "default": "", "leverage": 60, "required": true, "intent_field": ""},
    {"id": "inputs", "question": "What does it read from, such as a sheet, a feed or a folder?", "options": [], "default": "none", "leverage": 50, "required": false, "intent_field": ""},
    {"id": "budget", "question": "What is the most it may spend on model calls per month, in US dollars?", "options": [], "default": "", "leverage": 40, "required": true, "intent_field": ""},
    {"id": "owner_timezone", "question": "Which time zone should its schedule use? For example: Europe/Berlin.", "options": [], "default": "UTC", "leverage": 30, "required": true, "intent_field": "owner_timezone"},
    {"id": "failure_notify", "question": "How should it tell you when something fails?", "options": [], "default": "", "leverage": 20, "required": false, "intent_field": ""},
    {"id": "constraints", "question": "Is there any rule it must always follow?", "options": [], "default": "", "leverage": 10, "required": false, "intent_field": "constraints"}
  ],
  "vague_terms": [
    "high quality", "good", "better", "best", "nice", "great", "engaging", "professional", "appropriate",
    "as needed", "if possible", "as far as possible", "user friendly", "easy", "fast", "quickly",
    "efficient", "reliable", "robust", "relevant", "timely", "seamless", "optimal", "minimal", "significant", "etc"
  ]
}
```
Slot fields come from PRD §7.1 (goal, owner_timezone, trigger, inputs, outputs, autonomy, constraints, budget,
failure_policy) and PRD §8 (irreversible actions, accounts). The question texts, leverage numbers and defaults are
the safe defaults of Q05.

### 4.4 Intent field table (`internal/services/slot_engine_fields.go`)
| `intent_field` | slot is filled when | `ApplyAnswer` writes | value check (R12) | values |
|---|---|---|---|---|
| `goal` | `strings.TrimSpace(Goal) != ""` | `Goal = value` | — | one |
| `owner_timezone` | `OwnerTimezone != ""` | `OwnerTimezone = value` | — | one |
| `trigger.type` | `Trigger.Type != ""` | `Trigger.Type = value` | `schedule`, `webhook`, `poll`, `manual` | one |
| `trigger.every` | `Trigger.Every != ""` or `Trigger.Cron != ""` or (`Trigger.Type != ""` and `Trigger.Type != "schedule"`) | `Trigger.Every = value`; if `Trigger.Type == ""` then `Trigger.Type = "schedule"` | — | one |
| `trigger.cron` | `Trigger.Cron != ""` | `Trigger.Cron = value`; if `Trigger.Type == ""` then `Trigger.Type = "schedule"` | — | one |
| `autonomy` | `Autonomy != ""` | `Autonomy = models.AutonomyLevel(value)` | `L0`, `L1`, `L2`, `L3` | one |
| `canary_runs` | `CanaryRuns > 0` | `CanaryRuns = strconv.Atoi(value)` | whole number ≥ 1 | one |
| `constraints` | `len(Constraints) > 0` | append each value that is not already in the list | — | many |
| `""` (empty) | an `Assumption` with this slot id and a non-blank value exists | nothing (assumption only) | — | many |

`Value` of a state: the field as text (`CanaryRuns` with `strconv.Itoa`; `Constraints` joined by `"; "`; for an
empty field, the assumption's value). Slot schedule text is not parsed here: S04's `ValidateIntent` checks it
(S25 does not depend on S10). An `intent_field` not in this table is treated like the empty field when reading
(so `OpenSlots` never fails) and is rejected when writing (R12).

### 4.5 Errors (all `apperrors.ErrInvalidInput`, exit 2; `internal/apperrors/validation_errors.go:12`)
| case | `Field` | `Reason` |
|---|---|---|
| catalog not valid JSON / unknown key | `intent_slots.yaml` | `is not a valid slot catalog: <decoder message>` |
| catalog schema version | `intent_slots.yaml` | `schema_version must be 1, got <n>` |
| catalog without slots | `intent_slots.yaml` | `has no slots` |
| bad slot (R02) | `intent_slots.yaml` | `slots[<i>] (<id>): <rule>` e.g. `slots[3] (goal): id "goal" is repeated` |
| blank vague term | `intent_slots.yaml` | `vague_terms[<i>] is blank` |
| nil intent | `intent` | `is required` |
| blank slot id | `slot` | `is required` |
| question id mismatch | `answer.question_id` | `"<qid>" does not belong to slot "<id>"` |
| default asked but none | `answer.<slot id>` | `has no default; please answer it` |
| no value | `answer.<slot id>` | `an answer is required` |
| value not an option | `answer.<slot id>` | `must be one of: <options joined by ", ">` |
| too many values | `answer.<slot id>` | `expects one value, got <n>` |
| bad autonomy / trigger type / canary | `answer.<slot id>` | `must be one of: L0, L1, L2, L3` · `must be one of: schedule, webhook, poll, manual` · `must be a whole number of at least 1` |
| unknown intent field | `slots.<slot id>.intent_field` | `unknown intent field "<field>"` |

### 4.6 Questions (`internal/services/slot_engine_questions.go`)
| state | `Why` (exact text) | `Recommended` |
|---|---|---|
| filled, confidence not `high` | `Forge read "<value>" from your request. Confirm it or give the right value.` | current value |
| unfilled, required | `Forge needs this before it can design the workflow.` | slot default |
| unfilled, optional | `Optional. Choose the default to skip it.` | slot default |

Each option becomes one `models.QuestionOption` whose value and label are both the option text (Q03).
The engine never builds a `multi_choice` question (R08), so S19's check "no `multi_choice` option value contains `,`"
(S19 §4 row 7) cannot fail on its output. The base catalog's options (`L0`–`L3`) contain no comma either.
Example: the base `autonomy` slot, unfilled, gives
`Question{ID: "autonomy", Slot: "autonomy", Text: "How much may …", Kind: "single_choice", Options: [L0, L1, L2, L3], Default: "L1", Recommended: "L1", Why: "Forge needs this before it can design the workflow."}`.

### 4.7 Untestable criteria (`internal/services/slot_engine_criteria.go`)
Words are the runs of Unicode letters and digits (`unicode.IsLetter`/`unicode.IsDigit`), lower-cased with
`strings.ToLower`. A term matches when its words appear next to each other, in order, in the criterion text. So
"User-Friendly" matches `user friendly`, and "goodness" does not match `good`. Reason texts:
`has no text` · `has no check; use deterministic, judge or simulated-clock` · `check "<check>" is not one of deterministic, judge, simulated-clock` ·
`uses a judge but names no rubric` · `uses the vague term "<term>"; give a measurable threshold or check it with a judge rubric`.
Example: `SC3 {Text: "posts are high quality", Check: "deterministic"}` →
`UntestableCriterion{ID: "SC3", Code: "vague_term", Term: "high quality", Reason: "uses the vague term \"high quality\"; …"}`.
When a text holds several terms, the first term in catalog order is reported.

### 4.8 Command surface
None. S25 adds no command; `forge intake` (S29) uses the engine.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/slot_state.go | new | model | §4.1 structs and constants | internal/models/project_state.go |
| 2 | internal/assets/intent_slots.yaml | new | asset | §4.3 content, exactly | — |
| 3 | internal/assets/intent_slot_assets.go | new | asset | `//go:embed intent_slots.yaml` → `IntentSlotsYAML` | internal/assets/intent_schema_assets.go (S04) |
| 4 | internal/services/slot_engine_catalog.go | new | service | `LoadIntentSlotCatalog`: `json.Decoder` with `DisallowUnknownFields`, then one small check function per R02 rule | internal/services/project_service_guards.go (one rule per function) |
| 5 | internal/services/slot_engine_fields.go | new | service | the §4.4 table: `isIntentFieldKnown`, `readIntentField`, `checkIntentFieldValue`, `writeIntentField`, `upsertAssumption` | — |
| 6 | internal/services/slot_engine.go | new | service | package-level `RoundOneQuestionBudget`, interface, struct, `NewSlotEngine` (catalog → `[]models.RecipeSlot`, terms → words), `OpenSlots` + merge, `AmbiguityScore`, `ApplyAnswer`, `AssumeDefaults` | internal/services/project_service.go |
| 7 | internal/services/slot_engine_guards.go | new | service | `guardAnswerBelongsToSlot`, `resolveAnswerValues`, `guardValuesAreOptions`, `guardValueCount` | internal/services/project_service_guards.go |
| 8 | internal/services/slot_engine_questions.go | new | service | `NextQuestions`: filter, sort with `sort.SliceStable` on a copy, cap, build questions (§4.6) | — |
| 9 | internal/services/slot_engine_criteria.go | new | service | `FindUntestableCriteria`, `UntestableCriteria`, word splitting and term matching (§4.7) | — |
| 10 | internal/services/slot_engine_*_test.go | new | test | §7 rows | internal/services/project_service_test.go |
| 11 | docs/features/002-forge-v1/built/S25-intake-slot-engine.md | new | docs | what was built: files, exported names, the asset, the rules | — |

Every function stays ≤ 40 lines and ≤ 2 levels of `if`. No generics, goroutines or `init()`. Sorting works on a
copy so R15 holds.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | catalog with a repeated slot id (JSON allows it, YAML forbids it) | `ErrInvalidInput`, reason `slots[<i>] (<id>): id "<id>" is repeated`, exit 2 |
| E02 | catalog with an extra key such as `"why"` | `ErrInvalidInput`, `is not a valid slot catalog: json: unknown field "why"` |
| E03 | catalog `schema_version: 0` (old or missing) | `ErrInvalidInput`, `schema_version must be 1, got 0` |
| E04 | recipe slot `autonomy` with `required: false` and `intent_field: ""` | merged slot stays required and keeps `intent_field: autonomy` (D08) |
| E05 | recipe has two slots `account_tier` | the first is kept; the second is ignored |
| E06 | recipe slot with blank id | skipped; no state for it |
| E07 | intent has `Trigger.Type: "manual"` and no `Every` | `schedule` slot counts as filled; it is not asked |
| E08 | intent has `Assumption{Slot: "goal", Value: "x"}` but `Goal: ""` | `goal` is unfilled: the intent field wins over the assumption |
| E09 | answer `"  "` for `accounts` | `ErrInvalidInput` `answer.accounts: an answer is required`; intent unchanged |
| E10 | answer `"L9"` for `autonomy` | `ErrInvalidInput` `must be one of: L0, L1, L2, L3`; `Autonomy` and `Assumptions` unchanged |
| E11 | recipe overrides `autonomy` options to `always`, `first 10`, `never`; user picks `always` | passes the option check, fails the autonomy value check (R12) → `ErrInvalidInput`; intent unchanged |
| E12 | `canary_runs` answers `"abc"`, `"0"`, `"-3"` | each → `ErrInvalidInput` `must be a whole number of at least 1` |
| E13 | same slot answered twice | one `Assumption` entry for the slot with the second value; field holds the second value |
| E14 | `constraints` answered `["no DMs"]` then `["no DMs", "max 3 a day"]` | `Constraints` = `["no DMs", "max 3 a day"]` (no duplicate) |
| E15 | `UsedDefault: true` and `Values: ["L3"]` for `autonomy` | value is the default `L1`; `Assumed: true` |
| E16 | `UsedDefault: true` for `accounts` (no default) | `ErrInvalidInput` `answer.accounts: has no default; please answer it` |
| E17 | `NextQuestions(states, 0)` and `NextQuestions(states, -1)` | empty list |
| E18 | `NextQuestions(states, 20)` with 11 open slots | 8 questions |
| E19 | `AssumeDefaults` on a fresh intent | assumes `autonomy`, `irreversible_actions`, `inputs`, `owner_timezone` (the slots with defaults), in that order; `accounts`, `goal`, `schedule`, `outputs`, `budget` stay open, so the score is 5 |
| E20 | `AssumeDefaults` hits a recipe slot whose default fails a check | returns the error; defaults applied before it stay in the intent, so S29 must not save the intent after this error |
| E21 | criterion `"User-Friendly digest"` with check `deterministic` | `vague_term`, term `user friendly` |
| E22 | criterion `"posts sound professional"` with check `judge` and rubric `rubric/voice.md` | testable (not reported) |
| E23 | criterion with blank id at index 2 and missing check | id `success_criteria[2]`, code `missing_check` |
| E24 | intent with no success criteria | empty list (S04/S29 decide whether zero criteria is allowed) |
| E25 | unicode text `"Qualität ist gut"` | words `qualität`, `ist`, `gut`; no base term matches |
| E26 | nil intent to `OpenSlots` / `FindUntestableCriteria` | all slots unfilled / empty list; no panic |
| E27 | states slice given to `NextQuestions` | its order and contents are the same after the call |
| E28 | answer `QuestionID: "budget"` passed with slot `accounts` | `ErrInvalidInput` field `answer.question_id` |

## 7. Test plan (TDD order)
All tests are unit tests in package `services` (no command is added). They use real models, no fakes, and no
clock or logger. Helpers live in the test files: `newTestSlotEngine(t)` loads `assets.IntentSlotsYAML`;
`newTestIntent()` returns an empty `*models.IntentContract`; `findState(states, id)` picks one state.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestLoadIntentSlotCatalogKeepsSlotAndTermOrder | internal/services/slot_engine_catalog_test.go | a small valid document decodes; order kept |
| T02 | R02 | unit | TestLoadIntentSlotCatalogRejectsBrokenDocuments | internal/services/slot_engine_catalog_test.go | table: bad JSON, unknown key (E02), version 0 (E03), no slots, bad id, repeated id (E01), blank question, unknown intent_field, default not in options, negative leverage, blank vague term → each `ErrInvalidInput`, field `intent_slots.yaml`, reason names the slot |
| T03 | R03 | unit | TestEmbeddedIntentSlotCatalogLoadsWithTheBaseSlots | internal/services/slot_engine_catalog_test.go | `assets.IntentSlotsYAML` loads; slot ids equal the §4.3 list |
| T04 | R03 | unit | TestEmbeddedCatalogAsksAutonomyIrreversibleActionsAndAccountsFirst | internal/services/slot_engine_catalog_test.go | top three by leverage, in order |
| T05 | R04 | unit | TestOpenSlotsWithoutRecipeReturnsBaseSlotsInOrder | internal/services/slot_engine_test.go | nil recipe |
| T06 | R04 | unit | TestOpenSlotsAppendsNewRecipeSlotsAfterBaseSlots | internal/services/slot_engine_test.go | `account_tier`, `approvals` come after the base slots |
| T07 | R04 | unit | TestOpenSlotsRecipeOverrideNeverMakesARequiredSlotOptional | internal/services/slot_engine_test.go | E04: question/default replaced, required and intent_field kept |
| T08 | R04 | unit | TestOpenSlotsSkipsBlankAndRepeatedRecipeSlotIDs | internal/services/slot_engine_test.go | E05, E06 |
| T09 | R05 | unit | TestOpenSlotsReadsFilledValuesFromTheIntent | internal/services/slot_engine_test.go | table over every §4.4 row: filled/value/confidence high; E07 manual trigger; E08 field wins |
| T10 | R05 | unit | TestOpenSlotsMarksAssumedOnlyForAssumedEntries | internal/services/slot_engine_test.go | assumption `assumed: true` → `Assumed`; `false` → not assumed |
| T11 | R05 | unit | TestOpenSlotsWithNilIntentLeavesEverySlotOpen | internal/services/slot_engine_test.go | E26 |
| T12 | R06 | unit | TestAmbiguityScoreCountsRequiredSlotsThatAreOpenOrLowConfidence | internal/services/slot_engine_test.go | table: all open = 8 on the base catalog (8 required slots); optional open not counted; filled low counts; filled with blank confidence counts; assumed counts as filled |
| T13 | R07 | unit | TestNextQuestionsAsksRequiredSlotsFirstByLeverage | internal/services/slot_engine_questions_test.go | first three ids are autonomy, irreversible_actions, accounts; required before optional; ties by id |
| T14 | R07 | unit | TestNextQuestionsNeverReturnsMoreThanTheBudget | internal/services/slot_engine_questions_test.go | table: budget 0 and -1 → empty (E17); 3 → 3; 20 → 8 (E18) |
| T15 | R07 | unit | TestNextQuestionsSkipsFilledAndAssumedSlots | internal/services/slot_engine_questions_test.go | filled high and assumed slots are not asked |
| T16 | R08 | unit | TestNextQuestionsBuildsTypedQuestionsFromSlots | internal/services/slot_engine_questions_test.go | §4.6 example for `autonomy` (single_choice, options, default, why); `accounts` is free_text |
| T17 | R08 | unit | TestNextQuestionsConfirmsLowConfidenceValues | internal/services/slot_engine_questions_test.go | filled low slot → confirmation why text, `Recommended` = current value |
| T18 | R09 | unit | TestApplyAnswerWritesTheIntentFieldAndRecordsTheAnswer | internal/services/slot_engine_test.go | table over every §4.4 row; `trigger.every` sets type `schedule`; assumption `Assumed: false` |
| T19 | R09 | unit | TestApplyAnswerTwiceKeepsOneAssumptionPerSlot | internal/services/slot_engine_test.go | E13, E14 |
| T20 | R10 | unit | TestApplyAnswerWithUseDefaultRecordsAssumedTrue | internal/services/slot_engine_test.go | E15: `L1`, `Assumed: true`, values ignored |
| T21 | R11 | unit | TestApplyAnswerRejectsBadAnswersAndLeavesTheIntentUnchanged | internal/services/slot_engine_test.go | table: nil intent, blank slot id, question id mismatch (E28), default asked but none (E16), blank value (E09), value not an option, two values for `goal` → `ErrInvalidInput` with the §4.5 field; intent deep-equal to its copy before the call |
| T22 | R12 | unit | TestApplyAnswerRejectsValuesTheIntentFieldCannotHold | internal/services/slot_engine_test.go | table: autonomy `L9` (E10), recipe-overridden autonomy `always` (E11), trigger.type `email`, canary `abc`/`0`/`-3` (E12), unknown intent field → `ErrInvalidInput`; intent unchanged |
| T23 | R13 | unit | TestAssumeDefaultsFillsOnlySlotsThatHaveDefaults | internal/services/slot_engine_test.go | E19: returned ids, `Assumed: true` entries, ambiguity 5 afterwards |
| T24 | R13 | unit | TestAssumeDefaultsStopsAtTheFirstFailingDefault | internal/services/slot_engine_test.go | E20: recipe slot `canary_runs` default `"many"` → `ErrInvalidInput`; earlier defaults applied |
| T25 | R14 | unit | TestFindUntestableCriteriaReportsEachRule | internal/services/slot_engine_criteria_test.go | table: empty text, missing check, unknown check `manual`, judge without rubric, vague term with deterministic, E21 hyphen, E23 blank id |
| T26 | R14 | unit | TestFindUntestableCriteriaAcceptsMeasurableAndRubricBackedCriteria | internal/services/slot_engine_criteria_test.go | PRD §7.1 SC1, SC2, SC4 and E22 → empty; "goodness" does not match "good"; E25 unicode |
| T27 | R14 | unit | TestUntestableCriteriaReturnsTheIDsInIntentOrder | internal/services/slot_engine_criteria_test.go | ids only, intent order; nil intent and no criteria → empty (E24, E26) |
| T28 | R15 | unit | TestSlotEngineResultsAreRepeatableAndDoNotChangeTheInput | internal/services/slot_engine_questions_test.go | E27: `NextQuestions` twice gives equal results; the states slice is deep-equal to a copy taken before |
| T29 | R03 | e2e (handed to wire-wave-3) | TestForgeStartsWithTheEmbeddedSlotCatalog | tests/e2e/wave_03_e2e_test.go | after S28 loads the catalog in app construction, `forge version` in `t.TempDir()` exits 0 with empty stderr |
| T30 | R09, R10 | e2e (handed to wire-wave-4 with S29) | TestIntakeWithUseDefaultsRecordsAssumedSlots | tests/e2e/wave_04_e2e_test.go | `forge intake "<goal>" --use-defaults --answers <file>` writes `intent.yaml` whose assumptions include `autonomy` with `assumed: true` |

## 8. Out of scope
- The interview itself: asking questions, LLM pre-fill, rewriting vague criteria, the sign gate (S29).
- The use-policy check and forcing L1 for regulated domains (S24, applied by S29).
- Validating the schedule text, the time zone name, and the whole intent (S04 `ValidateIntent`).
- Writing `inputs`, `outputs`, `budget` and `failure_policy` as structured intent fields (S29 from the assumptions; Q04).
- Detecting the user's local time zone (Q06).
- Saving anything: the engine changes the in-memory intent only; S29 saves it through `IntentRepository`.
- **Wiring (S28, wire-wave-3) must:** call `services.LoadIntentSlotCatalog(assets.IntentSlotsYAML)`, return its
  error from app construction (S28 wraps it in `ErrBuildingApplication`, exit 1, S28 R03), build `services.NewSlotEngine(catalog)`, keep it on `App` as `SlotEngine services.SlotEngine`
  for S36 to pass to S29's `IntakeService`, and add T29 to `tests/e2e/wave_03_e2e_test.go`. No command to register.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | S25 owns no repository file, but D01 allows yaml.v3 only in repositories. Where is `intent_slots.yaml` decoded? | JSON-syntax YAML 1.2, decoded with `encoding/json` in `services/slot_engine_catalog.go` (D02). A later spec may add `internal/repositories/intent_slot_repository.go` with yaml.v3; the file stays valid. |
| Q02 | S25 owns no `apperrors` file. Should a broken catalog be an internal error (exit 1) instead of `ErrInvalidInput` (exit 2)? | `ErrInvalidInput` for everything (D11). T03 makes a broken embedded catalog a failing test, so it cannot ship. |
| Q03 | `models.QuestionOption`'s fields are not in 06-contracts.md. | The builder uses S19 §4's field names. Value and label are both the option text. |
| Q04 | The inner fields of `NamedSource`, `IntentBudget` and `FailurePolicy` are not in 06-contracts.md. | Those slots have an empty `intent_field` and live in `Assumptions` only (D07). |
| Q05 | The base slot list, question texts, leverage numbers and defaults are not fixed by the PRD. | The §4.3 table: fields from PRD §7.1, first three from PRD §8, fail-closed defaults (D13), `owner_timezone` default `UTC`, `inputs` default `none`. |
| Q06 | Should the `owner_timezone` default be the machine's time zone? (PRD diagram: "timezone (assumed)".) | Catalog default `UTC`. S29 may pre-fill `OwnerTimezone` from the machine before it calls `OpenSlots`. |
| Q07 | What should wiring do if the embedded catalog fails to load? | Return the error from app construction; never ignore it (rule "never ignore an error"). |

## 10. Verification
```bash
go build ./... && go vet ./...
gofmt -l internal/models internal/services internal/assets
go test ./internal/services/... -run 'SlotCatalog|SlotEngine|OpenSlots|AmbiguityScore|NextQuestions|ApplyAnswer|AssumeDefaults|UntestableCriteria'
go test ./internal/...
make verify
```

## 11. Research notes
- Vague-term dictionary in the asset, whole-word matching, judge rubric as the only way to keep a vague term (D10) → `.work/S25/research.md` §1.
- JSON-syntax YAML so no yaml.v3 import outside repositories, plus a duplicate-id check (D02, E01) → `.work/S25/research.md` §2.
- Low confidence is set by the caller and re-asked as a confirmation question (D04, R08) → `.work/S25/research.md` §3.
