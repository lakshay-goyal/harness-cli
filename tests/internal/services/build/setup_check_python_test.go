package build_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// setupCheckTestLoginService answers SavedOpenRouterAPIKey and SavedFramework for the setup tests.
type setupCheckTestLoginService struct {
	key       string
	framework string
}

func (service *setupCheckTestLoginService) Login(context.Context, requests.LoginRequest) (sharedmodels.Credentials, error) {
	return sharedmodels.Credentials{}, nil
}

func (service *setupCheckTestLoginService) SavedOpenRouterAPIKey() (string, error) {
	if service.key == "" {
		return "", sharederrors.NewErrNotLoggedIn("/project/.forge")
	}
	return service.key, nil
}

func (service *setupCheckTestLoginService) SavedAgentModel() string {
	return sharedmodels.DefaultAgentModel
}

func (service *setupCheckTestLoginService) SavedFramework() string {
	if service.framework != "" {
		return service.framework
	}
	return "typescript"
}

func (service *setupCheckTestLoginService) FixedFramework() (string, bool) {
	if service.framework != "" {
		return service.framework, true
	}
	return "", false
}

func (service *setupCheckTestLoginService) FrameworkSettledAtSigning() bool { return false }

// ModelNotice is blank: this fake knows no model list.
func (service *setupCheckTestLoginService) ModelNotice(string) string { return "" }

type setupCheckTestNodeChecker struct {
	version string
	err     error
}

func (checker *setupCheckTestNodeChecker) CheckNodeVersion(context.Context) (string, error) {
	return checker.version, checker.err
}

type setupCheckTestHelperEnvironment struct {
	core          string
	language      string
	entryPath     string
	entryExists   bool
	folder        string
	pinnedVersion string
	venvReady     bool
	repairCommand string
	hello         types.HelloResult
	helloError    error
}

func (environment *setupCheckTestHelperEnvironment) Core() string     { return environment.core }
func (environment *setupCheckTestHelperEnvironment) Language() string { return environment.language }
func (environment *setupCheckTestHelperEnvironment) EntryPath() (string, error) {
	return environment.entryPath, nil
}
func (environment *setupCheckTestHelperEnvironment) EntryExists() (bool, error) {
	return environment.entryExists, nil
}
func (environment *setupCheckTestHelperEnvironment) Folder() (string, error) {
	return environment.folder, nil
}
func (environment *setupCheckTestHelperEnvironment) PinnedSDKVersion() string {
	return environment.pinnedVersion
}
func (environment *setupCheckTestHelperEnvironment) VenvReady() bool { return environment.venvReady }
func (environment *setupCheckTestHelperEnvironment) RepairCommand() (string, error) {
	return environment.repairCommand, nil
}
func (environment *setupCheckTestHelperEnvironment) ReadHello(ctx context.Context, timeout time.Duration) (types.HelloResult, error) {
	return environment.hello, environment.helloError
}

func setupCheckItemByName(items []types.SetupCheckItem, name string) (types.SetupCheckItem, bool) {
	for _, item := range items {
		if item.Name == name {
			return item, true
		}
	}
	return types.SetupCheckItem{}, false
}

func TestSetupCheckCrewAIWithOnlyPython315ShowsTheItemAtTheStart(t *testing.T) {
	runner := testutil.NewFakeProcessRunner()
	runner.Paths["python3"] = "/usr/bin/python3"
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if len(request.Command) == 2 && request.Command[1] == "--version" {
			return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("Python 3.15.0\n")}}
		}
		return nil
	}
	finder := build.NewPythonFinder(types.PythonFinderDependencies{ProcessRunner: runner, ProjectStore: storage.NewMemoryFileStore()})
	service := shared.NewSetupCheckService(types.SetupCheckDependencies{
		LoginService:   &setupCheckTestLoginService{key: testutil.TestOpenRouterAPIKey, framework: "crewai"},
		PythonFinder:   finder,
		NodeChecker:    &setupCheckTestNodeChecker{version: "v26.8.1"},
		ProcessRunner:  runner,
		ProgramCommand: "/opt/forge/bin/forge",
		Logger:         testutil.DiscardLogger(),
		Helper: &setupCheckTestHelperEnvironment{core: "scripted", language: "typescript", venvReady: true,
			repairCommand: "cd /helper && npm ci"},
	})

	items := service.Check(context.Background())

	item, found := setupCheckItemByName(items, types.SetupItemProductRuntime)
	if !found {
		t.Fatalf("no product_runtime item in %+v", items)
	}
	if item.Status != types.SetupStatusMissing || !strings.Contains(item.Fix, "Python 3.12") || !strings.Contains(item.Fix, "uv python install") {
		t.Errorf("product_runtime = %+v, want missing with the S01 fix", item)
	}
}
