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

## Disputes (tests that contradict a spec; left red, not edited)
Rows of this manifest:
- T10 `TestMetricsNorthStarDefaultsToTheProjectFolder`: the test puts FORGE_DIR (`<root>/.forge`) outside the project folder (`<root>/project`); spec D13 reads `<project>/.forge`.
- T12 `TestBenchHelpListsContribute`: calls `bench contribute` without `--category`; S76 E16 says invalid input (exit 2) comes before the consent check (exit 5).
- T13 `TestExecWithAnUnknownAblation...`: `bogus` message does not name `bogus` (S75 text), and an ablated exec outside a bench workspace is refused first (S75 R36), so the fix-budget error is never reached.
- T17: expects no research files, but S75's no-research gap service writes empty `brief.md`, `gaps.json`, `reference.json` by design.
- T19: expects the label `ab-candidate-l1-only` in `ab_result.json`; S75 puts it in the bench run label only.
- T21: the scenario intent has no constraints or assumptions, so S76 cannot build a persona (needs one hidden requirement).
- T24: passes when `GOOGLE_SHEETS_TOKEN` and `X_API_TOKEN` are set; without them S77 R14 gives exit 9, not 6. The test does not set them.
- T29, T30: look for eval cases in `.forge/evals`; eval sets live in the project's `tests/evals/`.
- T32: `waveTwelveChangeSpecContent` edits `name:` lines but the spec has none, so the hash does not change.
- T35, T37: the intent's failure_policy lists only `auth_error`; the tests never call `waveTwelveSetFailurePolicyEvents`.
- T42: deleting `guard.test.ts` leaves SC1 and SC2 covered by other nodes' tests, so L0-07 has nothing to report (deleting all of `tests/nodes` gives exit 6).
Older rows broken by the S84 lint swap or the new `bench contribute` command (S85 owns `cli_test.go` and should fix them):
`TestVerifyThroughTheAppWritesTheHTMLPage` and e2e `TestVerifyFastPathApprovesTheGateForAReadOnlyWorkflow`,
`TestVerifyWritesAReportThatDecodes` (built project without generated tests now fails L0-07);
`TestRootCommandRegistersWaveEightCommands`, `TestRootCommandRegistersWaveNineCommands` (expect `bench` to list only ab, run, score).

## Checks
fmt-check, vet (also `-tags e2e`) and build passed. `make test`, `make test-e2e` and `make cover` failed on the rows above.
`make lint`: NOT RUN (golangci-lint not installed). Node was available (v24), so the Node rows ran.
