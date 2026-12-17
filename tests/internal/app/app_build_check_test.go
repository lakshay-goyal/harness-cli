package app_test

import (
	"fmt"
	"strings"
	"testing"

	app "harness_cli/internal/app"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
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
			specText += "target: {framework: " + testCase.framework + "}\n" // a spec with a target gets the new rules as errors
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

// buildCheckLint saves the x-posting design after one change, with the chosen framework, and returns the L0-17 findings.
func buildCheckLint(t *testing.T, framework string, change func(spec *designmodels.WorkflowSpec)) []designmodels.LintFinding {
	t.Helper()

	forgeFileStore := storage.NewMemoryFileStore()
	spec := buildCheckSpec(t, testutil.SpecTestdata(t, "x_posting_valid.yaml"))
	change(spec)
	buildCheckSaveSpec(t, forgeFileStore, spec)
	buildCheckSaveIntent(t, forgeFileStore, framework)
	return buildCheckFindings(t, buildCheckApp(t, forgeFileStore).SpecLintService)
}

// buildCheckSpec reads a spec from YAML text.
func buildCheckSpec(t *testing.T, specText []byte) *designmodels.WorkflowSpec {
	t.Helper()

	forgeFileStore := storage.NewMemoryFileStore()
	if err := forgeFileStore.WriteFile(designmodels.DefaultSpecPath, specText); err != nil {
		t.Fatalf("could not save the spec text: %v", err)
	}
	spec, err := designrepositories.NewSpecRepository(forgeFileStore).FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not read the spec: %v", err)
	}
	return spec
}

// buildCheckSaveSpec writes the spec as spec.yaml, whatever it holds.
func buildCheckSaveSpec(t *testing.T, forgeFileStore types.FileStore, spec *designmodels.WorkflowSpec) {
	t.Helper()

	if err := designrepositories.NewSpecRepository(forgeFileStore).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not save the spec: %v", err)
	}
}

// buildCheckSaveIntent saves the x-posting intent with the chosen framework and returns it.
func buildCheckSaveIntent(t *testing.T, forgeFileStore types.FileStore, framework string) *intakemodels.IntentContract {
	t.Helper()

	intent := testutil.NewXPostingIntent()
	intent.Assumptions = append(intent.Assumptions, intakemodels.Assumption{Slot: intakemodels.FrameworkSlot, Value: framework})
	if err := intakerepositories.NewIntentRepository(forgeFileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	return intent
}

// buildCheckApp wires the real app on top of the store.
func buildCheckApp(t *testing.T, forgeFileStore types.FileStore) *app.App {
	t.Helper()

	application, err := app.NewAppWithDependencies(types.Config{}, forgeFileStore, storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the app: %v", err)
	}
	return application
}

// 012 slice 8, round 2: the build also refuses a spec that breaks the spec rules, so L0-17 reports each of them once,
// at its path and with a fix text.
func TestLintReportsEverySpecRuleTheBuildRefusesWithAFix(t *testing.T) {
	testCases := []struct {
		name          string
		change        func(spec *designmodels.WorkflowSpec)
		expectedPath  string
		expectedTexts []string
	}{
		{"version", func(spec *designmodels.WorkflowSpec) { spec.Version = 2 }, "version", []string{"version 2", "write version: 1"}},
		{"negative retry", func(spec *designmodels.WorkflowSpec) {
			spec.Nodes[0].Retry = &designmodels.RetryPolicy{On: []string{"429"}, Max: -1}
		}, "nodes[0].retry.max", []string{"cannot be negative", "use 0 to 10"}},
		{"unknown kind", func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].Kind = "email" }, "nodes[0].kind", []string{"must be one of"}},
		{"blank prompt", func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].Prompt = "" }, "nodes[1].prompt", []string{"needs a prompt"}},
		{"route to an unknown node", func(spec *designmodels.WorkflowSpec) { spec.Nodes[2].OnFail = "route(nobody)" }, "nodes[2].on_fail", []string{`"nobody"`, "route to a node of this design"}},
		{"unknown edge", func(spec *designmodels.WorkflowSpec) {
			spec.Edges = append(spec.Edges, [2]string{spec.Nodes[0].ID, "nobody"})
		}, "edges[5][1]", []string{`"nobody"`, "remove the edge"}},
		{"missing schema", func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].Out.Schema = "Nothing" }, "nodes[1].out.schema", []string{`"Nothing"`, "add it to schemas"}},
		{"node id used twice", func(spec *designmodels.WorkflowSpec) {
			spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: spec.Nodes[0].ID, Kind: designmodels.NodeKindTransform})
		}, "nodes[6].id", []string{"used twice", "give every node its own id"}},
		{"blank retry event", func(spec *designmodels.WorkflowSpec) {
			spec.Nodes[0].Retry = &designmodels.RetryPolicy{On: []string{"429", ""}, Max: 1}
		}, "nodes[0].retry.on[1]", []string{"is empty", "remove it"}},
	}
	for _, testCase := range testCases {
		for _, framework := range []string{intakemodels.FrameworkTypeScript, intakemodels.FrameworkN8n} {
			t.Run(testCase.name+"/"+framework, func(t *testing.T) {
				findings := buildCheckLint(t, framework, testCase.change)

				if len(findings) != 1 || findings[0].Path != testCase.expectedPath || findings[0].Severity != designmodels.LintSeverityError {
					t.Fatalf("expected one L0-17 error at %s, got %+v", testCase.expectedPath, findings)
				}
				for _, expectedText := range testCase.expectedTexts {
					if !strings.Contains(findings[0].Message, expectedText) {
						t.Errorf("expected %q in the message, got %q", expectedText, findings[0].Message)
					}
				}
			})
		}
	}
}

// 012 slice 8 review F01 (D59): the refusals new in slice 8 are lint warnings for an older spec without a target, in all six
// frameworks, and errors for a spec with one. A warning does not fail lint.
func TestNewRefusalsAreWarningsForAnOlderSpecAndErrorsForANewOne(t *testing.T) {
	changes := map[string]struct {
		change       func(spec *designmodels.WorkflowSpec)
		expectedPath string
		frameworks   []string // the frameworks that refuse it
	}{
		"free text on_fail of an llm step": {
			change:       func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].OnFail = "tell the owner" },
			expectedPath: "nodes[1].on_fail", frameworks: intakemodels.FrameworkOptions(),
		},
		"a schema named Record": {
			change: func(spec *designmodels.WorkflowSpec) {
				spec.Schemas["Record"] = designmodels.JSONSchemaSubset{Type: "object"}
			},
			expectedPath: "schemas.Record", frameworks: intakemodels.FrameworkOptions(),
		},
	}
	for name, testCase := range changes {
		for _, framework := range intakemodels.FrameworkOptions() {
			for _, isOlderSpec := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/older=%v", name, framework, isOlderSpec), func(t *testing.T) {
					if framework == intakemodels.FrameworkAgentSDK {
						t.Skip("the agent-sdk shape has its own test")
					}
					findings := buildCheckLint(t, framework, func(spec *designmodels.WorkflowSpec) {
						testCase.change(spec)
						if !isOlderSpec {
							spec.Target = &sharedmodels.ProductTarget{Framework: framework}
						}
					})

					expectedSeverity := designmodels.LintSeverityError
					if isOlderSpec {
						expectedSeverity = designmodels.LintSeverityWarning
					}
					if len(findings) != 1 || findings[0].Path != testCase.expectedPath || findings[0].Severity != expectedSeverity {
						t.Errorf("expected one %s at %s, got %+v", expectedSeverity, testCase.expectedPath, findings)
					}
				})
			}
		}
	}
}

// An older spec with a warning still passes lint: the report is Passed and the warning is listed.
func TestOlderSpecWithAWarningPassesLint(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	spec := buildCheckSpec(t, testutil.SpecTestdata(t, "x_posting_valid.yaml"))
	spec.Schemas["Record"] = designmodels.JSONSchemaSubset{Type: "object"}
	buildCheckSaveSpec(t, forgeFileStore, spec)
	buildCheckSaveIntent(t, forgeFileStore, intakemodels.FrameworkTypeScript)

	report, err := buildCheckApp(t, forgeFileStore).NoResearchSpecLintService.LintSpec(designmodels.DefaultSpecPath)

	if err != nil {
		t.Fatalf("expected lint to pass for an older spec with a warning, got %v in %+v", err, report.Findings)
	}
	if !report.Passed {
		t.Errorf("expected the report to pass, got %+v", report)
	}
}
