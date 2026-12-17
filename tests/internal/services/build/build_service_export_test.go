package build_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// buildServiceFakeExportService records the export call and returns a fixed export or error.
type buildServiceFakeExportService struct {
	callLog         *buildServiceCallLog
	export          buildmodels.FrameworkExport
	err             error
	calls           int
	receivedSpecIDs []string
	receivedIntent  *intakemodels.IntentContract
	checkError      error
	checks          int
}

// CheckFrameworkCanExport records the early check and returns its fixed error.
func (fake *buildServiceFakeExportService) CheckFrameworkCanExport(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	fake.checks++
	return fake.checkError
}

// ExportFramework records the call and returns the fixed answer.
func (fake *buildServiceFakeExportService) ExportFramework(ctx context.Context, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (buildmodels.FrameworkExport, error) {
	fake.calls++
	fake.receivedSpecIDs = append(fake.receivedSpecIDs, spec.ID)
	fake.receivedIntent = intent
	return fake.export, fake.err
}

func TestBuildExportsThePickedFrameworkAndAddsItsCostToTheTotals(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.exportService.export = buildmodels.FrameworkExport{
		Framework: "python", Exported: true, Directory: "exports/python", Files: 14, Checked: true,
		PortedNodes: []string{"draft", "guard"}, BuilderRuns: 2, CostUSD: 0.5,
	}

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected a passing build, got %v", err)
	}
	if fixture.exportService.calls != 1 || !reflect.DeepEqual(fixture.exportService.receivedSpecIDs, []string{"x-scheduled-posts"}) {
		t.Errorf("expected one export of the built spec, got %d %v", fixture.exportService.calls, fixture.exportService.receivedSpecIDs)
	}
	if fixture.exportService.receivedIntent != fixture.intentService.intent {
		t.Errorf("expected the export to get the loaded intent")
	}
	if !reflect.DeepEqual(result.Export, fixture.exportService.export) {
		t.Errorf("expected the export in the result, got %+v", result.Export)
	}
	if result.BuilderRuns != 4 || result.CostUSD < 1.229 || result.CostUSD > 1.231 {
		t.Errorf("expected 2 node runs + 2 port runs and $0.73 + $0.50, got %d and %v", result.BuilderRuns, result.CostUSD)
	}
	if !result.GateApproved || result.Status != buildmodels.BuildStatusBuilt {
		t.Errorf("expected the gate approved after the export, got %+v", result)
	}
}

func TestBuildStopsBeforeTheGateWhenTheExportFails(t *testing.T) {
	testCases := []struct {
		name       string
		exportErr  error
		wantStatus string
	}{
		{name: "python check failed", exportErr: builderrors.NewErrPythonCheckFailed("python", 1, "SyntaxError"), wantStatus: buildmodels.BuildStatusFailed},
		{name: "python missing", exportErr: builderrors.NewErrPythonNotInstalled("python3", errors.New("not found")), wantStatus: buildmodels.BuildStatusError},
		{name: "unknown framework", exportErr: sharederrors.NewErrUnknownFramework("cobol", []string{"typescript"}), wantStatus: buildmodels.BuildStatusError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
			fixture.exportService.err = testCase.exportErr

			result, err := fixture.run()

			if !errors.Is(err, testCase.exportErr) {
				t.Fatalf("expected the export error, got %v", err)
			}
			if result.GateApproved || fixture.callLog.count("RecordGate") != 0 {
				t.Errorf("expected no gate after a failed export, got approved=%v calls=%v", result.GateApproved, fixture.callLog.calls)
			}
			if result.Status != testCase.wantStatus {
				t.Errorf("expected status %q, got %q", testCase.wantStatus, result.Status)
			}
		})
	}
}

// Review F02: a framework the build cannot export is refused before any builder run is paid for.
func TestBuildRefusesAFrameworkItCannotExportBeforeAnyBuilderRun(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.exportService.checkError = sharederrors.NewErrUnknownFramework("cobol", []string{"typescript"})

	_, err := fixture.run()

	var unknownFramework *sharederrors.ErrUnknownFramework
	if !errors.As(err, &unknownFramework) {
		t.Fatalf("expected ErrUnknownFramework, got %v", err)
	}
	if len(fixture.coreAdapter.requests) != 0 || fixture.exportService.calls != 0 {
		t.Errorf("expected no builder run and no export, got %d runs and %d exports", len(fixture.coreAdapter.requests), fixture.exportService.calls)
	}
}

// The build result carries the target of the signed contract.
func TestBuildCopiesTheSignedTargetIntoItsResult(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected a passing build, got %v", err)
	}
	if result.Target == nil || result.Target.Framework != "crewai" {
		t.Errorf("target = %+v, want the signed crewai target", result.Target)
	}
}

// F04: the cost marks of the framework export reach the total of the build, next to the unknown tokens.
func TestBuildAddsTheCostMarksOfTheExportToTheTotals(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.exportService.export = buildmodels.FrameworkExport{
		Framework: "python", Exported: true, Directory: "exports/python", Files: 14, Checked: true,
		PortedNodes: []string{"draft", "guard"}, BuilderRuns: 2, UnknownCostTokens: 900,
	}
	fixture.exportService.export.HasUnknownCost = true
	fixture.exportService.export.CostIsEstimate = true

	result, err := fixture.run()

	if err != nil {
		t.Fatalf("expected a passing build, got %v", err)
	}
	if !result.HasUnknownCost || !result.CostIsEstimate || result.UnknownCostTokens != 900 {
		t.Errorf("expected both marks and 900 unknown tokens from the export, got %+v %d", result.CostQuality, result.UnknownCostTokens)
	}
}
