# S71 · Wire wave 9: what was built

Wiring only. No new commands of its own; it connects S69 and S70 to the App and the root command.

## Files by layer
- `internal/app/app.go`: App fields `PipelineService` and `BenchABService`; `abResultRepository` in `repositorySet`; `addWaveNineServices` (called after `addWaveEightServices`) and `addPipelineService`.
- `internal/cli/root_command.go`: registers `forge new`, `forge resume`, `forge research`, and adds `ab` to the `bench` command (`ab`, `run`, `score`).
- `docs/features/002-forge-v1/README.md` and `docs/features/README.md`: wave 9 row, four commands, S31 T34 NOT RUN.

## Rules
- The pipeline gets `App.AbsoluteProjectDirectory`, `App.FixLoopService` (so a bad `FORGE_FIX_MAX_TRIES` stops at verify), the App clock and `crypto/rand.Reader`.
- The A/B service uses `App.ProcessRunner`, the bench runner and scorecard services, and an `ABResultRepository` on the project store.
- The quote verifier stays on the Go text extractor (Q01): no lazy Python client is specified. S31 T34 is NOT RUN.

## How to try it
`./bin/forge bench --help` lists `ab`, `run`, `score`. `forge bench ab --baseline <A> --candidate /nonexistent` exits 9.

## Known gaps (see the result's disputes)
- Old test `TestRootCommandRegistersWaveEightCommands` still asserts that `bench` has no `ab`.
- Several e2e fixtures (answer ids G1, job_feeds) lack answers, and the missing-answers-file test expects exit 2 where S69 exits 3.
- S69 emits event type `pipeline_step`, which the event log refuses (a warning only).
