# S23 self-review (spec-reviewer list + 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| SR01 | minor | §4.1 vs §4.7 | egressReason order differed (connector before external write) | §4.1 now says llm, agent, external write, connector (first that applies) |
| SR02 | note | §4.8 / D15 | spec loader cannot live in testutil (testutil → repositories would cycle with repositories' own tests) | helper lives in a lintrules test file inside Owns |
| SR03 | note | §5 #9 / Q09 | M0 test file is named after a rule to stay inside Owns; external package needed for the real S13 scanner | recorded as Q09 |
| SR04 | checked | 05 §8.1 | nil intent, unknown autonomy, nil finder, zero Now, unreadable dates, cycles: all fail closed | ok |
| SR05 | checked | 05 §8.3 / R11 | L0-05 messages carry path + rule id only; T09/T10/T21 assert no key text | ok |
| SR06 | checked | 06 §5 S12 | rule ids and titles match 06-contracts exactly; no contract renamed; only lintrules + testutil files | ok |
| SR07 | checked | §7 | every R01–R21 in a T row; every error/fail-closed path has a row; M0 table in T20 | ok |
| SR08 | checked | deps | only S04, S05 (via S12/testutil), S06, S12, S13 — all earlier waves; nothing from S22 (same wave) | ok |
| SR09 | checked | fixtures | §4.9 paths match the S05 appendix files (approve removed shifts publish to nodes[3] in l0_04) | ok |

check_spec re-run after fixes: ok. VERDICT: pass
