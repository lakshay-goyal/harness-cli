package monitor

import (
	"context"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// guardedReportRenderService guards the report stage before and after the page is written, and adds the chain of
// saved framework checks. Both `forge report` and the chat's render_report use the same stage check.
type guardedReportRenderService struct {
	inner                  types.ReportRenderService
	frameworkChangeService types.FrameworkChangeService
}

// NewGuardedReportRenderService returns a ReportRenderService whose RenderReportFile is the report stage.
func NewGuardedReportRenderService(inner types.ReportRenderService, frameworkChangeService types.FrameworkChangeService) types.ReportRenderService {
	return &guardedReportRenderService{inner: inner, frameworkChangeService: frameworkChangeService}
}

// RenderHTML passes the page renderer through; the guard belongs to the RenderReportFile stage.
func (service *guardedReportRenderService) RenderHTML(report *verifymodels.VerifyReport) ([]byte, error) {
	return service.inner.RenderHTML(report)
}

// RenderReportFile checks the framework at the start and at the end of the report stage and saves both events.
func (service *guardedReportRenderService) RenderReportFile(options types.ReportRenderOptions) (types.RenderedReportFile, error) {
	if err := intake.GuardStage(context.Background(), service.frameworkChangeService, nil, intake.FrameworkStageReport, intake.FrameworkCheckStart); err != nil {
		return types.RenderedReportFile{}, err
	}
	rendered, err := service.inner.RenderReportFile(options)
	if err != nil {
		return types.RenderedReportFile{}, err
	}
	if err := intake.GuardStage(context.Background(), service.frameworkChangeService, nil, intake.FrameworkStageReport, intake.FrameworkCheckEnd); err != nil {
		return types.RenderedReportFile{}, err
	}
	chainSource, hasChain := service.frameworkChangeService.(intake.FrameworkChainSource)
	if !hasChain {
		return rendered, nil
	}
	chain, err := chainSource.FrameworkChain()
	if err != nil {
		return types.RenderedReportFile{}, err
	}
	rendered.FrameworkChain = chain.Text
	rendered.FrameworkProven = chain.IsDone
	return rendered, nil
}
