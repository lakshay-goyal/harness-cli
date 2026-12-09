# 002 · Forge v1 — the whole PRD, in parallel waves

> Status: **in progress** · Created 2026-11-28 · Folder created by `feature-init`

<!-- PLACEHOLDER: summary written by docs-writing when the feature is done -->

## Wiring status

| wave | wired by | commands added | services added |
|---|---|---|---|
| 1 | S11 | `forge intent show`, `forge intent validate`, `forge spec show`, `forge spec validate`, `forge spec schema` | PhaseService, IntentService, SpecService, EventLogService, ProfileService, ToolGateService |

## Stages

Run `.claude/scripts/stage_status.sh docs/features/002-forge-v1` for live status.

| # | Stage | Skill | Output |
|---|---|---|---|
| 1 | Explain | prd-explain | 01-explain.md |
| 2 | Requirements | prd-requirements | 02-requirements.md |
| 3 | Product decisions (GATE) | prd-grill-me | 03-questions.md, 03-answers.json |
| 4 | Domain language | domain-model | docs/glossary.md |
| 5 | Diagrams | prd-diagram | 04-diagrams.md |
| 6 | Architecture | prd-architecture | 05-architecture.md |
| 7 | Cartography | feature-exploration | 06-context.md, 06-contracts.md |
| 8 | Technical insight | prd-insight | 07-insight.html |
| 9 | Build order | feature-workflow | 08-workflow.md |
| 10 | Specs | spec-orchestrator → feature-spec | specs/Sxx-*.md |
| 11 | RFC (GATE) | feature-rfc | 09-rfc.md |
| 12 | Per spec: worktree → red tests → green → review → insight | feature-worktree, feature-tdd, feature-execute, feature-review, feature-insight | specs/*.tests.md, reviews/, insight/ |
| 13 | Whole-feature review | feature-review-branch | reviews/branch-review.md |
| 14 | Final docs | docs-writing | this README |
