# S81 · Post-run monitors and failure notifications

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 12 · **Depends on:** S04, S51, S55
- **Requirements covered:** REQ-C21
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
S55 can check the monitors (success rate, latency, LLM cost, judge drift, auth), but only when a person runs `forge monitor`.
S55 left "scheduling `forge monitor` after each run" open (specs/S55-monitors-regressions.md:446). So a scheduled production run
can fail at 3 a.m. and nobody finds out. The PRD says monitors watch the deployed workflow (00-prd.md:464) and the intent
carries `failure_policy: { notify: email, on: [auth_error, 3_consecutive_failures] }` (00-prd.md:196; S04 `FailurePolicy`,
specs/S04-intent-contract.md:146). Nothing reads that policy today. This spec adds a decorator around `DeployService.StartRun` and `DecideRun`
that, after a production run reaches a final state, runs S55 `CheckMonitors` and applies the `failure_policy`. Forge must not write to the
outside world on its own (05-architecture.md §8.1), so a "notification" is a line in a local file plus a log line. A notification nobody sees is worth little, so `forge runs` and
`forge monitor` also print the notifications the user has not seen yet (decisions.md D32). The run's own result is never
changed by any of this (REQ-C21, 02-requirements.md:81).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the service built by `NewMonitoredDeployService(inner, monitorService, failureNotificationService, logger)` gets `Deploy` or `Undeploy` THE SYSTEM SHALL pass the call straight to `inner` and run no monitor and no notification. |
| R02 | WHEN it gets `StartRun(ctx, scheduled)` or `DecideRun(ctx, decision)` THE SYSTEM SHALL call the same method of `inner` exactly once first, with the same arguments, and SHALL return that call's `RunOutcome` and error unchanged, whatever the monitors or the notification step do afterwards. |
| R03 | WHEN `inner.StartRun` or `inner.DecideRun` returns an outcome with a non-blank `RunID` and status `succeeded` or `failed` (a final state; with a nil or a non-nil error) THE SYSTEM SHALL run the post-run step. IF the outcome has a blank `RunID`, or status `skipped`, `refused`, `waiting_approval` or `running`, THEN it SHALL run neither monitors nor notifications. So an approval that leaves the run waiting for the next approval is not final, and a rejection (the run ends `failed`) is. |
| R04 | IF `ctx` is already cancelled when the post-run step would start THEN THE SYSTEM SHALL skip it and log one `Info` line `post-run monitors skipped: context cancelled`. |
| R05 | WHEN the post-run step runs THE SYSTEM SHALL call `monitorService.CheckMonitors(ctx)` once. IF it returns a report with `ErrMonitorTripped` THEN the report SHALL be used and nothing SHALL be logged as a failure. IF it returns any other error THEN the step SHALL log it at `Warn` with the error code and go on with no report. |
| R06 | WHEN the monitor call is done THE SYSTEM SHALL call `failureNotificationService.NotifyAfterRun(ctx, request)` once with the run outcome and the report (nil when there is none). IF it returns an error THEN the step SHALL log it at `Warn` and return nothing to the caller. |
| R07 | WHEN `NotifyAfterRun` runs THE SYSTEM SHALL load the intent with `FindIntent`. IF the intent is missing (`fs.ErrNotExist`) THEN it SHALL log `Info` `no intent; failure policy not applied` and return an empty result and a nil error. IF loading fails any other way (including `*IntentDecodeError`) THEN it SHALL return `ErrLoadingFailureNotificationInput` (exit 1) naming `intent.yaml`. |
| R08 | WHEN the intent is loaded THE SYSTEM SHALL go through `failure_policy.on` in order, handling each distinct event name once. The supported events are `auth_error` and `3_consecutive_failures`. For any other name it SHALL log `Info` `unsupported failure policy event` with the name and write nothing for it. |
| R09 | WHEN the event is `auth_error` THE SYSTEM SHALL create one notification when the outcome's `ErrorCode` satisfies S55 `IsAuthFailureErrorCode`, with key `auth_error:<run-id>`. Otherwise, WHEN a report is present and its check named `auth` has status `tripped`, it SHALL create one notification with key `auth_error:<yyyy-mm-dd>` (UTC date of the clock). It SHALL never create two `auth_error` notifications in one call. |
| R10 | WHEN the event is `3_consecutive_failures` THE SYSTEM SHALL list the run index, take the final entry of each run id (the last line for that id), keep only runs whose final status is `succeeded` or `failed`, and order them by `StartedAt` (ties keep file order). IF the newest three are all `failed` THEN it SHALL create one notification with key `3_consecutive_failures:<run id of the oldest run in the unbroken trailing run of failures>`, so each streak notifies once. |
| R11 | WHEN it builds a notification THE SYSTEM SHALL set `schema_version` 1, the key, the event, `channel` = `failure_policy.notify` as plain text, `delivery` = `local_file`, the run id, the report's spec hash when a report exists, `at` = the injected clock in UTC, and a message from the fixed templates in §4.2. It SHALL put no run output, reason text or secret value in the message. A run id or error code that does not match `^[A-Za-z0-9_.:-]{1,64}$` SHALL be left out of the message. |
| R12 | WHEN notifications are ready THE SYSTEM SHALL list `notifications.jsonl` once and skip every notification whose key is already there. It SHALL append each new one with `AppendNotification` in event order, and log `Info` `failure notification recorded` with the event, run id and channel. |
| R13 | IF listing `notifications.jsonl` fails THEN THE SYSTEM SHALL return `ErrNotificationLogCorrupt` or `ErrLoadingFailureNotificationInput` and write nothing. IF an append fails THEN it SHALL return `ErrSavingNotification` (exit 1) at once and keep the lines already written. |
| R14 | WHEN `NotificationRepository.AppendNotification` runs THE SYSTEM SHALL append one compact JSON line (HTML escaping off) to `notifications.jsonl` with one `AppendFile` call. `ListNotifications` SHALL return the lines in file order, an empty non-nil list for a missing file, and `ErrNotificationLogCorrupt` (exit 1) naming the 1-based line for a blank, non-JSON or wrong-version line. |
| R15 | S81's own code (the decorator, `FailureNotificationService`, `FailureNotificationQueryService` and `NotificationRepository`) SHALL make no network call, start no process, call no connector and write no file other than `notifications.jsonl` and `notifications_seen.json` (R20). The only outside call in the post-run step SHALL be the one S55's `CheckMonitors` already makes (its judge-drift model call over redacted outputs, S55 R12, D05, D09), and the files it writes are S55's own (`regressions/`, `alerts.jsonl`). The `notify` channel is recorded, never sent to, so no notification is ever a live external write (05-architecture §8.4). |
| R16 | THE SYSTEM SHALL write nothing to `deploy/runs.jsonl`, `deploy/deployment.json` or `runs/` in this feature, so a monitor or notification failure cannot change a run record. |
| R17 | IF `NewMonitoredDeployService` gets a nil `inner`, `monitorService`, `failureNotificationService` or `logger` THEN it SHALL return `ErrPostRunMonitorsMisconfigured` (exit 1) naming the first nil argument. IF `NewFailureNotificationService` gets a nil dependency THEN it SHALL return the same error naming it. |
| R18 | WHEN the post-run step ends THE SYSTEM SHALL log one `Debug` line with the run id, the number of notifications recorded and whether a report was used. |
| R19 | WHEN `NotificationRepository.FindSeenCount` runs THE SYSTEM SHALL return the `seen_count` of `notifications_seen.json`, 0 for a missing file, and `ErrNotificationSeenCorrupt` (exit 1) for bad JSON, a missing or wrong `schema_version`, or a negative count. `SaveSeenCount(count)` SHALL write that file atomically with `WriteFile`, 2-space indent and a final newline. |
| R20 | WHEN `TakeUnseenNotifications(ctx)` runs THE SYSTEM SHALL list `notifications.jsonl` and the seen count, and return the lines after the first `seen_count` lines in file order, at most 20 (`maxUnseenNotificationsShown`). It SHALL then save `seen_count` = the old count + the number returned, so notifications cut off by the limit are shown next time. WHEN nothing is returned and the marker needs no correction (R21) THE SYSTEM SHALL write no file, so `forge runs` and `forge monitor` without notifications leave the Forge folder exactly as S51 and S55 do. |
| R21 | IF the seen count is larger than the number of lines (the notifications file was shortened) THEN THE SYSTEM SHALL return no notifications, log `Warn`, and save the count of lines. IF `notifications_seen.json` is corrupt THEN it SHALL log `Warn`, count 0, and overwrite the marker after returning the notifications, so a damaged marker shows more, never less. |
| R22 | IF listing `notifications.jsonl` fails THEN `TakeUnseenNotifications` SHALL return `ErrNotificationLogCorrupt` or `ErrLoadingFailureNotificationInput` and save nothing. IF saving the count fails THEN it SHALL log `Warn` and still return the notifications with `ErrSavingNotificationSeen` (exit 1), so the user sees them even if they appear again. |
| R23 | WHEN the user runs `forge runs` on a command built with `newRunsCommandWithNotifications` and the run list call succeeded THE SYSTEM SHALL call `TakeUnseenNotifications` once after it. IF any came back THEN it SHALL print them after the run rows (or after `No runs yet.`) as the §4.7 block; with `--json` it SHALL put them in the `notifications` field of the same object. IF none came back THEN output SHALL be byte for byte what S51 prints. |
| R24 | WHEN the user runs `forge monitor` on a command built with `newMonitorCommandWithNotifications` and `CheckMonitors` returned a report THE SYSTEM SHALL call `TakeUnseenNotifications` once and print the same block after the report text (or the `notifications` field with `--json`), then return the monitor's own error. IF no report came back (nothing deployed, no intent, load failure) THEN it SHALL call nothing more and print nothing extra. |
| R25 | IF `TakeUnseenNotifications` returns an error THEN the command SHALL print `warning: <error text>` to the error output, print any notifications that came back, and keep the exit code it would have had without notifications. |
| R26 | THE SYSTEM SHALL keep `newRunsCommand(runQueryService, deployService)` and `newMonitorCommand(monitorService)` working as S51 and S55 define them: no notification service, one service call, same output. `forge runs start` is unchanged. |
| R27 | IF `NewFailureNotificationQueryService` gets a nil repository or logger THEN it SHALL return `ErrPostRunMonitorsMisconfigured` naming it. |
| R28 | THE SYSTEM SHALL show a notification in full only as the DTO fields of §4.6 (no run output), and print `message` and `channel` as plain text with control characters replaced by a space (the intent's `notify` text is user data). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The hook is a decorator over `DeployService`; `StartRun` and `DecideRun` have behaviour added (a run that finishes after an approval is still a production run) and `Deploy` and `Undeploy` pass through. S51 service files stay untouched. | GAP-BRIEF.md:91-93; decisions.md D28, D32; specs/S65-research-staleness.md:252 |
| D02 | The constructor returns `(DeployService, error)` because it has four dependencies and a nil one is a wiring bug (fail closed). | specs/S55-monitors-regressions.md:249-250 (`NewMonitorService` returns an error for a nil dependency); 05-architecture.md §8.1 |
| D03 | Chain order for S85, inner to outer: S51 → S65 claim check → S81 monitors → S77 probe. S81 wraps `StartRun` and `DecideRun`, which S65 and S77 pass through, so only the relative order of S77 matters: the probe stays outermost because it needs to return `ProbeDeployService`. | task coordination note; specs/S77-live-read-probe.md:75 (D12) |
| D04 | A monitor or notify error is logged and never returned or stored with the run. `ErrMonitorTripped` is not an error here: it is the monitors doing their job. | GAP-BRIEF.md:93; 02-requirements.md:81; specs/S55-monitors-regressions.md:34 (R16) |
| D05 | A notification is a line in `notifications.jsonl` plus a log line. Forge sends nothing. The `notify` text (for example `email`) is stored as the channel. | GAP-BRIEF.md:94-96; 05-architecture.md §8.1 (no live external write on its own) |
| D06 | The new file is `notifications.jsonl` in the forge folder, one `Notification` per line, written by S81 only. This refines 06-contracts.md §2 and copies `alerts.jsonl`. | specs/S55-monitors-regressions.md:132-150, :182; 06-contracts.md:88 |
| D07 | Supported events are only the two the PRD names. Any other event in `on` is logged and ignored, never guessed. | 00-prd.md:196; GAP-BRIEF.md:91; Q04 |
| D08 | `auth_error` reuses S55's `IsAuthFailureErrorCode` and its auth check. So both modules agree on what an auth failure is. | specs/S55-monitors-regressions.md:28 (R10), :252-254 |
| D09 | `3_consecutive_failures` counts finished runs from the run index, the same data S55 reads: one final entry per run id, `succeeded` or `failed` only. A streak notifies once, keyed by its first run. | specs/S51-deploy-local-cron.md:142-155; specs/S55-monitors-regressions.md:25 (R07); .work/S81/research.md #1 |
| D10 | Notifications are keyed and deduplicated like alerts, so repeated calls or re-runs never write the same line twice. | specs/S55-monitors-regressions.md:52 (D08); .work/S81/research.md #1 |
| D11 | The message uses fixed text and only a run id and an error code that match a safe pattern. Run output and reasons are never copied. | 05-architecture.md §8.2-§8.3 (redaction, untrusted text is data); specs/S55-monitors-regressions.md:136-150 |
| D12 | The service logs; the repository does not. Errors live in `internal/apperrors/post_run_monitors_errors.go`. | AGENTS.md §9; decisions.md D16 |
| D14 | `newRunsCommand(runQueryService, deployService)` and `newMonitorCommand(monitorService)` keep their signatures. New constructors `newRunsCommandWithNotifications` and `newMonitorCommandWithNotifications` add the notification service, and the old ones call them with a nil service. S85 registers the new ones. S53 and S61 registrations still compile and S51/S55 command tests stay valid. | specs/S77-live-read-probe.md:74 (D11, same pattern); specs/S51-deploy-local-cron.md:506; specs/S55-monitors-regressions.md:338; decisions.md D28, D32 |
| D15 | The notifications go in an extra `notifications` field with `omitempty` on `RunListDTO` and `MonitorReportDTO`, so `--json` output without notifications is byte for byte what S51 and S55 define, and `--json` still prints one object. | specs/S51-deploy-local-cron.md:59 (R36), :480; specs/S55-monitors-regressions.md:321-330; decisions.md D32 |
| D16 | A notification is shown on `forge runs` and `forge monitor` once, then counted as seen. The count marker is a local file. Notifications stay local: nothing is sent. | decisions.md D32; GAP-BRIEF.md:94-96; Q09 for the marker format |
| D17 | A run is final when its outcome status is `succeeded` or `failed`. `waiting_approval` is not final: it is a pause. A rejected approval ends the run `failed` (`approval_rejected`) and is final. | specs/S51-deploy-local-cron.md:131-136; :655 (T29); the S51 command table (`Rejected …; run failed (approval_rejected)`, :504) |
| D13 | Fakes in this spec's tests are named with a `postRun` prefix so they cannot collide with fakes from other specs in `package services`. | .claude/rules (parallel build, one package) ; 05-architecture.md §3 |

## 4. Contracts
These refine 06-contracts.md §2 (new files `notifications.jsonl` and `notifications_seen.json`) and §5 (new decorator and query service). No command, flag or exit code is added; `forge runs` and `forge monitor` gain an optional output block and a JSON field.

### 4.1 Model (`internal/models/notification.go`)
```go
package models

// CurrentNotificationSchemaVersion is the notifications.jsonl line format.
const CurrentNotificationSchemaVersion = 1

// Failure policy events Forge understands (00-prd.md:196).
const (
    NotificationEventAuthError           = "auth_error"
    NotificationEventConsecutiveFailures = "3_consecutive_failures"
)

// NotificationDeliveryLocalFile says the notification was only recorded on this machine.
const NotificationDeliveryLocalFile = "local_file"

// Notification is one line of notifications.jsonl.
type Notification struct {
    SchemaVersion int       `json:"schema_version"`
    Key           string    `json:"key"`      // "auth_error:<run-id>", "auth_error:<yyyy-mm-dd>" or "3_consecutive_failures:<run-id>"
    Event         string    `json:"event"`
    Channel       string    `json:"channel"`  // failure_policy.notify, plain text, never sent to
    Delivery      string    `json:"delivery"` // always "local_file"
    RunID         string    `json:"run_id,omitempty"`
    SpecHash      string    `json:"spec_hash,omitempty"`
    At            time.Time `json:"at"`
    Message       string    `json:"message"`
}
```
Example `notifications.jsonl` lines:
```json
{"schema_version":1,"key":"3_consecutive_failures:run-20261209T010000-a1b2c3","event":"3_consecutive_failures","channel":"email","delivery":"local_file","run_id":"run-20261209T030000-d4e5f6","spec_hash":"9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3","at":"2026-12-09T03:05:00Z","message":"3 production runs in a row failed since run-20261209T010000-a1b2c3; latest run-20261209T030000-d4e5f6"}
{"schema_version":1,"key":"auth_error:run-20261209T030000-d4e5f6","event":"auth_error","channel":"email","delivery":"local_file","run_id":"run-20261209T030000-d4e5f6","at":"2026-12-09T03:05:00Z","message":"credentials stopped working in run-20261209T030000-d4e5f6 (unauthorized); re-authenticate the connector"}
```

### 4.2 Message templates (constants in `failure_notification_events.go`)
| event | template (verbatim; `%s`/`%d` filled) |
|---|---|
| `auth_error` from the run | `credentials stopped working in %s (%s); re-authenticate the connector` (run id, error code) |
| `auth_error` from the report | `the auth monitor tripped on %s; re-authenticate the connector` (UTC date) |
| `3_consecutive_failures` | `%d production runs in a row failed since %s; latest %s` (streak length, first run id, latest run id) |
A part that fails the safe pattern (R11) is replaced by `unknown`.

### 4.3 Repository (`internal/repositories/notification_repository.go`)
```go
package repositories

const notificationsFileName = "notifications.jsonl"
const notificationsSeenFileName = "notifications_seen.json"

// NotificationRepository appends and lists failure notifications.
type NotificationRepository interface {
    AppendNotification(notification models.Notification) error // one compact line, one AppendFile call
    ListNotifications() ([]models.Notification, error)         // file order; missing → empty non-nil; bad line → ErrNotificationLogCorrupt
    FindSeenCount() (int, error)                               // R19: 0 when the marker is missing; ErrNotificationSeenCorrupt
    SaveSeenCount(count int) error                             // R19: atomic WriteFile
}
// NewNotificationRepository builds the repository on the Forge folder store.
func NewNotificationRepository(fileStore storage.FileStore) NotificationRepository
```

`notifications_seen.json` (kept in `notification_repository_seen.go`; the file only ever counts lines of the append-only `notifications.jsonl`):
```json
{
  "schema_version": 1,
  "seen_count": 2
}
```

### 4.4 Services
```go
// internal/services/failure_notification_service.go
type FailureNotificationRequest struct {
    Outcome models.RunOutcome
    Report  *models.MonitorReport // nil when CheckMonitors gave none
}
type FailureNotificationResult struct {
    Recorded []models.Notification // the lines newly appended, in order
}
// FailureNotificationService applies the intent's failure_policy to a finished run.
type FailureNotificationService interface {
    NotifyAfterRun(ctx context.Context, request FailureNotificationRequest) (FailureNotificationResult, error)
}
type FailureNotificationDependencies struct {
    IntentRepository       repositories.IntentRepository       // S04
    RunRepository          repositories.RunRepository          // S51
    NotificationRepository repositories.NotificationRepository // S81
    Clock                  func() time.Time
    Logger                 *slog.Logger
}
// NewFailureNotificationService builds the service, or returns ErrPostRunMonitorsMisconfigured (R17).
func NewFailureNotificationService(dependencies FailureNotificationDependencies) (FailureNotificationService, error)

// internal/services/failure_notification_query_service.go
const maxUnseenNotificationsShown = 20

// FailureNotificationQueryService hands the notifications the user has not seen yet to the commands.
type FailureNotificationQueryService interface {
    // TakeUnseenNotifications returns up to 20 unseen notifications in file order and marks them seen (R20-R22).
    TakeUnseenNotifications(ctx context.Context) ([]models.Notification, error)
}
// NewFailureNotificationQueryService builds the service, or returns ErrPostRunMonitorsMisconfigured (R27).
func NewFailureNotificationQueryService(notificationRepository repositories.NotificationRepository, logger *slog.Logger) (FailureNotificationQueryService, error)

// internal/services/monitored_deploy_service.go
// NewMonitoredDeployService returns a DeployService that runs the monitors and the failure policy after each StartRun or DecideRun that ends a run.
func NewMonitoredDeployService(inner DeployService, monitorService MonitorService,
    failureNotificationService FailureNotificationService, logger *slog.Logger) (DeployService, error)
```
Private helpers, each ≤ 40 lines: `monitoredDeployService.runPostRunStep` (used by `StartRun` and `DecideRun`), `shouldMonitorOutcome`, `unseenAfter(notifications, seenCount)`; in `failure_notification_events.go`: `authErrorNotification`, `consecutiveFailureNotification`, `finalRunStatuses`, `trailingFailureStreak`, `safeMessagePart`, `noticeAlreadyRecorded`.
No package-level mutable state; the two message templates and the pattern are constants or a `regexp.MustCompile` in a `var` that is never changed (same as other validators).

### 4.5 Errors (`internal/apperrors/post_run_monitors_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrPostRunMonitorsMisconfigured` | `Setting string` | 1 | `post_run_monitors_misconfigured` | `post-run monitors are not set up: <setting> is missing` |
| `ErrLoadingFailureNotificationInput` | `Artifact string; Err error` (Unwrap) | 1 | `failure_notification_input_load_failed` | `could not load <artifact> for the failure policy: <err>` |
| `ErrSavingNotification` | `Err error` (Unwrap) | 1 | `notification_save_failed` | `could not write notifications.jsonl: <err>` |
| `ErrNotificationLogCorrupt` | `Line int; Reason string` | 1 | `notification_log_corrupt` | `notifications.jsonl line <n> is corrupt: <reason>` |
| `ErrNotificationSeenCorrupt` | `Reason string` | 1 | `notification_seen_corrupt` | `notifications_seen.json is corrupt: <reason>` |
| `ErrSavingNotificationSeen` | `Err error` (Unwrap) | 1 | `notification_seen_save_failed` | `could not write notifications_seen.json: <err>` |
Each has `NewErrXxx(…) error` with fields in table order and copies `internal/apperrors/project_errors.go:5-20`. The decorator logs the first four and never returns them (R06). The two `Seen` errors reach the user only as the `warning:` line of R25.

### 4.6 DTOs, mappers and commands
```go
// internal/dtos/deploy_dto.go (changed: one type added, one field added to each of two DTOs)
type NotificationDTO struct {
    Key, Event, Channel, Delivery, RunID, At, Message string // json: key, event, channel, delivery, run_id (omitempty), at (RFC 3339 UTC), message
}
type RunListDTO struct { // S51's fields unchanged
    Runs          []RunRowDTO       `json:"runs"`
    Notifications []NotificationDTO `json:"notifications,omitempty"`
}
// internal/dtos/monitor_dto.go (changed): MonitorReportDTO gains
//     Notifications []NotificationDTO `json:"notifications,omitempty"` // after Tripped; S55 fields unchanged

// internal/mappers/deploy_mapper.go (changed)
// ToNotificationDTOs maps notifications in order; nil → empty slice. Control characters in Message and Channel become spaces (R28).
func ToNotificationDTOs(notifications []models.Notification) []dtos.NotificationDTO
// ToRunListDTO and ToMonitorReportDTO keep their signatures; the commands set the new field from ToNotificationDTOs.

// internal/cli/runs_command.go and monitor_command.go (changed)
func newRunsCommandWithNotifications(runQueryService services.RunQueryService, deployService services.DeployService,
    notificationQueryService services.FailureNotificationQueryService) *cobra.Command // nil service → no notification call
func newMonitorCommandWithNotifications(monitorService services.MonitorService,
    notificationQueryService services.FailureNotificationQueryService) *cobra.Command
// newRunsCommand(a, b) and newMonitorCommand(a) stay and call the new constructors with a nil service (R26).
```
No new command, flag or exit code. `forge runs` and `forge monitor` keep S51's and S55's flags, output and exit codes; the block below is added only when there is something unseen.

Text block, printed after the existing output (stdout; the `warning:` line of R25 goes to stderr):
```text
Notifications (2 new):
  2026-12-09T03:05:00Z  3_consecutive_failures (email)  3 production runs in a row failed since run-20261209T010000-a1b2c3; latest run-20261209T030000-d4e5f6
  2026-12-09T03:05:00Z  auth_error (email)  credentials stopped working in run-20261209T030000-d4e5f6 (unauthorized); re-authenticate the connector
```
With 21 or more unseen, the first 20 are printed, the header says `(20 new, more to come)`, and the rest show on the next call.
JSON example (`forge runs --json` with one unseen notice): `{"runs":[…],"notifications":[{"key":"auth_error:run-…","event":"auth_error","channel":"email","delivery":"local_file","run_id":"run-…","at":"2026-12-09T03:05:00Z","message":"…"}]}`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/notification.go | new | model | consts, `Notification` | internal/models/alert.go (S55) |
| 2 | internal/apperrors/post_run_monitors_errors.go | new | errors | four errors of §4.5 | internal/apperrors/project_errors.go:5-20 |
| 3 | internal/repositories/notification_repository.go | new | repository | append / list `notifications.jsonl` | internal/repositories/alert_repository.go (S55) |
| 4 | internal/services/failure_notification_events.go | new | service | event rules, streak, templates, safe parts | internal/services/project_service_guards.go |
| 5 | internal/services/failure_notification_service.go | new | service | interface, constructor, `NotifyAfterRun`, logging | internal/services/project_service.go |
| 6 | internal/services/monitored_deploy_service.go | new | service | decorator | internal/services/claim_recheck_service_deploy.go (S65) |
| 7 | internal/repositories/notification_repository_seen.go | new | repository | `FindSeenCount`, `SaveSeenCount` | internal/repositories/project_repository.go |
| 8 | internal/services/failure_notification_query_service.go | new | service | `TakeUnseenNotifications`, `unseenAfter` | internal/services/project_service.go |
| 9 | internal/dtos/deploy_dto.go, internal/dtos/monitor_dto.go | changed | dto | `NotificationDTO`, the two `Notifications` fields (extend only) | internal/dtos/project_status_dto.go |
| 10 | internal/mappers/deploy_mapper.go | changed | mapper | `ToNotificationDTOs` (existing functions untouched; monitor_mapper.go unchanged unless the build finds it needs a helper) | internal/mappers/project_mapper.go |
| 11 | internal/cli/runs_command.go, internal/cli/monitor_command.go | changed | command | the two `…WithNotifications` constructors, old ones delegate, text block | internal/cli/init_command.go |
| 12 | tests listed in §7 (`*_test.go`, `failure_notification_fakes_test.go`) | new | test | table-driven, memory store | internal/services/project_service_test.go |
| 13 | docs/features/002-forge-v1/built/S81-post-run-monitors.md | new | docs | what was built | other `built/` notes |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `inner.StartRun` returns a failed outcome and an error | monitors and policy run; the same outcome and error come back unchanged |
| E02 | `inner.StartRun` returns a zero outcome and an error (for example lock held, exit 4) | no monitor call; the error returns unchanged |
| E03 | outcome status `skipped` (not a fire time or lock held) | nothing runs after it |
| E04 | outcome status `waiting_approval` (from `StartRun`, or from `DecideRun` when more approvals are open) | nothing runs; the run is not finished |
| E05 | `CheckMonitors` returns a report and `ErrMonitorTripped` | report is used for `auth_error`; no warning logged; run result unchanged |
| E06 | `CheckMonitors` returns `ErrNothingDeployed` or a storage error | one `Warn`; policy still runs from the outcome and the run index; run result unchanged |
| E07 | no `intent.yaml` | `Info` log; no notification; run result unchanged |
| E08 | `intent.yaml` is malformed | `ErrLoadingFailureNotificationInput`, logged at `Warn`; run result unchanged |
| E09 | `on: [auth_error, 3_consecutive_failures]`, run failed with `unauthorized`, 1st failure | one `auth_error:<run-id>` line; no streak line |
| E10 | `on: [slack_ping]` | `Info` `unsupported failure policy event`; file untouched |
| E11 | `on: [auth_error, auth_error]` | one notification at most |
| E12 | same outcome handled twice (a retry of the post-run step) | second call appends nothing (key exists) |
| E13 | 3 failed runs, then a 4th failed run | one line keyed by the 1st run of the streak; the 4th adds none |
| E14 | failed, failed, succeeded, failed, failed, failed | streak starts at the 4th run; the 4th-6th trigger one new line keyed by run 4 |
| E15 | failed, skipped, failed, refused, failed | skipped and refused are not finished; streak of 3 |
| E16 | only two failed runs | no streak notification |
| E17 | a run id with two index lines (`running` then `failed`) | counted once, with its final status |
| E18 | auth failure from an older run, newest run failed with `runtime_exit_1`, report auth check `tripped` | one `auth_error:<yyyy-mm-dd>` line |
| E19 | run failed with `unauthorized` and the report auth check is also `tripped` | only the run-keyed line |
| E20 | error code `bad code!` or a 90-character run id | message uses `unknown` for that part; the key still uses the run id as the index stored it |
| E21 | `notifications.jsonl` line 2 is not JSON | `ErrNotificationLogCorrupt{Line: 2}`; nothing appended; logged |
| E22 | disk full on the second append | `ErrSavingNotification`; first line stays; logged; run result unchanged |
| E23 | `ctx` cancelled before the post-run step | one `Info`; no monitor call; result unchanged |
| E24 | canary run (`Canary: true`) fails | handled like any finished production run |
| E25 | a nil argument to any of the three constructors | `ErrPostRunMonitorsMisconfigured` naming it |
| E26 | `DecideRun` approves the last open node and the run ends `succeeded` | post-run step runs; policy gives no notice; outcome unchanged |
| E27 | `DecideRun` rejects: outcome `failed`, `approval_rejected` | post-run step runs; counts as a failed run in a streak (Q08) |
| E28 | `DecideRun` returns a zero outcome and an error (run not found, exit 3) | no monitor call; error unchanged |
| E29 | `forge runs` with 2 unseen notices, called twice; and `forge runs` with no `notifications.jsonl` at all | first call prints the block; second prints nothing extra and S51's exact output and writes no file; with no notifications file no `notifications_seen.json` is created |
| E30 | `forge runs` with 25 unseen | 20 printed, header `(20 new, more to come)`; next call prints 5 |
| E31 | `notifications_seen.json` says 5 but the file has 3 lines | no block; `Warn`; marker rewritten to 3 |
| E32 | `notifications_seen.json` is `not json` | all lines shown; `Warn`; marker rewritten |
| E33 | saving the marker fails | notices printed, `warning: could not write notifications_seen.json: …` on stderr, exit code unchanged |
| E34 | `notifications.jsonl` corrupt at line 2 | `warning: notifications.jsonl line 2 is corrupt: …` on stderr, no block, exit code unchanged, marker untouched |
| E35 | `forge monitor` with nothing deployed (exit 3) | no notification call, nothing extra printed, exit 3 |
| E36 | `forge monitor` trips (exit 6) with 1 unseen notice | report, then block, then exit 6 |
| E37 | `forge runs --json` with no unseen notice | exact S51 JSON (no `notifications` key) |
| E38 | notice message with a newline in `notify` | newline printed as a space |
| E39 | `forge runs` built by the old `newRunsCommand` | no notification call, S51 output |

## 7. Test plan (TDD order)
Fakes (in `internal/services/failure_notification_fakes_test.go`): `postRunFakeDeployService` (records calls of all four methods, returns a set outcome and error for `StartRun` and `DecideRun`), `postRunFakeMonitorService` (returns a set report and error, counts calls), `postRunFakeFailureNotificationService`. Command tests keep their own fakes in the new `internal/cli/runs_command_notifications_test.go` and `monitor_command_notifications_test.go` (`postRunFakeRunQueryService`, `postRunFakeCommandDeployService`, `postRunFakeMonitorCommandService`, `postRunFakeQueryService`), run through `runCommandForTest`, and never touch the S51/S55 test files. Repositories run on `storage.NewMemoryFileStore()`, failures on `testutil.FailingFileStore`, time on `testutil.FixedClock()`; logs go to a buffer handler to assert lines.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R14 | unit | TestNotificationRepositoryAppendsAndListsInOrder | internal/repositories/notification_repository_test.go | one compact line each, file order, missing file → empty non-nil, compact JSON with `schema_version` |
| T02 | R14 | unit | TestNotificationRepositoryRejectsCorruptLines | internal/repositories/notification_repository_test.go | E21 table: blank, non-JSON, wrong version → `ErrNotificationLogCorrupt` with the line number; append failure from a failing store |
| T03 | R17 | unit | TestNewMonitoredDeployServiceRejectsNilArguments | internal/services/monitored_deploy_service_test.go | E25 for each of the four arguments; the error names the argument; exit code 1 |
| T04 | R01 | unit | TestMonitoredDeployServicePassesDeployAndUndeployThrough | internal/services/monitored_deploy_service_test.go | `Deploy` and `Undeploy` call inner once, return its values, call no monitor and no notifier |
| T05 | R02, R16 | unit | TestMonitoredDeployServiceReturnsInnerResultUnchanged | internal/services/monitored_deploy_service_test.go | for `StartRun` and `DecideRun`, same arguments passed on once; E01: failed outcome plus error come back identical; monitor and notifier errors do not change them; no run file written |
| T06 | R03 | unit | TestMonitoredDeployServiceRunsOnlyAfterFinishedRuns | internal/services/monitored_deploy_service_test.go | table over both methods (E26-E28 for `DecideRun`): succeeded and failed run the step; zero outcome with error, skipped, refused, waiting_approval, running do not (E02-E04); canary failed does (E24) |
| T07 | R04 | unit | TestMonitoredDeployServiceSkipsWhenContextIsCancelled | internal/services/monitored_deploy_service_test.go | E23: no monitor call, one Info line, result unchanged |
| T08 | R05 | unit | TestMonitoredDeployServiceUsesTrippedReportAndLogsOtherMonitorErrors | internal/services/monitored_deploy_service_test.go | E05 report passed on, no Warn; E06 other error → Warn with error code and nil report passed; notifier still called once |
| T09 | R06, R18 | unit | TestMonitoredDeployServiceLogsNotifierErrorAndReturnsNothing | internal/services/monitored_deploy_service_test.go | notifier error → Warn; caller sees inner result only; Debug summary line |
| T10 | R17 | unit | TestNewFailureNotificationServiceRejectsNilDependencies | internal/services/failure_notification_service_test.go | E25 table over the five dependencies, and over the two arguments of `NewFailureNotificationQueryService` (R27) |
| T11 | R07 | unit | TestNotifyAfterRunHandlesMissingAndBrokenIntent | internal/services/failure_notification_service_test.go | E07 empty result, nil error, Info; E08 `ErrLoadingFailureNotificationInput`; other load error → same |
| T12 | R08 | unit | TestNotifyAfterRunIgnoresUnsupportedAndDuplicateEvents | internal/services/failure_notification_service_test.go | E10, E11; file untouched for `slack_ping` |
| T13 | R09, R11 | unit | TestNotifyAfterRunRecordsAuthErrorForAuthFailureRun | internal/services/failure_notification_service_test.go | E09: `unauthorized` and `secret_missing` give the run-keyed line with message template, channel `email`, delivery `local_file`, clock time; `runtime_exit_1` gives none |
| T14 | R09 | unit | TestNotifyAfterRunRecordsAuthErrorFromTrippedAuthCheck | internal/services/failure_notification_service_test.go | E18 date-keyed line with spec hash; E19 only the run-keyed line; non-tripped auth check gives none |
| T15 | R10 | unit | TestNotifyAfterRunRecordsOneLinePerFailureStreak | internal/services/failure_notification_service_test.go | table: E13, E14, E15, E16, E17 with index entries in the memory store |
| T16 | R11 | unit | TestNotifyAfterRunKeepsUnsafeTextOutOfMessages | internal/services/failure_notification_service_test.go | E20: bad error code → `unknown`; outcome `Reason` with a key-shaped text never appears in file or logs |
| T17 | R12 | unit | TestNotifyAfterRunWritesEachKeyOnce | internal/services/failure_notification_service_test.go | E12 second call appends nothing and returns empty `Recorded`; Info line per new notice |
| T18 | R13 | unit | TestNotifyAfterRunReturnsStorageErrors | internal/services/failure_notification_service_test.go | E21 nothing appended; E22 first line stays and `ErrSavingNotification`; run index failure → `ErrLoadingFailureNotificationInput` |
| T19 | R15 | unit | TestFailureNotificationServiceWritesOnlyTheNotificationsFile | internal/services/failure_notification_service_test.go | memory store file list after a run: only `notifications.jsonl` added; dependency structs hold no adapter, runner or connector (only repositories, clock, logger); the decorator's only outside call is `MonitorService.CheckMonitors` (fake counts it) |
| T20 | R02, R05, R06 | unit | TestMonitoredDeployServiceEndToEndWithRealNotificationService | internal/services/monitored_deploy_service_test.go | decorator + real `FailureNotificationService` on a memory store: 3 failed `StartRun` calls with a fake inner write one streak line; outcomes unchanged |
| T21 | R19 | unit | TestNotificationRepositoryKeepsTheSeenCount | internal/repositories/notification_repository_seen_test.go | missing marker → 0; save then find; file text has schema_version and seen_count; bad JSON, wrong version and negative count → `ErrNotificationSeenCorrupt`; failing store → error from `SaveSeenCount` |
| T22 | R20, R21, R22, R27 | unit | TestTakeUnseenNotificationsReturnsNewLinesOnceAndMarksThemSeen | internal/services/failure_notification_query_service_test.go | E29 second call empty and no `SaveSeenCount` call; no notifications file → no marker written; E30 limit 20 then 5; E31 shortened file; E32 corrupt marker; E33 save failure returns the notices with `ErrSavingNotificationSeen`; E34 corrupt log, marker untouched; nil arguments |
| T23 | R28 | unit | TestToNotificationDTOsMapsFieldsAndCleansText | internal/mappers/deploy_mapper_notifications_test.go | RFC 3339 UTC, `run_id` omitted when blank, E38 newline → space, nil → empty slice |
| T24 | R23, R26 | command | TestRunsCommandPrintsUnseenNotificationsAfterTheRuns | internal/cli/runs_command_notifications_test.go | text block after rows and after `No runs yet.`; `--json` has the `notifications` field and is one object; none unseen → S51 output byte for byte (E37); E39 old constructor makes no notification call; `runs start` unchanged |
| T25 | R23, R25 | command | TestRunsCommandKeepsExitCodeWhenNotificationsFail | internal/cli/runs_command_notifications_test.go | E33 and E34: `warning:` on stderr, notices still printed, exit 0; list error → no notification call, exit code as S51 |
| T26 | R24, R26 | command | TestMonitorCommandPrintsUnseenNotificationsAfterTheReport | internal/cli/monitor_command_notifications_test.go | E36 report then block then exit 6; `--json` field; none unseen → S55 output; old constructor makes no notification call |
| T27 | R24, R25 | command | TestMonitorCommandSkipsNotificationsWhenNoReportCameBack | internal/cli/monitor_command_notifications_test.go | E35: `ErrNothingDeployed` exit 3, notification service never called; notification error → `warning:` and the monitor's exit code kept |
| T31 | R03, R06, R09 | e2e (handed to wire-wave-12) | TestScheduledRunFailureWritesNotificationAndKeepsExitCode | tests/e2e/wave_12_e2e_test.go | real binary, `FORGE_DEPLOYER=fake`, intent `on: [auth_error]`; a run that fails with `unauthorized`: `forge runs start` exits as S51 says, `notifications.jsonl` has one `auth_error` line |
| T32 | R10, R12 | e2e (handed to wire-wave-12) | TestThreeFailedRunsNotifyOnceAndRepeatDoesNot | tests/e2e/wave_12_e2e_test.go | three failed runs then a fourth: exactly one `3_consecutive_failures` line |
| T33 | R08, R16 | e2e (handed to wire-wave-12) | TestUnsupportedFailurePolicyEventWritesNothing | tests/e2e/wave_12_e2e_test.go | `on: [slack_ping]`: no `notifications.jsonl`, run index unchanged, exit code unchanged |
| T34 | R01, R03 | e2e (handed to wire-wave-12) | TestRejectingAnApprovalFailureNotifiesAfterTheRunEnds | tests/e2e/wave_12_e2e_test.go | real binary, `FORGE_DEPLOYER=fake`, a run waiting for approval: `forge reject` ends it `failed`; with three such failed runs and `on: [3_consecutive_failures]`, one notification line exists and `forge reject` keeps S51's exit code |
| T35 | R23, R24 | e2e (handed to wire-wave-12) | TestForgeRunsAndMonitorShowEachNotificationOnce | tests/e2e/wave_12_e2e_test.go | after T31: `forge runs` prints `Notifications (1 new):`; a second `forge runs` and `forge monitor` print no notification block; `notifications_seen.json` has `seen_count` 1 |

## 8. Out of scope
- Sending anything: email, chat or webhook delivery needs a declared connector and a gate (Q02). Notifications are local lines.
- A scheduler of its own: the existing `forge runs start --scheduled` is the trigger. A separate "mark all read" command (Q09).
- Notifications in other commands (`forge logs`, `forge approvals`, `forge status`) and `forge deploy` (S77 owns `deploy_command*`).
- Changing S55 checks or thresholds, S51 service or repository files, S65 or S77.
- Wiring (S85, wave 13) must build and register:
  - `NewNotificationRepository(forgeFileStore)`.
  - `NewFailureNotificationService(FailureNotificationDependencies{IntentRepository, RunRepository, NotificationRepository, Clock, Logger})` with the existing S04 and S51 repositories.
  - Chain the decorators, inner to outer: `NewDeployService` (S51) → `NewClaimCheckedDeployService` (S65) → `NewMonitoredDeployService(inner, monitorService, failureNotificationService, logger)` (S81) → `NewProbeCheckedDeployService` (S77, outermost). The `MonitorService` is the S55 one built in wire-wave-7.
  - The decorated chain (it now also covers `DecideRun`, so `forge approve` and `forge reject` get monitors too) must be the `DeployService` given to `newRunsCommandWithNotifications`, `newApproveCommand` and `newRejectCommand`.
  - `NewFailureNotificationQueryService(notificationRepository, logger)` and registration of `newRunsCommandWithNotifications(runQueryService, decoratedDeployService, notificationQueryService)` and `newMonitorCommandWithNotifications(monitorService, notificationQueryService)` in place of S53's `newRunsCommand(…)` and S61's `newMonitorCommand(…)`. Do not register both versions of a command.
  - Add the e2e rows T31-T35 to `tests/e2e/wave_12_e2e_test.go`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should a run that finishes through `DecideRun` also be monitored? | **Closed (decisions.md D32): yes.** `DecideRun` runs the same post-run step when the outcome is final (D17). |
| Q02 | Should Forge actually send the notification (for example email)? | No. It records a `local_file` notification. Sending needs a connector declared in the spec and a gate (05-architecture.md §8.1). |
| Q03 | Should `forge runs` and `forge monitor` print notifications? | **Closed (decisions.md D32): yes**, the unseen ones (R23-R24). Each notice is also logged at `Info`. |
| Q04 | Which `failure_policy.on` events exist beyond the two in the PRD example? | Only `auth_error` and `3_consecutive_failures`. Others are logged and ignored. |
| Q05 | Does `<n>_consecutive_failures` generalise to any n? | No: only the literal `3_consecutive_failures`, because the PRD gives only that value. |
| Q06 | Should the post-run step have its own timeout? | No. It uses the caller's `ctx`. The judge call has its own limits from S18. |
| Q07 | Should one streak notify once or on every further failure? | Once per streak (D09), to avoid alert fatigue. |
| Q08 | Do canary runs count as "production runs", and does a rejected approval (run ends `failed`) count as a failure in a streak? | Yes to both. S55 monitors canary and live deployments alike (S55 R01), and counts every final `failed` run. |
| Q09 | How is "seen" tracked? No spec says. | A line counter in `notifications_seen.json`, because `notifications.jsonl` is append-only. Showing a notification marks it seen, in text and `--json` alike, at most 20 per call. A second marker file is a new file, so 06-contracts §2 needs a row. No "mark read" command. |
| Q10 | Should `forge runs` and `forge monitor` fail when notifications cannot be read? | No. They print `warning: …` on stderr and keep their own exit code (R25). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/... -run 'Notification|MonitoredDeploy|NotifyAfterRun|FailureNotification|TakeUnseen|Runs|Monitor'
make verify
```

## 11. Research notes
- Key each notification and write it once per condition; a streak notifies once (.work/S81/research.md #1).
- Decorator holds the inner service and keeps its interface; the "after-step errors never change the result" rule is from REQ-C21, not from a web page (.work/S81/research.md #2).
