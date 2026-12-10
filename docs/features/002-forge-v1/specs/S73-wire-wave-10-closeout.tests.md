# S73 test manifest

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | TestNewAppWithDependenciesBuildsTheExecService | internal/cli/cli_test.go | red: compile (application.ExecService undefined) |
| T02 | R03 | TestRootCommandRegistersExec | internal/cli/cli_test.go | red: compile (application.ExecService undefined in same package; the exec command is not registered) |
| T03 | R03, R05 | TestExecJSONWithScriptedCoreStopsAfterResearchAndPrintsResult | tests/e2e/wave_10_e2e_test.go | red: assertion (exit 1, unknown command "exec") |
| T04 | R05, R10 | TestExecWithPersonaNeverOverridesMustGap | tests/e2e/wave_10_e2e_test.go | red: assertion (exit 1, unknown command "exec") |
| T05 | R05, R10 | TestExecWithPersonaRevealsOnlyAskedRequirements | tests/e2e/wave_10_e2e_test.go | red: assertion (exit 1, unknown command "exec") |
| T06 | R04, R10 | TestExecAcceptsTheBenchRunnerChildCommandLine | tests/e2e/wave_10_e2e_test.go | red: assertion (exit 1 instead of 3 and 0, unknown command "exec") |
| T07 | R06, R08 | TestUserJourneyFromIdeaToScheduledRun | tests/e2e/journey_e2e_test.go | red: assertion at step 5 (`runs start` run fails with connector_not_configured; see decision J1). Steps 1-4 pass today |
| T08 | R07 | TestUserJourneyFromIdeaToScheduledRun (Node-less run) | tests/e2e/journey_e2e_test.go | green-before: `requireNodeForJourney` skips with the spec text; checked by the spec section 10 command, not run on this Node host |
| T09 | R09 | doc check (no Go test) | docs/features/002-forge-v1/README.md, docs/features/README.md | red: docs not yet written (reviewer check) |
| T10 | R05 | TestBenchABWithTwoScriptedBuildsShips | tests/e2e/wave_10_e2e_test.go | red: assertion (exit 6; both bench children error_infra because `forge exec` does not exist) |

## Edge-case decisions

- E01 -> T02. E02 (goal shape) -> S72 only. E03 -> S72 only. E04 -> S72 only. E05 -> T06 (missing answers, exit 3). E06 -> S72 only.
- E07 -> S72 only. E08 -> covered by D09 and the persona writer (T04, T05). E09 -> T04 (paused would show exit 5). E10 -> default to the three R10 gates; T06 writes sign_intent, design_pick and accept.
- E11 -> T06 (simulate passes with accept listed). E12 -> T04. E13 -> T05 (asserts the unasked hidden answers of the seed are absent). E14 -> T03 (one result line, last; stderr has no JSON). E15 -> T03.
- E16 -> T03 to T06 for exit 0, 2, 3, 5, 7; the others stay S72 unit rows. E17 -> T06. E18 -> out of scope: the layout helper uses t.TempDir. E19 -> T06 (absolute persona path); relative case out of scope.
- E20 -> out of scope as a test row (newApplication returns on a wave nine error before wave ten); the implementer must keep that order. E21 -> out of scope (no behaviour to assert). E22 -> S72 only. E23 -> structure only, no timestamps asserted. E24 -> T07 sets TZ=UTC.
- E25 -> T08 and requireNodeForJourney checks the version. E26 -> T09 (README). E27 -> T09. E28 -> T07 (all steps checked for the planted secret); exec redaction out of scope. E29 -> T07 (FORGE_CRONTAB_COMMAND and FORGE_LAUNCHCTL_COMMAND point to /nonexistent).
- E30 -> out of scope (idempotency of deploy and undeploy is an S51 row). E31 -> S72 only. E32 -> T07 step 5 accepts waiting_approval; step 7 checks alerts.jsonl is unchanged. E33 -> T07 step 3 (exactly one page, no script). E34 -> T07 (state file read after each step).
- E35 -> T07 (every step checks no `"kind":` line). E36 -> T10 globs `ab/*/ab_result.json`. E37 -> new helpers keep the spec names; every other package-level name carries the waveTen or journey prefix and was grepped for clashes. E38 -> no clash. E39 -> T09. E40 -> out of scope (S72 unit level).

## Decisions

- J1: S73 §4.3 step 5 expects `forge runs start` to exit 0, but a deployed run executes live connectors and needs real secrets (S53 T16 is skipped for the same reason). Today the run fails with exit 9 (connector_not_configured). The test keeps the spec's assertion and is not weakened; the build step needs a fixture mode or the spec needs a change. Reported to the orchestrator.
- J2: T10 uses `--filter outreach_email` and `--out out`: S67 matches a filter only against a task id or category exactly, and `--out` must be relative to the project folder.
- J3: the verify page of step 3 is searched in `.forge/reports/verify-*.html` (next to the report JSON) and in `<project>/reports/`.
- J4: the journey also sets ANTHROPIC_API_KEY (= the planted secret), GOOGLE_SHEETS_TOKEN and X_API_TOKEN so the scheduler guard passes; only fake values.
