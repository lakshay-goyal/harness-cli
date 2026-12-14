package deployrepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	deployrepositories "harness_cli/internal/repositories/deployrepositories"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// liveProbeRepositoryRunID is the run id of the spec §4.4 example.
const liveProbeRepositoryRunID = "run-20261209T100000-0a1b2c"

// liveProbeRepositoryFile is where the §4.4 example record lives.
const liveProbeRepositoryFile = "probes/" + liveProbeRepositoryRunID + ".json"

// liveProbeRepositoryExampleRecord is the spec §4.4 probes/<run-id>.json example as a model.
func liveProbeRepositoryExampleRecord() *deploymodels.LiveProbeRecord {
	return &deploymodels.LiveProbeRecord{
		SchemaVersion:    deploymodels.CurrentLiveProbeSchemaVersion,
		RunID:            liveProbeRepositoryRunID,
		Trigger:          deploymodels.LiveProbeTriggerDeploy,
		ProjectDirectory: ".",
		SpecHash:         "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
		Version:          "spec-9f2c41aa07be",
		Status:           deploymodels.LiveProbeStatusFailed,
		Nodes: []deploymodels.LiveProbeNodeResult{
			{NodeID: "next_post", Connector: "sheets", Operation: "read_rows", Status: deploymodels.LiveProbeNodeOK, LatencyMilliseconds: 412},
			{NodeID: "fetch_mentions", Connector: "x", Operation: "list_mentions", Status: deploymodels.LiveProbeNodeScopeMissing, ErrorCode: "unauthorized", HTTPStatus: 403, LatencyMilliseconds: 98},
		},
		StartedAt:  time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC),
		FinishedAt: time.Date(2026, 12, 9, 10, 0, 2, 0, time.UTC),
	}
}

// T11 (R22; finder E39 same id twice, E49 first save creates probes/, E50 empty or wrong-type files): save then find
// round-trips the §4.4 example as 2-space JSON with a final newline; missing is fs.ErrNotExist; bad JSON or no
// schema_version is ErrLiveProbeRecordCorrupt; version 2 is ErrUnsupportedLiveProbeVersion; a failing store comes back raw.
func TestLiveProbeRepositorySavesAndFindsRecords(t *testing.T) {
	t.Run("round trip, path, indent and newline", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := deployrepositories.NewLiveProbeRepository(fileStore)

		saveError := repository.SaveLiveProbe(liveProbeRepositoryExampleRecord())
		foundRecord, findError := repository.FindLiveProbe(liveProbeRepositoryRunID)

		if saveError != nil || findError != nil {
			t.Fatalf("expected no errors, got %v and %v", saveError, findError)
		}
		if !reflect.DeepEqual(foundRecord, liveProbeRepositoryExampleRecord()) {
			t.Errorf("expected the saved record back, got %+v", foundRecord)
		}
		if repository.LiveProbePath(liveProbeRepositoryRunID) != liveProbeRepositoryFile {
			t.Errorf("expected path %s, got %s", liveProbeRepositoryFile, repository.LiveProbePath(liveProbeRepositoryRunID))
		}
		data, err := fileStore.ReadFile(liveProbeRepositoryFile)
		if err != nil {
			t.Fatalf("expected %s written, got %v", liveProbeRepositoryFile, err)
		}
		expectedJSON, err := json.MarshalIndent(liveProbeRepositoryExampleRecord(), "", "  ")
		if err != nil {
			t.Fatalf("could not marshal the example: %v", err)
		}
		if string(data) != string(expectedJSON)+"\n" {
			t.Errorf("expected 2-space JSON with a final newline, got\n%s", data)
		}
		text := string(data)
		for _, wanted := range []string{"\n  \"schema_version\": 1,", `"latency_ms": 412`, `"http_status": 403`, `"started_at": "2026-12-09T10:00:00Z"`} {
			if !strings.Contains(text, wanted) {
				t.Errorf("expected %q in the file, got\n%s", wanted, text)
			}
		}
		if strings.Count(text, `"error_code"`) != 1 || strings.Contains(text, `"trigger_detail"`) {
			t.Errorf("expected empty error_code and trigger_detail omitted, got\n%s", text)
		}
	})

	t.Run("finder E39 the same run id saved twice keeps the newer record", func(t *testing.T) {
		repository := deployrepositories.NewLiveProbeRepository(storage.NewMemoryFileStore())
		newerRecord := liveProbeRepositoryExampleRecord()
		newerRecord.Status = deploymodels.LiveProbeStatusPassed
		newerRecord.Nodes = newerRecord.Nodes[:1]

		firstError := repository.SaveLiveProbe(liveProbeRepositoryExampleRecord())
		secondError := repository.SaveLiveProbe(newerRecord)
		foundRecord, findError := repository.FindLiveProbe(liveProbeRepositoryRunID)

		if firstError != nil || secondError != nil || findError != nil {
			t.Fatalf("expected no errors, got %v, %v and %v", firstError, secondError, findError)
		}
		if !reflect.DeepEqual(foundRecord, newerRecord) {
			t.Errorf("expected the newer record, got %+v", foundRecord)
		}
	})

	t.Run("finder E49 the first save on disk creates probes/", func(t *testing.T) {
		folder := t.TempDir()
		repository := deployrepositories.NewLiveProbeRepository(storage.NewLocalFileStore(folder))

		err := repository.SaveLiveProbe(liveProbeRepositoryExampleRecord())

		if err != nil {
			t.Fatalf("expected the save to create probes/, got %v", err)
		}
		if _, statError := os.Stat(filepath.Join(folder, "probes", liveProbeRepositoryRunID+".json")); statError != nil {
			t.Errorf("expected the record on disk, got %v", statError)
		}
	})

	t.Run("missing", func(t *testing.T) {
		repository := deployrepositories.NewLiveProbeRepository(storage.NewMemoryFileStore())

		_, err := repository.FindLiveProbe(liveProbeRepositoryRunID)

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	corruptCases := []struct {
		name    string
		content string
	}{
		{name: "not JSON", content: "{"},
		{name: "finder E50 empty file", content: ""},
		{name: "no schema_version", content: `{"run_id":"` + liveProbeRepositoryRunID + `","status":"passed"}`},
		{name: "schema_version 0", content: `{"schema_version":0,"status":"passed"}`},
		{name: "finder E50 a JSON list", content: `[]`},
		{name: "finder E50 a JSON string", content: `"probe"`},
		{name: "finder E50 a wrong field type", content: `{"schema_version":1,"nodes":"none"}`},
	}
	for _, corruptCase := range corruptCases {
		t.Run(corruptCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(liveProbeRepositoryFile, []byte(corruptCase.content)); err != nil {
				t.Fatalf("could not write the file: %v", err)
			}

			_, err := deployrepositories.NewLiveProbeRepository(fileStore).FindLiveProbe(liveProbeRepositoryRunID)

			var corruptError *deployerrors.ErrLiveProbeRecordCorrupt
			if !errors.As(err, &corruptError) || corruptError.Path != liveProbeRepositoryFile {
				t.Fatalf("expected ErrLiveProbeRecordCorrupt naming %s, got %v", liveProbeRepositoryFile, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || corruptError.ErrorCode() != "live_probe_record_corrupt" {
				t.Errorf("expected exit 1 and live_probe_record_corrupt, got %d and %s", sharederrors.ExitCodeFor(err), corruptError.ErrorCode())
			}
		})
	}

	t.Run("newer version", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile(liveProbeRepositoryFile, []byte(`{"schema_version":2,"status":"passed"}`)); err != nil {
			t.Fatalf("could not write the file: %v", err)
		}

		_, err := deployrepositories.NewLiveProbeRepository(fileStore).FindLiveProbe(liveProbeRepositoryRunID)

		var versionError *deployerrors.ErrUnsupportedLiveProbeVersion
		if !errors.As(err, &versionError) || versionError.Found != 2 || versionError.Supported != 1 {
			t.Fatalf("expected ErrUnsupportedLiveProbeVersion 2 > 1, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || versionError.ErrorCode() != "live_probe_version_unsupported" {
			t.Errorf("expected exit 1 and live_probe_version_unsupported, got %d and %s", sharederrors.ExitCodeFor(err), versionError.ErrorCode())
		}
	})

	t.Run("failing store", func(t *testing.T) {
		repository := deployrepositories.NewLiveProbeRepository(testutil.FailingFileStore{})

		saveError := repository.SaveLiveProbe(liveProbeRepositoryExampleRecord())
		_, findError := repository.FindLiveProbe(liveProbeRepositoryRunID)

		if !errors.Is(saveError, testutil.ErrDiskFull) || !errors.Is(findError, testutil.ErrDiskFull) {
			t.Errorf("expected the raw store error from save and find, got %v and %v", saveError, findError)
		}
	})
}
