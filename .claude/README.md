# `.claude/`: how this repo is built

```
.claude/
├── settings.json   permissions (allow / ask / deny) + hooks
├── hooks/          format_go_file.sh (gofmt after edits) · block_dangerous_commands.sh
├── rules/          path-scoped rules, loaded automatically when you touch matching files
├── agents/         fixed personas that skills launch
├── scripts/        deterministic helpers: stage_status, check_spec, check_changed_paths
└── skills/         one folder per skill, each with a SKILL.md
```

## Rules

| File | Applies to |
|---|---|
| `simple-code.md` | everything (always loaded) |
| `go-layers.md` | `internal/**`, `cmd/**` |
| `errors-and-validation.md` | apperrors, requests, validators, services |
| `testing.md` | `*_test.go`, `tests/**` |
| `feature-folders.md` | `docs/features/**` |

## Agents

| Agent | Does | Edits? |
|---|---|---|
| `codebase-explorer` | finds existing code and reuse, path:line | no |
| `code-reviewer` | reviews a diff, writes findings | no |
| `code-fixer` | fixes findings with owner=fixer | yes |
| `edge-case-finder` | edge cases from a fixed checklist | no |
| `test-writer` | writes red tests (test files only) | tests only |
| `claim-verifier` | confirms or corrects claims about the code | no |
| `spec-reviewer` | fresh-context review of one spec | no |

## Skills

**Start here:** `/build-feature "<PRD path or description>"` runs everything below in order.

```
 A · UNDERSTAND                          B · PLAN                        C · BUILD (per spec)              D · FINISH
 feature-init                            feature-workflow                feature-worktree                  feature-review-branch ◆
 → prd-explain                           → spec-orchestrator             → feature-tdd      (red)          → docs-writing
 → prd-requirements                        └ feature-spec ×N             → feature-execute  (green)        → verify
 → prd-grill-me ◆                        → feature-rfc ◆                 → feature-review ◆ (incl. verify)
 → domain-model                                                          → feature-insight
 → prd-diagram → prd-architecture
 → feature-exploration → prd-insight                                                      ◆ = human gate
```

| Group | Skill | One line |
|---|---|---|
| **Orchestrators** | `build-feature` | PRD/description → merged-ready feature, every stage in sequence |
| | `spec-orchestrator` | every spec of a feature, by waves, 4 at a time |
| | `orchestrate` | general fan-out of independent work |
| **Understand** | `feature-init` | create `docs/features/<NNN>-<slug>/` with placeholders |
| | `prd-explain` | the PRD in plain words, plus what already exists |
| | `prd-requirements` | R-cards: meaning, build, how to keep it working |
| | `prd-grill-me` | product questions as a form → `03-answers.json` ◆ |
| | `domain-model` | glossary, edge scenarios, ADRs, cross-check with code |
| | `prd-diagram` | context, flow, sequence, data model (Mermaid) |
| | `prd-architecture` | layer-by-layer design (binding for specs) |
| | `feature-exploration` | `06-context.md` + `06-contracts.md`, cited |
| | `prd-insight` | one HTML overview page |
| **Plan** | `feature-workflow` | tasks, waves, tiers |
| | `feature-spec` | one gated spec: brief → explore → cases → write → check → review → record |
| | `feature-rfc` | standalone RFC with verified claims ◆ |
| **Build** | `feature-worktree` | one worktree + branch per spec |
| | `feature-tdd` | red tests + manifest (tests only) |
| | `feature-execute` | green code (production only) |
| | `feature-review` | reviewer → fixer → confirm ◆ |
| | `feature-insight` | HTML: what this spec really changed |
| | `feature-review-branch` | whole-feature review ◆ |
| **Quality** | `verify` | every check, honestly reported |
| | `e2e-test` | real-binary user-flow tests |
| **Scaffolding** | `plan` | plan one change layer by layer |
| | `new-service` | whole new domain across all layers |
| | `add-command` | one Cobra command |
| | `add-job` | background/retryable work |
| | `migration` | change a stored file format safely |
| | `docs-writing` | keep docs true |
