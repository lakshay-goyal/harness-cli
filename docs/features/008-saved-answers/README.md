# 008 · Never ask the same question twice: saved answers, plain questions, Tab to take a suggestion

> Status: **done** · Built as one owner change (no spec waves) · Decisions: [`decisions.md`](decisions.md)

## What it does

Before this change every `start_project` call (the agent's intake tool) started the interview from a blank draft,
so a user who restarted intake (to fix a goal, after a refusal, after an interrupt) was asked every question again.
Now every answer is saved in `.forge/answers.json` and reused.

```
start_project("every hour, draft a mail …")     asks autonomy, schedule, …  → answers.json
start_project("every hour, draft a mail … + X")  asks only what has no saved answer
start_project(goal, forget_answers=["schedule"]) asks schedule again, keeps the rest
```

| Where | What changed |
|---|---|
| Intake | After the draft is started, `reuseSavedAnswers` (`internal/services/intake/intake_service.go`) forgets the slots in `IntakeRequest.ForgetAnswers`, then writes every saved answer into its open slot through the same checks as a typed answer (`acceptAnswer`). A slot that a saved answer filled is not open, so it is not asked. A saved answer the slot now refuses (for example a budget that is not a number) is skipped and the slot is asked again. A default the user took is taken again (today's default) and stays recorded as assumed. For a changed goal, the safety slots `autonomy` and `irreversible_actions` are asked again with the saved value as the default (one Enter keeps it); every other slot is reused. Every accepted answer is saved right away with its goal (`rememberSlotAnswer`), so an interrupted interview keeps what was already answered; values are saved as given, so an answer with a comma stays one value. A run with `--answers <file>` neither reads nor writes saved answers: the file alone decides. |
| Agent `start_project` | New optional `forget_answers` argument (slot ids) and `change_answers` argument (`[{slot, answer}]`, the user's new answer in their words). A changed answer replaces the saved one and is not asked again; several changes to one slot (two rules) become its values; a change to `autonomy` or `irreversible_actions` is asked once with the new value as the default; an unknown slot is refused (exit 2) before any question. With changes, the model passes the goal reworded with the change, and every saved answer moves to that goal (`MoveAnswersToGoal`), so the reworded goal does not re-ask the safety slots. A slot that was forgotten or changed is never pre-filled from the goal's old words and never reworded by the interviewer, so "every morning" in the goal cannot pull back an answer the user changed to "every hour". |
| Agent prompt | The person's answers are the truth: the agent never calls an answer garbled, never re-asks or asks to confirm a given answer, and treats an answer that differs from the goal as a change of mind. A change stated in chat or in an answer is applied with `change_answers` (plus the reworded goal), never with `ask_user` or `forget_answers`. |
| Agent `ask_user` | Before asking, looks for a saved answer to the same question text (case and spacing ignored) and returns it without asking, unless the question has options and the saved answer is not one of them, or the model sets `ask_again` (the user wants to change it). A new answer is saved (no slot); an answer to a question that mentions a credential (`intake.AsksForCredential`) is never saved, and a failed save is logged, never a reason to lose the answer. The description and system prompt tell the model to read `.forge/answers.json` first and to write short, plain questions with an example answer. |
| Questions | The base slot questions (`internal/assets/intent_slots.yaml`) and the canary question are shorter and plainer, each with an example answer. The interviewer's rewording rule asks for plain everyday words, at most 25 words, and an example. |
| Question box | In a free-text question, Tab copies the suggestion (the recommended answer, else the default) into the box, where it can be edited; Enter submits it as a real answer. Enter on a truly empty box now takes the suggestion it shows: before, it was refused as "an answer is required" even when a default was shown. A suggestion longer than the box is refused on empty Enter ("press Tab to see all of it"), and a box holding only spaces never submits the hidden suggestion. The key hint says `tab to use the suggestion` when there is one. |

## `.forge/answers.json`

```json
{
  "schema_version": 1,
  "answers": [
    {"slot": "schedule", "question": "How often should it run? …", "values": ["every hour"], "answered_at": "2026-12-12T09:00:00Z"},
    {"slot": "autonomy", "question": "How much may it do alone? …", "values": ["L1"], "assumed": true, "answered_at": "…"},
    {"question": "Which schedule should the contract use?", "values": ["Every hour"], "answered_at": "…"}
  ]
}
```

One answer per slot (a new answer replaces the old one); answers without a slot come from `ask_user` and are
matched by question text. The user may edit or delete the file; a file that is not valid JSON stops intake and
`ask_user` with `saved_answers_error` (exit 1) instead of being silently overwritten, and so does a file with a
`schema_version` newer than this Forge knows.

## Files

- `internal/services/intake/saved_answer_service.go` — `SavedAnswerService`: `LoadSavedAnswers`, `RememberAnswer`, `ForgetSlotAnswers`, `FindAnswerToQuestion`.
- `internal/repositories/intakerepositories/saved_answers_repository.go`, `internal/models/intakemodels/saved_answers.go`, `internal/apperrors/intakeerrors/saved_answer_errors.go`.
- `internal/cli/agentcommands/session_question.go` — Tab and empty-Enter handling.
- Wiring: `internal/app/app.go` (`App.SavedAnswerService`, given to the intake service and the agent toolbox).

## Limits

- The framework is not a saved answer: it is fixed in `.forge/config.json` (feature 012). `forget_answers` and
  `change_answers` with the slot `framework` fail with `framework_is_fixed` (exit 2).
- Apart from `autonomy` and `irreversible_actions`, a saved answer wins over what a changed goal says (the goal's
  pre-fill only touches open slots). When the user changes their mind, the agent passes the slot in
  `forget_answers`, or the user edits `.forge/answers.json`.
- `ask_user` only skips a question whose text matches a saved one; a reworded question is asked again unless the
  model read the file first, as the prompt tells it to.
- The hidden `forge intake` command has no `--forget-answers` flag; it reuses saved answers too.

## Tests

- `internal/services/intake/intake_service_saved_answers_test.go` — answers saved with question and assumed flag;
  a second run asks nothing already answered; `ForgetAnswers` asks that slot again and saves the new answer; a saved
  answer that no longer fits is asked again; a comma answer stays one value; a saved L2 autonomy replays
  `canary_runs` too; a new goal re-asks only the safety slots with the saved value as default; an `--answers` run
  leaves the file alone; a broken file, a newer schema, a failing save and a failing forget stop intake with
  `ErrSavedAnswers`; a blank slot to forget is refused; a changed answer is used without asking and the other
  answers move to the reworded goal; two changed rules are both kept; a changed autonomy is asked with the new
  value as default; a change to an unknown slot is refused before any question; a forgotten slot is never
  pre-filled or reworded from the goal.
- `internal/requests/intake_request_test.go` — a change needs a slot and an answer of at most 500 runes.
- `internal/services/intake/saved_answer_service_test.go` (including `MoveAnswersToGoal`), `internal/repositories/intakerepositories/saved_answers_repository_test.go`.
- `internal/services/agent/agent_saved_answers_test.go` — `ask_user` saves the answer, answers a repeated question
  from the file without asking, asks again when the saved answer is not an option or `ask_again` is set, never saves
  a credential answer, returns the answer when the save fails, and reports a broken file as a tool error;
  `start_project` refuses a blank slot to forget, and a blank changed answer, before creating a project.
- `internal/cli/agentcommands/session_question_test.go` — Tab fills the box, Tab then typing edits it, empty Enter
  takes the shown suggestion or the default, refuses a cut-off suggestion, spaces never submit it, no tab hint
  without a suggestion.
- `internal/services/intake/intake_service_test.go` `TestRunIntakeTwiceReplacesTheUnsignedDraft` still holds: the
  rerun reuses the answers and writes the same draft byte for byte.
