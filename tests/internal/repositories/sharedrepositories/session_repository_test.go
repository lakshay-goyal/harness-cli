package sharedrepositories_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"time"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/storage"
)

// T20 (R25, D17): a session record round-trips through sessions/<id>.json as pretty JSON; a missing one is fs.ErrNotExist.
func TestSessionRepositorySavesAndFindsARecord(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewSessionRepository(fileStore)
	savedAt := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	savedRecord := &coreadapters.SessionRecord{
		SchemaVersion:       coreadapters.CurrentSessionRecordSchemaVersion,
		SessionID:           "sess-legal-1",
		RunID:               "run-20261128T090000-a1b2c3",
		ProfileName:         "researcher",
		StopReason:          coreadapters.StopReasonCompleted,
		RunCount:            1,
		LastReportedCostUSD: 0.0315,
		Usage:               eventadapters.Usage{Model: "claude-opus-5-5", InputTokens: 1200, OutputTokens: 300, CostUSD: 0.0315},
		CreatedAt:           savedAt,
		UpdatedAt:           savedAt,
	}

	saveError := repository.SaveSession(savedRecord)
	foundRecord, findError := repository.FindSession("sess-legal-1")
	_, missingError := repository.FindSession("sess-unknown")

	if saveError != nil || findError != nil {
		t.Fatalf("expected no errors, got %v and %v", saveError, findError)
	}
	storedData, err := fileStore.ReadFile("sessions/sess-legal-1.json")
	if err != nil {
		t.Fatalf("expected sessions/sess-legal-1.json, got %v", err)
	}
	if !strings.HasPrefix(string(storedData), "{\n  \"schema_version\": 1,") {
		t.Errorf("expected pretty JSON starting with schema_version, got %s", storedData)
	}
	if foundRecord.SessionID != savedRecord.SessionID || foundRecord.RunID != savedRecord.RunID || foundRecord.RunCount != 1 ||
		foundRecord.LastReportedCostUSD != 0.0315 || foundRecord.Usage != savedRecord.Usage || !foundRecord.CreatedAt.Equal(savedAt) {
		t.Errorf("expected %+v, got %+v", savedRecord, foundRecord)
	}
	if !errors.Is(missingError, fs.ErrNotExist) {
		t.Errorf("expected a missing record to match fs.ErrNotExist, got %v", missingError)
	}
}
