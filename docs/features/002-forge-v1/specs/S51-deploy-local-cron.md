# S51 · Deploy to the local scheduler (crontab, launchd), canary approvals, runs and logs

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 6 · **Depends on:** S03, S04, S05, S10, S13, S18, S27, S34
- **Requirements covered:** REQ-F12, REQ-SAFE07
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
After `forge accept` a project is verified and simulated, but nothing runs it on a schedule. Today Forge has only
`init`, `status` and `version` (06-context.md "Entry and wiring", `internal/cli/root_command.go:20-24`). The PRD
(00-prd.md §8 phases 6–7, lines 446–464) asks for a deploy adapter ("local cron or launchd"), approval of the
first N runs ("the canary autonomy level from the contract"), and a way to see runs and logs (`forge deploy --target …
/ forge runs / forge logs`, line 791). §14 (lines 807–811) defines the autonomy levels and refuses L3 for
irreversible financial actions (REQ-SAFE07).

The compiled project can already run once in live mode (`node src/main.ts --run-once [--run-id]`, exit 0/1/3,
S34 §4.9). The runtime writes `runs/<run-id>/run.json`, `trace.jsonl` and `approvals/<run-id>.json`
(S27 §4.4, §4.6). But S27 leaves three things to this spec: the Go side of approvals (it may change only
`pending` entries, S27 D18), the rule that only one live run runs at a time (S27 §8), and redacting traces when Forge
reads them. FileStore cannot list folders (`ListFiles` is files only, 06-contracts §5 S02), so Forge also needs its own
index of runs.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the user runs `forge deploy` (default `--target local-cron`) and every guard passes THE SYSTEM SHALL start phase `deploy`, install one scheduler entry, save `deploy/deployment.json` with status `canary`, append an audit entry `deployed`, print the §4.8 summary and exit 0. |
| R02 | IF `--target` is not `local-cron` THEN THE SYSTEM SHALL exit 2 with `ErrInvalidInput` field `target` and change nothing. |
| R03 | IF phase `verify` or `simulate` is not `passed`, or the latest decision of gate `verify_thresholds` or `simulation_accepted` is not `approved`, THEN THE SYSTEM SHALL exit 5 with S03's `ErrGateNotApproved` naming the first failing gate (verify first), and install nothing. |
| R04 | IF the intent's autonomy is `L3` and any `irreversible_actions` entry has `financial: true`, or autonomy is `L3` and no assumption with slot `irreversible_actions` and `assumed: false` exists, THEN THE SYSTEM SHALL exit 8 with `ErrDeployAutonomyRefused` and install nothing. |
| R05 | IF the spec trigger type is not `schedule` or `poll` THEN THE SYSTEM SHALL exit 2 with `ErrDeployTriggerUnsupported` naming the type. IF the schedule text (`cron`, else `every`) does not parse with `cron.Parse`, or the zone (`trigger.tz`, else the intent's `owner_timezone`) does not load with `cron.LoadZone`, THEN it SHALL exit 2 with the S10 error unchanged. |
| R06 | IF the node command (S34's `FORGE_NODE_COMMAND`) is not found with `ProcessRunner.LookPath` THEN THE SYSTEM SHALL exit 9 with `ErrDeployDependencyUnavailable` (program `node`). IF `src/main.ts` does not exist in the project folder THEN it SHALL exit 3 with `ErrCompiledWorkflowNotFound`. |
| R07 | IF `deploy/deployment.json` exists with status `canary` or `live` THEN `forge deploy` SHALL exit 4 with `ErrAlreadyDeployed` and change nothing. A file with status `undeployed` SHALL be replaced by the new deployment (counters start at 0). |
| R08 | WHEN Forge builds the scheduler entry THE SYSTEM SHALL use the entry id `forge-<first 12 hex of sha256(absolute FORGE_DIR)>`, the command `[<absolute forge>, "runs", "start", "--scheduled"]`, the working folder = the absolute project folder, the environment `FORGE_DIR`, `FORGE_PROJECT_DIR`, `FORGE_NODE_COMMAND` (absolute, from `LookPath`) and `PATH` = `<folder of node>:/usr/bin:/bin`, and the log file `<FORGE_DIR>/deploy/scheduler.log`. It SHALL put no secret value in the entry. |
| R09 | WHEN the workflow zone and the machine zone have the same UTC offset at every 15-minute step of the next 366 days THE SYSTEM SHALL install the schedule's `Canonical` line (crontab) or its calendar intervals (launchd, R13), with schedule mode `calendar`. Otherwise it SHALL install a once-a-minute tick (`* * * * *`, launchd `StartInterval` 60) with schedule mode `minute_tick`. |
| R10 | WHEN the crontab deployer installs an entry THE SYSTEM SHALL read the current crontab (`crontab -l`; exit 1 with stderr containing `no crontab for` means empty), save it to `deploy/crontab.backup` with mode 0600 (temp file in the same folder, then rename), replace the text between `# BEGIN <id>` and `# END <id>` (or append the block when absent), keep every other line byte for byte, and write the result with `crontab -` on stdin. Installing the same entry twice SHALL give the same crontab. |
| R11 | IF the current crontab holds a `# BEGIN <id>` without a matching `# END <id>` (or the reverse, or two blocks for the id) THEN the crontab deployer SHALL return `adapters.ErrManagedBlockBroken` and run no write; the service SHALL exit 1 with `ErrSchedulerFailed` naming the scheduler and operation. |
| R12 | WHEN the crontab line is rendered THE SYSTEM SHALL quote every path in single quotes (a `'` inside becomes `'\''`) and escape every `%` as `\%`. IF any path or environment value holds a newline, carriage return or NUL THEN `adapters.CheckSchedulerEntry` SHALL fail and the service SHALL exit 2 with `ErrInvalidInput` field `path`. |
| R13 | WHEN the launchd deployer installs an entry THE SYSTEM SHALL write `<LaunchAgents dir>/<id>.plist` atomically (mode 0644, folder created), run `launchctl bootout gui/<uid>/<id>` (a non-zero exit is ignored) and then `launchctl bootstrap gui/<uid> <plist path>`. Calendar intervals SHALL omit a field whose list is full (60 minutes, 24 hours, 12 months, unrestricted day fields), take the product of the other lists, and, when day of month and day of week are both restricted, use the union of the two products (cron's OR rule). IF the result has more than 256 intervals THEN the mode SHALL be `minute_tick`. |
| R14 | IF the scheduler program cannot be found THEN the service SHALL exit 9 with `ErrDeployDependencyUnavailable` naming it. IF it runs and exits non-zero (other than the cases R10 and R13 allow) THEN it SHALL exit 9 with `ErrSchedulerFailed` holding the exit code and the first 200 characters of stderr, and phase `deploy` SHALL be blocked with that reason. |
| R15 | IF saving `deployment.json` fails after the entry was installed THEN THE SYSTEM SHALL call `Uninstall` for the entry, log both errors and exit 1 with `ErrSavingDeployment`. |
| R16 | WHEN the user runs `forge undeploy` THE SYSTEM SHALL uninstall the entry with the deployer named in `deployment.json` (a missing entry is not an error), set status `undeployed` and `undeployed_at`, append audit `undeployed`, print `Undeployed <id> (<scheduler>)` and exit 0. IF there is no deployment or it is already `undeployed` THEN it SHALL exit 3 with `ErrDeploymentNotFound`. IF the configured deployer differs from the recorded one THEN it SHALL exit 4 with `ErrDeploySchedulerMismatch`. |
| R17 | WHEN `forge runs start --scheduled` runs THE SYSTEM SHALL compute the due fire times with `cron.NextFireTimes(schedule, zone, from, now)`, where `from` is the later of `last_fire_at` and `now − 5 minutes`. IF there is none THEN it SHALL print `not a fire time` and exit 0 without taking the lock or writing any file. |
| R18 | WHEN a run is due (scheduled) or asked for (`forge runs start` without `--scheduled`) THE SYSTEM SHALL take the run lock `deploy/run.lock` (exclusive create), re-check the due time under the lock, set `last_fire_at` to the latest due time (scheduled only), and release the lock when the run ends, on every path. |
| R19 | IF the run lock is held by a run that started less than run timeout + 5 minutes ago THEN a scheduled run SHALL append an index entry with status `skipped` and reason `run <id> is still running` and exit 0, and a manual run SHALL exit 4 with `ErrRunInProgress`. IF the holder is older THEN the service SHALL call `RunLock.ReplaceStale` with the holder bytes it read; WHEN that returns true it SHALL log a warning and go on; WHEN it returns false (another process took over first, or `deploy/run.lock.takeover` exists) it SHALL act as if the lock is held, with skip reason `the stale run lock could not be taken over`. IF the lock file is not valid JSON THEN it SHALL be treated as older. |
| R20 | IF `deployment.json` is missing or `undeployed` THEN `forge runs start`, `approve` and `reject` SHALL exit 3 with `ErrDeploymentNotFound`. IF the `SpecHash` of `spec.yaml` differs from the deployed `spec_hash` THEN it SHALL append an index entry with status `refused` and exit 4 with `ErrDeployedSpecChanged` (the live version is immutable). |
| R21 | WHEN a run starts THE SYSTEM SHALL create a run id `run-<UTC yyyymmddThhmmss>-<6 hex>` (06-contracts §8), append an index entry `running`, and run `node src/main.ts --run-once --run-id <id>` through S34's `NodeRunner` in the project folder, with the base environment plus `FORGE_DIR=<absolute>` and the run timeout (`FORGE_DEPLOY_RUN_TIMEOUT`, default 30 m). |
| R22 | WHEN the node process ends THE SYSTEM SHALL append its stdout and stderr, redacted with S13's `RedactText`, to `runs/<id>/output.log` after a header line `=== <trigger> attempt at <RFC 3339 UTC> (exit <code>) ===`, read the last non-blank stdout line as S34's `RunSummary`, and append a final index entry. The status SHALL come from the summary when it parses and its `run_id` matches; otherwise exit 0 → `succeeded`, 3 → `waiting_approval`, any other exit → `failed` with error code `runtime_exit_<code>` (`timeout` when the timeout killed it). |
| R23 | IF the node program cannot be started at run time THEN THE SYSTEM SHALL append a final index entry `failed` with error code `node_unavailable`, release the lock and exit 9 with `ErrDeployDependencyUnavailable`. |
| R24 | WHILE the deployment status is `canary` WHEN a canary run ends `succeeded` THE SYSTEM SHALL add 1 to `good_canary_runs`; WHEN it ends `failed` it SHALL set `good_canary_runs` to 0 and log a warning. A run is a canary run when its first index entry has `canary: true`. |
| R25 | WHEN `good_canary_runs` reaches `canary_runs_required` THE SYSTEM SHALL record gate `canary_slo` approved by `verifier` with note `<n> of <n> canary runs succeeded`, complete phase `deploy`, set status `live` and `live_at`, and append audit `canary_passed`. IF recording the gate or completing the phase fails THEN it SHALL log the error, keep status `canary`, and still report the run. |
| R26 | WHEN a run ends `waiting_approval` and the deployment is `live` with autonomy `L2` or `L3` THE SYSTEM SHALL decide every pending entry of that run `approved` with `decided_by: "autonomy"` and reason `auto-approved after the canary (<level>)`, and run the same run id again, at most 10 rounds. WHILE the autonomy is `L0` or `L1`, or the deployment is `canary`, it SHALL never decide an approval itself. |
| R27 | WHEN the user runs `forge approvals` THE SYSTEM SHALL list every `pending` entry of every `approvals/*.json` file, oldest `requested_at` first, with run id, node id, channel, summary, redacted payload, timeout and `expired` (true when `timeout_at` is not after now); with none it SHALL print `No pending approvals.` and exit 0. |
| R28 | WHEN the user runs `forge approve <run-id> [--node <id>]` or `forge reject <run-id> --reason <text> [--node <id>]` THE SYSTEM SHALL, holding the run lock, first apply R20 (deployment present, spec hash unchanged), then re-read the approval file, change only a `pending` entry to `approved` or `rejected` with `decided_at` = now, `decided_by: "cli"` and the reason, write the file atomically, then run the same run id again (R20–R26 and R39 with trigger `resume`) and print the outcome. |
| R29 | IF the run id does not match `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$` THEN every command that takes one SHALL exit 2 with `ErrInvalidInput` field `run_id`. IF `reject` has a blank `--reason`, or a reason longer than 500 characters or with a line break, THEN it SHALL exit 2 with field `reason`. |
| R30 | IF the approval file or the node's entry is missing THEN approve/reject SHALL exit 3 with `ErrApprovalNotFound`. IF the entry is not `pending` THEN they SHALL exit 4 with `ErrApprovalAlreadyDecided` naming its status. IF the run has more than one pending entry and `--node` is not given THEN they SHALL exit 2 with field `node`. IF `approve` finds a pending entry whose `timeout_at` is not after now THEN it SHALL exit 4 with `ErrApprovalExpired` (a reject is still allowed). In each case the file SHALL be unchanged and no run SHALL start. |
| R31 | IF the run lock is held when approve/reject is called THEN THE SYSTEM SHALL exit 4 with `ErrRunInProgress` and change nothing. |
| R32 | WHEN the user runs `forge runs [--limit n]` THE SYSTEM SHALL print the latest index entry of each run id, newest `started_at` first, at most n (default 20, 1–1000, else exit 2 field `limit`); with no index it SHALL print `No runs yet.` and exit 0. |
| R33 | WHEN the user runs `forge logs <run-id>` THE SYSTEM SHALL print the run's index entries, its `run.json` (when present), one line per trace span (node, status, latency, cost, error code) and the redacted `output.log`. IF neither an index entry nor `run.json` exists for the id THEN it SHALL exit 3 with `ErrRunNotFound`. |
| R34 | IF a deploy file (`deployment.json`, `runs.jsonl`, an approval file, a trace line, `fake_scheduler.json`) is not valid JSON, misses `schema_version`, or a line cannot be read THEN THE SYSTEM SHALL exit 1 with `ErrDeployFileCorrupt` naming the file and the line number. IF its `schema_version` is greater than this Forge supports THEN it SHALL exit 1 with `ErrUnsupportedDeployFileVersion`. Missing `runs.jsonl` or `approvals/` SHALL read as empty. |
| R35 | IF a read or write of a deploy file fails THEN THE SYSTEM SHALL log the error and exit 1 with `ErrLoadingDeployment` or `ErrSavingDeployment`, keeping the cause. |
| R36 | WHEN `--json` is given to `deploy`, `runs`, `logs` or `approvals` THE SYSTEM SHALL print the matching DTO of §4.7 as one JSON object (indented, 2 spaces) and nothing else on stdout. |
| R37 | WHEN `LoadDeployConfig` runs THE SYSTEM SHALL read `FORGE_DEPLOYER` (`auto`, `crontab`, `launchd`, `fake`; `auto` → `launchd` on darwin, else `crontab`), `FORGE_CRONTAB_COMMAND` (`crontab`), `FORGE_LAUNCHCTL_COMMAND` (`launchctl`), `FORGE_LAUNCH_AGENTS_DIR` (`$HOME/Library/LaunchAgents`) and `FORGE_DEPLOY_RUN_TIMEOUT` (`30m`, 1 m–24 h). IF a value is not allowed THEN it SHALL return `ErrInvalidInput` naming the variable. |
| R38 | WHEN the fake deployer installs or uninstalls THE SYSTEM SHALL keep the entries in `deploy/fake_scheduler.json` in the Forge store (atomic write, entries keyed by id) and run no program. |
| R39 | WHEN Forge is about to start node for a run (any trigger) THE SYSTEM SHALL check that every name in the deployment's `required_secrets` is set and not blank in the run environment. IF any is missing THEN it SHALL not start node, append a final index entry `failed` with error code `secret_missing` and reason = the missing names, release the lock and exit 9 with `ErrRunSecretMissing` naming them. Names only: no value is read into a message, log or file. |
| R40 | WHEN `forge deploy` succeeds THE SYSTEM SHALL save `required_secrets` = the spec's `secrets` names plus `ANTHROPIC_API_KEY` when the spec has an `llm` or `agent` node, sorted and unique, and print them on a line `Needs in the scheduler environment: <names>` (omitted when empty). It SHALL not check or store any value. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The scheduler never runs node directly. It runs `forge runs start --scheduled`, so Forge can enforce one live run, check the spec hash, count canary runs and auto-approve after the canary. This adds the sub-command `forge runs start [--scheduled]` under S51's `forge runs` (a refinement of 06-contracts §1). | S27 §8 (specs/S27-ts-runtime-effects.md:514, "only one live run at a time (S51)"); SPEC-NOTES S51; 06-contracts §1 |
| D02 | Canary approval happens only at `human` nodes of the spec. S23's L0-04 already demands a human node before every external write for L1 and L2, and S34's runtime asks at every human node. Forge's part is to decide pending entries automatically after the canary, for L2 and L3 only. | S23 R06 (specs/S23-lint-policy-rules.md:23); S34 human rule (specs/S34-ts-compiler-scaffold.md:318); PRD §14 lines 807–811 |
| D03 | Deploy needs `verify` and `simulate` passed and both gates approved (latest decision), and reuses S03's `ErrGateNotApproved` (exit 5) instead of a new error. | SPEC-NOTES S51; S03 R15, `ErrGateNotApproved` (specs/S03-phase-state-machine.md:291) |
| D04 | L3 refusal repeats S04's R13 rule at deploy (defence in depth) with exit 8, the code S24 uses for autonomy policy refusals. | S04 R13, D10 (specs/S04-intent-contract.md:30,57); 06-contracts §3 (code 8); S24 `ErrRegulatedAutonomyTooHigh` (S04 D12) |
| D05 | Canary length `canary_runs_required` = the intent's `canary_runs` when ≥ 1, else 1. The gate `canary_slo` passes after that many consecutive succeeded runs; a failed canary run resets the count. | PRD §8 line 448 ("runs 1–10: user approves (canary)"), §8.2 line 539 ("survives its canary runs"); S04 D09; Q01, Q02 |
| D06 | Crontab changes use a managed block between `# BEGIN <id> (managed by forge, do not edit)` and `# END <id>`, replaced (never appended twice), with a backup of the previous crontab; a broken block is refused. | research.md #3 (whenever's identifier blocks); research.md #2 (duplicate entries) |
| D07 | The entry carries absolute paths and a minimal `PATH`, because cron runs with `PATH=/usr/bin:/bin` and no profile. Output goes to `deploy/scheduler.log`, not cron mail. | research.md #1, #2 |
| D08 | Forge never relies on `CRON_TZ`. When the workflow zone differs from the machine zone at any time in the next year, Forge installs a once-a-minute tick and filters fire times itself with S10 (DST-correct). | research.md #2; S10 D11, DST rules (REFINEMENTS S10) |
| D09 | launchd uses `launchctl bootstrap gui/<uid>` and `bootout`, not the deprecated `load`/`unload`; the plist is 0644 and owned by the user. | research.md #4 |
| D10 | `FORGE_DEPLOYER=auto` picks `launchd` on darwin and `crontab` elsewhere. | 06-contracts §4 (`FORGE_DEPLOYER`); PRD §8 line 464 ("local cron or launchd"); research.md #2; Q04 |
| D11 | Forge keeps its own run index `deploy/runs.jsonl` (one line per status change; latest line per run id wins), because `ListFiles` cannot list `runs/<id>/` folders. | 06-contracts §5 S02 (`ListFiles` files only); 05-architecture.md §7 (JSONL appended) |
| D12 | Go decides only `pending` entries, re-reading the file first, under the run lock; `approve` refuses an expired entry, `reject` allows it (fail closed). | S27 D18 (specs/S27-ts-runtime-effects.md:81); S27 Q07 (timeout = not approved) |
| D13 | `decided_by` is `"cli"` for `forge approve`/`reject` and `"autonomy"` for automatic decisions. | S27 §4.6 (`decided_by`: "cli", "timeout", or a name given by S51) |
| D14 | Node output and trace outputs are redacted with S13 before they are saved or printed. | S27 §8 ("Go's S13 redactor runs when Forge reads traces (S51, S55)"); 05-architecture.md §8.3 |
| D15 | The run lock is an exclusive-create file (`O_CREATE|O_EXCL`) in an adapter; the stale rule (run timeout + 5 min) is a service decision. | 05-architecture.md §2 (adapters hold no business rules); 06-context.md Storage (no exclusive create in FileStore) |
| D16 | A scheduled tick that is not due exits before taking the lock and writes nothing, so a minute tick does not flood logs or the index. Due fire times are looked for 5 minutes back (late ticks after sleep). | research.md #2 (silent failures, duplicates); Q07 |
| D17 | Service inputs are plain values and models (`target string`, `models.ApprovalDecision`); shape checks are service guards, because S51 owns no `requests` file. | 08-workflow.md:74 (Owns); S14 precedent (REFINEMENTS S14) |
| D19 | Production runs read the project folder and `deploy/deployment.json` only, never `versions/live.json`: the spec-hash check (R20) is what pins a run to the deployed version, and S63's install stage keeps the project folder equal to the deployed version. | S63 §8 (specs/S63-update-flow.md:580-581); S56 is wave 7, so S51 (wave 6) cannot read its files |
| D20 | A stale run lock is taken over only through `ReplaceStale`, a compare-and-swap under a second exclusive-create file `deploy/run.lock.takeover`, so two late ticks cannot both remove a stale lock and run at once. A takeover file left by a crash is never removed by Forge (fail closed); the skip reason and a warning naming the file tell the user. | 05-architecture.md §8 (fail closed); review of S51 (stale-lock race) |
| D21 | The crontab backup holds the user's whole crontab, which may hold their own secrets, so the crontab deployer writes it itself with mode 0600 instead of through the Forge store (FileStore has no mode). | review of S51 (Q06); 05-architecture.md §8.3 |
| D18 | `Deployer` methods take a `context.Context` (`Install(ctx, entry)`, `Uninstall(ctx, id)`), since they run programs; this refines 06-contracts §5. | 06-contracts §5 table (`Install(entry)` / `Uninstall(id)`); S18 `ProcessRunner.Run(ctx, …)` |

## 4. Contracts

### 4.1 Models (`internal/models/deployment.go`, `run_record.go`, `approval.go`)
```go
// deployment.go
const CurrentDeploymentSchemaVersion = 1
const (
    DeployTargetLocalCron = "local-cron"
    DeploymentStatusCanary     = "canary"
    DeploymentStatusLive       = "live"
    DeploymentStatusUndeployed = "undeployed"
    ScheduleModeCalendar   = "calendar"
    ScheduleModeMinuteTick = "minute_tick"
)
// Deployment is the saved deploy/deployment.json.
type Deployment struct {
    SchemaVersion      int        `json:"schema_version"`
    Target             string     `json:"target"`              // local-cron
    Scheduler          string     `json:"scheduler"`           // crontab | launchd | fake
    EntryID            string     `json:"entry_id"`            // forge-<12 hex>
    Status             string     `json:"status"`
    SpecHash           string     `json:"spec_hash"`           // 64 lowercase hex (S05 SpecHash)
    IntentHash         string     `json:"intent_hash"`         // S04 IntentHash
    Autonomy           string     `json:"autonomy"`            // L0..L3
    CanaryRunsRequired int        `json:"canary_runs_required"`
    GoodCanaryRuns     int        `json:"good_canary_runs"`
    Schedule           string     `json:"schedule"`            // the parsed text, e.g. "0 9,13,18 * * 1-5"
    TimeZone           string     `json:"time_zone"`
    ScheduleMode       string     `json:"schedule_mode"`       // calendar | minute_tick
    InstalledSchedule  string     `json:"installed_schedule"`  // crontab fields actually installed
    Command            []string   `json:"command"`
    DeployedAt         time.Time  `json:"deployed_at"`
    LiveAt             *time.Time `json:"live_at,omitempty"`
    UndeployedAt       *time.Time `json:"undeployed_at,omitempty"`
    LastFireAt         *time.Time `json:"last_fire_at,omitempty"`
    RequiredSecrets    []string   `json:"required_secrets"`    // env names only (R40), never values
}

// run_record.go
const CurrentRunIndexSchemaVersion = 1
const (
    RunStatusRunning         = "running"
    RunStatusSucceeded       = "succeeded"
    RunStatusFailed          = "failed"
    RunStatusWaitingApproval = "waiting_approval"
    RunStatusSkipped         = "skipped"
    RunStatusRefused         = "refused"
    RunTriggerSchedule = "schedule"
    RunTriggerManual   = "manual"
    RunTriggerResume   = "resume"
)
// RunIndexEntry is one line of deploy/runs.jsonl.
type RunIndexEntry struct {
    SchemaVersion int        `json:"schema_version"`
    RunID         string     `json:"run_id"`
    Status        string     `json:"status"`
    Trigger       string     `json:"trigger"`
    Canary        bool       `json:"canary"`
    ExitCode      *int       `json:"exit_code,omitempty"`
    FailedNode    string     `json:"failed_node,omitempty"`
    ErrorCode     string     `json:"error_code,omitempty"`
    Reason        string     `json:"reason,omitempty"`
    AutoApproved  int        `json:"auto_approved,omitempty"`
    StartedAt     time.Time  `json:"started_at"`
    FinishedAt    *time.Time `json:"finished_at,omitempty"`
    RecordedAt    time.Time  `json:"recorded_at"`
}
// RuntimeRunRecord mirrors S27's runs/<id>/run.json (read only).
type RuntimeRunRecord struct {
    SchemaVersion int    `json:"schema_version"`
    RunID         string `json:"run_id"`
    Version       string `json:"version"`
    SpecHash      string `json:"spec_hash"`
    Mode          string `json:"mode"`
    Status        string `json:"status"`
    StartedAt     string `json:"started_at"`
    FinishedAt    string `json:"finished_at,omitempty"`
}
// TraceSpan mirrors one S27 trace.jsonl line (read only).
type TraceSpan struct {
    SchemaVersion int             `json:"schema_version"`
    RunID         string          `json:"run_id"`
    NodeID        string          `json:"node_id"`
    StartedAt     string          `json:"started_at"`
    LatencyMS     int64           `json:"latency_ms"`
    Output        json.RawMessage `json:"output"`
    CostUSD       float64         `json:"cost_usd"`
    Version       string          `json:"version"`
    Status        string          `json:"status"`
    ErrorCode     string          `json:"error_code,omitempty"`
}
// RunOutcome is what one start or resume did.
type RunOutcome struct {
    RunID, Status, Trigger, FailedNode, ErrorCode, Reason string
    Canary            bool
    AutoApproved      int
    DeploymentStatus  string // after the run: canary | live
    GoodCanaryRuns, CanaryRunsRequired int
}
// RunLog is everything `forge logs` shows.
type RunLog struct { RunID string; Entries []RunIndexEntry; Record *RuntimeRunRecord; Spans []TraceSpan; Output string }

// approval.go
const CurrentApprovalFileSchemaVersion = 1
const (
    ApprovalStatusPending  = "pending"
    ApprovalStatusApproved = "approved"
    ApprovalStatusRejected = "rejected"
    ApprovalStatusTimedOut = "timed_out"
    ApprovalDeciderCLI      = "cli"
    ApprovalDeciderAutonomy = "autonomy"
)
type ApprovalFile struct {
    SchemaVersion int             `json:"schema_version"`
    RunID         string          `json:"run_id"`
    Entries       []ApprovalEntry `json:"entries"` // sorted by node_id
}
type ApprovalEntry struct {
    NodeID      string          `json:"node_id"`
    Status      string          `json:"status"`
    Channel     string          `json:"channel"`
    Summary     string          `json:"summary"`
    Payload     json.RawMessage `json:"payload"`
    RequestedAt string          `json:"requested_at"` // RFC 3339 with milliseconds, as S27 writes it
    TimeoutAt   string          `json:"timeout_at"`
    DecidedAt   string          `json:"decided_at,omitempty"`
    DecidedBy   string          `json:"decided_by,omitempty"`
    Reason      string          `json:"reason,omitempty"`
}
// ApprovalDecision is the input of approve / reject.
type ApprovalDecision struct { RunID, NodeID, Decision /*approved|rejected*/, DecidedBy, Reason string }
// PendingApproval is one row of `forge approvals`.
type PendingApproval struct { RunID string; Entry ApprovalEntry; Expired bool }
```
Times Forge writes into approval files use `2006-01-02T15:04:05.000Z07:00` in UTC (S27's ISO form). Unknown JSON fields are
dropped when Forge rewrites an approval file: the repository decodes into `ApprovalFile` and re-encodes only known fields, so
S51 supports exactly the S27 v1 fields (Q08).

### 4.2 Files (refines 06-contracts §2)
| path (Forge store) | format | writer | readers |
|---|---|---|---|
| `deploy/deployment.json` | `Deployment` | S51 | S55, S63 |
| `deploy/runs.jsonl` | `RunIndexEntry` lines (new) | S51 | S51, S55 |
| `deploy/run.lock` | `{"run_id": "...", "started_at": "..."}` (new) | S51 (adapter) | S51 |
| `deploy/run.lock.takeover` | empty; exists only while a stale lock is replaced (new) | S51 (adapter) | S51 |
| `deploy/crontab.backup` | the crontab text before the last change, mode 0600 (new) | S51 (crontab deployer) | user |
| `deploy/scheduler.log` | text appended by the scheduler entry (new) | cron / launchd | user |
| `deploy/fake_scheduler.json` | `{"schema_version":1,"entries":{"<id>": SchedulerEntry}}` (new) | fake deployer | tests |
| `runs/<run-id>/output.log` | redacted node stdout/stderr per attempt (new) | S51 | S51, S55 |
| `approvals/<run-id>.json` | S27 §4.6 | S27 runtime, S51 (pending → decided) | S51 |

`deploy/deployment.json` example:
```json
{
  "schema_version": 1,
  "target": "local-cron",
  "scheduler": "crontab",
  "entry_id": "forge-1a2b3c4d5e6f",
  "status": "canary",
  "spec_hash": "9f2c0e…(64 hex)",
  "intent_hash": "4be1…(64 hex)",
  "autonomy": "L2",
  "canary_runs_required": 3,
  "good_canary_runs": 1,
  "schedule": "0 9,13,18 * * 1-5",
  "time_zone": "Europe/Berlin",
  "schedule_mode": "calendar",
  "installed_schedule": "0 9,13,18 * * 1-5",
  "command": ["/usr/local/bin/forge", "runs", "start", "--scheduled"],
  "deployed_at": "2026-11-28T09:00:00Z",
  "last_fire_at": "2026-11-30T12:00:00Z",
  "required_secrets": ["ANTHROPIC_API_KEY", "X_API_TOKEN"]
}
```
`deploy/runs.jsonl` example (two lines for one run):
```json
{"schema_version":1,"run_id":"run-20261130T120002-0a1b2c","status":"running","trigger":"schedule","canary":true,"started_at":"2026-11-30T12:00:02Z","recorded_at":"2026-11-30T12:00:02Z"}
{"schema_version":1,"run_id":"run-20261130T120002-0a1b2c","status":"waiting_approval","trigger":"schedule","canary":true,"exit_code":3,"started_at":"2026-11-30T12:00:02Z","finished_at":"2026-11-30T12:00:09Z","recorded_at":"2026-11-30T12:00:09Z"}
```
Crontab block (`calendar` mode; one line inside the markers):
```
# BEGIN forge-1a2b3c4d5e6f (managed by forge, do not edit)
0 9,13,18 * * 1-5 cd '/Users/ana/x-poster' && FORGE_DIR='/Users/ana/x-poster/.forge' FORGE_PROJECT_DIR='/Users/ana/x-poster' FORGE_NODE_COMMAND='/opt/homebrew/bin/node' PATH='/opt/homebrew/bin:/usr/bin:/bin' '/usr/local/bin/forge' 'runs' 'start' '--scheduled' >> '/Users/ana/x-poster/.forge/deploy/scheduler.log' 2>&1
# END forge-1a2b3c4d5e6f
```
launchd plist (`~/Library/LaunchAgents/forge-1a2b3c4d5e6f.plist`, keys in this order; `minute_tick` mode replaces
`StartCalendarInterval` with `<key>StartInterval</key><integer>60</integer>`):
```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>forge-1a2b3c4d5e6f</string>
  <key>ProgramArguments</key><array><string>/usr/local/bin/forge</string><string>runs</string><string>start</string><string>--scheduled</string></array>
  <key>WorkingDirectory</key><string>/Users/ana/x-poster</string>
  <key>EnvironmentVariables</key><dict><key>FORGE_DIR</key><string>/Users/ana/x-poster/.forge</string><key>FORGE_NODE_COMMAND</key><string>/opt/homebrew/bin/node</string><key>FORGE_PROJECT_DIR</key><string>/Users/ana/x-poster</string><key>PATH</key><string>/opt/homebrew/bin:/usr/bin:/bin</string></dict>
  <key>StandardOutPath</key><string>/Users/ana/x-poster/.forge/deploy/scheduler.log</string>
  <key>StandardErrorPath</key><string>/Users/ana/x-poster/.forge/deploy/scheduler.log</string>
  <key>StartCalendarInterval</key><array>
    <dict><key>Hour</key><integer>9</integer><key>Minute</key><integer>0</integer><key>Weekday</key><integer>1</integer></dict>
    <!-- one dict per hour × weekday: 3 hours × 5 weekdays = 15 dicts -->
  </array>
</dict>
</plist>
```
Every string is escaped with `xml.EscapeText`. Environment keys are sorted. Dict keys inside an interval are written in the
order `Month, Day, Weekday, Hour, Minute`, and intervals are sorted by that tuple.

### 4.3 Adapters (`internal/adapters/deployer.go`, `crontab_deployer.go`, `launchd_deployer.go`, `fake_deployer.go`, `deployer_run_lock.go`)
```go
// SchedulerEntry is one thing the OS scheduler runs.
type SchedulerEntry struct {
    ID                string             `json:"id"`
    Schedule          string             `json:"schedule"`           // 5 crontab fields; "* * * * *" for minute_tick
    ScheduleMode      string             `json:"schedule_mode"`
    CalendarIntervals []CalendarInterval `json:"calendar_intervals"` // launchd, calendar mode only
    Command           []string           `json:"command"`
    Environment       []string           `json:"environment"`        // KEY=VALUE, sorted
    WorkingDirectory  string             `json:"working_directory"`
    LogPath           string             `json:"log_path"`
}
// CalendarInterval is one launchd StartCalendarInterval dict; nil = any.
type CalendarInterval struct { Month, Day, Weekday, Hour, Minute *int }

// Deployer installs and removes scheduler entries. It holds no business rules.
type Deployer interface {
    Name() string                                            // crontab | launchd | fake
    Install(ctx context.Context, entry SchedulerEntry) error  // idempotent: replaces an entry with the same ID
    Uninstall(ctx context.Context, entryID string) error      // missing entry → nil
}
var ErrManagedBlockBroken = errors.New("the crontab has a broken forge block")
// SchedulerProgramError is a scheduler program that ran and failed.
type SchedulerProgramError struct { Program string; Arguments []string; ExitCode int; Stderr string /*≤ 200 chars*/ }
func (e *SchedulerProgramError) Error() string

func CheckSchedulerEntry(entry SchedulerEntry) error                 // newline / CR / NUL in any path, argument or env value
func RenderCrontabBlock(entry SchedulerEntry) (string, error)        // markers + one line, §4.2
func ReplaceManagedBlock(crontab, entryID, block string) (string, error)
func RemoveManagedBlock(crontab, entryID string) (string, bool, error) // bool = a block was found
func RenderLaunchdPlist(entry SchedulerEntry) ([]byte, error)

func NewCrontabDeployer(crontabCommand string, processRunner ProcessRunner, backupPath string) Deployer // backupPath absolute; written 0600 via temp file + rename
func NewLaunchdDeployer(launchctlCommand string, processRunner ProcessRunner, launchAgentsDirectory string, userID int) Deployer
func NewFakeDeployer(fileStore storage.FileStore) Deployer
const FakeSchedulerFile = "deploy/fake_scheduler.json"
const CrontabBackupFile = "deploy/crontab.backup"

// RunLock is the one-live-run lock file.
type RunLock interface {
    TryAcquire(content []byte) (bool, error) // false = already held
    ReadHolder() ([]byte, error)             // fs.ErrNotExist when free
    Release() error                          // missing → nil
    // ReplaceStale takes <lockPath>.takeover (exclusive create; held → false), re-reads the lock, and only when it is
    // byte-equal to expectedHolder removes it and exclusive-creates it with content. The takeover file is removed on every
    // path. It holds no staleness rule: the service decides what is stale.
    ReplaceStale(expectedHolder, content []byte) (bool, error)
}
func NewFileRunLock(lockPath string) RunLock // os.OpenFile(O_CREATE|O_EXCL|O_WRONLY, 0644); creates the folder
```
Program calls: `crontab -l`, `crontab -` (stdin = new text), `launchctl bootout gui/<uid>/<id>`,
`launchctl bootstrap gui/<uid> <plist>`. Each call uses a 30 s timeout (`schedulerCommandTimeout`). A start failure is
returned unchanged (S18: `errors.Is(err, exec.ErrNotFound)` for a missing program).

### 4.4 Services
```go
// internal/services/deploy_service.go
type DeployService interface {
    Deploy(ctx context.Context, target string) (*models.Deployment, error)
    Undeploy(ctx context.Context) (*models.Deployment, error)
    StartRun(ctx context.Context, scheduled bool) (models.RunOutcome, error)
    DecideRun(ctx context.Context, decision models.ApprovalDecision) (models.RunOutcome, error) // approve/reject + resume
}
type DeployDependencies struct {
    PhaseService          PhaseService
    IntentService         IntentService
    SpecService           SpecService
    ApprovalService       ApprovalService
    DeploymentRepository  repositories.DeploymentRepository
    RunRepository         repositories.RunRepository
    Deployer              adapters.Deployer
    NodeRunner            adapters.NodeRunner
    ProcessRunner         adapters.ProcessRunner
    RunLock               adapters.RunLock
    ProjectFileStore      storage.FileStore // to check src/main.ts
    SecretScanner         SecretScanner     // S13
    Logger                *slog.Logger
    CurrentTime           func() time.Time
    RandomSource          io.Reader         // crypto/rand.Reader in production; run ids use NewLiveRunID
}
type DeploySettings struct {
    ForgeDirectory, ProjectDirectory string // absolute
    ForgeExecutable                  string // absolute
    NodeCommand                      string // S34 NodeConfig value, resolved with LookPath at deploy
    RunTimeout                       time.Duration
    MachineZone                      *time.Location // time.Local in production
    BaseEnvironment                  []string       // os.Environ() from config
}
func NewDeployService(dependencies DeployDependencies, settings DeploySettings) DeployService
func NewLiveRunID(now time.Time, randomSource io.Reader) (string, error) // run-<UTC yyyymmddThhmmss>-<6 hex>
const LiveRunIDPattern = `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`
func DeployEntryID(absoluteForgeDirectory string) string                 // forge-<12 hex>
func PlanSchedule(schedule cron.Schedule, workflowZone, machineZone *time.Location, now time.Time) (mode string, crontabFields string, intervals []adapters.CalendarInterval)
func CanaryRunsRequired(intent *models.IntentContract) int

// internal/services/approval_service.go
type ApprovalService interface {
    ListPendingApprovals() ([]models.PendingApproval, error)
    DecideApproval(decision models.ApprovalDecision) (models.ApprovalEntry, error) // guards R29–R30; caller holds the run lock
    PendingNodeIDs(runID string) ([]string, error)
}
func NewApprovalService(approvalRepository repositories.ApprovalRepository, secretScanner SecretScanner, logger *slog.Logger, currentTime func() time.Time) ApprovalService

// internal/services/run_query_service.go
type RunQueryService interface {
    ListRuns(limit int) ([]models.RunIndexEntry, error)
    GetRunLog(runID string) (*models.RunLog, error)
}
func NewRunQueryService(runRepository repositories.RunRepository, secretScanner SecretScanner, logger *slog.Logger) RunQueryService
const DefaultRunListLimit = 20
const MaxRunListLimit = 1000
```
Named constants in `deploy_service.go`: `fireCatchUpWindow = 5 * time.Minute`, `staleLockGrace = 5 * time.Minute`,
`maxAutoApprovalRounds = 10`, `maxCalendarIntervals = 256`, `zoneCheckDays = 366`, `zoneCheckStep = 15 * time.Minute`,
`maxRejectReasonLength = 500`, `outputHeaderFormat`. `StartRun` order: load deployment → (scheduled) due check without
lock → take lock (stale → `ReplaceStale`) → re-check due, save `last_fire_at` → spec hash check → required secrets check (R39) → run → canary bookkeeping → auto-approval rounds →
release lock (deferred).

### 4.5 Repositories
```go
// internal/repositories/deployment_repository.go — file deploy/deployment.json
type DeploymentRepository interface {
    SaveDeployment(deployment *models.Deployment) error
    FindDeployment() (*models.Deployment, error) // fs.ErrNotExist when missing
    StorageLocation() string
}
func NewDeploymentRepository(fileStore storage.FileStore) DeploymentRepository
// internal/repositories/run_repository.go — deploy/runs.jsonl, runs/<id>/{run.json,trace.jsonl,output.log}
type RunRepository interface {
    AppendRunIndexEntry(entry models.RunIndexEntry) error
    ListRunIndexEntries() ([]models.RunIndexEntry, error)        // file order; missing → empty
    FindRuntimeRunRecord(runID string) (*models.RuntimeRunRecord, error) // fs.ErrNotExist when missing
    FindTraceSpans(runID string) ([]models.TraceSpan, error)     // missing → empty
    AppendRunOutput(runID string, text string) error
    FindRunOutput(runID string) (string, error)                  // missing → ""
}
func NewRunRepository(fileStore storage.FileStore) RunRepository
// internal/repositories/approval_repository.go — approvals/<run-id>.json
type ApprovalRepository interface {
    FindApprovalFile(runID string) (*models.ApprovalFile, error) // fs.ErrNotExist when missing
    SaveApprovalFile(file *models.ApprovalFile) error            // atomic WriteFile, entries sorted by node_id
    ListApprovalRunIDs() ([]string, error)                       // from ListFiles("approvals"), *.json only, sorted
}
func NewApprovalRepository(fileStore storage.FileStore) ApprovalRepository
```
Repositories return `*apperrors.ErrDeployFileCorrupt` / `ErrUnsupportedDeployFileVersion` for format problems and raw
errors otherwise; services wrap raw errors in `ErrLoadingDeployment` / `ErrSavingDeployment` and log.

### 4.6 Errors (`internal/apperrors/deploy_errors.go`)
| error | constructor | exit | code | message |
|---|---|---|---|---|
| `ErrDeploymentNotFound{Location string}` | `NewErrDeploymentNotFound(location)` | 3 | `deployment_not_found` | `nothing is deployed (no active deployment in <location>); run forge deploy` |
| `ErrAlreadyDeployed{EntryID, Status string}` | `NewErrAlreadyDeployed(entryID, status)` | 4 | `already_deployed` | `forge-1a2b… is already deployed (status canary); run forge undeploy first` |
| `ErrDeployTriggerUnsupported{TriggerType string}` | `NewErrDeployTriggerUnsupported(triggerType)` | 2 | `deploy_trigger_unsupported` | `local-cron can only run schedule or poll triggers, not "webhook"` |
| `ErrDeployAutonomyRefused{Autonomy, Reason string}` | `NewErrDeployAutonomyRefused(autonomy, reason)` | 8 | `deploy_autonomy_refused` | `autonomy L3 is not allowed: "wire money" is an irreversible financial action` |
| `ErrDeployDependencyUnavailable{Program, Reason string; Err error}` | `NewErrDeployDependencyUnavailable(program, reason, err)` | 9 | `deploy_dependency_unavailable` | `"crontab" is unavailable: not found on PATH` |
| `ErrSchedulerFailed{Scheduler, Operation, Detail string; Err error}` | `NewErrSchedulerFailed(scheduler, operation, detail, err)` | 9 (1 when `Err` is `ErrManagedBlockBroken`) | `scheduler_failed` | `crontab install failed: exit 1: "crontab: bad minute"` |
| `ErrDeploySchedulerMismatch{Recorded, Configured string}` | `NewErrDeploySchedulerMismatch(recorded, configured)` | 4 | `deploy_scheduler_mismatch` | `the deployment uses launchd but FORGE_DEPLOYER selects crontab` |
| `ErrCompiledWorkflowNotFound{Path string}` | `NewErrCompiledWorkflowNotFound(path)` | 3 | `compiled_workflow_not_found` | `src/main.ts not found in <project>; run forge build` |
| `ErrDeployedSpecChanged{DeployedHash, CurrentHash string}` | `NewErrDeployedSpecChanged(deployed, current)` | 4 | `deployed_spec_changed` | `spec.yaml changed since deploy (9f2c0e1a… → 77ab03c4…); the live version is immutable: use forge update or deploy again` |
| `ErrRunInProgress{RunID string}` | `NewErrRunInProgress(runID)` | 4 | `run_in_progress` | `run run-2026… is still running; try again when it ends` |
| `ErrRunSecretMissing{Names []string}` | `NewErrRunSecretMissing(names)` | 9 | `run_secret_missing` | `the run needs X_API_TOKEN, which is not set in the scheduler environment; Forge never stores secret values` |
| `ErrRunNotFound{RunID string}` | `NewErrRunNotFound(runID)` | 3 | `run_not_found` | `no run "run-2026…" was found` |
| `ErrApprovalNotFound{RunID, NodeID string}` | `NewErrApprovalNotFound(runID, nodeID)` | 3 | `approval_not_found` | `run run-2026… has no approval for node "approve"` (`… has no approvals` when NodeID is blank) |
| `ErrApprovalAlreadyDecided{RunID, NodeID, Status string}` | `NewErrApprovalAlreadyDecided(runID, nodeID, status)` | 4 | `approval_already_decided` | `the approval for node "approve" of run-2026… is already rejected` |
| `ErrApprovalExpired{RunID, NodeID, TimeoutAt string}` | `NewErrApprovalExpired(runID, nodeID, timeoutAt)` | 4 | `approval_expired` | `the approval for node "approve" expired at 2026-12-02T18:00:03Z; it can only be rejected` |
| `ErrDeployFileCorrupt{File string; LineNumber int; Reason string}` | `NewErrDeployFileCorrupt(file, lineNumber, reason)` | 1 | `deploy_file_corrupt` | `deploy/runs.jsonl line 3 is corrupt: <reason>` (no line part when 0) |
| `ErrUnsupportedDeployFileVersion{File string; Found, Supported int}` | `NewErrUnsupportedDeployFileVersion(file, found, supported)` | 1 | `deploy_file_version_unsupported` | `approvals/run-….json has schema_version 2, but this forge reads up to 1` |
| `ErrSavingDeployment{Err error}` | `NewErrSavingDeployment(err)` | 1 | `deployment_save_failed` | `could not save deploy files: <cause>` |
| `ErrLoadingDeployment{Err error}` | `NewErrLoadingDeployment(err)` | 1 | `deployment_load_failed` | `could not read deploy files: <cause>` |
Wrapping errors implement `Unwrap`. Messages never hold node output, payloads or environment values.

### 4.7 DTOs and mappers (`internal/dtos/deploy_dto.go`, `internal/mappers/deploy_mapper.go`)
```go
type DeploymentDTO struct {
    EntryID, Scheduler, Status, Autonomy, Schedule, TimeZone, ScheduleMode, InstalledSchedule string
    GoodCanaryRuns, CanaryRunsRequired int
    RequiredSecrets []string // names only
    DeployedAt string; LiveAt string `json:"live_at,omitempty"`
}   // json tags snake_case
type RunOutcomeDTO struct { RunID, Status, Trigger, FailedNode, ErrorCode, Reason, DeploymentStatus string; Canary bool; AutoApproved, GoodCanaryRuns, CanaryRunsRequired int }
type RunListDTO struct { Runs []RunRowDTO `json:"runs"` }
type RunRowDTO struct { RunID, Status, Trigger, StartedAt, FinishedAt, ErrorCode string; Canary bool }
type RunLogDTO struct { RunID string; Entries []RunRowDTO; Version, SpecHash, Mode string; Spans []SpanDTO; Output string }
type SpanDTO struct { NodeID, Status, ErrorCode string; LatencyMS int64; CostUSD float64; Output json.RawMessage `json:"output,omitempty"` } // Output only in --json
type ApprovalListDTO struct { Approvals []ApprovalRowDTO `json:"approvals"` }
type ApprovalRowDTO struct { RunID, NodeID, Channel, Summary, RequestedAt, TimeoutAt string; Payload json.RawMessage; Expired bool }
func ToDeploymentDTO(deployment *models.Deployment) dtos.DeploymentDTO
func ToRunOutcomeDTO(outcome models.RunOutcome) dtos.RunOutcomeDTO
func ToRunListDTO(entries []models.RunIndexEntry) dtos.RunListDTO
func ToRunLogDTO(runLog *models.RunLog) dtos.RunLogDTO
func ToApprovalListDTO(pending []models.PendingApproval) dtos.ApprovalListDTO
```
Times in DTOs are RFC 3339 UTC strings; zero or nil → `""`.

### 4.8 Commands (`internal/cli/deploy_command.go`, `runs_command.go`, `logs_command.go`, `approvals_command.go`)
| command | args | flags | output (text) | exit codes |
|---|---|---|---|---|
| `forge deploy` | — | `--target` (default `local-cron`), `--json` | `Deployed forge-1a2b3c4d5e6f with crontab (canary: 0 of 3 good runs)` / `Schedule: 0 9,13,18 * * 1-5 (Europe/Berlin, calendar)` / `Needs in the scheduler environment: ANTHROPIC_API_KEY, X_API_TOKEN` | 0, 1, 2, 3, 4, 5, 8, 9 |
| `forge undeploy` | — | — | `Undeployed forge-1a2b3c4d5e6f (crontab)` | 0, 1, 3, 4, 9 |
| `forge runs` | — | `--limit` (20), `--json` | one row per run: `run-… succeeded schedule canary 2026-11-30T12:00:02Z` | 0, 1, 2 |
| `forge runs start` | — | `--scheduled` | `not a fire time` · `Run run-… waiting_approval (canary 1 of 3)` · `Run run-… skipped: run run-… is still running` | 0, 1, 3, 4, 9 |
| `forge logs` | `<run-id>` (exactly 1) | `--json` | index rows, `Version: … Spec: …`, span rows `draft ok 1840ms $0.0123`, then `--- output ---` and the log | 0, 1, 2, 3 |
| `forge approvals` | — | `--json` | `run-… approve cli "would post to x: …" (expires 2026-12-02T18:00:03Z)`; `[expired]` suffix | 0, 1 |
| `forge approve` | `<run-id>` (exactly 1) | `--node` | `Approved run-…/approve; run succeeded` | 0, 1, 2, 3, 4, 9 |
| `forge reject` | `<run-id>` (exactly 1) | `--reason` (required), `--node` | `Rejected run-…/approve; run failed (approval_rejected)` | 0, 1, 2, 3, 4, 9 |
Constructors (wired by S53): `newDeployCommand(deployService services.DeployService)`, `newUndeployCommand(deployService)`,
`newRunsCommand(runQueryService services.RunQueryService, deployService services.DeployService)` (adds `start`),
`newLogsCommand(runQueryService)`, `newApprovalsCommand(approvalService services.ApprovalService)`,
`newApproveCommand(deployService)`, `newRejectCommand(deployService)`. Each makes exactly one service call.

### 4.9 Config (`internal/config/deploy_config.go`)
```go
type DeployConfig struct {
    Deployer              string        // resolved: crontab | launchd | fake
    CrontabCommand        string
    LaunchctlCommand      string
    LaunchAgentsDirectory string
    RunTimeout            time.Duration
    ForgeExecutable       string        // os.Executable, symlinks resolved
    UserID                int           // os.Getuid
}
func LoadDeployConfig() (DeployConfig, error)
func ResolveDeployerName(choice string, operatingSystem string) string // "auto" → launchd on darwin, else crontab

// Resolved deployer names; wiring (S53) compares DeployConfig.Deployer with these, never with string literals.
const (
    DeployerCrontab = "crontab"
    DeployerLaunchd = "launchd"
    DeployerFake    = "fake"
)
```
New environment variables (refine 06-contracts §4): `FORGE_CRONTAB_COMMAND` (`crontab`), `FORGE_LAUNCHCTL_COMMAND`
(`launchctl`), `FORGE_LAUNCH_AGENTS_DIR` (`$HOME/Library/LaunchAgents`), `FORGE_DEPLOY_RUN_TIMEOUT` (`30m`). They use S02's
shared readers (`readChoiceEnvOrDefault`, `readDurationEnvOrDefault`).

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/deployment.go | new | model | §4.1 `Deployment` + consts | internal/models/project_state.go |
| 2 | internal/models/run_record.go | new | model | `RunIndexEntry`, `RuntimeRunRecord`, `TraceSpan`, `RunOutcome`, `RunLog` | internal/models/project_state.go |
| 3 | internal/models/approval.go | new | model | `ApprovalFile`, `ApprovalEntry`, `ApprovalDecision`, `PendingApproval` | internal/models/project_state.go |
| 4 | internal/apperrors/deploy_errors.go | new | errors | §4.6 | internal/apperrors/project_errors.go |
| 5 | internal/config/deploy_config.go (+ _test) | new | config | §4.9 | internal/config/config.go |
| 6 | internal/adapters/deployer.go (+ _test) | new | adapter | `SchedulerEntry`, `Deployer`, `CheckSchedulerEntry`, `SchedulerProgramError`, `ErrManagedBlockBroken` | S18 process runner file shape |
| 7 | internal/adapters/deployer_run_lock.go (+ _test) | new | adapter | `RunLock` (with `ReplaceStale`), `NewFileRunLock` | internal/storage/local_file_store.go |
| 8 | internal/adapters/crontab_deployer.go (+ _test) | new | adapter | render/replace/remove block, `crontab -l`/`-`, backup | — |
| 9 | internal/adapters/launchd_deployer.go (+ _test) | new | adapter | plist render, atomic write, bootout/bootstrap | — |
| 10 | internal/adapters/fake_deployer.go (+ _test) | new | adapter | entries in `deploy/fake_scheduler.json` | — |
| 11 | internal/adapters/deployer_fakes_test.go | new | test | scripted `ProcessRunner` fake (records requests, returns scripted results) | — |
| 12 | internal/repositories/deployment_repository.go (+ _test) | new | repository | §4.5 | internal/repositories/project_repository.go |
| 13 | internal/repositories/run_repository.go (+ _test) | new | repository | index JSONL, run.json, trace, output | internal/repositories/project_repository.go |
| 14 | internal/repositories/approval_repository.go (+ _test) | new | repository | approvals | internal/repositories/project_repository.go |
| 15 | internal/services/approval_service.go, approval_service_guards.go (+ _test) | new | service | list, decide (R27–R30) | internal/services/project_service.go + project_service_guards.go |
| 16 | internal/services/run_query_service.go (+ _test) | new | service | R32, R33 | internal/services/project_service.go |
| 17 | internal/services/deploy_service.go, deploy_service_guards.go | new | service | Deploy, Undeploy (R01–R16) | internal/services/project_service.go + project_service_guards.go |
| 18 | internal/services/deploy_service_schedule.go | new | service | `PlanSchedule`, zone agreement, calendar expansion, due fire times | — |
| 19 | internal/services/deploy_service_run.go | new | service | StartRun, DecideRun, lock, node run, canary, auto-approval (R17–R26, R28, R31) | internal/services/project_service.go |
| 20 | internal/services/deploy_service_fakes_test.go | new | test | fake `Deployer`, `NodeRunner`, `ProcessRunner`, `RunLock`, `SecretScanner` | — |
| 21 | internal/services/deploy_service_test.go, deploy_service_schedule_test.go, deploy_service_run_test.go | new | test | §7 | internal/services/project_service_test.go |
| 22 | internal/dtos/deploy_dto.go | new | dto | §4.7 | internal/dtos/project_status_dto.go |
| 23 | internal/mappers/deploy_mapper.go (+ _test) | new | mapper | §4.7 | internal/mappers/project_mapper.go |
| 24 | internal/cli/deploy_command.go, runs_command.go, logs_command.go, approvals_command.go | new | command | §4.8 | internal/cli/init_command.go, status_command.go |
| 25 | internal/cli/deploy_command_fakes_test.go | new | test | fake DeployService, RunQueryService, ApprovalService | — |
| 26 | internal/cli/deploy_command_test.go, runs_command_test.go, logs_command_test.go, approvals_command_test.go | new | test | §7 command rows via `runCommandForTest` | internal/cli/cli_test.go |
| 27 | docs/features/002-forge-v1/built/S51-deploy-local-cron.md | new | docs | what was built | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `crontab -l` exits 1 with `crontab: no crontab for ana` | treated as empty; new crontab = the block only; backup file is empty |
| E02 | crontab has other lines and comments, no trailing newline | they stay byte for byte; a `\n` is added before the block; result ends with `\n` |
| E03 | install twice | second crontab text equals the first; `crontab -` gets the same stdin |
| E04 | `# BEGIN forge-1a2b…` without `# END` | `ErrManagedBlockBroken`; no `crontab -` call; exit 1 `ErrSchedulerFailed` |
| E05 | path `/Users/ana/100% sure/` | rendered `'/Users/ana/100\% sure/'` |
| E06 | path holds `'` | `'it'\''s'` |
| E07 | project path holds a newline | exit 2 `ErrInvalidInput` field `path`; nothing installed, phase not started |
| E08 | `launchctl bootout` exits 113 (not loaded) | ignored; bootstrap runs |
| E09 | `launchctl bootstrap` exits 5 with `Bootstrap failed: 5: Input/output error` | exit 9 `ErrSchedulerFailed` with exit 5 and the stderr; phase `deploy` blocked; `deployment.json` not written |
| E10 | workflow zone `Europe/Berlin`, machine `America/New_York` | mode `minute_tick`, installed `* * * * *` |
| E11 | both zones `UTC` | mode `calendar`, installed = `Canonical` |
| E12 | `0 9 1 * MON` (both day fields restricted) on launchd | union: 1 dict with Day 1 + 1 dict with Weekday 1 = 2 intervals |
| E13 | `*/5 * * * 1-5` on launchd | 12 × 5 = 60 intervals, `calendar` |
| E14 | `* * * * *` on launchd | every list full → intervals would be one empty dict; mode `minute_tick` (StartInterval 60) |
| E15 | `*/2 9-17 * * *` on launchd | 30 × 9 = 270 > 256 → `minute_tick` |
| E16 | tick at 09:03:10, fire at 09:00, `last_fire_at` 08:00 | due (inside 5 minutes); runs once; `last_fire_at` = 09:00 |
| E17 | tick at 09:07, fire at 09:00 | not due (outside window): `not a fire time`, no file written |
| E18 | two ticks in the same minute | second sees `last_fire_at` = the fire time → `not a fire time` |
| E19 | DST repeat hour, `30 1 * * *` in America/New_York, ticks at both 01:30 | S10 gives one fire (earlier) → second tick not due |
| E20 | lock held by run started 10 min ago, timeout 30 m | scheduled: index entry `skipped`, exit 0; manual: exit 4 |
| E21 | lock held by run started 40 min ago | lock removed, warning logged, run proceeds |
| E22 | lock file is `garbage` | treated as stale; removed; run proceeds |
| E23 | node killed by timeout (`ExitCode` -1) | final entry `failed`, error code `timeout`; lock released |
| E24 | stdout has no JSON line, exit 1 | `failed`, error code `runtime_exit_1` |
| E25 | summary `run_id` differs from ours | summary ignored; status from exit code |
| E26 | node not on PATH at run time | final entry `failed` `node_unavailable`; exit 9 |
| E27 | `spec.yaml` changed after deploy | entry `refused`; exit 4; node not run |
| E28 | deployment `undeployed`, old tick still fires | exit 3 `ErrDeploymentNotFound`; nothing written |
| E29 | node output contains `sk-ant-…` key | `output.log` holds `[REDACTED]` (S13 marker) |
| E30 | approve a `timed_out` entry | exit 4 `ErrApprovalAlreadyDecided` (status timed_out) |
| E31 | approve a pending entry at exactly `timeout_at` | exit 4 `ErrApprovalExpired`; reject at the same time succeeds |
| E32 | run with pending `approve` and `approve_li`, no `--node` | exit 2 field `node`; file unchanged |
| E33 | `forge approve ../../etc` | exit 2 field `run_id`; no file read |
| E34 | reject reason `"bad tone\nretry"` | exit 2 field `reason` |
| E35 | approval file `schema_version: 2` | exit 1 `ErrUnsupportedDeployFileVersion` |
| E36 | canary run 2 of 3 fails | `good_canary_runs` 0; warning logged; status stays `canary` |
| E37 | third good canary run, but phase `deploy` went `stale` (verify re-run) | gate not recorded; error logged; status stays `canary`; outcome printed, exit 0 |
| E38 | L2 live run waits at two human nodes in turn | round 1 approves the first and resumes; round 2 approves the second; `auto_approved` 2 |
| E39 | L1 live run waits | stays `waiting_approval`; nothing decided |
| E40 | `forge undeploy` when the crontab block is already gone | `RemoveManagedBlock` finds none → no `crontab -` call; status `undeployed`; exit 0 |
| E41 | `runs.jsonl` line 2 is `{` | exit 1 `ErrDeployFileCorrupt` file `deploy/runs.jsonl` line 2 |
| E42 | `forge runs --limit 0` | exit 2 field `limit` |
| E43 | saving `deployment.json` fails after install | `Uninstall` called; exit 1 `ErrSavingDeployment` |
| E44 | autonomy L3, `irreversible_actions: [{action: wire money, financial: true}]` | exit 8; nothing installed |
| E45 | two ticks both find the same stale lock | the first `ReplaceStale` wins and runs; the second gets false (holder bytes changed, or takeover file present) → `skipped`; one node run |
| E46 | `deploy/run.lock.takeover` left by a crash | `ReplaceStale` false; `skipped` with reason; warning names the file; nothing removed |
| E47 | scheduled run, spec `secrets: [X_API_TOKEN]`, cron environment lacks it | node not started; final entry `failed` `secret_missing` reason `X_API_TOKEN`; exit 9; the canary count resets (R24) |
| E48 | crontab holds a user line `API_KEY=…` | backup file has mode 0600 and the same bytes |
| E49 | `forge approve` after `spec.yaml` changed | exit 4 `ErrDeployedSpecChanged`; the hash check runs before the decision, so the approval file is unchanged and no run starts |

## 7. Test plan (TDD order)
Go tests use `storage.NewMemoryFileStore()`, `testutil.FixedClock()`, `testutil.DiscardLogger()`, `testutil.FailingFileStore`,
real S03/S04/S05 services on memory stores with `testutil.JobSearchIntentYAML` / `testutil.NewMemoryStoreWithSpec`,
table-driven for 3+ cases, and hand-written fakes (files 11, 20, 25). No test runs a real `crontab`, `launchctl` or `node`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R37 | unit | TestLoadDeployConfigReadsDefaultsAndOverrides | internal/config/deploy_config_test.go | defaults; auto → launchd on darwin / crontab on linux; bad choice and `0s`, `25h` → `ErrInvalidInput` naming the variable |
| T02 | R34, R35 | unit | TestDeploymentRepositoryRoundTripsAndRejectsBadFiles | internal/repositories/deployment_repository_test.go | save/find; missing → fs.ErrNotExist; corrupt → `ErrDeployFileCorrupt`; version 2 → `ErrUnsupportedDeployFileVersion` |
| T03 | R22, R32, R34 | unit | TestRunRepositoryAppendsAndReadsIndexTraceAndOutput | internal/repositories/run_repository_test.go | index order; missing → empty; E41 line number; spans parsed; output appended |
| T04 | R27, R28, R34 | unit | TestApprovalRepositoryReadsS27FilesAndSavesSorted | internal/repositories/approval_repository_test.go | S27 §4.6 example parses; save sorts by node_id; list ignores non-.json; E35 |
| T05 | R12 | unit | TestCheckSchedulerEntryRejectsControlCharacters | internal/adapters/deployer_test.go | newline, CR, NUL in path/arg/env → error; clean entry → nil |
| T06 | R12, R08 | unit | TestRenderCrontabBlockQuotesPathsAndEscapesPercent | internal/adapters/crontab_deployer_test.go | §4.2 block byte for byte; E05, E06 |
| T07 | R10, R11 | unit | TestReplaceManagedBlockKeepsOtherLinesAndRefusesBrokenBlocks | internal/adapters/crontab_deployer_test.go | table: empty, append, replace, E02, E03, E04, two blocks, END only |
| T08 | R10 | unit | TestCrontabDeployerInstallBacksUpAndWritesThroughStdin | internal/adapters/crontab_deployer_test.go | fake runner: `-l` then `-` with stdin; backup saved in a `t.TempDir()` path with mode 0600 and the same bytes (E48); E01 |
| T09 | R14 | unit | TestCrontabDeployerReturnsProgramErrors | internal/adapters/crontab_deployer_test.go | start error unchanged (`exec.ErrNotFound`); exit 1 other stderr → `SchedulerProgramError` with stderr ≤ 200 chars |
| T10 | R16 | unit | TestCrontabDeployerUninstallRemovesOnlyOurBlock | internal/adapters/crontab_deployer_test.go | block removed; E40 no write |
| T11 | R13 | unit | TestRenderLaunchdPlistMatchesTheContract | internal/adapters/launchd_deployer_test.go | §4.2 plist for calendar and minute_tick; XML escaping of `&` and `<` |
| T12 | R13, R14 | unit | TestLaunchdDeployerBootsOutThenBootstraps | internal/adapters/launchd_deployer_test.go | file written 0644 in a `t.TempDir()` folder; call order; E08 ignored; E09 → `SchedulerProgramError`; uninstall deletes plist, missing → nil |
| T13 | R38 | unit | TestFakeDeployerKeepsEntriesInTheForgeStore | internal/adapters/fake_deployer_test.go | install twice → one entry; uninstall removes; missing → nil |
| T14 | R18, R19 | unit | TestFileRunLockIsExclusive | internal/adapters/deployer_run_lock_test.go | second TryAcquire false; ReadHolder content; Release then acquire true; Release missing → nil |
| T14b | R19 | unit | TestFileRunLockReplaceStaleIsCompareAndSwap | internal/adapters/deployer_run_lock_test.go | equal holder → true, new content, no takeover file left; changed holder → false, lock unchanged; takeover file present → false, both files unchanged (E45, E46) |
| T15 | R09, R13 | unit | TestPlanScheduleChoosesCalendarOrMinuteTick | internal/services/deploy_service_schedule_test.go | table: E10, E11, E12, E13, E14, E15 |
| T16 | R17 | unit | TestDueFireTimeUsesCatchUpWindowAndLastFire | internal/services/deploy_service_schedule_test.go | table: E16, E17, E18, E19 |
| T17 | R01, R08 | unit | TestDeployInstallsEntryAndSavesCanaryDeployment | internal/services/deploy_service_test.go | entry fields (id, command, env, log path); `deployment.json` §4.2 shape; phase deploy running; audit `deployed` |
| T18 | R02, R05 | unit | TestDeployRejectsBadTargetAndUnsupportedTriggers | internal/services/deploy_service_test.go | table: target `n8n` (field target), webhook, manual, bad cron, zone `Mars/Base` → S10 error |
| T19 | R03 | unit | TestDeployRequiresVerifyAndSimulationGates | internal/services/deploy_service_test.go | table: verify not passed, verify_thresholds rejected, simulation_accepted missing → `ErrGateNotApproved` naming the gate; nothing installed |
| T20 | R04 | unit | TestDeployRefusesL3ForFinancialOrUnansweredIrreversibleActions | internal/services/deploy_service_test.go | E44; no assumption → exit 8; L3 with `assumed: false` and no financial → allowed |
| T21 | R06 | unit | TestDeployChecksNodeAndCompiledProject | internal/services/deploy_service_test.go | LookPath fails → exit 9 program node; no `src/main.ts` → exit 3 |
| T22 | R07 | unit | TestDeployRefusesWhenAlreadyDeployedAndReplacesUndeployed | internal/services/deploy_service_test.go | canary/live → exit 4; undeployed → new deployment with counters 0 |
| T23 | R12 | unit | TestDeployRejectsPathsWithControlCharacters | internal/services/deploy_service_test.go | E07: exit 2 field path; phase not started |
| T24 | R14, R11 | unit | TestDeployMapsSchedulerFailuresAndBlocksThePhase | internal/services/deploy_service_test.go | not found → 9 `ErrDeployDependencyUnavailable`; program error → 9 `ErrSchedulerFailed`; broken block → exit 1; phase blocked with reason |
| T25 | R15 | unit | TestDeployUninstallsWhenSavingFails | internal/services/deploy_service_test.go | E43 with `FailingFileStore` on the deploy path; fake deployer saw Uninstall |
| T26 | R16, R35 | unit | TestUndeployRemovesEntryAndMarksUndeployed | internal/services/deploy_service_test.go | happy path; missing → 3; already undeployed → 3; scheduler mismatch → 4; `FailingFileStore` read → `ErrLoadingDeployment` (exit 1, cause kept) |
| T27 | R17, R18 | unit | TestStartRunScheduledSkipsWhenNotDueWithoutTouchingFiles | internal/services/deploy_service_run_test.go | memory store unchanged; lock never tried |
| T28 | R18, R21, R22 | unit | TestStartRunRunsNodeAndRecordsTheOutcome | internal/services/deploy_service_run_test.go | node args `src/main.ts --run-once --run-id <id>`, dir, env has absolute FORGE_DIR, timeout; two index entries; output header; lock released; `last_fire_at` saved |
| T29 | R22 | unit | TestStartRunMapsExitCodesWhenSummaryIsMissing | internal/services/deploy_service_run_test.go | table: E23, E24, E25, exit 2 → `runtime_exit_2`, exit 3 → waiting_approval |
| T30 | R22 | unit | TestStartRunRedactsNodeOutputBeforeSaving | internal/services/deploy_service_run_test.go | E29 with a fake scanner |
| T31 | R19 | unit | TestStartRunHonoursAndTakesOverTheRunLock | internal/services/deploy_service_run_test.go | E20 scheduled/manual, E21, E22; fake `ReplaceStale` false → `skipped` with the takeover reason, node never called (E45, E46) |
| T31b | R39, R40 | unit | TestStartRunRefusesWhenRequiredSecretsAreMissing | internal/services/deploy_service_run_test.go | E47 with a run environment lacking the name: no node call, entry `failed` `secret_missing`, exit 9, lock released, the fake secret value of a present name never appears in index, log or error; deploy saves sorted `required_secrets` (spec secrets + `ANTHROPIC_API_KEY` for an llm node) |
| T32 | R20 | unit | TestStartRunRefusesWhenNotDeployedOrSpecChanged | internal/services/deploy_service_run_test.go | E27 entry `refused` exit 4; E28 exit 3; node never called |
| T33 | R23 | unit | TestStartRunReportsMissingNodeAsDependencyUnavailable | internal/services/deploy_service_run_test.go | E26; lock released |
| T34 | R24, R25 | unit | TestCanaryRunsCountAndPassTheCanaryGate | internal/services/deploy_service_run_test.go | 3 good runs → gate `canary_slo` approved by verifier, phase deploy passed, status live, audit `canary_passed`; E36 reset |
| T35 | R25 | unit | TestCanaryGateFailureKeepsCanaryStatus | internal/services/deploy_service_run_test.go | E37 |
| T36 | R26 | unit | TestAutoApprovalOnlyAfterCanaryForL2AndL3 | internal/services/deploy_service_run_test.go | table: L2 live → approved by `autonomy` + resumed (E38); L3 live → same; L1 live (E39), L0, L2 canary → nothing decided |
| T37 | R27 | unit | TestListPendingApprovalsSortsAndMarksExpired | internal/services/approval_service_test.go | 2 files, decided entries hidden, `expired`, payload redacted, none → empty |
| T38 | R28, R30 | unit | TestDecideApprovalChangesOnlyPendingEntries | internal/services/approval_service_test.go | approve, reject, E30, E31, E32, missing file / node → 3; file bytes unchanged on errors |
| T39 | R29 | unit | TestDecisionInputsAreValidated | internal/services/approval_service_test.go | E33, E34, blank reason, 501 chars |
| T40 | R28, R31, R20 | unit | TestDecideRunHoldsTheLockAndResumesTheRun | internal/services/deploy_service_run_test.go | lock held → exit 4 and file unchanged; approve → resume trigger `resume`, outcome succeeded; reject → node run, status failed; E49 spec changed → exit 4, file unchanged |
| T41 | R32, R33 | unit | TestRunQueryServiceListsLatestEntriesAndBuildsLogs | internal/services/run_query_service_test.go | latest per run, newest first, limit; E42; log with spans + redacted output; unknown id → 3 |
| T42 | R36 | unit | TestDeployMapperBuildsDTOs | internal/mappers/deploy_mapper_test.go | each `To…DTO`; nil times → "" |
| T43 | R01, R02, R36 | command | TestDeployCommandPrintsSummaryAndJSON | internal/cli/deploy_command_test.go | text lines §4.8; `--json` one object; `--target n8n` exit 2; service error exit code passed through |
| T44 | R16 | command | TestUndeployCommandPrintsResult | internal/cli/deploy_command_test.go | text; exit 3 from service |
| T45 | R17, R32, R36 | command | TestRunsCommandListsRunsAndStartsOne | internal/cli/runs_command_test.go | `forge runs`, `--limit 5`, `--json`, `No runs yet.`; `runs start --scheduled` prints `not a fire time` |
| T46 | R33 | command | TestLogsCommandNeedsOneRunIDAndPrintsLog | internal/cli/logs_command_test.go | 0 args → exit 2; text sections; `--json` includes span output |
| T47 | R27, R28, R29 | command | TestApprovalCommandsListApproveAndReject | internal/cli/approvals_command_test.go | `approvals` text + `[expired]`; `approve <id> --node approve`; `reject` without `--reason` → exit 2 |
| T48 | R01, R10, R17, R21 | e2e (handed to wire-wave-6, S53) | deploy with `FORGE_DEPLOYER=crontab` and `FORGE_CRONTAB_COMMAND` = a shell script that stores stdin in a temp file | tests/e2e/wave_06_e2e_test.go | real binary: after a project reaches `simulate` passed (scripted core), `forge deploy` exits 0, the stored crontab has one forge block, a second deploy after undeploy leaves one block |
| T49 | R21, R22, R28, R32, R33 | e2e (handed to wire-wave-6, S53) | `FORGE_DEPLOYER=fake`, compiled fixture project with a human node | tests/e2e/wave_06_e2e_test.go | `forge runs start` → waiting_approval; `forge approvals` lists it; `forge approve` → succeeded; `forge runs` and `forge logs` show it; skipped when Node < 22.18 (NOT RUN) |

## 8. Out of scope
- Monitors, alerts and regression capture (S55); version store, promotion and rollback (S56); shadow runs and the update
  flow (S63). S51 stores `spec_hash` and `intent_hash` only; S56 adds a semver `version`.
- Secrets in the scheduler environment: Forge writes no secret values into crontab or plist. A workflow that needs
  `$ENV_NAME` secrets must get them from the scheduler environment the user sets up (Q05). Forge only lists the names
  (R40) and refuses to start a run when one is missing (R39); it never reads, stores or checks a value.
- Reading `versions/live.json` (S56): production runs use the project folder pinned by the spec-hash check (D19).
- Killing a run in progress on `undeploy`, n8n and cloud targets (S57, S58), Windows Task Scheduler, system-wide
  LaunchDaemons, and cron dialects' `CRON_TZ`.
- Deleting old `runs/`, `approvals/` or index lines.
- Notifying the user about pending approvals (channels other than `cli`).
- **Wiring (S53, wire-wave-6):** call `config.LoadDeployConfig()` and S34's `LoadNodeConfig()`; build
  `adapters.NewCrontabDeployer(CrontabCommand, processRunner, <FORGE_DIR abs>/deploy/crontab.backup)` / `NewLaunchdDeployer(LaunchctlCommand,
  processRunner, LaunchAgentsDirectory, UserID)` / `NewFakeDeployer(forgeFileStore)` by `Deployer`;
  `adapters.NewFileRunLock(<FORGE_DIR abs>/deploy/run.lock)`; `NewDeploymentRepository`, `NewRunRepository`,
  `NewApprovalRepository` on the Forge store; `NewApprovalService`, `NewRunQueryService`, `NewDeployService` with
  S03's PhaseService, S04's IntentService, S05's SpecService, S34's NodeRunner, S18's ProcessRunner, S13's
  `NewSecretScanner()`, `time.Now`, `RandomSource: crypto/rand.Reader`, `MachineZone: time.Local`, `BaseEnvironment:
  os.Environ()`; register the seven constructors of §4.8; add T48–T49.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | How many canary runs when `canary_runs` is 0 (L0, L1, L3)? | 1 (D05): the deploy phase never passes without at least one good run. |
| Q02 | Does a failed canary run reset the count or block the deploy? | It resets `good_canary_runs` to 0 and logs a warning; auto-approval never starts until N runs in a row succeed. |
| Q03 | What exit code does `forge runs start` / `approve` give when the workflow run itself fails? | 0 (the command worked); the status is printed and stored. Forge-side failures keep their codes. |
| Q04 | `auto` on macOS: launchd or crontab? | launchd (D10); `FORGE_DEPLOYER=crontab` still works. |
| Q05 | How do scheduled runs get the workflow's secrets (keychain or platform secret store: PRD "Open questions", 00-prd.md:873)? | The user puts them in the scheduler environment (crontab `NAME=` lines outside the forge block, or `launchctl setenv`). Forge writes no value into the entry (05-architecture.md §8.3), prints the needed names at deploy (R40) and fails closed at run time (R39). |
| Q06 | Should the crontab backup be private? | Yes: mode 0600, written by the crontab deployer (D21). |
| Q07 | How far back may a late tick catch up? | 5 minutes (`fireCatchUpWindow`); older fires are missed, which is what cron does. |
| Q08 | Unknown fields in a v1 approval file written by a newer runtime? | Dropped on rewrite; S27 v1 has no other fields. |

## 10. Verification
```bash
go test ./internal/adapters/... ./internal/services/... ./internal/repositories/... ./internal/config/... ./internal/mappers/... ./internal/cli/... -run 'Deploy|Crontab|Launchd|FakeDeployer|RunLock|PlanSchedule|DueFire|StartRun|Canary|AutoApproval|Approval|Decid|RunQuery|Runs|Logs|Undeploy|SchedulerEntry|ManagedBlock'
make test
make verify
```
`make test-runtime` and `make test-sidecars` are not affected (no TypeScript or Python changes). T48–T49 run in S53's
`make test-e2e`.

## 11. Research notes
- Absolute paths and a minimal `PATH` in the entry; output to a log file (`.work/S51/research.md` #1, #2).
- No `CRON_TZ`; minute tick plus S10 filtering when zones differ (#2).
- Managed crontab block with backup; broken block refused (#3).
- `launchctl bootstrap`/`bootout` instead of `load`/`unload` (#4).
