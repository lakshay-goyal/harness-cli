# S85 test manifest (feature-tdd)

Three kinds of red:
- `internal/cli` and `internal/app` test packages do not compile: missing `App` fields (`NorthStarService`,
  `NoResearchSpecLintService`, `AblatedBenchRunnerService`, `AblatedPipelineServices`, `BenchContributionService`,
  `LiveProbeService`, `ProbeDeployService`, `SpecDiagramService`, `LabelEvalCaseService`, `DisclosingDesignService`,
  `FailureNotificationQueryService`, `FailureNotificationService`) and missing helpers (`addDeployDecorators`,
  `newUpdateDependencies`, `homeDirectoryOrBlank`, `addNotificationServices`, `addLiveProbeService`,
  `contributionTaskOpener`). Status: `red: compile (undefined: <names the row uses>)`.
- e2e rows (`-tags e2e`) compile and fail on an assertion (command not registered, `ExecDependencies.ProjectDirectory`
  blank, no notification written ...). Node is installed here (v24), so the node rows really ran.
- `green-before` rows guard behaviour that already exists.

Rows T01-T14a are in package `cli` (T14, T14a in package `app`). T44 is a reviewer check with no test function.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R13 | TestNewAppWithDependenciesBuildsEveryWaveTwelveService | internal/cli/cli_test.go | red: compile (undefined: App.NorthStarService, NoResearchSpecLintService, AblatedBenchRunnerService, AblatedPipelineServices, BenchContributionService, LiveProbeService, ProbeDeployService, SpecDiagramService, LabelEvalCaseService, DisclosingDesignService, FailureNotificationQueryService, FailureNotificationService) |
| T02 | R02, R12 | TestLintBeforeBuildIsUnchangedAndNoResearchLintWarnsOnlyOnRuleL006 | internal/cli/cli_test.go | red: compile (undefined: App.NoResearchSpecLintService) |
| T03 | R03, R06 | TestDesignServiceIsTheDisclosingDecoratorAndDeployServiceIsTheProbeChain | internal/cli/cli_test.go | red: compile (undefined: App.DisclosingDesignService, App.ProbeDeployService) |
| T03a | R06 | TestDeployThroughTheAppRefusesAnAblatedVerifyApproval | internal/cli/cli_test.go | red: compile (same package as T01); after wiring it fails unless the S75 guard is in the App chain |
| T04 | R04 | TestReportPageHasTheDiagramThroughTheApp | internal/cli/cli_test.go | red: compile (same package); after wiring it fails unless the report renderer is `NewReportRenderServiceWithDiagram` |
| T05 | R05, R15 | TestLiveProbeServiceIsBuiltAndCandidateAppsBuildToo | internal/cli/cli_test.go | red: compile (undefined: App.LiveProbeService) |
| T06 | R07, R14 | TestRootCommandRegistersWaveTwelveCommands | internal/cli/cli_test.go | red: compile (same package) |
| T07 | R14 | TestNoCommandNameIsRegisteredTwice | internal/cli/cli_test.go | red: compile (same package). Green-before once the package compiles (nothing is registered twice yet): it guards the swap |
| T08 | R08 | TestRunsAndMonitorShowAnUnseenNotificationOnce | internal/cli/cli_test.go | red: compile (same package) |
| T09 | R06, R08 | TestApproveAndRejectUseTheDecoratedChain | internal/cli/cli_test.go | red: compile (undefined: App.FailureNotificationService). Scope reduced, see decisions below |
| T10 | R09 | TestMetricsNorthStarDefaultsToTheProjectFolder | internal/cli/cli_test.go | red: compile (same package) |
| T11 | R10 | TestEvalLabelsIsRegisteredAndRejectsUnknownFlags | internal/cli/cli_test.go | red: compile (same package) |
| T12 | R11 | TestBenchHelpListsContribute | internal/cli/cli_test.go | red: compile (same package) |
| T13 | R12 | TestExecWithAnUnknownAblationExitsTwoAndABadFixBudgetFailsTheSameWay | internal/cli/cli_test.go | red: compile (same package) |
| T14 | R13 | TestAddDeployDecoratorsWithoutAMonitorServiceReturnsABuildingError | internal/app/app_wave_twelve_test.go | red: compile (undefined: addDeployDecorators, App.ProbeDeployService) |
| T14a | R05 | TestNewUpdateDependenciesCarriesTheLiveProbeService | internal/app/app_wave_twelve_test.go | red: compile (undefined: newUpdateDependencies, App.LiveProbeService) |
| T15 | R16 | TestNorthStarMetricOverThreeProjectFolders | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "metrics"`, exit 1) |
| T16 | R16 | TestNorthStarMetricWithMissingFolderExitsThree | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "metrics"`, exit 1, want 3) |
| T17 | R12, R16, R17 | TestExecNoResearchRunsToSimulate | tests/e2e/wave_12_e2e_test.go | red: assertion (exec exit 2 `invalid ablation: is only allowed inside a ForgeBench task workspace`, because `ExecDependencies.ProjectDirectory` is not wired) |
| T18 | R12, R16, R17 | TestExecL1OnlyRunsToSimulate | tests/e2e/wave_12_e2e_test.go | red: assertion (same exit 2 as T17) |
| T19 | R12, R16, R17 | TestBenchABWithAblationIsNeverShipped | tests/e2e/wave_12_e2e_test.go | red: assertion (exit 1, `ablation "l1-only" is not wired into this forge binary (missing: ablated bench runner)`, want 6) |
| T20 | R11, R16 | TestBenchContributeWithoutConsentWritesNothing | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown flag: --category`, exit 1, want 5) |
| T21 | R08, R11, R16, R17 | TestBenchContributeWritesADraftThatBenchRunAccepts | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown flag: --consent`, exit 1, want 0) |
| T22 | R05, R16 | TestProbeWithoutConnectorsFileExitsNotFound | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "probe"`, exit 1, want 3) |
| T23 | R05, R16 | TestProbeOfWriteNodeExitsInvalidInput | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "probe"`, exit 1, want 2) |
| T24 | R06, R16, R17 | TestDeployWithProbeRefusesWhenProbeFails | tests/e2e/wave_12_e2e_test.go | red: assertion (exit 9 `built without the live read probe`, want 6; no probe record) |
| T25 | R05, R16, R17 | TestProbeWithMissingSecretExitsDependencyUnavailable | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "probe"`, exit 1, want 9) |
| T26 | R04, R16 | TestDiagramPrintsMermaidForThePickedSpec | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "diagram"`, exit 1) |
| T27 | R04, R16 | TestDiagramOfAVariantCanBeWrittenToAFile | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "diagram"`, exit 1, want 0) |
| T28 | R04, R16 | TestReportPageContainsTheWorkflowDiagram | tests/e2e/wave_12_e2e_test.go | red: assertion (page has no `Workflow diagram`: report renderer has no diagram) |
| T29 | R10, R16, R17 | TestEvalLabelsAfterAcceptAddsTheRejectedOutputToTheEvalSet | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "eval"`, exit 1) |
| T30 | R10, R16, R17 | TestEvalLabelsTwiceIsIdempotent | tests/e2e/wave_12_e2e_test.go | red: assertion (`unknown command "eval"`, exit 1) |
| T31 | R03, R16 | TestDesignShowsDataHandlingAndRecordsThePickedVariant | tests/e2e/wave_12_e2e_test.go | red: assertion (no `data handling` block, no `.forge/data_handling.json`) |
| T32 | R03, R16 | TestDesignDataHandlingCommandShowsTheRecordAndDetectsAChangedSpec | tests/e2e/wave_12_e2e_test.go | red: assertion (`forge design data-handling`: exit 2 `forge design takes no arguments`, want 0) |
| T33 | R03, R16 | TestDesignPickRefusesAVariantWhoseLlmNodeDeclaresNoEgress | tests/e2e/wave_12_e2e_test.go | green-before: variant c without `data_egress` is already refused with exit 6 by L0-09 / S38 (S80 R14 is the second line of defence); the row also checks that the refused pick leaves `data_handling.json` unchanged |
| T34 | R06, R08, R16, R17 | TestScheduledRunFailureWritesNotificationAndKeepsExitCode | tests/e2e/wave_12_e2e_test.go | red: assertion (run fails `unauthorized`, exit 0 as S51 says, but no `notifications.jsonl` line) |
| T35 | R08, R16, R17 | TestThreeFailedRunsNotifyOnceAndRepeatDoesNot | tests/e2e/wave_12_e2e_test.go | red: assertion (0 `3_consecutive_failures` lines, want 1) |
| T36 | R08, R16, R17 | TestUnsupportedFailurePolicyEventWritesNothing | tests/e2e/wave_12_e2e_test.go | green-before: nothing writes `notifications.jsonl` yet, and the row guards that an unsupported event keeps writing nothing and keeps S51's exit code 0 |
| T37 | R06, R08, R16, R17 | TestRejectingAnApprovalFailureNotifiesAfterTheRunEnds | tests/e2e/wave_12_e2e_test.go | red: assertion (after three failed runs, 0 notification lines, want 1) |
| T38 | R08, R16, R17 | TestForgeRunsAndMonitorShowEachNotificationOnce | tests/e2e/wave_12_e2e_test.go | red: assertion (`forge runs` prints no `Notifications (1 new):`; no `notifications_seen.json`) |
| T39 | R16 | TestUserCanListAndShowTheTenRecipes | tests/e2e/wave_12_e2e_test.go | green-before: S82 already ships the ten recipes; the row guards them through the real binary |
| T40 | R16, R17 | TestBenchRunFilterRunsTheSupportTriageTasks | tests/e2e/wave_12_e2e_test.go | green-before: S83 seeds already exist and `bench run --filter` already works (fake child binary, like S67's rows) |
| T41 | R16, R17 | TestBenchRunFilterRunsEveryNewCategory | tests/e2e/wave_12_e2e_test.go | green-before: same as T40 |
| T42 | R02, R16, R17 | TestLintAfterBuildCatchesADeletedGeneratedTest | tests/e2e/wave_12_e2e_test.go | red: assertion (lint exits 0 after the generated test is deleted, want 6 `has no test in the test index`) |
| T43 | R07, R16 | TestHelpListsEveryWaveTwelveCommand | tests/e2e/wave_12_e2e_test.go | red: assertion (`forge --help` lists no `probe`) |
| T44 | R18 | none (reviewer check: `grep -n "wire-wave-12" docs/features/002-forge-v1/README.md`, `grep -n "NOT RUN" ...`) | docs/features/002-forge-v1/README.md, docs/features/README.md | red: README has no wire-wave-12 row yet (not a Go test) |
| T45 | R11, E06 (new) | TestHomeDirectoryOrBlankIsBlankWhenTheHomeFolderIsUnknown | internal/app/app_wave_twelve_test.go | red: compile (undefined: homeDirectoryOrBlank) |
| T46 | R13, E09 (new) | TestAddNotificationServicesWithMissingRepositoriesReturnsABuildingError | internal/app/app_wave_twelve_test.go | red: compile (undefined: addNotificationServices) |
| T47 | R13, E08, E09 (new) | TestAddLiveProbeServiceWithMissingPartsReturnsABuildingError | internal/app/app_wave_twelve_test.go | red: compile (undefined: addLiveProbeService) |
| T48 | R11, D14, E22, E23 (new) | TestContributionTaskOpenerOpensAMissingFolderWithSpaces | internal/app/app_wave_twelve_test.go | red: compile (undefined: contributionTaskOpener) |
| T49 | E01, D02 (new) | TestDeployWithoutProbeNeverNeedsConnectorsFile | tests/e2e/wave_12_e2e_test.go | green-before: a plain `forge deploy` needs no `connectors.json` today; guards the probe decorator pass-through |

Also T14a checks the App's clock (E39): `newUpdateDependencies(...).CurrentTime()` equals the fixed clock given to `newApplication`.

## Edge case decisions (feature-tdd step 2)

| id | decision |
|---|---|
| E01 | New row T49 (plain deploy needs no connectors.json, no probe record). |
| E02 | Covered: spec E02, T07. |
| E03 | Covered: T03, T09, T37. |
| E04 | Partly covered by T05 (candidate App builds). Out of scope for a stronger test: `services.CandidateServices` does not expose the probe service, so "settings differ from the live folders" cannot be observed without a production change. Recorded for the reviewer. |
| E05 | Covered: T13. |
| E06 | New row T45. |
| E07 | Covered: `requireNodeForWaveTwelve` calls S73's `requireNodeForJourney`. A "Node 22.17 skips" unit check is out of scope: it needs a fake `node` on PATH and the helper only wraps an existing, tested function. |
| E08 | New row T47. |
| E09 | T14 (existing) plus new rows T46 and T47. The three `add...Pipelines/Services` helpers wrap errors the same way and are covered through R13 by T01. |
| E10 | Covered: T02 (the `forge lint` before a build check is inside it). |
| E11 | Covered: T01 (map has one entry per `models.Ablations` name), T13. |
| E12 | Covered: existing wave 9 and 10 rows are the regression check. No new test. |
| E13 | Covered: T03a. The `--probe` variant is out of scope: the probe decorator is outermost and the guard check does not depend on it. |
| E14 | Covered: T14a. |
| E15 | Partly covered. T01 and T03 check identity and non-nil; whether design and verify hold the test-indexed lint is proven by the e2e row T42 (lint after a build fails for a deleted test) and the S84 service tests. No extra unit row. |
| E16 | Covered by T03 (identity) and T31 (the S69 pipeline's design step prints the data-handling block only when it holds the decorator, through `forge design`; the pipeline itself is exercised by wave 9 rows). |
| E17 | Out of scope as a test: it is a "keep as is" rule, and no production code is changed there. Checked in review. |
| E18 | Covered: T24 (exit 6, no `deployment.json`). Order is not unit-asserted because the chain is built from unexported wrappers. |
| E19 | Out of scope: low risk (spec text says so) and the helper is called once from `addWaveTwelveServices`. |
| E20 | Covered: T03. |
| E21 | Out of scope: D13 is a one-line wiring choice; T10 uses `waveEightNewLiveApp` (local stores, absolute paths). |
| E22 | New row T48 (a folder name with spaces; the folder is not created). |
| E23 | New row T48 covers `Open()` on a missing folder; the user-facing `bench run` over a missing contributions folder is out of scope here (S76 tests the repository). |
| E24 | Covered: T10, T15, T16. |
| E25 | Covered: T30. |
| E26 | Partly: T11 covers the unknown flag. The empty-state message belongs to S79 (its own command tests). |
| E27 | Out of scope: S79 tests the reader. |
| E28 | Covered: T08, T38. A corrupt JSONL line is S81's repository test (`ErrNotificationLogCorrupt`). |
| E29 | T09 is reduced to exactly this case (see below). |
| E30 | Covered: T22, T23, T25. Exit 6, 10 and 1 are S77's command and service tests. |
| E31 | Out of scope: S77 owns the repeatable `--node` flag. |
| E32 | Covered: T12, T20. A failure halfway through the write is S76's repository test. |
| E33 | Out of scope: S76's command tests. |
| E34 | Out of scope: S78's command tests (unknown variant is also in T27). |
| E35 | Covered: T28 (a different hash gives `Diagram not shown`). |
| E36 | Covered: T06, T33. |
| E37 | Out of scope: S75's guard tests (T39a there). |
| E38 | Partly covered by T19 (`bench ab`) and the red T17 (exec outside the workspace today). Left to the README open items Q09. |
| E39 | Covered for the update dependencies by T14a (fixed clock). |
| E40 | Covered: T44. |

## Decisions

- T09 (R06, R08, E03, E29): a real approve or reject needs a deployed run that waits for approval, which needs Node and
  a built project, so it cannot be a command test on memory stores. The command test checks the pass-through of
  S51's error and exit code (not the generic exit 1) and that no notification is written for a run that waits for
  nothing. The happy path with a notification is the e2e row T37.
- T05: `services.CandidateServices` does not expose the candidate's `LiveProbeService`, so the row checks that the
  candidate App builds (`OpenWorkspace` succeeds) and the live App has the probe service.
- T40 and T41 use the fake child binary of S67's rows (`writeFakeForgeBinary`), not the scripted pipeline: the scripted
  job-search core makes the other tasks exit with a harness error. The rows prove which tasks the filter picks.
- e2e S81 rows: a live run needs `ANTHROPIC_API_KEY`, `X_API_TOKEN` and `GOOGLE_SHEETS_TOKEN` set, so the tests set
  fake values and a fake `FORGE_NODE_COMMAND` script that prints a failed run summary with the wanted error code.
  S51 exits 0 for a failed run, so the rows assert exit 0.
- Reading order of the wave 12 e2e file: it adds only helpers prefixed `waveTwelve` plus `requireNodeForWaveTwelve`
  (the name §4.6 fixes) and `readFileOrFail`.
