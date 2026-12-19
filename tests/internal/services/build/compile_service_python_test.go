package build_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// compileFakeProcessRunner answers the python check with a fixed result or error and records the request.
type compileFakeProcessRunner struct {
	result   types.ProcessResult
	err      error
	requests []types.ProcessRequest
}

// Run records the request and returns the fixed answer.
func (runner *compileFakeProcessRunner) Run(ctx context.Context, request types.ProcessRequest) (types.ProcessResult, error) {
	runner.requests = append(runner.requests, request)
	return runner.result, runner.err
}

// LookPath is not used by the compile check.
func (runner *compileFakeProcessRunner) LookPath(program string) (string, error) {
	return program, nil
}

// compilePythonCheckLine is the check line a good python export prints for the fake target's result.
func compilePythonCheckLine(framework string) string {
	version := ""
	if pinned, err := shared.FrameworkVersionOf(framework); err == nil {
		version = pinned.Version
	}
	return `{"check":"ok","framework":"` + framework + `","nodes":5,"spec_hash":"` + typeScriptTargetTestHash + `","framework_available":true,"framework_version":"` + version + `"}`
}

// newPythonCompileFixture is a compile fixture with one python-family fake target and a fake python.
func newPythonCompileFixture(framework string, runner *compileFakeProcessRunner) *compileServiceFixture {
	fixture := newCompileServiceFixture()
	fixture.targets = append(fixture.targets, &compileFakeTarget{name: framework})
	fixture.pythonCheck = types.PythonCheckSettings{
		ProcessRunner: runner, Command: "python3", Environment: []string{"PATH=/usr/bin", "PYTHONDONTWRITEBYTECODE=1"},
		EnvironmentChecker: &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: "python3"}},
	}
	return fixture
}

func TestCompilePythonTargetRunsTheLoadCheckInTheOutputFolder(t *testing.T) {
	runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(compilePythonCheckLine("crewai") + "\n")}}
	fixture := newPythonCompileFixture("crewai", runner)
	compileService := fixture.build(t)

	result, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")

	if err != nil {
		t.Fatalf("expected the python check to pass, got %v", err)
	}
	if !result.Checked || result.NodeVersion != "" {
		t.Errorf("expected a checked result without a node version, got %+v", result)
	}
	if len(runner.requests) != 1 {
		t.Fatalf("expected one python run, got %d", len(runner.requests))
	}
	request := runner.requests[0]
	if !reflect.DeepEqual(request.Command, []string{"python3", "main.py", "--check"}) || request.Timeout != compileTestCheckTimeout {
		t.Errorf("expected python3 main.py --check with the check timeout, got %v %v", request.Command, request.Timeout)
	}
	if request.WorkingDirectory != fixture.outputStores["/project/exports/crewai"].RootDirectory() {
		t.Errorf("expected the check to run in the output folder, got %q", request.WorkingDirectory)
	}
	if fixture.nodeRunner.versionCalls != 0 {
		t.Errorf("expected no node version check for a python target")
	}
	if !reflect.DeepEqual(request.Env, []string{"PATH=/usr/bin", "PYTHONDONTWRITEBYTECODE=1"}) {
		t.Errorf("expected only the configured check environment, got %q", request.Env)
	}
}

// Review F12: with no configured environment the check still gets an empty one, never Forge's own.
func TestCompilePythonCheckNeverInheritsForgesEnvironment(t *testing.T) {
	runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(compilePythonCheckLine("python") + "\n")}}
	fixture := newPythonCompileFixture("python", runner)
	fixture.pythonCheck.Environment = nil
	compileService := fixture.build(t)

	_, err := compileService.Compile(context.Background(), "python", "/project/exports/python")

	if err != nil {
		t.Fatalf("expected the check to pass, got %v", err)
	}
	if runner.requests[0].Env == nil || len(runner.requests[0].Env) != 0 {
		t.Errorf("expected an empty, non-nil environment, got %#v", runner.requests[0].Env)
	}
}

// Review F06: without --out a python-family project goes to exports/<target>, never into the project root, where
// its README.md and requirements.txt would replace the user's own files.
func TestCompilePythonTargetWithoutOutWritesIntoTheExportFolder(t *testing.T) {
	runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(compilePythonCheckLine("langgraph") + "\n")}}
	fixture := newPythonCompileFixture("langgraph", runner)
	compileService := fixture.build(t)

	_, err := compileService.Compile(context.Background(), "langgraph", "")

	if err != nil {
		t.Fatalf("expected the compile to pass, got %v", err)
	}
	wantDirectory := filepath.Join(fixture.projectStore.RootDirectory(), "exports", "langgraph")
	if !reflect.DeepEqual(fixture.openedDirectories, []string{wantDirectory}) {
		t.Errorf("expected only %q opened, got %v", wantDirectory, fixture.openedDirectories)
	}
	compileExpectProjectStoreEmpty(t, fixture)
}

func TestCompilePythonTargetFailsWhenTheCheckDoesNotPass(t *testing.T) {
	testCases := []struct {
		name         string
		runner       *compileFakeProcessRunner
		wantExitCode int
		wantCode     string
	}{
		{name: "python exits non-zero", runner: &compileFakeProcessRunner{result: types.ProcessResult{ExitCode: 1, Stderr: []byte("Traceback\nSyntaxError: bad\n")}}, wantExitCode: sharederrors.ExitCodeCheckFailed, wantCode: "python_check_failed"},
		{name: "wrong framework in the line", runner: &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(compilePythonCheckLine("python"))}}, wantExitCode: sharederrors.ExitCodeCheckFailed, wantCode: "python_check_failed"},
		{name: "not json", runner: &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte("hello")}}, wantExitCode: sharederrors.ExitCodeCheckFailed, wantCode: "python_check_failed"},
		{name: "timeout", runner: &compileFakeProcessRunner{err: context.DeadlineExceeded}, wantExitCode: sharederrors.ExitCodeCheckFailed, wantCode: "python_check_failed"},
		{name: "python missing", runner: &compileFakeProcessRunner{err: errors.New("exec: python3: not found")}, wantExitCode: sharederrors.ExitCodeDependencyUnavailable, wantCode: "python_not_installed"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPythonCompileFixture("langgraph", testCase.runner)
			compileService := fixture.build(t)

			_, err := compileService.Compile(context.Background(), "langgraph", "/project/exports/langgraph")

			if sharederrors.ExitCodeFor(err) != testCase.wantExitCode {
				t.Errorf("expected exit %d, got %d (%v)", testCase.wantExitCode, sharederrors.ExitCodeFor(err), err)
			}
			var codedError interface{ ErrorCode() string }
			if !errors.As(err, &codedError) || codedError.ErrorCode() != testCase.wantCode {
				t.Errorf("expected error code %q, got %v", testCase.wantCode, err)
			}
		})
	}
}

func TestCompilePythonTargetWithoutAProcessRunnerIsPythonNotInstalled(t *testing.T) {
	fixture := newCompileServiceFixture()
	fixture.targets = append(fixture.targets, &compileFakeTarget{name: "python"})
	compileService := fixture.build(t)

	_, err := compileService.Compile(context.Background(), "python", "/project/exports/python")

	var notInstalled *builderrors.ErrPythonNotInstalled
	if !errors.As(err, &notInstalled) {
		t.Errorf("expected ErrPythonNotInstalled, got %v", err)
	}
}

// Review F02: the dry run compiles into memory only, and passes the target's refusal through.
func TestCheckTargetCanCompileWritesNothingAndReturnsTheTargetsRefusal(t *testing.T) {
	refusal := builderrors.NewErrRenderingTemplate("agent-sdk", errors.New("the spec has more than one agent"))
	testCases := []struct {
		name       string
		targetName string
		targetErr  error
		check      func(err error) bool
	}{
		{name: "compiles", targetName: "agent-sdk", check: func(err error) bool { return err == nil }},
		{name: "target refuses the spec", targetName: "agent-sdk", targetErr: refusal, check: func(err error) bool { return errors.Is(err, refusal) }},
		{name: "unknown target", targetName: "cobol", check: func(err error) bool {
			var target *builderrors.ErrUnknownCompileTarget
			return errors.As(err, &target)
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newCompileServiceFixture()
			agentTarget := &compileFakeTarget{name: "agent-sdk", err: testCase.targetErr}
			fixture.targets = append(fixture.targets, agentTarget)
			compileService := fixture.build(t)

			err := compileService.CheckTargetCanCompile(testCase.targetName, newXPostingCompileSpec(), testutil.NewJobSearchIntent())

			if !testCase.check(err) {
				t.Errorf("unexpected error: %v", err)
			}
			if len(fixture.openedDirectories) != 0 || len(fixture.nodeRunner.runRequests) != 0 {
				t.Errorf("expected no folder opened and no load check, got %v %d", fixture.openedDirectories, len(fixture.nodeRunner.runRequests))
			}
			compileExpectProjectStoreEmpty(t, fixture)
		})
	}
}
