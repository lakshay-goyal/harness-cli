# S11 brief (wire-wave-1)
- Row: S11 · wire-wave-1 · REQ-X03 · depends S03–S10 · wave 2 · light · Owns app.go, root_command.go, tests/e2e/wave_01_e2e_test.go, feature README, features index; D19 extra hot spots (execute.go, cli_test.go, config.go, Makefile, glossary); D16 apperrors/wire_wave_1_errors.go.
- REQ-X03: per-wave wiring: register previous wave's services and commands, add its e2e tests.
- 05-architecture §3.2 items 3, 4, 5, 7 (wiring one wave later; ctor takes services; settings per domain loaded by wiring).
- Source rows: gather-w1.txt (constructors + handed e2e rows). Wiring paragraphs: S03/S04/S05/S06/S07/S08 §8; S09/S10 nothing.
- REFINEMENTS: S02 T39 → S11; S07 T33 → S11, Q03 lazy core; S09 Q05 -race (already in S02 verify, D20); S04/S05 hash flag not wiring.
