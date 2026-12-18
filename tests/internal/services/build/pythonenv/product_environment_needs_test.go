package pythonenv_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

const needsTestOutsidePython = "/home/me/own/bin/python"

// needsSpecService is a SpecService with one fixed spec.
type needsSpecService struct {
	types.SpecService
	spec *designmodels.WorkflowSpec
}

// GetSpec returns the fixed spec.
func (service needsSpecService) GetSpec(string) (*designmodels.WorkflowSpec, error) {
	return service.spec, nil
}

// needsIntentService is an IntentService with an empty intent.
type needsIntentService struct{ types.IntentService }

// GetIntent returns an empty intent.
func (needsIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return &intakemodels.IntentContract{}, nil
}

// newNeedsFixture is a finished CrewAI product of the given workflow with a recorded yes.
func newNeedsFixture(t *testing.T, spec *designmodels.WorkflowSpec) (*environmentFixture, types.ProductEnvironmentService) {
	t.Helper()

	fixture, _ := newReadyFixture(t, readyProducts[0], readyInstalls[0], sharedmodels.ConfirmAnswerYes, readyForcedPythons[2])
	service := fixture.serviceFor(spec)
	return fixture, service
}

// serviceFor builds the real service on the fixture for a project with this workflow.
func (fixture *environmentFixture) serviceFor(spec *designmodels.WorkflowSpec) types.ProductEnvironmentService {
	return build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		PythonFinder: fixture.finder, ProcessRunner: fixture.runner, ProjectStore: fixture.projectStore,
		Config:      shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore), testutil.DiscardLogger(), testutil.FixedClock()),
		SpecService: needsSpecService{spec: spec}, IntentService: needsIntentService{},
	})
}

// N3 and N4, D101: the check asks the Python only for what the workflow needs. A deployed product that uses MCP only for
// the notice of a failed run is asked about it without being stopped, in its own environment and in another Python. A
// new deploy needs every package. What an AI step loads late counts only with an AI step.
func TestTheCheckAsksForWhatTheWorkflowNeeds(t *testing.T) {
	ownPython := newEnvironmentFixture().venvPython()
	notifiesSlack := &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}
	codeNode := designmodels.SpecNode{ID: "save", Kind: designmodels.NodeKindTransform}
	connectorNode := designmodels.SpecNode{ID: "post", Kind: designmodels.NodeKindAction, Uses: "slack.post_message"}
	modelNode := designmodels.SpecNode{ID: "write", Kind: designmodels.NodeKindLLM}

	for _, testCase := range []struct {
		name           string
		spec           designmodels.WorkflowSpec
		deployedPython string
		want           string
	}{
		{name: "deployed outside, only the notice", spec: designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{codeNode}, OnError: notifiesSlack}, deployedPython: needsTestOutsidePython, want: "crewai:crewai --notice=mcp:mcp.client.stdio"},
		{name: "deployed, nothing uses it", spec: designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{codeNode}}, deployedPython: needsTestOutsidePython, want: "crewai:crewai"},
		{name: "deployed, a step uses it", spec: designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{connectorNode}, OnError: notifiesSlack}, deployedPython: needsTestOutsidePython, want: "crewai:crewai mcp:mcp.client.stdio"},
		{name: "deployed inside, only the notice", spec: designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{codeNode}, OnError: notifiesSlack}, deployedPython: ownPython},
		{name: "new deploy, only the notice", spec: designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{codeNode}, OnError: notifiesSlack}},
		{name: "AI step", spec: designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{modelNode, connectorNode}}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, service := newNeedsFixture(t, &testCase.spec)

			environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai", DeployedPython: testCase.deployedPython})

			if err != nil || environment.Status != types.ProductEnvironmentReady {
				t.Fatalf("environment = %+v, err = %v; want ready", environment, err)
			}
			if testCase.want == "" {
				if len(fixture.runner.Requests) != 0 {
					t.Errorf("ran %q, want no Python started for the project's own CrewAI environment", fixture.runner.CommandLines())
				}
				if environment.Warning != "" || environment.Reason != "" || environment.PythonVersion != "3.12.4" {
					t.Errorf("environment = %+v, want no warning or reason and Python 3.12.4", environment)
				}
				return
			}
			if asked := strings.Join(fixture.runner.Requests[len(fixture.runner.Requests)-1].Command[4:], " "); asked != testCase.want {
				t.Errorf("asked for %q, want %q", asked, testCase.want)
			}
		})
	}
}

// N3: what the Python says about the notice comes back as a warning of a ready product.
func TestAMissingNoticePackageIsAWarning(t *testing.T) {
	spec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "save", Kind: designmodels.NodeKindTransform}}, OnError: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}}
	fixture, service := newNeedsFixture(t, spec)
	fixture.runner.Handler = func(types.ProcessRequest) *testutil.FakeAnswer {
		return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("Python 3.12.4\nnotice: mcp is not installed\n")}}
	}

	environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai", DeployedPython: needsTestOutsidePython})

	if err != nil || environment.Status != types.ProductEnvironmentReady || environment.Warning != "mcp is not installed, so the notice of a failed run cannot be sent" {
		t.Errorf("environment = %+v, err = %v; want ready with the warning", environment, err)
	}
}

// F09: the file-only CrewAI check reports the warning or reason for missing packages without starting Python.
func TestTheCrewAIOnlyCheckReportsMissingPackagesWithoutStartingPython(t *testing.T) {
	notifiesSlack := &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}
	noticeSpec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "save", Kind: designmodels.NodeKindTransform}}, OnError: notifiesSlack}
	aiSpec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "write", Kind: designmodels.NodeKindLLM}}}
	ownPython := newEnvironmentFixture().venvPython()
	for _, testCase := range []struct {
		name           string
		spec           *designmodels.WorkflowSpec
		deployedPython string
		remove         []string
		wantStatus     string
		wantWarning    string
		wantReason     string
	}{
		{
			name: "deployed inside, notice package missing", spec: noticeSpec, deployedPython: ownPython,
			remove:      []string{"mcp-1.30.0.dist-info/METADATA", "mcp-1.30.0.dist-info/RECORD", "mcp/__init__.py", "mcp/client/__init__.py", "mcp/client/stdio.py"},
			wantStatus:  types.ProductEnvironmentReady,
			wantWarning: "mcp is not installed, so the notice of a failed run cannot be sent",
		},
		{
			name: "AI step, late package missing", spec: aiSpec,
			remove:     []string{"openai-2.0.0.dist-info/METADATA", "openai-2.0.0.dist-info/RECORD", "openai/__init__.py"},
			wantStatus: types.ProductEnvironmentNotReady,
			wantReason: "openai is not installed, and an AI step needs it",
		},
		{
			name: "new deploy, notice connector package missing", spec: noticeSpec,
			remove:     []string{"mcp-1.30.0.dist-info/METADATA", "mcp-1.30.0.dist-info/RECORD", "mcp/__init__.py", "mcp/client/__init__.py", "mcp/client/stdio.py"},
			wantStatus: types.ProductEnvironmentNotReady,
			wantReason: "mcp is not installed",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, service := newNeedsFixture(t, testCase.spec)
			for _, relativePath := range testCase.remove {
				removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/"+relativePath)
			}

			environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai", DeployedPython: testCase.deployedPython})

			if err != nil || environment.Status != testCase.wantStatus {
				t.Fatalf("environment = %+v, err = %v; want %s", environment, err, testCase.wantStatus)
			}
			if testCase.wantWarning != "" && environment.Warning != testCase.wantWarning {
				t.Errorf("warning = %q, want %q", environment.Warning, testCase.wantWarning)
			}
			if testCase.wantReason != "" && !strings.Contains(environment.Reason, testCase.wantReason) {
				t.Errorf("reason = %q, want %q", environment.Reason, testCase.wantReason)
			}
			if len(fixture.runner.Requests) != 0 {
				t.Errorf("ran %q, want no Python started for the file-only check", fixture.runner.CommandLines())
			}
		})
	}
}

// M3: a late package or one of its dependencies without a RECORD and with missing module files is not complete.
func TestACrewAILatePackageWithoutRecordIsNotCompleteWhenItsModuleFilesAreMissing(t *testing.T) {
	aiSpec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "write", Kind: designmodels.NodeKindLLM}}}
	prefix := "exports/crewai/.venv/packages/"
	for _, testCase := range []struct {
		name  string
		setup func(t *testing.T, fixture *environmentFixture)
		want  string
	}{
		{
			name: "late package missing RECORD and module file",
			setup: func(t *testing.T, fixture *environmentFixture) {
				t.Helper()
				removePackageFile(t, fixture.projectStore, prefix+"openai-2.0.0.dist-info/RECORD")
				removePackageFile(t, fixture.projectStore, prefix+"openai/__init__.py")
			},
			want: "openai is not complete, and an AI step needs it",
		},
		{
			name: "late package dependency missing RECORD and module file",
			setup: func(t *testing.T, fixture *environmentFixture) {
				t.Helper()
				metadata := "Metadata-Version: 2.1\nName: openai\nVersion: 2.0.0\nRequires-Dist: helperlib\n"
				if err := fixture.projectStore.WriteFile(prefix+"openai-2.0.0.dist-info/METADATA", []byte(metadata)); err != nil {
					t.Fatal(err)
				}
				if err := fixture.projectStore.WriteFile(prefix+"helperlib-1.0.0.dist-info/METADATA",
					[]byte("Metadata-Version: 2.1\nName: helperlib\nVersion: 1.0.0\n")); err != nil {
					t.Fatal(err)
				}
			},
			want: "helperlib is not complete, and an AI step needs it",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture, service := newNeedsFixture(t, aiSpec)
			testCase.setup(t, fixture)

			environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "crewai"})

			if err != nil || environment.Status != types.ProductEnvironmentNotReady {
				t.Fatalf("environment = %+v, err = %v; want not ready", environment, err)
			}
			if !strings.Contains(environment.Reason, testCase.want) {
				t.Errorf("reason = %q, want %q", environment.Reason, testCase.want)
			}
			if len(fixture.runner.Requests) != 0 {
				t.Errorf("ran %q, want no Python started for the file-only check", fixture.runner.CommandLines())
			}
		})
	}
}
