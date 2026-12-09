# S29 · Intake interviewer: what was built

`forge intake "<goal>"` turns a one-line goal into an unsigned Intent Contract draft (`.forge/intent.yaml`) through a
typed interview, and `forge intent sign` checks that draft, re-runs the use policy, signs it and passes the
`intent_signed` gate. The deterministic slot engine (S25) decides what to ask; the interviewer model only rewords
questions, pre-fills slots the goal states outright, and drafts or rewrites success criteria.

## Commands
| command | flags | exit codes |
|---|---|---|
| `forge intake "<goal>"` | `--answers <file>` (S19 JSON/YAML answer file), `--use-defaults` | 0, 1, 2, 3, 4, 5, 8, 9, 10 |
| `forge intent sign` | `--signed-by <name>` (default `user`) | 0, 1, 2, 3, 5, 8, 9, 10 |

Both commands are constructors (`newIntakeCommand(intakeService)`, `newIntentSignCommand(intakeService)`); wiring
(S36, wire-wave-4) builds `services.NewIntakeService(...)`, registers `intake` on the root and `sign` under `intent`.

## Files by layer
| layer | file |
|---|---|
| errors | `internal/apperrors/intake_errors.go`: `ErrIntentAlreadySigned` (4), `ErrIntakeDraftIncomplete` (5), `ErrIntentNotSignable` (5), `ErrIntakeAnswerRejected` (2), `ErrIntakeCancelled` (10), `ErrIntakeInternal` (1) |
| asset | `internal/assets/schemas/intake_questions.schema.json`, `criterion_rewrite.schema.json` (draft-07, every object closed), `internal/assets/intake_schema_assets.go` (`IntakeQuestionsSchemaJSON`, `CriterionRewriteSchemaJSON`) |
| request | `internal/requests/intake_request.go`: `IntakeRequest` (`Goal`, `AnswersPath`, `AnswersFlagGiven`, `UseDefaults`), `SignIntentRequest`, `DefaultSignerName` |
| service | `internal/services/intake_service.go`: `IntakeService`, `IntakeDependencies`, `IntakeSettings`, `NewIntakeService`, the two feature functions `RunIntake` and `SignIntent`, and their helpers below them in call order (interview rounds, events, interviewer calls and prompts, prefills, rewording, structured fields, criteria). `intake_service_guards.go`: signed-intent guard, policy check and block, recipe match and pin, cancellation, slot value checks, prefill and criterion acceptance, signing problems, sign-time policy guard |
| dto | `internal/dtos/intake_dto.go`: `IntakeResultDTO`, `IntakeCriterionDTO`, `IntentSignedDTO` |
| mapper | `internal/mappers/intake_mapper.go`: `ToIntakeResultDTO`, `ToIntentSignedDTO` |
| command | `internal/cli/intake_command.go`, `internal/cli/intent_sign_command.go` |

## Rules
- Order of `RunIntake`: validate → project exists → a signed `intent.yaml` stops it (exit 4) → start intake →
  use policy (a refusal blocks the phase with `the use policy refused the request (<category>)`, exit 8; other policy
  errors leave it `running`) → match and pin a recipe → interview → defaults → structured fields → regulated verdict
  (autonomy capped at L1) → draft and rewrite criteria → one atomic save → signing problems (exit 5 with the saved draft).
- Interview: at most 3 rounds, 16 questions, 8 per round; stops at ambiguity 0. `--use-defaults` takes every default
  first and asks only required slots. Autonomy L2 without canary runs adds a required `canary_runs` slot (default 3).
- One interviewer call proposes prefills and wording in round one. A prefill is used only for an open slot other than
  `autonomy`, `irreversible_actions`, `accounts`, with evidence (≥ 3 runes, case and spaces folded) found in the goal,
  a value that passes the value checks; it is asked again in a later round as a confirmation with the value as default.
- Rewording changes only a question's text (and recommendation); a bad or too long wording keeps the engine question.
- Any interviewer failure other than cancellation (core error, timeout, stop reason, empty or undecodable output,
  token budget spent) logs `interviewer call skipped` at Warn and falls back. Cancellation returns `ErrIntakeCancelled`.
- Untrusted text reaches prompts only as `json.Marshal` output inside one `<forge_data>…</forge_data>` block.
- Answers: `budget` must be a finite number of dollars > 0 (`$`, `USD`, `usd`, `per month`, `/month` allowed);
  `owner_timezone` must be a real IANA zone other than `Local`. A rejected answer is asked again, 3 tries in all.
- Prompter and event-sink errors are returned unchanged (the closed-input error names `--answers <file>`).
- Criteria: at most 8 accepted ones, renumbered `SC1…SCn`; up to 3 rewrite calls for untestable ones.
- Sign: an intent signed with the current hash writes nothing (it only repairs a missing gate); otherwise signing
  problems → exit 5, the policy re-runs (8, 9, 10, regulated-domain mismatch → 5, regulated autonomy above L1 → 8),
  the signature is saved first, then the gate is recorded and intake completed.
- Logs never contain goal, answer or criterion text.

## Data on disk
- `.forge/intent.yaml`: written once at the end of `forge intake` (unsigned) and once by `forge intent sign` (signed).
- `.forge/state.json` / `.forge/audit.jsonl`: intake phase status, the `intent_signed` gate (note `content_hash <hex>`).
- `forge.lock`: the pinned recipe version (through S14).

## How to try it
`go test ./internal/services/ -run 'Intake|SignIntent|FillStructured' && go test ./internal/cli/ -run 'Intake|IntentSign'`

After wiring (S36): `forge init demo && forge intake "Post my content calendar to X every day at 9am" --answers a.json`,
then `forge intent sign`.
