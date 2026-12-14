package monitor

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

type failureNotificationService struct {
	intentRepository       types.IntentRepository
	runRepository          types.RunRepository
	notificationRepository types.NotificationRepository
	clock                  func() time.Time
	logger                 *slog.Logger
}

// NewFailureNotificationService builds the service, or returns ErrPostRunMonitorsMisconfigured (R17).
func NewFailureNotificationService(dependencies types.FailureNotificationDependencies) (types.FailureNotificationService, error) {
	if dependencies.IntentRepository == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("IntentRepository")
	}
	if dependencies.RunRepository == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("RunRepository")
	}
	if dependencies.NotificationRepository == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("NotificationRepository")
	}
	if dependencies.Clock == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("Clock")
	}
	if dependencies.Logger == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured(shared.DependencyNameLogger)
	}
	return &failureNotificationService{
		intentRepository:       dependencies.IntentRepository,
		runRepository:          dependencies.RunRepository,
		notificationRepository: dependencies.NotificationRepository,
		clock:                  dependencies.Clock,
		logger:                 dependencies.Logger,
	}, nil
}

// NotifyAfterRun is the feature: read the failure policy, work out which events happened, and append the new ones.
func (service *failureNotificationService) NotifyAfterRun(ctx context.Context, request types.FailureNotificationRequest) (types.FailureNotificationResult, error) {
	// 1. Load the intent. Without one there is no policy, which is not an error.
	intent, err := service.intentRepository.FindIntent()
	if errors.Is(err, fs.ErrNotExist) {
		service.logger.Info(failureNotificationMissingIntentLog)
		return types.FailureNotificationResult{}, nil
	}
	if err != nil {
		return types.FailureNotificationResult{}, monitorerrors.NewErrLoadingFailureNotificationInput(failureNotificationIntentArtifactName, err)
	}
	if err := guardFailureNotificationIntentVersion(intent); err != nil {
		return types.FailureNotificationResult{}, err
	}

	// 2. Work out the notifications the policy asks for, in event order.
	wanted, err := service.buildNotifications(intent.FailurePolicy, request)
	if err != nil {
		return types.FailureNotificationResult{}, err
	}
	if len(wanted) == 0 {
		return types.FailureNotificationResult{}, nil
	}

	// 3. Read the notifications file once and drop the keys that are already there.
	recorded, err := service.notificationRepository.ListNotifications()
	if err != nil {
		return types.FailureNotificationResult{}, wrapNotificationListError(err)
	}

	// 4. Append each new notification, in order, and log it.
	return service.appendNewNotifications(wanted, recorded)
}

// buildNotifications goes through the policy's events in order, handling each distinct name once.
func (service *failureNotificationService) buildNotifications(policy intakemodels.FailurePolicy, request types.FailureNotificationRequest) ([]monitormodels.Notification, error) {
	wanted := []monitormodels.Notification{}
	handledEvents := map[string]bool{}
	for _, event := range policy.On {
		if handledEvents[event] {
			continue
		}
		handledEvents[event] = true

		notification, found, err := service.buildNotificationForEvent(event, policy.Notify, request)
		if err != nil {
			return nil, err
		}
		if found {
			wanted = append(wanted, notification)
		}
	}
	return wanted, nil
}

// buildNotificationForEvent builds the notification of one event; found is false when the event did not happen.
func (service *failureNotificationService) buildNotificationForEvent(event string, channel string, request types.FailureNotificationRequest) (monitormodels.Notification, bool, error) {
	now := service.clock()
	switch event {
	case monitormodels.NotificationEventAuthError:
		notification, found := authErrorNotification(channel, request.Outcome, request.Report, now)
		return notification, found, nil
	case monitormodels.NotificationEventConsecutiveFailures:
		entries, err := service.runRepository.ListRunIndexEntries()
		if err != nil {
			return monitormodels.Notification{}, false, monitorerrors.NewErrLoadingFailureNotificationInput(failureNotificationRunIndexArtifactName, err)
		}
		notification, found := consecutiveFailureNotification(channel, entries, request.Report, now)
		return notification, found, nil
	default:
		service.logger.Info(failureNotificationUnsupportedLog, "event", event)
		return monitormodels.Notification{}, false, nil
	}
}

// appendNewNotifications writes the notifications whose key is not in the file yet. A failed append stops the
// loop and keeps the lines already written.
func (service *failureNotificationService) appendNewNotifications(wanted []monitormodels.Notification, recorded []monitormodels.Notification) (types.FailureNotificationResult, error) {
	result := types.FailureNotificationResult{Recorded: []monitormodels.Notification{}}
	for _, notification := range wanted {
		if noticeAlreadyRecorded(recorded, notification.Key) {
			continue
		}
		if err := service.notificationRepository.AppendNotification(notification); err != nil {
			return result, monitorerrors.NewErrSavingNotification(err)
		}
		result.Recorded = append(result.Recorded, notification)
		service.logger.Info(failureNotificationRecordedLog,
			"event", notification.Event,
			"run_id", notification.RunID,
			"channel", notification.Channel)
	}
	return result, nil
}
