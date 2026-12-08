# S25 cases

## EARS requirements (draft; final wording in the spec §2)
- R01 WHEN `LoadIntentSlotCatalog` gets a valid document THE SYSTEM SHALL return the catalog with slots in file order and the vague-term list. (src: brief, PRD §8 phase 0 "slot checklist drawn from the Intent Contract schema")
- R02 IF the document is not valid JSON, has an unknown key, a schema_version other than 1, no slots, a bad/duplicate slot id, a blank question, an unknown intent_field, a default not among its options, a negative leverage, or a blank vague term THEN THE SYSTEM SHALL return ErrInvalidInput (exit 2) whose field is `intent_slots.yaml` and whose reason names the slot. (src: errors rule; research §2 duplicate keys)
- R03 THE SYSTEM SHALL embed an `intent_slots.yaml` that loads, holds the base slots of PRD §7.1, and whose three highest-leverage slots are autonomy, irreversible_actions, accounts. (src: PRD §8 phase 0)
- R04 WHEN OpenSlots merges recipe slots THE SYSTEM SHALL append new slots after base slots, let a same-id recipe slot replace question/options/default/leverage, keep the base intent_field, and never turn a required slot optional; blank ids skipped, duplicates first-wins; nil recipe = base only.
- R05 WHEN OpenSlots builds states THE SYSTEM SHALL compute Filled/Value/Assumed/Confidence from the intent (field table) and Assumptions; nil intent = nothing filled.
- R06 AmbiguityScore = number of required states that are unfilled or not high confidence. (PRD §8)
- R07 NextQuestions: open states (unfilled or not high), required first, then leverage desc, then id asc; at most min(budgetLeft, 8); budgetLeft ≤ 0 → empty. (PRD §8 budget + order)
- R08 Question built from slot: ID=Slot=slot id, kind single_choice if options else free_text, options, default, recommended (current value for confirmations, else default), why.
- R09 ApplyAnswer writes the mapped field and upserts Assumption{slot, value, assumed=UsedDefault}.
- R10 UsedDefault → slot default, assumed true. (PRD "recorded as assumed: true")
- R11 ApplyAnswer errors → ErrInvalidInput; intent unchanged.
- R12 field validation: autonomy L0..L3, trigger.type schedule|webhook|poll|manual, canary_runs positive integer, unknown intent field.
- R13 AssumeDefaults fills every unfilled slot that has a default, returns their ids; slots without a default stay open. (PRD "use defaults")
- R14 FindUntestableCriteria / UntestableCriteria rules: empty text, missing check, unknown check, judge without rubric, vague term without judge. (PRD §7.1, research §1)
- R15 Pure and deterministic: no I/O, no clock, no randomness; inputs (states slice) not reordered.

## Edge cases (edge-case-finder checklist)
- empty/blank/unicode: blank answer value → "an answer is required"; whitespace trimmed; "User-Friendly" matches "user friendly"; unicode text "Qualität" tokenizes as one word; very long criterion text works (no limit here; S04 validates length).
- missing/corrupt: corrupt embedded doc → R02 error; old schema_version 0 → R02.
- twice: ApplyAnswer twice for the same slot → one Assumption entry (upsert), field holds the second value; constraints answer twice → no duplicate constraint.
- half-way failure: ApplyAnswer validates before mutating → intent unchanged; AssumeDefaults stops at first error, earlier defaults stay applied → caller must not save (documented).
- wrong/unknown values: option not listed; autonomy "L9"; trigger.type "email"; canary "abc", "0", "-3"; unknown intent_field "budget.usd"; answer.QuestionID for a different slot.
- wrong state: low-confidence filled slot re-asked as confirmation; assumed slot not asked; trigger.every counted filled when trigger type is manual or cron is set.
- exit codes: every engine error is ErrInvalidInput → exit 2 when it reaches the CLI (through S29).
- time: none (engine has no clock).
- nil intent / nil recipe / empty states / budget 0 / budget 20 (capped at 8).
- criterion with blank id → reported as `success_criteria[<index>]`.

## Test plan (TDD order)
catalog → embedded asset → open slots → score → questions → apply → defaults → criteria → determinism.

## Open questions (safe defaults)
- Q01 S25 owns no repository: where is intent_slots.yaml decoded? → JSON-syntax YAML, decoded with encoding/json in services (research §2).
- Q02 S25 owns no apperrors file: which typed error? → existing ErrInvalidInput (exit 2) for both answers and a broken asset.
- Q03 QuestionOption field names unknown (S19). → assume Value/Label; builder uses S19 §4 names.
- Q04 inputs/outputs/budget/failure_policy inner shapes unknown (S04). → those slots record Assumptions only; S29 turns them into structured fields.
- Q05 base slot list, questions, leverage numbers and defaults (L1, UTC, "treat every external write as irreversible", inputs "none") → table in spec §4.
- Q06 local time zone detection for owner_timezone default → "UTC"; S29 may pre-fill.
- Q07 wiring when the catalog fails to load at startup → S28 returns the error from app construction (exit 2 message), never ignores it.
