package verifyrepositories_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	verifyrepositories "harness_cli/internal/repositories/verifyrepositories"

	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// holisticJudgeTestRunID is the simulation run id the repository tests save a record for.
const holisticJudgeTestRunID = "run-20261130T000000-a1b2c3"

// holisticJudgeTestRecord is a judge record as the service would encode it.
var holisticJudgeTestRecord = []byte("{\n  \"schema_version\": 1\n}\n")

// T02 (R22; finder E34): the record bytes go to judge/holistic/<id>.json unchanged, a raw store error comes back
// unchanged, and the local store creates the folder.
func TestSaveVerdictRecordWritesTheGivenBytes(t *testing.T) {
	t.Run("memory store", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		repository := verifyrepositories.NewHolisticJudgeRepository(memoryStore)

		err := repository.SaveVerdictRecord(holisticJudgeTestRunID, holisticJudgeTestRecord)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if verifyrepositories.HolisticJudgeRecordDirectory != "judge/holistic" {
			t.Errorf("expected the record folder judge/holistic, got %q", verifyrepositories.HolisticJudgeRecordDirectory)
		}
		saved, readError := memoryStore.ReadFile("judge/holistic/" + holisticJudgeTestRunID + ".json")
		if readError != nil {
			t.Fatalf("expected the record file, got %v", readError)
		}
		if !bytes.Equal(saved, holisticJudgeTestRecord) {
			t.Errorf("expected the bytes unchanged, got %q", saved)
		}
	})

	t.Run("a raw write error is returned unchanged", func(t *testing.T) {
		repository := verifyrepositories.NewHolisticJudgeRepository(testutil.FailingFileStore{})

		err := repository.SaveVerdictRecord(holisticJudgeTestRunID, holisticJudgeTestRecord)

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected testutil.ErrDiskFull unchanged, got %v", err)
		}
	})

	t.Run("local store creates judge/holistic", func(t *testing.T) {
		forgeDirectory := t.TempDir()
		repository := verifyrepositories.NewHolisticJudgeRepository(storage.NewLocalFileStore(forgeDirectory))

		err := repository.SaveVerdictRecord(holisticJudgeTestRunID, holisticJudgeTestRecord)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		saved, readError := os.ReadFile(filepath.Join(forgeDirectory, "judge", "holistic", holisticJudgeTestRunID+".json"))
		if readError != nil {
			t.Fatalf("expected the record file on disk, got %v", readError)
		}
		if !bytes.Equal(saved, holisticJudgeTestRecord) {
			t.Errorf("expected the bytes unchanged, got %q", saved)
		}
	})
}
