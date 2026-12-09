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

## Integration fix in S35's simulation runtime (second orchestrator decision)
S35's files are outside S53's Owns; the orchestrator let this branch fix two runtime gaps as a recorded integration fix.
- (A) Simulated writes return a schema-shaped result. New `internal/assets/typescript/runtime/sim/simulated_result.ts`:
  `loadOutputSchemas(projectDirectory)` reads each node's output schema from the generated `src/workflow.ts` (node
  definitions) and `src/schemas.ts` (schemas by name), once per simulation; `buildSimulatedResult(request, schemas, now)`
  gives one placeholder per declared field (string: `sim-` + first 12 hex of sha256(idempotency key); `date-time`: the
  virtual clock's now; enum: its first value; integer/number: 0; boolean: false; array: []; object: {}; other: null) plus
  `simulated: true`. A node without an object schema gets `{ simulated: true }`. `createSimulationRuntime` passes it to
  the S27 gate as `simulateResult`, so `record` can bind `publish.out.post_id`.
- (B) One fixture connector per simulation. `SharedSimulationParts` (types file) holds the one fixture connector and the
  output schemas; `run_simulation.ts` builds it on the first attempt (`sharedPartsOf`) and hands the same one to every
  attempt's fresh runtime, so recorded answers advance across fires. The gate, idempotency store and LLM client stay
  fresh per attempt (R13, R21 unchanged); `createSimulationRuntime(paths, clock)` without shared parts still builds a
  new connector, so no S35 test changed.
- Tests: `sim/simulated_result.test.ts`, `sim/simulation_runtime.test.ts` (red against the old behaviour, then green);
  all 659 runtime tests pass. The two TypeScript golden `files.txt` were regenerated with `-update` (one new line each).

## E2E changes from the second decision
- `waveSixSimulationCalendar`: the simulation's `connector_responses.json` holds 45 distinct queued rows (15 fires × up
  to 3 attempts), each used once. The S39 `next_post` recording keeps its one repeat row.
- T10: S27's ledger entry has no `mode` field (`ledger.ts`: "one simulated write in sim/<run-id>/ledger.jsonl"), so the
  per-line `contains "simulate"` check could never pass. It now decodes every line as an S27 ledger entry (schema 1,
  `external_write`, with a key) and requires exactly 15 `x.create_post` entries; the 15-line equality is unchanged.
  (`record` shares publish's key, so the idempotency store skips it and the ledger holds only the 15 posts.)

With these, T10, T15 and T30 are green (25 of 30 rows).

## Integration fix in S35, third orchestrator decision (C, D, E)
- (C) `sim/fault_injector.ts` `drawFault`: exact rules (fire + call, attempt 1) are checked before probability rules,
  so a planned kill is never masked by a 429 or timeout drawn on the same call. Probability draws keep their plan index
  in the seed, so every other draw is unchanged. New TS test "an exact kill wins over a probability rule listed before
  it on the same call" (red before, green after). S35's T11 assertion `probabilityFirst` now expects the kill rule
  (it encoded S35 EC16, "a probability rule listed before an exact kill wins", which the decision reverses).
- (D) `SharedSimulationParts` also holds one fixture LLM client (`createSharedSimulationParts` builds it;
  `createSimulationRuntime` hands it out), so recorded LLM answers advance from fire to fire. The effect gate and the
  idempotency store stay fresh per attempt. New TS tests "recorded LLM answers advance from fire to fire" and "a fourth
  fire finds the recorded LLM answers used up" (red before, green after); the fix-B test's `notEqual(llm)` became
  `equal(shared.llm)`. All 662 runtime tests pass. No runtime file was added, so the golden `files.txt` are unchanged.

## E2E changes from the third decision
- `waveSixBuildableSpec`: `next_post` and `draft` get `retry: {on: [429, 5xx, timeout], max: 3, backoff: exponential,
  respect_retry_after: true}` (`waveSixReadRetryPolicy`), and the copy sets `on_error.notify: slack:#ops`
  (`waveSixNotifyTarget`) so `failures_notified` is decidable. `publish` and `record` are unchanged.
- `llm_responses.json`: the 20 answers have distinct lengths (`waveSixPostPadding`): number 2 is the shortest and
  number 14 the longest, so with the representatives at ledger 0, 3, 6, 9, 12 the smallest- and largest-output edges
  add two new samples and `forge accept` shows 7. The rows' 7 / 14 label assertions are unchanged.
- T16 is skipped (decision E): `t.Skip("NOT RUN: a deployed run-once executes live connectors; there is no fixture mode
  for deployed runs yet (open item for S73 closeout)")`. `src/main.ts --run-once` always builds live MCP connectors and
  the Anthropic client, and S51's runner has no fixture switch; no secret is faked and no live service is called.

With these, T12, T13 and T29 are green (28 of 30 rows green, T16 not run, T11 red).

## Integration fix in S34's generated workflow, fourth orchestrator decision (F)
S44 (R19, D08) decides `failures_notified` from a ledger entry on the notify connector that carries the failed fire's
run id, but no generated code sent one. S34's files are outside S53's Owns; the orchestrator let this branch add it.
- `internal/services/typescript_target.go`: new template field `NotifyTargetJSON`, filled by `failureNotifyTarget`
  (the spec's `on_error.notify`, else the intent's `failure_policy.notify`, else `""`, trimmed). S34 did not render
  `failure_policy.notify` before, so the fallback is new here.
- `src/workflow.ts.tmpl`: `export const notifyTarget`, passed in the `WorkflowModule`.
- `src/forge/run_workflow.ts`: after the final run record of a failed run, `notifyFailure` sends exactly one write
  through `IdempotencyStore.performOnce` (replay `unsafe`) and the S27 effect gate: node id `on_error`, connector = the
  text before `:` (must match `^[a-z][a-z0-9_-]*$`, the S44 pattern), operation `notify`, effects `external_write`,
  payload `{run_id, failed_node, error_code, message (≤ 500 chars), target}` (target = the text after `:`), key =
  sha256 of the canonical JSON `["notify_failure", run id]`. A simulation captures it in the ledger; a live run sends
  it through `LiveEffectGate`. No `:` or a bad scheme sends nothing. A send error is written to stderr and the run
  stays failed with its own error (a simulation still gets the node's runtime error rethrown).
- Tests first: five new tests in `tests/forge/run_workflow.test.ts.tmpl` (one notice with the right fields; a replay
  does not notify twice; no notice without a scheme, with a blank target or for a succeeded run; a failing notice keeps
  the original failure and rethrow; live mode sends once to the slack connector with the key), run by S34 T42 in a
  compiled project, and two Go tests in `typescript_target_test.go` for the rendered target. Three were red before.
  The TypeScript goldens were regenerated with `go test ./internal/services/ -run Golden -update`.

With this, T11 is green with the buildable copy's `on_error.notify: slack:#ops`; its assertions are unchanged.
29 of 30 rows are green; T16 is NOT RUN (decision E).

## Open items
- T16: a fixture (offline) mode for deployed `--run-once` runs, so `forge runs start` can be tested end to end
  without live services (open item for S73 closeout).
- `connectors.example.json` does not list the notify connector; a live run needs it in `connectors.json`, otherwise
  the notice fails with `connector_not_configured` (logged, run stays failed).
- A notify target without `:` (for example the intent's bare `email`) sends nothing, while S44's `findNotifyConnector`
  reads a bare `email` as connector `email` and would report `fail`. Decision F chose "no scheme, send nothing";
  aligning S44 is left for S73 closeout.
- A fire that fails with `restart_limit` (killed on every attempt) is never notified: every attempt died before the
  notice could be sent.
