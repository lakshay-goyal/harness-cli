# Brief for every spec reviewer of 002-forge-v1 (feature-spec stage 6)

You review specs you did not write, in a fresh context, then fix what you find. Repo: `/Users/lakshay/Desktop/harness_cli`.

## Context budget (human rule): stay under ~30% of your context window
- Review **one spec at a time**: finish its review file and fixes before opening the next.
- Read the spec's §1–§9 (skip §11 research notes). For dependencies, **grep** the other spec's §4 for the names you need; never read other specs whole.
- Read `05-architecture.md` §3 and §8, `06-contracts.md` only the rows you check, and `specs/.work/REFINEMENTS.md` only the sections for your specs and their dependencies (`grep -n -A12 '^## Sxx'`).

## For each spec, check (the spec-reviewer list plus cross-spec consistency)
1. Contradicts `05-architecture.md`, `06-contracts.md`, `03-answers.json` or `decisions.md` (D01–D22).
2. A decision without a source (invented): move it to §9 with a safe default.
3. A requirement that is not testable or not EARS; a test row that does not prove its requirement; an error path with no test.
4. Repo rules broken: layers (`.claude/rules/go-layers.md`), typed errors only in `internal/apperrors` (D16), simple code, logging only in services, stdlib + Cobra + yaml.v3 only, goroutines only where ADR 0005 allows.
5. **Cross-spec consistency**: every name it uses from an earlier spec exists in that spec's §4 with the same signature; every file/format it reads matches the writer's format; nothing depends on a spec in its own wave.
6. **Parallel safety**: §5 changes only files in its Owns cell (`08-workflow.md`) plus D16/D19 implicit files.
7. Every line in `specs/.work/CROSS-SPEC.md` aimed at your spec (`grep -n 'Sxx' CROSS-SPEC.md`): apply it (it counts as a major), or record why not.
8. Every `REVIEW FLAG` listed for this spec in `REFINEMENTS.md`: resolve it in the spec, or record why it stays open.
9. Safety (05 §8): fail closed, untrusted text is data, secrets are references, no live writes before deploy, judges isolated.
10. Scope: missing PRD behaviour, or behaviour the PRD did not ask for.

## Output and fixes
- Write `docs/features/002-forge-v1/specs/.work/Sxx/review.md`: a table `| id | severity (block|major|minor) | section | problem | fix applied / why not |` and a last line `VERDICT: pass` or `VERDICT: fix`.
- **Fix every block and major finding in the spec yourself** (smallest change; keep its style), then run `.claude/scripts/check_spec.sh <spec>` until `ok`, and set the verdict to `pass` only when no block/major remains.
- If a fix needs a change to **another** spec (a different owner), do not edit that spec: record it in the review as `cross-spec: Syy must …` and in your final report.
- Never edit code, `progress.md`, `decisions.md`, `0x` files or git. Write only in `docs/features/002-forge-v1/specs/`.

## Final report (≤ 10 lines per spec)
`Sxx · verdict · blocks/majors found → fixed · cross-spec fixes needed (Syy: …) · minors left`.
