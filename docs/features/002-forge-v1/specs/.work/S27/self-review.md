# S27 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §2 R13 | said `outcome_not_json` stops the effect, but the outcome exists only after the effect ran (contradicted E15) | split: outcome_not_json thrown by commit, key stays begun — fixed |
| F02 | major | §4.6 | `checkApproval` signature had an extra runId param vs R32 | removed — fixed |
| F03 | major | §7 T33 | "skipped or unresolved" was not an exact expectation | two exact sub-cases — fixed |
| F04 | minor | §7 T50 | e2e owner was vague | S45 wire-wave-5 (wires S44 forge simulate), wave_05_e2e_test.go — fixed |
| F05 | minor | §9 Q01 | new idempotency file paths not in 06-contracts §2 | kept as Q01 with a recommendation for the orchestrator |
| F06 | ok | 06-contracts §7 | names kept: IdempotencyStore begin/commit/lookup (begin gains context), EffectGate live|simulate, LedgerEntry fields (+schema_version, effects), appendLedger, Span fields (+schema_version, error_code), ConnectorClient, fixture client, lazy MCP, approvals under approvals/ | — |
| F07 | ok | Owns / boundaries | all files match the six globs; no S26 import (R37, T48); time only via now: () => Date | — |
| F08 | ok | safety §8 | unknown mode refused; simulate has no connector path; unsafe replay never guessed; ids validated before paths; tool text never in messages | — |
Re-ran check_spec after fixes: ok.
