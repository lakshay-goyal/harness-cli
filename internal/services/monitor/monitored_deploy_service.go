package monitor

import (
	"context"
	"errors"
	"log/slog"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/services/deploy"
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
	inner                      deploy.DeployService
	monitorService             MonitorService
	failureNotificationService FailureNotificationService
	logger                     *slog.Logger
}

// NewMonitoredDeployService returns a DeployService that runs the monitors and the failure policy after each
// StartRun or DecideRun that ends a run.
func NewMonitoredDeployService(inner deploy.DeployService, monitorService MonitorService,
	failureNotificationService FailureNotificationService, logger *slog.Logger) (deploy.DeployService, error) {
	if inner == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("inner")
	}
	if monitorService == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("monitorService")
	}
	if failureNotificationService == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("failureNotificationService")
	}
	if logger == nil {
		return nil, monitorerrors.NewErrPostRunMonitorsMisconfigured("logger")
	}
	return &monitoredDeployService{
		inner:                      inner,
		monitorService:             monitorService,
		failureNotificationService: failureNotificationService,
		logger:                     logger,
	}, nil
}

// Deploy passes straight to the inner service (R01).
func (service *monitoredDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	return service.inner.Deploy(ctx, target)
}

// Undeploy passes straight to the inner service (R01).
func (service *monitoredDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	return service.inner.Undeploy(ctx)
}

// StartRun runs the inner service first, then the post-run step. The inner result is returned unchanged (R02).
func (service *monitoredDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	outcome, err := service.inner.StartRun(ctx, scheduled)
	service.runPostRunStep(ctx, outcome)
	return outcome, err
}

// DecideRun runs the inner service first, then the post-run step. The inner result is returned unchanged (R02).
func (service *monitoredDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	outcome, err := service.inner.DecideRun(ctx, decision)
	service.runPostRunStep(ctx, outcome)
	return outcome, err
}

// runPostRunStep checks the monitors and applies the failure policy after a run ended. It returns nothing:
// a problem here is logged and never changes the run's result (D04).
func (service *monitoredDeployService) runPostRunStep(ctx context.Context, outcome deploymodels.RunOutcome) {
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
		service.logger.Warn(postRunNotifyFailedLog, "error_code", postRunErrorCode(err), "error", err.Error())
	}

	// 4. One summary line.
	service.logger.Debug(postRunStepFinishedLog,
		"run_id", outcome.RunID,
		"notifications_recorded", len(result.Recorded),
		"report_used", report != nil)
}

// checkMonitors calls CheckMonitors once. It returns nil when there is no usable report; a tripped monitor is
// not a failure here (R05).
func (service *monitoredDeployService) checkMonitors(ctx context.Context) *monitormodels.MonitorReport {
	report, err := service.monitorService.CheckMonitors(ctx)
	var trippedError *monitorerrors.ErrMonitorTripped
	if err != nil && !errors.As(err, &trippedError) {
		service.logger.Warn(postRunMonitorFailedLog, "error_code", postRunErrorCode(err), "error", err.Error())
		return nil
	}
	if len(report.Checks) == 0 {
		return nil
	}
	return &report
}

// shouldMonitorOutcome is true for a run with an id that ended succeeded or failed (R03).
func shouldMonitorOutcome(outcome deploymodels.RunOutcome) bool {
	if outcome.RunID == "" {
		return false
	}
	return outcome.Status == deploymodels.RunStatusSucceeded || outcome.Status == deploymodels.RunStatusFailed
}

// postRunErrorCode returns the error's short code, or "unknown" when it has none.
func postRunErrorCode(err error) string {
	var errorCoder sharederrors.ErrorCoder
	if errors.As(err, &errorCoder) {
		return errorCoder.ErrorCode()
	}
	return postRunUnknownErrorCode
}
