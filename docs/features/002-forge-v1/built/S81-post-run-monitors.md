# S81 · Post-run monitors and failure notifications: what was built

## What it does
After a production run ends `succeeded` or `failed` (from `forge runs start` or from `forge approve` / `forge reject`),
Forge runs S55 `CheckMonitors` and applies the intent's `failure_policy`. A notification is one line in
`notifications.jsonl` plus a log line. Nothing is sent anywhere. The run's own result is never changed.
`forge runs` and `forge monitor` print the notifications the user has not seen yet, once.

## Files by layer
- model: `internal/models/notification.go`
- errors: `internal/apperrors/post_run_monitors_errors.go` (six errors)
- repository: `internal/repositories/notification_repository.go` (append / list), `notification_repository_seen.go` (seen counter)
- services: `internal/services/monitored_deploy_service.go` (the decorator),
  `failure_notification_service.go` + `failure_notification_service_guards.go` (policy, streak, messages, safe text),
  `failure_notification_query_service.go` (`TakeUnseenNotifications`)
- dto and mapper: `NotificationDTO`, `Notifications` field (omitempty) on `RunListDTO` and `MonitorReportDTO`; `mappers.ToNotificationDTOs`
- commands: `newRunsCommandWithNotifications`, `newMonitorCommandWithNotifications` (the old constructors call them with a nil service)

## Rules
- Events: `auth_error` (run error code is an auth failure, or the report's auth check is tripped) and
  `3_consecutive_failures` (newest three finished runs failed; one line per streak, keyed by its first run). Others are logged and ignored.
- Keys make every line unique: a repeated post-run step appends nothing.
- Messages use fixed templates; only a run id / error code matching `^[A-Za-z0-9_.:-]{1,64}$` is copied, else `unknown`.
- Seen tracking: `notifications_seen.json` holds `seen_count`; at most 20 are shown per call; no file is written when nothing is unseen.

## Data on disk
`notifications.jsonl` (append-only), `notifications_seen.json`. Nothing else is written by this spec.

## Not wired (S85)
`NewNotificationRepository`, `NewFailureNotificationService`, `NewFailureNotificationQueryService`, the decorator chain
S51 -> S65 -> S81 -> S77, and registering the two `...WithNotifications` commands are left to the wire spec; e2e rows T31-T35 too.

## How to try it
`go test ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/... -run 'Notification|MonitoredDeploy|NotifyAfterRun|FailureNotification|TakeUnseen|Runs|Monitor'`

## Decisions made while building
- The service code is `failure_notification_service.go` + `failure_notification_service_guards.go` (D39), not the `_events.go` file of spec section 5.
- `NotifyAfterRun` refuses an intent whose `schema_version` is not the current one (`ErrLoadingFailureNotificationInput`), because the test T11 requires it and `FindIntent` does not check it.
- The monitor report counts as "used" only when it has checks.
- `services.MaxUnseenNotificationsShown` exports the limit so the command can print "more to come".
