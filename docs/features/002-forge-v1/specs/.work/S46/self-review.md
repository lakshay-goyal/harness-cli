# S46 self-review (spec-reviewer list + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | R23/D07 | SPEC-NOTES "AddBuildCost" would double-count with S07 R19 | decided no direct call, cited S07 R19 + S30; Q01 |
| F02 | major | §5/§7 | schema test file outside Owns (assets test) | fixed: T01 lives in node_body_writer_test.go |
| F03 | minor | §8/T26-28 | wiring spec named vaguely | fixed: S53 wire-wave-6, wave_06 e2e file |
| F04 | minor | R18 | double L1 run for resumed nodes | fixed: R18 excludes nodes tested by R08 |
| F05 | minor | T21 | wrong requirement ids | fixed: R09 |
Checked: decisions sourced; Owns only (+ built/); no app.go/root_command; builder isolation from judge files untouched (S08 denylists); untrusted text in delimited blocks (05 §8.2); strict-schema keywords per official docs; contract Build(ctx) kept. Not reviewed by a fresh agent (budget rule §6).
VERDICT: pass
