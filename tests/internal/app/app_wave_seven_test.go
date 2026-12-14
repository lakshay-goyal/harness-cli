package app_test

import (
	"errors"
	"testing"

	app "harness_cli/internal/app"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/monitor"
)

// waveSevenFailingRenderService is a ReportRenderService whose render always fails with a known error.
type waveSevenFailingRenderService struct {
	renderError error
}

// RenderHTML is not used by the page writer.
func (stub waveSevenFailingRenderService) RenderHTML(report *verifymodels.VerifyReport) ([]byte, error) {
	return nil, stub.renderError
}

// RenderReportFile returns the known error.
func (stub waveSevenFailingRenderService) RenderReportFile(options monitor.ReportRenderOptions) (monitor.RenderedReportFile, error) {
	return monitor.RenderedReportFile{}, stub.renderError
}

// S61 F08 (R03): the page writer returns the render error unchanged.
func TestReportPageWriterReturnsTheRenderErrorUnchanged(t *testing.T) {
	renderError := errors.New("render failed")
	writer := app.ReportPageWriter{RenderService: waveSevenFailingRenderService{renderError: renderError}}

	pagePath, err := writer.WriteHTMLReport(&verifymodels.VerifyReport{})

	if !errors.Is(err, renderError) || pagePath != "" {
		t.Errorf("expected the render error and no path, got %q and %v", pagePath, err)
	}
}
