# S68 brief (wire-wave-8)
Row: S68 | wire-wave-8 | REQ-X03 | deps S61–S67 | wave 9 | light | Owns app.go, root_command.go, tests/e2e/wave_08_e2e_test.go, feature README, features index (+D19: execute.go, cli_test.go, config.go, Makefile, glossary).
Wires: S62 fix loop (newVerifyCommandWithFixLoop replaces S61 newVerifyCommand), S63 update (CandidateServicesFactory = new wiring logic, newUpdateCommand), S64 adopt, S65 claims recheck + NewClaimCheckedDeployService wrapper, S66 bench score under S67 bench, S67 bench run.
NOT S69: S69 is wave 9 (same wave as S68); its §8 hands wiring to S71 (wire-wave-9). Caller's brief said S68 — REVIEW FLAG.
e2e: S62 T35–T36, S63 T33, S64 T25, S65 T22–T23, S66 T21, S67 T31–T32, S59 T23.
Flags: S63 "S68 must build CandidateServicesFactory"; S63 workspace store placement (D21, not wiring); S62 RunVerification re-entrancy (not wiring).
Names from S61: .work/S61/names.md.
