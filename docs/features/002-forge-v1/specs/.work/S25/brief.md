# S25 brief · intake-slot-engine

## Task row (08-workflow.md)
| id | slug | requirements | depends on | wave | tier | Owns |
|---|---|---|---|---|---|---|
| S25 | intake-slot-engine | REQ-F01 | S04, S14, S19 | 3 | standard | `int/models/slot_state.go`, `int/services/slot_engine*`, `int/assets/intent_slots.yaml`, `int/assets/intent_slot_assets.go` (+ `docs/features/002-forge-v1/built/S25-intake-slot-engine.md`) |

Orchestrator directive: deterministic slot engine: base slot checklist from the intent schema (embedded
intent_slots.yaml) merged with recipe slots (S14), ambiguity score (required slots unfilled or
low-confidence), question budget ≤ 8 in round one ordered by leverage (autonomy, irreversible actions,
accounts first), "use defaults" recorded as assumed: true, ApplyAnswer into intent fields,
UntestableCriteria detection (vague words like "high quality" without a check).

## REQ card
REQ-F01 (PRD §7.1, §8 phase 0): Interactive intake ends in a valid, user-signed `intent.yaml` in which every
success criterion is testable. What we build: intent model + schema; **slot checklist + ambiguity score**;
typed interview; criterion tightening; sign gate. Keep it working: **ambiguity-score unit tests**.
Specs: S04, S19, S25, S29. S25 is the deterministic part; S29 (wave 4) runs the interview with it.

## PRD text (§8 phase 0, §7.1)
- "It follows a slot checklist drawn from the Intent Contract schema plus the matched recipe's domain questions."
- "Ambiguity score: the number of required slots still unfilled or low-confidence. Stop asking when the score
  reaches 0 or when the user says 'use defaults.' Defaults are stated explicitly and recorded as assumed: true."
- "Question budget: at most about 8 questions in round one. Ask the high-leverage ones first: autonomy,
  irreversible actions, accounts."
- "Tightening criteria: every success criterion is rewritten until it can be tested."
- §7.1: "Every success_criteria item must be testable: either a deterministic check or a judge rubric. Vague
  items like 'high quality' get rewritten during the interview into a form that can be checked."
- §7.1 intent fields: goal, owner_timezone, trigger, inputs, outputs, autonomy (L0–L3), constraints,
  success_criteria (id, text, check), budget, failure_policy.
- §14: L1 = approve every external effect.
- Diagram: slot checklist goal / trigger / account tier / approvals / calendar source / timezone (assumed);
  ambiguity 5 → 2 → 0; "1 assumed".

## Answers / decisions that apply
- 03-answers.json Q01 / decisions.md D01: YAML read and written only in `internal/repositories` with yaml.v3.
- D04: parallel safety; S25 changes only its Owns files.
- D06: no goroutines.

## Contracts S25 owns (06-contracts.md §5 "S24 · policy · S25 · slot engine")
```go
type SlotState struct { Slot RecipeSlot; Filled bool; Value string; Confidence string /*high|low*/; Assumed bool }
type SlotEngine interface { OpenSlots(intent *models.IntentContract, recipe *models.Recipe) []models.SlotState
    AmbiguityScore(states []models.SlotState) int; NextQuestions(states []models.SlotState, budgetLeft int) []models.Question
    ApplyAnswer(intent *models.IntentContract, slot models.RecipeSlot, answer models.Answer) error; UntestableCriteria(intent *models.IntentContract) []string }
```

## Contracts S25 depends on
- S04: `IntentContract{SchemaVersion; Goal, OwnerTimezone; Trigger IntentTrigger{Type, Every, Cron}; Inputs, Outputs []NamedSource;
  Autonomy AutonomyLevel /*L0..L3*/; CanaryRuns int; Constraints []string; SuccessCriteria []SuccessCriterion{ID, Text, Check, Rubric};
  Budget IntentBudget; FailurePolicy FailurePolicy; Assumptions []Assumption{Slot, Value, Assumed}; RegulatedDomain; RecipeID; Signature}`.
- S14: `Recipe{ID, Version, Title, Description, Keywords, Slots []RecipeSlot, Checklist, KnownLimits, Body}`;
  `RecipeSlot{ID, Question string; Options []string; Default string; Leverage int /*higher asked first*/; Required bool; IntentField string}`.
- S19: `Question{ID, Slot, Text, Kind /*single_choice|multi_choice|free_text|confirm*/; Options []QuestionOption; Default, Recommended, Why}`;
  `Answer{QuestionID string; Values []string; UsedDefault bool}`.
- S02: `internal/assets/assets.go` package exists (`//go:embed` files only).
- Exit codes (06-contracts §3): 2 `ExitCodeInvalidInput` (`ErrInvalidInput`).

## Wiring (S28, wire-wave-3)
Must build the engine from the embedded asset and hand it to S29's IntakeService (wave 4).
