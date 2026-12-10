package monitordtos

import "harness_cli/internal/dtos/deploydtos"

// MonitorReportDTO is what `forge monitor` shows: the five checks, the new regression fixtures and the alerts.
type MonitorReportDTO struct {
	SpecHash              string                       `json:"spec_hash"`
	DeploymentStatus      string                       `json:"deployment_status"`
	CheckedAt             string                       `json:"checked_at"` // RFC 3339 UTC
	RunsSinceDeploy       int                          `json:"runs_since_deploy"`
	Checks                []MonitorCheckDTO            `json:"checks"`
	NewRegressionFixtures []string                     `json:"new_regression_fixtures"`
	AlertsWritten         int                          `json:"alerts_written"`
	Notes                 []string                     `json:"notes"`
	Tripped               bool                         `json:"tripped"`
	Notifications         []deploydtos.NotificationDTO `json:"notifications,omitempty"` // only when some are unseen (S81)
}

// MonitorCheckDTO is one monitor check as `forge monitor` shows it.
type MonitorCheckDTO struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	Value     string `json:"value"`
	Threshold string `json:"threshold"`
	Message   string `json:"message"`
	Source    string `json:"source"`
}
