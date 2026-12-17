package pythonenv_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// newNoticeOnlyFixture is a CrewAI product that works, but whose mcp package, which only the notice of a failed run
// needs, does not load until an installer worked.
func newNoticeOnlyFixture(t *testing.T, hasUv bool) (*environmentFixture, types.ProductEnvironmentService) {
	t.Helper()

	spec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "save", Kind: designmodels.NodeKindTransform}}, OnError: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}}
	fixture, service := newNeedsFixture(t, spec)
	if hasUv {
		fixture.runner.Paths["uv"] = "/usr/bin/uv"
	}
	removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/mcp-1.30.0.dist-info/METADATA")
	removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/mcp/__init__.py")
	removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/mcp/client/__init__.py")
	removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/mcp/client/stdio.py")
	answer := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if installsPackages(request.Command) && !fixture.failInstall {
			writeInstalledPackageFiles(fixture.projectStore, "exports/crewai/.venv/packages", packageLinesOfCommand(request.Command))
		}
		return answer(request)
	}
	return fixture, service
}

// F09: a product that works and lacks only a package of its notice gets that package. Nothing is emptied.
func TestARepairOfAWorkingProductAddsWhatIsMissing(t *testing.T) {
	pip := newEnvironmentFixture().venvPython() + " -m pip install --disable-pip-version-check --no-input "
	uv := "uv pip install --python " + newEnvironmentFixture().venvPython() + " "
	for name, testCase := range map[string]struct {
		hasUv bool
		want  []string
	}{
		"uv":  {hasUv: true, want: []string{uv + "--reinstall-package mcp crewai==1.15.52 mcp==1.30.0"}},
		"pip": {want: []string{pip + "--force-reinstall --no-deps mcp==1.30.0", pip + "crewai==1.15.52 mcp==1.30.0"}},
	} {
		t.Run(name, func(t *testing.T) {
			fixture, service := newNoticeOnlyFixture(t, testCase.hasUv)

			environment, err := service.RepairProductEnvironment(context.Background(), "crewai", nil)

			if err != nil || environment.Status != types.ProductEnvironmentReady || environment.Reused {
				t.Fatalf("environment = %+v, err = %v; want ready", environment, err)
			}
			commands := []string{}
			for _, request := range fixture.installCommands() {
				commands = append(commands, strings.Join(request.Command, " "))
			}
			if fixture.createdCounter != 0 || !slices.Equal(commands, testCase.want) {
				t.Errorf("made %d environments and ran %q, want none and %q", fixture.createdCounter, commands, testCase.want)
			}
		})
	}
}

// F09: when that install fails, the product runs as before: its ready mark stays, and nothing was emptied.
func TestAFailedRepairLeavesAWorkingProductAsItWas(t *testing.T) {
	fixture, service := newNoticeOnlyFixture(t, false)
	fixture.failInstall = true

	_, err := service.RepairProductEnvironment(context.Background(), "crewai", nil)

	var notAddedError *builderrors.ErrPythonPackagesNotAdded
	if !errors.As(err, &notAddedError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
		t.Fatalf("err = %v, want ErrPythonPackagesNotAdded with exit 9", err)
	}
	if text := err.Error(); !strings.Contains(text, "no matching distribution") || !strings.Contains(text, "runs as before") {
		t.Errorf("text = %q, want the reason and that the product runs", text)
	}
	live := types.ProductEnvironmentRequest{Framework: "crewai", DeployedPython: fixture.venvPython()}
	environment, err := service.CheckProductEnvironment(context.Background(), live)
	if err != nil || environment.Status != types.ProductEnvironmentReady || fixture.createdCounter != 0 {
		t.Errorf("environment = %+v, err = %v, made %d; want the product as it was", environment, err, fixture.createdCounter)
	}
}

// F05: a product of an older Forge was repaired once. A newer Forge with other pins still takes its packages from its
// ready mark, for a live run and for the next repair.
func TestARepairedProductOfAnOlderForgeKeepsItsPackages(t *testing.T) {
	product := readyProduct{framework: "crewai", packages: "crewai>=0.80\nmcp>=1.0\n"}
	for name, testCase := range map[string]struct {
		mark         string
		wantPackages string
	}{
		"the mark counts":         {mark: "crewai==1.0.0\nmcp==1.1.0\n", wantPackages: "crewai==1.0.0 mcp==1.1.0"},
		"a mark that is no list":  {mark: "crewai>=1\n", wantPackages: "crewai==1.15.52 mcp==1.30.0"},
		"a mark with a bad line":  {mark: "--target=/home/me#==\n", wantPackages: "crewai==1.15.52 mcp==1.30.0"},
		"a mark that names none":  {mark: "\n", wantPackages: "crewai==1.15.52 mcp==1.30.0"},
		"no mark, nothing is set": {wantPackages: "crewai==1.15.52 mcp==1.30.0"},
	} {
		t.Run(name, func(t *testing.T) {
			fixture, service := newReadyFixture(t, product, readyInstalls[1], "yes", readyForcedPythons[2])
			if testCase.mark != "" {
				if err := fixture.projectStore.WriteFile(environmentTestReadyMarkPath, []byte(testCase.mark)); err != nil {
					t.Fatal(err)
				}
			}
			if name == "the mark counts" {
				writeInstalledPackageFiles(fixture.projectStore, "exports/crewai/.venv/packages", packageLinesOf(testCase.mark))
			}
			live := types.ProductEnvironmentRequest{Framework: "crewai", DeployedPython: fixture.venvPython()}

			environment, err := service.CheckProductEnvironment(context.Background(), live)

			if isReady := environment.Status == types.ProductEnvironmentReady; err != nil || isReady != (name == "the mark counts") {
				t.Errorf("environment = %+v, err = %v", environment, err)
			}
			fixture.startProblem = "mcp is not installed"
			removePackageFile(t, fixture.projectStore, "exports/crewai/.venv/packages/mcp/__init__.py")
			_, _ = service.RepairProductEnvironment(context.Background(), "crewai", nil)
			if line := strings.Join(fixture.installCommands()[0].Command, " "); !strings.HasSuffix(line, " "+testCase.wantPackages) {
				t.Errorf("repaired with %q, want %s", line, testCase.wantPackages)
			}
		})
	}
}

// F06: only name==version lines reach the installer. Any other line with a version would be read as one of its options.
func TestARequirementThatIsNoExactVersionNeverReachesTheInstaller(t *testing.T) {
	for _, line := range []string{"--target=/some/folder#==", "--index-url=http://index/?x==1", "-e==1", "crewai==1.0 --user", "crewai==1.0;x", "crewai==", "==1.0", "crewai[tools]==1.0", "a==b==c", "crewai == 1.0"} {
		t.Run(line, func(t *testing.T) {
			product := readyProduct{framework: "crewai", packages: "mcp==1.30.0\n" + line + "\n"}
			fixture, service := newReadyFixture(t, product, readyInstalls[1], "yes", readyForcedPythons[2])

			_, err := service.RepairProductEnvironment(context.Background(), "crewai", nil)

			var requirementError *builderrors.ErrPythonRequirementInvalid
			if !errors.As(err, &requirementError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Fatalf("err = %v, want ErrPythonRequirementInvalid with exit 2", err)
			}
			if text := err.Error(); !strings.Contains(text, "exports/crewai/requirements.txt") || !strings.Contains(text, "name==version") {
				t.Errorf("text = %q, want the file and the form", text)
			}
			fixture.requireNothingChanged(t)
		})
	}
}

// F06: an option without a version makes the whole file count as one without exact versions.
func TestAnOptionLineIsNeverInstalled(t *testing.T) {
	product := readyProduct{framework: "crewai", packages: "crewai==1.0.0\n--index-url=http://index\n"}
	fixture, service := newReadyFixture(t, product, readyInstalls[1], "yes", readyForcedPythons[2])

	if _, err := service.RepairProductEnvironment(context.Background(), "crewai", nil); err != nil {
		t.Fatal(err)
	}

	if line := strings.Join(fixture.installCommands()[0].Command, " "); strings.Contains(line, "http://index") {
		t.Errorf("installed with %q, want no line of the file that is an option", line)
	}
}
