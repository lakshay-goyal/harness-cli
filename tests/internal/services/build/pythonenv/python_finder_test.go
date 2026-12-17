package pythonenv_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// pythonFinderFixture is a computer with chosen programs: no program is ever started.
type pythonFinderFixture struct {
	runner         *testutil.FakeProcessRunner
	projectStore   *storage.MemoryFileStore
	versionOutputs map[string]string // program or path -> what --version prints
	uvFindOutput   string            // what `uv python find` prints; "" = uv finds nothing
	forcedCommand  string
	// projectEnvironmentVersion is what any <something>/.venv/bin/python prints for --version ("" = not started).
	projectEnvironmentVersion string
}

// newPythonFinderFixture returns a computer with no Python and no uv.
func newPythonFinderFixture() *pythonFinderFixture {
	fixture := &pythonFinderFixture{
		runner:         testutil.NewFakeProcessRunner(),
		projectStore:   storage.NewMemoryFileStore(),
		versionOutputs: map[string]string{},
	}
	fixture.runner.Handler = fixture.answer
	return fixture
}

// addProgram puts a program on PATH, found by name and by full path, printing versionLine for --version.
func (fixture *pythonFinderFixture) addProgram(name string, versionLine string) string {
	path := "/usr/bin/" + name
	fixture.runner.Paths[name] = path
	fixture.versionOutputs[name] = versionLine
	fixture.versionOutputs[path] = versionLine
	return path
}

// addUv puts uv on PATH; findOutput is the path `uv python find` prints (blank = uv finds nothing), and its version
// is printed for that path.
func (fixture *pythonFinderFixture) addUv(findOutput string, versionLine string) {
	fixture.runner.Paths["uv"] = "/usr/bin/uv"
	fixture.uvFindOutput = findOutput
	if findOutput != "" {
		fixture.versionOutputs[findOutput] = versionLine
	}
}

// addProjectEnvironment creates exports/<framework>/.venv/bin/python printing versionLine.
func (fixture *pythonFinderFixture) addProjectEnvironment(t *testing.T, framework string, versionLine string) string {
	t.Helper()

	relativePath := "exports/" + framework + "/.venv/bin/python"
	if err := fixture.projectStore.WriteFile(relativePath, []byte("#!python\n")); err != nil {
		t.Fatalf("could not write the environment python: %v", err)
	}
	fixture.projectEnvironmentVersion = versionLine
	return filepath.Join(fixture.projectStore.RootDirectory(), filepath.FromSlash(relativePath))
}

// answer plays --version and `uv python find`; any other command is "not found".
func (fixture *pythonFinderFixture) answer(request types.ProcessRequest) *testutil.FakeAnswer {
	command := request.Command
	if len(command) == 2 && command[1] == "--version" {
		output, known := fixture.versionOutputs[command[0]]
		if !known && strings.HasSuffix(filepath.ToSlash(command[0]), "/.venv/bin/python") && fixture.projectEnvironmentVersion != "" {
			output, known = fixture.projectEnvironmentVersion, true
		}
		if !known {
			return nil
		}
		return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte(output + "\n")}}
	}
	if len(command) >= 3 && command[0] == "uv" && command[1] == "python" && command[2] == "find" {
		if fixture.uvFindOutput == "" {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 2, Stderr: []byte("no interpreter found")}}
		}
		return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte(fixture.uvFindOutput + "\n")}}
	}
	return nil
}

// finder builds the real finder on the fixture.
func (fixture *pythonFinderFixture) finder() types.PythonFinder {
	return build.NewPythonFinder(types.PythonFinderDependencies{
		ProcessRunner: fixture.runner,
		ProjectStore:  fixture.projectStore,
		ForcedCommand: fixture.forcedCommand,
	})
}

// T1 (S01-096 to S01-100): each place of the order finds a fitting Python, and the first fitting one wins.
func TestFindPythonForTakesTheFirstFittingPlaceInOrder(t *testing.T) {
	testCases := []struct {
		name       string
		arrange    func(t *testing.T, fixture *pythonFinderFixture) (wantPath string)
		wantSource string
		wantPrefix string
	}{
		{name: "FORGE_PYTHON_COMMAND first", wantSource: types.PythonSourceForcedCommand, wantPrefix: "3.12", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.forcedCommand = "/opt/forced/python"
			fixture.versionOutputs["/opt/forced/python"] = "Python 3.12.4"
			fixture.runner.Paths["/opt/forced/python"] = "/opt/forced/python"
			fixture.addProgram("python3.12", "Python 3.12.1")
			fixture.addProjectEnvironment(t, "crewai", "Python 3.12.2")
			return "/opt/forced/python"
		}},
		{name: "the project's own environment before PATH", wantSource: types.PythonSourceProjectEnvironment, wantPrefix: "3.13", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.addProgram("python3.12", "Python 3.12.1")
			return fixture.addProjectEnvironment(t, "crewai", "Python 3.13.1")
		}},
		{name: "python3.12 before python3.13, python3.11 and python3", wantSource: types.PythonSourcePath, wantPrefix: "3.12", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.addProgram("python3", "Python 3.12.9")
			fixture.addProgram("python3.11", "Python 3.11.9")
			fixture.addProgram("python3.13", "Python 3.13.1")
			return fixture.addProgram("python3.12", "Python 3.12.1")
		}},
		{name: "python3.13 before python3.11", wantSource: types.PythonSourcePath, wantPrefix: "3.13", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.addProgram("python3.11", "Python 3.11.9")
			return fixture.addProgram("python3.13", "Python 3.13.1")
		}},
		{name: "python3.11 before python3", wantSource: types.PythonSourcePath, wantPrefix: "3.11", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.addProgram("python3", "Python 3.12.9")
			return fixture.addProgram("python3.11", "Python 3.11.9")
		}},
		{name: "plain python3 that fits", wantSource: types.PythonSourcePath, wantPrefix: "3.12", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			return fixture.addProgram("python3", "Python 3.12.9")
		}},
		{name: "uv python find when nothing on PATH fits", wantSource: types.PythonSourceUv, wantPrefix: "3.12", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.addProgram("python3", "Python 3.15.0")
			fixture.addUv("/home/me/.local/share/uv/python/cpython-3.12/bin/python3", "Python 3.12.7")
			return "/home/me/.local/share/uv/python/cpython-3.12/bin/python3"
		}},
		{name: "a release candidate suffix is read as its version", wantSource: types.PythonSourcePath, wantPrefix: "3.13", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			return fixture.addProgram("python3.13", "Python 3.13.0rc1")
		}},
		{name: "a program with odd output is skipped", wantSource: types.PythonSourcePath, wantPrefix: "3.13", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.addProgram("python3.12", "this is not a version")
			return fixture.addProgram("python3.13", "Python 3.13.1")
		}},
		{name: "a Python that is too new is skipped", wantSource: types.PythonSourcePath, wantPrefix: "3.11", arrange: func(t *testing.T, fixture *pythonFinderFixture) string {
			t.Helper()
			fixture.addProgram("python3.12", "Python 3.15.0")
			return fixture.addProgram("python3.11", "Python 3.11.9")
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPythonFinderFixture()
			wantPath := testCase.arrange(t, fixture)

			found, err := fixture.finder().FindPythonFor(context.Background(), "crewai")

			if err != nil {
				t.Fatalf("expected a fitting Python, got %v", err)
			}
			if found.Path != wantPath && filepath.Base(found.Path) != filepath.Base(wantPath) {
				t.Errorf("path = %q, want %q", found.Path, wantPath)
			}
			if found.Source != testCase.wantSource || !strings.HasPrefix(found.Version, testCase.wantPrefix) {
				t.Errorf("source = %q, version = %q; want source %q and version %s…", found.Source, found.Version, testCase.wantSource, testCase.wantPrefix)
			}
		})
	}
}

// T1: the uv place asks for the framework's own range.
func TestFindPythonForAsksUvForTheRangeOfTheFramework(t *testing.T) {
	fixture := newPythonFinderFixture()
	fixture.addUv("/uv/python3.12", "Python 3.12.7")

	_, err := fixture.finder().FindPythonFor(context.Background(), "crewai")

	if err != nil {
		t.Fatalf("expected uv's Python, got %v", err)
	}
	if !strings.Contains(strings.Join(fixture.runner.CommandLines(), "\n"), "uv python find >=3.11,<3.14") {
		t.Errorf("expected `uv python find >=3.11,<3.14`, got %q", fixture.runner.CommandLines())
	}
}

// T2 (S01-132, S01-119, S01-150): only Python 3.15 and no uv: no fit, exit 9, and the message says what to install.
func TestFindPythonForWithOnlyPython315AndNoUvIsRuntimeMissing(t *testing.T) {
	fixture := newPythonFinderFixture()
	fixture.addProgram("python3", "Python 3.15.0")

	_, err := fixture.finder().FindPythonFor(context.Background(), "crewai")

	var missing *sharederrors.ErrFrameworkRuntimeMissing
	if !errors.As(err, &missing) {
		t.Fatalf("expected ErrFrameworkRuntimeMissing, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable || missing.ErrorCode() != "framework_runtime_missing" {
		t.Errorf("exit = %d, code = %q; want 9 and framework_runtime_missing", sharederrors.ExitCodeFor(err), missing.ErrorCode())
	}
	if !strings.Contains(err.Error(), "3.12") || !strings.Contains(err.Error(), "uv") {
		t.Errorf("expected the message to name Python 3.12 and uv, got %q", err.Error())
	}
}

// T2 (S01-150): with uv but no fitting Python, the message holds the exact uv command.
func TestFindPythonForWithUvButNoFittingPythonNamesTheInstallCommand(t *testing.T) {
	fixture := newPythonFinderFixture()
	fixture.addProgram("python3", "Python 3.15.0")
	fixture.addUv("", "")

	_, err := fixture.finder().FindPythonFor(context.Background(), "crewai")

	var missing *sharederrors.ErrFrameworkRuntimeMissing
	if !errors.As(err, &missing) {
		t.Fatalf("expected ErrFrameworkRuntimeMissing, got %v", err)
	}
	if !strings.Contains(err.Error(), "uv python install 3.12") {
		t.Errorf("expected the message to hold `uv python install 3.12`, got %q", err.Error())
	}
}

// T2 (S01-132): with Python 3.15 on PATH and uv knowing a 3.12, the 3.12 is found and used.
func TestFindPythonForWithPython315AndUvPython312UsesUvsPython(t *testing.T) {
	fixture := newPythonFinderFixture()
	fixture.addProgram("python3", "Python 3.15.0")
	fixture.addUv("/uv/cpython-3.12/bin/python3", "Python 3.12.7")

	found, err := fixture.finder().FindPythonFor(context.Background(), "crewai")

	if err != nil || found.Path != "/uv/cpython-3.12/bin/python3" || found.Source != types.PythonSourceUv {
		t.Errorf("found = %+v, err = %v; want uv's 3.12", found, err)
	}
}

// T3 (S01-133, S01-097): FORGE_PYTHON_COMMAND that does not fit is an error for CrewAI, never replaced, and fine for python.
func TestFindPythonForForcedCommandThatDoesNotFit(t *testing.T) {
	arrange := func() *pythonFinderFixture {
		fixture := newPythonFinderFixture()
		fixture.forcedCommand = "/opt/py315/python"
		fixture.runner.Paths["/opt/py315/python"] = "/opt/py315/python"
		fixture.versionOutputs["/opt/py315/python"] = "Python 3.15.0"
		fixture.addProgram("python3.12", "Python 3.12.1")
		return fixture
	}

	t.Run("crewai: an error that names the command, no silent replacement", func(t *testing.T) {
		fixture := arrange()

		found, err := fixture.finder().FindPythonFor(context.Background(), "crewai")

		var missing *sharederrors.ErrFrameworkRuntimeMissing
		if !errors.As(err, &missing) || !strings.Contains(err.Error(), "FORGE_PYTHON_COMMAND") || !strings.Contains(err.Error(), "3.15") {
			t.Fatalf("found = %+v, err = %v; want an error that names FORGE_PYTHON_COMMAND and 3.15", found, err)
		}
	})
	t.Run("python: blank upper limit, the command works", func(t *testing.T) {
		fixture := arrange()

		found, err := fixture.finder().FindPythonFor(context.Background(), "python")

		if err != nil || found.Path != "/opt/py315/python" || found.Source != types.PythonSourceForcedCommand {
			t.Errorf("found = %+v, err = %v; want the forced 3.15 for python", found, err)
		}
	})
	t.Run("a forced command that cannot start is an error too", func(t *testing.T) {
		fixture := newPythonFinderFixture()
		fixture.forcedCommand = "/nowhere/python"
		fixture.addProgram("python3.12", "Python 3.12.1")

		_, err := fixture.finder().FindPythonFor(context.Background(), "langgraph")

		var missing *sharederrors.ErrFrameworkRuntimeMissing
		if !errors.As(err, &missing) {
			t.Errorf("expected ErrFrameworkRuntimeMissing, got %v", err)
		}
	})
}

// T1: python, the only framework without an upper limit, also takes the plain python3 of 3.15.
func TestFindPythonForPythonHasNoUpperLimit(t *testing.T) {
	fixture := newPythonFinderFixture()
	fixture.addProgram("python3", "Python 3.15.0")

	found, err := fixture.finder().FindPythonFor(context.Background(), "python")

	if err != nil || !strings.HasPrefix(found.Version, "3.15") {
		t.Errorf("found = %+v, err = %v; want 3.15", found, err)
	}
}

// T1: a Python below the minimum never fits, for any framework.
func TestFindPythonForRefusesPythonBelowTheMinimum(t *testing.T) {
	fixture := newPythonFinderFixture()
	fixture.addProgram("python3", "Python 3.9.6")

	_, err := fixture.finder().FindPythonFor(context.Background(), "python")

	var missing *sharederrors.ErrFrameworkRuntimeMissing
	if !errors.As(err, &missing) {
		t.Errorf("expected ErrFrameworkRuntimeMissing, got %v", err)
	}
}
