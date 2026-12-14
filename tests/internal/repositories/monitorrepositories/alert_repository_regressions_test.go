package monitorrepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"

	monitorrepositories "harness_cli/internal/repositories/monitorrepositories"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// monitorFixtureExampleRunID is the run id of the §4.1 example fixture.
const monitorFixtureExampleRunID = "run-20261128T130000-a1b2c3"

// monitorFixtureExampleFile is the §4.1 example regressions/<run-id>.json.
const monitorFixtureExampleFile = `{
  "schema_version": 1,
  "run_id": "run-20261128T130000-a1b2c3",
  "spec_hash": "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
  "version": "spec-9f2c41aa07be",
  "failed_node": "publish",
  "error_code": "unauthorized",
  "reason": "x/create_post answered 401",
  "started_at": "2026-11-28T13:00:00Z",
  "finished_at": "2026-11-28T13:00:04Z",
  "captured_at": "2026-11-28T13:05:00Z",
  "spans": [
    {"node_id": "draft", "status": "ok", "latency_ms": 2100, "output_text": "{\"text\":\"New post\",\"link\":\"https://example.com/a\"}"},
    {"node_id": "publish", "status": "error", "error_code": "unauthorized", "latency_ms": 310, "output_text": "null"}
  ]
}`

// monitorFixtureExample is the §4.1 example fixture as a model.
func monitorFixtureExample() *monitormodels.RegressionFixture {
	finishedAt := time.Date(2026, 11, 28, 13, 0, 4, 0, time.UTC)
	return &monitormodels.RegressionFixture{
		SchemaVersion: monitormodels.CurrentRegressionFixtureSchemaVersion,
		RunID:         monitorFixtureExampleRunID,
		SpecHash:      monitorAlertSpecHash,
		Version:       "spec-9f2c41aa07be",
		FailedNode:    "publish",
		ErrorCode:     "unauthorized",
		Reason:        "x/create_post answered 401",
		StartedAt:     time.Date(2026, 11, 28, 13, 0, 0, 0, time.UTC),
		FinishedAt:    &finishedAt,
		CapturedAt:    time.Date(2026, 11, 28, 13, 5, 0, 0, time.UTC),
		Spans: []monitormodels.RegressionSpan{
			{NodeID: "draft", Status: "ok", LatencyMS: 2100, OutputText: `{"text":"New post","link":"https://example.com/a"}`},
			{NodeID: "publish", Status: "error", ErrorCode: "unauthorized", LatencyMS: 310, OutputText: "null"},
		},
	}
}

// monitorFixtureDecodeAny decodes JSON into plain Go values so two documents can be compared by meaning.
func monitorFixtureDecodeAny(t *testing.T, data []byte) any {
	t.Helper()
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("expected valid JSON, got %v in %s", err, data)
	}
	return value
}

// T03 (R20): the §4.1 example saves to regressions/<id>.json as indented JSON with one atomic WriteFile, reads
// back equal, a missing fixture is fs.ErrNotExist, and the run-id list is sorted and ignores *.tmp and non-JSON files.
func TestRegressionFixtureRepositoryRoundTripsAndLists(t *testing.T) {
	t.Run("example round trip", func(t *testing.T) {
		countingStore := &monitorCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		fixtureRepository := monitorrepositories.NewRegressionFixtureRepository(countingStore)

		savedPath, saveError := fixtureRepository.SaveRegressionFixture(monitorFixtureExample())
		foundFixture, findError := fixtureRepository.FindRegressionFixture(monitorFixtureExampleRunID)

		if saveError != nil || findError != nil {
			t.Fatalf("expected save and find to work, got %v and %v", saveError, findError)
		}
		if savedPath != "regressions/"+monitorFixtureExampleRunID+".json" {
			t.Errorf("expected path regressions/<run-id>.json, got %q", savedPath)
		}
		data, readError := countingStore.ReadFile(savedPath)
		if readError != nil {
			t.Fatalf("expected the file at %q, got %v", savedPath, readError)
		}
		if !reflect.DeepEqual(monitorFixtureDecodeAny(t, data), monitorFixtureDecodeAny(t, []byte(monitorFixtureExampleFile))) {
			t.Errorf("expected the §4.1 example document, got:\n%s", data)
		}
		if !strings.HasPrefix(string(data), "{\n  \"schema_version\": 1,") {
			t.Errorf("expected indented JSON starting with schema_version 1, got:\n%s", data)
		}
		if countingStore.writeCalls != 1 || countingStore.appendCalls != 0 {
			t.Errorf("expected one atomic WriteFile and no append, got %d and %d", countingStore.writeCalls, countingStore.appendCalls)
		}
		if !reflect.DeepEqual(foundFixture, monitorFixtureExample()) {
			t.Errorf("expected the fixture back unchanged, got %+v", foundFixture)
		}
	})

	t.Run("missing fixture", func(t *testing.T) {
		fixtureRepository := monitorrepositories.NewRegressionFixtureRepository(storage.NewMemoryFileStore())

		_, err := fixtureRepository.FindRegressionFixture("run-missing")

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("list is sorted and only names json fixtures", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		fixtureRepository := monitorrepositories.NewRegressionFixtureRepository(memoryStore)
		for _, runID := range []string{"run-c", "run-a", "run-b"} {
			fixture := monitorFixtureExample()
			fixture.RunID = runID
			if _, err := fixtureRepository.SaveRegressionFixture(fixture); err != nil {
				t.Fatalf("arrange: %v", err)
			}
		}
		if err := memoryStore.WriteFile("regressions/run-d.json.tmp", []byte("{}")); err != nil {
			t.Fatalf("arrange: %v", err)
		}
		if err := memoryStore.WriteFile("regressions/notes.txt", []byte("not a fixture")); err != nil {
			t.Fatalf("arrange: %v", err)
		}

		runIDs, err := fixtureRepository.ListRegressionFixtureRunIDs()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !reflect.DeepEqual(runIDs, []string{"run-a", "run-b", "run-c"}) {
			t.Errorf("expected [run-a run-b run-c], got %v", runIDs)
		}
	})

	t.Run("missing folder lists nothing", func(t *testing.T) {
		fixtureRepository := monitorrepositories.NewRegressionFixtureRepository(storage.NewMemoryFileStore())

		runIDs, err := fixtureRepository.ListRegressionFixtureRunIDs()

		if err != nil || len(runIDs) != 0 {
			t.Errorf("expected an empty list and no error, got %v and %v", runIDs, err)
		}
	})
}

// T04 (R20, E33): bad JSON and a schema_version other than 1 are ErrRegressionFixtureCorrupt (exit 1) naming the
// run; store errors on save, find and list come back raw.
func TestRegressionFixtureRepositoryRejectsCorruptFiles(t *testing.T) {
	testCases := []struct {
		name        string
		fileContent string
	}{
		{name: "not JSON", fileContent: "{not json"},
		{name: "schema version 2", fileContent: strings.Replace(monitorFixtureExampleFile, `"schema_version": 1`, `"schema_version": 2`, 1)},
		{name: "schema version missing", fileContent: `{"run_id": "x", "spans": []}`},
		{name: "array", fileContent: "[]"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			if err := memoryStore.WriteFile("regressions/x.json", []byte(testCase.fileContent)); err != nil {
				t.Fatalf("arrange: %v", err)
			}

			_, err := monitorrepositories.NewRegressionFixtureRepository(memoryStore).FindRegressionFixture("x")

			var corruptError *monitorerrors.ErrRegressionFixtureCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrRegressionFixtureCorrupt, got %v", err)
			}
			if corruptError.RunID != "x" || corruptError.Reason == "" {
				t.Errorf("expected run id x and a reason, got %+v", corruptError)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || corruptError.ErrorCode() != "regression_fixture_corrupt" {
				t.Errorf("expected exit 1 and code regression_fixture_corrupt, got %d and %q", sharederrors.ExitCodeFor(err), corruptError.ErrorCode())
			}
			if !strings.HasPrefix(err.Error(), "regressions/x.json is corrupt: ") {
				t.Errorf("expected the §4.5 message, got %q", err.Error())
			}
		})
	}

	t.Run("store errors are returned raw", func(t *testing.T) {
		fixtureRepository := monitorrepositories.NewRegressionFixtureRepository(testutil.FailingFileStore{})

		_, saveError := fixtureRepository.SaveRegressionFixture(monitorFixtureExample())
		_, findError := fixtureRepository.FindRegressionFixture(monitorFixtureExampleRunID)
		_, listError := fixtureRepository.ListRegressionFixtureRunIDs()

		if !errors.Is(saveError, testutil.ErrDiskFull) || !errors.Is(findError, testutil.ErrDiskFull) || !errors.Is(listError, testutil.ErrDiskFull) {
			t.Errorf("expected the raw disk-full error from every call, got %v, %v and %v", saveError, findError, listError)
		}
		var corruptError *monitorerrors.ErrRegressionFixtureCorrupt
		if errors.As(findError, &corruptError) {
			t.Error("expected a read failure not to be reported as a corrupt fixture")
		}
	})
}

// T24 (R20; finder EC13): a run id that is empty, ".", "..", or holds a "/" or "\" is refused before any write,
// so a fixture can never land outside regressions/ or overwrite another Forge file.
func TestRegressionFixtureRepositoryRefusesUnsafeRunIDs(t *testing.T) {
	unsafeRunIDs := []string{"", ".", "..", "../intent", "a/b", `a\b`, "regressions/../../x"}

	for _, unsafeRunID := range unsafeRunIDs {
		t.Run("run id "+unsafeRunID, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			fixture := monitorFixtureExample()
			fixture.RunID = unsafeRunID

			_, err := monitorrepositories.NewRegressionFixtureRepository(memoryStore).SaveRegressionFixture(fixture)

			if err == nil {
				t.Fatalf("expected run id %q to be refused", unsafeRunID)
			}
			rootFiles, _ := memoryStore.ListFiles("")
			fixtureFiles, _ := memoryStore.ListFiles("regressions")
			if len(rootFiles) != 0 || len(fixtureFiles) != 0 {
				t.Errorf("expected nothing written, got %v and %v", rootFiles, fixtureFiles)
			}
		})
	}
}
