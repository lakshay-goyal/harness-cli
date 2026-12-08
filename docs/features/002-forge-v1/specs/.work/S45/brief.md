# S45 brief (wire-wave-5)
Row: S45 | wire-wave-5 | REQ-X03 | S36–S44 | wave 6 | light | Owns app.go, root_command.go, wave_05 e2e, READMEs (+D19: cli_test.go, Makefile, execute.go, config.go, glossary).
Wires: S37 gaps (+decide), S38 design (+pick) and diff, S39 TestGenerationService, S40 LLMEvalService, S41 TrajectoryEvalService (NoTrajectorySource), S42 L1RunnerService + one NodeTestFileRunner, S43 EdgeTestService (same runner), S44 simulate.
e2e handed: S37 T35–T36; S38 T47–T49 (+S32 T12); S40 T29; S41 T17; S42 T26; S43 T23; S44 T32–T34; S27 T50; S35 T39–T40.
Flags: S43 one runner + make test-runtime only runtime/; S38 StartPhase(design) re-run; S44 ledger: asserts vs S39.
