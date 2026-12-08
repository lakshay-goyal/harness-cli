# S49 self-review (against .claude/agents/spec-reviewer.md and 05/06/08)

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §2 R19 | CurrentState error path missing (project not found) | added: CurrentState error returned unchanged (exit 3) — fixed |
| F02 | minor | §2 R14 | "second entry whose key is duplicated" ambiguous with several duplicate keys | reworded: second occurrence of the first key in duplicate_keys — fixed |
| F03 | minor | §7 T36-T37 | e2e file unnamed | tests/e2e/wave_06_e2e_test.go (wire-wave-6) — fixed |
| F04 | minor | §4.4 | package-level regexp could read as global mutable state | commented as compiled once, never changed — fixed |
| F05 | minor | §4.6 | command prints model fields (no DTO) | accepted; recorded as Q06 (Owns has no dtos/mappers) |
| F06 | — | scope | label → eval case not built | open question Q01 with proposed mapping (S40 §8 disowns it; inputs not recorded) |

Checked: every R in §7; every error has a row; only Owns files in §5; depends only on S03/S13/S19/S21/S27/S35/S40
contracts (earlier waves); no same-wave (S44/S48) dependency; fail closed (decision default no; nothing saved on
error); untrusted text via prompter sanitization; secrets redacted; no goroutines; stdlib only.
check_spec re-run: ok.
| F07 | major | §4.1 | labels lacked S48 output ids / accepted flag (coordinator note) | added output_id, accepted, D15, adapter note in §8 — fixed; check ok |
