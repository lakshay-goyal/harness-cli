package intake_test

import (
	"bytes"
	"errors"
	"io/fs"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// intentServiceTestFileName is where the intent repository keeps the contract.
const intentServiceTestFileName = "intent.yaml"

// newTestIntentService builds a real intent service on top of any FileStore.
func newTestIntentService(fileStore types.FileStore) types.IntentService {
	intentRepository := intakerepositories.NewIntentRepository(fileStore)
	return intake.NewIntentService(intentRepository, testutil.DiscardLogger())
}

// writeIntentFileForServiceTest puts raw intent.yaml bytes into the store, the way a user would hand-write the file.
func writeIntentFileForServiceTest(t *testing.T, fileStore types.FileStore, content string) {
	t.Helper()

	if err := fileStore.WriteFile(intentServiceTestFileName, []byte(content)); err != nil {
		t.Fatalf("could not write intent.yaml for the test: %v", err)
	}
}

// saveIntentForServiceTest saves a contract through the real repository.
func saveIntentForServiceTest(t *testing.T, fileStore types.FileStore, intent *intakemodels.IntentContract) {
	t.Helper()

	if err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent for the test: %v", err)
	}
}

// signIntentForServiceTest sets a correct signature on the contract, the way S29 will.
func signIntentForServiceTest(t *testing.T, intentService types.IntentService, intent *intakemodels.IntentContract) {
	t.Helper()

	contentHash, err := intentService.IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent for the test: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: contentHash}
}

// T08 (R07): the PRD §7.1 example is a valid contract.
func TestValidateIntentAcceptsTheJobSearchExample(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForServiceTest(t, fileStore, testutil.JobSearchIntentYAML)
	intentService := newTestIntentService(fileStore)

	problems, err := intentService.ValidateIntent()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(problems) != 0 {
		t.Errorf("expected no problems, got %+v", problems)
	}
}

// T18 (R07, R08): every problem is returned in rule order, together with ErrIntentInvalid.
func TestValidateIntentReturnsEveryProblemInOrderWithInvalidError(t *testing.T) {
	brokenYAML := strings.Replace(testutil.JobSearchIntentYAML,
		`goal: "Apply to remote senior backend roles that fit me, with tailored materials"`, `goal: ""`, 1)
	brokenYAML = strings.Replace(brokenYAML, "autonomy: L1", "autonomy: L9", 1)
	brokenYAML = strings.Replace(brokenYAML, "check: judge(rubric/cover-letter.md)", "check: judge()", 1)
	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForServiceTest(t, fileStore, brokenYAML)
	intentService := newTestIntentService(fileStore)

	problems, err := intentService.ValidateIntent()

	expectedProblems := []sharedmodels.ValidationProblem{
		{Path: "goal", Message: "goal is required"},
		{Path: "autonomy", Message: "autonomy must be one of L0, L1, L2, L3"},
		{Path: "success_criteria[2].rubric", Message: "a judge check needs a rubric"},
	}
	if !reflect.DeepEqual(problems, expectedProblems) {
		t.Errorf("expected problems\n%+v\ngot\n%+v", expectedProblems, problems)
	}
	var invalidError *intakeerrors.ErrIntentInvalid
	if !errors.As(err, &invalidError) {
		t.Fatalf("expected ErrIntentInvalid, got %v", err)
	}
	if invalidError.ProblemCount != 3 {
		t.Errorf("expected a problem count of 3, got %d", invalidError.ProblemCount)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
	}
}

// T19 (R03, E01): with no intent.yaml every read returns ErrIntentNotFound (exit 3) and no file appears.
func TestIntentServiceReturnsNotFoundWhenThereIsNoIntent(t *testing.T) {
	testCases := []struct {
		name       string
		callMethod func(intentService types.IntentService) error
	}{
		{name: "GetIntent", callMethod: func(intentService types.IntentService) error { _, err := intentService.GetIntent(); return err }},
		{name: "DescribeIntent", callMethod: func(intentService types.IntentService) error { _, err := intentService.DescribeIntent(); return err }},
		{name: "ValidateIntent", callMethod: func(intentService types.IntentService) error { _, err := intentService.ValidateIntent(); return err }},
		{name: "CheckIntentFile", callMethod: func(intentService types.IntentService) error { _, err := intentService.CheckIntentFile(); return err }},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			intentService := newTestIntentService(fileStore)

			err := testCase.callMethod(intentService)

			var notFoundError *intakeerrors.ErrIntentNotFound
			if !errors.As(err, &notFoundError) {
				t.Fatalf("expected ErrIntentNotFound, got %v", err)
			}
			if !strings.HasSuffix(notFoundError.Location, "intent.yaml") {
				t.Errorf("expected the location to name intent.yaml, got %q", notFoundError.Location)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
				t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeNotFound, sharederrors.ExitCodeFor(err))
			}
			files, listError := fileStore.ListFiles("")
			if listError != nil || len(files) != 0 {
				t.Errorf("expected no file to be created, got %q (err %v)", files, listError)
			}
		})
	}
}

// intentExistsFailingFileStore keeps files in memory but cannot check whether a file exists.
type intentExistsFailingFileStore struct {
	*storage.MemoryFileStore
}

// FileExists always fails with the shared fake storage error.
func (store intentExistsFailingFileStore) FileExists(string) (bool, error) {
	return false, testutil.ErrDiskFull
}

// T20 (R04, E28, finder E37): a storage failure is logged at error level and returned as ErrLoadingIntent (exit 1).
func TestIntentServiceReturnsLoadingErrorWhenStorageFails(t *testing.T) {
	testCases := []struct {
		name      string
		fileStore types.FileStore
	}{
		{name: "reading the file fails", fileStore: testutil.UnreadableIntentFileStore{FileStore: storage.NewMemoryFileStore()}},
		{name: "checking for the file fails", fileStore: intentExistsFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var logOutput bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logOutput, nil))
			intentService := intake.NewIntentService(intakerepositories.NewIntentRepository(testCase.fileStore), logger)

			_, getError := intentService.GetIntent()
			_, describeError := intentService.DescribeIntent()
			_, validateError := intentService.ValidateIntent()
			_, checkFileError := intentService.CheckIntentFile()

			for _, err := range []error{getError, describeError, validateError, checkFileError} {
				var loadingError *intakeerrors.ErrLoadingIntent
				if !errors.As(err, &loadingError) {
					t.Fatalf("expected ErrLoadingIntent, got %v", err)
				}
				if !errors.Is(err, testutil.ErrDiskFull) {
					t.Errorf("expected the storage cause to be kept, got %v", err)
				}
				if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
					t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInternalError, sharederrors.ExitCodeFor(err))
				}
			}
			if !strings.Contains(logOutput.String(), "level=ERROR") {
				t.Errorf("expected the failure to be logged at error level, got %q", logOutput.String())
			}
		})
	}
}

// vanishingIntentFileStore says intent.yaml exists, but the file is gone by the time it is read
// (another process deleted it between the two calls).
type vanishingIntentFileStore struct {
	*storage.MemoryFileStore
}

// FileExists always says the file is there.
func (store vanishingIntentFileStore) FileExists(string) (bool, error) {
	return true, nil
}

// ReadFile always fails the way a deleted file does.
func (store vanishingIntentFileStore) ReadFile(string) ([]byte, error) {
	return nil, fs.ErrNotExist
}

// Review F04 (R03): a file deleted between the existence check and the read is still "not found" (exit 3), not a storage failure.
func TestIntentServiceReturnsNotFoundWhenTheFileVanishesBeforeTheRead(t *testing.T) {
	intentService := newTestIntentService(vanishingIntentFileStore{MemoryFileStore: storage.NewMemoryFileStore()})

	_, err := intentService.GetIntent()

	var notFoundError *intakeerrors.ErrIntentNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrIntentNotFound, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeNotFound, sharederrors.ExitCodeFor(err))
	}
}

// Review F04 (spec §5 row 10): ValidateIntent logs "intent validated" with the problem count at info level.
func TestValidateIntentLogsTheProblemCount(t *testing.T) {
	brokenYAML := strings.Replace(testutil.JobSearchIntentYAML,
		`goal: "Apply to remote senior backend roles that fit me, with tailored materials"`, `goal: ""`, 1)
	brokenYAML = strings.Replace(brokenYAML, "autonomy: L1", "autonomy: L9", 1)
	brokenYAML = strings.Replace(brokenYAML, "check: judge(rubric/cover-letter.md)", "check: judge()", 1)
	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForServiceTest(t, fileStore, brokenYAML)
	var logOutput bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logOutput, nil))
	intentService := intake.NewIntentService(intakerepositories.NewIntentRepository(fileStore), logger)

	_, err := intentService.ValidateIntent()

	var invalidError *intakeerrors.ErrIntentInvalid
	if !errors.As(err, &invalidError) {
		t.Fatalf("expected ErrIntentInvalid, got %v", err)
	}
	expectedLogLine := `level=INFO msg="intent validated" problems=3`
	if !strings.Contains(logOutput.String(), expectedLogLine) {
		t.Errorf("expected the log to contain %q, got %q", expectedLogLine, logOutput.String())
	}
}

// T21 (R05, E03): a malformed file is ErrIntentMalformed (exit 2) naming the location and the YAML line.
func TestIntentServiceReturnsMalformedForBadYAML(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForServiceTest(t, fileStore, strings.Replace(testutil.JobSearchIntentYAML, "autonomy: L1", "autonmy: L1", 1))
	intentService := newTestIntentService(fileStore)
	location := intakerepositories.NewIntentRepository(fileStore).StorageLocation()

	_, getError := intentService.GetIntent()
	_, describeError := intentService.DescribeIntent()
	_, validateError := intentService.ValidateIntent()
	_, checkFileError := intentService.CheckIntentFile()

	for _, err := range []error{getError, describeError, validateError, checkFileError} {
		var malformedError *intakeerrors.ErrIntentMalformed
		if !errors.As(err, &malformedError) {
			t.Fatalf("expected ErrIntentMalformed, got %v", err)
		}
		var decodeError *intakerepositories.IntentDecodeError
		if !errors.As(err, &decodeError) {
			t.Errorf("expected the decode error to be kept as the cause, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
		}
		if !strings.Contains(err.Error(), location) || !strings.Contains(err.Error(), "line 11") {
			t.Errorf("expected the message to name %q and line 11, got %q", location, err.Error())
		}
	}
}

// T22 (R20, E21, E22): DescribeIntent returns the hash and whether the signature still matches.
func TestDescribeIntentReturnsHashAndSignatureMatch(t *testing.T) {
	t.Run("unsigned", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForServiceTest(t, fileStore, testutil.JobSearchIntentYAML)
		intentService := newTestIntentService(fileStore)
		expectedHash, hashError := intentService.IntentHash(testutil.NewJobSearchIntent())

		description, err := intentService.DescribeIntent()

		if err != nil || hashError != nil {
			t.Fatalf("expected no errors, got describe %v and hash %v", err, hashError)
		}
		if description.ContentHash != expectedHash || description.SignatureMatches {
			t.Errorf("expected hash %q and no signature match, got %q and %v", expectedHash, description.ContentHash, description.SignatureMatches)
		}
		if description.Location != intakerepositories.NewIntentRepository(fileStore).StorageLocation() {
			t.Errorf("expected the repository's location, got %q", description.Location)
		}
		if !reflect.DeepEqual(description.Intent, testutil.NewJobSearchIntent()) {
			t.Errorf("expected the fixture contract, got %#v", description.Intent)
		}
	})

	t.Run("signed correctly", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		intentService := newTestIntentService(fileStore)
		intent := testutil.NewJobSearchIntent()
		signIntentForServiceTest(t, intentService, intent)
		saveIntentForServiceTest(t, fileStore, intent)

		description, err := intentService.DescribeIntent()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !description.SignatureMatches || description.ContentHash != intent.Signature.ContentHash {
			t.Errorf("expected the signature to match hash %q, got %+v", intent.Signature.ContentHash, description)
		}
	})

	t.Run("signed then edited", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		intentService := newTestIntentService(fileStore)
		intent := testutil.NewJobSearchIntent()
		signIntentForServiceTest(t, intentService, intent)
		intent.Goal = "a goal edited by hand"
		saveIntentForServiceTest(t, fileStore, intent)

		description, err := intentService.DescribeIntent()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if description.SignatureMatches {
			t.Error("expected the signature not to match after the edit")
		}
	})

	t.Run("unhashable settings", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForServiceTest(t, fileStore, strings.Replace(testutil.JobSearchIntentYAML, "min_salary: ask", "min_salary: .nan", 1))
		intentService := newTestIntentService(fileStore)

		_, err := intentService.DescribeIntent()

		var unhashableError *intakeerrors.ErrIntentUnhashable
		if !errors.As(err, &unhashableError) {
			t.Fatalf("expected ErrIntentUnhashable, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
		}
	})
}

// editedGoalIntentYAML is the fixture with another goal: still valid, but with another content hash.
func editedGoalIntentYAML() string {
	return strings.Replace(testutil.JobSearchIntentYAML,
		`goal: "Apply to remote senior backend roles that fit me, with tailored materials"`, `goal: "a goal edited between two reads"`, 1)
}

// Review F01 (R24, D06): CheckIntentFile reads intent.yaml once and returns the hash of the contract it checked,
// even when the file changes right after that read.
func TestCheckIntentFileReadsTheFileOnceAndHashesWhatItChecked(t *testing.T) {
	fileStore := &testutil.ChangingIntentFileStore{
		FileStore:    storage.NewMemoryFileStore(),
		FirstContent: testutil.JobSearchIntentYAML,
		LaterContent: editedGoalIntentYAML(),
	}
	intentService := newTestIntentService(fileStore)
	expectedHash, hashError := intentService.IntentHash(testutil.NewJobSearchIntent())

	intentCheck, err := intentService.CheckIntentFile()

	if err != nil || hashError != nil {
		t.Fatalf("expected no errors, got check %v and hash %v", err, hashError)
	}
	if fileStore.ReadCount != 1 {
		t.Errorf("expected intent.yaml to be read once, it was read %d times", fileStore.ReadCount)
	}
	if intentCheck.ContentHash != expectedHash {
		t.Errorf("expected the hash of the checked fixture %q, got %q", expectedHash, intentCheck.ContentHash)
	}
	if len(intentCheck.Problems) != 0 {
		t.Errorf("expected no problems, got %+v", intentCheck.Problems)
	}
}

// Review F01 (R07, R08, R20): with problems CheckIntentFile returns them all, no hash, and ErrIntentInvalid (exit 2).
func TestCheckIntentFileReturnsProblemsWithInvalidError(t *testing.T) {
	brokenYAML := strings.Replace(testutil.JobSearchIntentYAML,
		`goal: "Apply to remote senior backend roles that fit me, with tailored materials"`, `goal: ""`, 1)
	brokenYAML = strings.Replace(brokenYAML, "autonomy: L1", "autonomy: L9", 1)
	unhashableYAML := strings.Replace(testutil.JobSearchIntentYAML, "min_salary: ask", "min_salary: .nan", 1)
	testCases := []struct {
		name          string
		content       string
		expectedPaths []string
	}{
		{name: "broken rules", content: brokenYAML, expectedPaths: []string{"goal", "autonomy"}},
		{name: "unhashable settings", content: unhashableYAML, expectedPaths: []string{"(intent)"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := &testutil.ChangingIntentFileStore{
				FileStore:    storage.NewMemoryFileStore(),
				FirstContent: testCase.content,
				LaterContent: testutil.JobSearchIntentYAML,
			}
			intentService := newTestIntentService(fileStore)

			intentCheck, err := intentService.CheckIntentFile()

			var invalidError *intakeerrors.ErrIntentInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrIntentInvalid, got %v", err)
			}
			if invalidError.ProblemCount != len(testCase.expectedPaths) {
				t.Errorf("expected a problem count of %d, got %d", len(testCase.expectedPaths), invalidError.ProblemCount)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
			}
			var problemPaths []string
			for _, problem := range intentCheck.Problems {
				problemPaths = append(problemPaths, problem.Path)
			}
			if !reflect.DeepEqual(problemPaths, testCase.expectedPaths) {
				t.Errorf("expected problems at %q, got %+v", testCase.expectedPaths, intentCheck.Problems)
			}
			if intentCheck.ContentHash != "" {
				t.Errorf("expected no hash for an invalid contract, got %q", intentCheck.ContentHash)
			}
			if fileStore.ReadCount != 1 {
				t.Errorf("expected intent.yaml to be read once, it was read %d times", fileStore.ReadCount)
			}
		})
	}
}

// Review F01 (spec §5 row 10): CheckIntentFile logs "intent validated" with the problem count at info level.
func TestCheckIntentFileLogsTheProblemCount(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForServiceTest(t, fileStore, testutil.JobSearchIntentYAML)
	var logOutput bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logOutput, nil))
	intentService := intake.NewIntentService(intakerepositories.NewIntentRepository(fileStore), logger)

	_, err := intentService.CheckIntentFile()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedLogLine := `level=INFO msg="intent validated" problems=0`
	if !strings.Contains(logOutput.String(), expectedLogLine) {
		t.Errorf("expected the log to contain %q, got %q", expectedLogLine, logOutput.String())
	}
}

// F03: an assumption slot may be dotted words (adopt records spec.nodes.<id>.effects); bad shapes are refused.
func TestValidateIntentChecksTheShapeOfDottedAssumptionSlots(t *testing.T) {
	tests := []struct {
		slot      string
		wantValid bool
	}{
		{"spec.nodes.send_reply.effects", true},
		{"Spec.x", false},
		{"spec..x", false},
	}
	for _, test := range tests {
		t.Run(test.slot, func(t *testing.T) {
			intent := &intakemodels.IntentContract{Assumptions: []intakemodels.Assumption{{Slot: test.slot, Value: "x", Assumed: true}}}

			problems := intake.CheckAssumptions(intent.Assumptions)

			if (len(problems) == 0) != test.wantValid {
				t.Errorf("slot %q: expected valid=%v, got problems %v", test.slot, test.wantValid, problems)
			}
		})
	}
}
