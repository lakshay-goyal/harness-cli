# S45 · Wire wave 5 (built)

## What was built
The wave-5 services are now built by the factory and four commands are reachable.

- Commands: `forge gaps` (+ `decide`), `forge design` (+ `pick`), `forge diff`, `forge simulate`.
- Wiring (`internal/app/app.go`): eight new `App` fields (`GapService`, `DesignService`, `TestGenerationService`,
  `LLMEvalService`, `TrajectoryEvalService`, `L1RunnerService`, `EdgeTestService`, `SimulationService`), three new
  repositories (`variantRepository`, `evalRepository`, `simulationRepository`) and `addWaveFiveServices` with small helpers.
  Failures are `ErrBuildingApplication` naming the part.
- Registration (`internal/cli/root_command.go`): the four commands; `gaps decide` and `design pick` are added by their own constructors.
- One `NodeTestFileRunner` is shared by the L1 runner and the edge-test service.
- Docs: both feature READMEs list the new commands.

## Rules
- `ForgeDirectory` is made absolute; `forge simulate` alone refuses a Forge directory that is not `<project>/.forge`.
- Agent trajectories use `NewNoTrajectorySource()` (agent nodes stay `unknown`) until `forge verify`.
- Random source is `crypto/rand.Reader`.

## Data on disk
Nothing new at start-up. Commands write what their own specs define (`.forge/research/*`, `variants/*`, `.forge/sim/`).

## How to try it
`forge init`, sign an intent, then `forge gaps`, `forge gaps decide --answers <file>`, `forge design --answers <file>`,
`forge diff a b`. `forge simulate` before `build` passed exits 5.
Tests: `go test ./internal/cli/...` and `go test -tags e2e ./tests/e2e/ -run 'Gaps|Design|Diff|Simulate|WiredLayer'`.

## Known test disputes (left red)
Answer-file fixtures in `wave_05_e2e_test.go` are flat JSON, but the real answer-file reader needs
`{"schema_version":1,"answers":{...}}`; `forge design --no-pick --answers` is rejected by S38 (exit 2); a missing answers
file exits 3 while a test expects 2.

## Accepted gaps (review F04)

The R04 error branches of absoluteForgeDirectory and addNodeTestServices have no test. T04 is review-only and no seam exists to inject a failure. The wrapping (ErrBuildingApplication, cause kept) was checked by review.
