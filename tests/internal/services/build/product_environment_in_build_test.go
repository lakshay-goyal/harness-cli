package build_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Behaviour 6: ExportFramework copies built_not_run from the compile result, in both directions.
func TestExportFrameworkCopiesBuiltNotRunFromTheCompileResult(t *testing.T) {
	for _, builtNotRun := range []bool{true, false} {
		fixture := newExportServiceFixture(t)
		fixture.compileService.builtNotRun = builtNotRun

		export, err := fixture.export("crewai")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if export.BuiltNotRun != builtNotRun {
			t.Errorf("built_not_run = %v, want %v", export.BuiltNotRun, builtNotRun)
		}
	}
}

// Behaviour 3: the build prepares the environment of the signed framework, and it never asks anybody itself.
func TestBuildPreparesTheEnvironmentOfAPythonFrameworkWithoutAsking(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	environmentService := &testutil.FakeProductEnvironmentService{}
	environmentService.OnPrepare = func() {
		if len(fixture.coreAdapter.requests) != 0 {
			t.Errorf("the environment must be prepared before the first paid run")
		}
	}
	fixture.environmentService = environmentService

	_, err := fixture.run()

	if err != nil {
		t.Fatalf("expected the build to go on without the packages, got %v", err)
	}
	if len(environmentService.Frameworks) != 1 || environmentService.Frameworks[0] != "crewai" || environmentService.Prompters[0] != nil {
		t.Errorf("prepared %v with prompters %v, want crewai once without a prompter", environmentService.Frameworks, environmentService.Prompters)
	}
}

// D71: a product that was built but not run leaves the build open. No gate, no passed phase, and the error says what is
// missing and how to allow the install without a person. The .env names are still written.
func TestBuildThatWasNotRunApprovesNothingAndSaysHowToAllowTheInstall(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer}
	fixture.exportService.export = buildmodels.FrameworkExport{Framework: "langgraph", Exported: true, Directory: "exports/langgraph", Checked: true, BuiltNotRun: true}

	result, err := fixture.run()

	buildServiceRequireExitCode(t, err, sharederrors.ExitCodeBlocked)
	for _, wanted := range []string{"built, not run", "langgraph", "exports/langgraph/.venv", `{"id":"python_environment.langgraph","values":["yes"]}`, ".forge/config.json"} {
		if !strings.Contains(err.Error(), wanted) {
			t.Errorf("error = %q, want %q in it", err, wanted)
		}
	}
	if result.GateApproved || result.Status != buildmodels.BuildStatusBlocked || !result.Export.BuiltNotRun {
		t.Errorf("result = %+v, want a blocked build without a gate", result)
	}
	if fixture.callLog.count("RecordGate") != 0 || fixture.callLog.count("CompletePhase") != 0 {
		t.Errorf("the gate and the phase must stay open, got %v", fixture.callLog.calls)
	}
	if len(fixture.phaseService.blockReasons) != 1 || !strings.Contains(fixture.phaseService.blockReasons[0], "built, not run") {
		t.Errorf("block reasons = %v, want the one reason status shows", fixture.phaseService.blockReasons)
	}
}

// After the yes the second build finishes: every body of the first one is reused, so no builder run is paid again.
func TestBuildAfterTheYesFinishesWithoutPayingAgain(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer}
	fixture.exportService.export = buildmodels.FrameworkExport{Framework: "langgraph", Exported: true, Directory: "exports/langgraph", BuiltNotRun: true}
	if _, err := fixture.run(); err == nil {
		t.Fatalf("expected the first build to stop")
	}
	paidRuns := len(fixture.coreAdapter.requests)
	fixture.exportService.export.BuiltNotRun = false

	result, err := fixture.run()

	if err != nil || !result.GateApproved {
		t.Fatalf("result = %+v, err = %v; want the gate approved", result, err)
	}
	if paidRuns == 0 || len(fixture.coreAdapter.requests) != paidRuns || result.BuilderRuns != 0 {
		t.Errorf("%d runs after %d, want no new one", len(fixture.coreAdapter.requests), paidRuns)
	}
}

// A second export keeps every port whose source did not change, so it pays for nothing.
func TestExportFrameworkReusesPortsOfTheSameSource(t *testing.T) {
	fixture := newExportServiceFixture(t)
	if _, err := fixture.export("crewai"); err != nil {
		t.Fatalf("the first export failed: %v", err)
	}
	firstBody := readExportedGuard(t, fixture)

	export, err := fixture.export("crewai")

	if err != nil || export.BuilderRuns != 0 || export.CostUSD != 0 || len(fixture.coreAdapter.requests) != 2 {
		t.Errorf("export = %+v, err = %v, %d runs; want no new builder run", export, err, len(fixture.coreAdapter.requests))
	}
	if !reflect.DeepEqual(export.PortedNodes, []string{"draft", "guard"}) || readExportedGuard(t, fixture) != firstBody {
		t.Errorf("ported = %v; want both nodes listed and the bodies unchanged", export.PortedNodes)
	}
}

// A port is made again when its TypeScript changed, when somebody edited the port, or when the port has no marker.
func TestExportFrameworkPortsAgainWhenSourceOrPortChanged(t *testing.T) {
	const guardPath = "exports/crewai/nodes/guard_body.py"
	testCases := map[string]func(t *testing.T, fixture *exportServiceFixture){
		"typescript changed": func(t *testing.T, fixture *exportServiceFixture) {
			t.Helper()
			writeExportTestFile(t, fixture, "src/nodes/guard/body.ts", "export async function body() { return 2; }\n")
		},
		"port edited": func(t *testing.T, fixture *exportServiceFixture) {
			t.Helper()
			writeExportTestFile(t, fixture, guardPath, readExportedGuard(t, fixture)+"broken = True\n")
		},
		"port without a marker": func(t *testing.T, fixture *exportServiceFixture) {
			t.Helper()
			writeExportTestFile(t, fixture, guardPath, "def body(inputs, context):\n    return {}\n")
		},
	}
	for name, change := range testCases {
		t.Run(name, func(t *testing.T) {
			fixture := newExportServiceFixture(t)
			if _, err := fixture.export("crewai"); err != nil {
				t.Fatalf("the first export failed: %v", err)
			}
			change(t, fixture)
			fixture.coreAdapter.answersByNode["guard"] = []json.RawMessage{exportPythonAnswer(t, "guard", "def body(inputs, context):\n    return {\"new\": True}\n")}

			export, err := fixture.export("crewai")

			if err != nil || export.BuilderRuns != 1 || !strings.Contains(readExportedGuard(t, fixture), `"new"`) {
				t.Errorf("export = %+v, err = %v; want only guard ported again", export, err)
			}
		})
	}
}

// Ports that do not load are never reused, also when their markers fit: otherwise the export could not recover.
func TestExportFrameworkPortsEverythingAgainWhenTheSavedPortsDoNotLoad(t *testing.T) {
	fixture := newExportServiceFixture(t)
	if _, err := fixture.export("crewai"); err != nil {
		t.Fatalf("the first export failed: %v", err)
	}
	fixture.compileService.errorsByCall[3] = builderrors.NewErrPythonCheckFailed("crewai", 1, "nodes/guard_body.py cannot be loaded")
	fixture.coreAdapter.answersByNode["draft"] = []json.RawMessage{exportPythonAnswerWithPrompt(t, "draft", "def build_prompt(prompt_text, inputs):\n    return prompt_text\n", "Say it.\n")}
	fixture.coreAdapter.answersByNode["guard"] = []json.RawMessage{exportPythonAnswer(t, "guard", "def body(inputs, context):\n    return {\"new\": True}\n")}

	export, err := fixture.export("crewai")

	if err != nil || export.BuilderRuns != 2 || !strings.Contains(readExportedGuard(t, fixture), `"new"`) {
		t.Errorf("export = %+v, err = %v; want both bodies ported again", export, err)
	}
}

// readExportedGuard returns the guard body of the crewai export.
func readExportedGuard(t *testing.T, fixture *exportServiceFixture) string {
	t.Helper()
	content, err := fixture.projectStore.ReadFile("exports/crewai/nodes/guard_body.py")
	if err != nil {
		t.Fatalf("could not read the port: %v", err)
	}
	return string(content)
}

// writeExportTestFile writes one project file.
func writeExportTestFile(t *testing.T, fixture *exportServiceFixture, path string, content string) {
	t.Helper()
	if err := fixture.projectStore.WriteFile(path, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// Behaviour 7: a missing Python stops the build before any builder run is paid for.
func TestBuildWithoutAFittingPythonPaysForNothing(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "langgraph", Hosting: sharedmodels.HostingThisComputer}
	missingError := sharederrors.NewErrFrameworkRuntimeMissing("langgraph", "no Python was found", "uv python install 3.12")
	fixture.environmentService = &testutil.FakeProductEnvironmentService{Error: missingError}

	_, err := fixture.run()

	if !errors.Is(err, missingError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("err = %v, want the missing runtime and exit 9", err)
	}
	if len(fixture.coreAdapter.requests) != 0 || fixture.exportService.calls != 0 {
		t.Errorf("expected no builder run and no export, got %d and %d", len(fixture.coreAdapter.requests), fixture.exportService.calls)
	}
}

// A framework that does not run on Python has no environment to prepare.
func TestBuildPreparesNoEnvironmentForTypeScript(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	environmentService := &testutil.FakeProductEnvironmentService{}
	fixture.environmentService = environmentService

	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected a passing build, got %v", err)
	}
	if len(environmentService.Frameworks) != 0 {
		t.Errorf("prepared %v, want nothing", environmentService.Frameworks)
	}
}

// Behaviour 1: the Agent SDK is pinned in versions.json and in the export's package.json; both must name one version.
func TestAgentSDKPinIsTheSameInBothFiles(t *testing.T) {
	version, err := shared.FrameworkVersionOf("agent-sdk")
	if err != nil {
		t.Fatalf("expected an agent-sdk entry, got %v", err)
	}
	packageJSON, err := assets.AgentSDKTemplateFiles.ReadFile("agentsdk/project/package.json.tmpl")
	if err != nil {
		t.Fatalf("could not read package.json.tmpl: %v", err)
	}
	for _, pattern := range []string{`"` + regexp.QuoteMeta(version.Package) + `": "` + regexp.QuoteMeta(version.Version) + `"`, `"node": ">=` + regexp.QuoteMeta(version.NodeMin) + `"`} {
		if !regexp.MustCompile(pattern).Match(packageJSON) {
			t.Errorf("package.json.tmpl has no %s", pattern)
		}
	}
}

var _ types.ProductEnvironmentService = (*testutil.FakeProductEnvironmentService)(nil)
