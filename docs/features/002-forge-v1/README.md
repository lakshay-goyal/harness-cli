# 002 · Forge v1 — the whole PRD, in parallel waves

> Status: **done** · 85 specs (S01–S85) built in 14 waves (W0–W13, see [`08-workflow.md`](08-workflow.md)) · Created 2026-11-28 · PRD: [`00-prd.md`](00-prd.md)

Forge v1 turns an automation idea into a researched, verified, scheduled workflow. Each phase has its own
command, `forge new` runs them all in order and pauses at each human gate, and `forge exec --json` runs the
whole pipeline headless for CI and ForgeBench. The phases are:

```
intake → research → design → build → verify → simulate → deploy → monitor
```

Tests never need a model, Node or a scheduler by default: they run with `FORGE_CORE=scripted`,
`FORGE_JUDGE=scripted` and `FORGE_DEPLOYER=fake`. A real run uses the TypeScript sidecar (`sidecar-ts`),
the codex judge and crontab or launchd.

## What it does

Every flag below comes from `forge <command> --help`. Exit codes follow the shared table in
[`errors-and-validation.md`](../../architecture/errors-and-validation.md); see "Exit codes" after this table.

> Since D1697 (feature 007, 2026-12-14) the commands in this section are internal to the harness. A user process
> registers only the bare agent session (`forge`, `forge -p`) and `forge login`; a harness-started process sets
> `FORGE_INTERNAL_COMMANDS=1` and can run the commands below. The tables remain the internal command reference.

### Project and contracts

| Command | Result | Flags |
|---|---|---|
| `forge init <name>` | Creates `.forge/state.json` (schema version 3) in the `intake` phase | `--goal` |
| `forge status` | Prints name, goal, phase, build cost and a phase table (status, attempts, gate, latest decision); a `Stopped:` line when the last run did not start | `--json` |
| `forge version` | Prints version, commit and build date | — |
| `forge intent show` · `validate` · `sign` | Prints, checks or signs the Intent Contract (`intent.yaml`); `sign` re-runs the use policy and records `intent_signed` | `show --json` · `sign --signed-by` |
| `forge spec show` · `validate` · `schema` | Prints, checks or describes the Workflow Spec (`spec.yaml`) | `show --file --json` · `validate --file` |
| `forge lint` | Runs the eleven L0 lint rules on the spec | `--file`, `--json` |
| `forge recipes list` · `show <id>` · `promote` | Lists or shows the 10 built-in recipes; `promote` proposes recipe updates from claims that recur across projects | `--json` · `promote --answers --from --json --min-runs` |

### The pipeline, phase by phase

| Command | Phase | Result | Flags |
|---|---|---|---|
| `forge intake "<goal>"` | intake | Interviews you and saves `intent.yaml` as a draft. The first question is always which framework or service to build with (`typescript`, `python`, `n8n`, `crewai`, `langgraph`, `agent-sdk`; default `typescript`); the answer is kept as the `framework` assumption | `--answers`, `--use-defaults` |
| `forge research` | research | Runs research again from scratch; later phases become stale | `--answers` |
| `forge gaps` · `gaps decide` | research | Shows the reference workflow and the gaps; `decide` adopts, rejects or defers each gap (gate `gaps_acknowledged`) | `--json`, `--refresh` · `decide --answers` |
| `forge design` · `design pick <letter>` · `design data-handling` | design | Proposes 1 to 3 variants (default 1), scores them, shows where data goes; one variant offers accept, change something or show alternatives; `pick` makes one the spec (gate `variant_picked`) | `--answers --json --no-pick --variants` · `pick --json` · `data-handling --json` |
| `forge diff <a> <b>` | design | Compares two saved variants | `--json` |
| `forge diagram` | design | Prints the spec as a Mermaid flowchart | `--out`, `--variant` |
| `forge compile` | build | Compiles `spec.yaml` into a runnable project and checks that it loads | `--target typescript\|n8n\|agent-sdk`, `--out` |
| `forge build` | build | Builds node by node: the builder writes bodies and prompts, L1 tests check each node (gate `build_compiled`) | `--json` |
| `forge verify` | verify | Runs the ladder L0 to L4, saves the report, and runs the fix loop (gate `verify_thresholds`) | `--fix-budget --full --json --k --layer --node` |
| `forge report` | verify | Writes the verification report as one HTML page, with the workflow diagram | `--file`, `--out` |
| `forge simulate` | simulate | Runs the built workflow on a virtual clock and checks its ledger | `--faults --json --seed --window` |
| `forge accept` | simulate | You rate a sample of outputs and accept or reject the simulation (gate `simulation_accepted`) | `--answers`, `--run` |
| `forge eval labels` | simulate | Turns your acceptance labels into eval cases of the llm node behind each output | — |
| `forge deploy` · `undeploy` | deploy | Installs the verified workflow in crontab or launchd as a canary, or removes it | `deploy --json --probe --target` |
| `forge probe` | deploy | Makes the workflow's read calls with your credentials; never writes | `--json`, `--node` |
| `forge runs` · `runs start` | deploy | Lists the deployed runs, or runs the workflow once (what the scheduler calls) | `--json --limit` · `start --scheduled` |
| `forge logs <run-id>` | deploy | Shows one run: index entries, trace and redacted output | `--json` |
| `forge approvals` · `approve <run-id>` · `reject <run-id>` | deploy | Lists and decides the approvals deployed runs wait for | `approvals --json` · `approve --node` · `reject --node --reason` |
| `forge monitor` | monitor | Checks the monitors and saves failed runs as regression fixtures | `--json` |
| `forge history` · `rollback` | monitor | Lists workflow versions; `rollback` makes an earlier version live again | `rollback --to` |
| `forge update ["<change>"]` | monitor | Changes a deployed workflow safely: new spec, scoped re-verify, shadow run, canary, promote or roll back | `--abort --check --claims --detail --json --reinstall --trigger` |
| `forge adopt <path>` | — | Imports an n8n export or a script, infers a spec and runs L0 | `--json --kind --name` |
| `forge claims recheck` | research | Re-researches claims that are stale or older than 12 months | `--all` |

### Whole pipeline, headless and bench

| Command | Result | Flags |
|---|---|---|
| `forge new "<goal>"` | Runs the whole pipeline from intake to simulation, pausing at each gate | `--answers`, `--use-defaults` |
| `forge resume` | Continues from the first phase that has not passed | `--answers` |
| `forge exec --json "<goal>"` | Runs the pipeline without a person and prints JSON lines | `--ablation --answers --json --output-schema --persona --stop-after` |
| `forge bench run` | Runs every ForgeBench task through `forge exec`, one isolated folder per task | `--binary --filter --label --out --parallel --task-timeout --tasks` |
| `forge bench score <run-dir>` | Turns a bench run into a scorecard | `--skip-citation-check --task --tasks` |
| `forge bench ab` | Runs two Forge builds on the same tasks and says whether the candidate may ship | `--ablation --baseline --candidate --filter --json --out --task-timeout --tasks --workers` |
| `forge bench contribute <run-id>` | Turns a failed production run into a local, anonymized draft task | `--category --consent --difficulty --feasibility --redact` |
| `forge metrics north-star [dir…]` | Shows the verified-and-kept rate of project folders (read-only) | `--json` |

### Exit codes

Every command can exit **1** (internal or disk failure) and **2** (bad input). Every command that needs a
project or an earlier file exits **3** when it is missing (for example `forge lint`, `forge verify`,
`forge monitor` and `forge rollback` in a fresh project). Phase commands exit **5** when an earlier phase or
gate has not passed. The other codes:

| Code | Commands that use it | When |
|---|---|---|
| 4 | `intent sign`, `gaps decide`, `deploy`, `approve`/`reject`, `update`, `new`, `bench contribute`, `design data-handling` | already done or already decided; `design data-handling` when the record is stale |
| 6 | `lint`, `verify`, `design pick`, `monitor`, `probe`, `deploy --probe`, `bench ab`, `exec --output-schema` | a check ran and failed (a tripped monitor, undeclared data egress, the A/B ship rule) |
| 7 | `gaps decide`, `verify`, `accept`, `deploy`, `bench score` | blocked: a rejected must gap, a spent fix budget, a changed claim, a withheld headline |
| 8 | `intake`, `deploy` | the use policy refuses the goal, or the contract does not allow the autonomy level (`intent sign` re-runs the policy and exits 5 when it now refuses) |
| 9 | `compile`, `build`, `simulate`, `verify`, `probe`, `bench run`, `bench ab`, any command that runs an agent | Node, a sidecar, the judge or the scheduler is missing |
| 10 | every long command (`new`, `build`, `verify`, `simulate`, `bench …`) | Ctrl-C or a budget stopped the run |

`forge new`, `forge resume`, `forge research` and `forge exec` return the exit code of the phase that stopped.

## Specs by area

Each spec has a build note in [`built/`](built/) and a review in [`reviews/`](reviews/). Service files are in
`internal/services/`.

| Area | Specs | Main service files |
|---|---|---|
| Foundation: docs, ADRs, seams, phases | S01, S02, S03 | `phase_service.go`, `project_service.go`, `event_log_service.go` |
| Contracts: intent, spec, research files | S04, S05, S06 | `intent_service.go`, `spec_service.go` |
| Agents, sidecars and judges | S07, S08, S09, S15, S16, S17, S18, S19 | `profile_service.go`, `tool_gate_service.go`, `prompter.go` |
| Schedules and secrets | S10, S13 | `secret_scanner.go` (cron parsing is in `internal/cron/`) |
| L0 lint | S12, S23, S84 | `spec_lint_service.go`, `lint_test_index_service.go` |
| Recipes | S14, S60, S82 | `recipe_service.go`, `recipe_promotion_service.go` |
| Intake | S24, S25, S29 | `intake_service.go`, `slot_engine.go`, `use_policy_service.go` |
| Research | S30, S31, S37, S65 | `research_facet_service.go`, `quote_verifier_service.go`, `gap_service.go`, `claim_recheck_service.go` |
| Design | S32, S33, S38, S52, S78, S80 | `design_service.go`, `design_scoring_service.go`, `spec_review_service.go`, `spec_diff_service.go`, `spec_diagram_service.go`, `data_handling_summary_service.go` |
| Generated TypeScript and compile targets | S26, S27, S34, S35, S57, S58 | `compile-target/` (`compile_service.go`, `typescript/target.go`, `n8n/target.go`, `agent-sdk/target.go`, `python/target.go`) |
| Build and verify | S21, S22, S39, S40, S41, S42, S43, S46, S47, S48, S50, S54, S62 | `build_service.go`, `verify_service.go`, `l1_runner_service.go`, `edge_test_service.go`, `traceability_service.go`, `holistic_judge_service.go`, `fix_loop_service.go`, `report_render_service.go` |
| Simulate and accept | S44, S49, S79 | `simulation_service.go`, `acceptance_service.go`, `label_eval_case_service.go` |
| Deploy and operate | S51, S55, S56, S63, S64, S77, S81 | `deploy_service.go`, `approval_service.go`, `monitor_service.go`, `version_service.go`, `update_service.go`, `adopt_service.go`, `live_probe_service.go`, `failure_notification_service.go` |
| Pipeline and headless | S69, S72 | `pipeline_service.go`, `exec_service.go` |
| ForgeBench and metrics | S59, S66, S67, S70, S74, S75, S76, S83 | `bench_runner_service.go`, `bench_scorecard_service.go`, `bench_ab_service.go`, `bench_contribution_service.go`, `north_star_service.go`, `ablation_plan.go` |
| Wiring (wire-wave specs) | S11, S20, S28, S36, S45, S53, S61, S68, S71, S73, S85 | `internal/app/app.go`, `internal/cli/root_command.go` |

## Files, by layer

| Layer | Where | What is there |
|---|---|---|
| command | `internal/cli/` | one `<name>_command.go` per command (49 files), for example `verify_command.go`, `bench_ab_command.go`; the terminal prompter is `terminal_prompter.go` |
| request | `internal/requests/` | `exec_request.go`, `bench_ab_request.go`, `probe_request.go`, `simulate_request.go`, `verify_request.go` … |
| service | `internal/services/` | one `<domain>_service.go` + `<domain>_service_guards.go` per domain (see the table above) |
| lint rules | `internal/services/lintrules/` | one L0 rule per file: `dag_rule.go` (L0-01), `bindings_rule.go` (L0-02), `external_write_rule.go` (L0-03), `autonomy_gate_rule.go` (L0-04), `secrets_rule.go` (L0-05), `rate_limit_claim_rule.go` (L0-06), `traceability_rule.go` (L0-07), `cost_budget_rule.go` (L0-08), `data_egress_rule.go` (L0-09), `can_be_built_rule.go` (L0-17, feature 012), `field_formats_rule.go` (L0-18, feature 012) |
| repository | `internal/repositories/` | one repository per stored file family, for example `project_repository.go`, `research_repository.go`, `version_repository.go`, `run_repository.go`; `project_state_migrations.go` upgrades old `state.json` files |
| adapter | `internal/adapters/` | `core_adapter.go` (+ `sidecar_core_adapter.go`, `scripted_core_adapter.go`), `judge_adapter.go` (+ codex, core, scripted), `deployer.go` (+ `crontab_deployer.go`, `launchd_deployer.go`, `fake_deployer.go`), `node_runner.go`, `web_fetcher.go`, `text_extractor.go`, `process_runner.go`, `persona_prompter.go`, `answer_file_prompter.go`, `jsonl_event_sink.go` |
| sidecar client | `internal/sidecar/` | `client.go`: JSON-RPC 2.0 over stdio |
| sidecar hosts | `sidecars/typescript/`, `sidecars/python/`, `sidecars/protocol/` | the two hosts and the shared JSON Schemas and conformance transcripts |
| cron | `internal/cron/` | `parse.go`, `fire_times.go`, `zone.go`: pure schedule functions |
| assets | `internal/assets/` | embedded files, one `<area>_assets.go` per area: schemas, profiles, rubrics, `recipes/` (10), `bench/tasks/` (20), `typescript/runtime/` (effect gate, ledger, tracing …) |
| model | `internal/models/` | plain structs, for example `project_state.go`, `intent_contract.go`, `workflow_spec.go`, `verify_report.go`, `scorecard.go` |
| DTO / mapper | `internal/dtos/`, `internal/mappers/` | one pair per printed view, for example `verify_dto.go` + `verify_mapper.go` |
| errors | `internal/apperrors/` | one `<domain>_errors.go` per domain, for example `pipeline_errors.go`, `deploy_errors.go`, `bench_errors.go` |
| config | `internal/config/` | `core_config.go`, `judge_config.go`, `deploy_config.go`, `fix_config.go`, `node_config.go`, `sidecar_config.go` |
| logger | `internal/logger/` | `redacting_handler.go`: every log line goes through the secret scanner |
| wiring | `internal/app/app.go`, `internal/cli/root_command.go` | built only by the wire-wave specs (ADR 0006) |

## Rules it enforces

The main guards. Each error lives in `internal/apperrors/`; guards live in `internal/services/`.

| Rule | Where | Error | Exit |
|---|---|---|---|
| phases run in order | `guardPreviousPhasePassed` (`phase_service_guards.go`) | `ErrPhaseOutOfOrder` | 5 |
| a phase's gate must be approved before the next phase | `guardGateApprovedForCurrentRun` (`phase_service_guards.go`) | `ErrGateNotApproved` | 5 |
| re-running a passed phase marks every later phase stale | `StartPhase` (`phase_service.go`) | — | — |
| the use policy refuses a goal | `guardVerdictCanBeApplied` (`use_policy_service_guards.go`) | `ErrRequestRefused` | 8 |
| a regulated domain runs at autonomy L1 at most | `guardRegulatedAutonomy` (`use_policy_service_guards.go`) | `ErrRegulatedAutonomyTooHigh` | 8 |
| an intent is signed once | `guardIntentNotSigned` (`intake_service_guards.go`) | `ErrIntentAlreadySigned` | 4 |
| any error-severity lint finding fails | `LintSpec` (`spec_lint_service.go`) | `ErrLintFailed` | 6 |
| gaps are decided once | `guardGapsLeftToDecide` (`gap_service_guards.go`) | `ErrGapsAlreadyDecided` | 4 |
| a rejected must gap blocks research | `blockResearchForGaps` (`gap_service.go`) | `ErrMustGapRejected` | 7 |
| a variant whose data egress is undeclared cannot be picked | `guardDeclared` (`data_handling_summary_service_guards.go`) | `ErrDataHandlingUndeclared` | 6 |
| verify fails closed: a failed layer fails, an unknown result blocks | `VerdictError` (`verify_thresholds.go`) | `ErrVerificationFailed` / `ErrVerificationBlocked` | 6 / 7 |
| the fix loop stops when its budget is spent | `fixSaveBlocked` (`fix_loop_service.go`) | `ErrFixBudgetExhausted` | 7 |
| deploy needs every earlier gate | `guardDeployPhasePassedWithApprovedGate` (`deploy_service_guards.go`) | `ErrGateNotApproved` | 5 |
| a workflow is deployed once | `guardNotDeployed` (`deploy_service_guards.go`) | `ErrAlreadyDeployed` | 4 |
| deploy refuses an autonomy level the contract does not allow | `guardDeployAutonomyAllowed` (`deploy_service_guards.go`) | `ErrDeployAutonomyRefused` | 8 |
| a changed bound claim stops deploy | `RecheckBeforeDeploy` (`claim_recheck_service.go`) | `ErrClaimsBlockDeploy` | 7 |
| an ablated build never deploys | `Deploy` (`ablation_plan_deploy_guard.go`) | `ErrAblatedGateNotDeployable` | 5 |
| the live probe runs read nodes only | `checkReadNodes` (`live_probe_service_guards.go`) | `ErrInvalidInput` | 2 |
| an approval is decided once | `guardApprovalEntryCanBeDecided` (`approval_service_guards.go`) | `ErrApprovalAlreadyDecided` | 4 |
| a tripped monitor fails the command | `monitorTrippedError` (`monitor_service.go`) | `ErrMonitorTripped` | 6 |
| rollback needs an earlier live version | `chooseRollbackTarget` (`version_service_guards.go`) | `ErrNoEarlierVersion` | 3 |
| one update at a time | `guardNoUpdateInProgress` (`update_service_guards.go`) | `ErrUpdateInProgress` | 4 |
| `forge new` starts a project's pipeline once | `guardPipelineNotStarted` (`pipeline_service_guards.go`) | `ErrPipelineAlreadyStarted` | 4 |
| the A/B ship rule: a candidate that is worse must not ship | `applyABShipRule` (`bench_ab_service_guards.go`) | `ErrCandidateMustNotShip` | 6 |
| a bench contribution needs `--consent` | `guardConsentGiven` (`bench_contribution_service_guards.go`) | `ErrBenchContributionConsentRequired` | 5 |
| the tool-call gate fails closed (no live external write outside deploy) | `DecideToolCall` (`tool_gate_service.go`) | a deny decision, not an error | — |

## Data

All files are listed, with owner and readers, in [`06-contracts.md`](06-contracts.md) section 2 (`.forge/`) and
section 9 (bench folders). The main ones:

| File | What it holds |
|---|---|
| `.forge/state.json` | the project, its eight phases and the gate records |
| `.forge/intent.yaml`, `.forge/spec.yaml` | the Intent Contract and the Workflow Spec |
| `.forge/research/` | `claims.jsonl`, `reference.json`, `gaps.json`, `brief.md` |
| `.forge/variants/<a\|b\|c>/` | each design variant with its score, review and lint |
| `.forge/reports/verify-<time>.json` and `.html` | verification reports |
| `.forge/sim/<run-id>/ledger.jsonl` | the writes a simulated run would have made |
| `.forge/deploy/`, `.forge/runs/`, `.forge/approvals/` | the deployment, run index, traces and approvals |
| `.forge/versions/` | the immutable version store and `live.json` |
| `.forge/events.jsonl`, `.forge/audit.jsonl` | agent events and phase decisions, one JSON object per line |

`.forge/state.json` is schema version 3 (feature 012 split off the legacy build cost). An older file is upgraded when it is loaded
(`project_state_migrations.go`). A fresh `forge init demo --goal "post to X"` writes this (shortened; the real file lists all eight phases):

```json
{
  "schema_version": 3,
  "name": "demo",
  "goal": "post to X",
  "phase": "intake",
  "phases": {
    "intake":   { "status": "pending", "attempts": 0 },
    "research": { "status": "pending", "attempts": 0 }
  },
  "gates": [],
  "build_cost_usd": 0,
  "created_at": "2026-12-10T19:24:33+05:30",
  "updated_at": "2026-12-10T19:24:33+05:30"
}
```

Every file is written atomically, and JSONL files are only appended to. Change a stored format with the
`migration` skill.

## Tests

About 3,200 Go test functions under `internal/`, 157 e2e tests in `tests/e2e/` (one file per wave), and the TypeScript and Python
suites. The main behaviours:

| Behaviour | Test |
|---|---|
| the user's journey: idea → intake → … → scheduled run | e2e `TestUserJourneyFromIdeaToScheduledRun` |
| `forge new` runs the whole pipeline; `forge resume` continues after a pause | e2e `TestNewRunsTheFullPipelineWithScriptedCore`, `TestResumeAfterPauseContinuesFromDesign` |
| `forge exec --json` runs headless and stops where asked | e2e `TestExecJSONWithScriptedCoreStopsAfterResearchAndPrintsResult` |
| phases run in order; a re-run makes later phases stale | `TestStartPhaseBeforePreviousPhasePassedReturnsPhaseOutOfOrder`, `TestStartPhaseAgainMarksLaterPhasesStaleAndAuditsIt` |
| a version 1 `state.json` is upgraded on load | `TestProjectRepositoryUpgradesAVersionOneFileOnLoad`, e2e `TestStatusShowsPhaseTableAndUpgradesOldStateFile` |
| the use policy refuses and fails closed | e2e `TestIntakeRefusesAPurchasedListGoalWithExitCode8`, `TestClassifyRequestFailsClosedWhenTheClassifierBreaks` |
| the tool-call gate never allows a live write outside deploy | `TestDecideToolCallNeverAllowsLiveExternalWriteOutsideDeploy` |
| secrets never reach the logs | e2e `TestLogsNeverContainLiteralSecrets` |
| lint fails on a bad spec | e2e `TestLintOfACyclicSpecExitsWithCheckFailed`, `TestLintCatchesEachSeededPolicyDefect` |
| a rejected must gap blocks | e2e `TestGapsDecideRejectingAMustGapExitsSevenUntilOverridden` |
| design proposes variants and refuses undeclared egress | e2e `TestDesignProposesThreeVariantsAndPicksB`, `TestDesignPickRefusesAVariantWhoseLlmNodeDeclaresNoEgress` |
| verify fails closed and the fix loop repairs or blocks | `TestAggregateVerdictWithMandatoryUnknownIsBlocked`, e2e `TestVerifyRepairsAFailingNodeWithTheScriptedBuilder`, `TestVerifyWritesABlockedReportWhenTheFixBudgetRunsOut` |
| simulation keeps the ledger free of duplicates | e2e `TestSimulateWithFaultsKeepsLedgerFreeOfDuplicates` |
| deploy refuses before acceptance and installs one crontab block | e2e `TestDeployBeforeAcceptanceFailsClosed`, `TestDeployWithCrontabInstallsOneForgeBlock` |
| a changed claim stops deploy | e2e `TestDeployStopsWhenABoundClaimChanged` |
| monitor trips and saves a regression fixture | e2e `TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun` |
| history and rollback | e2e `TestHistoryAndRollbackOnRealBinary` |
| the update flow | e2e `TestUpdateFlowOnRealBinary` |
| the A/B ship rule; an ablated candidate never ships | `TestEvaluateShipRuleFailsClosedOnMissingOrNonNumberValues`, e2e `TestBenchABWithTwoScriptedBuildsShips`, `TestBenchABWithAblationIsNeverShipped` |
| bench contribute without consent writes nothing | e2e `TestBenchContributeWithoutConsentWritesNothing` |
| Ctrl-C exits with the cancelled code | e2e `TestInterruptDuringBuildExitsWithTheCancelledCode` |
| this README keeps the wiring rows | `TestFeatureReadmeRecordsWaveNineWiringAndTheNotRunRow`, e2e `TestFeatureReadmeListsWaveTwoAndTheHandedOnRows` |

Golden files (generated TypeScript, node tests, the report page, the Mermaid diagram) are regenerated, never
hand-edited: see [`testing-strategy.md`](../../testing/testing-strategy.md).

## Not run / open items

Known open items, recorded for a human:

1. A deployed `forge runs start` always runs live; there is no fixture mode for deployed runs. S53 T16 and
   journey steps 5 (`forge runs start`) and 6 (`forge runs`) of `TestUserJourneyFromIdeaToScheduledRun` are NOT RUN.
2. The PRD/S05 x-posting example's `out.scheduled_for <= now()` assert and its `calendar.csv` fixture fail
   closed at L1 under S39's grammar, so `forge build` on that example exits 6.
3. S67 saves an empty `stdout.jsonl` for a task that timed out.
4. S70 allows zero tolerance on wall time, so two identical builds can "regress" by clock noise.

Checks that do not run on every host:

- Node rows (the journey, wave 10 rows T03 to T06 and T10, wave 12 Node rows) skip with `node >= 22.18 not available` on a host without Node ≥ 22.18. They ran and passed on the build host (Node 24).
- Python sidecar suite: NOT RUN without pytest.
- `make lint`: NOT RUN when golangci-lint is not installed.

## Build history

### Wiring status

| wave | wired by | commands added | services added |
|---|---|---|---|
| 1 | S11 | `forge intent show`, `forge intent validate`, `forge spec show`, `forge spec validate`, `forge spec schema` | PhaseService, IntentService, SpecService, EventLogService, ProfileService, ToolGateService |
| 2 | S20 (wire-wave-2) | `forge lint`, `forge recipes list`, `forge recipes show` | SpecLintService, RecipeService, SecretScanner, ProcessRunner, CoreAdapter, JudgeAdapter |
| 3 | S28 (wire-wave-3) | none (`forge lint` now runs all nine L0 rules) | CostService, SlotEngine, UsePolicyService |
| 4 | S36 (wire-wave-4) | `forge intake`, `forge intent sign`, `forge compile` | intake, research, quote-verifier, spec-review and design-scoring services |
| 5 | S45 (wire-wave-5) | `forge gaps` (`decide`), `forge design` (`pick`), `forge diff`, `forge simulate` | gap, design, simulation, test-generation, LLM-eval, trajectory-eval, L1 runner and edge-test services |
| 6 | S53 (wire-wave-6) | `forge build`, `forge accept`, `forge report`, `forge deploy`, `forge undeploy`, `forge runs` (`start`), `forge logs`, `forge approvals`, `forge approve`, `forge reject` | build, acceptance, report, deploy, approval, traceability, holistic judge and spec diff services |
| 7 | S61 (wire-wave-7) | `forge verify`, `forge monitor`, `forge history`, `forge rollback`, `forge recipes promote`; `forge compile` gains `n8n` and `agent-sdk` | VerifyService, MonitorService, VersionService, RecipePromotionService |
| 8 | S68 (wire-wave-8) | `forge update`, `forge adopt`, `forge claims recheck`, `forge bench run`, `forge bench score`; `forge verify` runs the fix loop (`--fix-budget`) | FixLoopService, ClaimRecheckService, AdoptService, BenchRunnerService, BenchScorecardService, UpdateService, CandidateServicesFactory; `forge deploy` re-checks claims first |
| 9 | S71 (wire-wave-9) | `forge new`, `forge resume`, `forge research`, `forge bench ab` | PipelineService, BenchABService |
| 10 | S73 (wire-wave-10) | `forge exec` | ExecService |
| 12 | S85 (wire-wave-12) | `forge probe`, `forge diagram`, `forge metrics north-star`, `forge eval labels`, `forge bench contribute`, `forge design data-handling`; `forge deploy --probe`, `forge exec --ablation`, `forge bench ab --ablation` | NorthStarService, LiveProbeService, SpecDiagramService, LabelEvalCaseService, BenchContributionService, DisclosingDesignService, FailureNotificationService, FailureNotificationQueryService, the no-research lint service, the ablated pipelines and bench runner |

The "wave" column is the wave a wire spec wires: wire-wave-N runs in wave N+1. Wave 11 is S73 alone (it wires wave 10), so there is no wire-wave-11. The deploy service is a chain of wrappers, built in `app.go`:
S51 deploy → S75 ablation guard → S65 claim check → S81 monitors → S77 probe (outermost).

### Handed-on rows

Rows wire-wave-2 could not reach went to the wire spec that first registered a command that runs an agent or judges:

- S17 T37 second part: the first command that runs an agent exits 9.
- S18 T25 second part: a judging command reports `fell_back: true`; with `FORGE_JUDGE=gpt` the first judging command exits 2 naming `FORGE_JUDGE`.
- S07 T33 second part (from S11).
- S19 T31-T32 (addressed to S36).

Rows wire-wave-3 handed on (S28 D08): S21 T24 to S61, S26 T43 to S36, S27 T50 to S45, and S24 T28-T29 and S25 T30 to S36.

### Review flags recorded during the build

Every `REVIEW FLAG` in `specs/.work/REFINEMENTS.md` was handed to the spec it names. These were still listed
as open at the end of the build; the whole-branch review (`feature-review-branch`) has the final word.

Resolved (checked against the code):

- S51 crontab backup permission: written `0600` (`crontabBackupPermission` in `internal/adapters/crontab_deployer.go`).
- S51 stale-lock takeover: a compare-and-swap under a takeover file (`ReplaceStale` in `internal/adapters/deployer_run_lock.go`, test `TestFileRunLockReplaceStaleIsCompareAndSwap`).
- The `logger` package no longer imports `services`: it imports only `internal/models` and `internal/validators`.
- S22/S23 cost errors live in `internal/apperrors/cost_errors.go`.
- The docs index lists `architecture/polyglot-sidecars.md` (S01 Q01).
- S67's child command line (`--persona`, `--stop-after simulate`) is accepted by `forge exec`, proven by `TestExecAcceptsTheBenchRunnerChildCommandLine` (S73 T06, D10).

Still open:

- S51: scheduled runs have no secrets path (Q05). No store lock exists for concurrent Forge processes.
- S51/S56/S63: S56 section 8 says the runner reads `versions/live.json`; S51 runs read the project folder plus a spec-hash check (S51 D19).
- S57/S58: n8n node type ids, `typeVersion`s, parameter shapes, the `ai_languageModel` connection and `settings.timezone` are not verified against docs.n8n.io.
- S55: the auth monitor needs the runtime to emit `unauthorized` on a 401; S27/S34 emit `connector_call_failed`.
- S62: the deploy gate compares audit times with the latest verify report, so any verify clears it; a re-confirmed claim can still fail L0-06 by date.
- Hash format: S04/S05 bare hex vs S14 `sha256:<hex>`.
- S02/S07/S09: private duplicate env readers; S14 uses `yaml.v3` directly instead of `decodeYAMLStrict`; JSON tag vs `_json` wire names (S17 maps); `NumTurns` is lost; S09 should expose `error.data`; ADR 0005 must list the scripted adapters' mutex and S17's two mutexes.
- S35/S44/S48/S49: three readers of the S35 output files; the `--eval-node` I/O contract with S34 and S40.
- S37/S38/S53/S54: re-run of a running or blocked design phase; S54 maps simulate preconditions to `error_infra`.
- S64/S68: `CandidateServicesFactory` wiring and moving the workspace store to repositories (D21).
- S12/S13/S18/S20: spec.yaml location (S12 vs contracts); `EventRedactor` bridged in `app.go`; a bad `FORGE_JUDGE` (S18 vs S07 Q03); a bad `FORGE_DEPLOYER` failing start-up.
- S66/S72: bench isolation is a folder plus an env allowlist only; S72 event content is not checked.
- `06-contracts.md` `ValidateSpec` row (CROSS-SPEC R1); two profile decode-error patterns, repositories vs apperrors (CROSS-SPEC R2, S08).
- S83 Q07: two seed tasks have no `by HH:MM` oracle check. S75 Q13: `--ablation` is refused outside a ForgeBench task workspace; S75 Q02/Q03: scorecard fields are not printed and L2 to L4 are not listed in the verify report.

`make test-runtime` (changed by wire-wave-3) runs every `*.test.ts` under `internal/assets/typescript`, not only `runtime/`.

### Stages

| # | Stage | Skill | Output |
|---|---|---|---|
| 1 | Explain | prd-explain | 01-explain.md |
| 2 | Requirements | prd-requirements | 02-requirements.md |
| 3 | Product decisions (GATE) | prd-grill-me | 03-questions.md, 03-answers.json |
| 4 | Domain language | domain-model | docs/glossary.md |
| 5 | Diagrams | prd-diagram | 04-diagrams.md |
| 6 | Architecture | prd-architecture | 05-architecture.md |
| 7 | Cartography | feature-exploration | 06-context.md, 06-contracts.md |
| 8 | Technical insight | prd-insight | 07-insight.html |
| 9 | Build order | feature-workflow | 08-workflow.md |
| 10 | Specs | spec-orchestrator → feature-spec | specs/Sxx-*.md |
| 11 | RFC (GATE) | feature-rfc | 09-rfc.md |
| 12 | Per spec: worktree → red tests → green → review → insight | feature-worktree, feature-tdd, feature-execute, feature-review, feature-insight | specs/*.tests.md, reviews/, insight/ |
| 13 | Whole-feature review | feature-review-branch | reviews/branch-review.md |
| 14 | Final docs | docs-writing | this README |

S31 T34 (Python quote extractor): NOT RUN, no lazy Python sidecar client is specified (S71 Q01); the quote verifier stays on the Go text extractor.
