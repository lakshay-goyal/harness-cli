package deploymappers

import (
	"time"
	"unicode"

	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
)

// ToDeploymentDTO shows a deployment; times are RFC 3339 UTC and a missing live time is "".
func ToDeploymentDTO(deployment *deploymodels.Deployment) deploydtos.DeploymentDTO {
	return deploydtos.DeploymentDTO{
		EntryID:            deployment.EntryID,
		Scheduler:          deployment.Scheduler,
		Status:             deployment.Status,
		Autonomy:           deployment.Autonomy,
		Schedule:           deployment.Schedule,
		TimeZone:           deployment.TimeZone,
		ScheduleMode:       deployment.ScheduleMode,
		InstalledSchedule:  deployment.InstalledSchedule,
		GoodCanaryRuns:     deployment.GoodCanaryRuns,
		CanaryRunsRequired: deployment.CanaryRunsRequired,
		RequiredSecrets:    append([]string{}, deployment.RequiredSecrets...),
		DeployedAt:         deployTimeText(deployment.DeployedAt),
		LiveAt:             deployOptionalTimeText(deployment.LiveAt),
	}
}

// ToRunOutcomeDTO shows what one run start, approve or reject did.
func ToRunOutcomeDTO(outcome deploymodels.RunOutcome) deploydtos.RunOutcomeDTO {
	return deploydtos.RunOutcomeDTO{
		RunID:              outcome.RunID,
		Status:             outcome.Status,
		Trigger:            outcome.Trigger,
		FailedNode:         outcome.FailedNode,
		ErrorCode:          outcome.ErrorCode,
		Reason:             outcome.Reason,
		DeploymentStatus:   outcome.DeploymentStatus,
		Canary:             outcome.Canary,
		AutoApproved:       outcome.AutoApproved,
		GoodCanaryRuns:     outcome.GoodCanaryRuns,
		CanaryRunsRequired: outcome.CanaryRunsRequired,
		Warning:            outcome.Warning,
	}
}

// ToRunListDTO shows run index entries as rows; no entries give an empty list.
func ToRunListDTO(entries []deploymodels.RunIndexEntry) deploydtos.RunListDTO {
	return deploydtos.RunListDTO{Runs: toRunRowDTOs(entries)}
}

// ToRunLogDTO shows everything `forge logs` found about one run.
func ToRunLogDTO(runLog *deploymodels.RunLog) deploydtos.RunLogDTO {
	logDTO := deploydtos.RunLogDTO{RunID: runLog.RunID, Entries: toRunRowDTOs(runLog.Entries), Spans: []deploydtos.SpanDTO{}, Output: runLog.Output}
	if runLog.Record != nil {
		logDTO.Version = runLog.Record.Version
		logDTO.SpecHash = runLog.Record.SpecHash
		logDTO.Mode = runLog.Record.Mode
	}
	for _, span := range runLog.Spans {
		logDTO.Spans = append(logDTO.Spans, deploydtos.SpanDTO{
			NodeID:     span.NodeID,
			Status:     span.Status,
			ErrorCode:  span.ErrorCode,
			LatencyMS:  span.LatencyMS,
			CostUSD:    span.CostUSD,
			CostSource: span.CostSource,
			Tokens:     span.Tokens,
			Output:     span.Output,
		})
	}
	return logDTO
}

// ToApprovalListDTO shows pending approvals; their times are RFC 3339 seconds in UTC.
func ToApprovalListDTO(pending []deploymodels.PendingApproval) deploydtos.ApprovalListDTO {
	listDTO := deploydtos.ApprovalListDTO{Approvals: []deploydtos.ApprovalRowDTO{}}
	for _, pendingApproval := range pending {
		listDTO.Approvals = append(listDTO.Approvals, deploydtos.ApprovalRowDTO{
			RunID:       pendingApproval.RunID,
			NodeID:      pendingApproval.Entry.NodeID,
			Channel:     pendingApproval.Entry.Channel,
			Summary:     pendingApproval.Entry.Summary,
			RequestedAt: approvalTimeText(pendingApproval.Entry.RequestedAt),
			TimeoutAt:   approvalTimeText(pendingApproval.Entry.TimeoutAt),
			Payload:     pendingApproval.Entry.Payload,
			Expired:     pendingApproval.Expired,
		})
	}
	return listDTO
}

// toRunRowDTOs turns index entries into rows.
func toRunRowDTOs(entries []deploymodels.RunIndexEntry) []deploydtos.RunRowDTO {
	rows := []deploydtos.RunRowDTO{}
	for _, entry := range entries {
		refusedReason := ""
		if entry.Status == deploymodels.RunStatusRefused {
			refusedReason = entry.Reason
		}
		rows = append(rows, deploydtos.RunRowDTO{
			Reason:     refusedReason,
			RunID:      entry.RunID,
			Status:     entry.Status,
			Trigger:    entry.Trigger,
			StartedAt:  deployTimeText(entry.StartedAt),
			FinishedAt: deployOptionalTimeText(entry.FinishedAt),
			ErrorCode:  entry.ErrorCode,
			Canary:     entry.Canary,
		})
	}
	return rows
}

// deployTimeText is an RFC 3339 UTC time, or "" for the zero time.
func deployTimeText(moment time.Time) string {
	if moment.IsZero() {
		return ""
	}
	return moment.UTC().Format(time.RFC3339)
}

// deployOptionalTimeText is an RFC 3339 UTC time, or "" for nil.
func deployOptionalTimeText(moment *time.Time) string {
	if moment == nil {
		return ""
	}
	return deployTimeText(*moment)
}

// approvalTimeText rewrites an approval file time (with milliseconds) as RFC 3339 seconds in UTC. Text that is not a
// time stays as it is.
func approvalTimeText(text string) string {
	moment, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return text
	}
	return deployTimeText(moment)
}

// notificationControlCharacterReplacement is shown in place of a control character in a notification's text.
const notificationControlCharacterReplacement = ' '

// ToNotificationDTOs maps notifications in order; nil gives an empty slice. Control characters in the message and
// the channel become spaces, because the channel is the user's own text (R28).
func ToNotificationDTOs(notifications []monitormodels.Notification) []deploydtos.NotificationDTO {
	notificationDTOs := []deploydtos.NotificationDTO{}
	for _, notification := range notifications {
		notificationDTOs = append(notificationDTOs, deploydtos.NotificationDTO{
			Key:      notification.Key,
			Event:    notification.Event,
			Channel:  replaceControlCharacters(notification.Channel),
			Delivery: notification.Delivery,
			RunID:    notification.RunID,
			At:       notification.At.UTC().Format(time.RFC3339),
			Message:  replaceControlCharacters(notification.Message),
		})
	}
	return notificationDTOs
}

// replaceControlCharacters turns every control character into a space.
func replaceControlCharacters(text string) string {
	cleaned := []rune{}
	for _, character := range text {
		if unicode.IsControl(character) {
			character = notificationControlCharacterReplacement
		}
		cleaned = append(cleaned, character)
	}
	return string(cleaned)
}
