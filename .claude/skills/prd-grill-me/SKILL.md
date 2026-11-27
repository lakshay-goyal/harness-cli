---
name: prd-grill-me
description: Finds every open product decision in a feature and asks the human as a fill-in form (typed options with a recommended default), saving the answers to 03-answers.json. This is a HUMAN GATE. Use after prd-requirements.
argument-hint: "<feature folder>"
---

# prd-grill-me: ask the product questions (GATE)

**Reads:** `00-prd.md`, `01-explain.md`, `02-requirements.md`
**Writes (owns):** `03-questions.md`, `03-answers.json`

## Steps
1. Collect each "Open" item in the requirement cards, plus anything the PRD leaves undecided:
   limits, defaults, error behaviour, naming of commands and flags, file formats, what happens on a re-run.
2. Write `03-questions.md`, one block per question, the most important first:
   ```
   ### Q01 · <question>
   - Why it matters: <what changes depending on the answer>
   - Options: A) … (recommended) · B) … · C) …
   - Default if unanswered: A
   - Affects: R03, R05
   ```
3. **Ask the human** with `AskUserQuestion`, up to 4 questions per call. Put the recommended option first, labelled "(Recommended)".
   Ask at most about 8 questions in the first round. If the human says "use defaults", stop asking.
4. Write `03-answers.json`:
   ```json
   { "answers": [ { "id": "Q01", "answer": "A", "text": "…", "source": "human|default" } ] }
   ```
5. Append each answer to `decisions.md` as `D<nn> … source: 03-answers.json Q01`.

## Rules
- Never answer for the human. A default is recorded with `"source": "default"`.
- Ask product questions only. Technical choices belong to the architecture and spec stages.

**Done when:** every question has an answer and no placeholder is left. Append to `progress.md`.
**Next:** `domain-model`
