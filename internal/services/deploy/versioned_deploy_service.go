package deploy

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/verifyrepositories"
)

// Log lines of the first-version step.
const (
	FirstVersionRecordFailedLog  = "recording the first version failed; the run that passes the canary tries again"
	FirstVersionPromoteFailedLog = "making the first version live failed; the next run tries again"
	firstVersionReportFolder     = "reports"
)

// versionedDeployService keeps the S56 version store in step with the first deploy (S61 Q02): the first
// deploy records v1.0.0 and the run that passes its canary makes it live. Every later version is recorded
// and promoted by the update flow (S63), so this decorator never touches a store that already has a live version.
type versionedDeployService struct {
	inner            DeployService
	versionService   VersionService
	reportRepository verifyrepositories.ReportRepository
	logger           *slog.Logger
}

// NewVersionedDeployService returns a DeployService that records and promotes the first workflow version.
// reportRepository works on the FORGE_DIR store, where verify saves its reports.
func NewVersionedDeployService(inner DeployService, versionService VersionService,
	reportRepository verifyrepositories.ReportRepository, logger *slog.Logger) DeployService {
	return &versionedDeployService{inner: inner, versionService: versionService, reportRepository: reportRepository, logger: logger}
}

// Deploy deploys as usual, then records v1.0.0 when the store has no version yet.
func (service *versionedDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	// 1. Deploy as usual.
	deployment, err := service.inner.Deploy(ctx, target)
	if err != nil {
		return nil, err
	}

	// 2. Record the first version from the verify report deploy was allowed on. The scheduler entry is already
	//    installed, so a failure here is logged and does not undo the deploy; the canary pass records it instead.
	if err := service.recordFirstVersion(); err != nil {
		service.logger.Error(FirstVersionRecordFailedLog, "error", err)
	}
	return deployment, nil
}

// recordFirstVersion records v1.0.0 when the version store is still empty.
func (service *versionedDeployService) recordFirstVersion() error {
	history, err := service.versionService.History()
	if err != nil {
		return err
	}
	_, err = service.recordFirstVersionWhenStoreIsEmpty(history)
	return err
}

// Undeploy goes straight to the inner service.
func (service *versionedDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	return service.inner.Undeploy(ctx)
}

// StartRun runs as usual, then makes the first version live once the canary has passed.
func (service *versionedDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	outcome, err := service.inner.StartRun(ctx, scheduled)
	if err != nil {
		return outcome, err
	}
	service.promoteFirstVersionAfterCanary(outcome)
	return outcome, nil
}

// DecideRun decides as usual, then makes the first version live once the canary has passed.
func (service *versionedDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	outcome, err := service.inner.DecideRun(ctx, decision)
	if err != nil {
		return outcome, err
	}
	service.promoteFirstVersionAfterCanary(outcome)
	return outcome, nil
}

// promoteFirstVersionAfterCanary makes the newest recorded version live when the deployment is live and no
// version is live yet. It is a post-run step like the monitors (S81 D04): a failure is logged and never changes
// the run's result, and the next run of the live deployment tries again.
func (service *versionedDeployService) promoteFirstVersionAfterCanary(outcome deploymodels.RunOutcome) {
	if outcome.DeploymentStatus != deploymodels.DeploymentStatusLive {
		return
	}
	if err := service.promoteFirstVersion(outcome); err != nil {
		service.logger.Error(FirstVersionPromoteFailedLog, "error", err)
	}
}

// promoteFirstVersion records v1.0.0 when deploy could not, then promotes the newest candidate with the
// canary evidence of the run. A store that already has a live version is left to the update flow.
func (service *versionedDeployService) promoteFirstVersion(outcome deploymodels.RunOutcome) error {
	history, err := service.versionService.History()
	if err != nil {
		return err
	}
	if history.LiveVersion != "" {
		return nil
	}
	candidateVersion, err := service.recordFirstVersionWhenStoreIsEmpty(history)
	if err != nil {
		return err
	}
	if candidateVersion == "" {
		candidateVersion = newestCandidateVersion(history)
	}
	if candidateVersion == "" {
		return nil
	}
	_, err = service.versionService.Promote(PromoteRequest{
		Version: candidateVersion,
		Evidence: deploymodels.PromotionEvidence{
			CanaryRunsRequired:  outcome.CanaryRunsRequired,
			CanaryRunsSucceeded: outcome.GoodCanaryRuns,
		},
	})
	return err
}

// recordFirstVersionWhenStoreIsEmpty records v1.0.0 (bump and trigger "initial") from the newest verify report
// and returns its number. A store that already has a version gives "" and records nothing.
func (service *versionedDeployService) recordFirstVersionWhenStoreIsEmpty(history deploymodels.VersionHistory) (string, error) {
	if len(history.Entries) > 0 {
		return "", nil
	}
	reportPath, err := service.latestReportPath()
	if err != nil {
		return "", err
	}
	meta, err := service.versionService.RecordVersion(RecordVersionRequest{
		SpecPath:   designmodels.DefaultSpecPath,
		ReportPath: reportPath,
		Bump:       deploymodels.WorkflowVersionBumpInitial,
		Trigger:    deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerInitial},
	})
	if err != nil {
		return "", err
	}
	return meta.Version, nil
}

// latestReportPath returns the path of the newest verify report as a typed error on failure.
func (service *versionedDeployService) latestReportPath() (string, error) {
	reportPath, err := service.reportRepository.FindLatestReportPath()
	if errors.Is(err, fs.ErrNotExist) {
		return "", monitorerrors.NewErrReportNotFound(firstVersionReportFolder)
	}
	if err != nil {
		return "", monitorerrors.NewErrLoadingReport(firstVersionReportFolder, err)
	}
	return reportPath, nil
}

// newestCandidateVersion returns the newest finished version that was never live, or "" when there is none.
func newestCandidateVersion(history deploymodels.VersionHistory) string {
	for _, entry := range history.Entries {
		if entry.Status == deploymodels.VersionStatusCandidate {
			return entry.Version
		}
	}
	return ""
}
