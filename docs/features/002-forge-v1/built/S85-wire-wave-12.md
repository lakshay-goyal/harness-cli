# S85 · Wire wave 12: what was built

S85 wires S74 to S84 into the App and the root command. No new env var, exit code or Makefile target.

## Commands
- Added: `forge probe`, `forge diagram`, `forge metrics north-star`, `forge eval labels`, `forge bench contribute`,
  `forge design data-handling`; flags `forge deploy --probe`, `forge exec --ablation`, `forge bench ab --ablation`.
- Replaced (never registered twice): `design` -> `newDisclosedDesignCommand`, `deploy` -> `newDeployCommandWithProbe`,
  `runs` -> `newRunsCommandWithNotifications`, `monitor` -> `newMonitorCommandWithNotifications`.

## Files by layer
- `internal/app/app.go` (wiring only): wave 12 fields, four repositories, and the helpers `addDisclosingDesignService`,
  `addSpecDiagramService`, `addLiveProbeService`, `addAblationServices` (+ `newNoResearchVerifyService`,
  `newNoResearchDesignService`, `newNoResearchLintRules`), `addAblatedPipelines`, `addWaveTwelveServices`
  (`addNorthStarService`, `addLabelEvalCaseService`, `addBenchContributionService`, `addNotificationServices`,
  `addDeployDecorators`), `contributionTaskOpener`, `homeDirectoryOrBlank`.
- Pure refactors (D08): `newGapDependencies`, `newDesignDependencies`, `newVerifyDependencies`, `newFixLoopService` /
  `newFixLoopDependencies`, `newPipelineDependencies`, `newBenchRunnerDependencies`/`Settings`, `newUpdateDependencies`.
- `internal/cli/root_command.go`: the swaps and additions above.

## Call order in `newApplication`
lint (S84 service) -> wave 5 -> disclosing design -> diagram -> wave 6 (report with diagram) -> wave 7 -> live probe ->
wave 8 (update gets the probe; deploy = S51 -> S75 guard -> S65) -> ablations -> wave 9 (+ ablated pipelines) -> wave 10 ->
wave 12 (north star, labels, contributions, notifications, then S81 monitors and S77 probe around the deploy service).
Any wave 12 constructor error is `ErrBuildingApplication` naming the part (`live probe`, `post-run monitors`, `ablations`).

## Rules and data
Nothing new on disk from S85 itself; each wave 12 service writes its own files (`notifications.jsonl`, `probes/`,
`data_handling.json`, `contributions/bench/`).

## How to try it
`go test ./internal/app/... ./internal/cli/...` and `go test -tags e2e ./tests/e2e/ -run 'TestHelpLists|TestNorthStar|TestDiagram|TestProbe'`.

## Decisions taken
- Lint wiring: S84's service fails when there is no project state. The App gives it `lintBuildStateReader`, which treats
  "no project" (`ErrProjectNotFound`) as "not built yet", so `forge lint` still works in a folder with only a spec (E10).
  Every other state-read error stays an error.
- `newFixLoopService` is shared by the live and the no-research fix loop, so a bad `FORGE_FIX_MAX_TRIES` gives the same stand-in (D12).

## Review fixes (F01 to F18)
The rows listed as disputes in the first build were test mistakes, not product faults. The review fixed the tests, never the product:
- Old rows: the seeded "built" projects now also write the generated node tests that S84's index reads (cli `waveSevenNewAppWithBuiltReadOnlyProject`; e2e helper `waveSevenWriteGeneratedNodeTests` in `wave_07_e2e_test.go`, outside the Owns cell, helper-only change). `bench` is now expected to list `ab, contribute, run, score`.
- T10 builds the App with the forge folder inside the project folder. T12 passes `--category` and `--difficulty`. T13 asserts `invalid ablation`; the bad fix budget (E05, D12) is proven in `internal/app` by `TestABadFixBudgetGivesBothFixLoopsTheSameStandIn`.
- T17 checks the empty research files (no steps, no gaps, empty brief); the claim page under `research/pages/` is seeded by the fixture, so the "no facet run" half stays with the S75 unit rows. T19 looks for the label in the A/B output tree. T21 seeds a constraint and a simulated-clock criterion. T24 sets fake tokens. T29 and T30 read `tests/evals`. T32 edits a `timeout:` value. T35 turns on `3_consecutive_failures`; T37 gives the waiting run an approval file and `--reason` (S51 exits 0 and prints `run failed`). T42 deletes every generated node test.
- Errors in `addAblationServices` and `newNoResearchVerifyService` are no longer wrapped twice. `addGapAndDesignServices` reads the project folder from the App, as `newDesignDependencies` does.
- `readFileOrFail` is now `waveTwelveReadFileOrFail`.

## Checks
`make verify` exits 0: fmt-check, vet, build, test, test-e2e (Node 24 present, so the Node rows ran) and cover (92.7%) passed.
`make lint`: NOT RUN (golangci-lint not installed).
