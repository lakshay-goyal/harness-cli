package verify_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
)

// labelSourceFakeRepository is an AcceptanceRepository that returns fixed labels or a fixed error.
type labelSourceFakeRepository struct {
	labels []verifymodels.AcceptanceLabel
	err    error
}

// FindAcceptanceLabels returns the fixed labels and error.
func (repository *labelSourceFakeRepository) FindAcceptanceLabels() ([]verifymodels.AcceptanceLabel, error) {
	return repository.labels, repository.err
}

// AppendAcceptanceLabels is not used by the label source.
func (repository *labelSourceFakeRepository) AppendAcceptanceLabels(labels []verifymodels.AcceptanceLabel) error {
	return nil
}

// labelSourceLabel builds one stored label.
func labelSourceLabel(runID string, session int, outputID string, accepted bool) verifymodels.AcceptanceLabel {
	return verifymodels.AcceptanceLabel{SchemaVersion: 1, SimulationRunID: runID, Session: session, OutputID: outputID, Accepted: accepted}
}

// S53 T01 (R02, E01, E04, E05): only the newest session of the run is kept, in file order; no label gives an empty, non-nil slice.
func TestFindHumanLabelsReturnsOnlyTheNewestSessionOfTheRun(t *testing.T) {
	testCases := []struct {
		name   string
		labels []verifymodels.AcceptanceLabel
		runID  string
		want   []types.HumanLabel
	}{
		{
			name: "spec example: sessions 1, 1, 2 of run-A and run-B session 1",
			labels: []verifymodels.AcceptanceLabel{
				labelSourceLabel("run-A", 1, "ledger:1", true), labelSourceLabel("run-A", 1, "ledger:2", false),
				labelSourceLabel("run-A", 2, "ledger:1", false), labelSourceLabel("run-B", 1, "ledger:1", true),
			},
			runID: "run-A",
			want:  []types.HumanLabel{{OutputID: "ledger:1", Accepted: false}},
		},
		{
			name:   "no labels at all gives an empty, non-nil slice",
			labels: []verifymodels.AcceptanceLabel{},
			runID:  "run-A",
			want:   []types.HumanLabel{},
		},
		{
			name:   "labels of another run only give an empty, non-nil slice",
			labels: []verifymodels.AcceptanceLabel{labelSourceLabel("run-B", 1, "ledger:1", true)},
			runID:  "run-A",
			want:   []types.HumanLabel{},
		},
		{
			name: "file order is kept inside the newest session",
			labels: []verifymodels.AcceptanceLabel{
				labelSourceLabel("run-A", 1, "ledger:9", true),
				labelSourceLabel("run-A", 2, "ledger:3", true), labelSourceLabel("run-A", 2, "failure:f1", false),
				labelSourceLabel("run-A", 2, "ledger:1", true),
			},
			runID: "run-A",
			want:  []types.HumanLabel{{OutputID: "ledger:3", Accepted: true}, {OutputID: "failure:f1", Accepted: false}, {OutputID: "ledger:1", Accepted: true}},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			source := verify.NewAcceptanceHumanLabelSource(&labelSourceFakeRepository{labels: testCase.labels})

			got, err := source.FindHumanLabels(testCase.runID)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if got == nil {
				t.Fatal("expected a non-nil slice")
			}
			if !reflect.DeepEqual(got, testCase.want) {
				t.Errorf("expected %+v, got %+v", testCase.want, got)
			}
		})
	}
}

// S53 T02 (R03): a repository error comes back unchanged and without labels.
func TestFindHumanLabelsReturnsRepositoryErrorUnchanged(t *testing.T) {
	repositoryError := errors.New("labels are unreadable")
	source := verify.NewAcceptanceHumanLabelSource(&labelSourceFakeRepository{err: repositoryError})

	got, err := source.FindHumanLabels("run-A")

	if !errors.Is(err, repositoryError) || err != repositoryError { //nolint:errorlint // the test checks the error is returned unwrapped
		t.Errorf("expected the same error, got %v", err)
	}
	if got != nil {
		t.Errorf("expected nil labels, got %+v", got)
	}
}

// S53 T18 (E03, E02): a corrupt labels file gives *AcceptanceDecodeError unchanged; a missing file gives an empty list.
func TestFindHumanLabelsWithACorruptOrMissingLabelsFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	source := verify.NewAcceptanceHumanLabelSource(verifyrepositories.NewAcceptanceRepository(fileStore))

	missing, missingError := source.FindHumanLabels("run-A")
	if missingError != nil || missing == nil || len(missing) != 0 {
		t.Errorf("a missing file must give an empty, non-nil list and no error, got %+v, %v", missing, missingError)
	}

	if err := fileStore.AppendFile(verifymodels.AcceptanceLabelsFile, []byte("not json\n")); err != nil {
		t.Fatalf("could not prepare the file: %v", err)
	}
	got, err := source.FindHumanLabels("run-A")

	var decodeError *verifyrepositories.AcceptanceDecodeError
	if !errors.As(err, &decodeError) {
		t.Fatalf("expected an *AcceptanceDecodeError, got %v", err)
	}
	if err != error(decodeError) { //nolint:errorlint // the test checks the error is returned unwrapped
		t.Errorf("the decode error must not be wrapped, got %v", err)
	}
	if got != nil {
		t.Errorf("expected nil labels, got %+v", got)
	}
}

// S53 T19 (E06, E07, E08, E09): the newest session is chosen per run, zero and empty values count, ids pass through, duplicates stay.
func TestFindHumanLabelsChoosesTheNewestSessionPerRunAndKeepsIds(t *testing.T) {
	longOutputID := "ledger:" + strings.Repeat("9", 500)
	labels := []verifymodels.AcceptanceLabel{
		labelSourceLabel("run-A", 3, "ledger:1", true),
		labelSourceLabel("run-B", 1, "ledger:2", false),
		labelSourceLabel("run-A", 1, "ledger:7", false), // an older session after the newest one in the file
		labelSourceLabel("run-A", 3, "ledger:1", false), // duplicate output id, kept
		labelSourceLabel("run-A", 3, "failure:é-日本", true),
		labelSourceLabel("run-A", 3, longOutputID, true),
		labelSourceLabel("", 0, "ledger:4", true), // empty run id and session 0 are real values
		labelSourceLabel("run-Z", -2, "ledger:5", false),
		labelSourceLabel("run-Z", -1, "ledger:6", true),
	}
	source := verify.NewAcceptanceHumanLabelSource(&labelSourceFakeRepository{labels: labels})

	runA, _ := source.FindHumanLabels("run-A")
	runB, _ := source.FindHumanLabels("run-B")
	emptyRun, _ := source.FindHumanLabels("")
	runZ, _ := source.FindHumanLabels("run-Z")

	wantRunA := []types.HumanLabel{{OutputID: "ledger:1", Accepted: true}, {OutputID: "ledger:1", Accepted: false}, {OutputID: "failure:é-日本", Accepted: true}, {OutputID: longOutputID, Accepted: true}}
	if !reflect.DeepEqual(runA, wantRunA) {
		t.Errorf("run-A: expected %+v, got %+v", wantRunA, runA)
	}
	if !reflect.DeepEqual(runB, []types.HumanLabel{{OutputID: "ledger:2", Accepted: false}}) {
		t.Errorf("run-B: expected its own newest session, got %+v", runB)
	}
	if !reflect.DeepEqual(emptyRun, []types.HumanLabel{{OutputID: "ledger:4", Accepted: true}}) {
		t.Errorf("empty run id with session 0: got %+v", emptyRun)
	}
	if !reflect.DeepEqual(runZ, []types.HumanLabel{{OutputID: "ledger:6", Accepted: true}}) {
		t.Errorf("negative sessions: expected the highest (-1), got %+v", runZ)
	}
}
