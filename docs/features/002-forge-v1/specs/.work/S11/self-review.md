# S11 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | resolution |
|---|---|---|---|---|
| F01 | minor | §5 | `wire_wave_1_errors_test.go` is not literally in D16 | kept: a test beside the D16 errors file; no other spec owns it |
| F02 | minor | §7 T02-T05 | app wiring tested from `cli_test.go` (no `app_test.go` in Owns) | kept: D19 gives wire specs `cli_test.go` |
| F03 | none | §3 D06 | S07 §8 asked S11 to build scripted adapters | resolved with sources (Q03, S17 factory, no consumer); second half of T33 handed to S36 |
| F04 | none | §4.1 | function lengths | each helper ≤ 12 lines; NewAppWithDependencies ≤ 15 |
Contradictions with 05 §3.2 / 06-contracts: none found (NewRootCommand signature kept; settings loaded by wiring).
VERDICT: pass
