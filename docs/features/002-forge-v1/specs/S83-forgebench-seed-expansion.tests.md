# S83 test manifest: ForgeBench seed expansion

All tests are in `internal/repositories/bench_task_repository_seed_test.go` (package `repositories_test`).
The expected-value tables for the fifteen new tasks (S83 §4.5) are in `internal/repositories/bench_task_repository_seed_data_test.go`.
Status as of the red run: `go test ./internal/repositories/ -run 'SeedBench|SeedPersonas|SeedSocial'`. Only five task folders exist, so rows are red by assertion; the package compiles.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R10 | TestSeedBenchTaskIDsAreTheTwentyOfS59AndS83 | bench_task_repository_seed_test.go | red: assertion (ListTaskIDs returns 5 ids, not 20) |
| T02 | R02-R05, R10 | TestSeedBenchTasksLoadAndAreConsistent | bench_task_repository_seed_test.go | red: assertion (expected 20 seed ids, got 5) |
| T03 | R06 | TestSeedBenchTasksCoverAllSevenCategoriesWithTheExpectedCounts | bench_task_repository_seed_test.go | red: assertion (5 categories with count 1) |
| T04 | R06 | TestSeedBenchTasksSpreadDifficultyAndFeasibility | bench_task_repository_seed_test.go | red: assertion (easy 1, medium 2, hard 2) |
| T05 | R07 | TestSeedBenchPartlyInfeasibleTasksNameWhatCannotBeDone | bench_task_repository_seed_test.go | red: assertion (only job-search-agent) |
| T06 | R07 | TestSeedBenchUnderspecifiedTasksAskInsteadOfGuessing | bench_task_repository_seed_test.go | red: assertion (only monthly-invoicing) |
| T07 | R03, R11 | TestSeedBenchPersonasHaveThreeToFourHiddenRequirementsWithAnswersAndRecall | bench_task_repository_seed_test.go | red: assertion (0 new tasks, expected 15) |
| T08 | R08, R11 | TestSeedBenchGapKeywordsAndRecallPhrasesAreLowerCase | bench_task_repository_seed_test.go | red: assertion (expected 20 seed tasks, got 5) |
| T09 | R09 | TestSeedBenchIdsAreUnique | bench_task_repository_seed_test.go | red: assertion (5 tasks, not 20) |
| T10 | R03, R10 | TestSeedPersonasListTheGatesNeededToReachSimulate | bench_task_repository_seed_test.go | red: assertion (expected 20 seed tasks, got 5) |
| T11 | R10 | TestSeedBenchTasksCoverTheFiveCategoriesAndTheInfeasibleJobSearch | bench_task_repository_seed_test.go | green-before: guards the five S59 categories and job-search-agent, which already exist |
| T12 | R10 | TestSeedBenchOriginalFiveTasksKeepTheirS59Values | bench_task_repository_seed_test.go | green-before: guards S59 values and the SHA-256 of the 15 S59 files, which already exist |
| T13 | R05, R09 | TestSeedBenchTasksStateNoPlatformNumbers | bench_task_repository_seed_test.go | red: assertion (0 new tasks, expected 15) |
| T14 | R01, R06 | TestBenchRunFilterRunsTheSupportTriageTasks | tests/e2e/wave_12_e2e_test.go | handed to wire-wave-12 (S85); not written here |
| T15 | R01, R06 | TestBenchRunFilterRunsEveryNewCategory | tests/e2e/wave_12_e2e_test.go | handed to wire-wave-12 (S85); not written here |
| T16 | R05 (E08, Q07) | TestSeedBenchTimeRulesHaveNoHumanNodeBeforeTheWrite | bench_task_repository_seed_test.go | red: assertion (0 new tasks, expected 15) |
| T17 | R04 (E13, E14, E16, E17) | TestSeedBenchNewReferenceSpecsFollowTheNodeRules | bench_task_repository_seed_test.go | red: assertion (0 new tasks, expected 15) |
| T18 | R02 (E23) | TestSeedBenchNewPersonasUseTheS59NameShapeAndDefaultAnswer | bench_task_repository_seed_test.go | red: assertion (0 new tasks, expected 15) |
| T19 | R02 (E25-E28) | TestSeedBenchNewFilesAreAsciiSmallAndVersionOne | bench_task_repository_seed_test.go | red: assertion (45 files do not exist) |
| T20 | R01 (E38, E39) | TestSeedBenchEveryTaskFolderHoldsExactlyTheThreeFiles | bench_task_repository_seed_test.go | red: assertion (5 folders, not 20) |

T02 also runs `cron.Parse` and `cron.LoadZone` on every reference trigger (E11), and for each new task compares request, enums, persona, requirements with recall, gaps, oracle, cron, tz and nodes with §4.5.

## Edge-case decisions (step 2)
| edge case | decision |
|---|---|
| E01 | covered by T01 (folder equals task id, exact id list) and T02 |
| E02, E03 | covered by T02 (spec E02, E03) |
| E04 | covered by T13: the `exactly N in total` count is parsed from the rule, 0 is exempt, other N must equal the computed cron runs |
| E05 | covered by T02 and T13 (spec E04) |
| E06 | builder note: `support-ticket-triage` runs on weekends and has no weekend rule; T02 compares the oracle with §4.5.13 exactly |
| E07 | covered by T13: runs are computed with `cron.CountFireTimes`, and the two weekly 28d tasks must give 4 |
| E08 | new row T16 (no human node before a write that has a `by HH:MM` rule, 4 such rules) |
| E09 | covered by T13 (time stated by persona) and by T02 (the `07:30` rule with cron `15 7 * * *` must parse) |
| E10 | covered by T13: fixed start date 2026-03-02 (a Monday) in the task's own zone, so counts do not depend on the machine |
| E11 | T02 runs `cron.Parse` and `cron.LoadZone` on every task; list, range and step forms are covered by the real cron package |
| E12 | covered by T02 (`CheckSpec` zero problems); no extra row |
| E13 | new row T17 (every write node has an idempotency key); decision: §4.4 wins over the §4.5 node lists that name no key |
| E14 | new row T17 (retry, timeout, data_egress, replay unsafe) |
| E15 | covered by T02 (`CheckSpec` accepts `mcp:` connectors without a catalogue entry, D10) |
| E16 | new row T17 (every llm schema is under `schemas`) |
| E17 | new row T17 (two-item edges in node order, `in:` reads the previous node) |
| E18 | covered by T02 (`CheckPersona`) and by T02's exact recall-field comparison |
| E19 | covered by T07 |
| E20 | covered by T10 and T02 |
| E21 | covered by T08: lower case is checked on gap keywords and recall phrases only, never on answers |
| E22 | covered by T09 |
| E23 | new row T18 (name shape and default answer) |
| E24 | covered by T07: recall phrases are only checked as not empty |
| E25, E26 | new row T19 (ASCII only); T02 compares the loaded text with the table, so a bad YAML quote fails there |
| E27, E28 | new row T19 (version 1, size under 1 MiB) |
| E29 | covered by T12, which now also compares the SHA-256 of the 15 S59 files |
| E30 | covered by T13 (no digit in gap text of the new tasks) |
| E31 | covered by T13 (digits, or the word `one` for 1) |
| E32 | covered by T13 (only rule values are matched; "7 days" is not a rule value) |
| E33 | covered by T03, T04 |
| E34 | covered by T05 |
| E35 | covered by T06 |
| E36 | covered by T08 |
| E37 | out of scope: the assets are embedded and read-only, nothing to prove |
| E38, E39 | new row T20 (every folder has exactly three files; the root holds only folders) |
| E40 | all new package-level names start with `benchSeed`; grep before writing found no clash in `repositories_test` |
