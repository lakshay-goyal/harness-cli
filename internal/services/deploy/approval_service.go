package deploy

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"sort"
	"time"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/services/shared"
)

// ApprovalService lists the human approvals runs are waiting for and decides them (S27 §4.6, S51 R27–R30).
type ApprovalService interface {
	// ListPendingApprovals returns every pending entry of every run, oldest request first, payloads redacted.
	ListPendingApprovals() ([]deploymodels.PendingApproval, error)
	// DecideApproval changes one pending entry to approved or rejected. The caller holds the run lock.
	DecideApproval(decision deploymodels.ApprovalDecision) (deploymodels.ApprovalEntry, error)
	// PendingNodeIDs returns the nodes of the run whose approval is still pending (none when it asked for none).
	PendingNodeIDs(runID string) ([]string, error)
}

type approvalService struct {
	approvalRepository deployrepositories.ApprovalRepository
	secretScanner      shared.SecretScanner
	logger             *slog.Logger
	currentTime        func() time.Time
}

// NewApprovalService is the factory for ApprovalService.
func NewApprovalService(approvalRepository deployrepositories.ApprovalRepository, secretScanner shared.SecretScanner, logger *slog.Logger, currentTime func() time.Time) ApprovalService {
	return &approvalService{
		approvalRepository: approvalRepository,
		secretScanner:      secretScanner,
		logger:             logger,
		currentTime:        currentTime,
	}
}

// ListPendingApprovals is `forge approvals`: every pending entry, oldest request first.
func (service *approvalService) ListPendingApprovals() ([]deploymodels.PendingApproval, error) {
	// 1. Find every run that asked for an approval.
	runIDs, err := service.approvalRepository.ListApprovalRunIDs()
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}

	// 2. Collect each run's pending entries, with the payload redacted and the expiry marked.
	now := service.currentTime()
	pendingApprovals := []deploymodels.PendingApproval{}
	for _, runID := range runIDs {
		if guardLiveRunIDFormat(runID) != nil {
			continue // a file Forge never wrote; approve would refuse its name anyway
		}
		approvalFile, err := service.approvalRepository.FindApprovalFile(runID)
		if err != nil {
			return nil, shared.LoadingDeployFilesError(service.logger, err)
		}
		pendingApprovals = append(pendingApprovals, service.pendingApprovalsOf(approvalFile, now)...)
	}

	// 3. Show the oldest request first.
	sortPendingApprovals(pendingApprovals)
	return pendingApprovals, nil
}

// DecideApproval approves or rejects one pending entry and saves the file atomically.
func (service *approvalService) DecideApproval(decision deploymodels.ApprovalDecision) (deploymodels.ApprovalEntry, error) {
	// 1. Check the decision's shape before any file is read.
	if err := guardApprovalDecisionShape(decision); err != nil {
		return deploymodels.ApprovalEntry{}, err
	}

	// 2. Read the approval file again: the runtime or another command may have changed it.
	approvalFile, err := service.findApprovalFile(decision.RunID, decision.NodeID)
	if err != nil {
		return deploymodels.ApprovalEntry{}, err
	}

	// 3. Pick the entry and check that it may be decided now.
	entryIndex, err := pickApprovalEntry(approvalFile, decision.NodeID)
	if err != nil {
		return deploymodels.ApprovalEntry{}, err
	}
	now := service.currentTime()
	if err := guardApprovalEntryCanBeDecided(approvalFile.RunID, approvalFile.Entries[entryIndex], decision, now); err != nil {
		return deploymodels.ApprovalEntry{}, err
	}

	// 4. Change only that pending entry and save the file.
	decidedEntry := decidedApprovalEntry(approvalFile.Entries[entryIndex], decision, now)
	approvalFile.Entries[entryIndex] = decidedEntry
	if err := service.approvalRepository.SaveApprovalFile(approvalFile); err != nil {
		return deploymodels.ApprovalEntry{}, savingDeployFilesError(service.logger, err)
	}
	service.logger.Info("approval decided", "run_id", decision.RunID, "node_id", decidedEntry.NodeID,
		"decision", decidedEntry.Status, "decided_by", decidedEntry.DecidedBy)
	return decidedEntry, nil
}

// PendingNodeIDs returns the node ids of the run's pending entries, sorted.
func (service *approvalService) PendingNodeIDs(runID string) ([]string, error) {
	if err := guardLiveRunIDFormat(runID); err != nil {
		return nil, err
	}
	approvalFile, err := service.approvalRepository.FindApprovalFile(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}
	return pendingNodeIDsOf(approvalFile), nil
}

// findApprovalFile loads the run's approval file; a missing file is ErrApprovalNotFound.
func (service *approvalService) findApprovalFile(runID string, nodeID string) (*deploymodels.ApprovalFile, error) {
	approvalFile, err := service.approvalRepository.FindApprovalFile(runID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, deployerrors.NewErrApprovalNotFound(runID, nodeID)
	}
	if err != nil {
		return nil, shared.LoadingDeployFilesError(service.logger, err)
	}
	return approvalFile, nil
}

// pendingApprovalsOf returns the file's pending entries as rows, payload redacted and expiry marked.
func (service *approvalService) pendingApprovalsOf(approvalFile *deploymodels.ApprovalFile, now time.Time) []deploymodels.PendingApproval {
	pendingApprovals := []deploymodels.PendingApproval{}
	for _, entry := range approvalFile.Entries {
		if entry.Status != deploymodels.ApprovalStatusPending {
			continue
		}
		entry.Payload = redactDeployJSONForDisplay(entry.Payload, service.secretScanner)
		pendingApprovals = append(pendingApprovals, deploymodels.PendingApproval{
			RunID:   approvalFile.RunID,
			Entry:   entry,
			Expired: isApprovalExpired(entry, now),
		})
	}
	return pendingApprovals
}

// sortPendingApprovals orders rows by requested_at, oldest first, then by run id and node id.
func sortPendingApprovals(pendingApprovals []deploymodels.PendingApproval) {
	sort.SliceStable(pendingApprovals, func(first, second int) bool {
		firstTime := parseApprovalTime(pendingApprovals[first].Entry.RequestedAt)
		secondTime := parseApprovalTime(pendingApprovals[second].Entry.RequestedAt)
		if !firstTime.Equal(secondTime) {
			return firstTime.Before(secondTime)
		}
		if pendingApprovals[first].RunID != pendingApprovals[second].RunID {
			return pendingApprovals[first].RunID < pendingApprovals[second].RunID
		}
		return pendingApprovals[first].Entry.NodeID < pendingApprovals[second].Entry.NodeID
	})
}

// pendingNodeIDsOf lists the node ids of the file's pending entries.
func pendingNodeIDsOf(approvalFile *deploymodels.ApprovalFile) []string {
	nodeIDs := []string{}
	for _, entry := range approvalFile.Entries {
		if entry.Status == deploymodels.ApprovalStatusPending {
			nodeIDs = append(nodeIDs, entry.NodeID)
		}
	}
	return nodeIDs
}

// decidedApprovalEntry returns the entry with the decision, the time (S27's form, UTC) and who decided.
func decidedApprovalEntry(entry deploymodels.ApprovalEntry, decision deploymodels.ApprovalDecision, now time.Time) deploymodels.ApprovalEntry {
	entry.Status = decision.Decision
	entry.DecidedAt = now.UTC().Format(deploymodels.ApprovalTimeLayout)
	entry.DecidedBy = decision.DecidedBy
	entry.Reason = decision.Reason
	return entry
}

// parseApprovalTime reads an RFC 3339 time of an approval file. The repository already refused files whose times
// do not parse, so a zero time here never happens in practice.
func parseApprovalTime(text string) time.Time {
	parsedTime, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}
	}
	return parsedTime
}

// redactDeployJSONForDisplay hides literal secrets in a JSON value (an approval payload or a span output) before it is
// shown. When redaction leaves text that is no longer JSON, the redacted text is shown as a JSON string instead.
// The run query service uses it too.
func redactDeployJSONForDisplay(value json.RawMessage, secretScanner shared.SecretScanner) json.RawMessage {
	if len(value) == 0 {
		return value
	}
	redactedText := shared.RedactText(string(value), secretScanner)
	if json.Valid([]byte(redactedText)) {
		return json.RawMessage(redactedText)
	}
	quotedText, err := json.Marshal(redactedText)
	if err != nil {
		return json.RawMessage(shared.ApprovalNullPayload)
	}
	return json.RawMessage(quotedText)
}
