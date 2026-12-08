# S40 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §4.5 | Golden generation model had no source in settings | added `GoldenCaseModel` to LLMEvalSettings; Q04 |
| F02 | major | §3/§4.5 | Limits (k max 20, 2 min timeout, MaxTurns 3, budget 50000) had no source | listed as Q05 safe defaults |
| F03 | minor | §6 | covers id missing from intent unhandled | added E34 |
| F04 | minor | §7 | TS behaviour only proven by e2e (Owns has no TS test) | Q02 recorded; T27/T28 check template text |
Checked: Owns only (all §5 files match the Owns globs; tests under owned globs); no hot-spot files; depends only on S05/S06/S07/S18/S21 §4 and 06-contracts §5/§7 for S34; no app.go edits (wiring in §8);
fail closed (unknown/error_infra never pass, D09/R24); judges isolated (held-out in .forge/judge, outputs omitted, D02); no new exit codes; EARS form; every R in §7.
Risk: S34 must honour §4.4 (main.ts → runEvalNode); errors outside apperrors (Q03).
check_spec re-run: ok

Update after coordinator notes: §4.4 aligned with S34 (runEvalCommand, <% %> renderer, simulate context, D15/D17) and S43 I/O (inputs / output / error / infra_error, D18). check_spec re-run: ok
