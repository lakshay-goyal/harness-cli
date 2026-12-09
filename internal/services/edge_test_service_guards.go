package services

import (
	"context"
	"errors"

	"harness_cli/internal/models"
)

// guardEdgeContextIsNotDone returns the context's own error, unchanged, when the run was cancelled.
func guardEdgeContextIsNotDone(ctx context.Context) error {
	return ctx.Err()
}

// guardEdgeIsTestable says whether an edge passed the static check and has data to feed (status pass or warn).
func guardEdgeIsTestable(compatibility EdgeCompatibility) bool {
	if !compatibility.DataEdge {
		return false
	}
	return compatibility.Status == models.CheckStatusPass || compatibility.Status == models.CheckStatusWarn
}

// guardEdgeNodeIDIsSafe checks a node id against S05's nodeIDPattern, so it is safe inside a file path.
func guardEdgeNodeIDIsSafe(nodeID string) error {
	if !nodeIDPattern.MatchString(nodeID) {
		return errors.New("the node id must match " + nodeIDPattern.String())
	}
	return nil
}
