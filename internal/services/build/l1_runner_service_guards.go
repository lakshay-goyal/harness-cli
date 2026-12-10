package build

import (
	"context"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
)

// nodeIDField is the field name used in invalid-input errors about node ids.
const nodeIDField = "node"

// guardContextIsNotDone returns the context's own error when the run was cancelled or timed out.
func guardContextIsNotDone(ctx context.Context) error {
	return ctx.Err()
}

// guardNodeIDsAreNotBlank rejects an id that is empty after trimming.
func guardNodeIDsAreNotBlank(nodeIDs []string) error {
	for _, nodeID := range nodeIDs {
		if strings.TrimSpace(nodeID) == "" {
			return sharederrors.NewErrInvalidInput(nodeIDField, "node id is blank")
		}
	}
	return nil
}

// guardNodeIDsExistInSpec rejects the first id (in the order given) that is not a node of the spec.
func guardNodeIDsExistInSpec(spec *designmodels.WorkflowSpec, nodeIDs []string) error {
	for _, nodeID := range nodeIDs {
		trimmedID := strings.TrimSpace(nodeID)
		if !SpecHasNode(spec, trimmedID) {
			return sharederrors.NewErrInvalidInput(nodeIDField, `unknown node "`+trimmedID+`"`)
		}
	}
	return nil
}

// SpecHasNode reports whether the spec has a node with this id.
func SpecHasNode(spec *designmodels.WorkflowSpec, nodeID string) bool {
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return true
		}
	}
	return false
}
