package pythonenv_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// requestWith returns the one recorded request whose command line starts with these words.
func (fixture *environmentFixture) requestWith(t *testing.T, words string) types.ProcessRequest {
	t.Helper()

	found := []types.ProcessRequest{}
	for _, request := range fixture.runner.Requests {
		if strings.HasPrefix(strings.Join(request.Command, " ")+" ", words+" ") {
			found = append(found, request)
		}
	}
	if len(found) != 1 {
		t.Fatalf("found %d requests that start with %q in %q, want one", len(found), words, fixture.runner.CommandLines())
	}
	return found[0]
}

// F01: `uv python install` also links the new Python into ~/.local/bin, and on Windows it writes to the registry. Both
// are outside the project and were never agreed to.
func TestDownloadingPythonTouchesOnlyTheFolderOfUv(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.environment = []string{"HOME=/home/me", "UV_PYTHON_INSTALL_DIR=/home/me/pythons"}
	fixture.runner.Paths["uv"] = "/usr/bin/uv"
	fixture.finder.Err = sharederrors.NewErrFrameworkRuntimeMissing("crewai", "no Python fits", "uv python install 3.12")
	answer := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if request.Command[1] == "python" {
			fixture.finder.Err = nil
		}
		return answer(request)
	}

	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Fatal(err)
	}

	download := fixture.requestWith(t, "uv python install 3.12")
	for _, want := range []string{"UV_PYTHON_INSTALL_BIN=0", "UV_PYTHON_INSTALL_REGISTRY=0", "UV_PYTHON_INSTALL_DIR=/home/me/pythons"} {
		if !slices.Contains(download.Env, want) {
			t.Errorf("environment = %q, want %s in it", download.Env, want)
		}
	}
}

// F04: every program of an install gets its time limit, an empty folder to start with, and no variable of the user's
// shell that loads packages from somewhere else.
func TestEveryInstallerGetsItsArgumentsTimeLimitAndEnvironment(t *testing.T) {
	for _, testCase := range []struct {
		name         string
		hasUv        bool
		createStart  string
		installStart string
	}{
		{name: "uv", hasUv: true, createStart: "uv venv --clear --python /usr/bin/python3.12", installStart: "uv pip install --python"},
		{name: "pip", createStart: "/usr/bin/python3.12 -m venv --clear", installStart: "VENV -m pip install --disable-pip-version-check --no-input crewai==1.15.52 mcp==1.30.0"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newEnvironmentFixture()
			fixture.environment = []string{"HOME=/home/me", "PYTHONPATH=/elsewhere", "VIRTUAL_ENV=/other/env", "HTTPS_PROXY=http://proxy"}
			if testCase.hasUv {
				fixture.runner.Paths["uv"] = "/usr/bin/uv"
			}

			if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err != nil {
				t.Fatal(err)
			}

			create := fixture.requestWith(t, testCase.createStart)
			install := fixture.requestWith(t, strings.Replace(testCase.installStart, "VENV", fixture.venvPython(), 1))
			if folder := create.Command[len(create.Command)-1]; folder != filepath.Dir(filepath.Dir(fixture.venvPython())) {
				t.Errorf("created %s, want the environment of the product", folder)
			}
			if packages := install.Command[len(install.Command)-2:]; !slices.Equal(packages, []string{"crewai==1.15.52", "mcp==1.30.0"}) {
				t.Errorf("installed %q, want the two pinned packages", packages)
			}
			if create.Timeout != 5*time.Minute || install.Timeout != 20*time.Minute {
				t.Errorf("time limits = %s and %s, want 5 and 20 minutes", create.Timeout, install.Timeout)
			}
			for _, request := range []types.ProcessRequest{create, install} {
				environment := strings.Join(request.Env, "\n")
				if !strings.Contains(environment, "HTTPS_PROXY=http://proxy") || strings.Contains(environment, "/elsewhere") || strings.Contains(environment, "/other/env") {
					t.Errorf("environment of %q = %q, want the proxy, no PYTHONPATH and no VIRTUAL_ENV", request.Command, request.Env)
				}
			}
		})
	}
}

// F04: an install that fails over an environment that was ready leaves no ready mark of the old one behind.
func TestAFailedInstallOverAReadyEnvironmentRemovesItsMark(t *testing.T) {
	fixture := newEnvironmentFixture()
	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Fatal(err)
	}
	if err := fixture.projectStore.WriteFile(environmentTestReadyMarkPath, []byte("crewai==1.0.0\nmcp==1.30.0\n")); err != nil {
		t.Fatal(err)
	}
	fixture.failInstall = true

	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil); err == nil {
		t.Fatal("want the error of the install")
	}

	if isMarked, _ := fixture.projectStore.FileExists(environmentTestReadyMarkPath); isMarked {
		t.Error("the old ready mark is still there, so the half environment counts as finished")
	}
}

// F04: an older Forge wrote requirements without exact versions. Such a product is checked and repaired with the
// packages this Forge pins.
func TestUnpinnedRequirementsMeanThePackagesOfToday(t *testing.T) {
	product := readyProduct{framework: "crewai", packages: "crewai>=0.80\nmcp>=1.0\n"}
	fixture, service := newReadyFixture(t, product, readyInstalls[1], "yes", readyForcedPythons[2])

	environment, err := service.RepairProductEnvironment(context.Background(), "crewai", nil)

	if err != nil || environment.Status != types.ProductEnvironmentReady {
		t.Fatalf("environment = %+v, err = %v; want ready", environment, err)
	}
	if line := strings.Join(fixture.installCommands()[0].Command, " "); !strings.HasSuffix(line, " crewai==1.15.52 mcp==1.30.0") {
		t.Errorf("installed with %q, want the packages of today", line)
	}
}

// F04, F16: a deployment saves the path of the Python, and a scheduler starts it from another folder. So the path is
// always a full one, for a program name and for a FORGE_PYTHON_COMMAND that is relative to the current folder.
func TestAProductWithoutPackagesGetsTheFullPathOfItsPython(t *testing.T) {
	currentFolder, err := filepath.Abs(".")
	if err != nil {
		t.Fatal(err)
	}
	for program, wantPath := range map[string]string{
		"python3.12":       "/usr/bin/python3.12",
		"./env/bin/python": filepath.Join(currentFolder, "env", "bin", "python"),
		"/opt/python":      "/opt/python",
	} {
		t.Run(program, func(t *testing.T) {
			fixture, _ := newReadyFixture(t, readyProducts[2], readyInstalls[0], "", readyForcedPythons[2])
			fixture.runner.Paths["./env/bin/python"] = "./env/bin/python" // LookPath leaves a path with a folder as it is
			fixture.finder.Found.Path = program

			environment, err := fixture.service().CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "python"})

			if err != nil || environment.PythonPath != wantPath {
				t.Errorf("python = %q, err = %v; want %s", environment.PythonPath, err, wantPath)
			}
		})
	}
}

// F15: the short start loads every installed package and needs no network, so it gets no proxy and no package index.
func TestTheShortStartGetsItsOwnEnvironment(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.environment = []string{"HOME=/home/me", "PIP_INDEX_URL=https://user:password@index"}
	fixture.startEnvironment = []string{"HOME=/home/me"}

	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Fatal(err)
	}

	start := fixture.requestWith(t, fixture.venvPython()+" -I -c")
	if environment := strings.Join(start.Env, "\n"); !strings.Contains(environment, "HOME=/home/me") || strings.Contains(environment, "password") {
		t.Errorf("environment = %q, want only that of the start", environment)
	}
	if install := fixture.installCommands()[0]; !slices.Contains(install.Env, "PIP_INDEX_URL=https://user:password@index") {
		t.Errorf("environment = %q, want the package index for the installer", install.Env)
	}
}

// V4: a stop during an install is a cancelled command, whoever asked for the install.
func TestAStopDuringAnInstallIsACancelledCommand(t *testing.T) {
	calls := map[string]func(context.Context, types.ProductEnvironmentService) error{
		"build": func(ctx context.Context, service types.ProductEnvironmentService) error {
			_, err := service.PrepareProductEnvironment(ctx, "crewai", nil)
			return err
		},
		"repair": func(ctx context.Context, service types.ProductEnvironmentService) error {
			_, err := service.RepairProductEnvironment(ctx, "crewai", nil)
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[1], "yes", readyForcedPythons[2])
			ctx, stop := context.WithCancel(context.Background())
			answer := fixture.runner.Handler
			fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
				if installsPackages(request.Command) {
					stop()
				}
				return answer(request)
			}

			err := call(ctx, service)

			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || !errors.Is(err, context.Canceled) {
				t.Errorf("err = %v with exit %d, want a cancelled command with exit 10", err, sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// V4: a stop during the repair of a working product that only adds missing packages is a cancelled command too.
func TestAStopDuringARepairOfAWorkingProductIsACancelledCommand(t *testing.T) {
	fixture, service := newNoticeOnlyFixture(t, false)
	ctx, stop := context.WithCancel(context.Background())
	answer := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if installsPackages(request.Command) {
			stop()
		}
		return answer(request)
	}

	_, err := service.RepairProductEnvironment(ctx, "crewai", nil)

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v with exit %d, want a cancelled command with exit 10", err, sharederrors.ExitCodeFor(err))
	}
}

// Minor: a stop during RepairProductEnvironment's initial check is a cancelled command (exit 10), not internal_error.
func TestAStopDuringTheInitialCheckOfARepairIsACancelledCommand(t *testing.T) {
	fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[0], "yes", readyForcedPythons[2])
	ctx, stop := context.WithCancel(context.Background())
	answer := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if isShortStart(request.Command) {
			stop()
		}
		return answer(request)
	}

	_, err := service.RepairProductEnvironment(ctx, "crewai", nil)

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v with exit %d, want a cancelled command with exit 10", err, sharederrors.ExitCodeFor(err))
	}
}

// R2: a stop during the FORGE_PYTHON_COMMAND check in PrepareProductEnvironment is a cancelled command (exit 10).
func TestAStopDuringPrepareForcedPythonIsACancelledCommand(t *testing.T) {
	fixture := newEnvironmentFixture()
	ctx, stop := context.WithCancel(context.Background())
	stop()
	fixture.finder.ForcedErr = context.Canceled

	_, err := fixture.service().PrepareProductEnvironment(ctx, "crewai", yesPrompter())

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v with exit %d, want a cancelled command with exit 10", err, sharederrors.ExitCodeFor(err))
	}
}

// R2: a stop during PrepareProductEnvironment's initial short start is a cancelled command (exit 10).
func TestAStopDuringPrepareInitialCheckIsACancelledCommand(t *testing.T) {
	fixture, service := newReadyFixture(t, readyProducts[0], readyInstalls[0], "yes", readyForcedPythons[2])
	ctx, stop := context.WithCancel(context.Background())
	answer := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if isShortStart(request.Command) {
			stop()
		}
		return answer(request)
	}

	_, err := service.PrepareProductEnvironment(ctx, "crewai", nil)

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v with exit %d, want a cancelled command with exit 10", err, sharederrors.ExitCodeFor(err))
	}
}

// buildIntentService returns a signed contract for one Python family framework.
type buildIntentService struct {
	types.IntentService
	framework string
}

func (service buildIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return &intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: service.framework}}, nil
}

// R2: the same stop through AskBeforeBuild (agent and pipeline) is a cancelled command too.
func TestAskBeforeBuildReturnsCancelledWhenTheForcedCheckStops(t *testing.T) {
	fixture := newEnvironmentFixture()
	ctx, stop := context.WithCancel(context.Background())
	stop()
	fixture.finder.ForcedErr = context.Canceled

	err := build.AskBeforeBuild(ctx, fixture.service(), buildIntentService{framework: "crewai"}, yesPrompter())

	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v with exit %d, want a cancelled command with exit 10", err, sharederrors.ExitCodeFor(err))
	}
}
