# S01 brief · foundation-docs-adrs

## Task row (08-workflow.md)
| id | slug | requirements | depends on | wave | tier | Owns |
|---|---|---|---|---|---|---|
| S01 | foundation-docs-adrs | REQ-X01 | — | 0 | standard | `docs/decisions/0003…0007-*.md`, `docs/decisions/README.md`, `AGENTS.md`, `.claude/rules/go-layers.md`, `.claude/rules/testing.md`, `docs/glossary.md`, `docs/architecture/{overview,errors-and-validation,naming}.md`, `docs/architecture/polyglot-sidecars.md`, `docs/testing/testing-strategy.md` |

Plus `docs/features/002-forge-v1/built/S01-foundation-docs-adrs.md` (08-workflow.md: every spec owns its built note).

Runs in parallel with S02 (wave 0). S02 owns code, `Makefile`, `go.mod`, `scripts/run_or_not_run.sh`, `.gitignore`. No shared file.

## Requirement card (02-requirements.md:76)
REQ-X01 · Conventions, ADRs and docs that make parallel waves safe · S01.

## Answers and decisions that S01 writes down
- Q01 (03-answers.json) yaml.v3 via an ADR; only repositories import it → ADR 0003. decisions.md D01.
- Q02 polyglot sidecars, JSON-RPC 2.0 stdio, child processes → ADR 0004 + docs/architecture/polyglot-sidecars.md. D02.
- Q03 codex exec judges, fallback to fresh Claude context, fell_back=true → ADR 0007. D03.
- D04 parallel waves, wire-wave-N in wave N+1 → ADR 0006.
- D05 command constructors take service interfaces → ADR 0006.
- D06 goroutines only in internal/sidecar, internal/adapters, services.RunBounded → ADR 0005.
- D07 TS tests with zero npm deps, node --test, Node ≥ 22.18 → testing strategy.
- D08 default models → ADR 0004 / 0007 consequences.
- D10 exit codes 5–10 in wave 0 → errors-and-validation.md table.
- D12 SDK/codex names from official docs → ADR 0004/0007.

## Architecture rows S01 must write into docs
- 05-architecture.md §2: package homes table (8 rows) → AGENTS.md §3 repo map.
- 05 §3: parallel-safe ownership rules 1–9 → ADR 0006.
- 05 §4: polyglot sidecars → ADR 0004 + polyglot-sidecars.md.
- 05 §5: judges → ADR 0007.
- 05 §6: concurrency → ADR 0005.
- 05 §7: two file stores, yaml only in repositories, JSONL via AppendFile → ADR 0003, overview.md.
- 05 §8: safety rules → glossary (Fail closed) + overview.md.

## Contracts rows S01 documents (06-contracts.md)
- §3 exit codes 0–10 (constant, meaning, example error) → docs/architecture/errors-and-validation.md.
- §4 environment variables → overview.md pointer (owners load them).
- §5 S02 seams (AppendFile, ListFiles, DeleteFile, RunBounded, runCommandForTest, ProjectFileStore) → overview.md, testing strategy.
- §6 sidecar protocol → polyglot-sidecars.md summary (normative copy stays in `sidecars/protocol/`, S09).
- §7 generated TS runtime → testing strategy (node --test).
- §8 ids and enums → glossary.
