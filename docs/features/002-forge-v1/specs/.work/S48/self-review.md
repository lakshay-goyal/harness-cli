# S48 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | resolution |
|---|---|---|---|---|
| F01 | major | §5 rows 1,5,6 | repository + apperrors files outside Owns | new per-domain files, flagged Q01 for Owns extension |
| F02 | minor | §4.3 | JudgeSimulation added beside JudgeWorkflow | refinement (D01); JudgeWorkflow kept exactly and delegates |
| F03 | minor | D10 | labels via port because S49 is same wave | HumanLabelSource defined here; S53 adapts (Q03) |
| F04 | ok | safety | isolation: no core/session dep, read log test (T12), labels blind, data block via S18, infra never pass/fail | 05-arch §8 |
| F05 | ok | §2/§7 | every R in test plan; error paths E01-E28 have rows | check_spec ok |
| F06 | minor | Q02 | criterion rubric files unresolved | safe default recorded |
VERDICT: pass (F01 needs orchestrator Owns extension)
