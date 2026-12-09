# S51 built: deploy to the local scheduler (crontab, launchd), canary approvals, runs and logs

`forge deploy` installs the verified, simulated workflow in the local scheduler as a **canary** deployment. The
scheduler never runs node itself: it runs `forge runs start --scheduled`, so Forge keeps one live run at a time, checks
that `spec.yaml` is still the deployed one, counts canary runs, and auto-approves human nodes after the canary (L2, L3
only). `forge runs`, `forge logs`, `forge approvals`, `forge approve` and `forge reject` show and steer the runs.

The commands, services, repositories, adapters, config, mapper and errors exist and are tested, but they are **not
wired** yet. `internal/app/app.go` and `internal/cli/root_command.go` belong to wire-wave-6 (S53), which builds
everything with the §8 wiring, registers the seven constructors and adds the e2e rows T48–T49.

## Commands
| command | args | flags | output (text) | exit codes |
|---|---|---|---|---|
| `forge deploy` | — | `--target` (default `local-cron`), `--json` | `Deployed forge-1a2b3c4d5e6f with crontab (canary: 0 of 3 good runs)` / `Schedule: 0 9,13,18 * * 1-5 (Europe/Berlin, calendar)` / `Needs in the scheduler environment: ANTHROPIC_API_KEY, X_API_TOKEN` (only when names are needed) | 0, 1, 2, 3, 4, 5, 8, 9 |
| `forge undeploy` | — | — | `Undeployed forge-1a2b3c4d5e6f (crontab)` | 0, 1, 3, 4, 9 |
| `forge runs` | — | `--limit` (20, 1–1000), `--json` | `run-… succeeded schedule canary 2026-11-30T12:00:02Z` per run, or `No runs yet.` | 0, 1, 2 |
| `forge runs start` | — | `--scheduled` | `not a fire time` · `Run run-… waiting_approval (canary 1 of 3)` · `Run run-… skipped: run run-… is still running` | 0, 1, 3, 4, 9 |
| `forge logs` | `<run-id>` | `--json` | index rows, `Version: … Spec: …`, span rows `draft ok 1840ms $0.0123`, `--- output ---`, the redacted output | 0, 1, 2, 3 |
| `forge approvals` | — | `--json` | `run-… approve cli "would post to x: …" (expires 2026-12-02T18:00:03Z)`, `[expired]` suffix, or `No pending approvals.` | 0, 1 |
| `forge approve` | `<run-id>` | `--node` | `Approved run-…/approve; run succeeded` | 0, 1, 2, 3, 4, 9 |
| `forge reject` | `<run-id>` | `--reason` (needed), `--node` | `Rejected run-…/approve; run failed (approval_rejected)` | 0, 1, 2, 3, 4, 9 |

A failed workflow run is a result, not an error: `runs start`, `approve` and `reject` exit 0 and print the status
(Q03). Argument and flag errors (extra arguments, 0 or 2 run ids, `--limit abc`, `reject` without `--reason`) exit 2
before any service call.

## Files, by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/deployment.go`, `run_record.go`, `approval.go` | `Deployment`, `RunIndexEntry`, `RuntimeRunRecord`, `TraceSpan`, `RunOutcome`, `RunLog`, `ApprovalFile`, `ApprovalEntry`, `ApprovalDecision`, `PendingApproval`, `ApprovalTimeLayout` |
| errors | `internal/apperrors/deploy_errors.go` | the 19 errors of §4.6, plus the sentinel `ErrManagedBlockBroken` (re-exported by adapters) |
| config | `internal/config/deploy_config.go` | `LoadDeployConfig`, `ResolveDeployerName`, `DeployerCrontab/Launchd/Fake` |
| adapter | `internal/adapters/deployer.go` | `SchedulerEntry`, `CalendarInterval`, `Deployer`, `SchedulerProgramError`, `CheckSchedulerEntry`, the 30 s program call, the atomic write with a file mode |
| adapter | `internal/adapters/crontab_deployer.go` | `RenderCrontabBlock`, `ReplaceManagedBlock`, `RemoveManagedBlock`, `NewCrontabDeployer` (`crontab -l`, backup 0600, `crontab -`) |
| adapter | `internal/adapters/launchd_deployer.go` | `RenderLaunchdPlist`, `NewLaunchdDeployer` (plist 0644, `bootout`, `bootstrap`; a plist launchd did not load is removed again) |
| adapter | `internal/adapters/fake_deployer.go` | `NewFakeDeployer` (`deploy/fake_scheduler.json`, no program) |
| adapter | `internal/adapters/deployer_run_lock.go` | `RunLock`, `NewFileRunLock` (exclusive create: content written to a temporary file, then hard-linked, so the lock is never seen empty; `ReplaceStale` under `run.lock.takeover`) |
| repository | `internal/repositories/deployment_repository.go`, `run_repository.go`, `approval_repository.go` | `deploy/deployment.json`; `deploy/runs.jsonl` + `runs/<id>/{run.json,trace.jsonl,output.log}`; `approvals/<id>.json` |
| service | `internal/services/deploy_service.go` + `deploy_service_guards.go` | `Deploy`, `Undeploy`, `StartRun`, `DecideRun`, `PlanSchedule`, `NewLiveRunID`, `DeployEntryID`, `CanaryRunsRequired` (§5's `_schedule` and `_run` files are merged in, D39) |
| service | `internal/services/approval_service.go` + `approval_service_guards.go` | `ListPendingApprovals`, `DecideApproval`, `PendingNodeIDs` |
| service | `internal/services/run_query_service.go` | `ListRuns`, `GetRunLog` |
| dto | `internal/dtos/deploy_dto.go` | `DeploymentDTO`, `RunOutcomeDTO`, `RunListDTO`, `RunRowDTO`, `RunLogDTO`, `SpanDTO`, `ApprovalListDTO`, `ApprovalRowDTO` |
| mapper | `internal/mappers/deploy_mapper.go` | the five `To…DTO` functions (times RFC 3339 UTC, `""` when unset) |
| command | `internal/cli/deploy_command.go`, `runs_command.go`, `logs_command.go`, `approvals_command.go` | `newDeployCommand`, `newUndeployCommand`, `newRunsCommand` (+ `start`), `newLogsCommand`, `newApprovalsCommand`, `newApproveCommand`, `newRejectCommand` |

## Rules worth knowing
- **Deploy order:** target `local-cron` → no canary/live deployment (an undeployed one is replaced, counters at 0) →
  verify and simulate passed with the latest `verify_thresholds` / `simulation_accepted` approved → L3 refused for a
  financial irreversible action or an unanswered `irreversible_actions` assumption (exit 8) → trigger `schedule` or
  `poll` → S10 parse and zone → `node` found with `LookPath`, `src/main.ts` present → entry built and checked (no line
  break, CR or NUL anywhere) → phase deploy started → install (failure blocks the phase) → save (failure uninstalls
  again) → audit `deployed`.
- **Entry:** id `forge-<12 hex of sha256(FORGE_DIR)>`; command `[<forge>, runs, start, --scheduled]`; working folder
  = project; environment `FORGE_DIR`, `FORGE_NODE_COMMAND`, `FORGE_PROJECT_DIR`, `PATH=<node folder>:/usr/bin:/bin`
  (sorted); log `deploy/scheduler.log`. No secret value is ever written.
- **Schedule mode:** `calendar` only when the workflow zone and the machine zone have the same UTC offset at every
  15-minute step of the next 366 days and launchd needs 1–256 intervals; otherwise `minute_tick` (`* * * * *`,
  `StartInterval 60`) and Forge filters fire times with S10. No `CRON_TZ`.
- **Crontab:** a managed block `# BEGIN <id> (managed by forge, do not edit)` … `# END <id>`; markers match whole lines
  only; a broken block is refused without a write (exit 1); paths single-quoted, `%` → `\%`; the old crontab is backed
  up to `deploy/crontab.backup` (0600) before every `crontab -`; the last block removed writes an empty crontab, never
  `crontab -r`.
- **Runs:** a scheduled tick that is not due writes nothing and takes no lock. A due tick or a manual run takes
  `deploy/run.lock`; a fresh holder makes a tick `skipped` and a manual run exit 4; a holder older than the run timeout
  + 5 min (or unreadable) is replaced through `ReplaceStale`. The lock's `started_at` is the time the lock is taken
  (also for a resumed run), it is refreshed through `ReplaceStale` before every auto-approval round (a refused refresh
  stops the rounds), and it is removed at the end only while it still holds this run's bytes. Under the lock: `last_fire_at` saved (failure stops the
  run), spec hash checked (changed → `refused`, exit 4), required secrets checked (missing → `failed secret_missing`,
  exit 9), then `running`, node, output (redacted), final entry. Status comes from this run's `RunSummary` line, else
  exit 0/3/other; a timeout is `timeout`, a cancel is `cancelled` (the context error comes back), node that cannot
  start is `node_unavailable` (exit 9).
- **Canary:** a canary run that succeeds adds 1, one that fails resets to 0 (warning). At `canary_runs_required`
  (intent `canary_runs`, at least 1) Forge approves `canary_slo` as verifier, completes phase deploy, sets `live` and
  audits `canary_passed`; if the phase cannot pass, the error is logged and the deployment stays canary.
- **Approvals:** only `pending` entries change; `approve` refuses an expired entry, `reject` allows it; two pending
  without `--node` is exit 2; with nothing pending and no `--node`, a decided entry is exit 4 (already decided), and
  only a file without entries is exit 3. `approve`/`reject` take the run lock, check the spec hash and secrets **before** writing
  the decision, then resume the same run id (trigger `resume`). After the canary, L2/L3 auto-approve pending, unexpired
  entries as `autonomy` for at most 10 rounds; L0/L1 and canary deployments never decide anything.

## Data on disk (under `.forge/` unless noted)
| path | writer |
|---|---|
| `deploy/deployment.json` | deploy, undeploy, runs (canary count, `last_fire_at`) |
| `deploy/runs.jsonl` | every run start, skip, refusal and end (latest line per run id wins) |
| `deploy/run.lock`, `deploy/run.lock.takeover` | the run lock adapter (exist only while a run or a takeover goes on) |
| `deploy/crontab.backup` | the crontab deployer (mode 0600) |
| `deploy/scheduler.log` | cron / launchd |
| `deploy/fake_scheduler.json` | the fake deployer |
| `runs/<run-id>/output.log` | runs (redacted node output, one header per attempt) |
| `approvals/<run-id>.json` | the S27 runtime; Forge changes only pending entries |
| `~/Library/LaunchAgents/<id>.plist` (outside `.forge`) | the launchd deployer |

## How to try it (after S53 wires it)
```bash
FORGE_DEPLOYER=fake forge deploy          # no real scheduler touched; entries go to deploy/fake_scheduler.json
forge runs start                          # a manual run; prints "Run run-… <status> (canary n of N)"
forge approvals                           # pending human approvals
forge approve <run-id> --node approve     # resume the run
forge runs && forge logs <run-id>
forge undeploy
```
Redeploy after moving or upgrading the `forge` binary, or after moving the machine to another time zone: the entry
holds the absolute path and the schedule mode chosen at deploy. A `minute_tick` deployment adds a `not a fire time`
line to `deploy/scheduler.log` every minute (no rotation in v1).

## Tests
62 of the 63 manifest Go rows are green. Here is what each package covers:
- `internal/config`: T01, T54.
- `internal/repositories`: T02–T04, T62.
- `internal/adapters`: T05–T14b, T50–T52.
- `internal/services`: T15–T41, T53, T55–T61, T63.
- `internal/mappers`: T42.
- `internal/cli`: T44–T47.

T43 is red in one subtest (`json`), which is **disputed**. That subtest compares the raw bytes of the nested
`required_secrets` value with compact JSON (`["ANTHROPIC_API_KEY","X_API_TOKEN"]`). The same test also requires the
object to be indented by two spaces (R36), and Go's `json.MarshalIndent`, used by every `--json` command in the repo,
indents nested arrays too. The code follows R36 and the repo convention. The fix belongs in the test: compare the
decoded value instead of raw bytes.

T48–T49 are e2e rows handed to wire-wave-6 (S53, `tests/e2e/wave_06_e2e_test.go`). They were not written here.

## Checks
| check | result |
|---|---|
| fmt-check | passed |
| vet | passed |
| build | passed |
| test | failed: only the disputed T43 `json` subtest |
| test-race | failed: the same T43 `json` subtest; no data race reported |
| test-e2e | passed (the existing e2e suite only) |
| test-sidecars | passed (TypeScript and Python) |
| test-runtime | passed |
| cover | failed: `go test` fails on the disputed subtest. Total coverage is 91.5% (minimum 60%) |
| lint | NOT RUN (golangci-lint is not installed) |
| e2e T48–T49 | NOT RUN (handed to S53, wire-wave-6) |
