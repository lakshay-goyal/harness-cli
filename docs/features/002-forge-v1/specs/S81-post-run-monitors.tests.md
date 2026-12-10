# S81 test manifest: Post-run monitors and failure notifications

Every row is red because the package does not compile yet. Missing symbols per package:
- `internal/repositories`: `models.Notification` and its consts, `NewNotificationRepository`, `apperrors.ErrNotificationLogCorrupt`, `apperrors.ErrNotificationSeenCorrupt`.
- `internal/services`: `FailureNotificationService`, `FailureNotificationRequest`, `FailureNotificationResult`, `FailureNotificationDependencies`, `NewFailureNotificationService`, `FailureNotificationQueryService`, `NewFailureNotificationQueryService`, `maxUnseenNotificationsShown`, `NewMonitoredDeployService`, `repositories.NotificationRepository`, the `apperrors.Err...` types of §4.5.
- `internal/mappers`: `models.Notification`, `ToNotificationDTOs`.
- `internal/cli`: `models.Notification`, `newRunsCommandWithNotifications`, `newMonitorCommandWithNotifications`, `apperrors.NewErrNotificationLogCorrupt`, `apperrors.NewErrSavingNotificationSeen`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R14 | TestNotificationRepositoryAppendsAndListsInOrder | internal/repositories/notification_repository_test.go | red: compile (undefined: models.Notification, NewNotificationRepository) |
| T02 | R14 | TestNotificationRepositoryRejectsCorruptLines | internal/repositories/notification_repository_test.go | red: compile (undefined: apperrors.ErrNotificationLogCorrupt) |
| T03 | R17 | TestNewMonitoredDeployServiceRejectsNilArguments | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService, apperrors.ErrPostRunMonitorsMisconfigured) |
| T04 | R01 | TestMonitoredDeployServicePassesDeployAndUndeployThrough | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService) |
| T05 | R02, R16 | TestMonitoredDeployServiceReturnsInnerResultUnchanged | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService, apperrors.NewErrSavingNotification) |
| T06 | R03 | TestMonitoredDeployServiceRunsOnlyAfterFinishedRuns | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService) |
| T07 | R04 | TestMonitoredDeployServiceSkipsWhenContextIsCancelled | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService) |
| T08 | R05 | TestMonitoredDeployServiceUsesTrippedReportAndLogsOtherMonitorErrors | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService) |
| T09 | R06, R18 | TestMonitoredDeployServiceLogsNotifierErrorAndReturnsNothing | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService) |
| T10 | R17, R27 | TestNewFailureNotificationServiceRejectsNilDependencies | internal/services/failure_notification_service_test.go | red: compile (undefined: NewFailureNotificationService, NewFailureNotificationQueryService) |
| T11 | R07 | TestNotifyAfterRunHandlesMissingAndBrokenIntent | internal/services/failure_notification_service_test.go | red: compile (undefined: NewFailureNotificationService, apperrors.ErrLoadingFailureNotificationInput) |
| T12 | R08 | TestNotifyAfterRunIgnoresUnsupportedAndDuplicateEvents | internal/services/failure_notification_service_test.go | red: compile (undefined: FailureNotificationService) |
| T13 | R09, R11 | TestNotifyAfterRunRecordsAuthErrorForAuthFailureRun | internal/services/failure_notification_service_test.go | red: compile (undefined: models.Notification) |
| T14 | R09 | TestNotifyAfterRunRecordsAuthErrorFromTrippedAuthCheck | internal/services/failure_notification_service_test.go | red: compile (undefined: FailureNotificationService) |
| T15 | R10 | TestNotifyAfterRunRecordsOneLinePerFailureStreak | internal/services/failure_notification_service_test.go | red: compile (undefined: FailureNotificationService) |
| T16 | R11 | TestNotifyAfterRunKeepsUnsafeTextOutOfMessages | internal/services/failure_notification_service_test.go | red: compile (undefined: FailureNotificationService) |
| T17 | R12 | TestNotifyAfterRunWritesEachKeyOnce | internal/services/failure_notification_service_test.go | red: compile (undefined: FailureNotificationService) |
| T18 | R13 | TestNotifyAfterRunReturnsStorageErrors | internal/services/failure_notification_service_test.go | red: compile (undefined: apperrors.ErrSavingNotification, ErrNotificationLogCorrupt) |
| T19 | R15, R16 | TestFailureNotificationServiceWritesOnlyTheNotificationsFile | internal/services/failure_notification_service_test.go | red: compile (undefined: FailureNotificationDependencies) |
| T20 | R02, R05, R06, R16 | TestMonitoredDeployServiceEndToEndWithRealNotificationService | internal/services/monitored_deploy_service_test.go | red: compile (undefined: NewMonitoredDeployService) |
| T21 | R19 | TestNotificationRepositoryKeepsTheSeenCount | internal/repositories/notification_repository_seen_test.go | red: compile (undefined: NewNotificationRepository, apperrors.ErrNotificationSeenCorrupt) |
| T22 | R20, R21, R22, R27 | TestTakeUnseenNotificationsReturnsNewLinesOnceAndMarksThemSeen | internal/services/failure_notification_query_service_test.go | red: compile (undefined: NewFailureNotificationQueryService, maxUnseenNotificationsShown) |
| T23 | R28 | TestToNotificationDTOsMapsFieldsAndCleansText | internal/mappers/deploy_mapper_notifications_test.go | red: compile (undefined: models.Notification, ToNotificationDTOs) |
| T24 | R23, R26 | TestRunsCommandPrintsUnseenNotificationsAfterTheRuns | internal/cli/runs_command_notifications_test.go | red: compile (undefined: newRunsCommandWithNotifications, models.Notification) |
| T25 | R23, R25 | TestRunsCommandKeepsExitCodeWhenNotificationsFail | internal/cli/runs_command_notifications_test.go | red: compile (undefined: newRunsCommandWithNotifications, apperrors.NewErrSavingNotificationSeen) |
| T26 | R24, R26 | TestMonitorCommandPrintsUnseenNotificationsAfterTheReport | internal/cli/monitor_command_notifications_test.go | red: compile (undefined: newMonitorCommandWithNotifications) |
| T27 | R24, R25 | TestMonitorCommandSkipsNotificationsWhenNoReportCameBack | internal/cli/monitor_command_notifications_test.go | red: compile (undefined: newMonitorCommandWithNotifications) |
| T36 (new) | R08 | TestNotifyAfterRunHandlesOddPolicyShapes | internal/services/failure_notification_service_test.go | red: compile (undefined: FailureNotificationService) |
| T37 (new) | R09, R11 | TestNotifyAfterRunUsesUTCForDateKeyAndTime | internal/services/failure_notification_service_test.go | red: compile (undefined: NewFailureNotificationService) |
| T31-T35 | R03, R06, R08-R10, R12, R16, R23, R24 | (e2e, `tests/e2e/wave_12_e2e_test.go`) | handed to wire-wave-12 (S85) | not written here: the spec hands them to the wire spec, which owns that file |

## Edge case decisions (finder rows E-A01 to E-A69)

| edge case | decision |
|---|---|
| E-A01, E-A02, E-A03, E-A05, E-A06 | covered by T06 (table over both methods) and T05 |
| E-A04 | covered by T06: new table row "succeeded with error" |
| E-A07 | covered by T07 |
| E-A08 | covered by T08: new case "context error" (Warn, notifier still called once, report nil) |
| E-A09, E-A10 | covered by T08 |
| E-A11 | covered by T08: report plus a non-tripped error is dropped (nil report passed on) |
| E-A12 | covered by T08 ("a nil error with a report is the normal path") |
| E-A13 | covered by T09; a panic is out of scope (panics are banned) |
| E-A14 | covered by T03, T10 (plain nil); a typed-nil interface is out of scope: Go cannot detect it without reflection, which the repo bans |
| E-A15 | covered by T10: the Clock is rejected (decision below) |
| E-A16, E-A17 | covered by T11 (malformed, old schema, unreadable) |
| E-A18, E-A19 (blank channel), E-A21, E-A24 | new row T36 |
| E-A19 (newline in channel), E-A63 | covered by T23 (table of control characters for message and channel); U+2028 is not a control character in Go's `unicode.IsControl`, so it is out of scope |
| E-A20 | out of scope: the spec sets no length limit for `notify` or event names; adding one would be a new rule |
| E-A22, E-A23 | covered by T12 |
| E-A25, E-A26 | covered by T14 |
| E-A27, E-A28 | out of scope: R09 does not say what a `succeeded` outcome with an auth code or tripped check does, and the post-run step runs after `succeeded` runs only for streak/auth monitors; pinning either answer would invent a rule. Recorded as an open point |
| E-A29, E-A64 | new row T37 (non-UTC clock, UTC day boundary, `at` in UTC) |
| E-A30-E-A34 | covered by T15 |
| E-A35 | covered by T15: new cases "out of start order" and "equal start times keep file order" |
| E-A36 | covered by T15 (missing and empty index) and T18 (read failure) |
| E-A37 | out of scope: R10 says the streak is computed from the index only; a lagging index is the caller's order of writes (S51 writes the index before returning) |
| E-A38, E-A40 | covered by T16; a bad error code cannot reach a message because only the two auth codes of `IsAuthFailureErrorCode` produce one, so the unsafe part tested is the run id |
| E-A39 | out of scope: R11/E20 keep the raw id in the key by design |
| E-A41 | covered by T17 |
| E-A42 | out of scope: keys carry the event as a prefix, `auth_error` is created at most once per call (R09) and duplicate events run once (T12), so two equal keys cannot occur in one call |
| E-A43 | covered by T02 and T18 (corrupt line); a file that ends without `\n` is out of scope: R14 does not define it, and the alert repository this one copies reads it as valid |
| E-A44 | covered by T18 (second append fails, first line stays); recovery from a partially written last line is out of scope (a `LocalFileStore` concern, not S81's) |
| E-A45 | covered by T18 ("unreadable log") |
| E-A46 | covered by T09 |
| E-A47 | out of scope: the decorator never calls the notifier with a blank run id (R03), and the spec gives no rule for a direct call |
| E-A48 | covered by T21 and T22 (E31, E32, negative count) |
| E-A49 | out of scope: a missing `seen_count` reads as 0, which shows more, never less (R21's own principle); the spec does not call it corrupt |
| E-A50 | covered by T22 (25 unseen) and T24 (exactly 20 returned): the command cannot tell exactly 20 from more, so a block of 20 says `more to come` (decision below). 21 is covered by 25 |
| E-A51 | covered by T22 |
| E-A52, E-A53 | covered by T25 and T27 |
| E-A54 | out of scope: concurrent `forge runs` processes can repeat a notice; the spec lists the marker as a risk with no mitigation |
| E-A55, E-A56 | covered by T27, T26 |
| E-A57 | covered by T26 (`--json` is one object) and T27 ("a report with another error") |
| E-A58, E-A59, E-A60, E-A61 | covered by T24 and T25 |
| E-A62 | covered by T24 (nil service, old constructor); a typed-nil service is out of scope for the same reason as E-A14 |
| E-A65 | handed to the e2e rows T31-T35 (wire-wave-12); S81's own tests go through `FileStore` only |
| E-A66 | covered by T11 and T08 |
| E-A67 | covered by T19, T20 |
| E-A68 | handed to the e2e rows T31-T35 (wire-wave-12) |
| E-A69 | not a test: checked with grep at build time (production names `maxUnseenNotificationsShown`, `NotificationDTO`, `notificationsFileName`) |
