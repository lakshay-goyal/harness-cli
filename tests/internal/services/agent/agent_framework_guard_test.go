package agent_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/testutil"
)

// countingReportService is a report renderer that counts its calls.
type countingReportService struct {
	types.ReportRenderService
	calls int
}

func (service *countingReportService) RenderReportFile(types.ReportRenderOptions) (types.RenderedReportFile, error) {
	service.calls++
	return types.RenderedReportFile{OutputPath: "reports/report.html", Verdict: "pass"}, nil
}

// newReportToolbox builds a toolbox that can only render a report.
func newReportToolbox(t *testing.T, changeService types.FrameworkChangeService, reportService types.ReportRenderService) *agent.Toolbox {
	t.Helper()
	return agent.NewToolbox(types.ToolboxDependencies{
		FrameworkChangeService: changeService,
		ReportRenderService:    reportService,
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
}

// runToolOrFail runs one tool. The toolbox of these tests has no service behind the tool, so a tool that goes on past
// the framework guard panics; that is reported as a failure of the test, not as a crash of the whole package.
func runToolOrFail(t *testing.T, toolbox *agent.Toolbox, toolName string) (result types.ToolResult) {
	t.Helper()
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Errorf("%s went on past the framework guard: %v", toolName, recovered)
			result = types.ToolResult{IsError: true}
		}
	}()
	return toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: toolName}, &refusingPrompter{})
}

// T5, T6 (S01-070): the report is a stage. It is checked at its start and at its end, so a report is never handed
// over for a product that does not match.
func TestTheReportIsCheckedAtItsStartAndItsEnd(t *testing.T) {
	changeService := &testutil.FakeFrameworkChangeService{}
	reportService := &countingReportService{}

	result := runToolOrFail(t, newReportToolbox(t, changeService, reportService), "render_report")

	if result.IsError || reportService.calls != 1 {
		t.Fatalf("result = %+v after %d renders, want one report", result, reportService.calls)
	}
	if want := []string{"report start", "report end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}

// T5 (S01-139): a forced mismatch at the start of the report writes nothing.
func TestTheReportIsNotWrittenWhenTheGuardFailsAtItsStart(t *testing.T) {
	changeService := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"report start": deployMismatchForGuard}}
	reportService := &countingReportService{}

	result := runToolOrFail(t, newReportToolbox(t, changeService, reportService), "render_report")

	if !result.IsError || reportService.calls != 0 || !strings.Contains(result.Text, deployMismatchForGuard.Error()) {
		t.Errorf("result = %+v after %d renders, want the mismatch and no report", result, reportService.calls)
	}
}

// T5, T8 (S01-139): a forced mismatch at the end of the report turns the result into an error: it is not "done".
func TestTheReportIsAnErrorWhenTheGuardFailsAtItsEnd(t *testing.T) {
	changeService := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"report end": deployMismatchForGuard}}

	result := runToolOrFail(t, newReportToolbox(t, changeService, &countingReportService{}), "render_report")

	if !result.IsError || !strings.Contains(result.Text, deployMismatchForGuard.Error()) {
		t.Errorf("result = %+v, want the mismatch as an error", result)
	}
}

// deployMismatchForGuard is the error the guard returns in these tests.
var deployMismatchForGuard = sharederrors.NewErrFrameworkMismatch("n8n", "python")
