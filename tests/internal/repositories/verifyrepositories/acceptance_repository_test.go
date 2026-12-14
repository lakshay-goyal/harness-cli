package verifyrepositories_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	verifyrepositories "harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// acceptanceCountingFileStore counts AppendFile calls and remembers the bytes of each one.
type acceptanceCountingFileStore struct {
	types.FileStore
	appendedBytes [][]byte
}

// AppendFile counts the call, then appends to the wrapped store.
func (store *acceptanceCountingFileStore) AppendFile(relativePath string, data []byte) error {
	store.appendedBytes = append(store.appendedBytes, data)
	return store.FileStore.AppendFile(relativePath, data)
}

// acceptanceTestLabels returns two labels shaped like the S49 §4.2 example.
func acceptanceTestLabels() []verifymodels.AcceptanceLabel {
	return []verifymodels.AcceptanceLabel{
		{
			SchemaVersion: verifymodels.CurrentAcceptanceLabelSchemaVersion, SimulationRunID: "run-20261130T000000-a1b2c3", Session: 1,
			Workflow: "x_posting", WorkflowVersion: "v0.1.0", SampleID: "S05", OutputID: "ledger:9",
			Kind: verifymodels.AcceptanceSampleKindRepresentative, FireRunID: "run-20261204T130000-77ab01",
			NodeID: "publish", Connector: "x", Operation: "create_post",
			At: time.Date(2026, 12, 4, 13, 0, 0, 0, time.UTC), Output: `{"text":"lol"}`, Shown: "shown one",
			Verdict: verifymodels.AcceptanceVerdictFail, Accepted: false, Reason: "off-voice",
			LabeledAt: testutil.FixedTime, LabeledBy: verifymodels.AcceptanceLabeledByUser,
		},
		{
			SchemaVersion: verifymodels.CurrentAcceptanceLabelSchemaVersion, SimulationRunID: "run-20261130T000000-a1b2c3", Session: 1,
			Workflow: "x_posting", WorkflowVersion: "v0.1.0", SampleID: "S06", OutputID: "failure:run-20261202T130000-9a41d2",
			Kind: verifymodels.AcceptanceSampleKindEdge, EdgeReason: verifymodels.AcceptanceEdgeReasonFailedFire,
			FireRunID: "run-20261202T130000-9a41d2", At: time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC), Shown: "shown two",
			Verdict: verifymodels.AcceptanceVerdictPass, Accepted: true, Reason: "fine",
			LabeledAt: testutil.FixedTime, LabeledBy: verifymodels.AcceptanceLabeledByUser,
		},
	}
}

// T03 (R09, E24): unknown fields are refused with the line number; a missing file is empty.
func TestFindAcceptanceLabelsRejectsUnknownFields(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := verifyrepositories.NewAcceptanceRepository(fileStore)

	emptyLabels, missingErr := repository.FindAcceptanceLabels()
	if missingErr != nil || len(emptyLabels) != 0 {
		t.Fatalf("expected no labels and no error for a missing file, got %v and %v", emptyLabels, missingErr)
	}

	if err := repository.AppendAcceptanceLabels(acceptanceTestLabels()[:1]); err != nil {
		t.Fatalf("expected the first append to work, got %v", err)
	}
	badLine := `{"schema_version":1,"simulation_run_id":"run-x","surprise":true}` + "\n"
	if err := fileStore.AppendFile(verifymodels.AcceptanceLabelsFile, []byte(badLine)); err != nil {
		t.Fatalf("could not prepare the file: %v", err)
	}

	_, err := repository.FindAcceptanceLabels()

	var decodeError *verifyrepositories.AcceptanceDecodeError
	if !errors.As(err, &decodeError) {
		t.Fatalf("expected an *AcceptanceDecodeError, got %v", err)
	}
	if decodeError.Line != 2 || decodeError.Path != verifymodels.AcceptanceLabelsFile {
		t.Errorf("expected line 2 of %s, got line %d of %s", verifymodels.AcceptanceLabelsFile, decodeError.Line, decodeError.Path)
	}
}

// T58 (E-A35, §4.3): blank lines, other schema versions and bad JSON are decode errors; CRLF and a missing final
// newline are accepted.
func TestFindAcceptanceLabelsLineEndingsAndBlankLines(t *testing.T) {
	validLine := `{"schema_version":1,"simulation_run_id":"run-a","session":1,"output_id":"ledger:1","verdict":"pass","accepted":true,"reason":"ok","labeled_by":"user"}`
	testCases := []struct {
		name          string
		content       string
		expectedCount int
		expectedLine  int // 0 means no error expected
	}{
		{name: "final newline", content: validLine + "\n", expectedCount: 1},
		{name: "no final newline", content: validLine, expectedCount: 1},
		{name: "crlf endings", content: validLine + "\r\n" + validLine + "\r\n", expectedCount: 2},
		{name: "blank line in the middle", content: validLine + "\n\n" + validLine + "\n", expectedLine: 2},
		{name: "whitespace only line", content: validLine + "\n   \n", expectedLine: 2},
		{name: "two newlines at the end", content: validLine + "\n\n", expectedLine: 2},
		{name: "schema version 2", content: strings.Replace(validLine, `"schema_version":1`, `"schema_version":2`, 1) + "\n", expectedLine: 1},
		{name: "not json", content: "{bad\n", expectedLine: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(verifymodels.AcceptanceLabelsFile, []byte(testCase.content)); err != nil {
				t.Fatalf("could not prepare the file: %v", err)
			}

			labels, err := verifyrepositories.NewAcceptanceRepository(fileStore).FindAcceptanceLabels()

			if testCase.expectedLine == 0 {
				if err != nil || len(labels) != testCase.expectedCount {
					t.Errorf("expected %d labels, got %d and error %v", testCase.expectedCount, len(labels), err)
				}
				return
			}
			var decodeError *verifyrepositories.AcceptanceDecodeError
			if !errors.As(err, &decodeError) || decodeError.Line != testCase.expectedLine {
				t.Errorf("expected a decode error on line %d, got %v", testCase.expectedLine, err)
			}
		})
	}
}

// T04 (R23): one AppendFile call for all labels, one compact line each, and the lines decode back equal.
func TestAppendAcceptanceLabelsWritesOneLinePerLabelInOneCall(t *testing.T) {
	countingStore := &acceptanceCountingFileStore{FileStore: storage.NewMemoryFileStore()}
	repository := verifyrepositories.NewAcceptanceRepository(countingStore)
	labels := acceptanceTestLabels()

	emptyErr := repository.AppendAcceptanceLabels(nil)
	appendErr := repository.AppendAcceptanceLabels(labels)

	if emptyErr != nil || appendErr != nil {
		t.Fatalf("expected no errors, got %v and %v", emptyErr, appendErr)
	}
	if len(countingStore.appendedBytes) != 1 {
		t.Fatalf("expected one AppendFile call (none for an empty slice), got %d", len(countingStore.appendedBytes))
	}
	text := string(countingStore.appendedBytes[0])
	if !strings.HasSuffix(text, "\n") || strings.Count(text, "\n") != 2 || strings.Contains(text, "  ") {
		t.Errorf("expected two compact lines each ending in a newline, got %q", text)
	}
	foundLabels, findErr := repository.FindAcceptanceLabels()
	if findErr != nil || !reflect.DeepEqual(foundLabels, labels) {
		t.Errorf("expected the labels back unchanged, got %+v and %v", foundLabels, findErr)
	}
}

// T05 (R10, R23): store errors come back unchanged.
func TestAcceptanceRepositoryReturnsStoreErrorsUnchanged(t *testing.T) {
	repository := verifyrepositories.NewAcceptanceRepository(testutil.FailingFileStore{})

	_, findErr := repository.FindAcceptanceLabels()
	appendErr := repository.AppendAcceptanceLabels(acceptanceTestLabels())

	if !errors.Is(findErr, testutil.ErrDiskFull) {
		t.Errorf("expected the disk error from find, got %v", findErr)
	}
	if !errors.Is(appendErr, testutil.ErrDiskFull) {
		t.Errorf("expected the disk error from append, got %v", appendErr)
	}
}
