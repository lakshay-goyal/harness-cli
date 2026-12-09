# S53 built: wire wave 6

## What it does
Makes the wave 6 services reachable: `forge build`, `accept`, `report`, `deploy`, `undeploy`, `runs` (with `runs start`),
`logs`, `approvals`, `approve` and `reject`. The traceability, holistic judge and spec diff services are on `App` for S61.

## Files by layer
- services: `internal/services/acceptance_human_label_source.go` (reads S49 labels for S48; keeps the run's newest session, in file order; empty non-nil list when none; repository error returned unchanged).
- wiring: `internal/app/app.go` (nine `App` fields, eight repositories, `addWaveSixServices` and helpers, `newDeployer`, `newDeploySettings`, `unavailableDeployService`), `internal/cli/root_command.go` (ten commands).
- docs: the two README status lines.

## Rules
- A bad `FORGE_DEPLOYER` does not stop start-up. `DeployService` becomes a stand-in that returns the settings error (exit 2); `approvals` and `runs` keep working.

## How to try it
`FORGE_DEPLOYER=fake forge deploy`, then `forge runs start`, `forge approvals`, `forge approve <id>`.

## Test changes from orchestrator decision
All in `tests/e2e/wave_06_e2e_test.go` (S53's own file); no assertion of any row was removed or loosened.
1. `waveSixBuildableSpec` + `waveSixCalendarFixtureName`: the wave-6 journey's design variants carry a copy of the S05
   x-posting spec whose `next_post.verify` uses only forms S39 supports: assert `out.status == 'queued'` (the
   `out.scheduled_for <= now()` assert is dropped) and fixture `calendar` (bare name) instead of
   `tests/fixtures/calendar.csv`. `waveSixBuildScript` puts that copy into every variant proposal. S05 and S39 are unchanged.
2. `waveSixWriteFixtures` also seeds the files S39's generated L1 tests read:
   `tests/fixtures/next_post/recorded/calendar.json` (an S27 connector recording answering `read_rows` with a queued row)
   and the three filled guard mutants `tests/fixtures/guard/mutants/{duplicate_post,dead_link,banned_term}.json`
   (S39 keeps a fixture that already exists instead of writing a null stub).
3. `waveSixGuardBodyTS`: the scripted guard body now catches those three known-bad inputs (row already posted, link on
   the never-resolving `.invalid` domain, a banned word) and passes everything else. The old body passed every input,
   which S39's mutant test rejects by design ("a guard that catches nothing fails verification").
4. The 20 recorded LLM answers in `llm_responses.json` now carry a `link` (`DraftPost.link`), because `publish` binds
   `draft.out.link` and the S34 runtime fails a missing field with `missing_input`.
5. T14: the report fixture is `waveSixCanonicalReportJSON`, the canonical `testutil.NewTestVerifyReport()`
   (schema_version 1) encoded exactly as the S21 repository's `SaveReport` writes it, instead of
   `testutil.PRDVerifyReportExampleJSON` (which has no `schema_version`).

With these, T08, T09 and T14 are green; `forge build` exits 0 on the x-posting journey.

## Not green (blocked, see the result)
T10, T11, T12, T13, T15, T16, T29 and T30 all start with `forge simulate --window 7d --seed 42` on the built
project, which now exits 7:
```
15 fires: 0 succeeded, 15 failed · 1 ledger entries · 0 duplicates · 0 on weekends
On Wed 09 Dec 18:00 it would call x.create_post (node publish): {"link":"https://example.com/posts/1","text":"Fixture post number 1"}
  unknown failures_notified     ?/15
    there are failures but no notify connector (on_error.notify or failure_policy.notify needs a scheme like slack:#ops)
Error: simulation run-… is inconclusive: failures_notified: …
```
Every fire ends `workflow_failed` with `record: missing_input`. The causes are outside S53's Owns:
- `record` binds `publish.out.post_id`, but a simulated write returns `{ simulated: true }`: S35's
  `createSimulationRuntime` never passes S27's `simulateResult`, so no fake post id exists.
- R09 expects 15 ledger entries, but `publish`'s key is `sha256(next_post.out.row_id)` and S35 builds a fresh fixture
  connector per fire, so every fire reads the same first row and the idempotency store keeps one entry (checked with 40
  distinct rows: still 1 entry). `record` is also a `write`, so it would add ledger entries of its own.
- With failures, `failures_notified` needs a notify connector scheme; the x-posting intent's `failure_policy.notify`
  is `email` (no scheme), so the result is unknown (exit 7).
