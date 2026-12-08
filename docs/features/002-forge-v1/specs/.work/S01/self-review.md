# S01 self-review (spec-reviewer list + 05/06/08), 2026-11-28

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §2 R14, §7 T11, §10 DC11 | spec text contained the three marker words, so check_spec blocked and DC11 would match the spec's own grep | reworded R14/T11; DC11 pattern split with quote-concatenation (`'TO''DO'`) — fixed |
| F02 | minor | §4.1 | `<title>` in two lines tripped the template-text check | replaced with `<ADR title …>` — fixed |
| F03 | minor | §10 DC01 | pipe subshell: DC01 misses do not raise `problems` | documented under the block: any `MISSING exit code row` line fails the run — accepted |
| F04 | minor | §7 | level column is "doc check", not unit/command/e2e | docs-only spec; every row is a runnable command in §10 — accepted |

Checks against binding docs:
- Owns (08-workflow S01): every §5 file is in the Owns cell or is the built note. No code, Makefile, go.mod. OK.
- 05 §2 eight rows → DC03; 05 §3 rules → ADR 0006; §4 → ADR 0004 + polyglot page; §5 → ADR 0007; §6 → ADR 0005; §7 → ADR 0003 + overview; §8 → overview + glossary Fail closed. OK.
- 06 §3 → DC01; §4 → DC10; §5 S02 names only (D13); §6 → DC08; §8 ids → glossary rows (SC, C, G, L0-01, a|b|c). OK.
- Every decision has a source (answers Q01–Q03, decisions D01–D12, research URLs, path:line). No invented product decision.
- Dry run of §10 on today's docs: fails with MISSING lines in every check (red as required).
Verdict: pass (no open block/major).
