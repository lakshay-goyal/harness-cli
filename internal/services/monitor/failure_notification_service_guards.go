package monitor

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
)

// The message templates of the notifications (spec S81 §4.2).
const (
	authErrorRunMessageTemplate    = "credentials stopped working in %s (%s); re-authenticate the connector"
	authErrorReportMessageTemplate = "the auth monitor tripped on %s; re-authenticate the connector"
	consecutiveFailuresTemplate    = "%d production runs in a row failed since %s; latest %s"
)

// Fixed words of the failure notifications.
const (
	failureNotificationUnsafePartText       = "unknown"
	failureNotificationDateLayout           = "2006-01-02"
	notificationKeySeparator                = ":"
	consecutiveFailuresNeeded               = 3
	notificationsArtifactName               = "notifications.jsonl"
	failureNotificationIntentArtifactName   = "intent.yaml"
	failureNotificationRunIndexArtifactName = "deploy/runs.jsonl"
	failureNotificationMissingIntentLog     = "no intent; failure policy not applied"
	failureNotificationUnsupportedLog       = "unsupported failure policy event"
	failureNotificationRecordedLog          = "failure notification recorded"
)

// safeMessagePartPattern is what a run id or an error code must look like to be copied into a message.
var safeMessagePartPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)

// safeMessagePart returns the text when it is safe to show, and "unknown" otherwise (R11).
func safeMessagePart(text string) string {
	if safeMessagePartPattern.MatchString(text) {
		return text
	}
	return failureNotificationUnsafePartText
}

// newFailureNotification fills the fields every notification has.
func newFailureNotification(event string, key string, channel string, runID string, specHash string, now time.Time, message string) monitormodels.Notification {
	return monitormodels.Notification{
		SchemaVersion: monitormodels.CurrentNotificationSchemaVersion,
		Key:           key,
		Event:         event,
		Channel:       channel,
		Delivery:      monitormodels.NotificationDeliveryLocalFile,
		RunID:         runID,
		SpecHash:      specHash,
		At:            now.UTC(),
		Message:       message,
	}
}

// authErrorNotification returns the auth_error notification for this run, and false when there is none (R09).
// A run that failed with an auth error gives a run-keyed line; otherwise a tripped auth check gives a date-keyed one.
func authErrorNotification(channel string, outcome deploymodels.RunOutcome, report *monitormodels.MonitorReport, now time.Time) (monitormodels.Notification, bool) {
	specHash := ""
	if report != nil {
		specHash = report.SpecHash
	}
	if IsAuthFailureErrorCode(outcome.ErrorCode) {
		message := fmt.Sprintf(authErrorRunMessageTemplate, safeMessagePart(outcome.RunID), safeMessagePart(outcome.ErrorCode))
		key := monitormodels.NotificationEventAuthError + notificationKeySeparator + outcome.RunID
		return newFailureNotification(monitormodels.NotificationEventAuthError, key, channel, outcome.RunID, specHash, now, message), true
	}
	if !authCheckTripped(report) {
		return monitormodels.Notification{}, false
	}
	today := now.UTC().Format(failureNotificationDateLayout)
	key := monitormodels.NotificationEventAuthError + notificationKeySeparator + today
	message := fmt.Sprintf(authErrorReportMessageTemplate, today)
	return newFailureNotification(monitormodels.NotificationEventAuthError, key, channel, outcome.RunID, specHash, now, message), true
}

// authCheckTripped reports whether the report's check named auth has status tripped.
func authCheckTripped(report *monitormodels.MonitorReport) bool {
	if report == nil {
		return false
	}
	for _, check := range report.Checks {
		if check.Name == monitormodels.MonitorCheckAuth && check.Status == monitormodels.MonitorStatusTripped {
			return true
		}
	}
	return false
}

// finalRunStatuses keeps the last index line of each run id, drops runs that are not finished, and orders the rest
// by start time (equal times keep file order) (R10).
func finalRunStatuses(entries []deploymodels.RunIndexEntry) []deploymodels.RunIndexEntry {
	lastPosition := map[string]int{}
	for position, entry := range entries {
		lastPosition[entry.RunID] = position
	}

	finished := []deploymodels.RunIndexEntry{}
	for position, entry := range entries {
		if lastPosition[entry.RunID] != position {
			continue
		}
		if entry.Status == deploymodels.RunStatusSucceeded || entry.Status == deploymodels.RunStatusFailed {
			finished = append(finished, entry)
		}
	}
	sort.SliceStable(finished, func(left int, right int) bool {
		return finished[left].StartedAt.Before(finished[right].StartedAt)
	})
	return finished
}

// trailingFailureStreak returns the newest unbroken run of failed runs, oldest first.
func trailingFailureStreak(finishedRuns []deploymodels.RunIndexEntry) []deploymodels.RunIndexEntry {
	streakStart := len(finishedRuns)
	for streakStart > 0 && finishedRuns[streakStart-1].Status == deploymodels.RunStatusFailed {
		streakStart--
	}
	return finishedRuns[streakStart:]
}

// consecutiveFailureNotification returns the 3_consecutive_failures notification, and false when the newest three
// finished runs are not all failed (R10). The key holds the first run of the streak, so a streak notifies once.
func consecutiveFailureNotification(channel string, entries []deploymodels.RunIndexEntry, report *monitormodels.MonitorReport, now time.Time) (monitormodels.Notification, bool) {
	streak := trailingFailureStreak(finalRunStatuses(entries))
	if len(streak) < consecutiveFailuresNeeded {
		return monitormodels.Notification{}, false
	}
	specHash := ""
	if report != nil {
		specHash = report.SpecHash
	}
	firstRunID := streak[0].RunID
	key := monitormodels.NotificationEventConsecutiveFailures + notificationKeySeparator + firstRunID
	latestRunID := streak[len(streak)-1].RunID
	message := fmt.Sprintf(consecutiveFailuresTemplate, len(streak), safeMessagePart(firstRunID), safeMessagePart(latestRunID))
	return newFailureNotification(monitormodels.NotificationEventConsecutiveFailures, key, channel, latestRunID, specHash, now, message), true
}

// noticeAlreadyRecorded reports whether a notification with this key is already in the file.
func noticeAlreadyRecorded(recorded []monitormodels.Notification, key string) bool {
	for _, notification := range recorded {
		if notification.Key == key {
			return true
		}
	}
	return false
}

// wrapNotificationListError keeps a corrupt-log error as it is and wraps any other read failure.
func wrapNotificationListError(err error) error {
	var corruptError *monitorerrors.ErrNotificationLogCorrupt
	if errors.As(err, &corruptError) {
		return err
	}
	return monitorerrors.NewErrLoadingFailureNotificationInput(notificationsArtifactName, err)
}

// guardFailureNotificationIntentVersion refuses an intent written in a file format this Forge does not read.
func guardFailureNotificationIntentVersion(intent *intakemodels.IntentContract) error {
	if intent.SchemaVersion == intakemodels.CurrentIntentSchemaVersion {
		return nil
	}
	versionError := monitorerrors.NewErrUnsupportedIntentVersion(intent.SchemaVersion, intakemodels.CurrentIntentSchemaVersion)
	return monitorerrors.NewErrLoadingFailureNotificationInput(failureNotificationIntentArtifactName, versionError)
}
