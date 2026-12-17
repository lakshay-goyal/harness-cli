package monitor_test

import (
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/intake"
	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

type reportCommandFakeInner struct {
	calls int
	err   error
}

func (inner *reportCommandFakeInner) RenderHTML(*verifymodels.VerifyReport) ([]byte, error) {
	return nil, nil
}

func (inner *reportCommandFakeInner) RenderReportFile(types.ReportRenderOptions) (types.RenderedReportFile, error) {
	inner.calls++
	if inner.err != nil {
		return types.RenderedReportFile{}, inner.err
	}
	return types.RenderedReportFile{OutputPath: "reports/verify.html", DisplayPath: "/p/reports/verify.html", Verdict: "pass"}, nil
}

type reportChainChangeService struct {
	*testutil.FakeFrameworkChangeService
	chain    intake.FrameworkChainReport
	chainErr error
}

func (service *reportChainChangeService) FrameworkChain() (intake.FrameworkChainReport, error) {
	return service.chain, service.chainErr
}

// S01-070, S01-138: the report stage is checked at its start and at its end, and adds the chain of saved checks.
func TestTheReportStageIsCheckedAtItsStartAndAtItsEnd(t *testing.T) {
	inner := &reportCommandFakeInner{}
	changeService := &reportChainChangeService{FakeFrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		chain: intake.FrameworkChainReport{Text: "Framework check: you asked for n8n\n", IsDone: true}}
	service := monitor.NewGuardedReportRenderService(inner, changeService)

	rendered, err := service.RenderReportFile(types.ReportRenderOptions{})

	if err != nil || inner.calls != 1 || rendered.FrameworkChain == "" || !rendered.FrameworkProven {
		t.Errorf("rendered = %+v, err = %v, inner calls = %d", rendered, err, inner.calls)
	}
	if want := []string{"report start", "report end"}; len(changeService.GuardCalls) != 2 ||
		changeService.GuardCalls[0] != want[0] || changeService.GuardCalls[1] != want[1] {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}

// D120: a framework mismatch stops the report stage before the page is written.
func TestAMismatchedReportWritesNothing(t *testing.T) {
	inner := &reportCommandFakeInner{}
	changeService := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{
		"report start": sharederrors.NewErrFrameworkMismatch("typescript", "crewai"),
	}}
	service := monitor.NewGuardedReportRenderService(inner, changeService)

	_, err := service.RenderReportFile(types.ReportRenderOptions{})

	if err == nil || inner.calls != 0 {
		t.Errorf("err = %v, inner calls = %d; want the mismatch and no page", err, inner.calls)
	}
	var mismatch *sharederrors.ErrFrameworkMismatch
	if !errors.As(err, &mismatch) {
		t.Errorf("err = %v, want the framework mismatch", err)
	}
}

// A chain error is returned, not swallowed, so the report command never exits 0 without its chain.
func TestAReportChainErrorIsReturned(t *testing.T) {
	inner := &reportCommandFakeInner{}
	chainErr := errors.New("the event log cannot be read")
	changeService := &reportChainChangeService{FakeFrameworkChangeService: &testutil.FakeFrameworkChangeService{}, chainErr: chainErr}
	service := monitor.NewGuardedReportRenderService(inner, changeService)

	_, err := service.RenderReportFile(types.ReportRenderOptions{})

	if !errors.Is(err, chainErr) {
		t.Errorf("err = %v, want the chain error", err)
	}
}
