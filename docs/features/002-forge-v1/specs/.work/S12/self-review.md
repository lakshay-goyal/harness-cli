# S12 self-review (against .claude/agents/spec-reviewer.md, 05, 06, 08, and the written S05 spec)

| id | severity | section | problem | resolution |
|---|---|---|---|---|
| F01 | block | §2 R11/R12, §3 D03 | first draft required one entry node ("first node with no incoming edge"); S05 makes the top-level trigger feed every root, and allows an optional trigger node | rewritten: every node with no incoming edge is an entry; at most one trigger node; blank `trigger.type` → error; an isolated node (2+ nodes) is a dead node, so S05's `lint_l0_01_unreachable.yaml` still fails L0-01 |
| F02 | major | §2 R19 | DisplayName pattern `[a-z][a-z0-9_]*` would quote every binding (`draft.out.link`) and schema name (`DraftPost`), contradicting the message examples | widened to `[A-Za-z0-9_.-]`, non-empty; T01 updated |
| F03 | major | §4, §7 | invented `LintSpecPath` fixture helper while S05 ships `SpecTestdata`/`NewMemoryStoreWithSpec`/`UnreadableSpecFileStore` | removed; tests use S05's helpers |
| F04 | minor | §9 Q01/Q02 | S05 names were open questions | resolved against S05 §4.1, §4.2, §4.6 |
| F05 | minor | §2 R14 | binding shape differed from S05 W21 | now the same regex |
| F06 | minor | §4 | the command's "print only when a report exists" rule was implicit | stated: print when `RulesRun > 0` |
| F07 | ok | §5 | every file is inside Owns (+ built note); hot spots untouched; wiring for S20 listed in §8 | — |
| F08 | ok | rules | layers respected (decision to fail in service, D09); typed errors in apperrors/lint_errors.go; no goroutines/init/generics; rules pure | — |
| F09 | ok | safety | zero/duplicate rules never pass (D08); unknown severity → error (R09); spec text quoted (R19); path guard (R04) | — |

check_spec re-run after fixes: ok.
VERDICT: pass
