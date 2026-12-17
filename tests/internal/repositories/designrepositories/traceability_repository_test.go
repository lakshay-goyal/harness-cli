package designrepositories_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	designrepositories "harness_cli/internal/repositories/designrepositories"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// traceabilityRepositoryUnicodeText is the E26 criterion text: curly quotes, an em dash and a check mark.
const traceabilityRepositoryUnicodeText = "drafts keep a “professional” tone — ✓"

// traceabilityRepositoryTestMatrix returns the §4.2 matrix, with unicode text on SC2 (E26), a very long text on
// SC3 (E24) and a fourth criterion whose Covers is nil.
func traceabilityRepositoryTestMatrix() *designmodels.TraceabilityMatrix {
	return &designmodels.TraceabilityMatrix{
		SchemaVersion: designmodels.CurrentTraceabilitySchemaVersion,
		Criteria: []designmodels.TracedCriterion{
			{
				ID:   "SC1",
				Text: "no post is published twice",
				Covers: []designmodels.CoverRef{
					{Kind: designmodels.CoverKindNode, ID: "publish", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindTest, ID: "L1:publish", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindTest, ID: "L3:simulation", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusPass},
				},
				Status: sharedmodels.CheckStatusPass,
			},
			{
				ID:   "SC2",
				Text: traceabilityRepositoryUnicodeText,
				Covers: []designmodels.CoverRef{
					{Kind: designmodels.CoverKindNode, ID: "draft", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindTest, ID: "L1:draft", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusWarn},
				},
				Status: sharedmodels.CheckStatusWarn,
			},
			{
				ID:   "SC3",
				Text: "posts go out by 09:05 local time " + strings.Repeat("and stay on time ", 600),
				Covers: []designmodels.CoverRef{
					{Kind: designmodels.CoverKindTest, ID: "L3:simulation", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusPass},
				},
				Status: sharedmodels.CheckStatusUnknown,
			},
			{
				ID:     "SC4",
				Text:   "a criterion nobody covers yet",
				Covers: nil,
				Status: sharedmodels.CheckStatusUnknown,
			},
		},
	}
}

// T01 (R19, E24, E26): the §4.2 matrix round-trips; the bytes are two-space indented JSON ending in a newline,
// nil covers are written as [], and the caller's value is not changed.
func TestSaveMatrixThenFindMatrixReturnsTheSameMatrix(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	traceabilityRepository := designrepositories.NewTraceabilityRepository(fileStore)
	matrix := traceabilityRepositoryTestMatrix()
	untouchedMatrix := traceabilityRepositoryTestMatrix()

	saveError := traceabilityRepository.SaveMatrix(matrix)
	foundMatrix, findError := traceabilityRepository.FindMatrix()

	if saveError != nil || findError != nil {
		t.Fatalf("expected no errors, got save %v and find %v", saveError, findError)
	}
	if designrepositories.TraceabilityFile != "traceability.json" {
		t.Errorf("expected the file traceability.json, got %q", designrepositories.TraceabilityFile)
	}
	if !reflect.DeepEqual(matrix, untouchedMatrix) {
		t.Errorf("expected the caller's matrix unchanged, got %+v", matrix)
	}
	expectedMatrix := traceabilityRepositoryTestMatrix()
	expectedMatrix.Criteria[3].Covers = []designmodels.CoverRef{}
	if !reflect.DeepEqual(foundMatrix, expectedMatrix) {
		t.Errorf("expected the saved matrix back, got %+v", foundMatrix)
	}
	if foundMatrix.Criteria[1].Text != traceabilityRepositoryUnicodeText {
		t.Errorf("expected the unicode text byte for byte, got %q", foundMatrix.Criteria[1].Text)
	}
	storedData, err := fileStore.ReadFile("runs/current/work/traceability.json")
	if err != nil {
		t.Fatalf("expected traceability.json to be written, got %v", err)
	}
	if !bytes.HasSuffix(storedData, []byte("}\n")) {
		t.Errorf("expected the file to end with a newline, got %q", storedData[len(storedData)-10:])
	}
	if !bytes.HasPrefix(storedData, []byte("{\n  \"schema_version\": 1,\n  \"criteria\": [\n    {\n")) {
		t.Errorf("expected two-space indented JSON, got %q", storedData[:60])
	}
	if !bytes.Contains(storedData, []byte(`"covers": []`)) || bytes.Contains(storedData, []byte(`"covers": null`)) {
		t.Errorf("expected nil covers written as [], got %s", storedData)
	}
}

// T02 (R19, E29): a nil matrix is invalid input and writes nothing; a failing write returns the raw store error.
func TestSaveMatrixRejectsNilAndReturnsRawWriteErrors(t *testing.T) {
	t.Run("nil matrix", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		traceabilityRepository := designrepositories.NewTraceabilityRepository(fileStore)

		err := traceabilityRepository.SaveMatrix(nil)

		var invalidInputError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInputError) {
			t.Fatalf("expected ErrInvalidInput, got %v", err)
		}
		if invalidInputError.Field != "matrix" || invalidInputError.Reason != "is required" {
			t.Errorf("expected field matrix with reason \"is required\", got %+v", invalidInputError)
		}
		if exists, _ := fileStore.FileExists(designrepositories.TraceabilityFile); exists {
			t.Error("expected nothing to be written for a nil matrix")
		}
	})

	t.Run("write fails", func(t *testing.T) {
		traceabilityRepository := designrepositories.NewTraceabilityRepository(testutil.FailingFileStore{})

		err := traceabilityRepository.SaveMatrix(traceabilityRepositoryTestMatrix())

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected testutil.ErrDiskFull, got %v", err)
		}
		var savingError *designerrors.ErrSavingTraceability
		if errors.As(err, &savingError) {
			t.Error("expected the raw store error; wrapping belongs to the service")
		}
	})
}

// T03 (R20, E27): files that are not a JSON object or carry no usable schema_version are corrupt (exit 1);
// a missing file matches fs.ErrNotExist.
func TestFindMatrixRejectsCorruptFiles(t *testing.T) {
	testCases := []struct {
		name        string
		fileContent string
	}{
		{name: "array", fileContent: `[]`},
		{name: "null", fileContent: `null`},
		{name: "broken JSON", fileContent: `{bad`},
		{name: "empty file", fileContent: ``},
		{name: "missing version", fileContent: `{"criteria": []}`},
		{name: "zero version", fileContent: `{"schema_version": 0, "criteria": []}`},
		{name: "fractional version", fileContent: `{"schema_version": 1.5, "criteria": []}`},
		{name: "negative version", fileContent: `{"schema_version": -1, "criteria": []}`},
		{name: "version as text", fileContent: `{"schema_version": "1", "criteria": []}`},
		{name: "newer version as text", fileContent: `{"schema_version": "2", "criteria": []}`},
		{name: "version in exponent form", fileContent: `{"schema_version": 1e0, "criteria": []}`},
		{name: "version too large for an int", fileContent: `{"schema_version": 99999999999999999999, "criteria": []}`},
		{name: "criteria not a list", fileContent: `{"schema_version": 1, "criteria": "SC1"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(designrepositories.TraceabilityFile, []byte(testCase.fileContent)); err != nil {
				t.Fatalf("could not write the fixture: %v", err)
			}
			traceabilityRepository := designrepositories.NewTraceabilityRepository(fileStore)

			matrix, err := traceabilityRepository.FindMatrix()

			var corruptError *designerrors.ErrTraceabilityFileCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrTraceabilityFileCorrupt, got %v (matrix %+v)", err, matrix)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	t.Run("missing file", func(t *testing.T) {
		traceabilityRepository := designrepositories.NewTraceabilityRepository(storage.NewMemoryFileStore())

		_, err := traceabilityRepository.FindMatrix()

		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("expected an error matching fs.ErrNotExist, got %v", err)
		}
	})
}

// T04 (R20, E28): a file written by a newer forge is unsupported, with the found and supported versions, exit 1.
func TestFindMatrixRejectsNewerSchemaVersions(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	newerFile, marshalError := json.Marshal(map[string]any{"schema_version": 2, "criteria": []any{}})
	if marshalError != nil {
		t.Fatalf("could not encode the fixture: %v", marshalError)
	}
	if err := fileStore.WriteFile(designrepositories.TraceabilityFile, newerFile); err != nil {
		t.Fatalf("could not write the fixture: %v", err)
	}
	traceabilityRepository := designrepositories.NewTraceabilityRepository(fileStore)

	_, err := traceabilityRepository.FindMatrix()

	var unsupportedError *designerrors.ErrUnsupportedTraceabilityVersion
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrUnsupportedTraceabilityVersion, got %v", err)
	}
	if unsupportedError.Found != 2 || unsupportedError.Supported != 1 {
		t.Errorf("expected found 2 and supported 1, got %+v", unsupportedError)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
}
