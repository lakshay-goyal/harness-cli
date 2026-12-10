package requests

import (
	"fmt"
	"regexp"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
)

// probeNodeIDPattern is the shape of a spec node id (06-contracts §8).
var probeNodeIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// ProbeRequest is the input of `forge probe` and of `forge deploy --probe`.
type ProbeRequest struct {
	NodeIDs []string // from --node; empty = every read node
	Trigger string   // models.LiveProbeTriggerManual or LiveProbeTriggerDeploy
}

// Validate checks that the trigger is manual or deploy and that every node id is a node id, listed once (S77 R12).
func (request ProbeRequest) Validate() error {
	if request.Trigger != deploymodels.LiveProbeTriggerManual && request.Trigger != deploymodels.LiveProbeTriggerDeploy {
		return sharederrors.NewErrInvalidInput("trigger", "must be manual or deploy")
	}
	seenNodeIDs := map[string]bool{}
	for _, nodeID := range request.NodeIDs {
		if !probeNodeIDPattern.MatchString(nodeID) {
			return sharederrors.NewErrInvalidInput("node", fmt.Sprintf("%q must match ^[a-z][a-z0-9_]*$", nodeID))
		}
		if seenNodeIDs[nodeID] {
			return sharederrors.NewErrInvalidInput("node", fmt.Sprintf("%q is listed more than once", nodeID))
		}
		seenNodeIDs[nodeID] = true
	}
	return nil
}
