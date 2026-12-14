package shared_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"unicode/utf8"

	shared "harness_cli/internal/services/shared"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/logger"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testProjectDirectory is the project folder every fixture here gives the service.
const testProjectDirectory = "/test/project"

// initTestFixture is a project service on a forge store and a separate project store, with a fake git runner.
type initTestFixture struct {
	forgeStore   *storage.MemoryFileStore
	projectStore *storage.MemoryFileStore
	gitRunner    *testutil.FakeGitRunner
	service      shared.ProjectService
}

// newInitTestFixture builds the fixture on two fresh memory stores.
func newInitTestFixture(gitRunner *testutil.FakeGitRunner) initTestFixture {
	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	return initTestFixture{
		forgeStore:   forgeStore,
		projectStore: projectStore,
		gitRunner:    gitRunner,
		service:      newTestProjectServiceOnStores(forgeStore, projectStore, gitRunner, testutil.DiscardLogger()),
	}
}

// newTestProjectServiceOnStores builds a real service whose state.json goes to forgeStore and FORGE.md to projectStore.
func newTestProjectServiceOnStores(forgeStore storage.FileStore, projectStore storage.FileStore,
	gitRunner processadapters.GitRunner, serviceLogger *slog.Logger) shared.ProjectService {
	projectRepository := sharedrepositories.NewProjectRepository(forgeStore)
	forgeIndexService := shared.NewForgeIndexService(
		sharedrepositories.NewForgeIndexRepository(projectStore), shared.ForgeIndexSettings{ForgeFolderPath: ".forge"}, testutil.DiscardLogger())
	return shared.NewProjectService(projectRepository, forgeIndexService, gitRunner, testProjectDirectory, serviceLogger, testutil.FixedClock())
}

// newTestProjectService builds a real service on top of any FileStore. FORGE.md goes to a memory store of its own
// and git always says "inside a repository", so no other test sees a root file or a git call.
func newTestProjectService(fileStore storage.FileStore) shared.ProjectService {
	return newTestProjectServiceOnStores(fileStore, storage.NewMemoryFileStore(), &testutil.FakeGitRunner{InsideRepository: true}, testutil.DiscardLogger())
}

// cancellingGitRunner cancels the test's context while it answers, like Ctrl-C during the git step.
type cancellingGitRunner struct {
	cancel           context.CancelFunc
	insideCheckCalls int
}

// IsInsideRepository cancels the context and fails the way a killed git call does.
func (runner *cancellingGitRunner) IsInsideRepository(ctx context.Context, directory string) (bool, error) {
	runner.insideCheckCalls++
	runner.cancel()
	return false, context.Canceled
}

// InitRepository cancels the context and fails the way a killed git call does.
func (runner *cancellingGitRunner) InitRepository(ctx context.Context, directory string) error {
	runner.cancel()
	return context.Canceled
}

// readTestFile returns a file of a memory store, failing the test when it is missing.
func readTestFile(t *testing.T, fileStore storage.FileStore, relativePath string) string {
	t.Helper()

	data, err := fileStore.ReadFile(relativePath)
	if err != nil {
		t.Fatalf("expected %s to exist, got %v", relativePath, err)
	}
	return string(data)
}

// testFileExists reports whether a file is in a memory store, failing the test on a store error.
func testFileExists(t *testing.T, fileStore storage.FileStore, relativePath string) bool {
	t.Helper()

	exists, err := fileStore.FileExists(relativePath)
	if err != nil {
		t.Fatalf("checking %s failed: %v", relativePath, err)
	}
	return exists
}

func TestInitProjectCreatesAProjectInTheIntakePhase(t *testing.T) {
	fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: true})

	outcome, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if outcome.State.Phase != sharedmodels.PhaseIntake {
		t.Errorf("expected phase intake, got %q", outcome.State.Phase)
	}
	if !outcome.State.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected created at %v, got %v", testutil.FixedTime, outcome.State.CreatedAt)
	}
}

func TestInitProjectTwiceReturnsAlreadyInitialized(t *testing.T) {
	fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: true})
	_, firstErr := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})
	if firstErr != nil {
		t.Fatalf("first init failed: %v", firstErr)
	}

	_, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

	var alreadyInitializedError *sharederrors.ErrProjectAlreadyInitialized
	if !errors.As(err, &alreadyInitializedError) {
		t.Fatalf("expected ErrProjectAlreadyInitialized, got %v", err)
	}
}

func TestInitProjectReturnsSavingErrorWhenStorageFails(t *testing.T) {
	service := newTestProjectService(testutil.FailingFileStore{})

	_, err := service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

	var savingError *sharederrors.ErrSavingProject
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingProject, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Error("expected the original storage error to be kept")
	}
}

func TestGetProjectStatusWithoutProjectReturnsNotFound(t *testing.T) {
	service := newTestProjectService(storage.NewMemoryFileStore())

	_, err := service.GetProjectStatus()

	var notFoundError *sharederrors.ErrProjectNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}
}

func TestGetProjectStatusReturnsTheSavedProject(t *testing.T) {
	service := newTestProjectService(storage.NewMemoryFileStore())
	_, initErr := service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})
	if initErr != nil {
		t.Fatalf("init failed: %v", initErr)
	}

	state, err := service.GetProjectStatus()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if state.Name != "demo" || state.Goal != "post to X" {
		t.Errorf("unexpected state: %+v", state)
	}
}

// T40 (R02): `forge init` stores a version 2 state with all eight phases.
func TestInitProjectCreatesAVersionTwoStateWithEveryPhasePending(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestProjectService(fileStore)

	_, err := service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	storedData, err := fileStore.ReadFile("state.json")
	if err != nil {
		t.Fatalf("expected state.json, got %v", err)
	}
	var storedDocument struct {
		SchemaVersion int                                 `json:"schema_version"`
		Phases        map[string]sharedmodels.PhaseRecord `json:"phases"`
		Gates         []sharedmodels.GateRecord           `json:"gates"`
	}
	if err := json.Unmarshal(storedData, &storedDocument); err != nil {
		t.Fatalf("stored state is not JSON: %v", err)
	}
	if storedDocument.SchemaVersion != 2 || len(storedDocument.Phases) != 8 {
		t.Errorf("expected schema version 2 with 8 phases, got %d with %d", storedDocument.SchemaVersion, len(storedDocument.Phases))
	}
	for phaseName, record := range storedDocument.Phases {
		if record.Status != sharedmodels.PhaseStatusPending || record.Attempts != 0 {
			t.Errorf("phase %s: expected pending with 0 attempts, got %+v", phaseName, record)
		}
	}
	if storedDocument.Gates == nil || len(storedDocument.Gates) != 0 {
		t.Errorf("expected \"gates\": [], got %#v", storedDocument.Gates)
	}
}

// T41 (R03, R04): status of a v1 project is the upgraded v2 state, and the file is not rewritten.
func TestGetProjectStatusUpgradesAVersionOneFileWithoutRewritingIt(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	versionOneData := []byte(`{"schema_version": 1, "name": "demo", "goal": "post to X", "phase": "intake", "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}`)
	_ = fileStore.WriteFile("state.json", versionOneData)
	service := newTestProjectService(fileStore)

	state, err := service.GetProjectStatus()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if state.SchemaVersion != 2 || len(state.Phases) != 8 || state.Phases[sharedmodels.PhaseIntake].Status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected a v2 state with 8 phases and intake pending, got %+v", state)
	}
	storedData, _ := fileStore.ReadFile("state.json")
	if !bytes.Equal(storedData, versionOneData) {
		t.Errorf("expected the stored bytes unchanged, got %s", storedData)
	}
}

// T42 (R05, R24): a newer schema is a loading error that keeps ErrUnsupportedProjectStateVersion, exit 1.
func TestGetProjectStatusWithNewerSchemaReturnsLoadingError(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	_ = fileStore.WriteFile("state.json", []byte(`{"schema_version": 99, "name": "demo"}`))
	service := newTestProjectService(fileStore)

	_, err := service.GetProjectStatus()

	var loadingError *sharederrors.ErrLoadingProject
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingProject, got %v", err)
	}
	var unsupportedError *sharederrors.ErrUnsupportedProjectStateVersion
	if !errors.As(err, &unsupportedError) || unsupportedError.FoundVersion != 99 {
		t.Errorf("expected ErrUnsupportedProjectStateVersion for 99, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T02 (R01): a folder outside any repository gets `git init`, once, in the project folder.
func TestInitProjectRunsGitInitWhenTheFolderIsNotARepository(t *testing.T) {
	fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: false})
	var logBuffer bytes.Buffer
	fixture.service = newTestProjectServiceOnStores(fixture.forgeStore, fixture.projectStore, fixture.gitRunner, logger.NewWithWriter(&logBuffer, "info"))

	outcome, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.gitRunner.InsideCheckDirectories) != 1 || fixture.gitRunner.InsideCheckDirectories[0] != testProjectDirectory {
		t.Errorf("expected one check in %s, got %v", testProjectDirectory, fixture.gitRunner.InsideCheckDirectories)
	}
	if len(fixture.gitRunner.InitDirectories) != 1 || fixture.gitRunner.InitDirectories[0] != testProjectDirectory {
		t.Errorf("expected one git init in %s, got %v", testProjectDirectory, fixture.gitRunner.InitDirectories)
	}
	if outcome.Git.Status != sharedmodels.GitInitialized || outcome.Git.Directory != testProjectDirectory {
		t.Errorf("expected initialized in %s, got %+v", testProjectDirectory, outcome.Git)
	}
	if !testFileExists(t, fixture.forgeStore, "state.json") {
		t.Error("expected state.json to be saved")
	}
	if logText := logBuffer.String(); !strings.Contains(logText, "project initialized") || !strings.Contains(logText, "git=initialized") || !strings.Contains(logText, "forge_index=written") {
		t.Errorf("expected an info log with git=initialized and forge_index=written, got %q", logText)
	}
}

// T03 (R02): a folder inside a repository is left alone.
func TestInitProjectLeavesAnExistingRepositoryAlone(t *testing.T) {
	fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: true})

	outcome, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.gitRunner.InitDirectories) != 0 {
		t.Errorf("expected no git init, got %v", fixture.gitRunner.InitDirectories)
	}
	if outcome.Git.Status != sharedmodels.GitAlreadyRepository || outcome.Git.Directory != testProjectDirectory {
		t.Errorf("expected already_repository in %s, got %+v", testProjectDirectory, outcome.Git)
	}
}

// T04 (R03): every git failure is a skip with a one-line warning; FORGE.md and state.json are still written.
func TestInitProjectSkipsGitWithAWarningWhenGitFails(t *testing.T) {
	testCases := []struct {
		name            string
		gitRunner       *testutil.FakeGitRunner
		expectedWarning string
	}{
		{
			name:            "git is not installed",
			gitRunner:       &testutil.FakeGitRunner{InsideError: errors.New(`exec: "git": executable file not found in $PATH`)},
			expectedWarning: `exec: "git": executable file not found in $PATH`,
		},
		{
			name:            "git init fails",
			gitRunner:       &testutil.FakeGitRunner{InitError: sharederrors.NewErrGitCommandFailed("git init", 128, "read-only file system")},
			expectedWarning: "git command failed: git init (exit 128): read-only file system",
		},
		{
			name:            "a cancelled error while the context is still live",
			gitRunner:       &testutil.FakeGitRunner{InsideError: context.Canceled},
			expectedWarning: "context canceled",
		},
		{
			name:            "invalid input",
			gitRunner:       &testutil.FakeGitRunner{InsideError: sharederrors.NewErrInvalidInput("directory", "not allowed")},
			expectedWarning: "invalid directory: not allowed",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var logBuffer bytes.Buffer
			forgeStore := storage.NewMemoryFileStore()
			projectStore := storage.NewMemoryFileStore()
			service := newTestProjectServiceOnStores(forgeStore, projectStore, testCase.gitRunner, logger.NewWithWriter(&logBuffer, "warn"))

			outcome, err := service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if outcome.Git.Status != sharedmodels.GitSkipped || outcome.Git.Directory != testProjectDirectory {
				t.Errorf("expected skipped in %s, got %+v", testProjectDirectory, outcome.Git)
			}
			if outcome.Git.Warning != testCase.expectedWarning {
				t.Errorf("expected warning %q, got %q", testCase.expectedWarning, outcome.Git.Warning)
			}
			if !testFileExists(t, projectStore, "FORGE.md") || !testFileExists(t, forgeStore, "state.json") {
				t.Error("expected FORGE.md and state.json to be written")
			}
			skippedLines := 0
			for _, logLine := range strings.Split(logBuffer.String(), "\n") {
				if !strings.Contains(logLine, "git skipped") {
					continue
				}
				skippedLines++
				if !strings.Contains(logLine, "level=WARN") {
					t.Errorf("expected a WARN level line, got %q", logLine)
				}
				if !strings.Contains(logLine, "directory="+testProjectDirectory) || !strings.Contains(logLine, "error=") {
					t.Errorf("expected the directory and error attributes, got %q", logLine)
				}
			}
			if skippedLines != 1 {
				t.Errorf("expected exactly one \"git skipped\" log line, got %d in %q", skippedLines, logBuffer.String())
			}
		})
	}
}

// T05 (R03.2): the warning is the first line of the error, control characters as "?", at most 200 characters.
func TestInitProjectGitSkipReasonIsOneShortLine(t *testing.T) {
	testCases := []struct {
		name            string
		errorText       string
		expectedWarning string
	}{
		{name: "300 characters are cut to 200", errorText: strings.Repeat("a", 300), expectedWarning: strings.Repeat("a", 200)},
		{name: "exactly 200 characters stay", errorText: strings.Repeat("a", 200), expectedWarning: strings.Repeat("a", 200)},
		{name: "a line feed ends the text", errorText: "a\nb", expectedWarning: "a"},
		{name: "a windows line break ends the text", errorText: "a\r\nb", expectedWarning: "a"},
		{name: "a lone carriage return ends the text", errorText: "a\rb", expectedWarning: "a"},
		{name: "a tab and an escape sequence become question marks", errorText: "a\tb\x1b[31m", expectedWarning: "a?b?[31m"},
		{name: "a delete character becomes a question mark", errorText: "a\x7fb", expectedWarning: "a?b"},
		{name: "trailing control characters are trimmed", errorText: "abc\t", expectedWarning: "abc"},
		{name: "a percent verb is not interpreted", errorText: "100%s done", expectedWarning: "100%s done"},
		{name: "multi-byte text is cut at a character", errorText: strings.Repeat("日", 300), expectedWarning: strings.Repeat("日", 200)},
		{name: "100 multi-byte characters stay whole", errorText: strings.Repeat("日", 100), expectedWarning: strings.Repeat("日", 100)},
		{name: "a cut between two multi-byte characters", errorText: strings.Repeat("a", 199) + "éé", expectedWarning: strings.Repeat("a", 199) + "é"},
		{name: "spaces left at the cut are trimmed", errorText: strings.Repeat("a", 150) + strings.Repeat(" ", 60) + "b", expectedWarning: strings.Repeat("a", 150)},
		{name: "an empty text", errorText: "", expectedWarning: "unknown error"},
		{name: "a blank text", errorText: "   \t ", expectedWarning: "unknown error"},
		{name: "a blank first line", errorText: "\nabc", expectedWarning: "unknown error"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideError: errors.New(testCase.errorText)})

			outcome, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if outcome.Git.Warning != testCase.expectedWarning {
				t.Errorf("expected warning %q, got %q", testCase.expectedWarning, outcome.Git.Warning)
			}
			if !utf8.ValidString(outcome.Git.Warning) || utf8.RuneCountInString(outcome.Git.Warning) > 200 {
				t.Errorf("expected valid UTF-8 of at most 200 characters, got %d characters", utf8.RuneCountInString(outcome.Git.Warning))
			}
		})
	}
}

// T06 (R04, R05): FORGE.md goes to the project store only, state.json to the forge store only.
func TestInitProjectWritesForgeIndexIntoTheProjectStore(t *testing.T) {
	fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: true})

	outcome, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	forgeIndexText := readTestFile(t, fixture.projectStore, "FORGE.md")
	lines := strings.Split(strings.TrimSuffix(forgeIndexText, "\n"), "\n")
	if len(lines) != 15 {
		t.Errorf("expected 15 lines in FORGE.md, got %d", len(lines))
	}
	if !strings.Contains(forgeIndexText, "post to X") {
		t.Errorf("expected the goal in FORGE.md, got %q", forgeIndexText)
	}
	if outcome.ForgeIndex.Status != sharedmodels.ForgeIndexWritten || outcome.ForgeIndex.LineCount != 15 {
		t.Errorf("expected written with 15 lines, got %+v", outcome.ForgeIndex)
	}
	if testFileExists(t, fixture.forgeStore, "FORGE.md") {
		t.Error("expected no FORGE.md in the forge store")
	}
	if testFileExists(t, fixture.projectStore, "state.json") {
		t.Error("expected no state.json in the project store")
	}
	if !testFileExists(t, fixture.forgeStore, "state.json") {
		t.Error("expected state.json in the forge store")
	}
}

// T06 (E15): an empty goal gives the placeholder line.
func TestInitProjectWritesThePlaceholderWhenTheGoalIsEmpty(t *testing.T) {
	fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: true})

	outcome, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: ""})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	forgeIndexText := readTestFile(t, fixture.projectStore, "FORGE.md")
	if !strings.Contains(forgeIndexText, "No goal yet.") {
		t.Errorf("expected the empty-goal placeholder, got %q", forgeIndexText)
	}
	if outcome.ForgeIndex.LineCount != 15 {
		t.Errorf("expected 15 lines, got %d", outcome.ForgeIndex.LineCount)
	}
}

// T07 (R04, E12): a FORGE.md the user already has is kept, even an empty one.
func TestInitProjectKeepsAnExistingForgeIndex(t *testing.T) {
	testCases := []struct {
		name         string
		existingText string
	}{
		{name: "an empty file", existingText: ""},
		{name: "a file with text", existingText: "# My own notes\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: true})
			var logBuffer bytes.Buffer
			fixture.service = newTestProjectServiceOnStores(fixture.forgeStore, fixture.projectStore, fixture.gitRunner, logger.NewWithWriter(&logBuffer, "info"))
			if err := fixture.projectStore.WriteFile("FORGE.md", []byte(testCase.existingText)); err != nil {
				t.Fatalf("could not prepare FORGE.md: %v", err)
			}

			outcome, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if outcome.ForgeIndex.Status != sharedmodels.ForgeIndexKept {
				t.Errorf("expected kept, got %+v", outcome.ForgeIndex)
			}
			if actualText := readTestFile(t, fixture.projectStore, "FORGE.md"); actualText != testCase.existingText {
				t.Errorf("expected FORGE.md unchanged, got %q", actualText)
			}
			if !strings.Contains(logBuffer.String(), "forge_index=kept") {
				t.Errorf("expected an info log with forge_index=kept, got %q", logBuffer.String())
			}
			if !testFileExists(t, fixture.forgeStore, "state.json") {
				t.Error("expected state.json to be saved")
			}
		})
	}
}

// T08 (R04.2, E13): a FORGE.md write failure saves no state.json, and init can run again.
func TestInitProjectReturnsWritingErrorAndSavesNoStateWhenForgeIndexFails(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	gitRunner := &testutil.FakeGitRunner{InsideRepository: false}
	service := newTestProjectServiceOnStores(forgeStore, testutil.FailingFileStore{}, gitRunner, testutil.DiscardLogger())

	outcome, err := service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

	var writingError *sharederrors.ErrWritingForgeIndex
	if !errors.As(err, &writingError) {
		t.Fatalf("expected ErrWritingForgeIndex, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Error("expected the original storage error to be kept")
	}
	if outcome != (sharedmodels.ProjectInitOutcome{}) {
		t.Errorf("expected the zero outcome, got %+v", outcome)
	}
	if len(gitRunner.InsideCheckDirectories) != 1 {
		t.Errorf("expected git to be asked before FORGE.md, got %v", gitRunner.InsideCheckDirectories)
	}
	if testFileExists(t, forgeStore, "state.json") {
		t.Error("expected no state.json after the failure")
	}

	retryService := newTestProjectServiceOnStores(forgeStore, storage.NewMemoryFileStore(), gitRunner, testutil.DiscardLogger())
	_, retryErr := retryService.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})
	if retryErr != nil {
		t.Errorf("expected init to succeed once the cause is gone, got %v", retryErr)
	}
}

// T09 (R04.3, E14): a state.json save failure keeps the FORGE.md just written; the next init reports it as kept.
func TestInitProjectReturnsSavingErrorAfterWritingForgeIndex(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	gitRunner := &testutil.FakeGitRunner{InsideRepository: false}
	service := newTestProjectServiceOnStores(testutil.FailingFileStore{}, projectStore, gitRunner, testutil.DiscardLogger())

	outcome, err := service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

	var savingError *sharederrors.ErrSavingProject
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingProject, got %v", err)
	}
	if outcome != (sharedmodels.ProjectInitOutcome{}) {
		t.Errorf("expected the zero outcome, got %+v", outcome)
	}
	if !testFileExists(t, projectStore, "FORGE.md") {
		t.Error("expected the FORGE.md just written to stay")
	}
	if len(gitRunner.InsideCheckDirectories) != 1 {
		t.Errorf("expected git to be asked first, got %v", gitRunner.InsideCheckDirectories)
	}

	retryService := newTestProjectServiceOnStores(storage.NewMemoryFileStore(), projectStore, gitRunner, testutil.DiscardLogger())
	retryOutcome, retryErr := retryService.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})
	if retryErr != nil {
		t.Fatalf("expected the next init to succeed, got %v", retryErr)
	}
	if retryOutcome.ForgeIndex.Status != sharedmodels.ForgeIndexKept {
		t.Errorf("expected FORGE.md kept on the next init, got %+v", retryOutcome.ForgeIndex)
	}
}

// T10 (R02, E09): a second init stops at the guard, before git and FORGE.md.
func TestInitProjectTwiceTouchesNeitherGitNorForgeIndex(t *testing.T) {
	fixture := newInitTestFixture(&testutil.FakeGitRunner{InsideRepository: false})
	_, firstErr := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})
	if firstErr != nil {
		t.Fatalf("first init failed: %v", firstErr)
	}
	// Removing FORGE.md proves the second run neither checks nor writes it.
	if err := fixture.projectStore.DeleteFile("FORGE.md"); err != nil {
		t.Fatalf("could not remove FORGE.md: %v", err)
	}

	_, err := fixture.service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

	var alreadyInitializedError *sharederrors.ErrProjectAlreadyInitialized
	if !errors.As(err, &alreadyInitializedError) {
		t.Fatalf("expected ErrProjectAlreadyInitialized, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict {
		t.Errorf("expected exit code 4, got %d", sharederrors.ExitCodeFor(err))
	}
	if len(fixture.gitRunner.InsideCheckDirectories) != 1 || len(fixture.gitRunner.InitDirectories) != 1 {
		t.Errorf("expected only the first run's git calls, got %v and %v", fixture.gitRunner.InsideCheckDirectories, fixture.gitRunner.InitDirectories)
	}
	if testFileExists(t, fixture.projectStore, "FORGE.md") {
		t.Error("expected the second run not to write FORGE.md")
	}
}

// T10 (E10): when the state.json check fails, init stops with a loading error and touches nothing else (existsFailingFileStore: phase_service_test.go).
func TestInitProjectReturnsLoadingErrorWhenTheStateCheckFails(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	gitRunner := &testutil.FakeGitRunner{InsideRepository: false}
	forgeStore := existsFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	service := newTestProjectServiceOnStores(forgeStore, projectStore, gitRunner, testutil.DiscardLogger())

	_, err := service.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo"})

	var loadingError *sharederrors.ErrLoadingProject
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingProject, got %v", err)
	}
	if len(gitRunner.InsideCheckDirectories) != 0 || len(gitRunner.InitDirectories) != 0 {
		t.Errorf("expected no git call, got %v and %v", gitRunner.InsideCheckDirectories, gitRunner.InitDirectories)
	}
	if testFileExists(t, projectStore, "FORGE.md") {
		t.Error("expected no FORGE.md")
	}
}

// T24 (R01.5, E06b): a context that ends during the git step stops init.
func TestInitProjectStopsWithCancelledErrorWhenCtxEndsDuringGit(t *testing.T) {
	testCases := []struct {
		name                string
		cancelledBeforeInit bool
	}{
		{name: "the context is cancelled inside the git call", cancelledBeforeInit: false},
		{name: "the context is already cancelled when init starts", cancelledBeforeInit: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if testCase.cancelledBeforeInit {
				cancel()
			}
			forgeStore := storage.NewMemoryFileStore()
			projectStore := storage.NewMemoryFileStore()
			gitRunner := &cancellingGitRunner{cancel: cancel}
			service := newTestProjectServiceOnStores(forgeStore, projectStore, gitRunner, testutil.DiscardLogger())

			outcome, err := service.InitProject(ctx, requests.InitProjectRequest{Name: "demo", Goal: "post to X"})

			var cancelledError *sharederrors.ErrProjectInitCancelled
			if !errors.As(err, &cancelledError) {
				t.Fatalf("expected ErrProjectInitCancelled, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
				t.Errorf("expected exit code 10, got %d", sharederrors.ExitCodeFor(err))
			}
			if outcome != (sharedmodels.ProjectInitOutcome{}) {
				t.Errorf("expected the zero outcome, got %+v", outcome)
			}
			if gitRunner.insideCheckCalls != 1 {
				t.Errorf("expected git to be asked once, got %d", gitRunner.insideCheckCalls)
			}
			if testFileExists(t, projectStore, "FORGE.md") || testFileExists(t, forgeStore, "state.json") {
				t.Error("expected neither FORGE.md nor state.json to be written")
			}

			retryService := newTestProjectServiceOnStores(forgeStore, projectStore, &testutil.FakeGitRunner{InsideRepository: true}, testutil.DiscardLogger())
			_, retryErr := retryService.InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})
			if retryErr != nil {
				t.Errorf("expected a second run with a live context to succeed, got %v", retryErr)
			}
		})
	}
}
