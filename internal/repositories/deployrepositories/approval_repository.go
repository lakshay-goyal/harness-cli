package deployrepositories

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
)

// The approvals folder and its file extension (S27 §4.6).
const (
	approvalsFolderName     = "approvals"
	approvalFileExtension   = ".json"
	approvalEmptyPayload    = "null"
	approvalFolderSeparator = "/"
)

// knownApprovalStatuses lists every status an approval entry may have.
var knownApprovalStatuses = []string{
	deploymodels.ApprovalStatusPending, deploymodels.ApprovalStatusApproved, deploymodels.ApprovalStatusRejected, deploymodels.ApprovalStatusTimedOut,
}

// ApprovalRepository loads and saves approvals/<run-id>.json.
type ApprovalRepository interface {
	// FindApprovalFile returns an fs.ErrNotExist error when the run asked for no approval.
	FindApprovalFile(runID string) (*deploymodels.ApprovalFile, error)
	// SaveApprovalFile writes the file atomically with the entries sorted by node_id.
	SaveApprovalFile(file *deploymodels.ApprovalFile) error
	// ListApprovalRunIDs returns the run ids of every *.json file in approvals/, sorted.
	ListApprovalRunIDs() ([]string, error)
}

type approvalRepository struct {
	fileStore storage.FileStore
}

// NewApprovalRepository creates an ApprovalRepository on top of any FileStore.
func NewApprovalRepository(fileStore storage.FileStore) ApprovalRepository {
	return &approvalRepository{fileStore: fileStore}
}

// FindApprovalFile reads one approval file. A file Forge cannot trust is ErrDeployFileCorrupt naming it.
func (repository *approvalRepository) FindApprovalFile(runID string) (*deploymodels.ApprovalFile, error) {
	filePath := approvalFilePath(runID)
	data, err := repository.fileStore.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	if err := checkDeployFileVersion(data, filePath, 0, deploymodels.CurrentApprovalFileSchemaVersion); err != nil {
		return nil, err
	}
	var approvalFile deploymodels.ApprovalFile
	if err := json.Unmarshal(data, &approvalFile); err != nil {
		return nil, deployerrors.NewErrDeployFileCorrupt(filePath, 0, err.Error())
	}
	if reason := findApprovalFileProblem(&approvalFile, runID); reason != "" {
		return nil, deployerrors.NewErrDeployFileCorrupt(filePath, 0, reason)
	}
	return &approvalFile, nil
}

// SaveApprovalFile writes the file with the entries sorted by node_id. Only the known S27 v1 fields are written.
func (repository *approvalRepository) SaveApprovalFile(file *deploymodels.ApprovalFile) error {
	fileToSave := *file
	fileToSave.Entries = append([]deploymodels.ApprovalEntry{}, file.Entries...)
	sort.Slice(fileToSave.Entries, func(first, second int) bool {
		return fileToSave.Entries[first].NodeID < fileToSave.Entries[second].NodeID
	})
	for entryIndex := range fileToSave.Entries {
		if len(fileToSave.Entries[entryIndex].Payload) == 0 {
			fileToSave.Entries[entryIndex].Payload = json.RawMessage(approvalEmptyPayload)
		}
	}
	data, err := json.MarshalIndent(fileToSave, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(approvalFilePath(file.RunID), data)
}

// ListApprovalRunIDs lists approvals/*.json and returns their run ids, sorted. A missing folder lists empty.
func (repository *approvalRepository) ListApprovalRunIDs() ([]string, error) {
	filePaths, err := repository.fileStore.ListFiles(approvalsFolderName)
	if err != nil {
		return nil, err
	}
	runIDs := []string{}
	for _, filePath := range filePaths {
		if !strings.HasSuffix(filePath, approvalFileExtension) {
			continue
		}
		fileName := strings.TrimPrefix(filePath, approvalsFolderName+approvalFolderSeparator)
		runIDs = append(runIDs, strings.TrimSuffix(fileName, approvalFileExtension))
	}
	sort.Strings(runIDs)
	return runIDs, nil
}

// findApprovalFileProblem returns why an approval file cannot be trusted, or "" when it can: its run_id must be its
// file name, each node may appear once, each status must be known and each time must parse.
func findApprovalFileProblem(approvalFile *deploymodels.ApprovalFile, runID string) string {
	if approvalFile.RunID != runID {
		return fmt.Sprintf("run_id %q does not match the file name", approvalFile.RunID)
	}
	seenNodeIDs := map[string]bool{}
	for _, entry := range approvalFile.Entries {
		if seenNodeIDs[entry.NodeID] {
			return fmt.Sprintf("node %q has two entries", entry.NodeID)
		}
		seenNodeIDs[entry.NodeID] = true
		if reason := findApprovalEntryProblem(entry); reason != "" {
			return reason
		}
	}
	return ""
}

// findApprovalEntryProblem returns why one entry cannot be trusted, or "" when it can.
func findApprovalEntryProblem(entry deploymodels.ApprovalEntry) string {
	if !isKnownApprovalStatus(entry.Status) {
		return fmt.Sprintf("node %q has the unknown status %q", entry.NodeID, entry.Status)
	}
	if _, err := time.Parse(time.RFC3339, entry.RequestedAt); err != nil {
		return fmt.Sprintf("node %q has a requested_at that is not a time", entry.NodeID)
	}
	if _, err := time.Parse(time.RFC3339, entry.TimeoutAt); err != nil {
		return fmt.Sprintf("node %q has a timeout_at that is not a time", entry.NodeID)
	}
	return ""
}

// isKnownApprovalStatus reports whether status is one S27 defines.
func isKnownApprovalStatus(status string) bool {
	for _, knownStatus := range knownApprovalStatuses {
		if status == knownStatus {
			return true
		}
	}
	return false
}

// approvalFilePath is approvals/<run-id>.json.
func approvalFilePath(runID string) string {
	return approvalsFolderName + approvalFolderSeparator + runID + approvalFileExtension
}
