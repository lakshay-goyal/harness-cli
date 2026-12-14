package monitorrepositories_test

import (
	"errors"
	"fmt"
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

// monitorAlertSpecHash is the 64-hex spec hash of the §4.1 example alert lines.
const monitorAlertSpecHash = "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3"

// monitorAlertExampleLines are the two §4.1 example lines of alerts.jsonl, byte for byte.
const monitorAlertExampleLines = `{"schema_version":1,"key":"run_failure:run-20261128T130000-a1b2c3","check":"run_failure","at":"2026-11-28T13:05:00Z","spec_hash":"9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3","run_id":"run-20261128T130000-a1b2c3","fixture_path":"regressions/run-20261128T130000-a1b2c3.json","message":"run run-20261128T130000-a1b2c3 failed at publish: unauthorized"}
{"schema_version":1,"key":"auth:2026-11-28","check":"auth","at":"2026-11-28T13:05:00Z","spec_hash":"9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3","value":"unauthorized at 2026-11-28T13:00:00Z","threshold":"a success after the last auth failure","message":"credentials stopped working; re-authenticate the connector"}
`

// monitorAlertExampleAlerts are the two §4.1 example alerts as models.
func monitorAlertExampleAlerts() []monitormodels.Alert {
	alertTime := time.Date(2026, 11, 28, 13, 5, 0, 0, time.UTC)
	return []monitormodels.Alert{
		{
			SchemaVersion: monitormodels.CurrentAlertSchemaVersion,
			Key:           "run_failure:run-20261128T130000-a1b2c3",
			Check:         monitormodels.AlertCheckRunFailure,
			At:            alertTime,
			SpecHash:      monitorAlertSpecHash,
			RunID:         "run-20261128T130000-a1b2c3",
			FixturePath:   "regressions/run-20261128T130000-a1b2c3.json",
			Message:       "run run-20261128T130000-a1b2c3 failed at publish: unauthorized",
		},
		{
			SchemaVersion: monitormodels.CurrentAlertSchemaVersion,
			Key:           "auth:2026-11-28",
			Check:         monitormodels.MonitorCheckAuth,
			At:            alertTime,
			SpecHash:      monitorAlertSpecHash,
			Value:         "unauthorized at 2026-11-28T13:00:00Z",
			Threshold:     "a success after the last auth failure",
			Message:       "credentials stopped working; re-authenticate the connector",
		},
	}
}

// monitorCountingFileStore is a memory store that counts AppendFile and WriteFile calls.
type monitorCountingFileStore struct {
	*storage.MemoryFileStore
	appendCalls int
	writeCalls  int
}

// AppendFile counts the call and appends to the memory store.
func (store *monitorCountingFileStore) AppendFile(relativePath string, data []byte) error {
	store.appendCalls++
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// WriteFile counts the call and writes to the memory store.
func (store *monitorCountingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writeCalls++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// T01 (R19; finder EC50): the §4.1 lines round trip byte for byte, each alert is one AppendFile call with HTML
// escaping off, a very long line reads back, and a missing alerts.jsonl is an empty, non-nil list.
func TestAlertRepositoryAppendsAndListsAlertsInOrder(t *testing.T) {
	t.Run("example lines round trip", func(t *testing.T) {
		countingStore := &monitorCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
		alertRepository := monitorrepositories.NewAlertRepository(countingStore)

		for _, alert := range monitorAlertExampleAlerts() {
			if err := alertRepository.AppendAlert(alert); err != nil {
				t.Fatalf("expected the append to work, got %v", err)
			}
		}
		listedAlerts, listError := alertRepository.ListAlerts()

		data, readError := countingStore.ReadFile("alerts.jsonl")
		if readError != nil {
			t.Fatalf("expected alerts.jsonl to exist, got %v", readError)
		}
		if string(data) != monitorAlertExampleLines {
			t.Errorf("expected the §4.1 lines byte for byte, got:\n%s", data)
		}
		if countingStore.appendCalls != 2 || countingStore.writeCalls != 0 {
			t.Errorf("expected 2 AppendFile calls and no WriteFile, got %d and %d", countingStore.appendCalls, countingStore.writeCalls)
		}
		if listError != nil {
			t.Fatalf("expected no list error, got %v", listError)
		}
		if !reflect.DeepEqual(listedAlerts, monitorAlertExampleAlerts()) {
			t.Errorf("expected the alerts back in file order, got %+v", listedAlerts)
		}
	})

	t.Run("html escaping is off", func(t *testing.T) {
		memoryStore := storage.NewMemoryFileStore()
		alert := monitorAlertExampleAlerts()[1]
		alert.Message = "cost <budget> & rising"

		appendError := monitorrepositories.NewAlertRepository(memoryStore).AppendAlert(alert)

		data, _ := memoryStore.ReadFile("alerts.jsonl")
		if appendError != nil || !strings.Contains(string(data), `"message":"cost <budget> & rising"`) {
			t.Errorf("expected the message without HTML escaping, got %s (%v)", data, appendError)
		}
		if strings.Count(string(data), "\n") != 1 || !strings.HasSuffix(string(data), "}\n") {
			t.Errorf("expected exactly one compact line, got %q", data)
		}
	})

	t.Run("very long line", func(t *testing.T) {
		alertRepository := monitorrepositories.NewAlertRepository(storage.NewMemoryFileStore())
		longAlert := monitorAlertExampleAlerts()[1]
		longAlert.Message = strings.Repeat("long message ", 10000)

		appendError := alertRepository.AppendAlert(longAlert)
		listedAlerts, listError := alertRepository.ListAlerts()

		if appendError != nil || listError != nil {
			t.Fatalf("expected a 130 KB line to round trip, got %v and %v", appendError, listError)
		}
		if len(listedAlerts) != 1 || listedAlerts[0].Message != longAlert.Message {
			t.Errorf("expected the long alert back, got %d alerts", len(listedAlerts))
		}
	})

	t.Run("missing file", func(t *testing.T) {
		alertRepository := monitorrepositories.NewAlertRepository(storage.NewMemoryFileStore())

		listedAlerts, err := alertRepository.ListAlerts()

		if err != nil {
			t.Fatalf("expected no error for a missing alerts.jsonl, got %v", err)
		}
		if listedAlerts == nil || len(listedAlerts) != 0 {
			t.Errorf("expected an empty, non-nil list, got %#v", listedAlerts)
		}
	})
}

// T02 (R19, E30; finder EC50, EC51): a blank line in the middle, a non-JSON line, an array, a wrong or missing
// version and a truncated last line are ErrAlertLogCorrupt naming the 1-based line (exit 1); store errors come
// back raw.
func TestAlertRepositoryRejectsCorruptLines(t *testing.T) {
	validLines := strings.Split(strings.TrimSuffix(monitorAlertExampleLines, "\n"), "\n")
	testCases := []struct {
		name         string
		fileContent  string
		expectedLine int
	}{
		{name: "blank line in the middle", fileContent: validLines[0] + "\n\n" + validLines[1] + "\n", expectedLine: 2},
		{name: "line 3 is not JSON", fileContent: validLines[0] + "\n" + validLines[1] + "\nnot json at all\n", expectedLine: 3},
		{name: "array instead of object", fileContent: "[1,2,3]\n", expectedLine: 1},
		{name: "version 2", fileContent: strings.Replace(validLines[0], `"schema_version":1`, `"schema_version":2`, 1) + "\n", expectedLine: 1},
		{name: "version missing", fileContent: `{"key":"auth:2026-11-28","check":"auth","message":"x"}` + "\n", expectedLine: 1},
		{name: "truncated last line", fileContent: validLines[0] + "\n" + `{"schema_version":1,"key":"auth:2026`, expectedLine: 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			if err := memoryStore.WriteFile("alerts.jsonl", []byte(testCase.fileContent)); err != nil {
				t.Fatalf("arrange: %v", err)
			}

			_, err := monitorrepositories.NewAlertRepository(memoryStore).ListAlerts()

			var corruptError *monitorerrors.ErrAlertLogCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrAlertLogCorrupt, got %v", err)
			}
			if corruptError.Line != testCase.expectedLine {
				t.Errorf("expected line %d, got %d", testCase.expectedLine, corruptError.Line)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || corruptError.ErrorCode() != "alert_log_corrupt" {
				t.Errorf("expected exit 1 and code alert_log_corrupt, got %d and %q", sharederrors.ExitCodeFor(err), corruptError.ErrorCode())
			}
			expectedPrefix := fmt.Sprintf("alerts.jsonl line %d is corrupt: ", testCase.expectedLine)
			if !strings.HasPrefix(err.Error(), expectedPrefix) {
				t.Errorf("expected the message to start with %q, got %q", expectedPrefix, err.Error())
			}
		})
	}

	t.Run("store errors are returned raw", func(t *testing.T) {
		alertRepository := monitorrepositories.NewAlertRepository(testutil.FailingFileStore{})

		appendError := alertRepository.AppendAlert(monitorAlertExampleAlerts()[0])
		_, listError := alertRepository.ListAlerts()

		if !errors.Is(appendError, testutil.ErrDiskFull) || !errors.Is(listError, testutil.ErrDiskFull) {
			t.Errorf("expected the raw disk-full error from both calls, got %v and %v", appendError, listError)
		}
	})
}
