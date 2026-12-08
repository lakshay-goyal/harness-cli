# S04 self-review (spec-reviewer list + 05/06/08), 2026-11-28

| id | severity | section | finding | action |
|---|---|---|---|---|
| F01 | minor | §4.5 | 06-contracts §5 S04 lists only GetIntent/ValidateIntent; spec adds DescribeIntent, CheckIntent, IntentHash and IntentRepository.StorageLocation. | Refinement (adds, no rename); listed in final report for other specs. |
| F02 | minor | §4.1 | `NamedSource`, `IntentBudget`, `FailurePolicy`, `IrreversibleAction` inner fields were undefined in 06-contracts (S25 Q04). | Defined here; S25/S29 can now write them. Reported. |
| F03 | minor | §4.1 | Model must not reuse S24's `RegulatedDomain*` constant names (same `models` package, later wave). | Checked: no such names declared. |
| F04 | minor | §4.4 | S25 expects "S04 checks schedule text"; S10 is same wave. | D13 + Q04: shape only. |
| F05 | ok | §5 | Every file is inside the Owns cell (tests match `intent_repository*`, `intent_*`, `intent_mapper*`, `intent_command*`); no hot spot touched. | — |
| F06 | ok | §2/§7 | Every R has a test row; every error (exit 1/2/3) has unit + command rows; e2e rows handed to S11. | — |
| F07 | ok | §3 | Every decision has a source; product gaps are Q01–Q09 with defaults. | — |
VERDICT: pass (no block or major)
