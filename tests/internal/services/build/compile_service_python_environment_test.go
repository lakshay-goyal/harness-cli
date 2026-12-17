package build_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// pythonEnvironmentCheckLine is a load check line with an explicit framework_available and framework_version.
func pythonEnvironmentCheckLine(framework string, available bool, version string) string {
	availableText := "false"
	if available {
		availableText = "true"
	}
	return `{"check":"ok","framework":"` + framework + `","nodes":5,"spec_hash":"` + typeScriptTargetTestHash +
		`","framework_available":` + availableText + `,"framework_version":"` + version + `"}`
}

// compileTestEnvironmentPython is the python of the product's environment.
const compileTestEnvironmentPython = "/project/exports/crewai/.venv/bin/python"

// compileWithOutputStore compiles crewai into a given, possibly pre-filled, output store. Its environment is ready.
func compileWithOutputStore(t *testing.T, runner *compileFakeProcessRunner, outputStore *storage.MemoryFileStore, checkEnvironment []string) types.CompileService {
	t.Helper()

	readyEnvironment := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: compileTestEnvironmentPython}}
	return compileWithEnvironment(t, runner, outputStore, checkEnvironment, readyEnvironment)
}

// compileWithEnvironment is compileWithOutputStore with its own answer about the product's environment.
func compileWithEnvironment(t *testing.T, runner *compileFakeProcessRunner, outputStore *storage.MemoryFileStore, checkEnvironment []string,
	environmentChecker types.ProductEnvironmentChecker) types.CompileService {
	t.Helper()

	fixture := newPythonCompileFixture("crewai", runner)
	fixture.pythonCheck.EnvironmentChecker = environmentChecker
	if checkEnvironment != nil {
		fixture.pythonCheck.Environment = checkEnvironment
	}
	compileService, err := compiletarget.NewCompileService(fixture.specService, fixture.intentService, fixture.targets, fixture.projectStore,
		func(directory string) types.FileStore { return outputStore }, fixture.nodeRunner, fixture.pythonCheck, compileTestCheckTimeout,
		slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("could not build the compile service: %v", err)
	}
	return compileService
}

// T7 (S01-107): the load check passes as "ready" only with framework_available true and the pinned version; every
// other answer is "built, not run", never an error and never "ready".
func TestCompilePythonResultIsReadyOnlyWithTheFrameworkAtThePinnedVersion(t *testing.T) {
	pinnedVersion := readFrameworkVersions(t).Frameworks["crewai"].Version
	testCases := []struct {
		name      string
		checkLine string
		wantReady bool
	}{
		{name: "available at the pinned version", checkLine: pythonEnvironmentCheckLine("crewai", true, pinnedVersion), wantReady: true},
		{name: "framework not installed", checkLine: pythonEnvironmentCheckLine("crewai", false, ""), wantReady: false},
		{name: "installed at another version", checkLine: pythonEnvironmentCheckLine("crewai", true, pinnedVersion+".dev1"), wantReady: false},
		{name: "available but no version reported", checkLine: pythonEnvironmentCheckLine("crewai", true, ""), wantReady: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(testCase.checkLine + "\n")}}
			compileService := compileWithOutputStore(t, runner, storage.NewMemoryFileStore(), nil)

			result, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")

			if err != nil {
				t.Fatalf("expected the compile to finish, got %v", err)
			}
			// Read through the JSON of the result, so a missing field is a failed assertion, not a compile error.
			encoded, marshalError := json.Marshal(result)
			if marshalError != nil {
				t.Fatalf("could not encode the result: %v", marshalError)
			}
			var fields map[string]any
			if err := json.Unmarshal(encoded, &fields); err != nil {
				t.Fatalf("could not decode the result: %v", err)
			}
			if notRun, _ := fields["built_not_run"].(bool); notRun == testCase.wantReady {
				t.Errorf("built_not_run = %v in %s, want %v", fields["built_not_run"], encoded, !testCase.wantReady)
			}
		})
	}
}

// T5 (S01-104): the load check starts the python of the product's environment when that is ready.
func TestCompilePythonLoadCheckStartsTheEnvironmentPython(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(pythonEnvironmentCheckLine("crewai", false, "") + "\n")}}
	compileService := compileWithOutputStore(t, runner, outputStore, nil)

	_, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")

	if err != nil {
		t.Fatalf("expected the compile to pass, got %v", err)
	}
	if len(runner.requests) != 1 || len(runner.requests[0].Command) != 3 {
		t.Fatalf("expected one run of three words, got %v", runner.requests)
	}
	command := runner.requests[0].Command
	if command[0] != compileTestEnvironmentPython || !reflect.DeepEqual(command[1:], []string{"main.py", "--check"}) {
		t.Errorf("command = %v, want the environment python and main.py --check", command)
	}
}

// T5 (S01-103, S01-149): the load check never gets PYTHONPATH or VIRTUAL_ENV, even when Forge's own environment has them.
func TestCompilePythonLoadCheckGetsNeitherPythonPathNorVirtualEnv(t *testing.T) {
	runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(pythonEnvironmentCheckLine("crewai", false, "") + "\n")}}
	shellEnvironment := []string{"PATH=/usr/bin", "PYTHONPATH=/users/stuff", "VIRTUAL_ENV=/users/venv", "PYTHONDONTWRITEBYTECODE=1"}
	compileService := compileWithOutputStore(t, runner, storage.NewMemoryFileStore(), shellEnvironment)

	_, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")

	if err != nil {
		t.Fatalf("expected the compile to finish, got %v", err)
	}
	for _, entry := range runner.requests[0].Env {
		if strings.HasPrefix(entry, "PYTHONPATH=") || strings.HasPrefix(entry, "VIRTUAL_ENV=") {
			t.Errorf("the check must not get %q", entry)
		}
	}
}

// D85, V02 to V04: the load check says "passed" only when the one check says the environment is ready, whatever
// main.py --check prints. Otherwise it keeps the reason and starts the configured python, never the broken one.
func TestCompilePythonResultIsNotRunWhenTheEnvironmentIsNotReady(t *testing.T) {
	pinnedVersion := readFrameworkVersions(t).Frameworks["crewai"].Version
	for _, status := range []string{types.ProductEnvironmentNotReady, types.ProductEnvironmentNotAllowed} {
		t.Run(status, func(t *testing.T) {
			runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(pythonEnvironmentCheckLine("crewai", true, pinnedVersion) + "\n")}}
			checker := &testutil.FakeProductEnvironmentService{Checked: types.ProductEnvironment{Status: status, Reason: "pydantic is not installed"}}
			compileService := compileWithEnvironment(t, runner, storage.NewMemoryFileStore(), nil, checker)

			result, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")

			if err != nil || !result.BuiltNotRun || result.Checked || result.NotRunReason != "not checked: pydantic is not installed" {
				t.Errorf("result = %+v, err = %v; want not checked built-not-run with the prefixed reason", result, err)
			}
			if len(runner.requests) != 1 || runner.requests[0].Command[0] != "python3" {
				t.Errorf("ran %v, want only the configured python", runner.requests)
			}
		})
	}
}

// D86: a FORGE_PYTHON_COMMAND that does not fit ends the load check with the error of the check.
func TestCompilePythonStopsWhenTheEnvironmentCheckFails(t *testing.T) {
	checkError := errors.New("stand-in for ErrFrameworkRuntimeMissing")
	runner := &compileFakeProcessRunner{}
	compileService := compileWithEnvironment(t, runner, storage.NewMemoryFileStore(), nil, &testutil.FakeProductEnvironmentService{CheckError: checkError})

	_, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")

	if !errors.Is(err, checkError) || len(runner.requests) != 0 {
		t.Errorf("err = %v after %d starts, want the check's error and no start", err, len(runner.requests))
	}
}
