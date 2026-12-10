package sharedrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// auditLogFileName is where the audit log lives inside the forge folder.
const auditLogFileName = "audit.jsonl"

// The reasons ErrAuditEntryInvalid gives for a JSON line that is not a valid audit entry.
const (
	auditEntryVersionUnknownReason = "schema_version is missing or not 1"
	auditEntryKindMissingReason    = "kind is missing"
)

// AuditRepository appends to and reads .forge/audit.jsonl, one JSON object per line.
type AuditRepository interface {
	// AppendAuditEntry adds the entry as one JSON line ending in "\n".
	AppendAuditEntry(entry sharedmodels.AuditEntry) error
	// FindAuditEntries returns every entry in file order. A missing file gives an empty list;
	// blank lines are skipped.
	FindAuditEntries() ([]sharedmodels.AuditEntry, error)
}

type auditRepository struct {
	fileStore storage.FileStore
}

// NewAuditRepository creates an AuditRepository on top of any FileStore.
func NewAuditRepository(fileStore storage.FileStore) AuditRepository {
	return &auditRepository{fileStore: fileStore}
}

// AppendAuditEntry writes the entry as compact JSON plus "\n". JSON escapes newlines inside
// text, so one entry is always exactly one line.
func (repository *auditRepository) AppendAuditEntry(entry sharedmodels.AuditEntry) error {
	data, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	return repository.fileStore.AppendFile(auditLogFileName, append(data, '\n'))
}

// FindAuditEntries reads the whole log. A line that is not a valid entry gives ErrAuditCorrupt
// naming its line number (counted from 1, blank lines included).
func (repository *auditRepository) FindAuditEntries() ([]sharedmodels.AuditEntry, error) {
	data, err := repository.fileStore.ReadFile(auditLogFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []sharedmodels.AuditEntry{}, nil
	}
	if err != nil {
		return nil, err
	}

	entries := []sharedmodels.AuditEntry{}
	lines := bytes.Split(data, []byte("\n"))
	for index, line := range lines {
		if strings.TrimSpace(string(line)) == "" {
			continue
		}
		entry, err := decodeAuditLine(bytes.TrimSuffix(line, []byte("\r")))
		if err != nil {
			return nil, sharederrors.NewErrAuditCorrupt(index+1, err)
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// decodeAuditLine turns one line into an entry and checks it is a version 1 entry with a kind.
func decodeAuditLine(line []byte) (sharedmodels.AuditEntry, error) {
	var entry sharedmodels.AuditEntry
	if err := json.Unmarshal(line, &entry); err != nil {
		return sharedmodels.AuditEntry{}, err
	}
	if entry.SchemaVersion != sharedmodels.CurrentAuditEntrySchemaVersion {
		return sharedmodels.AuditEntry{}, sharederrors.NewErrAuditEntryInvalid(auditEntryVersionUnknownReason)
	}
	if strings.TrimSpace(entry.Kind) == "" {
		return sharedmodels.AuditEntry{}, sharederrors.NewErrAuditEntryInvalid(auditEntryKindMissingReason)
	}
	return entry, nil
}
