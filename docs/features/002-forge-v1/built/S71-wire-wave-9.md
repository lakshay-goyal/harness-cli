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

## Known gaps
- None in the tests. The wave 9 e2e rows pass.
- The event log now accepts the S69 event types `pipeline_step` and `pipeline_finished` (`internal/services/event_log_service_guards.go`), so they no longer log an ERROR.
- A missing `--answers` file exits 3 (not found, as in wave 5), so T20 expects 3. A failed research facet exits 7 (S30 D07), so T08 expects 7.
- The e2e pipeline fixtures give every answer the run asks for (job_feeds, G1 and the rest), use the x-posting success criteria, and write the build and eval fixtures.
- The quote verifier stays on the Go extractor (Q01); S31 T34 is NOT RUN.
