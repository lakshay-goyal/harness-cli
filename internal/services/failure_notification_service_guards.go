package services

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// The message templates of the notifications (spec S81 §4.2).
const (
	authErrorRunMessageTemplate    = "credentials stopped working in %s (%s); re-authenticate the connector"
	authErrorReportMessageTemplate = "the auth monitor tripped on %s; re-authenticate the connector"
	consecutiveFailuresTemplate    = "%d production runs in a row failed since %s; latest %s"

	failureNotificationIntentVersionReason = "schema_version %d is not supported (expected %d)"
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
func newFailureNotification(event string, key string, channel string, runID string, specHash string, now time.Time, message string) models.Notification {
	return models.Notification{
		SchemaVersion: models.CurrentNotificationSchemaVersion,
		Key:           key,
		Event:         event,
		Channel:       channel,
		Delivery:      models.NotificationDeliveryLocalFile,
		RunID:         runID,
		SpecHash:      specHash,
		At:            now.UTC(),
		Message:       message,
	}
}

// authErrorNotification returns the auth_error notification for this run, and false when there is none (R09).
// A run that failed with an auth error gives a run-keyed line; otherwise a tripped auth check gives a date-keyed one.
func authErrorNotification(channel string, outcome models.RunOutcome, report *models.MonitorReport, now time.Time) (models.Notification, bool) {
	specHash := ""
	if report != nil {
		specHash = report.SpecHash
	}
	if IsAuthFailureErrorCode(outcome.ErrorCode) {
		message := fmt.Sprintf(authErrorRunMessageTemplate, safeMessagePart(outcome.RunID), safeMessagePart(outcome.ErrorCode))
		key := models.NotificationEventAuthError + notificationKeySeparator + outcome.RunID
		return newFailureNotification(models.NotificationEventAuthError, key, channel, outcome.RunID, specHash, now, message), true
	}
	if !authCheckTripped(report) {
		return models.Notification{}, false
	}
	today := now.UTC().Format(failureNotificationDateLayout)
	key := models.NotificationEventAuthError + notificationKeySeparator + today
	message := fmt.Sprintf(authErrorReportMessageTemplate, today)
	return newFailureNotification(models.NotificationEventAuthError, key, channel, outcome.RunID, specHash, now, message), true
}

// authCheckTripped reports whether the report's check named auth has status tripped.
func authCheckTripped(report *models.MonitorReport) bool {
	if report == nil {
		return false
	}
	for _, check := range report.Checks {
		if check.Name == models.MonitorCheckAuth && check.Status == models.MonitorStatusTripped {
			return true
		}
	}
	return false
}

// finalRunStatuses keeps the last index line of each run id, drops runs that are not finished, and orders the rest
// by start time (equal times keep file order) (R10).
func finalRunStatuses(entries []models.RunIndexEntry) []models.RunIndexEntry {
	lastPosition := map[string]int{}
	for position, entry := range entries {
		lastPosition[entry.RunID] = position
	}

	finished := []models.RunIndexEntry{}
	for position, entry := range entries {
		if lastPosition[entry.RunID] != position {
			continue
		}
		if entry.Status == models.RunStatusSucceeded || entry.Status == models.RunStatusFailed {
			finished = append(finished, entry)
		}
	}
	sort.SliceStable(finished, func(left int, right int) bool {
		return finished[left].StartedAt.Before(finished[right].StartedAt)
	})
	return finished
}

// trailingFailureStreak returns the newest unbroken run of failed runs, oldest first.
func trailingFailureStreak(finishedRuns []models.RunIndexEntry) []models.RunIndexEntry {
	streakStart := len(finishedRuns)
	for streakStart > 0 && finishedRuns[streakStart-1].Status == models.RunStatusFailed {
		streakStart--
	}
	return finishedRuns[streakStart:]
}

// consecutiveFailureNotification returns the 3_consecutive_failures notification, and false when the newest three
// finished runs are not all failed (R10). The key holds the first run of the streak, so a streak notifies once.
func consecutiveFailureNotification(channel string, outcome models.RunOutcome, entries []models.RunIndexEntry, report *models.MonitorReport, now time.Time) (models.Notification, bool) {
	streak := trailingFailureStreak(finalRunStatuses(entries))
	if len(streak) < consecutiveFailuresNeeded {
		return models.Notification{}, false
	}
	specHash := ""
	if report != nil {
		specHash = report.SpecHash
	}
	firstRunID := streak[0].RunID
	key := models.NotificationEventConsecutiveFailures + notificationKeySeparator + firstRunID
	latestRunID := streak[len(streak)-1].RunID
	message := fmt.Sprintf(consecutiveFailuresTemplate, len(streak), safeMessagePart(firstRunID), safeMessagePart(latestRunID))
	return newFailureNotification(models.NotificationEventConsecutiveFailures, key, channel, latestRunID, specHash, now, message), true
}

// noticeAlreadyRecorded reports whether a notification with this key is already in the file.
func noticeAlreadyRecorded(recorded []models.Notification, key string) bool {
	for _, notification := range recorded {
		if notification.Key == key {
			return true
		}
	}
	return false
}

// wrapNotificationListError keeps a corrupt-log error as it is and wraps any other read failure.
func wrapNotificationListError(err error) error {
	var corruptError *apperrors.ErrNotificationLogCorrupt
	if errors.As(err, &corruptError) {
		return err
	}
	return apperrors.NewErrLoadingFailureNotificationInput(notificationsArtifactName, err)
}

// guardIntentVersionIsKnown refuses an intent written in a file format this Forge does not read.
func guardIntentVersionIsKnown(intent *models.IntentContract) error {
	if intent.SchemaVersion == models.CurrentIntentSchemaVersion {
		return nil
	}
	reason := errors.New(fmt.Sprintf(failureNotificationIntentVersionReason, intent.SchemaVersion, models.CurrentIntentSchemaVersion))
	return apperrors.NewErrLoadingFailureNotificationInput(failureNotificationIntentArtifactName, reason)
}
