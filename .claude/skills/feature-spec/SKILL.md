---
name: feature-spec
description: Writes ONE spec (Sxx) for one task through a gated pipeline — brief, explore, cases, write, deterministic check, fresh-context review, record. Use for a single spec; use spec-orchestrator to run all specs of a feature.
argument-hint: "<feature folder> <spec id, e.g. S01>"
---

# feature-spec: one spec, gated

**Reads:** `08-workflow.md` (the task row), `02-requirements.md`, `03-answers.json`, `05-architecture.md` (binding),
`06-context.md`, `06-contracts.md`, `decisions.md`, `template.md` and `golden-example.md` in this folder
**Writes (owns):** `specs/Sxx-<slug>.md`, plus working notes in `specs/.work/Sxx/`

Each stage writes its own file in `specs/.work/Sxx/`. **If a stage's file already exists, skip that stage** (resume from disk).

| # | Stage | Output | How |
|---|---|---|---|
| 1 | brief | `brief.md` | Copy the task row, its R-cards, the related answers and decisions, and the architecture rows for its files. Nothing else. |
| 2 | explore | `findings.md` | Launch `codebase-explorer` with the task's files. ≤ 150 lines, every fact as `path:line`. |
| 3 | cases | `cases.md` | EARS requirements, edge cases (the checklist in `.claude/agents/edge-case-finder.md`), a test plan in TDD order, open questions with safe defaults. **A case with no source becomes an open question. Never invent a decision.** |
| 4 | write | `specs/Sxx-<slug>.md` | Fill `template.md` at the depth of `golden-example.md`. Read only brief, findings, cases, template and golden. |
| 5 | check | `check.txt` | `.claude/scripts/check_spec.sh <spec>`. On BLOCK, fix the spec and re-run, at most 3 times. Then stop as **blocked**. |
| 6 | review | `review.md` | Launch `spec-reviewer` (fresh context). Fix every block/major finding, re-run check, and review once more. |
| 7 | record | — | Append to `progress.md` and add the spec's open questions + defaults to `decisions.md`. |

## EARS, in short
- `WHEN <trigger> THE SYSTEM SHALL <response>`: an event
- `WHILE <state> THE SYSTEM SHALL <response>`: a state
- `IF <bad condition> THEN THE SYSTEM SHALL <response>`: an error
- `THE SYSTEM SHALL <response>`: always true

## Rules
- `06-contracts.md` and section 4 of the spec are the **only** places where formats, signatures and exit codes are defined.
- Follow `05-architecture.md`. If the spec must break it, stop and record a decision. Don't drift silently.
- Once the spec passes review, don't hand-edit it. Re-run this skill.

**Next:** `feature-rfc` (after all specs exist)
