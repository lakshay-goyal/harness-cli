# 0007 · Judges on codex exec, with a Claude fallback

- **Status:** accepted
- **Date:** 2026-11-28
- **Sources:** `03-answers.json Q03 · decisions.md D03, D08, D12`

## Context
A judge that grades the builder's work must not be the builder. The PRD (section 10.5) requires judge
isolation. The `codex` command line tool can run a different model read-only.

## Decision
`JudgeAdapter` runs `codex exec` with `--json`, `--output-schema`, `-s read-only` and `--ephemeral`. The exact
argv belongs to S18. When codex is missing, it falls back to a fresh-context Claude judge on
`claude-sonnet-5-5`, and every result carries `fell_back: true`.

Judges never see builder sessions or `.forge/sessions/`. Builders never see `.forge/judge/` or rubrics.

## Options considered
| Option | Good | Bad |
|---|---|---|
| same Claude model as the builder | no new tool | self-grading |
| only codex | strongest isolation | a hard dependency on one tool |
| scripted judges only | fast, offline | no real check |

## Consequences
- `FORGE_JUDGE=codex|core|scripted` picks the judge. Reports show `fell_back`.
- Default models: judge fallback `claude-sonnet-5-5`, overridable with `FORGE_JUDGE_FALLBACK_MODEL`.
- The codex flags are re-checked at S18 time, because the tool changes.
