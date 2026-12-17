package build_test

import (
	"errors"
	"regexp"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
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
	version, err := compiletarget.FrameworkVersionOf("agent-sdk")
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
