package build_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// agentSDKManifestPath is the installed Agent SDK manifest inside the product export.
const agentSDKManifestPath = "exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk/package.json"

// execLookPath is os/exec's LookPath, kept as a small name for the real npm test.
func execLookPath(program string) (string, error) {
	return exec.LookPath(program)
}

// agentSDKEnvFixture builds a real product environment service on a project store, with a recorded yes.
func agentSDKEnvFixture(t *testing.T, projectStore types.FileStore, runner *testutil.FakeProcessRunner, recordYes bool) types.ProductEnvironmentService {
	t.Helper()
	forgeStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(forgeStore), testutil.DiscardLogger(), testutil.FixedClock())
	if recordYes {
		if err := configService.RecordDecision(sharedmodels.ConfigDecision{ID: "python_environment.agent-sdk", Values: []string{sharedmodels.ConfirmAnswerYes}}); err != nil {
			t.Fatal(err)
		}
	}
	return build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		ProcessRunner: runner, ProjectStore: projectStore, Config: configService,
		CurrentTime: testutil.FixedClock(), Environment: []string{"PATH=/usr/bin"},
	})
}

// isNodeLoadCheck reports whether a process request is the Agent SDK load check.
func isNodeLoadCheck(request types.ProcessRequest) bool {
	return len(request.Command) >= 2 && request.Command[0] == "node" && request.Command[1] == "-e"
}

// TestAgentSDKCheckRequiresPinnedVersionAndLoad: a manifest at another version or a package that does not load is not ready.
func TestAgentSDKCheckRequiresPinnedVersionAndLoad(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	if err := projectStore.WriteFile(agentSDKManifestPath, []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.0.1"}`)); err != nil {
		t.Fatal(err)
	}
	runner := testutil.NewFakeProcessRunner()
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if isNodeLoadCheck(request) {
			return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("ok\n")}}
		}
		return nil
	}
	service := agentSDKEnvFixture(t, projectStore, runner, true)
	environment, err := service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "agent-sdk"})
	if err != nil {
		t.Fatal(err)
	}
	if environment.Status == types.ProductEnvironmentReady || !strings.Contains(environment.Reason, "0.3.332") {
		t.Errorf("wrong version must not be ready and must name 0.3.332, got %+v", environment)
	}

	if err := projectStore.WriteFile(agentSDKManifestPath, []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332"}`)); err != nil {
		t.Fatal(err)
	}
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if isNodeLoadCheck(request) {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("cannot import")}}
		}
		return nil
	}
	environment, err = service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "agent-sdk"})
	if err != nil {
		t.Fatal(err)
	}
	if environment.Status == types.ProductEnvironmentReady || !strings.Contains(environment.Reason, "load") {
		t.Errorf("a package that does not load must not be ready, got %+v", environment)
	}

	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if isNodeLoadCheck(request) {
			return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("ok\n")}}
		}
		return nil
	}
	environment, err = service.CheckProductEnvironment(context.Background(), types.ProductEnvironmentRequest{Framework: "agent-sdk"})
	if err != nil || environment.Status != types.ProductEnvironmentReady || !environment.Reused {
		t.Errorf("pinned version that loads must be ready and reused, got %+v and %v", environment, err)
	}
}

// TestAgentSDKPrepareRefusesALinkedExportBeforeNpm: a linked exports/agent-sdk is refused before any question or npm ci.
func TestAgentSDKPrepareRefusesALinkedExportBeforeNpm(t *testing.T) {
	projectRoot := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(projectRoot, "exports"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(projectRoot, "exports", "agent-sdk")); err != nil {
		t.Fatal(err)
	}
	projectStore := storage.NewLocalFileStore(projectRoot)
	if err := projectStore.WriteFile("exports/agent-sdk/package.json", []byte("{}")); err != nil {
		// Writing through the link may land outside; either way the fixture exists.
		t.Logf("package.json write through link: %v", err)
	}
	runner := testutil.NewFakeProcessRunner()
	runner.Handler = func(types.ProcessRequest) *testutil.FakeAnswer { return &testutil.FakeAnswer{} }
	service := agentSDKEnvFixture(t, projectStore, runner, true)

	_, err := service.PrepareProductEnvironment(context.Background(), "agent-sdk", nil)

	var linkError *builderrors.ErrPythonEnvironmentIsLink
	if !errors.As(err, &linkError) {
		t.Fatalf("err = %v, want ErrPythonEnvironmentIsLink", err)
	}
	if len(runner.Requests) != 0 {
		t.Errorf("expected nothing to run on a linked export, got %v", runner.CommandLines())
	}
}

// TestAgentSDKPrepareRefusesWhileAnotherInstallHoldsTheLock: the install lock stops a second npm ci at once.
func TestAgentSDKPrepareRefusesWhileAnotherInstallHoldsTheLock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "python-install.lock")
	held := `{"process_id":4242,"started_at":"` + testutil.FixedClock()().Add(-time.Minute).UTC().Format(time.RFC3339) + `"}`
	if err := os.WriteFile(lockPath, []byte(held), 0o600); err != nil {
		t.Fatal(err)
	}
	projectStore := storage.NewMemoryFileStore()
	runner := testutil.NewFakeProcessRunner()
	runner.Handler = func(types.ProcessRequest) *testutil.FakeAnswer { return &testutil.FakeAnswer{} }
	forgeStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(forgeStore), testutil.DiscardLogger(), testutil.FixedClock())
	if err := configService.RecordDecision(sharedmodels.ConfigDecision{ID: "python_environment.agent-sdk", Values: []string{sharedmodels.ConfirmAnswerYes}}); err != nil {
		t.Fatal(err)
	}
	service := build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		ProcessRunner: runner, ProjectStore: projectStore, Config: configService,
		CurrentTime: testutil.FixedClock(), Environment: []string{"PATH=/usr/bin"},
		InstallLock: deployadapters.NewFileRunLock(lockPath), IsProcessRunning: func(int) bool { return true },
	})

	_, err := service.PrepareProductEnvironment(context.Background(), "agent-sdk", nil)

	var runningError *builderrors.ErrPythonInstallRunning
	if !errors.As(err, &runningError) {
		t.Fatalf("err = %v, want ErrPythonInstallRunning", err)
	}
	if len(runner.Requests) != 0 {
		t.Errorf("expected no npm ci while locked, got %v", runner.CommandLines())
	}
}

// TestAgentSDKPrepareWritesOwnerAndReadyMarks: a successful npm ci writes the owner and ready marks and verifies the pinned package.
func TestAgentSDKPrepareWritesOwnerAndReadyMarks(t *testing.T) {
	projectRoot := t.TempDir()
	projectStore := storage.NewLocalFileStore(projectRoot)
	if err := projectStore.WriteFile("exports/agent-sdk/package.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if err := projectStore.WriteFile("exports/agent-sdk/package-lock.json", []byte("{}")); err != nil {
		t.Fatal(err)
	}
	runner := testutil.NewFakeProcessRunner()
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if strings.Join(request.Command, " ") == "npm ci" {
			if err := projectStore.WriteFile(agentSDKManifestPath, []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332"}`)); err != nil {
				t.Fatal(err)
			}
			return &testutil.FakeAnswer{}
		}
		if isNodeLoadCheck(request) {
			return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("ok\n")}}
		}
		return nil
	}
	service := agentSDKEnvFixture(t, projectStore, runner, true)

	environment, err := service.PrepareProductEnvironment(context.Background(), "agent-sdk", nil)

	if err != nil || environment.Status != types.ProductEnvironmentReady {
		t.Fatalf("environment = %+v, err = %v; want ready", environment, err)
	}
	for _, mark := range []string{"exports/agent-sdk/forge-made.txt", "exports/agent-sdk/forge-ready.txt"} {
		if _, err := os.Stat(filepath.Join(projectRoot, filepath.FromSlash(mark))); err != nil {
			t.Errorf("expected mark %s: %v", mark, err)
		}
	}
	npmCalls := 0
	for _, request := range runner.Requests {
		if strings.Join(request.Command, " ") == "npm ci" {
			npmCalls++
			if request.WorkingDirectory != filepath.Join(projectRoot, "exports", "agent-sdk") {
				t.Errorf("npm ci directory = %q", request.WorkingDirectory)
			}
		}
	}
	if npmCalls != 1 {
		t.Errorf("expected one npm ci, got %d (%v)", npmCalls, runner.CommandLines())
	}
}

// TestAgentSDKPrepareRejectsAnUnpinnedPackageAfterNpm: npm ci ending with another version is not ready.
func TestAgentSDKPrepareRejectsAnUnpinnedPackageAfterNpm(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	runner := testutil.NewFakeProcessRunner()
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if strings.Join(request.Command, " ") == "npm ci" {
			_ = projectStore.WriteFile(agentSDKManifestPath, []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.0.1"}`))
			return &testutil.FakeAnswer{}
		}
		if isNodeLoadCheck(request) {
			return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("ok\n")}}
		}
		return nil
	}
	service := agentSDKEnvFixture(t, projectStore, runner, true)

	_, err := service.PrepareProductEnvironment(context.Background(), "agent-sdk", nil)

	var failed *builderrors.ErrPythonEnvironmentFailed
	if !errors.As(err, &failed) {
		t.Fatalf("err = %v, want ErrPythonEnvironmentFailed", err)
	}
}

// Slice 22 M1: the simple single-agent project ships a complete pinned lock, so the environment service's real
// npm ci installs the pinned Agent SDK into exports/agent-sdk.
func TestAgentSDKSimpleProjectInstallsWithRealNpmCi(t *testing.T) {
	if strings.TrimSpace(os.Getenv("FORGE_REAL_AGENT_SDK_NPM_CI")) == "" {
		t.Skip("FORGE_REAL_AGENT_SDK_NPM_CI is not set; real npm ci over the network is not run in the unit suite")
	}
	if _, err := execLookPath("npm"); err != nil {
		t.Skip("npm is not available")
	}
	if _, err := execLookPath("node"); err != nil {
		t.Skip("node is not available")
	}
	projectRoot := t.TempDir()
	projectStore := storage.NewLocalFileStore(projectRoot)
	if _, err := newAgentSDKRealTargetForTest(t).Compile(newAgentSDKJobSearchSpec(), agentSDKJobSearchIntent(), storage.NewLocalFileStore(filepath.Join(projectRoot, "exports", "agent-sdk"))); err != nil {
		t.Fatalf("compile simple project: %v", err)
	}
	forgeStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(forgeStore), testutil.DiscardLogger(), testutil.FixedClock())
	if err := configService.RecordDecision(sharedmodels.ConfigDecision{ID: "python_environment.agent-sdk", Values: []string{sharedmodels.ConfirmAnswerYes}}); err != nil {
		t.Fatal(err)
	}
	service := build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		ProcessRunner: processadapters.NewProcessRunner(), ProjectStore: projectStore, Config: configService,
		CurrentTime: testutil.FixedClock(), Environment: os.Environ(),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	environment, err := service.PrepareProductEnvironment(ctx, "agent-sdk", nil)

	if err != nil {
		detail := err.Error()
		for _, networkProblem := range []string{"ENOTFOUND", "EAI_AGAIN", "ETIMEDOUT", "ECONNRESET", "network"} {
			if strings.Contains(detail, networkProblem) {
				t.Skipf("npm ci could not reach the registry: %v", err)
			}
		}
		t.Fatalf("real npm ci on the simple project failed: %v", err)
	}
	if environment.Status != types.ProductEnvironmentReady {
		t.Fatalf("environment = %+v, want ready", environment)
	}
	content, err := projectStore.ReadFile(agentSDKManifestPath)
	if err != nil || !strings.Contains(string(content), `"version": "0.3.332"`) {
		t.Errorf("expected the pinned Agent SDK 0.3.332 installed, got %s and %v", content, err)
	}
}

// Slice 22 re-review F3: cancellation during the node load check is returned as the context error, never a reason string.
func TestAgentSDKCheckPropagatesCancellationDuringNodeLoad(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	if err := projectStore.WriteFile(agentSDKManifestPath, []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332"}`)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner := testutil.NewFakeProcessRunner()
	runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if isNodeLoadCheck(request) {
			cancel()
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("cancelled")}}
		}
		return nil
	}
	service := agentSDKEnvFixture(t, projectStore, runner, true)

	environment, err := service.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: "agent-sdk"})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled (environment %+v)", err, environment)
	}
	var cancelled *builderrors.ErrBuildCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("err = %v, want ErrBuildCancelled", err)
	}
}
