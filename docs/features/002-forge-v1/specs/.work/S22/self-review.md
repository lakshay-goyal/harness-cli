# S22 self-review (spec-reviewer list + 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| SR01 | minor | §3 D12 | source was vague ("report shows dollars") | now cites the PRD §10.6 report example with whole-cent amount |
| SR02 | minor | §4.7 | over-budget example total did not match T18 (96.03 = 96.00 agent + 0.027 draft) | fixed example |
| SR03 | note | §4.6 / D15 | errors outside apperrors break AGENTS.md "one error file per domain in apperrors" | forced by Owns; Q01 asks the reviewer to move them; exit codes still flow through ExitCodeFor (exit_codes.go:16-29) |
| SR04 | note | D08 | service without logger deviates from "service logs and returns" | justified by S12 Rule purity (Check calls it); callers S38/S54 log |
| SR05 | checked | §5 | every file is inside Owns (`int/models/cost.go`, `int/assets/pricing/*`, `pricing_assets.go`, `services/cost_service*`, `lintrules/cost_budget_rule*`) plus built/ doc | ok |
| SR06 | checked | 06-contracts §5 S22 | ModelPrice, CostProjection, CostService names kept; fields only added | ok |
| SR07 | checked | 05 §8.1 | every unknown (intent, budget, projector, trigger, NaN) is an error finding | ok |
| SR08 | checked | §7 | every R appears in a T row; every error path (R03, R05, R06, R12, R13, R16) has a row | ok |
| SR09 | checked | dependency | only waves ≤ 2 specs relied on (S04, S05, S07, S10, S12) | ok |

check_spec re-run after fixes: ok. VERDICT: pass
