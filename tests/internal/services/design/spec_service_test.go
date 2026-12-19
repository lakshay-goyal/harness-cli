package design_test

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testSpecPath is where the spec service tests keep the spec inside the store.
const testSpecPath = "spec.yaml"

// newTestSpecService builds a real spec service on top of any FileStore.
func newTestSpecService(fileStore types.FileStore) types.SpecService {
	specRepository := designrepositories.NewSpecRepository(fileStore)
	return design.NewSpecService(specRepository, testutil.DiscardLogger())
}

// newTestSpecServiceWithLog builds a real spec service whose log lines go into the returned buffer.
func newTestSpecServiceWithLog(fileStore types.FileStore) (types.SpecService, *bytes.Buffer) {
	var logOutput bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logOutput, &slog.HandlerOptions{Level: slog.LevelDebug}))
	specRepository := designrepositories.NewSpecRepository(fileStore)
	return design.NewSpecService(specRepository, logger), &logOutput
}

// loadTestdataSpec loads one test-data file through the real repository.
func loadTestdataSpec(t *testing.T, fileName string) *designmodels.WorkflowSpec {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, fileName, testSpecPath))
	spec, err := specRepository.FindSpec(testSpecPath)
	if err != nil {
		t.Fatalf("could not load %s: %v", fileName, err)
	}
	return spec
}

// loadSpecFromYAML loads a spec written as YAML text through the real repository.
func loadSpecFromYAML(t *testing.T, yamlText string) *designmodels.WorkflowSpec {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(newMemoryStoreWithText(t, testSpecPath, yamlText))
	spec, err := specRepository.FindSpec(testSpecPath)
	if err != nil {
		t.Fatalf("could not load the YAML text: %v", err)
	}
	return spec
}

// newMemoryStoreWithText returns a memory store holding the text at path.
func newMemoryStoreWithText(t *testing.T, path string, text string) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(path, []byte(text)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
	return fileStore
}

// newMinimalValidSpec returns a small spec that breaks no rule: fetch (action) → store (transform).
func newMinimalValidSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "demo",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes: []designmodels.SpecNode{
			{ID: "fetch", Kind: "action", Uses: "mcp:demo/fetch", Effects: "read"},
			{ID: "store", Kind: "transform", In: map[string]string{"row": "fetch.out"}},
		},
		Edges: [][2]string{{"fetch", "store"}},
	}
}

// problem builds one expected validation problem.
func problem(path string, message string) designmodels.SpecValidationProblem {
	return designmodels.SpecValidationProblem{Path: path, Message: message}
}

// emptySpecProblems are the problems of a spec with no values at all (a `{}` or `~` document, or nil).
var emptySpecProblems = []designmodels.SpecValidationProblem{
	problem("version", "unsupported spec version 0 (this Forge reads version 1)"),
	problem("id", "id must be lowercase letters, digits and dashes, at most 60 characters"),
	problem("intent", "intent is required (the path of intent.yaml)"),
	problem("trigger.type", "trigger type must be one of schedule, webhook, poll, manual"),
	problem("nodes", "at least one node is required"),
}

// assertExitCodeAndErrorCode checks the exit code and the machine-readable code of a typed error.
func assertExitCodeAndErrorCode(t *testing.T, err error, expectedExitCode int, expectedErrorCode string) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
	var errorCoder types.ErrorCoder
	if !errors.As(err, &errorCoder) || errorCoder.ErrorCode() != expectedErrorCode {
		t.Errorf("expected error code %q, got %v", expectedErrorCode, err)
	}
}

// T17 (R07, R08): a valid spec gives no problems; problems come back with ErrSpecInvalid.
func TestValidateSpecReturnsProblemsWithInvalidError(t *testing.T) {
	validService := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", testSpecPath))
	brokenService := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "broken_missing_kind_fields.yaml", testSpecPath))

	validProblems, validError := validService.ValidateSpec(testSpecPath)
	brokenProblems, brokenError := brokenService.ValidateSpec(testSpecPath)

	if validError != nil || len(validProblems) != 0 {
		t.Fatalf("expected no problems and no error, got %v and %v", validProblems, validError)
	}
	expectedProblems := []designmodels.SpecValidationProblem{
		problem("nodes[1].prompt", "an llm node needs a prompt"),
		problem("nodes[4].uses", "an action node needs uses"),
	}
	if !reflect.DeepEqual(brokenProblems, expectedProblems) {
		t.Errorf("expected %v, got %v", expectedProblems, brokenProblems)
	}
	var invalidError *designerrors.ErrSpecInvalid
	if !errors.As(brokenError, &invalidError) {
		t.Fatalf("expected ErrSpecInvalid, got %v", brokenError)
	}
	if invalidError.ProblemCount != 2 || invalidError.Path != testSpecPath {
		t.Errorf("expected path %q and 2 problems, got %+v", testSpecPath, invalidError)
	}
	if !strings.Contains(brokenError.Error(), "has 2 problem(s); fix them and run \"forge spec validate\" again") {
		t.Errorf("unexpected message %q", brokenError.Error())
	}
	assertExitCodeAndErrorCode(t, brokenError, sharederrors.ExitCodeInvalidInput, "spec_invalid")
}

// T18 (R03, E01, E39): with no spec file every read returns ErrSpecNotFound naming the location; nothing is created.
func TestSpecServiceReturnsNotFoundWhenThereIsNoSpec(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestSpecService(fileStore)

	_, getError := service.GetSpec("")
	_, describeError := service.DescribeSpec("")
	_, validateError := service.ValidateSpec("")

	for _, err := range []error{getError, describeError, validateError} {
		var notFoundError *designerrors.ErrSpecNotFound
		if !errors.As(err, &notFoundError) {
			t.Fatalf("expected ErrSpecNotFound, got %v", err)
		}
		if notFoundError.Location != "memory:///spec.yaml" {
			t.Errorf("expected location memory:///spec.yaml, got %q", notFoundError.Location)
		}
		if err.Error() != "no workflow spec at memory:///spec.yaml yet; run the design first (run_design)" {
			t.Errorf("unexpected message %q", err.Error())
		}
		assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeNotFound, "spec_not_found")
	}
	files, listError := fileStore.ListFiles("")
	if listError != nil {
		t.Fatalf("could not list the store: %v", listError)
	}
	if len(files) != 0 {
		t.Errorf("expected no files to be created, got %v", files)
	}
}

// specExistsFailingFileStore is a memory store whose FileExists always fails.
type specExistsFailingFileStore struct {
	*storage.MemoryFileStore
}

// FileExists always fails.
func (specExistsFailingFileStore) FileExists(string) (bool, error) {
	return false, testutil.ErrDiskFull
}

// T19 (R04, E19): a storage failure while checking or reading gives ErrLoadingSpec, logged at error level.
func TestSpecServiceReturnsLoadingErrorWhenStorageFails(t *testing.T) {
	testCases := []struct {
		name      string
		fileStore types.FileStore
	}{
		{"read fails", testutil.UnreadableSpecFileStore{FileStore: storage.NewMemoryFileStore()}},
		{"exists check fails", specExistsFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, logOutput := newTestSpecServiceWithLog(testCase.fileStore)

			_, getError := service.GetSpec(testSpecPath)
			_, describeError := service.DescribeSpec(testSpecPath)
			_, validateError := service.ValidateSpec(testSpecPath)

			for _, err := range []error{getError, describeError, validateError} {
				var loadingError *designerrors.ErrLoadingSpec
				if !errors.As(err, &loadingError) {
					t.Fatalf("expected ErrLoadingSpec, got %v", err)
				}
				if !errors.Is(err, testutil.ErrDiskFull) {
					t.Error("expected the storage error to be kept as the cause")
				}
				assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInternalError, "spec_load_failed")
			}
			if !strings.Contains(logOutput.String(), "level=ERROR") {
				t.Errorf("expected an error-level log line, got %q", logOutput.String())
			}
		})
	}
}

// T20 (R05, E03): a typo field gives ErrSpecMalformed with the location and the YAML line.
func TestSpecServiceReturnsMalformedForBadYAML(t *testing.T) {
	service := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "broken_unknown_field.yaml", testSpecPath))

	_, err := service.GetSpec(testSpecPath)

	var malformedError *designerrors.ErrSpecMalformed
	if !errors.As(err, &malformedError) {
		t.Fatalf("expected ErrSpecMalformed, got %v", err)
	}
	if malformedError.Location != "memory:///spec.yaml" {
		t.Errorf("expected location memory:///spec.yaml, got %q", malformedError.Location)
	}
	expectedPrefix := "the workflow spec at memory:///spec.yaml is not valid YAML for this Forge: "
	if !strings.HasPrefix(err.Error(), expectedPrefix) {
		t.Errorf("expected the message to start with %q, got %q", expectedPrefix, err.Error())
	}
	if !strings.Contains(err.Error(), "line") || !strings.Contains(err.Error(), "field effect not found") {
		t.Errorf("expected the decoder reason with its line, got %q", err.Error())
	}
	var decodeError *designrepositories.SpecDecodeError
	if !errors.As(err, &decodeError) {
		t.Error("expected the repository decode error to stay the cause")
	}
	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInvalidInput, "spec_malformed")
}

// readCountingFileStore is a memory store that counts every look at a file.
type readCountingFileStore struct {
	*storage.MemoryFileStore
	lookCount int
}

// ReadFile counts the call and reads.
func (store *readCountingFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.lookCount++
	return store.MemoryFileStore.ReadFile(relativePath)
}

// FileExists counts the call and checks.
func (store *readCountingFileStore) FileExists(relativePath string) (bool, error) {
	store.lookCount++
	return store.MemoryFileStore.FileExists(relativePath)
}

// T21 (R22, E14, E15, E35): unsafe --file values are refused before any read; safe ones load.
func TestSpecServiceRejectsUnsafeFilePaths(t *testing.T) {
	rejectedPaths := []string{
		"../outside.yaml", "/tmp/spec.yaml", "spec.json", "  ", "a/../b.yaml",
		"variants/../../x.yaml", "spec.YAML", "folder/", " spec.yaml ",
	}
	for _, rejectedPath := range rejectedPaths {
		t.Run("rejects "+rejectedPath, func(t *testing.T) {
			fileStore := &readCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
			service := newTestSpecService(fileStore)

			_, err := service.GetSpec(rejectedPath)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "file" {
				t.Fatalf("expected ErrInvalidInput for field file, got %v", err)
			}
			if !strings.HasPrefix(err.Error(), "invalid file: ") {
				t.Errorf("unexpected message %q", err.Error())
			}
			if fileStore.lookCount != 0 {
				t.Errorf("expected no file access, got %d", fileStore.lookCount)
			}
			assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInvalidInput, "invalid_input")
		})
	}

	acceptedPaths := []struct{ requestedPath, storedPath string }{
		{"", "spec.yaml"},
		{"variants/a/spec.yaml", "variants/a/spec.yaml"},
		{"my specs/spec.yml", "my specs/spec.yml"},
		{"./spec.yaml", "spec.yaml"},
		{"a//b.yaml", "a/b.yaml"},
		{"..x/spec.yaml", "..x/spec.yaml"},
	}
	for _, acceptedPath := range acceptedPaths {
		t.Run("accepts "+acceptedPath.requestedPath, func(t *testing.T) {
			service := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", acceptedPath.storedPath))

			spec, err := service.GetSpec(acceptedPath.requestedPath)

			if err != nil {
				t.Fatalf("expected the spec to load, got %v", err)
			}
			if spec.ID != "x-scheduled-posts" {
				t.Errorf("unexpected spec id %q", spec.ID)
			}
		})
	}
}

// T30 (R05, R08, E02): a `{}`, `~` or `null` document is not malformed; it fails validation as an empty spec.
func TestValidateSpecReportsEveryHeaderProblemForAnEmptyDocument(t *testing.T) {
	testCases := []string{"{}\n", "~\n", "null\n"}
	for _, documentText := range testCases {
		t.Run(strings.TrimSpace(documentText), func(t *testing.T) {
			service := newTestSpecService(newMemoryStoreWithText(t, testSpecPath, documentText))

			problems, err := service.ValidateSpec(testSpecPath)

			if !reflect.DeepEqual(problems, emptySpecProblems) {
				t.Errorf("expected %v, got %v", emptySpecProblems, problems)
			}
			var invalidError *designerrors.ErrSpecInvalid
			if !errors.As(err, &invalidError) || invalidError.ProblemCount != len(emptySpecProblems) {
				t.Errorf("expected ErrSpecInvalid with %d problems, got %v", len(emptySpecProblems), err)
			}
		})
	}
}

// T37 (§4.5, E22): a nil spec never panics: SpecHash is unhashable and CheckSpec reports an empty spec.
func TestSpecServiceHandlesANilSpec(t *testing.T) {
	service := newTestSpecService(storage.NewMemoryFileStore())

	hash, hashError := service.SpecHash(nil)
	problems := service.CheckSpec(nil)

	var unhashableError *designerrors.ErrSpecUnhashable
	if !errors.As(hashError, &unhashableError) || hash != "" {
		t.Errorf("expected ErrSpecUnhashable and no hash, got %q and %v", hash, hashError)
	}
	if !reflect.DeepEqual(problems, emptySpecProblems) {
		t.Errorf("expected %v, got %v", emptySpecProblems, problems)
	}
}

// T41 (R04, E36): a folder named like a spec file is a loading error, not a missing file.
func TestSpecServiceReturnsLoadingErrorWhenThePathIsAFolder(t *testing.T) {
	rootDirectory := t.TempDir()
	if err := os.Mkdir(filepath.Join(rootDirectory, "x.yaml"), 0o755); err != nil {
		t.Fatalf("could not create the folder: %v", err)
	}
	service := newTestSpecService(storage.NewLocalFileStore(rootDirectory))

	_, err := service.GetSpec("x.yaml")

	var loadingError *designerrors.ErrLoadingSpec
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingSpec, got %v", err)
	}
	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInternalError, "spec_load_failed")
}

// vanishingFileStore says the file exists, but it is gone by the time it is read.
type vanishingFileStore struct {
	*storage.MemoryFileStore
}

// FileExists says the file is there.
func (vanishingFileStore) FileExists(string) (bool, error) { return true, nil }

// ReadFile finds no file.
func (vanishingFileStore) ReadFile(string) ([]byte, error) { return nil, fs.ErrNotExist }

// T42 (R03, §4.2, E37): a file deleted between the exists check and the read is still "not found" (exit 3).
func TestSpecServiceReturnsNotFoundWhenTheFileVanishesBeforeTheRead(t *testing.T) {
	service := newTestSpecService(vanishingFileStore{MemoryFileStore: storage.NewMemoryFileStore()})

	_, err := service.GetSpec(testSpecPath)

	var notFoundError *designerrors.ErrSpecNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrSpecNotFound, got %v", err)
	}
	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeNotFound, "spec_not_found")
}

// T44 (§5 row 13, E40): validate logs the path and the problem count, never spec content, and never writes.
func TestValidateSpecLogsOnlyThePathAndProblemCount(t *testing.T) {
	fileStore := testutil.NewMemoryStoreWithSpec(t, "broken_missing_kind_fields.yaml", testSpecPath)
	bytesBefore, err := fileStore.ReadFile(testSpecPath)
	if err != nil {
		t.Fatalf("could not read the spec before validating: %v", err)
	}
	service, logOutput := newTestSpecServiceWithLog(fileStore)

	problems, validateError := service.ValidateSpec(testSpecPath)

	if len(problems) != 2 {
		t.Errorf("expected 2 problems, got %d: %+v", len(problems), problems)
	}
	var invalidError *designerrors.ErrSpecInvalid
	if !errors.As(validateError, &invalidError) || invalidError.ProblemCount != 2 {
		t.Fatalf("expected ErrSpecInvalid with 2 problems, got %v", validateError)
	}
	logText := logOutput.String()
	if !strings.Contains(logText, "spec validated") || !strings.Contains(logText, "path=spec.yaml") || !strings.Contains(logText, "problems=2") {
		t.Errorf("expected a \"spec validated\" line with path and problems, got %q", logText)
	}
	for _, specContent := range []string{"x-scheduled-posts", "mcp:google-sheets", "X_API_TOKEN", "an llm node needs a prompt"} {
		if strings.Contains(logText, specContent) {
			t.Errorf("expected no spec content in the log, found %q in %q", specContent, logText)
		}
	}
	bytesAfter, err := fileStore.ReadFile(testSpecPath)
	if err != nil {
		t.Fatalf("could not read the spec after validating: %v", err)
	}
	if !bytes.Equal(bytesBefore, bytesAfter) {
		t.Error("expected validate to leave the file unchanged")
	}
}

// Review F05 (§4.5): every spec error has its exit code, error code and message, and the wrapping
// ones keep their cause. The malformed message replaces control characters from the decoder.
func TestSpecErrorsHaveTheirExitCodesCodesAndMessages(t *testing.T) {
	diskFullError := errors.New("disk full")
	escapeReasonError := errors.New("yaml: unmarshal errors:\n  line 1: field \x1b[31mkey not found")
	twoReasonsError := errors.New("yaml: unmarshal errors:\n  line 1: field key not found\n  line 4: field effect not found")
	testCases := []struct {
		name              string
		err               error
		expectedExitCode  int
		expectedErrorCode string
		expectedMessage   string
		expectedCause     error
	}{
		{"not found", designerrors.NewErrSpecNotFound("memory:///spec.yaml"), sharederrors.ExitCodeNotFound, "spec_not_found",
			`no workflow spec at memory:///spec.yaml yet; run the design first (run_design)`, nil},
		{"loading", designerrors.NewErrLoadingSpec(diskFullError), sharederrors.ExitCodeInternalError, "spec_load_failed",
			"could not load the workflow spec: disk full", diskFullError},
		{"saving", designerrors.NewErrSavingSpec(diskFullError), sharederrors.ExitCodeInternalError, "spec_save_failed",
			"could not save the workflow spec: disk full", diskFullError},
		{"malformed", designerrors.NewErrSpecMalformed("memory:///spec.yaml", escapeReasonError), sharederrors.ExitCodeInvalidInput, "spec_malformed",
			"the workflow spec at memory:///spec.yaml is not valid YAML for this Forge: yaml: unmarshal errors: line 1: field ?[31mkey not found", escapeReasonError},
		{"malformed with two reasons", designerrors.NewErrSpecMalformed("memory:///spec.yaml", twoReasonsError), sharederrors.ExitCodeInvalidInput, "spec_malformed",
			"the workflow spec at memory:///spec.yaml is not valid YAML for this Forge: yaml: unmarshal errors: line 1: field key not found; line 4: field effect not found", twoReasonsError},
		{"invalid", designerrors.NewErrSpecInvalid("spec.yaml", 3), sharederrors.ExitCodeInvalidInput, "spec_invalid",
			`spec.yaml has 3 problem(s); fix them and run "forge spec validate" again`, nil},
		{"unhashable", designerrors.NewErrSpecUnhashable(diskFullError), sharederrors.ExitCodeInvalidInput, "spec_unhashable",
			"could not compute the spec content hash: disk full", diskFullError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			message := testCase.err.Error()

			assertExitCodeAndErrorCode(t, testCase.err, testCase.expectedExitCode, testCase.expectedErrorCode)
			if message != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, message)
			}
			if testCase.expectedCause != nil && !errors.Is(testCase.err, testCase.expectedCause) {
				t.Errorf("expected the cause %v to stay reachable through Unwrap", testCase.expectedCause)
			}
		})
	}
}

// Review F02 (R21, D11; orchestrator decision 2026-12-09): ValidateSpecFile reads the spec once and
// hashes the same content it checked, even when the file changes after that read.
func TestValidateSpecFileReadsTheSpecOnceAndHashesTheCheckedContent(t *testing.T) {
	fileStore := &testutil.ChangingSpecFileStore{
		FileStore:    testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", testSpecPath),
		LaterContent: testutil.SpecTestdata(t, "x_posting_v2_linkedin.yaml"),
	}
	service, logOutput := newTestSpecServiceWithLog(fileStore)
	expectedHash := hashSpecForTest(t, loadTestdataSpec(t, "x_posting_valid.yaml"))

	specCheck, err := service.ValidateSpecFile(testSpecPath)

	if err != nil {
		t.Fatalf("expected a valid spec, got %v", err)
	}
	if fileStore.ReadCount != 1 {
		t.Errorf("expected exactly one read of the spec file, got %d", fileStore.ReadCount)
	}
	if specCheck.ContentHash != expectedHash {
		t.Errorf("expected the hash of the checked content %s, got %s", expectedHash, specCheck.ContentHash)
	}
	if specCheck.Path != testSpecPath || len(specCheck.Problems) != 0 {
		t.Errorf("expected path %q and no problems, got %+v", testSpecPath, specCheck)
	}
	if !strings.Contains(logOutput.String(), "spec validated") || !strings.Contains(logOutput.String(), "problems=0") {
		t.Errorf("expected a \"spec validated\" log line with problems=0, got %q", logOutput.String())
	}
}

// Review F02 (R07, R08, R21): ValidateSpecFile returns the problems with ErrSpecInvalid, no hash, and logs the count.
func TestValidateSpecFileReturnsProblemsWithInvalidError(t *testing.T) {
	service, logOutput := newTestSpecServiceWithLog(testutil.NewMemoryStoreWithSpec(t, "broken_missing_kind_fields.yaml", testSpecPath))
	expectedProblems := []designmodels.SpecValidationProblem{
		problem("nodes[1].prompt", "an llm node needs a prompt"),
		problem("nodes[4].uses", "an action node needs uses"),
	}

	specCheck, err := service.ValidateSpecFile(testSpecPath)

	if !reflect.DeepEqual(specCheck.Problems, expectedProblems) {
		t.Errorf("expected %v, got %v", expectedProblems, specCheck.Problems)
	}
	if specCheck.Path != testSpecPath || specCheck.ContentHash != "" {
		t.Errorf("expected path %q and no hash, got %+v", testSpecPath, specCheck)
	}
	var invalidError *designerrors.ErrSpecInvalid
	if !errors.As(err, &invalidError) || invalidError.ProblemCount != 2 || invalidError.Path != testSpecPath {
		t.Fatalf("expected ErrSpecInvalid for %q with 2 problems, got %v", testSpecPath, err)
	}
	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInvalidInput, "spec_invalid")
	if !strings.Contains(logOutput.String(), "path=spec.yaml") || !strings.Contains(logOutput.String(), "problems=2") {
		t.Errorf("expected a log line with path and problems=2, got %q", logOutput.String())
	}
}

// Review F02 and F04 (R03, R04, R05, R22; orchestrator decision 2026-12-09): ValidateSpecFile reads
// spec.yaml for an empty path and returns the same typed errors as ValidateSpec.
func TestValidateSpecFileUsesTheDefaultPathAndReturnsLoadErrors(t *testing.T) {
	testCases := []struct {
		name              string
		fileStore         types.FileStore
		path              string
		expectedExitCode  int
		expectedErrorCode string
	}{
		{"no file", storage.NewMemoryFileStore(), "", sharederrors.ExitCodeNotFound, "spec_not_found"},
		{"unreadable", testutil.UnreadableSpecFileStore{FileStore: storage.NewMemoryFileStore()}, "", sharederrors.ExitCodeInternalError, "spec_load_failed"},
		{"malformed", testutil.NewMemoryStoreWithSpec(t, "broken_unknown_field.yaml", testSpecPath), "", sharederrors.ExitCodeInvalidInput, "spec_malformed"},
		{"unsafe path", storage.NewMemoryFileStore(), "../outside.yaml", sharederrors.ExitCodeInvalidInput, "invalid_input"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestSpecService(testCase.fileStore)

			specCheck, err := service.ValidateSpecFile(testCase.path)

			assertExitCodeAndErrorCode(t, err, testCase.expectedExitCode, testCase.expectedErrorCode)
			if specCheck.ContentHash != "" || len(specCheck.Problems) != 0 {
				t.Errorf("expected an empty check on failure, got %+v", specCheck)
			}
		})
	}

	defaultService := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", designmodels.DefaultSpecPath))

	specCheck, err := defaultService.ValidateSpecFile("")

	if err != nil || specCheck.Path != designmodels.DefaultSpecPath || len(specCheck.ContentHash) != 64 {
		t.Errorf("expected the default spec to validate with a hash, got %+v and %v", specCheck, err)
	}
}

// Review R2-F05 (R22, R24; orchestrator decision 2026-12-09): a --file value with a control character
// is refused with ErrInvalidInput before any read, and the message never repeats the raw path.
func TestSpecServiceRejectsControlCharactersInFilePaths(t *testing.T) {
	rejectedPaths := []string{"spec\x1b[31m.yaml", "a\nb.yaml", "tab\tname.yaml", "delete\x7f.yaml", "next\u0085line.yaml", "\x00.yaml"}
	for _, rejectedPath := range rejectedPaths {
		t.Run(strconv.Quote(rejectedPath), func(t *testing.T) {
			fileStore := &readCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
			service := newTestSpecService(fileStore)

			_, getError := service.GetSpec(rejectedPath)
			_, validateError := service.ValidateSpecFile(rejectedPath)

			for _, err := range []error{getError, validateError} {
				var invalidInputError *sharederrors.ErrInvalidInput
				if !errors.As(err, &invalidInputError) || invalidInputError.Field != "file" {
					t.Fatalf("expected ErrInvalidInput for field file, got %v", err)
				}
				if err.Error() != "invalid file: the path must not contain control characters" {
					t.Errorf("unexpected message %q", err.Error())
				}
				assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInvalidInput, "invalid_input")
			}
			if fileStore.lookCount != 0 {
				t.Errorf("expected no file access, got %d", fileStore.lookCount)
			}
		})
	}
}
