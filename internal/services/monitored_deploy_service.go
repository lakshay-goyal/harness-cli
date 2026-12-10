package services

import (
	"context"
	"errors"
	"log/slog"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// Log lines of the post-run step.
const (
	postRunCancelledLog     = "post-run monitors skipped: context cancelled"
	postRunMonitorFailedLog = "post-run monitor check failed"
	postRunNotifyFailedLog  = "post-run failure notification failed"
	postRunStepFinishedLog  = "post-run step finished"
	postRunUnknownErrorCode = "unknown"
)

type monitoredDeployService struct {
	inner                      DeployService
	monitorService             MonitorService
	failureNotificationService FailureNotificationService
	logger                     *slog.Logger
}

// NewMonitoredDeployService returns a DeployService that runs the monitors and the failure policy after each
// StartRun or DecideRun that ends a run.
func NewMonitoredDeployService(inner DeployService, monitorService MonitorService,
	failureNotificationService FailureNotificationService, logger *slog.Logger) (DeployService, error) {
	if inner == nil {
		return nil, apperrors.NewErrPostRunMonitorsMisconfigured("inner")
	}
	if monitorService == nil {
		return nil, apperrors.NewErrPostRunMonitorsMisconfigured("monitorService")
	}
	if failureNotificationService == nil {
		return nil, apperrors.NewErrPostRunMonitorsMisconfigured("failureNotificationService")
	}
	if logger == nil {
		return nil, apperrors.NewErrPostRunMonitorsMisconfigured("logger")
	}
	return &monitoredDeployService{
		inner:                      inner,
		monitorService:             monitorService,
		failureNotificationService: failureNotificationService,
		logger:                     logger,
	}, nil
}

// Deploy passes straight to the inner service (R01).
func (service *monitoredDeployService) Deploy(ctx context.Context, target string) (*models.Deployment, error) {
	return service.inner.Deploy(ctx, target)
}

// Undeploy passes straight to the inner service (R01).
func (service *monitoredDeployService) Undeploy(ctx context.Context) (*models.Deployment, error) {
	return service.inner.Undeploy(ctx)
}

// StartRun runs the inner service first, then the post-run step. The inner result is returned unchanged (R02).
func (service *monitoredDeployService) StartRun(ctx context.Context, scheduled bool) (models.RunOutcome, error) {
	outcome, err := service.inner.StartRun(ctx, scheduled)
	service.runPostRunStep(ctx, outcome)
	return outcome, err
}

// DecideRun runs the inner service first, then the post-run step. The inner result is returned unchanged (R02).
func (service *monitoredDeployService) DecideRun(ctx context.Context, decision models.ApprovalDecision) (models.RunOutcome, error) {
	outcome, err := service.inner.DecideRun(ctx, decision)
	service.runPostRunStep(ctx, outcome)
	return outcome, err
}

// runPostRunStep checks the monitors and applies the failure policy after a run ended. It returns nothing:
// a problem here is logged and never changes the run's result (D04).
func (service *monitoredDeployService) runPostRunStep(ctx context.Context, outcome models.RunOutcome) {
	// 1. Only a run that reached a final state is checked.
	if !shouldMonitorOutcome(outcome) {
		return
	}
	if ctx.Err() != nil {
		service.logger.Info(postRunCancelledLog)
		return
	}

	// 2. Run the monitors. A tripped monitor still gives a report.
	report := service.checkMonitors(ctx)

	// 3. Apply the failure policy.
	result, err := service.failureNotificationService.NotifyAfterRun(ctx, FailureNotificationRequest{Outcome: outcome, Report: report})
	if err != nil {
		service.logger.Warn(postRunNotifyFailedLog, slog.String("error_code", postRunErrorCode(err)), slog.String("error", err.Error()))
	}

	// 4. One summary line.
	service.logger.Debug(postRunStepFinishedLog,
		slog.String("run_id", outcome.RunID),
		slog.Int("notifications_recorded", len(result.Recorded)),
		slog.Bool("report_used", report != nil))
}

// checkMonitors calls CheckMonitors once. It returns nil when there is no usable report; a tripped monitor is
// not a failure here (R05).
func (service *monitoredDeployService) checkMonitors(ctx context.Context) *models.MonitorReport {
	report, err := service.monitorService.CheckMonitors(ctx)
	var trippedError *apperrors.ErrMonitorTripped
	if err != nil && !errors.As(err, &trippedError) {
		service.logger.Warn(postRunMonitorFailedLog, slog.String("error_code", postRunErrorCode(err)), slog.String("error", err.Error()))
		return nil
	}
	if len(report.Checks) == 0 {
		return nil
	}
	return &report
}

// shouldMonitorOutcome is true for a run with an id that ended succeeded or failed (R03).
func shouldMonitorOutcome(outcome models.RunOutcome) bool {
	if outcome.RunID == "" {
		return false
	}
	return outcome.Status == models.RunStatusSucceeded || outcome.Status == models.RunStatusFailed
}

// postRunErrorCode returns the error's short code, or "unknown" when it has none.
func postRunErrorCode(err error) string {
	var errorCoder apperrors.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return postRunUnknownErrorCode
}
