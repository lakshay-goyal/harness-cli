# S71 brief (wire-wave-9)
Row: S71 | wire-wave-9 | REQ-X03 | deps S68–S70 | wave 10 | light | Owns app.go, root_command.go, tests/e2e/wave_09_e2e_test.go, feature README, features index (+D19).
Wires: S69 PipelineService + new/resume/research (S69 §8 :380 names S71), S70 BenchABService + `bench ab` under S68's benchCommand.
e2e: S69 T24–T26, S70 T31; orphans handed "to S69, which adds forge research": S30 T25–T26, S31 T34–T35 (S69 did not take them; forge research is wired here).
Python extractor: S36 D05 kept nil sidecar client "until S69"; S69 does not wire it; no lazy Python client contract exists → Q, T34 NOT RUN.
