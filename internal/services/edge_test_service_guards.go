package services

import (
	"context"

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
