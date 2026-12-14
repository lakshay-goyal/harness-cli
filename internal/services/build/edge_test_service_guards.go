package build

import (
	"context"
	"errors"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/types"
)

// guardEdgeContextIsNotDone returns the context's own error, unchanged, when the run was cancelled.
func guardEdgeContextIsNotDone(ctx context.Context) error {
	return ctx.Err()
}

// guardEdgeIsTestable says whether an edge passed the static check and has data to feed (status pass or warn).
func guardEdgeIsTestable(compatibility types.EdgeCompatibility) bool {
	if !compatibility.DataEdge {
		return false
	}
	return compatibility.Status == sharedmodels.CheckStatusPass || compatibility.Status == sharedmodels.CheckStatusWarn
}

// guardEdgeNodeIDIsSafe checks a node id against S05's design.NodeIDPattern, so it is safe inside a file path.
func guardEdgeNodeIDIsSafe(nodeID string) error {
	if !design.NodeIDPattern.MatchString(nodeID) {
		return errors.New("the node id must match " + design.NodeIDPattern.String())
	}
	return nil
}
