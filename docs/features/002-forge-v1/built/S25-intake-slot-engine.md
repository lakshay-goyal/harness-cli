# S25 · Intake slot engine: what was built

A pure, deterministic service that decides what intake still has to ask. It adds no command, reads no files, uses no clock and logs nothing. S29 (`forge intake`) will call it.

## Files by layer
| layer | file |
|---|---|
| model | `internal/models/slot_state.go` (`SlotState`, `IntentSlotCatalog`, `IntentSlotDefinition`, `UntestableCriterion`, constants) |
| asset | `internal/assets/intent_slots.yaml` (JSON syntax, valid YAML 1.2), `internal/assets/intent_slot_assets.go` (`IntentSlotsYAML`) |
| service | `internal/services/slot_engine.go` (every feature function: `LoadIntentSlotCatalog`, `OpenSlots`, `AmbiguityScore`, `NextQuestions`, `ApplyAnswer`, `AssumeDefaults`, `FindUntestableCriteria`, `UntestableCriteria`, with their helpers below them), `slot_engine_guards.go` (answer checks and catalog checks), `slot_engine_fields.go` (intent field table, shared by several features) |

## Rules
- Ambiguity = required slots that are unfilled or not `high` confidence.
- Questions: open slots, required first, then leverage high to low, then id A-Z; at most `min(budgetLeft, 8)`.
- A recipe slot with a base slot's id changes only what it sets; it never makes a required slot optional and keeps the base intent field.
- `ApplyAnswer` checks everything before writing, so a failed answer leaves the intent unchanged. Every applied answer is also recorded as one `Assumption` per slot (`assumed: true` when the default was used).
- A question never carries a default or recommendation that is not one of its options, and repeated options (ignoring case) are dropped, so the prompter accepts it.
- All errors are `apperrors.ErrInvalidInput` (exit 2).
- Untestable criteria: empty text, missing/unknown check, judge without rubric, or a vague term (whole words, case-insensitive) with a non-judge check.

## Data on disk
None. The engine changes the in-memory intent only; S29 saves it.

## How to try it
`go test ./internal/services/ -run 'SlotCatalog|SlotEngine|OpenSlots|AmbiguityScore|NextQuestions|ApplyAnswer|AssumeDefaults|UntestableCriteria'`

Wiring is left to S28: `services.LoadIntentSlotCatalog(assets.IntentSlotsYAML)`, then `services.NewSlotEngine(catalog)`.
