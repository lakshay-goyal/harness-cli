package monitor

import (
	"context"
	"log/slog"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/monitorrepositories"
)

// maxUnseenNotificationsShown is how many notifications one command call shows (R20).
const maxUnseenNotificationsShown = 20

// MaxUnseenNotificationsShown is the same limit under an exported name: the runs and monitor commands need it to
// say "more to come".
const MaxUnseenNotificationsShown = maxUnseenNotificationsShown

// Log lines of the unseen-notifications query.
const (
	seenMarkerBrokenLog   = "notifications_seen.json could not be used; showing every notification"
	seenMarkerTooLargeLog = "notifications_seen.json counts more lines than the notifications file has; resetting it"
	seenMarkerNotSavedLog = "could not save notifications_seen.json"
)

// FailureNotificationQueryService hands the notifications the user has not seen yet to the commands.
type FailureNotificationQueryService interface {
	// TakeUnseenNotifications returns up to 20 unseen notifications in file order and marks them seen (R20-R22).
	TakeUnseenNotifications(ctx context.Context) ([]monitormodels.Notification, error)
}

type failureNotificationQueryService struct {
	notificationRepository monitorrepositories.NotificationRepository
	logger                 *slog.Logger
}

// NewFailureNotificationQueryService builds the service, or returns ErrPostRunMonitorsMisconfigured (R27).
func NewFailureNotificationQueryService(notificationRepository monitorrepositories.NotificationRepository, logger *slog.Logger) (FailureNotificationQueryService, error) {
	if notificationRepository == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("notificationRepository")
	}
	if logger == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("logger")
	}
	return &failureNotificationQueryService{notificationRepository: notificationRepository, logger: logger}, nil
}

// TakeUnseenNotifications is the feature: list the notifications, cut off the ones already seen, and save the new
// seen count.
func (service *failureNotificationQueryService) TakeUnseenNotifications(ctx context.Context) ([]monitormodels.Notification, error) {
	// 1. List the notifications file. A failure here saves nothing.
	allNotifications, err := service.notificationRepository.ListNotifications()
	if err != nil {
		return nil, wrapNotificationListError(err)
	}

	// 2. Read the seen count. A damaged marker counts as 0 and is rewritten below.
	seenCount, markerIsBroken := service.loadSeenCount()
	if seenCount > len(allNotifications) {
		service.logger.Warn(seenMarkerTooLargeLog, "seen_count", seenCount, "lines", len(allNotifications))
		seenCount, markerIsBroken = len(allNotifications), true
	}

	// 3. Take the unseen ones (at most 20).
	unseenNotifications := unseenAfter(allNotifications, seenCount)
	if len(unseenNotifications) == 0 && !markerIsBroken {
		return unseenNotifications, nil
	}

	// 4. Save the new count. If that fails the user still gets the notifications.
	err = service.notificationRepository.SaveSeenCount(seenCount + len(unseenNotifications))
	if err != nil {
		service.logger.Warn(seenMarkerNotSavedLog, "error", err.Error())
		return unseenNotifications, monitorerrors.NewErrSavingNotificationSeen(err)
	}
	return unseenNotifications, nil
}

// loadSeenCount reads the marker. When it cannot be used it logs a Warn and returns 0 with broken set (R21).
func (service *failureNotificationQueryService) loadSeenCount() (int, bool) {
	seenCount, err := service.notificationRepository.FindSeenCount()
	if err != nil {
		service.logger.Warn(seenMarkerBrokenLog, "error", err.Error())
		return 0, true
	}
	return seenCount, false
}

// unseenAfter returns the notifications after the first seenCount ones, at most maxUnseenNotificationsShown.
// The result is never nil.
func unseenAfter(notifications []monitormodels.Notification, seenCount int) []monitormodels.Notification {
	if seenCount >= len(notifications) {
		return []monitormodels.Notification{}
	}
	end := seenCount + maxUnseenNotificationsShown
	if end > len(notifications) {
		end = len(notifications)
	}
	return notifications[seenCount:end]
}
