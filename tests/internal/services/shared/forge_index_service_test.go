package shared_test

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The forge index tests use the real repository on a memory store. The small store types below wrap that memory
// store, so one method can fail or the writes can be counted. No mocking library is used.

// errForgeIndexTestExists, errForgeIndexTestRead and errForgeIndexTestWrite are the failures the wrappers return.
var (
	errForgeIndexTestExists = errors.New("exists check failed")
	errForgeIndexTestRead   = errors.New("read failed")
	errForgeIndexTestWrite  = errors.New("write failed")
)

// forgeIndexTestFileName is the file the service reads and writes at the project root.
const forgeIndexTestFileName = sharedrepositories.ForgeIndexFileName

// writeCountingFileStore is a memory store that counts its WriteFile calls.
type writeCountingFileStore struct {
	*storage.MemoryFileStore
	writeCount int
}

// WriteFile counts the call and saves the file.
func (store *writeCountingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writeCount++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// failingMethodFileStore is a counting memory store in which one method (or more) returns an error.
// A nil error field means that method works as the memory store does.
type failingMethodFileStore struct {
	*writeCountingFileStore
	existsError error
	readError   error
	writeError  error
}

// FileExists returns the exists error when one is set.
func (store *failingMethodFileStore) FileExists(relativePath string) (bool, error) {
	if store.existsError != nil {
		return false, store.existsError
	}
	return store.writeCountingFileStore.FileExists(relativePath)
}

// ReadFile returns the read error when one is set.
func (store *failingMethodFileStore) ReadFile(relativePath string) ([]byte, error) {
	if store.readError != nil {
		return nil, store.readError
	}
	return store.writeCountingFileStore.ReadFile(relativePath)
}

// WriteFile returns the write error when one is set. A failed write is not saved.
func (store *failingMethodFileStore) WriteFile(relativePath string, data []byte) error {
	if store.writeError != nil {
		return store.writeError
	}
	return store.writeCountingFileStore.WriteFile(relativePath, data)
}

// linkReportingFileStore is a counting memory store that says every path is a symbolic link.
// It implements storage.LinkCheckingFileStore, so the repository uses it as it is.
type linkReportingFileStore struct {
	*writeCountingFileStore
}

// IsSymbolicLink always says yes.
func (store *linkReportingFileStore) IsSymbolicLink(string) (bool, error) {
	return true, nil
}

// Compile-time proof that the link store is a link-checking store.
var _ types.LinkCheckingFileStore = (*linkReportingFileStore)(nil)

// newForgeIndexTestStore returns an empty counting memory store.
func newForgeIndexTestStore() *writeCountingFileStore {
	return &writeCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
}

// newForgeIndexTestService builds the real service on the given store with a discarded logger.
func newForgeIndexTestService(fileStore types.FileStore, forgeFolderPath string) types.ForgeIndexService {
	repository := sharedrepositories.NewForgeIndexRepository(fileStore)
	return shared.NewForgeIndexService(repository, types.ForgeIndexSettings{ForgeFolderPath: forgeFolderPath}, testutil.DiscardLogger())
}

// newForgeIndexTestServiceWithLogger builds the real service on the given store with the given logger.
func newForgeIndexTestServiceWithLogger(fileStore types.FileStore, logger *slog.Logger) types.ForgeIndexService {
	repository := sharedrepositories.NewForgeIndexRepository(fileStore)
	return shared.NewForgeIndexService(repository, types.ForgeIndexSettings{ForgeFolderPath: ".forge"}, logger)
}

// writeForgeIndexTestFile saves text as FORGE.md without counting it as a write by the service.
func writeForgeIndexTestFile(t *testing.T, fileStore *writeCountingFileStore, text string) {
	t.Helper()

	if err := fileStore.MemoryFileStore.WriteFile(forgeIndexTestFileName, []byte(text)); err != nil {
		t.Fatalf("could not prepare FORGE.md: %v", err)
	}
}

// readForgeIndexTestFile returns the saved FORGE.md text.
func readForgeIndexTestFile(t *testing.T, fileStore types.FileStore) string {
	t.Helper()

	data, err := fileStore.ReadFile(forgeIndexTestFileName)
	if err != nil {
		t.Fatalf("could not read FORGE.md: %v", err)
	}
	return string(data)
}

// forgeIndexTestFileExists says whether FORGE.md is in the store.
func forgeIndexTestFileExists(t *testing.T, fileStore types.FileStore) bool {
	t.Helper()

	exists, err := fileStore.FileExists(forgeIndexTestFileName)
	if err != nil {
		t.Fatalf("could not check FORGE.md: %v", err)
	}
	return exists
}

// findForgeIndexTestIndex loads FORGE.md through the real repository.
func findForgeIndexTestIndex(t *testing.T, fileStore types.FileStore) sharedmodels.ForgeIndex {
	t.Helper()

	index, err := sharedrepositories.NewForgeIndexRepository(fileStore).FindForgeIndex()
	if err != nil {
		t.Fatalf("could not load FORGE.md: %v", err)
	}
	return *index
}

// createForgeIndexTestFile runs init on the store and fails the test when it does not work.
func createForgeIndexTestFile(t *testing.T, fileStore types.FileStore, forgeFolderPath string) {
	t.Helper()

	_, err := newForgeIndexTestService(fileStore, forgeFolderPath).CreateForgeIndex("demo", "post to X")
	if err != nil {
		t.Fatalf("init of FORGE.md failed: %v", err)
	}
}

// requireForgeIndexWritingError fails the test unless err is an *ErrWritingForgeIndex with exit code 1.
func requireForgeIndexWritingError(t *testing.T, err error) {
	t.Helper()

	var writingError *sharederrors.ErrWritingForgeIndex
	if !errors.As(err, &writingError) {
		t.Fatalf("expected *ErrWritingForgeIndex, got %T: %v", err, err)
	}
	if writingError.ExitCode() != 1 {
		t.Errorf("expected exit code 1, got %d", writingError.ExitCode())
	}
	if !strings.HasSuffix(writingError.Path, forgeIndexTestFileName) {
		t.Errorf("expected the path to end in FORGE.md, got %q", writingError.Path)
	}
}

// requireForgeIndexReadingError fails the test unless err is an *ErrReadingForgeIndex with exit code 1.
func requireForgeIndexReadingError(t *testing.T, err error) {
	t.Helper()

	var readingError *sharederrors.ErrReadingForgeIndex
	if !errors.As(err, &readingError) {
		t.Fatalf("expected *ErrReadingForgeIndex, got %T: %v", err, err)
	}
	if readingError.ExitCode() != 1 {
		t.Errorf("expected exit code 1, got %d", readingError.ExitCode())
	}
}

// newForgeIndexTestLogger gives a logger that writes every level as text into the buffer.
func newForgeIndexTestLogger(buffer *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

// countForgeIndexTestLogLines counts the log lines of one level.
func countForgeIndexTestLogLines(logText string, level string) int {
	return strings.Count(logText, "level="+level)
}

// newForgeIndexTestLinkStore gives a store that reports every FORGE.md as a symbolic link.
func newForgeIndexTestLinkStore() *linkReportingFileStore {
	return &linkReportingFileStore{writeCountingFileStore: newForgeIndexTestStore()}
}

// expectedForgeIndexTestPoints gives the fixed points of each phase for a forge folder, written out by hand.
// The three build points do not use the forge folder.
func expectedForgeIndexTestPoints(forgeFolder string) map[sharedmodels.ProjectPhase][]sharedmodels.ForgeIndexPoint {
	return map[sharedmodels.ProjectPhase][]sharedmodels.ForgeIndexPoint{
		sharedmodels.PhaseIntake: {
			{Path: path.Join(forgeFolder, "intent.yaml"), Description: "the signed Intent Contract: goal, limits, success criteria."},
		},
		sharedmodels.PhaseResearch: {
			{Path: path.Join(forgeFolder, "research/brief.md"), Description: "research summary."},
			{Path: path.Join(forgeFolder, "research/claims.jsonl"), Description: "cited facts."},
			{Path: path.Join(forgeFolder, "research/gaps.json"), Description: "gaps between good practice and the request, with decisions."},
		},
		sharedmodels.PhaseDesign: {
			{Path: path.Join(forgeFolder, "spec.yaml"), Description: "the Workflow Spec, source of truth for the build."},
			{Path: path.Join(forgeFolder, "traceability.json"), Description: "success criteria → nodes and tests."},
			{Path: path.Join(forgeFolder, "data_handling.json"), Description: "where the workflow sends data."},
		},
		sharedmodels.PhaseBuild: {
			{Path: "src/nodes/<id>/body.ts", Description: "node code; node changes go here."},
			{Path: "prompts/", Description: "prompts of the LLM nodes."},
			{Path: "src/", Description: "the compiled workflow."},
		},
		sharedmodels.PhaseVerify: {
			{Path: path.Join(forgeFolder, "reports") + "/", Description: "verify reports, one per run."},
		},
		sharedmodels.PhaseSimulate: {
			{Path: path.Join(forgeFolder, "sim") + "/", Description: "simulated runs and their ledgers."},
		},
		sharedmodels.PhaseDeploy: {
			{Path: path.Join(forgeFolder, "deploy/deployment.json"), Description: "where and how the workflow runs."},
			{Path: path.Join(forgeFolder, "versions/live.json"), Description: "the live version."},
		},
	}
}

// forgeIndexTestPhasesWithPoints lists the seven phases that have points, in pipeline order.
func forgeIndexTestPhasesWithPoints() []sharedmodels.ProjectPhase {
	return []sharedmodels.ProjectPhase{
		sharedmodels.PhaseIntake, sharedmodels.PhaseResearch, sharedmodels.PhaseDesign, sharedmodels.PhaseBuild,
		sharedmodels.PhaseVerify, sharedmodels.PhaseSimulate, sharedmodels.PhaseDeploy,
	}
}

// forgeIndexTestInitPoint is the point init writes for the forge folder.
func forgeIndexTestInitPoint(forgeFolder string) sharedmodels.ForgeIndexPoint {
	return sharedmodels.ForgeIndexPoint{Path: path.Join(forgeFolder, "state.json"), Description: "phases and gates of this project."}
}

// forgeIndexTestPointLines renders points the way FORGE.md holds them.
func forgeIndexTestPointLines(points []sharedmodels.ForgeIndexPoint) string {
	var text strings.Builder
	for _, point := range points {
		text.WriteString("- `" + point.Path + "`: " + point.Description + "\n")
	}
	return text.String()
}

// forgeIndexTestBlock renders a Forge block that holds the given point lines.
func forgeIndexTestBlock(pointLines string) string {
	return sharedrepositories.ForgeIndexStartMarker + "\n" + sharedrepositories.ForgeIndexHeading + "\n" +
		pointLines + sharedrepositories.ForgeIndexEndMarker + "\n"
}

// forgeIndexTestInitFile is the 15-line file for project demo, goal "post to X" and forge folder ".forge",
// as written in 05-architecture.md "FORGE.md at init".
func forgeIndexTestInitFile() string {
	return strings.Join([]string{
		"# FORGE.md · demo",
		"",
		"Start here. Forge and its agents read this file first. It points to files; it does not copy them.",
		"Keep it under 100 lines. Edit anything outside the Forge block; Forge rewrites only that block.",
		"",
		"## Goal",
		"post to X",
		"",
		"## Where changes go",
		"- Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.",
		"",
		"<!-- forge:index:start -->",
		"## Index (kept by Forge)",
		"- `.forge/state.json`: phases and gates of this project.",
		"<!-- forge:index:end -->",
		"",
	}, "\n")
}

// forgeIndexTestPaths returns the paths of the points, in order.
func forgeIndexTestPaths(points []sharedmodels.ForgeIndexPoint) []string {
	paths := []string{}
	for _, point := range points {
		paths = append(paths, point.Path)
	}
	return paths
}

// samePoints reports whether both lists hold equal points in the same order.
func samePoints(first []sharedmodels.ForgeIndexPoint, second []sharedmodels.ForgeIndexPoint) bool {
	if len(first) != len(second) {
		return false
	}
	for position := range first {
		if first[position] != second[position] {
			return false
		}
	}
	return true
}

// T07 (R06.3, E17-E19, E23): the forge folder as seen from the project root, with "/" separators.
func TestForgeFolderPathFromProjectRoot(t *testing.T) {
	testCases := []struct {
		name           string
		projectFolder  string
		forgeFolder    string
		expectedFolder string
	}{
		{name: "inside the project", projectFolder: "/a/b", forgeFolder: "/a/b/.forge", expectedFolder: ".forge"},
		{name: "deeper inside the project", projectFolder: "/a/b", forgeFolder: "/a/b/x/y/.forge", expectedFolder: "x/y/.forge"},
		{name: "a trailing slash is dropped", projectFolder: "/a/b", forgeFolder: "/a/b/.forge/", expectedFolder: ".forge"},
		{name: "same folder as the project", projectFolder: "/a/b", forgeFolder: "/a/b", expectedFolder: "."},
		{name: "outside the project", projectFolder: "/a/b", forgeFolder: "/x/y/.forge", expectedFolder: "/x/y/.forge"},
		{name: "a sibling that starts with the project name", projectFolder: "/a/b", forgeFolder: "/a/bc/.forge", expectedFolder: "/a/bc/.forge"},
		{name: "the parent of the project", projectFolder: "/a/b", forgeFolder: "/a", expectedFolder: "/a"},
		{name: "a sibling folder of the project", projectFolder: "/a/b", forgeFolder: "/a/x", expectedFolder: "/a/x"},
		{name: "a folder name that starts with two dots", projectFolder: "/a/b", forgeFolder: "/a/b/..cache", expectedFolder: "..cache"},
		{name: "blank forge folder", projectFolder: "/a/b", forgeFolder: "", expectedFolder: ".forge"},
		{name: "relative project folder cannot be compared", projectFolder: "relative/root", forgeFolder: "/abs/.forge", expectedFolder: "/abs/.forge"},
		{name: "relative forge folder cannot be compared", projectFolder: "/a/b", forgeFolder: ".forge", expectedFolder: ".forge"},
		{name: "blank project folder cannot be compared", projectFolder: "", forgeFolder: "/a/.forge", expectedFolder: "/a/.forge"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualFolder := shared.ForgeFolderPathFromProjectRoot(testCase.projectFolder, testCase.forgeFolder)

			if actualFolder != testCase.expectedFolder {
				t.Errorf("expected %q, got %q", testCase.expectedFolder, actualFolder)
			}
		})
	}
}

// T08 (R06.2, E20): the exact points and order of the seven phases for two folders; blank and "/" folders are
// cleaned; phases without a row give an empty, non-nil slice; the returned slice is fresh each time.
func TestIndexPointsForPhaseListsTheFixedPoints(t *testing.T) {
	folderCases := []struct {
		name            string
		forgeFolderPath string
		expectedFolder  string
	}{
		{name: "default folder", forgeFolderPath: ".forge", expectedFolder: ".forge"},
		{name: "custom folder", forgeFolderPath: "work/store", expectedFolder: "work/store"},
		{name: "blank folder", forgeFolderPath: "", expectedFolder: ".forge"},
		{name: "trailing slash", forgeFolderPath: ".forge/", expectedFolder: ".forge"},
		{name: "project root folder", forgeFolderPath: ".", expectedFolder: "."},
		{name: "absolute folder", forgeFolderPath: "/abs/forge", expectedFolder: "/abs/forge"},
	}

	for _, folderCase := range folderCases {
		for _, phase := range forgeIndexTestPhasesWithPoints() {
			t.Run(folderCase.name+"/"+string(phase), func(t *testing.T) {
				expectedPoints := expectedForgeIndexTestPoints(folderCase.expectedFolder)[phase]

				actualPoints := shared.IndexPointsForPhase(phase, folderCase.forgeFolderPath)

				if !samePoints(actualPoints, expectedPoints) {
					t.Errorf("expected %+v, got %+v", expectedPoints, actualPoints)
				}
			})
		}
	}

	t.Run("project root folder gives plain paths", func(t *testing.T) {
		expectedPaths := []string{
			"intent.yaml", "research/brief.md", "research/claims.jsonl", "research/gaps.json",
			"spec.yaml", "traceability.json", "data_handling.json", "reports/", "sim/",
			"deploy/deployment.json", "versions/live.json",
		}
		var actualPaths []string
		for _, phase := range forgeIndexTestPhasesWithPoints() {
			if phase == sharedmodels.PhaseBuild {
				continue
			}
			for _, point := range shared.IndexPointsForPhase(phase, ".") {
				actualPaths = append(actualPaths, point.Path)
			}
		}
		if strings.Join(actualPaths, "|") != strings.Join(expectedPaths, "|") {
			t.Errorf("expected %v, got %v", expectedPaths, actualPaths)
		}
	})

	t.Run("absolute folder keeps the absolute prefix", func(t *testing.T) {
		expectedPaths := []string{
			"/abs/forge/intent.yaml", "/abs/forge/research/brief.md", "/abs/forge/research/claims.jsonl",
			"/abs/forge/research/gaps.json", "/abs/forge/spec.yaml", "/abs/forge/traceability.json",
			"/abs/forge/data_handling.json", "/abs/forge/reports/", "/abs/forge/sim/",
			"/abs/forge/deploy/deployment.json", "/abs/forge/versions/live.json",
		}
		var actualPaths []string
		for _, phase := range forgeIndexTestPhasesWithPoints() {
			if phase == sharedmodels.PhaseBuild {
				continue
			}
			for _, point := range shared.IndexPointsForPhase(phase, "/abs/forge") {
				actualPaths = append(actualPaths, point.Path)
			}
		}
		if strings.Join(actualPaths, "|") != strings.Join(expectedPaths, "|") {
			t.Errorf("expected %v, got %v", expectedPaths, actualPaths)
		}
	})

	pointlessPhases := []sharedmodels.ProjectPhase{sharedmodels.PhaseMonitor, "unknown", "", "Intake"}
	for _, phase := range pointlessPhases {
		t.Run(fmt.Sprintf("no points for %q", string(phase)), func(t *testing.T) {
			actualPoints := shared.IndexPointsForPhase(phase, ".forge")

			if actualPoints == nil || len(actualPoints) != 0 {
				t.Errorf("expected an empty non-nil slice, got %#v", actualPoints)
			}
		})
	}

	t.Run("the returned slice is fresh", func(t *testing.T) {
		firstPoints := shared.IndexPointsForPhase(sharedmodels.PhaseIntake, ".forge")
		firstPoints[0].Path = "changed"
		firstPoints[0].Description = "changed"

		secondPoints := shared.IndexPointsForPhase(sharedmodels.PhaseIntake, ".forge")

		if !samePoints(secondPoints, expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseIntake]) {
			t.Errorf("expected the table to stay as it was, got %+v", secondPoints)
		}
	})
}

// T09 (R06.4, R07.1, D24): no point names a path an agent may not read, and init plus all phases is 15 points or fewer.
func TestIndexPointsNeverNameAPathAnAgentMayNotRead(t *testing.T) {
	deniedSegments := []string{"judge", "sessions", "acceptance", "evals"}
	forgeFolders := []string{".forge", "work/store", "/abs/forge"}
	allPhases := append(forgeIndexTestPhasesWithPoints(), sharedmodels.PhaseMonitor)

	for _, forgeFolder := range forgeFolders {
		t.Run(forgeFolder, func(t *testing.T) {
			totalPoints := 1 // the init point

			for _, phase := range allPhases {
				for _, point := range shared.IndexPointsForPhase(phase, forgeFolder) {
					totalPoints++
					for _, segment := range strings.Split(point.Path, "/") {
						for _, deniedSegment := range deniedSegments {
							if segment == deniedSegment {
								t.Errorf("phase %s: path %q uses the denied segment %q", phase, point.Path, deniedSegment)
							}
						}
					}
				}
			}

			if totalPoints > 15 {
				t.Errorf("expected 15 points or fewer in all, got %d", totalPoints)
			}
		})
	}
}

// T10 (R04.1, R11.1, E20): the init file equals the template byte for byte, for three spellings of the folder.
func TestCreateForgeIndexWritesTheFifteenLineInitFile(t *testing.T) {
	testCases := []struct {
		name            string
		forgeFolderPath string
	}{
		{name: "default folder", forgeFolderPath: ".forge"},
		{name: "trailing slash", forgeFolderPath: ".forge/"},
		{name: "blank settings", forgeFolderPath: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newForgeIndexTestStore()
			service := newForgeIndexTestService(fileStore, testCase.forgeFolderPath)

			result, err := service.CreateForgeIndex("demo", "post to X")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if actualText := readForgeIndexTestFile(t, fileStore); actualText != forgeIndexTestInitFile() {
				t.Errorf("expected the template file:\n%q\ngot:\n%q", forgeIndexTestInitFile(), actualText)
			}
			if result.Status != sharedmodels.ForgeIndexWritten || result.LineCount != 15 {
				t.Errorf("expected status written and 15 lines, got %+v", result)
			}
			if !strings.HasSuffix(result.Path, forgeIndexTestFileName) {
				t.Errorf("expected the path to end in FORGE.md, got %q", result.Path)
			}
			if fileStore.writeCount != 1 {
				t.Errorf("expected exactly one write, got %d", fileStore.writeCount)
			}
		})
	}
}

// T11 (R11.1, R05, E01-E03): every goal gives a file of 15 lines and LineCount 15, equal to the saved line breaks.
func TestCreateForgeIndexAlwaysWritesFifteenLines(t *testing.T) {
	testCases := []struct {
		name string
		goal string
	}{
		{name: "empty goal", goal: ""},
		{name: "short goal", goal: "post to X"},
		{name: "500 character goal", goal: strings.Repeat("y", 500)},
		{name: "goal full of line breaks", goal: "\n\na\r\nb\rc\n\n\nd\r\n\r\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newForgeIndexTestStore()
			service := newForgeIndexTestService(fileStore, ".forge")

			result, err := service.CreateForgeIndex("demo", testCase.goal)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			savedLineCount := strings.Count(readForgeIndexTestFile(t, fileStore), "\n")
			if savedLineCount != 15 {
				t.Errorf("expected 15 saved lines, got %d", savedLineCount)
			}
			if result.LineCount != 15 || result.LineCount != savedLineCount {
				t.Errorf("expected LineCount 15 equal to the saved lines %d, got %d", savedLineCount, result.LineCount)
			}
		})
	}
}

// T12 (R04.2, E06): an existing file, even an empty one, is kept untouched with no write.
func TestCreateForgeIndexKeepsAnExistingFile(t *testing.T) {
	testCases := []struct {
		name         string
		existingText string
	}{
		{name: "empty file", existingText: ""},
		{name: "file with text", existingText: "# My own notes\r\nkeep me é\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newForgeIndexTestStore()
			writeForgeIndexTestFile(t, fileStore, testCase.existingText)
			service := newForgeIndexTestService(fileStore, ".forge")

			result, err := service.CreateForgeIndex("demo", "post to X")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if result.Status != sharedmodels.ForgeIndexKept || result.LineCount != 0 {
				t.Errorf("expected status kept and 0 lines, got %+v", result)
			}
			if !strings.HasSuffix(result.Path, forgeIndexTestFileName) {
				t.Errorf("expected the path to end in FORGE.md, got %q", result.Path)
			}
			if actualText := readForgeIndexTestFile(t, fileStore); actualText != testCase.existingText {
				t.Errorf("expected the file to stay %q, got %q", testCase.existingText, actualText)
			}
			if fileStore.writeCount != 0 {
				t.Errorf("expected zero writes, got %d", fileStore.writeCount)
			}
		})
	}

	t.Run("the second call on an empty store keeps the first file", func(t *testing.T) {
		fileStore := newForgeIndexTestStore()
		service := newForgeIndexTestService(fileStore, ".forge")
		firstResult, firstError := service.CreateForgeIndex("demo", "post to X")

		secondResult, secondError := service.CreateForgeIndex("other", "another goal")

		if firstError != nil || secondError != nil {
			t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
		}
		if firstResult.Status != sharedmodels.ForgeIndexWritten || secondResult.Status != sharedmodels.ForgeIndexKept {
			t.Errorf("expected written then kept, got %q and %q", firstResult.Status, secondResult.Status)
		}
		if fileStore.writeCount != 1 {
			t.Errorf("expected one write in all, got %d", fileStore.writeCount)
		}
		if actualText := readForgeIndexTestFile(t, fileStore); actualText != forgeIndexTestInitFile() {
			t.Errorf("expected the first file to stay, got %q", actualText)
		}
	})
}

// T13 (R04.3, E08): a failed save is an ErrWritingForgeIndex with the cause reachable, and no file appears.
func TestCreateForgeIndexReturnsWritingErrorWhenSaveFails(t *testing.T) {
	fileStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), writeError: testutil.ErrDiskFull}
	service := newForgeIndexTestService(fileStore, ".forge")

	_, err := service.CreateForgeIndex("demo", "post to X")

	requireForgeIndexWritingError(t, err)
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the cause ErrDiskFull to be reachable, got %v", err)
	}
	if forgeIndexTestFileExists(t, fileStore.MemoryFileStore) {
		t.Error("expected FORGE.md to stay absent")
	}
}

// T14 (R04.3, E07): a failed exists check is an ErrWritingForgeIndex and nothing is written.
func TestCreateForgeIndexReturnsWritingErrorWhenTheExistsCheckFails(t *testing.T) {
	fileStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), existsError: errForgeIndexTestExists}
	service := newForgeIndexTestService(fileStore, ".forge")

	_, err := service.CreateForgeIndex("demo", "post to X")

	requireForgeIndexWritingError(t, err)
	if !errors.Is(err, errForgeIndexTestExists) {
		t.Errorf("expected the exists failure to be reachable, got %v", err)
	}
	if fileStore.writeCount != 0 {
		t.Errorf("expected zero writes, got %d", fileStore.writeCount)
	}
	if forgeIndexTestFileExists(t, fileStore.MemoryFileStore) {
		t.Error("expected FORGE.md to stay absent")
	}
}

// T15 (R12.1): after init, the research phase adds its three points after state.json with one write.
func TestAddIndexPointsForPhaseAddsThePhasePointsAfterTheInitPoint(t *testing.T) {
	fileStore := newForgeIndexTestStore()
	createForgeIndexTestFile(t, fileStore, ".forge")
	writesAfterInit := fileStore.writeCount
	service := newForgeIndexTestService(fileStore, ".forge")

	err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedPoints := append([]sharedmodels.ForgeIndexPoint{forgeIndexTestInitPoint(".forge")},
		expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseResearch]...)
	actualIndex := findForgeIndexTestIndex(t, fileStore)
	if !samePoints(actualIndex.Points, expectedPoints) {
		t.Errorf("expected points %+v, got %+v", expectedPoints, actualIndex.Points)
	}
	if fileStore.writeCount-writesAfterInit != 1 {
		t.Errorf("expected one write, got %d", fileStore.writeCount-writesAfterInit)
	}
}

// T16 (R12.2, E10): the same phase twice leaves the bytes alone and writes nothing the second time.
func TestAddIndexPointsForPhaseTwiceChangesNothing(t *testing.T) {
	fileStore := newForgeIndexTestStore()
	createForgeIndexTestFile(t, fileStore, ".forge")
	service := newForgeIndexTestService(fileStore, ".forge")
	firstError := service.AddIndexPointsForPhase(sharedmodels.PhaseDesign)
	textAfterFirstCall := readForgeIndexTestFile(t, fileStore)
	writesAfterFirstCall := fileStore.writeCount

	secondError := service.AddIndexPointsForPhase(sharedmodels.PhaseDesign)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if actualText := readForgeIndexTestFile(t, fileStore); actualText != textAfterFirstCall {
		t.Errorf("expected the same bytes after the second call, got %q", actualText)
	}
	if fileStore.writeCount != writesAfterFirstCall {
		t.Errorf("expected zero writes by the second call, got %d", fileStore.writeCount-writesAfterFirstCall)
	}
	paths := forgeIndexTestPaths(findForgeIndexTestIndex(t, fileStore).Points)
	if len(paths) != 4 {
		t.Errorf("expected 4 points (one per path), got %v", paths)
	}
}

// T17 (R12.1, E11): a point whose description was edited is replaced in place, with its position kept.
func TestAddIndexPointsForPhaseReplacesAPointInPlace(t *testing.T) {
	fileStore := newForgeIndexTestStore()
	existingPointLines := "- `.forge/state.json`: phases and gates of this project.\n" +
		"- `.forge/research/brief.md`: my own words\n" +
		"- `notes/mine.md`: user point\n"
	writeForgeIndexTestFile(t, fileStore, "# Mine\n\n"+forgeIndexTestBlock(existingPointLines))
	service := newForgeIndexTestService(fileStore, ".forge")

	err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	researchPoints := expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseResearch]
	expectedPoints := []sharedmodels.ForgeIndexPoint{
		forgeIndexTestInitPoint(".forge"),
		researchPoints[0],
		{Path: "notes/mine.md", Description: "user point"},
		researchPoints[1],
		researchPoints[2],
	}
	actualIndex := findForgeIndexTestIndex(t, fileStore)
	if !samePoints(actualIndex.Points, expectedPoints) {
		t.Errorf("expected points %+v, got %+v", expectedPoints, actualIndex.Points)
	}
}

// T18 (R12.3, E13, E14): text above and below the block, CRLF and unicode included, stays byte for byte,
// and a point line the user added inside the block stays.
func TestAddIndexPointsForPhaseKeepsUserTextByteForByte(t *testing.T) {
	fileStore := newForgeIndexTestStore()
	textBeforeBlock := "# Mein Projekt ✓ é\r\nline two\r\n\r\n"
	textAfterBlock := "## After\r\nnach dem Block ü\r\nno final newline"
	userPointLines := "- `.forge/state.json`: phases and gates of this project.\n- `docs/notes.md`: my notes\n"
	writeForgeIndexTestFile(t, fileStore, textBeforeBlock+forgeIndexTestBlock(userPointLines)+textAfterBlock)
	service := newForgeIndexTestService(fileStore, ".forge")

	err := service.AddIndexPointsForPhase(sharedmodels.PhaseDesign)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedPoints := append([]sharedmodels.ForgeIndexPoint{
		forgeIndexTestInitPoint(".forge"),
		{Path: "docs/notes.md", Description: "my notes"},
	}, expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseDesign]...)
	expectedText := textBeforeBlock + forgeIndexTestBlock(forgeIndexTestPointLines(expectedPoints)) + textAfterBlock
	if actualText := readForgeIndexTestFile(t, fileStore); actualText != expectedText {
		t.Errorf("expected:\n%q\ngot:\n%q", expectedText, actualText)
	}
}

// T19 (R12.5, E09, F06): without a FORGE.md nothing is written and no file appears. The store's exists check
// fails, which proves AddIndexPointsForPhase makes no separate exists call.
func TestAddIndexPointsForPhaseDoesNothingWithoutAFile(t *testing.T) {
	existsFailingStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), existsError: errForgeIndexTestExists}
	plainStore := newForgeIndexTestStore()
	testCases := []struct {
		name       string
		fileStore  types.FileStore
		innerStore *writeCountingFileStore
	}{
		{name: "exists check that fails", fileStore: existsFailingStore, innerStore: existsFailingStore.writeCountingFileStore},
		{name: "plain empty store", fileStore: plainStore, innerStore: plainStore},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newForgeIndexTestService(testCase.fileStore, ".forge")

			err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

			if err != nil {
				t.Errorf("expected nil, got %v", err)
			}
			if forgeIndexTestFileExists(t, testCase.innerStore.MemoryFileStore) {
				t.Error("expected FORGE.md to stay absent")
			}
			if testCase.innerStore.writeCount != 0 {
				t.Errorf("expected zero writes, got %d", testCase.innerStore.writeCount)
			}
		})
	}
}

// T20 (R12.4, E12): a user file without a block gets one at the end, holding only the phase's points,
// after exactly one blank line, whether or not the file ended in a line break.
func TestAddIndexPointsForPhaseAppendsABlockToAUserFile(t *testing.T) {
	testCases := []struct {
		name         string
		existingText string
	}{
		{name: "without a final line break", existingText: "# Notes\nmy text"},
		{name: "with a final line break", existingText: "# Notes\nmy text\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newForgeIndexTestStore()
			writeForgeIndexTestFile(t, fileStore, testCase.existingText)
			service := newForgeIndexTestService(fileStore, ".forge")

			err := service.AddIndexPointsForPhase(sharedmodels.PhaseDesign)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			designPoints := expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseDesign]
			expectedText := "# Notes\nmy text\n\n" + forgeIndexTestBlock(forgeIndexTestPointLines(designPoints))
			if actualText := readForgeIndexTestFile(t, fileStore); actualText != expectedText {
				t.Errorf("expected:\n%q\ngot:\n%q", expectedText, actualText)
			}
		})
	}
}

// T21 (R12.5, E15, F06): phases without points return nil and touch nothing, even on stores whose reads, writes
// or exists checks fail, so any file access would surface as an error.
func TestAddIndexPointsForPhaseSkipsPhasesWithoutPoints(t *testing.T) {
	existsFailingStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), existsError: errForgeIndexTestExists}
	stores := map[string]types.FileStore{
		"failing store":        testutil.FailingFileStore{},
		"exists failing store": existsFailingStore,
	}
	phases := []sharedmodels.ProjectPhase{sharedmodels.PhaseMonitor, "unknown", "", "Intake"}

	for storeName, fileStore := range stores {
		for _, phase := range phases {
			t.Run(fmt.Sprintf("%s/%q", storeName, string(phase)), func(t *testing.T) {
				service := newForgeIndexTestService(fileStore, ".forge")

				err := service.AddIndexPointsForPhase(phase)

				if err != nil {
					t.Errorf("expected nil, got %v", err)
				}
			})
		}
	}
	if existsFailingStore.writeCount != 0 {
		t.Errorf("expected zero writes, got %d", existsFailingStore.writeCount)
	}
}

// T22 (R12.6, E21, E24): a read failure is ErrReadingForgeIndex, a write failure is ErrWritingForgeIndex, a missing
// file at load is nil, and the old file stays as it was.
func TestAddIndexPointsForPhaseReturnsTypedErrors(t *testing.T) {
	t.Run("read failure", func(t *testing.T) {
		fileStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), readError: errForgeIndexTestRead}
		writeForgeIndexTestFile(t, fileStore.writeCountingFileStore, forgeIndexTestInitFile())
		service := newForgeIndexTestService(fileStore, ".forge")

		err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

		requireForgeIndexReadingError(t, err)
		if !errors.Is(err, errForgeIndexTestRead) {
			t.Errorf("expected the cause to be reachable, got %v", err)
		}
		if fileStore.writeCount != 0 {
			t.Errorf("expected zero writes, got %d", fileStore.writeCount)
		}
	})

	t.Run("write failure", func(t *testing.T) {
		fileStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), writeError: errForgeIndexTestWrite}
		writeForgeIndexTestFile(t, fileStore.writeCountingFileStore, forgeIndexTestInitFile())
		service := newForgeIndexTestService(fileStore, ".forge")

		err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

		requireForgeIndexWritingError(t, err)
		if !errors.Is(err, errForgeIndexTestWrite) {
			t.Errorf("expected the cause to be reachable, got %v", err)
		}
		if actualText := readForgeIndexTestFile(t, fileStore); actualText != forgeIndexTestInitFile() {
			t.Errorf("expected the old file to stay, got %q", actualText)
		}
	})

	t.Run("failing store", func(t *testing.T) {
		service := newForgeIndexTestService(testutil.FailingFileStore{}, ".forge")

		err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

		requireForgeIndexReadingError(t, err)
		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected ErrDiskFull to be reachable, got %v", err)
		}
	})

	t.Run("file missing at load", func(t *testing.T) {
		fileStore := newForgeIndexTestStore()
		service := newForgeIndexTestService(fileStore, ".forge")

		err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

		if err != nil {
			t.Errorf("expected nil, got %v", err)
		}
		if forgeIndexTestFileExists(t, fileStore) || fileStore.writeCount != 0 {
			t.Error("expected no file and no write")
		}
	})
}

// T23 (R07.1, F02): init plus all eight phases give a block of 18 lines and a file of 29 lines, each path once.
func TestForgeBlockAfterEveryPhaseHasAtMostEighteenLines(t *testing.T) {
	fileStore := newForgeIndexTestStore()
	createForgeIndexTestFile(t, fileStore, ".forge")
	service := newForgeIndexTestService(fileStore, ".forge")
	allPhases := append(forgeIndexTestPhasesWithPoints(), sharedmodels.PhaseMonitor)

	for _, phase := range allPhases {
		if err := service.AddIndexPointsForPhase(phase); err != nil {
			t.Fatalf("phase %s failed: %v", phase, err)
		}
	}

	actualText := readForgeIndexTestFile(t, fileStore)
	if lineCount := strings.Count(actualText, "\n"); lineCount != 29 {
		t.Errorf("expected a file of 29 lines, got %d", lineCount)
	}
	actualIndex := findForgeIndexTestIndex(t, fileStore)
	if blockLineCount := 3 + len(actualIndex.Points); blockLineCount != 18 {
		t.Errorf("expected a block of 18 lines, got %d", blockLineCount)
	}
	seenPaths := map[string]bool{}
	for _, path := range forgeIndexTestPaths(actualIndex.Points) {
		if seenPaths[path] {
			t.Errorf("expected %q once, it is listed twice", path)
		}
		seenPaths[path] = true
	}
}

// T24 (R07.1, E16): a 300-line file passes through whole, with no cut and no warning.
func TestAddIndexPointsForPhaseDoesNotCutALongFile(t *testing.T) {
	fileStore := newForgeIndexTestStore()
	var linesAbove, linesBelow strings.Builder
	for lineNumber := 0; lineNumber < 150; lineNumber++ {
		fmt.Fprintf(&linesAbove, "user line above %d\n", lineNumber)
		fmt.Fprintf(&linesBelow, "user line below %d\n", lineNumber)
	}
	initPointLines := forgeIndexTestPointLines([]sharedmodels.ForgeIndexPoint{forgeIndexTestInitPoint(".forge")})
	writeForgeIndexTestFile(t, fileStore, linesAbove.String()+forgeIndexTestBlock(initPointLines)+linesBelow.String())
	service := newForgeIndexTestService(fileStore, ".forge")

	err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	researchPoints := expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseResearch]
	expectedPoints := append([]sharedmodels.ForgeIndexPoint{forgeIndexTestInitPoint(".forge")}, researchPoints...)
	expectedText := linesAbove.String() + forgeIndexTestBlock(forgeIndexTestPointLines(expectedPoints)) + linesBelow.String()
	if actualText := readForgeIndexTestFile(t, fileStore); actualText != expectedText {
		t.Error("expected all 300 user lines to be kept, the saved file differs")
	}
	readText, readError := service.ReadForgeIndexText()
	if readError != nil || readText != expectedText {
		t.Errorf("expected ReadForgeIndexText to return the whole file, got error %v and %d bytes", readError, len(readText))
	}
}

// T25 (R04.4, E22): the text comes back unchanged; an empty or missing file gives "" and no error.
func TestReadForgeIndexTextReturnsTheTextOrEmpty(t *testing.T) {
	testCases := []struct {
		name         string
		existingText string
		fileExists   bool
	}{
		{name: "file with text", existingText: "# Notes\r\nü ✓\n", fileExists: true},
		{name: "empty file", existingText: "", fileExists: true},
		{name: "missing file", existingText: "", fileExists: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newForgeIndexTestStore()
			if testCase.fileExists {
				writeForgeIndexTestFile(t, fileStore, testCase.existingText)
			}
			service := newForgeIndexTestService(fileStore, ".forge")

			actualText, err := service.ReadForgeIndexText()

			if err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			if actualText != testCase.existingText {
				t.Errorf("expected %q, got %q", testCase.existingText, actualText)
			}
		})
	}
}

// T26 (R04.4): any read failure other than a missing file is an ErrReadingForgeIndex with the cause kept.
func TestReadForgeIndexTextReturnsReadingErrorOnOtherFailures(t *testing.T) {
	t.Run("read that fails", func(t *testing.T) {
		fileStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), readError: errForgeIndexTestRead}
		service := newForgeIndexTestService(fileStore, ".forge")

		actualText, err := service.ReadForgeIndexText()

		requireForgeIndexReadingError(t, err)
		if !errors.Is(err, errForgeIndexTestRead) {
			t.Errorf("expected the cause to be reachable, got %v", err)
		}
		if actualText != "" {
			t.Errorf("expected no text, got %q", actualText)
		}
	})

	t.Run("failing store", func(t *testing.T) {
		service := newForgeIndexTestService(testutil.FailingFileStore{}, ".forge")

		_, err := service.ReadForgeIndexText()

		requireForgeIndexReadingError(t, err)
		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected ErrDiskFull to be reachable, got %v", err)
		}
		if errors.Is(err, fs.ErrNotExist) {
			t.Error("expected a failure that is not a missing file")
		}
	})
}

// T27 (R12, R05, E05): a goal that looks like a marker line does not stop the real block from growing.
func TestInitFileWithAMarkerLookingGoalStillGrowsOneBlock(t *testing.T) {
	testCases := []struct {
		name string
		goal string
	}{
		{name: "end marker as the goal", goal: sharedrepositories.ForgeIndexEndMarker},
		{name: "start marker as the goal", goal: sharedrepositories.ForgeIndexStartMarker},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newForgeIndexTestStore()
			service := newForgeIndexTestService(fileStore, ".forge")
			if _, err := service.CreateForgeIndex("demo", testCase.goal); err != nil {
				t.Fatalf("init failed: %v", err)
			}

			err := service.AddIndexPointsForPhase(sharedmodels.PhaseIntake)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			actualIndex := findForgeIndexTestIndex(t, fileStore)
			expectedPoints := append([]sharedmodels.ForgeIndexPoint{forgeIndexTestInitPoint(".forge")},
				expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseIntake]...)
			if !samePoints(actualIndex.Points, expectedPoints) {
				t.Errorf("expected points %+v, got %+v", expectedPoints, actualIndex.Points)
			}
			expectedHeader := sharedmappers.ToNewForgeIndex("demo", testCase.goal, ".forge").TextBeforeBlock
			if actualIndex.TextBeforeBlock != expectedHeader {
				t.Errorf("expected the header to stay %q, got %q", expectedHeader, actualIndex.TextBeforeBlock)
			}
			if actualIndex.TextAfterBlock != "" {
				t.Errorf("expected nothing after the block, got %q", actualIndex.TextAfterBlock)
			}
		})
	}
}

// T28 (R04.3, R04.4, R12.6, F03): only a failed save or exists check in CreateForgeIndex is logged, once, at error
// level. Failures in AddIndexPointsForPhase and ReadForgeIndexText write no error or warn line (the decorator logs).
func TestForgeIndexServiceLogsOnlyTheCreateSaveFailure(t *testing.T) {
	t.Run("create save failure logs one error line", func(t *testing.T) {
		var logBuffer bytes.Buffer
		fileStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), writeError: testutil.ErrDiskFull}
		service := newForgeIndexTestServiceWithLogger(fileStore, newForgeIndexTestLogger(&logBuffer))

		_, err := service.CreateForgeIndex("demo", "post to X")

		requireForgeIndexWritingError(t, err)
		if errorLines := countForgeIndexTestLogLines(logBuffer.String(), "ERROR"); errorLines != 1 {
			t.Errorf("expected exactly one error line, got %d in %q", errorLines, logBuffer.String())
		}
	})

	t.Run("create exists failure logs one error line", func(t *testing.T) {
		var logBuffer bytes.Buffer
		fileStore := &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), existsError: errForgeIndexTestExists}
		service := newForgeIndexTestServiceWithLogger(fileStore, newForgeIndexTestLogger(&logBuffer))

		_, err := service.CreateForgeIndex("demo", "post to X")

		requireForgeIndexWritingError(t, err)
		if errorLines := countForgeIndexTestLogLines(logBuffer.String(), "ERROR"); errorLines != 1 {
			t.Errorf("expected exactly one error line, got %d in %q", errorLines, logBuffer.String())
		}
	})

	failureCases := []struct {
		name      string
		fileStore *failingMethodFileStore
		act       func(service types.ForgeIndexService) error
	}{
		{
			name:      "add read failure",
			fileStore: &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), readError: errForgeIndexTestRead},
			act: func(service types.ForgeIndexService) error {
				return service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)
			},
		},
		{
			name:      "add write failure",
			fileStore: &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), writeError: errForgeIndexTestWrite},
			act: func(service types.ForgeIndexService) error {
				return service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)
			},
		},
		{
			name:      "read failure",
			fileStore: &failingMethodFileStore{writeCountingFileStore: newForgeIndexTestStore(), readError: errForgeIndexTestRead},
			act: func(service types.ForgeIndexService) error {
				_, err := service.ReadForgeIndexText()
				return err
			},
		},
	}
	for _, failureCase := range failureCases {
		t.Run(failureCase.name+" logs no error or warn line", func(t *testing.T) {
			var logBuffer bytes.Buffer
			writeForgeIndexTestFile(t, failureCase.fileStore.writeCountingFileStore, forgeIndexTestInitFile())
			service := newForgeIndexTestServiceWithLogger(failureCase.fileStore, newForgeIndexTestLogger(&logBuffer))

			err := failureCase.act(service)

			if err == nil {
				t.Fatal("expected an error")
			}
			logText := logBuffer.String()
			if countForgeIndexTestLogLines(logText, "ERROR") != 0 || countForgeIndexTestLogLines(logText, "WARN") != 0 {
				t.Errorf("expected no error or warn line, got %q", logText)
			}
		})
	}
}

// T29 (R12.1, D17, F07): after the forge folder moves, the old points stay and the new ones are added.
func TestAddIndexPointsForPhaseAfterTheForgeFolderMovedKeepsOldPointsAndAddsNewOnes(t *testing.T) {
	fileStore := newForgeIndexTestStore()
	createForgeIndexTestFile(t, fileStore, ".forge")
	oldService := newForgeIndexTestService(fileStore, ".forge")
	if err := oldService.AddIndexPointsForPhase(sharedmodels.PhaseResearch); err != nil {
		t.Fatalf("first phase failed: %v", err)
	}
	movedService := newForgeIndexTestService(fileStore, "other/.forge")

	err := movedService.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedPoints := []sharedmodels.ForgeIndexPoint{forgeIndexTestInitPoint(".forge")}
	expectedPoints = append(expectedPoints, expectedForgeIndexTestPoints(".forge")[sharedmodels.PhaseResearch]...)
	expectedPoints = append(expectedPoints, expectedForgeIndexTestPoints("other/.forge")[sharedmodels.PhaseResearch]...)
	actualIndex := findForgeIndexTestIndex(t, fileStore)
	if !samePoints(actualIndex.Points, expectedPoints) {
		t.Errorf("expected points %+v, got %+v", expectedPoints, actualIndex.Points)
	}
}

// T30 (R04.4, R12.6, D28, D42): a symbolic link counts as an existing file that cannot be read. Init keeps it,
// and reading or adding points returns ErrReadingForgeIndex with ErrSymbolicLink reachable (not "missing").
func TestForgeIndexServiceTreatsASymbolicLinkAsAnExistingFileThatCannotBeRead(t *testing.T) {
	t.Run("create keeps the link with no write", func(t *testing.T) {
		fileStore := newForgeIndexTestLinkStore()
		service := newForgeIndexTestService(fileStore, ".forge")

		result, err := service.CreateForgeIndex("demo", "post to X")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result.Status != sharedmodels.ForgeIndexKept || result.LineCount != 0 {
			t.Errorf("expected status kept and 0 lines, got %+v", result)
		}
		if fileStore.writeCount != 0 {
			t.Errorf("expected zero writes, got %d", fileStore.writeCount)
		}
	})

	t.Run("read returns a reading error", func(t *testing.T) {
		fileStore := newForgeIndexTestLinkStore()
		service := newForgeIndexTestService(fileStore, ".forge")

		actualText, err := service.ReadForgeIndexText()

		requireForgeIndexReadingError(t, err)
		if !errors.Is(err, storage.ErrSymbolicLink) {
			t.Errorf("expected ErrSymbolicLink to be reachable, got %v", err)
		}
		if actualText != "" {
			t.Errorf("expected no text, got %q", actualText)
		}
	})

	t.Run("adding points returns a reading error and writes nothing", func(t *testing.T) {
		fileStore := newForgeIndexTestLinkStore()
		service := newForgeIndexTestService(fileStore, ".forge")

		err := service.AddIndexPointsForPhase(sharedmodels.PhaseResearch)

		requireForgeIndexReadingError(t, err)
		if !errors.Is(err, storage.ErrSymbolicLink) {
			t.Errorf("expected ErrSymbolicLink to be reachable, got %v", err)
		}
		if fileStore.writeCount != 0 {
			t.Errorf("expected zero writes, got %d", fileStore.writeCount)
		}
	})
}
