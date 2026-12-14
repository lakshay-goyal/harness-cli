package sharedrepositories_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// auditTestTime is the time every audit entry in these tests carries.
var auditTestTime = time.Date(2026, 11, 28, 9, 4, 0, 0, time.UTC)

// validAuditLine is one well-formed line of audit.jsonl (spec §4.4) with the given kind.
func validAuditLine(kind string) string {
	return `{"schema_version":1,"at":"2026-11-28T09:04:00Z","kind":"` + kind + `","subject":"intent_signed","detail":"approved by user","by":"user"}`
}

// requireAuditCorruptOnLine fails the test unless err is an ErrAuditCorrupt naming the given line.
func requireAuditCorruptOnLine(t *testing.T, err error, lineNumber int) {
	t.Helper()

	var auditCorruptError *sharederrors.ErrAuditCorrupt
	if !errors.As(err, &auditCorruptError) {
		t.Fatalf("expected ErrAuditCorrupt, got %v", err)
	}
	if auditCorruptError.LineNumber != lineNumber {
		t.Errorf("expected line %d, got %d", lineNumber, auditCorruptError.LineNumber)
	}
}

// T08 (R20, E20): two entries become two newline-ended lines in order; a newline inside a detail stays escaped.
func TestAuditRepositoryAppendsOneLinePerEntry(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewAuditRepository(fileStore)
	firstEntry := sharedmodels.AuditEntry{SchemaVersion: 1, At: auditTestTime, Kind: sharedmodels.AuditKindGateDecision, Subject: "intent_signed", Detail: "approved by user", By: "user"}
	secondEntry := sharedmodels.AuditEntry{SchemaVersion: 1, At: auditTestTime, Kind: sharedmodels.AuditKindPhaseBlocked, Subject: "verify", Detail: "line one\nline two", By: "forge"}

	firstError := repository.AppendAuditEntry(firstEntry)
	secondError := repository.AppendAuditEntry(secondEntry)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected both appends to work, got %v and %v", firstError, secondError)
	}
	data, err := fileStore.ReadFile("audit.jsonl")
	if err != nil {
		t.Fatalf("expected audit.jsonl to exist, got %v", err)
	}
	content := string(data)
	if strings.Count(content, "\n") != 2 || !strings.HasSuffix(content, "\n") {
		t.Fatalf("expected exactly two newline-ended lines, got %q", content)
	}
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	if !strings.Contains(lines[0], `"kind":"gate_decision"`) || !strings.Contains(lines[1], `"kind":"phase_blocked"`) {
		t.Errorf("expected the entries in append order, got %q", lines)
	}
	foundEntries, err := repository.FindAuditEntries()
	if err != nil || len(foundEntries) != 2 || foundEntries[1].Detail != "line one\nline two" {
		t.Errorf("expected the detail to round-trip, got %+v (err %v)", foundEntries, err)
	}
}

// T09 (R22): no audit file means an empty list and no error.
func TestAuditRepositoryFindReturnsEmptyListWithoutFile(t *testing.T) {
	repository := sharedrepositories.NewAuditRepository(storage.NewMemoryFileStore())

	foundEntries, err := repository.FindAuditEntries()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(foundEntries) != 0 {
		t.Errorf("expected no entries, got %+v", foundEntries)
	}
}

// T10 (R22, E21, E22): blank lines are skipped, a last line without "\n" parses, and a bad line is reported by number.
func TestAuditRepositoryFindSkipsBlankLinesAndReportsCorruptLine(t *testing.T) {
	t.Run("blank line and no final newline", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		content := validAuditLine("gate_decision") + "\n\n   \n" + validAuditLine("phase_blocked")
		_ = fileStore.WriteFile("audit.jsonl", []byte(content))
		repository := sharedrepositories.NewAuditRepository(fileStore)

		foundEntries, err := repository.FindAuditEntries()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(foundEntries) != 2 || foundEntries[0].Kind != "gate_decision" || foundEntries[1].Kind != "phase_blocked" {
			t.Errorf("expected two entries in file order, got %+v", foundEntries)
		}
		if !foundEntries[0].At.Equal(auditTestTime) || foundEntries[0].By != "user" {
			t.Errorf("expected every field decoded, got %+v", foundEntries[0])
		}
	})

	t.Run("line 2 is not JSON", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		content := validAuditLine("gate_decision") + "\nnot json\n"
		_ = fileStore.WriteFile("audit.jsonl", []byte(content))
		repository := sharedrepositories.NewAuditRepository(fileStore)

		_, err := repository.FindAuditEntries()

		requireAuditCorruptOnLine(t, err, 2)
		if !strings.Contains(err.Error(), "audit.jsonl line 2 is not a valid audit entry: ") {
			t.Errorf("unexpected message %q", err.Error())
		}
	})
}

// T52 (R22, edge case E14): a line far longer than 64 KB still reads back.
func TestAuditRepositoryFindReadsVeryLongLines(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := sharedrepositories.NewAuditRepository(fileStore)
	longDetail := strings.Repeat("x", 200*1024)
	entry := sharedmodels.AuditEntry{SchemaVersion: 1, At: auditTestTime, Kind: "gap_override", Subject: "gap-1", Detail: longDetail, By: "user"}
	if err := repository.AppendAuditEntry(entry); err != nil {
		t.Fatalf("append failed: %v", err)
	}

	foundEntries, err := repository.FindAuditEntries()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(foundEntries) != 1 || len(foundEntries[0].Detail) != len(longDetail) {
		t.Errorf("expected one entry with the whole detail, got %d entries", len(foundEntries))
	}
}

// T53 (R22, edge case E15): a line that is valid JSON but not an audit entry of version 1 is corrupt.
func TestAuditRepositoryFindRejectsJSONThatIsNotAnEntry(t *testing.T) {
	// expectedReason is the ErrAuditEntryInvalid reason, or "" when the line fails as JSON instead.
	testCases := []struct {
		name           string
		line           string
		expectedReason string
	}{
		{name: "null", line: "null", expectedReason: "schema_version is missing or not 1"},
		{name: "array", line: "[]", expectedReason: ""},
		{name: "empty object", line: "{}", expectedReason: "schema_version is missing or not 1"},
		{name: "missing kind", line: `{"schema_version":1,"at":"2026-11-28T09:04:00Z","subject":"x","detail":"y","by":"forge"}`, expectedReason: "kind is missing"},
		{name: "newer audit version", line: `{"schema_version":2,"at":"2026-11-28T09:04:00Z","kind":"gate_decision","subject":"x","detail":"y","by":"forge"}`, expectedReason: "schema_version is missing or not 1"},
		{name: "missing audit version", line: `{"at":"2026-11-28T09:04:00Z","kind":"gate_decision","subject":"x","detail":"y","by":"forge"}`, expectedReason: "schema_version is missing or not 1"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			_ = fileStore.WriteFile("audit.jsonl", []byte(validAuditLine("gate_decision")+"\n"+testCase.line+"\n"))
			repository := sharedrepositories.NewAuditRepository(fileStore)

			_, err := repository.FindAuditEntries()

			requireAuditCorruptOnLine(t, err, 2)
			var entryInvalidError *sharederrors.ErrAuditEntryInvalid
			foundEntryInvalid := errors.As(err, &entryInvalidError)
			if testCase.expectedReason == "" && foundEntryInvalid {
				t.Errorf("expected a JSON error as the cause, got %v", err)
			}
			if testCase.expectedReason != "" && (!foundEntryInvalid || entryInvalidError.Reason != testCase.expectedReason) {
				t.Errorf("expected ErrAuditEntryInvalid %q as the cause, got %v", testCase.expectedReason, err)
			}
		})
	}
}

// T54 (R22, edge case E16): Windows line endings ("\r\n") parse, and no "\r" leaks into a field.
func TestAuditRepositoryFindAcceptsWindowsLineEndings(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	content := validAuditLine("gate_decision") + "\r\n" + validAuditLine("phase_blocked") + "\r\n"
	_ = fileStore.WriteFile("audit.jsonl", []byte(content))
	repository := sharedrepositories.NewAuditRepository(fileStore)

	foundEntries, err := repository.FindAuditEntries()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(foundEntries) != 2 || foundEntries[1].Kind != "phase_blocked" || foundEntries[1].By != "user" {
		t.Errorf("expected two clean entries, got %+v", foundEntries)
	}
}
