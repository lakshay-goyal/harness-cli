---
name: build-feature
description: The master orchestrator. Takes a PRD file or a plain feature description and runs every skill in sequence — understand, plan, build each spec test-first, review, document — writing everything to docs/features/<NNN>-<slug>/, stopping only at human gates and resuming from disk on re-run. Use when the user wants a whole feature built from a PRD or description.
argument-hint: "<path to PRD file, or a feature description in quotes>"
---

# build-feature: from idea to reviewed, documented code

You coordinate. **The skills do the work.** For each stage, open that skill's `SKILL.md` and follow it exactly.
Long stages run in sub-agents so your own context stays small. Everything is handed over through the feature folder.

## 0. Start or resume
1. Run `feature-init` with `$ARGUMENTS`. It creates the folder, or tells you it already exists.
2. Run `.claude/scripts/stage_status.sh <folder>` and read `progress.md` and `decisions.md`.
   **Skip every stage already `done`.** A re-run continues and never starts over.
3. Tell the human in one line: the feature folder, and the stage you are starting from.

## Phase A · Understand
| # | Skill | Output | Gate |
|---|---|---|---|
| A1 | `prd-explain` | 01-explain.md | |
| A2 | `prd-requirements` | 02-requirements.md | |
| A3 | `prd-grill-me` | 03-questions.md, 03-answers.json | **HUMAN: answer the questions** |
| A4 | `domain-model` | docs/glossary.md | |
| A5 | `prd-diagram` | 04-diagrams.md | |
| A6 | `prd-architecture` | 05-architecture.md | |
| A7 | `feature-exploration` | 06-context.md, 06-contracts.md | |
| A8 | `prd-insight` | 07-insight.html | |

## Phase B · Plan
| # | Skill | Output | Gate |
|---|---|---|---|
| B1 | `feature-workflow` | 08-workflow.md | |
| B2 | `spec-orchestrator` (runs `feature-spec` per task) | specs/Sxx-*.md | |
| B3 | `feature-rfc` | 09-rfc.md | **HUMAN: approve the RFC** |

Don't write any code before B3 is approved.

## Phase C · Build: for each spec, wave by wave, in `08-workflow.md` order
| # | Skill | Output |
|---|---|---|
| C1 | `feature-worktree` | worktree + branch for Sxx |
| C2 | `feature-tdd` | red tests + specs/Sxx-*.tests.md |
| C3 | `feature-execute` | green production code |
| C4 | `feature-review` (includes `verify`) | reviews/Sxx-review.md, then **HUMAN: merge Sxx into the integration branch?** |
| C5 | `feature-insight` | insight/Sxx.html |

Specs in the same wave may run in parallel: one sub-agent per spec, at most 4 at once, each in its own worktree.
A spec starts only after the specs it depends on are merged.

## Phase D · Finish
| # | Skill | Output | Gate |
|---|---|---|---|
| D1 | `feature-review-branch` | reviews/branch-review.md | **HUMAN: open a PR / merge to main?** |
| D2 | `docs-writing` | feature README + shared docs | |
| D3 | `verify` | final check table | |

## Rules for the orchestrator
- **Gates**: ask with `AskUserQuestion` and wait. Never answer a gate yourself. Never skip one.
- **Blocked stage**: stop the run. Report the stage, the reason and the evidence, and what the human can do. Don't work around it.
- **Git**: commit only on feature/spec branches inside worktrees. Never commit to `main`. Never push.
  Merges happen only after a human yes.
- **Honest reporting**: never present a check that did not run as passed.

## Final report (show it to the human, and append it to `progress.md`)
```
Feature: <NNN-slug>   Branch: feature/<NNN>-<slug>
| stage | result | output |
| spec | tier | tests (green/total) | review verdict |
Checks: fmt-check · vet · build · test · test-e2e · cover · lint (each passed / failed / not run)
Open questions with the defaults used: …
Next step for the human: …
```
