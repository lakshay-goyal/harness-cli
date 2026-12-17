package build_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/storage"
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

// compileWithOutputStore compiles crewai into a given, possibly pre-filled, output store.
func compileWithOutputStore(t *testing.T, runner *compileFakeProcessRunner, outputStore *storage.MemoryFileStore, checkEnvironment []string) types.CompileService {
	t.Helper()

	fixture := newPythonCompileFixture("crewai", runner)
	if checkEnvironment != nil {
		fixture.pythonCheck.Environment = checkEnvironment
	}
	compileService, err := compiletarget.NewCompileService(fixture.specService, fixture.intentService, fixture.targets, fixture.projectStore,
		func(directory string) types.FileStore { return outputStore }, fixture.nodeRunner, fixture.pythonCheck, compileTestCheckTimeout,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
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

// T5 (S01-104): the load check starts the python of the export's own environment when there is one.
func TestCompilePythonLoadCheckStartsTheEnvironmentPython(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	if err := outputStore.WriteFile(".venv/bin/python", []byte("#!python\n")); err != nil {
		t.Fatal(err)
	}
	runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(pythonEnvironmentCheckLine("crewai", false, "") + "\n")}}
	compileService := compileWithOutputStore(t, runner, outputStore, nil)

	_, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")

	if err != nil {
		t.Fatalf("expected the compile to pass, got %v", err)
	}
	// The store here is in memory, so only the end of the program path is checked.
	if len(runner.requests) != 1 || len(runner.requests[0].Command) != 3 {
		t.Fatalf("expected one run of three words, got %v", runner.requests)
	}
	command := runner.requests[0].Command
	if !strings.HasSuffix(filepath.ToSlash(command[0]), "/.venv/bin/python") || !reflect.DeepEqual(command[1:], []string{"main.py", "--check"}) {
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
