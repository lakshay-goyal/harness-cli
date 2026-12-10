package deploy

import (
	"regexp"
	"strings"
	"time"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/validators"
)

// liveRunIDExpression is LiveRunIDPattern, compiled once.
var liveRunIDExpression = regexp.MustCompile(LiveRunIDPattern)

// Reasons given when a decision's input has the wrong shape.
const (
	liveRunIDShapeReason          = "must look like run-20261130T120002-0a1b2c"
	approvalDecisionValueReason   = "must be approved or rejected"
	approvalReasonLineBreakReason = "must be one line"
	approvalNodeNeededReason      = "the run waits at more than one node; name one with --node"
	approvalLineBreakCharacters   = "\r\n"
)

// guardLiveRunIDFormat refuses a run id that is not run-<yyyymmddThhmmss>-<6 hex>, so no path can be built from it.
func guardLiveRunIDFormat(runID string) error {
	if !liveRunIDExpression.MatchString(runID) {
		return sharederrors.NewErrInvalidInput("run_id", liveRunIDShapeReason)
	}
	return nil
}

// guardApprovalDecisionShape checks the run id, the decision word and the reason (a reject needs one; any reason is
// one line of at most 500 characters).
func guardApprovalDecisionShape(decision deploymodels.ApprovalDecision) error {
	if err := guardLiveRunIDFormat(decision.RunID); err != nil {
		return err
	}
	if decision.Decision != deploymodels.ApprovalStatusApproved && decision.Decision != deploymodels.ApprovalStatusRejected {
		return sharederrors.NewErrInvalidInput("decision", approvalDecisionValueReason)
	}
	if decision.Decision == deploymodels.ApprovalStatusRejected {
		if err := validators.RequireNotBlank("reason", decision.Reason); err != nil {
			return err
		}
	}
	if err := validators.RequireMaxLength("reason", decision.Reason, maxRejectReasonLength); err != nil {
		return err
	}
	if strings.ContainsAny(decision.Reason, approvalLineBreakCharacters) {
		return sharederrors.NewErrInvalidInput("reason", approvalReasonLineBreakReason)
	}
	return nil
}

// pickApprovalEntry finds the entry to decide: the named node, or the only pending entry when no node is named. When
// no node is named and nothing is pending, it returns the first entry, so the caller reports it as already decided
// (R30, E30); only a file without entries is ErrApprovalNotFound.
func pickApprovalEntry(approvalFile *deploymodels.ApprovalFile, nodeID string) (int, error) {
	if nodeID != "" {
		for entryIndex, entry := range approvalFile.Entries {
			if entry.NodeID == nodeID {
				return entryIndex, nil
			}
		}
		return 0, deployerrors.NewErrApprovalNotFound(approvalFile.RunID, nodeID)
	}
	pendingIndexes := []int{}
	for entryIndex, entry := range approvalFile.Entries {
		if entry.Status == deploymodels.ApprovalStatusPending {
			pendingIndexes = append(pendingIndexes, entryIndex)
		}
	}
	if len(pendingIndexes) > 1 {
		return 0, sharederrors.NewErrInvalidInput("node", approvalNodeNeededReason)
	}
	if len(pendingIndexes) == 0 && len(approvalFile.Entries) == 0 {
		return 0, deployerrors.NewErrApprovalNotFound(approvalFile.RunID, "")
	}
	if len(pendingIndexes) == 0 {
		return 0, nil
	}
	return pendingIndexes[0], nil
}

// guardApprovalEntryCanBeDecided allows only a pending entry, and refuses to approve one whose timeout has passed
// (a reject is still allowed: fail closed, S51 D12).
func guardApprovalEntryCanBeDecided(runID string, entry deploymodels.ApprovalEntry, decision deploymodels.ApprovalDecision, now time.Time) error {
	if entry.Status != deploymodels.ApprovalStatusPending {
		return deployerrors.NewErrApprovalAlreadyDecided(runID, entry.NodeID, entry.Status)
	}
	if decision.Decision == deploymodels.ApprovalStatusApproved && isApprovalExpired(entry, now) {
		return deployerrors.NewErrApprovalExpired(runID, entry.NodeID, entry.TimeoutAt)
	}
	return nil
}

// isApprovalExpired reports whether the entry's timeout_at is not after now.
func isApprovalExpired(entry deploymodels.ApprovalEntry, now time.Time) bool {
	return !parseApprovalTime(entry.TimeoutAt).After(now)
}
