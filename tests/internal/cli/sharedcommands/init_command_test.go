package sharedcommands_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	sharedcommands "harness_cli/internal/cli/sharedcommands"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// initTestProjectDirectory is a project folder with a space in it, to prove the path is printed as it is (E16).
const initTestProjectDirectory = "/my project"

// initTestContextKey is the key of the context value T15 sends through the command.
type initTestContextKey struct{}

// newInitTestProjectService builds a real project service: state.json goes to forgeFileStore, FORGE.md to projectFileStore.
func newInitTestProjectService(forgeFileStore storage.FileStore, projectFileStore storage.FileStore,
	gitRunner processadapters.GitRunner, projectDirectory string) shared.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(forgeFileStore)
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(projectFileStore), shared.ForgeIndexSettings{}, testutil.DiscardLogger())
	return shared.NewProjectService(projectRepository, forgeIndexService, gitRunner, projectDirectory,
		testutil.DiscardLogger(), testutil.FixedClock())
}

// contextRecordingGitRunner remembers the value it finds in the context of each git call.
type contextRecordingGitRunner struct {
	insideCheckValues []any
	initValues        []any
}

// IsInsideRepository records the context value and says the folder is not a repository.
func (runner *contextRecordingGitRunner) IsInsideRepository(ctx context.Context, directory string) (bool, error) {
	runner.insideCheckValues = append(runner.insideCheckValues, ctx.Value(initTestContextKey{}))
	return false, nil
}

// InitRepository records the context value and succeeds.
func (runner *contextRecordingGitRunner) InitRepository(ctx context.Context, directory string) error {
	runner.initValues = append(runner.initValues, ctx.Value(initTestContextKey{}))
	return nil
}

// T11 (R10, R01, E16): init prints exactly three lines for every git and FORGE.md outcome.
func TestInitCommandPrintsThreeLines(t *testing.T) {
	testCases := []struct {
		name           string
		gitRunner      *testutil.FakeGitRunner
		existingText   *string
		expectedSecond string
		expectedThird  string
	}{
		{name: "initialized and written", gitRunner: &testutil.FakeGitRunner{}, expectedSecond: "Git: initialized a new repository in /my project", expectedThird: "FORGE.md: written (15 lines)"},
		{name: "already a repository and written", gitRunner: &testutil.FakeGitRunner{InsideRepository: true}, expectedSecond: "Git: already inside a repository, left alone", expectedThird: "FORGE.md: written (15 lines)"},
		{name: "skipped and written", gitRunner: &testutil.FakeGitRunner{InsideError: errors.New("git is broken")}, expectedSecond: `Warning: git skipped (git is broken); run "git init" yourself`, expectedThird: "FORGE.md: written (15 lines)"},
		{name: "initialized and kept", gitRunner: &testutil.FakeGitRunner{}, existingText: stringPointer("mine\n"), expectedSecond: "Git: initialized a new repository in /my project", expectedThird: "FORGE.md: kept your existing file"},
		{name: "already a repository and kept", gitRunner: &testutil.FakeGitRunner{InsideRepository: true}, existingText: stringPointer("mine\n"), expectedSecond: "Git: already inside a repository, left alone", expectedThird: "FORGE.md: kept your existing file"},
		{name: "skipped and kept", gitRunner: &testutil.FakeGitRunner{InsideError: errors.New("git is broken")}, existingText: stringPointer("mine\n"), expectedSecond: `Warning: git skipped (git is broken); run "git init" yourself`, expectedThird: "FORGE.md: kept your existing file"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			forgeFileStore := storage.NewMemoryFileStore()
			projectFileStore := storage.NewMemoryFileStore()
			if testCase.existingText != nil {
				if err := projectFileStore.WriteFile("FORGE.md", []byte(*testCase.existingText)); err != nil {
					t.Fatalf("could not prepare FORGE.md: %v", err)
				}
			}
			service := newInitTestProjectService(forgeFileStore, projectFileStore, testCase.gitRunner, initTestProjectDirectory)

			result := runCommandForTest(t, sharedcommands.NewInitCommand(service), "", "demo")

			expectedStdout := "Created forge project \"demo\" (phase: intake)\n" + testCase.expectedSecond + "\n" + testCase.expectedThird + "\n"
			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Errorf("expected exit code 0, got %d (stderr %q)", result.ExitCode, result.Stderr)
			}
			if result.Stdout != expectedStdout {
				t.Errorf("expected stdout %q, got %q", expectedStdout, result.Stdout)
			}
			if result.Stderr != "" {
				t.Errorf("expected empty stderr, got %q", result.Stderr)
			}
		})
	}
}

// stringPointer returns a pointer to text, so a table can say "no existing file" with nil.
func stringPointer(text string) *string {
	return &text
}

// T12 (R03): a missing git program never fails init.
func TestInitCommandExitsZeroWhenGitIsMissing(t *testing.T) {
	missingGitError := errors.New(`exec: "git": executable file not found in $PATH`)
	gitRunner := &testutil.FakeGitRunner{InsideError: missingGitError}
	service := newInitTestProjectService(storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), gitRunner, initTestProjectDirectory)

	result := runCommandForTest(t, sharedcommands.NewInitCommand(service), "", "demo")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit code 0, got %d (stderr %q)", result.ExitCode, result.Stderr)
	}
	lines := strings.Split(result.Stdout, "\n")
	expectedSecondLine := `Warning: git skipped (exec: "git": executable file not found in $PATH); run "git init" yourself`
	if len(lines) < 2 || lines[1] != expectedSecondLine {
		t.Errorf("expected line 2 %q, got stdout %q", expectedSecondLine, result.Stdout)
	}
}

// T13 (R04): a FORGE.md write failure is exit 1 with nothing on stdout and no state.json.
func TestInitCommandExitsOneWhenForgeIndexCannotBeWritten(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	service := newInitTestProjectService(forgeFileStore, testutil.FailingFileStore{}, &testutil.FakeGitRunner{InsideRepository: true}, initTestProjectDirectory)

	result := runCommandForTest(t, sharedcommands.NewInitCommand(service), "", "demo")

	if result.ExitCode != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", result.ExitCode)
	}
	if !strings.HasPrefix(result.Stderr, "Error: could not write FORGE.md") {
		t.Errorf("expected an \"Error: could not write FORGE.md\" line, got %q", result.Stderr)
	}
	if result.Stdout != "" {
		t.Errorf("expected empty stdout, got %q", result.Stdout)
	}
	stateExists, err := forgeFileStore.FileExists("state.json")
	if err != nil || stateExists {
		t.Errorf("expected no state.json, got exists=%v err=%v", stateExists, err)
	}
}

// T14 (R02, E09): a second init is exit 4 and touches neither git nor FORGE.md.
func TestInitCommandTwiceExitsFourAndTouchesNothing(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	gitRunner := &testutil.FakeGitRunner{}
	service := newInitTestProjectService(forgeFileStore, projectFileStore, gitRunner, initTestProjectDirectory)
	firstResult := runCommandForTest(t, sharedcommands.NewInitCommand(service), "", "demo")
	if firstResult.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("first init failed with exit %d: %s", firstResult.ExitCode, firstResult.Stderr)
	}
	// Removing FORGE.md proves the second run neither checks nor writes it.
	if err := projectFileStore.DeleteFile("FORGE.md"); err != nil {
		t.Fatalf("could not remove FORGE.md: %v", err)
	}

	secondResult := runCommandForTest(t, sharedcommands.NewInitCommand(service), "", "demo")

	if secondResult.ExitCode != sharederrors.ExitCodeConflict {
		t.Errorf("expected exit code 4, got %d", secondResult.ExitCode)
	}
	if len(gitRunner.InsideCheckDirectories) != 1 || len(gitRunner.InitDirectories) != 1 {
		t.Errorf("expected the git runner to see only the first run, got %v and %v", gitRunner.InsideCheckDirectories, gitRunner.InitDirectories)
	}
	forgeIndexExists, err := projectFileStore.FileExists("FORGE.md")
	if err != nil || forgeIndexExists {
		t.Errorf("expected the second run not to write FORGE.md, got exists=%v err=%v", forgeIndexExists, err)
	}
}

// T15 (R01.3): the command's context reaches both git calls.
func TestInitCommandPassesTheCommandContextToGit(t *testing.T) {
	gitRunner := &contextRecordingGitRunner{}
	service := newInitTestProjectService(storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), gitRunner, initTestProjectDirectory)
	command := sharedcommands.NewInitCommand(service)
	command.SetContext(context.WithValue(context.Background(), initTestContextKey{}, "from the command"))

	result := runCommandForTest(t, command, "", "demo")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit code 0, got %d (stderr %q)", result.ExitCode, result.Stderr)
	}
	if len(gitRunner.insideCheckValues) != 1 || gitRunner.insideCheckValues[0] != "from the command" {
		t.Errorf("expected the context value in the repository check, got %v", gitRunner.insideCheckValues)
	}
	if len(gitRunner.initValues) != 1 || gitRunner.initValues[0] != "from the command" {
		t.Errorf("expected the context value in git init, got %v", gitRunner.initValues)
	}
}
