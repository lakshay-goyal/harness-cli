package verifyrepositories_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	verifyrepositories "harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// blockedReportExamplePath is where the §4.2 example is saved (CreatedAt = FixedTime, UTC).
const blockedReportExamplePath = "reports/blocked-2026-11-28T09-00.json"

// blockedReportSpecHash and the two body hashes are 64 lowercase hex, as real ones are.
var (
	blockedReportSpecHash       = "9f2c41aa07be5d0c1e2f3a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4d"
	blockedReportBodyHashBefore = "3b1f" + strings.Repeat("0", 60)
	blockedReportBodyHashAfter  = "7c2e" + strings.Repeat("1", 60)
)

// blockedReportExample is the §4.2 example report (one attempt shown).
func blockedReportExample() *verifymodels.BlockedReport {
	return &verifymodels.BlockedReport{
		SchemaVersion: verifymodels.CurrentBlockedReportSchemaVersion,
		Workflow:      "x-scheduled-posts",
		SpecHash:      blockedReportSpecHash,
		CreatedAt:     testutil.FixedTime,
		StopReason:    verifymodels.BlockedStopTriesExhausted,
		Reason:        "3 of 3 tries used; node draft still fails L1",
		NodeID:        "draft",
		Layer:         "L1",
		Assertion:     "out.text.length <= 280",
		Message:       "got 312 characters",
		Attempts: []verifymodels.FixAttempt{{
			Number: 1, NodeID: "draft", Layer: "L1", Assertion: "out.text.length <= 280",
			RunID: "run-20261128T090000-a1b2c3", Outcome: verifymodels.FixOutcomeStillFailing, Tokens: 5321,
			BodyHashBefore: blockedReportBodyHashBefore, BodyHashAfter: blockedReportBodyHashAfter,
			Diff:             verifymodels.FixDiffSummary{Files: []string{"src/nodes/draft/body.ts"}, LinesAdded: 4, LinesRemoved: 1},
			VerifyReportPath: "reports/verify-2026-11-28T09-00-2.json",
		}},
		TriesUsed:            3,
		MaxTries:             3,
		TokensUsed:           16540,
		TokenBudget:          200000,
		LastVerifyReportPath: "reports/verify-2026-11-28T09-00-4.json",
	}
}

// blockedReportExampleJSON is the exact file text: 2-space indent, "<" not escaped, and a final newline.
var blockedReportExampleJSON = `{
  "schema_version": 1,
  "workflow": "x-scheduled-posts",
  "spec_hash": "` + blockedReportSpecHash + `",
  "created_at": "2026-11-28T09:00:00Z",
  "stop_reason": "tries_exhausted",
  "reason": "3 of 3 tries used; node draft still fails L1",
  "node_id": "draft",
  "layer": "L1",
  "assertion": "out.text.length <= 280",
  "message": "got 312 characters",
  "attempts": [
    {
      "number": 1,
      "node_id": "draft",
      "layer": "L1",
      "assertion": "out.text.length <= 280",
      "run_id": "run-20261128T090000-a1b2c3",
      "outcome": "still_failing",
      "tokens": 5321,
      "body_hash_before": "` + blockedReportBodyHashBefore + `",
      "body_hash_after": "` + blockedReportBodyHashAfter + `",
      "diff": {
        "files": [
          "src/nodes/draft/body.ts"
        ],
        "lines_added": 4,
        "lines_removed": 1
      },
      "verify_report_path": "reports/verify-2026-11-28T09-00-2.json"
    }
  ],
  "tries_used": 3,
  "max_tries": 3,
  "tokens_used": 16540,
  "token_budget": 200000,
  "last_verify_report_path": "reports/verify-2026-11-28T09-00-4.json"
}
`

// T03 (R19; spec E22): the example is written byte for byte under its UTC minute, the next save in the same minute
// gets "-2", and once "-99" is taken the save fails without writing.
func TestSaveBlockedReportWritesTheExampleAndAddsSuffixes(t *testing.T) {
	t.Run("example bytes", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := verifyrepositories.NewBlockedReportRepository(fileStore)

		savedPath, err := repository.SaveBlockedReport(blockedReportExample())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if savedPath != blockedReportExamplePath {
			t.Errorf("expected %s, got %s", blockedReportExamplePath, savedPath)
		}
		savedBytes, readError := fileStore.ReadFile(blockedReportExamplePath)
		if readError != nil {
			t.Fatalf("expected the file to exist, got %v", readError)
		}
		if string(savedBytes) != blockedReportExampleJSON {
			t.Errorf("expected the §4.2 text\n%s\ngot\n%s", blockedReportExampleJSON, savedBytes)
		}
		var decodedReport verifymodels.BlockedReport
		if decodeError := json.Unmarshal(savedBytes, &decodedReport); decodeError != nil || !reflect.DeepEqual(&decodedReport, blockedReportExample()) {
			t.Errorf("expected the file to decode to the example, got %+v (%v)", decodedReport, decodeError)
		}
		if verifymodels.CurrentBlockedReportSchemaVersion != 1 {
			t.Errorf("expected schema version 1, got %d", verifymodels.CurrentBlockedReportSchemaVersion)
		}
	})

	t.Run("second save in the same minute", func(t *testing.T) {
		repository := verifyrepositories.NewBlockedReportRepository(storage.NewMemoryFileStore())

		firstPath, firstError := repository.SaveBlockedReport(blockedReportExample())
		secondPath, secondError := repository.SaveBlockedReport(blockedReportExample())

		if firstError != nil || secondError != nil {
			t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
		}
		if firstPath != blockedReportExamplePath || secondPath != "reports/blocked-2026-11-28T09-00-2.json" {
			t.Errorf("expected the plain name then -2, got %s and %s", firstPath, secondPath)
		}
	})

	t.Run("past -99", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		blockedReportFillMinute(t, fileStore)
		repository := verifyrepositories.NewBlockedReportRepository(fileStore)

		savedPath, err := repository.SaveBlockedReport(blockedReportExample())

		if err == nil {
			t.Fatalf("expected an error once -99 is taken, got path %s", savedPath)
		}
		if exists, _ := fileStore.FileExists("reports/blocked-2026-11-28T09-00-100.json"); exists {
			t.Errorf("expected no -100 file")
		}
	})
}

// blockedReportFillMinute takes the plain name and -2 … -99 for the example's minute.
func blockedReportFillMinute(t *testing.T, fileStore types.FileStore) {
	t.Helper()

	takenPaths := []string{blockedReportExamplePath}
	for number := 2; number <= 99; number++ {
		takenPaths = append(takenPaths, "reports/blocked-2026-11-28T09-00-"+strconv.Itoa(number)+".json")
	}
	for _, takenPath := range takenPaths {
		if err := fileStore.WriteFile(takenPath, []byte("{}")); err != nil {
			t.Fatalf("could not fill %s: %v", takenPath, err)
		}
	}
}

// T04 (R21): a store error comes back raw, so the service can wrap it in ErrSavingBlockedReport.
func TestSaveBlockedReportReturnsStorageErrorRaw(t *testing.T) {
	repository := verifyrepositories.NewBlockedReportRepository(testutil.FailingFileStore{})

	savedPath, err := repository.SaveBlockedReport(blockedReportExample())

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected the raw disk-full error, got %v", err)
	}
	if savedPath != "" {
		t.Errorf("expected no path on failure, got %q", savedPath)
	}
}

// T52 (R19; edge case E34): a CreatedAt in another time zone still names the file by its UTC minute.
func TestSaveBlockedReportNamesTheFileByTheUTCMinute(t *testing.T) {
	report := blockedReportExample()
	report.CreatedAt = testutil.FixedTime.In(time.FixedZone("CET", 3600)) // 10:00 local, 09:00 UTC
	repository := verifyrepositories.NewBlockedReportRepository(storage.NewMemoryFileStore())

	savedPath, err := repository.SaveBlockedReport(report)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if savedPath != blockedReportExamplePath {
		t.Errorf("expected the UTC name %s, got %s", blockedReportExamplePath, savedPath)
	}
}
