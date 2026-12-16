package app_test

import (
	"strings"
	"testing"

	app "harness_cli/internal/app"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// buildCheckFindings returns the L0-17 findings of the lint service for the saved spec.yaml.
func buildCheckFindings(t *testing.T, lintService types.SpecLintService) []designmodels.LintFinding {
	t.Helper()

	report, _ := lintService.LintSpec(designmodels.DefaultSpecPath) // a failed lint is the expected answer here
	findings := []designmodels.LintFinding{}
	for _, finding := range report.Findings {
		if finding.RuleID == "L0-17" {
			findings = append(findings, finding)
		}
	}
	return findings
}

// 012 slice 8: the really wired app gives every lint service the real build check, so lint_spec reports a design the
// chosen framework cannot build. With no check wired, the good design would get a finding too.
func TestTheWiredAppLintsWithTheRealBuildCheckOfTheChosenFramework(t *testing.T) {
	testCases := []struct {
		name         string
		framework    string
		onFail       string
		expectedPath string // "" means the design can be built
	}{
		{name: "typescript builds it", framework: intakemodels.FrameworkTypeScript, onFail: "route(approve)"},
		{name: "n8n builds it", framework: intakemodels.FrameworkN8n, onFail: "route(approve)"},
		{name: "typescript refuses free text in on_fail", framework: intakemodels.FrameworkTypeScript, onFail: "tell the owner", expectedPath: "nodes[2].on_fail"},
		{name: "n8n refuses free text in on_fail", framework: intakemodels.FrameworkN8n, onFail: "tell the owner", expectedPath: "nodes[2].on_fail"},
		{name: "agent-sdk refuses a design without an agent", framework: intakemodels.FrameworkAgentSDK, onFail: "route(approve)", expectedPath: "nodes"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			forgeFileStore := storage.NewMemoryFileStore()
			specText := strings.Replace(string(testutil.SpecTestdata(t, "x_posting_valid.yaml")), "on_fail: route(approve)", "on_fail: "+testCase.onFail, 1)
			if err := forgeFileStore.WriteFile(designmodels.DefaultSpecPath, []byte(specText)); err != nil {
				t.Fatalf("could not save the spec: %v", err)
			}
			intent := testutil.NewXPostingIntent()
			intent.Assumptions = append(intent.Assumptions, intakemodels.Assumption{Slot: intakemodels.FrameworkSlot, Value: testCase.framework})
			if err := intakerepositories.NewIntentRepository(forgeFileStore).SaveIntent(intent); err != nil {
				t.Fatalf("could not save the intent: %v", err)
			}
			application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
			if err != nil {
				t.Fatalf("could not build the app: %v", err)
			}

			for serviceName, lintService := range map[string]types.SpecLintService{
				"lint_spec": application.SpecLintService, "no-research lint": application.NoResearchSpecLintService,
			} {
				findings := buildCheckFindings(t, lintService)

				if testCase.expectedPath == "" && len(findings) != 0 {
					t.Errorf("%s: expected no L0-17 finding, got %+v", serviceName, findings)
				}
				if testCase.expectedPath != "" && (len(findings) == 0 || findings[0].Path != testCase.expectedPath || findings[0].Severity != designmodels.LintSeverityError) {
					t.Errorf("%s: expected an L0-17 error at %s, got %+v", serviceName, testCase.expectedPath, findings)
				}
			}
		})
	}
}
