package monitorcommands

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/mappers/deploymappers"
	"harness_cli/internal/services/monitor"
	"harness_cli/internal/types"
)

// takeUnseenNotificationDTOs asks the notification service once for the unseen notifications. A failure is a
// `warning:` line on the error output and never changes the exit code (R25). A nil service asks for nothing.
func takeUnseenNotificationDTOs(command *cobra.Command, notificationQueryService types.FailureNotificationQueryService) []deploydtos.NotificationDTO {
	if notificationQueryService == nil {
		return nil
	}
	notifications, err := notificationQueryService.TakeUnseenNotifications(command.Context())
	if err != nil {
		fmt.Fprintf(command.ErrOrStderr(), "warning: %v\n", err)
	}
	return deploymappers.ToNotificationDTOs(notifications)
}

// printNotificationBlock prints the "Notifications (n new):" block, or nothing when there are none (§4.6).
func printNotificationBlock(output io.Writer, notificationDTOs []deploydtos.NotificationDTO) {
	if len(notificationDTOs) == 0 {
		return
	}
	countText := fmt.Sprintf("%d new", len(notificationDTOs))
	if len(notificationDTOs) >= monitor.MaxUnseenNotificationsShown {
		countText += ", more to come"
	}
	fmt.Fprintf(output, "Notifications (%s):\n", countText)
	for _, notificationDTO := range notificationDTOs {
		fmt.Fprintf(output, "  %s  %s (%s)  %s\n", notificationDTO.At, notificationDTO.Event, notificationDTO.Channel, notificationDTO.Message)
	}
}
