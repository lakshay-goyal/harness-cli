package pythonenv_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// fakePythonFinder is a types.PythonFinder with a fixed answer.
type fakePythonFinder struct {
	Found types.FoundPython
	Err   error
	Asked []string
}

// FindPythonFor records the framework and returns the fixed answer.
func (finder *fakePythonFinder) FindPythonFor(ctx context.Context, framework string) (types.FoundPython, error) {
	finder.Asked = append(finder.Asked, framework)
	return finder.Found, finder.Err
}

// environmentFixture is a project with a fake computer: it plays `venv`, `install` and `--version` of the new
// environment's python, and nothing else. Nothing is ever started for real.
type environmentFixture struct {
	runner         *testutil.FakeProcessRunner
	finder         *fakePythonFinder
	projectStore   *storage.MemoryFileStore
	forgeStore     *storage.MemoryFileStore
	failInstall    bool
	brokenVersion  bool // the environment's python exists but `--version` fails
	createdCounter int
}

const environmentTestPythonRelativePath = "exports/crewai/.venv/bin/python"

// newEnvironmentFixture returns a computer with a fitting Python 3.12 and no uv.
func newEnvironmentFixture() *environmentFixture {
	fixture := &environmentFixture{
		runner:       testutil.NewFakeProcessRunner(),
		finder:       &fakePythonFinder{Found: types.FoundPython{Path: "/usr/bin/python3.12", Version: "3.12.4", Source: types.PythonSourcePath}},
		projectStore: storage.NewMemoryFileStore(),
		forgeStore:   storage.NewMemoryFileStore(),
	}
	fixture.runner.Handler = fixture.answer
	return fixture
}

// venvPython is the full path of the python inside the product environment.
func (fixture *environmentFixture) venvPython() string {
	return filepath.Join(fixture.projectStore.RootDirectory(), filepath.FromSlash(environmentTestPythonRelativePath))
}

// createsEnvironment reports whether a command makes an environment: `python -m venv …` or `uv venv …`. It looks for
// the word venv, because the path of the environment's own python also contains "venv".
func createsEnvironment(command []string) bool {
	for _, word := range command {
		if word == "venv" {
			return true
		}
	}
	return false
}

// answer plays the three kinds of command the service may start.
func (fixture *environmentFixture) answer(request types.ProcessRequest) *testutil.FakeAnswer {
	line := strings.Join(request.Command, " ")
	if createsEnvironment(request.Command) {
		fixture.createdCounter++
		_ = fixture.projectStore.WriteFile(environmentTestPythonRelativePath, []byte("#!python\n"))
		return &testutil.FakeAnswer{}
	}
	if strings.Contains(line, "install") {
		if fixture.failInstall {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("ERROR: no matching distribution")}}
		}
		return &testutil.FakeAnswer{}
	}
	if strings.HasSuffix(line, "--version") && strings.HasSuffix(filepath.ToSlash(request.Command[0]), "/.venv/bin/python") {
		if fixture.brokenVersion {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("bad interpreter")}}
		}
		return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("Python 3.12.4\n")}}
	}
	if strings.Contains(line, "freeze") || strings.Contains(line, "list") {
		return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte(fixture.installedPackages())}}
	}
	return &testutil.FakeAnswer{}
}

// installedPackages is what a freeze prints after the pinned packages went in: every pin, in `name==version` form,
// taken from the arguments of the install command that ran.
func (fixture *environmentFixture) installedPackages() string {
	pins := []string{}
	for _, request := range fixture.runner.Requests {
		for _, argument := range request.Command {
			if strings.Contains(argument, "==") {
				pins = append(pins, argument)
			}
		}
	}
	return strings.Join(pins, "\n") + "\n"
}

// service builds the real service on the fixture.
func (fixture *environmentFixture) service() types.ProductEnvironmentService {
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore), testutil.DiscardLogger(), testutil.FixedClock())
	return build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		PythonFinder:  fixture.finder,
		ProcessRunner: fixture.runner,
		ProjectStore:  fixture.projectStore,
		Config:        configService,
	})
}

// installCommands returns the recorded commands that install packages.
func (fixture *environmentFixture) installCommands() []types.ProcessRequest {
	commands := []types.ProcessRequest{}
	for _, request := range fixture.runner.Requests {
		if strings.Contains(strings.Join(request.Command, " "), "install") {
			commands = append(commands, request)
		}
	}
	return commands
}

// requireNoInstall fails the test when any command created an environment or installed packages.
func (fixture *environmentFixture) requireNothingChanged(t *testing.T) {
	t.Helper()

	for _, request := range fixture.runner.Requests {
		if line := strings.Join(request.Command, " "); createsEnvironment(request.Command) || strings.Contains(line, "install") {
			t.Errorf("expected no environment change, but ran %q", line)
		}
	}
}

// T4 (S01-024, S01-102, S01-142, S01-152): one yes creates exports/crewai/.venv with the found Python and installs
// the pinned packages there, never into the system Python.
func TestPrepareProductEnvironmentAfterAYesCreatesTheEnvironmentAndInstallsPins(t *testing.T) {
	fixture := newEnvironmentFixture()
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if environment.Status != types.ProductEnvironmentReady || !strings.HasSuffix(filepath.ToSlash(environment.PythonPath), "/exports/crewai/.venv/bin/python") || !strings.HasPrefix(environment.PythonVersion, "3.12") {
		t.Errorf("environment = %+v, want ready with %s and Python 3.12", environment, fixture.venvPython())
	}
	if len(prompter.Questions) != 1 || prompter.Questions[0].Kind != sharedmodels.QuestionKindConfirm {
		t.Fatalf("expected one confirm question, got %+v", prompter.Questions)
	}
	installs := fixture.installCommands()
	if len(installs) != 1 {
		t.Fatalf("expected one install command, got %d (%q)", len(installs), fixture.runner.CommandLines())
	}
	installLine := strings.Join(installs[0].Command, " ")
	if !strings.Contains(installLine, "crewai==") || strings.Contains(installLine, ">=") {
		t.Errorf("expected pinned crewai== in %q", installLine)
	}
	onlyIntoTheEnvironment := strings.Contains(filepath.ToSlash(installLine), "exports/crewai/.venv")
	if !onlyIntoTheEnvironment {
		t.Errorf("expected the install to target %s, got %q", fixture.venvPython(), installLine)
	}
}

// T4 (S01-102): with uv on the computer the install goes through uv, still into the environment.
func TestPrepareProductEnvironmentWithUvInstallsThroughUvIntoTheEnvironment(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.runner.Paths["uv"] = "/usr/bin/uv"
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	installs := fixture.installCommands()
	if len(installs) != 1 || !strings.Contains(filepath.ToSlash(strings.Join(installs[0].Command, " ")), "exports/crewai/.venv") {
		t.Errorf("expected one uv install aimed at %s, got %q", fixture.venvPython(), fixture.runner.CommandLines())
	}
}

// T4 (S01-142): the yes is saved as a decision, and a second build neither asks nor installs again.
func TestPrepareProductEnvironmentTwiceAsksOnceAndReusesTheEnvironment(t *testing.T) {
	fixture := newEnvironmentFixture()
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}
	service := fixture.service()
	if _, err := service.PrepareProductEnvironment(context.Background(), "crewai", prompter); err != nil {
		t.Fatalf("first build: %v", err)
	}
	commandsBefore := len(fixture.runner.Requests)

	second, err := service.PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err != nil {
		t.Fatalf("second build: %v", err)
	}
	if len(prompter.Questions) != 1 {
		t.Errorf("expected the question once, got %d", len(prompter.Questions))
	}
	if second.Status != types.ProductEnvironmentReady || !second.Reused {
		t.Errorf("second = %+v, want a reused ready environment", second)
	}
	for _, request := range fixture.runner.Requests[commandsBefore:] {
		if line := strings.Join(request.Command, " "); createsEnvironment(request.Command) || strings.Contains(line, "install") {
			t.Errorf("expected no create or install on the second build, ran %q", line)
		}
	}
}

// T4 (S01-142): the recorded yes also lets a later headless build install without a prompter.
func TestPrepareProductEnvironmentHeadlessUsesTheRecordedYes(t *testing.T) {
	fixture := newEnvironmentFixture()
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}
	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter); err != nil {
		t.Fatalf("first build: %v", err)
	}
	if err := fixture.projectStore.DeleteFile(environmentTestPythonRelativePath); err != nil {
		t.Fatalf("could not remove the environment: %v", err)
	}

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil)

	if err != nil || environment.Status != types.ProductEnvironmentReady {
		t.Errorf("environment = %+v, err = %v; want ready from the recorded yes", environment, err)
	}
}

// T4 (S01-024): a no installs nothing and says so; it is a result, not an error.
func TestPrepareProductEnvironmentAfterANoInstallsNothing(t *testing.T) {
	fixture := newEnvironmentFixture()
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerNo}}

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err != nil || environment.Status != types.ProductEnvironmentNotInstalled {
		t.Errorf("environment = %+v, err = %v; want not installed and no error", environment, err)
	}
	fixture.requireNothingChanged(t)
}

// T4: headless (no prompter) and no recorded yes: nothing is installed, and the result says so.
func TestPrepareProductEnvironmentHeadlessWithoutARecordedYesInstallsNothing(t *testing.T) {
	fixture := newEnvironmentFixture()

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil)

	if err != nil || environment.Status != types.ProductEnvironmentNotInstalled {
		t.Errorf("environment = %+v, err = %v; want not installed and no error", environment, err)
	}
	fixture.requireNothingChanged(t)
}

// T4: a failed install is an error with a reason, and no half environment counts as ready: the next build starts again.
func TestPrepareProductEnvironmentWithAFailedInstallLeavesNothingMarkedReady(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.failInstall = true
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}
	service := fixture.service()

	environment, err := service.PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err == nil || environment.Status == types.ProductEnvironmentReady {
		t.Fatalf("environment = %+v, err = %v; want an error and no ready environment", environment, err)
	}
	if !strings.Contains(err.Error(), "no matching distribution") {
		t.Errorf("expected the installer's reason in %q", err.Error())
	}
	fixture.failInstall = false
	installsBefore := len(fixture.installCommands())

	retry, retryError := service.PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if retryError != nil || retry.Status != types.ProductEnvironmentReady || retry.Reused {
		t.Errorf("retry = %+v, err = %v; want a fresh, ready environment", retry, retryError)
	}
	if len(fixture.installCommands()) != installsBefore+1 {
		t.Errorf("expected the packages installed again after the failure")
	}
}

// T4: a broken environment (its python does not start) is rebuilt, not reused.
func TestPrepareProductEnvironmentRebuildsABrokenEnvironment(t *testing.T) {
	fixture := newEnvironmentFixture()
	if err := fixture.projectStore.WriteFile(environmentTestPythonRelativePath, []byte("broken")); err != nil {
		t.Fatal(err)
	}
	fixture.brokenVersion = true
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}
	service := fixture.service()
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if createsEnvironment(request.Command) {
			fixture.brokenVersion = false // the rebuilt environment works
		}
		return fixture.answer(request)
	}

	environment, err := service.PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err != nil || environment.Status != types.ProductEnvironmentReady || environment.Reused {
		t.Fatalf("environment = %+v, err = %v; want a rebuilt, ready environment", environment, err)
	}
	if fixture.createdCounter != 1 || len(fixture.installCommands()) != 1 {
		t.Errorf("expected one create and one install, got %d and %d", fixture.createdCounter, len(fixture.installCommands()))
	}
}

// T2/T4: when no Python fits, the finder's error comes back unchanged, and nothing is created.
func TestPrepareProductEnvironmentWithoutAFittingPythonReturnsTheFindersError(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.finder.Err = errors.New("stand-in for ErrFrameworkRuntimeMissing")
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if !errors.Is(err, fixture.finder.Err) {
		t.Errorf("expected the finder's error, got %v", err)
	}
	fixture.requireNothingChanged(t)
}

// T4 (S01-025, S01-101): no fitting Python but uv and a yes: `uv python install 3.12` runs, then the environment is
// made with it. The finder is asked again after the download.
func TestPrepareProductEnvironmentDownloadsPythonWithUvAfterAYes(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.runner.Paths["uv"] = "/usr/bin/uv"
	missing := sharederrors.NewErrFrameworkRuntimeMissing("crewai", "no Python from 3.11 to below 3.14", "uv python install 3.12")
	fixture.finder.Err = missing
	baseHandler := fixture.runner.Handler
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		if strings.Join(request.Command, " ") == "uv python install 3.12" {
			fixture.finder.Err = nil // after the download the finder finds it
		}
		return baseHandler(request)
	}
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	if err != nil || environment.Status != types.ProductEnvironmentReady {
		t.Fatalf("environment = %+v, err = %v; want ready after the download", environment, err)
	}
	if !strings.Contains(strings.Join(fixture.runner.CommandLines(), "\n"), "uv python install 3.12") {
		t.Errorf("expected `uv python install 3.12`, got %q", fixture.runner.CommandLines())
	}
}

// T4 (S01-025): with uv but a no, nothing is downloaded and the missing runtime is the error.
func TestPrepareProductEnvironmentDoesNotDownloadPythonAfterANo(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.runner.Paths["uv"] = "/usr/bin/uv"
	fixture.finder.Err = sharederrors.NewErrFrameworkRuntimeMissing("crewai", "no Python from 3.11 to below 3.14", "uv python install 3.12")
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerNo}}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", prompter)

	var missing *sharederrors.ErrFrameworkRuntimeMissing
	if !errors.As(err, &missing) {
		t.Errorf("expected ErrFrameworkRuntimeMissing, got %v", err)
	}
	fixture.requireNothingChanged(t)
}
