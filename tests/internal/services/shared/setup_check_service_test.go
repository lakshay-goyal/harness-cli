package shared_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// setupTestLoginService answers SavedOpenRouterAPIKey and SavedFramework for the setup tests.
type setupTestLoginService struct {
	key         string
	keyError    error
	framework   string
	frameworkOK bool
}

func (service *setupTestLoginService) Login(context.Context, requests.LoginRequest) (sharedmodels.Credentials, error) {
	return sharedmodels.Credentials{}, nil
}

func (service *setupTestLoginService) SavedOpenRouterAPIKey() (string, error) {
	if service.keyError != nil {
		return "", service.keyError
	}
	if service.key == "" {
		return "", sharederrors.NewErrNotLoggedIn("/project/.forge")
	}
	return service.key, nil
}

func (service *setupTestLoginService) SavedAgentModel() string { return sharedmodels.DefaultAgentModel }

func (service *setupTestLoginService) SavedFramework() string {
	if service.framework != "" {
		return service.framework
	}
	return "typescript"
}

func (service *setupTestLoginService) FixedFramework() (string, bool) {
	if service.framework != "" {
		return service.framework, true
	}
	return "", false
}

func (service *setupTestLoginService) FrameworkSettledAtSigning() bool { return false }

// setupTestNodeChecker returns a fixed version or error.
type setupTestNodeChecker struct {
	version string
	err     error
}

func (checker *setupTestNodeChecker) CheckNodeVersion(context.Context) (string, error) {
	return checker.version, checker.err
}

// setupTestPythonFinder returns a fixed Python or error.
type setupTestPythonFinder struct {
	found types.FoundPython
	err   error
}

func (finder *setupTestPythonFinder) FindPythonFor(context.Context, string) (types.FoundPython, error) {
	return finder.found, finder.err
}

func (finder *setupTestPythonFinder) CheckForcedPython(context.Context, string) error { return nil }

// setupTestHelperEnvironment is a fake AI helper.
type setupTestHelperEnvironment struct {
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
	helloCalls    int
	helloTimeouts []time.Duration
}

func (environment *setupTestHelperEnvironment) Core() string     { return environment.core }
func (environment *setupTestHelperEnvironment) Language() string { return environment.language }
func (environment *setupTestHelperEnvironment) EntryPath() (string, error) {
	return environment.entryPath, nil
}
func (environment *setupTestHelperEnvironment) EntryExists() (bool, error) {
	return environment.entryExists, nil
}
func (environment *setupTestHelperEnvironment) Folder() (string, error) {
	return environment.folder, nil
}
func (environment *setupTestHelperEnvironment) PinnedSDKVersion() string {
	return environment.pinnedVersion
}
func (environment *setupTestHelperEnvironment) VenvReady() bool { return environment.venvReady }
func (environment *setupTestHelperEnvironment) RepairCommand() (string, error) {
	return environment.repairCommand, nil
}
func (environment *setupTestHelperEnvironment) ReadHello(ctx context.Context, timeout time.Duration) (types.HelloResult, error) {
	environment.helloCalls++
	environment.helloTimeouts = append(environment.helloTimeouts, timeout)
	return environment.hello, environment.helloError
}

// newReadySetupFixture builds a setup check whose items are all ok.
func newReadySetupFixture(t *testing.T) (*types.SetupCheckDependencies, types.SetupCheckService) {
	t.Helper()
	helperFolder := t.TempDir()
	finder := &setupTestPythonFinder{found: types.FoundPython{Path: "/usr/bin/python3.12", Version: "3.12.4"}}
	runner := testutil.NewFakeProcessRunner()
	runner.Paths["npm"] = "/usr/bin/npm"
	dependencies := &types.SetupCheckDependencies{
		LoginService:   &setupTestLoginService{key: testutil.TestOpenRouterAPIKey, framework: "typescript"},
		PythonFinder:   finder,
		NodeChecker:    &setupTestNodeChecker{version: "v26.8.1"},
		ProcessRunner:  runner,
		ProgramCommand: "/opt/forge/bin/forge",
		Logger:         testutil.DiscardLogger(),
		Helper: &setupTestHelperEnvironment{
			core: "sidecar-ts", language: "typescript", entryPath: filepath.Join(helperFolder, "bin", "forge-sidecar.mjs"),
			entryExists: true, folder: helperFolder, pinnedVersion: "0.3.332", venvReady: true,
			repairCommand: "cd " + helperFolder + " && npm ci",
			hello:         types.HelloResult{ProtocolVersion: 1, Language: "typescript", SDKVersion: "0.3.332", Capabilities: []string{"agent.run"}},
		},
	}
	service := shared.NewSetupCheckService(*dependencies)
	return dependencies, service
}

func setupItemByName(items []types.SetupCheckItem, name string) (types.SetupCheckItem, bool) {
	for _, item := range items {
		if item.Name == name {
			return item, true
		}
	}
	return types.SetupCheckItem{}, false
}

func setupMissingItems(items []types.SetupCheckItem) []types.SetupCheckItem {
	missing := []types.SetupCheckItem{}
	for _, item := range items {
		if item.Status != types.SetupStatusOK && item.Status != types.SetupStatusNotNeeded {
			missing = append(missing, item)
		}
	}
	return missing
}

func TestSetupCheckReadyListHasEveryItemInOrder(t *testing.T) {
	_, service := newReadySetupFixture(t)

	items := service.Check(context.Background())

	wantOrder := []string{types.SetupItemOpenRouterKey, types.SetupItemHelperFolder, types.SetupItemNode, types.SetupItemHelperSDK, types.SetupItemProductRuntime}
	if len(items) != len(wantOrder) {
		t.Fatalf("Check() returned %d items (%+v), want %d", len(items), items, len(wantOrder))
	}
	for index, name := range wantOrder {
		if items[index].Name != name {
			t.Errorf("item %d = %q, want %q", index, items[index].Name, name)
		}
		if items[index].Status != types.SetupStatusOK {
			t.Errorf("item %s status = %q, want ok", name, items[index].Status)
		}
	}
	if !shared.SetupCheckIsReady(items) {
		t.Error("expected the ready list to be ready")
	}
}

func TestSetupCheckReportsEachProblemAlone(t *testing.T) {
	testCases := []struct {
		name          string
		arrange       func(t *testing.T, dependencies *types.SetupCheckDependencies) func()
		wantItem      string
		wantStatus    string
		wantText      string
		onlyOneBroken bool
	}{
		{
			name: "openrouter key missing",
			arrange: func(t *testing.T, dependencies *types.SetupCheckDependencies) func() {
				dependencies.LoginService = &setupTestLoginService{framework: "typescript"}
				return nil
			},
			wantItem: types.SetupItemOpenRouterKey, wantStatus: types.SetupStatusMissing, wantText: "login", onlyOneBroken: true,
		},
		{
			name: "helper folder missing",
			arrange: func(t *testing.T, dependencies *types.SetupCheckDependencies) func() {
				helper := dependencies.Helper.(*setupTestHelperEnvironment)
				helper.entryExists = false
				return nil
			},
			wantItem: types.SetupItemHelperFolder, wantStatus: types.SetupStatusMissing, onlyOneBroken: true,
		},
		{
			name: "node missing",
			arrange: func(t *testing.T, dependencies *types.SetupCheckDependencies) func() {
				dependencies.NodeChecker = &setupTestNodeChecker{err: builderrors.NewErrNodeNotInstalled("node", errors.New("not found"))}
				return nil
			},
			wantItem: types.SetupItemNode, wantStatus: types.SetupStatusMissing, wantText: "Node", onlyOneBroken: true,
		},
		{
			name: "node too old",
			arrange: func(t *testing.T, dependencies *types.SetupCheckDependencies) func() {
				dependencies.NodeChecker = &setupTestNodeChecker{version: "v20.0.0", err: builderrors.NewErrNodeTooOld("node", "v20.0.0", "v22.18.0")}
				return nil
			},
			wantItem: types.SetupItemNode, wantStatus: types.SetupStatusWrongVersion, wantText: "v22.18.0", onlyOneBroken: true,
		},
		{
			name: "helper sdk missing",
			arrange: func(t *testing.T, dependencies *types.SetupCheckDependencies) func() {
				helper := dependencies.Helper.(*setupTestHelperEnvironment)
				helper.hello = types.HelloResult{ProtocolVersion: 1, Language: "typescript", Capabilities: []string{}, Unavailable: &types.HelloUnavailable{Code: types.HelloUnavailableSDKNotInstalled}}
				return nil
			},
			wantItem: types.SetupItemHelperSDK, wantStatus: types.SetupStatusMissing, wantText: "not installed", onlyOneBroken: true,
		},
		{
			name: "helper sdk times out",
			arrange: func(t *testing.T, dependencies *types.SetupCheckDependencies) func() {
				dependencies.Helper.(*setupTestHelperEnvironment).helloError = context.DeadlineExceeded
				return nil
			},
			wantItem: types.SetupItemHelperSDK, wantStatus: types.SetupStatusUnknown, wantText: "10s", onlyOneBroken: true,
		},
		{
			name: "product runtime not needed for n8n",
			arrange: func(t *testing.T, dependencies *types.SetupCheckDependencies) func() {
				dependencies.LoginService = &setupTestLoginService{key: testutil.TestOpenRouterAPIKey, framework: "n8n"}
				return nil
			},
			wantItem: types.SetupItemProductRuntime, wantStatus: types.SetupStatusNotNeeded, onlyOneBroken: false,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dependencies, service := newReadySetupFixture(t)
			cleanup := testCase.arrange(t, dependencies)
			if cleanup != nil {
				defer cleanup()
			}
			service = shared.NewSetupCheckService(*dependencies)

			items := service.Check(context.Background())

			item, found := setupItemByName(items, testCase.wantItem)
			if !found {
				t.Fatalf("no item %q in %+v", testCase.wantItem, items)
			}
			if item.Status != testCase.wantStatus {
				t.Errorf("%s status = %q, want %q (%+v)", item.Name, item.Status, testCase.wantStatus, item)
			}
			if testCase.wantText != "" && !strings.Contains(item.Found+item.Fix+item.Needed, testCase.wantText) {
				t.Errorf("%s item = %+v, want %q in it", item.Name, item, testCase.wantText)
			}
			missing := setupMissingItems(items)
			if testCase.onlyOneBroken && len(missing) != 1 {
				t.Errorf("missing items = %+v, want exactly one", missing)
			}
			if !testCase.onlyOneBroken && len(missing) != 0 {
				t.Errorf("missing items = %+v, want none", missing)
			}
		})
	}
}

func TestSetupCheckTwoProblemsGiveTwoItemsAtOnce(t *testing.T) {
	dependencies, service := newReadySetupFixture(t)
	dependencies.LoginService = &setupTestLoginService{framework: "typescript"}
	dependencies.NodeChecker = &setupTestNodeChecker{err: builderrors.NewErrNodeTooOld("node", "v20.0.0", "v22.18.0")}
	service = shared.NewSetupCheckService(*dependencies)

	items := service.Check(context.Background())

	missing := setupMissingItems(items)
	if len(missing) != 2 {
		t.Fatalf("missing items = %+v, want two", missing)
	}
	if missing[0].Name != types.SetupItemOpenRouterKey || missing[1].Name != types.SetupItemNode {
		t.Errorf("missing order = %q, %q; want openrouter_key then node", missing[0].Name, missing[1].Name)
	}
}

func TestSetupCheckReadsTheUnavailableReason(t *testing.T) {
	testCases := []struct {
		name      string
		hello     types.HelloResult
		wantFound string
	}{
		{
			name: "sdk not installed",
			hello: types.HelloResult{ProtocolVersion: 1, Language: "typescript", Capabilities: []string{},
				Unavailable: &types.HelloUnavailable{Code: types.HelloUnavailableSDKNotInstalled}},
			wantFound: "not installed",
		},
		{
			name: "sdk incomplete",
			hello: types.HelloResult{ProtocolVersion: 1, Language: "typescript", Capabilities: []string{},
				Unavailable: &types.HelloUnavailable{Code: types.HelloUnavailableSDKIncomplete}},
			wantFound: "incomplete",
		},
		{
			name:      "older helper without the field",
			hello:     types.HelloResult{ProtocolVersion: 1, Language: "typescript", Capabilities: []string{}},
			wantFound: "reason unknown",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dependencies, service := newReadySetupFixture(t)
			dependencies.Helper.(*setupTestHelperEnvironment).hello = testCase.hello

			items := service.Check(context.Background())

			item, _ := setupItemByName(items, types.SetupItemHelperSDK)
			if item.Status != types.SetupStatusMissing || !strings.Contains(item.Found, testCase.wantFound) {
				t.Errorf("helper_sdk = %+v, want missing with %q", item, testCase.wantFound)
			}
			helperFolder := dependencies.Helper.(*setupTestHelperEnvironment).folder
			if !strings.Contains(item.Fix, "npm ci") || !strings.Contains(item.Fix, helperFolder) {
				t.Errorf("fix = %q, want npm ci with the real folder %q", item.Fix, helperFolder)
			}
		})
	}
}

func TestSetupCheckHelperTimeoutIsTenSeconds(t *testing.T) {
	dependencies, service := newReadySetupFixture(t)
	helper := dependencies.Helper.(*setupTestHelperEnvironment)

	service.Check(context.Background())

	if len(helper.helloTimeouts) != 1 || helper.helloTimeouts[0] != 10*time.Second {
		t.Errorf("hello timeouts = %v, want 10s", helper.helloTimeouts)
	}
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
		LoginService:   &setupTestLoginService{key: testutil.TestOpenRouterAPIKey, framework: "crewai"},
		PythonFinder:   finder,
		NodeChecker:    &setupTestNodeChecker{version: "v26.8.1"},
		ProcessRunner:  runner,
		ProgramCommand: "/opt/forge/bin/forge",
		Logger:         testutil.DiscardLogger(),
		Helper: &setupTestHelperEnvironment{core: "scripted", language: "typescript", venvReady: true,
			repairCommand: "cd /helper && npm ci"},
	})

	items := service.Check(context.Background())

	item, found := setupItemByName(items, types.SetupItemProductRuntime)
	if !found {
		t.Fatalf("no product_runtime item in %+v", items)
	}
	if item.Status != types.SetupStatusMissing || !strings.Contains(item.Fix, "Python 3.12") || !strings.Contains(item.Fix, "uv python install") {
		t.Errorf("product_runtime = %+v, want missing with the S01 fix", item)
	}
}

func TestSetupCheckScriptedSkipsTheHelperItems(t *testing.T) {
	dependencies, service := newReadySetupFixture(t)
	dependencies.Helper.(*setupTestHelperEnvironment).core = "scripted"
	service = shared.NewSetupCheckService(*dependencies)

	items := service.Check(context.Background())

	for _, item := range items {
		if item.Name == types.SetupItemHelperFolder || item.Name == types.SetupItemNode || item.Name == types.SetupItemHelperSDK {
			t.Errorf("scripted check included helper item %q", item.Name)
		}
	}
	if len(items) != 2 || items[0].Name != types.SetupItemOpenRouterKey || items[1].Name != types.SetupItemProductRuntime {
		t.Fatalf("scripted items = %+v, want openrouter_key and product_runtime", items)
	}
}

func TestSetupCheckRepairRunsNpmCiAfterYesAndReadyOnlyWhenAgentRunIsAnnounced(t *testing.T) {
	dependencies, service := newReadySetupFixture(t)
	helper := dependencies.Helper.(*setupTestHelperEnvironment)
	helper.hello = types.HelloResult{ProtocolVersion: 1, Language: "typescript", Capabilities: []string{},
		Unavailable: &types.HelloUnavailable{Code: types.HelloUnavailableSDKNotInstalled}}
	runner := dependencies.ProcessRunner.(*testutil.FakeProcessRunner)
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if len(request.Command) == 2 && request.Command[0] == "npm" && request.Command[1] == "ci" {
			helper.hello = types.HelloResult{ProtocolVersion: 1, Language: "typescript", SDKVersion: "0.3.332", Capabilities: []string{"agent.run"}}
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		return nil
	}

	if !service.CanRepairHelper() {
		t.Fatal("expected the helper repair to be available")
	}
	if err := service.RepairHelper(context.Background()); err != nil {
		t.Fatalf("RepairHelper: %v", err)
	}
	if len(runner.Requests) != 1 || strings.Join(runner.Requests[0].Command, " ") != "npm ci" || runner.Requests[0].WorkingDirectory != helper.folder {
		t.Fatalf("requests = %+v, want npm ci in %s", runner.Requests, helper.folder)
	}
	if items := service.Check(context.Background()); !shared.SetupCheckIsReady(items) {
		t.Errorf("after the repair the check = %+v, want ready", items)
	}
}

func TestSetupCheckRepairNeedsWritableFolderAndNpm(t *testing.T) {
	t.Run("no npm", func(t *testing.T) {
		dependencies, service := newReadySetupFixture(t)
		runner := dependencies.ProcessRunner.(*testutil.FakeProcessRunner)
		runner.Paths = map[string]string{}

		if service.CanRepairHelper() {
			t.Error("CanRepairHelper() = true without npm, want false")
		}
		if err := service.RepairHelper(context.Background()); err == nil {
			t.Error("RepairHelper() = nil without npm, want an error")
		}
		if len(runner.Requests) != 0 {
			t.Errorf("requests = %+v, want none", runner.Requests)
		}
	})
	t.Run("folder not writable", func(t *testing.T) {
		dependencies, service := newReadySetupFixture(t)
		folder := dependencies.Helper.(*setupTestHelperEnvironment).folder
		if err := os.Chmod(folder, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })

		if service.CanRepairHelper() {
			t.Error("CanRepairHelper() = true for a read-only folder, want false")
		}
		if err := service.RepairHelper(context.Background()); err == nil {
			t.Error("RepairHelper() = nil for a read-only folder, want an error")
		}
	})
	t.Run("runner error keeps its cause", func(t *testing.T) {
		dependencies, service := newReadySetupFixture(t)
		runner := dependencies.ProcessRunner.(*testutil.FakeProcessRunner)
		cause := errors.New("cannot start npm")
		runner.Handler = func(types.ProcessRequest) *testutil.FakeAnswer {
			return &testutil.FakeAnswer{Err: cause}
		}

		err := service.RepairHelper(context.Background())

		var failedError *sharederrors.ErrHelperRepairFailed
		if !errors.As(err, &failedError) || !errors.Is(err, cause) {
			t.Fatalf("RepairHelper() = %v, want ErrHelperRepairFailed wrapping the cause", err)
		}
	})
	t.Run("npm ci fails", func(t *testing.T) {
		dependencies, service := newReadySetupFixture(t)
		runner := dependencies.ProcessRunner.(*testutil.FakeProcessRunner)
		runner.Handler = func(types.ProcessRequest) *testutil.FakeAnswer {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("npm ERR! /private/outside/path")}}
		}

		err := service.RepairHelper(context.Background())

		var failedError *sharederrors.ErrHelperRepairFailed
		if !errors.As(err, &failedError) {
			t.Fatalf("RepairHelper() = %v, want ErrHelperRepairFailed", err)
		}
	})
}

func TestSetupCheckLogHoldsNoKeyOrForeignKeyPath(t *testing.T) {
	dependencies, service := newReadySetupFixture(t)
	var logBuffer bytes.Buffer
	dependencies.Logger = slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	dependencies.LoginService = &setupTestLoginService{framework: "typescript"}
	helper := dependencies.Helper.(*setupTestHelperEnvironment)
	helper.hello = types.HelloResult{ProtocolVersion: 1, Language: "typescript", Capabilities: []string{},
		Unavailable: &types.HelloUnavailable{Code: types.HelloUnavailableSDKNotInstalled}}
	helper.folder = "/Users/someone/private-project/sidecars/typescript"
	helper.entryPath = "/Users/someone/private-project/sidecars/typescript/bin/forge-sidecar.mjs"
	helper.repairCommand = "cd /Users/someone/private-project/sidecars/typescript && npm ci"
	service = shared.NewSetupCheckService(*dependencies)

	service.Check(context.Background())

	logText := logBuffer.String()
	if strings.Contains(logText, testutil.TestOpenRouterAPIKey) || strings.Contains(logText, "sk-or-") {
		t.Errorf("the log holds a key: %q", logText)
	}
	if strings.Contains(logText, "/Users/someone/private-project") {
		t.Errorf("the log holds a path outside the Forge folder: %q", logText)
	}
	if strings.Contains(logText, "sidecars/typescript") {
		t.Errorf("the log holds a helper path: %q", logText)
	}
}
