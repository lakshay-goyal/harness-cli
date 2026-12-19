package designrepositories_test

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	designrepositories "harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
)

// dataHandlingRepositoryTestHash is a 64-hex spec hash used by these tests.
const dataHandlingRepositoryTestHash = "3f1c0d4e9a1b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9012a3b4c5d6"

// dataHandlingRepositoryTestRecord returns a full record like the example in spec S80 §4.1.
func dataHandlingRepositoryTestRecord() *designmodels.DataHandlingRecord {
	return &designmodels.DataHandlingRecord{
		SchemaVersion: designmodels.CurrentDataHandlingSchemaVersion,
		Variant:       "b",
		Style:         "cheapest",
		SpecHash:      dataHandlingRepositoryTestHash,
		RecordedAt:    time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC),
		Summary: designmodels.DataHandlingSummary{
			StaysLocal: false,
			Flows: []designmodels.DataFlow{{
				NodeID: "draft", NodeKind: "llm", Category: designmodels.DataDestinationModelProvider, Reason: "it is an llm node",
				Model: "claude-sonnet-4-5", Fields: []string{"research.out.claims"}, Hosts: []string{"api.anthropic.com"}, Declared: true,
			}},
			UndeclaredNodeIDs: []string{},
			Hosts:             []string{"api.anthropic.com"},
		},
	}
}

// dataHandlingWriteFailingStore is a memory store whose WriteFile always fails and counts its attempts.
type dataHandlingWriteFailingStore struct {
	types.FileStore
	writeAttempts int
}

// WriteFile fails without changing anything.
func (store *dataHandlingWriteFailingStore) WriteFile(string, []byte) error {
	store.writeAttempts++
	return errors.New("disk full")
}

// dataHandlingReadFailingStore is a memory store whose ReadFile always fails with a plain I/O error.
type dataHandlingReadFailingStore struct {
	types.FileStore
}

// ReadFile fails with an error that is not fs.ErrNotExist.
func (store dataHandlingReadFailingStore) ReadFile(string) ([]byte, error) {
	return nil, errors.New("input/output error")
}

// T01 (R18): a saved record is found equal, as two-space-indented JSON.
func TestDataHandlingRepositorySaveThenFindReturnsEqualRecord(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := designrepositories.NewDataHandlingRepository(fileStore)
	record := dataHandlingRepositoryTestRecord()

	if err := repository.SaveDataHandling(record); err != nil {
		t.Fatalf("SaveDataHandling failed: %v", err)
	}
	found, err := repository.FindDataHandling()

	if err != nil {
		t.Fatalf("FindDataHandling failed: %v", err)
	}
	if found.Variant != "b" || found.SpecHash != record.SpecHash || !found.RecordedAt.Equal(record.RecordedAt) ||
		len(found.Summary.Flows) != 1 || found.Summary.Flows[0].NodeID != "draft" || found.Summary.Hosts[0] != "api.anthropic.com" {
		t.Errorf("expected an equal record, got %+v", found)
	}
	data, readError := fileStore.ReadFile("runs/current/work/data_handling.json")
	if readError != nil {
		t.Fatalf("expected data_handling.json to exist: %v", readError)
	}
	if !strings.HasPrefix(string(data), "{\n  \"schema_version\": 1,\n  \"variant\": \"b\"") {
		t.Errorf("expected two-space-indented JSON, got %q", string(data))
	}
}

// T02 (R18, E13, E33): unknown fields, trailing data, other versions, empty and null files are corrupt (exit 2).
func TestDataHandlingRepositoryRejectsUnknownFieldsTrailingDataAndOtherVersions(t *testing.T) {
	validJSON := `{"schema_version": 1, "variant": "b", "style": "cheapest", "spec_hash": "x", "recorded_at": "2026-12-09T09:00:00Z", ` +
		`"summary": {"stays_local": true, "flows": [], "undeclared_node_ids": [], "hosts": []}}`
	testCases := []struct {
		name    string
		content string
	}{
		{"schema version 2", strings.Replace(validJSON, `"schema_version": 1`, `"schema_version": 2`, 1)},
		{"schema version 0", strings.Replace(validJSON, `"schema_version": 1`, `"schema_version": 0`, 1)},
		{"unknown field", strings.Replace(validJSON, `"variant": "b"`, `"variant": "b", "extra": 1`, 1)},
		{"trailing object", validJSON + "\n{}"},
		{"not json", "this is not json"},
		{"empty file", ""},
		{"null", "null"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile("data_handling.json", []byte(testCase.content)); err != nil {
				t.Fatalf("could not write the file: %v", err)
			}

			_, err := designrepositories.NewDataHandlingRepository(fileStore).FindDataHandling()

			var corruptError *designerrors.ErrDataHandlingFileCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrDataHandlingFileCorrupt, got %v", err)
			}
			if corruptError.ExitCode() != sharederrors.ExitCodeInvalidInput || !strings.Contains(corruptError.Path, "data_handling.json") {
				t.Errorf("expected exit 2 and the path, got %d %q", corruptError.ExitCode(), corruptError.Path)
			}
		})
	}
}

// T03 (R18, R15): a missing file is fs.ErrNotExist; delete removes the file and is a no-op when it is missing.
func TestDataHandlingRepositoryMissingFileIsNotExistAndDeleteRemovesIt(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := designrepositories.NewDataHandlingRepository(fileStore)

	_, findError := repository.FindDataHandling()
	if !errors.Is(findError, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist for a missing file, got %v", findError)
	}
	if err := repository.DeleteDataHandling(); err != nil {
		t.Errorf("expected deleting a missing file to be fine, got %v", err)
	}
	if err := repository.SaveDataHandling(dataHandlingRepositoryTestRecord()); err != nil {
		t.Fatalf("SaveDataHandling failed: %v", err)
	}
	if err := repository.DeleteDataHandling(); err != nil {
		t.Fatalf("DeleteDataHandling failed: %v", err)
	}
	exists, err := fileStore.FileExists("runs/current/work/data_handling.json")
	if err != nil || exists {
		t.Errorf("expected the file to be gone, got exists=%v err=%v", exists, err)
	}
}

// T51 (E25): a failed save uses exactly one write and leaves the old content in place.
func TestDataHandlingRepositoryFailedSaveWritesOnceAndKeepsTheOldFile(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	if err := designrepositories.NewDataHandlingRepository(memoryStore).SaveDataHandling(dataHandlingRepositoryTestRecord()); err != nil {
		t.Fatalf("first save failed: %v", err)
	}
	oldBytes, _ := memoryStore.ReadFile("runs/current/work/data_handling.json")
	failingStore := &dataHandlingWriteFailingStore{FileStore: memoryStore}
	newRecord := dataHandlingRepositoryTestRecord()
	newRecord.Variant = "c"

	err := designrepositories.NewDataHandlingRepository(failingStore).SaveDataHandling(newRecord)

	if err == nil {
		t.Fatalf("expected the save to fail")
	}
	if failingStore.writeAttempts != 1 {
		t.Errorf("expected exactly one write attempt, got %d", failingStore.writeAttempts)
	}
	currentBytes, _ := memoryStore.ReadFile("runs/current/work/data_handling.json")
	if !bytes.Equal(currentBytes, oldBytes) {
		t.Errorf("expected the old content to stay, got %q", string(currentBytes))
	}
}

// T55 (E34): a read failure that is not "missing" comes back as is, not as a corrupt-file error.
func TestDataHandlingRepositoryReadFailureIsNotReportedAsCorrupt(t *testing.T) {
	repository := designrepositories.NewDataHandlingRepository(dataHandlingReadFailingStore{FileStore: storage.NewMemoryFileStore()})

	_, err := repository.FindDataHandling()

	var corruptError *designerrors.ErrDataHandlingFileCorrupt
	if err == nil || errors.As(err, &corruptError) || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("expected a plain read error, got %v", err)
	}
}
