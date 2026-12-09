package services

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// errBuilderRunAborted is the cause of ErrBuildCancelled when the core reports an aborted builder run.
var errBuilderRunAborted = errors.New("the builder run was aborted")

// guardBuildSettings refuses a project folder that is not absolute and a missing random source (R01).
func (service *buildService) guardBuildSettings() error {
	if !filepath.IsAbs(service.settings.ProjectDirectory) {
		return apperrors.NewErrBuildMisconfigured("ProjectDirectory", "must be an absolute path")
	}
	if service.settings.RandomSource == nil {
		return apperrors.NewErrBuildMisconfigured("RandomSource", "must be set")
	}
	return nil
}

// guardBuilderMayWriteEveryBody refuses the build when the allowlist misses a body or prompt path it would write (R04).
func guardBuilderMayWriteEveryBody(writer *NodeBodyWriter, spec *models.WorkflowSpec) error {
	for _, node := range spec.Nodes {
		if !NodeKindHasBody(node.Kind) {
			continue
		}
		if _, err := writer.PathsFor(node); err != nil {
			return err
		}
	}
	return nil
}

// readOnlyBuilderTools keeps only the profile's Read, Glob and Grep tools, in profile order (D03): the builder
// answers with JSON and Forge writes the files, so it never gets a write tool.
func readOnlyBuilderTools(profileTools []string) []string {
	readOnlyTools := []string{}
	for _, tool := range profileTools {
		if tool == "Read" || tool == "Glob" || tool == "Grep" {
			readOnlyTools = append(readOnlyTools, tool)
		}
	}
	return readOnlyTools
}

// guardBuilderRunFinished turns a builder run that did not complete into its typed error (R16, R17).
// The run's error is checked before its stop reason.
func guardBuilderRunFinished(ctx context.Context, nodeID string, runResult adapters.AgentRunResult, runError error) error {
	if runError != nil {
		return builderCallError(ctx, nodeID, runError)
	}
	switch runResult.StopReason {
	case adapters.StopReasonCompleted:
		return nil
	case adapters.StopReasonMaxTurns:
		return apperrors.NewErrBuilderTurnLimit(nodeID)
	case adapters.StopReasonBudget:
		return apperrors.NewErrBuilderBudgetExhausted(nodeID)
	case adapters.StopReasonAborted:
		return apperrors.NewErrBuildCancelled(errBuilderRunAborted)
	}
	// An error stop, or a stop reason Forge does not know: fail closed and write nothing.
	return apperrors.NewErrBuilderFailed(nodeID, errors.New("the run stopped with reason "+strconv.Quote(runResult.StopReason)))
}

// builderCallError maps an error from CoreAdapter.Run: a done context is a cancel, a typed error keeps its exit
// code, and any other error is ErrBuilderFailed.
func builderCallError(ctx context.Context, nodeID string, runError error) error {
	if ctx.Err() != nil {
		return apperrors.NewErrBuildCancelled(ctx.Err())
	}
	var exitCoder apperrors.ExitCoder
	if errors.As(runError, &exitCoder) {
		return runError
	}
	return apperrors.NewErrBuilderFailed(nodeID, runError)
}

// layerForOneNode returns the layer when it holds exactly the node asked for; otherwise an error_infra layer that
// says so (R18, E16).
func layerForOneNode(nodeID string, layer models.LayerResult) models.LayerResult {
	if len(layer.Nodes) == 1 && layer.Nodes[0].ID == nodeID {
		return layer
	}
	return models.LayerResult{
		Status: models.CheckStatusErrorInfra,
		Nodes:  []models.NodeResult{{ID: nodeID, Status: models.CheckStatusErrorInfra}},
		Notes:  []string{"the L1 result does not hold exactly node " + nodeID},
	}
}

// l1StopFor decides what a node's L1 layer means for the build (R19, R20): pass and warn go on (nil error);
// fail, unknown and skipped stop and block the phase with the returned reason; error_infra (and any other status)
// stops without a block, so a retry can run.
func l1StopFor(nodeID string, layer models.LayerResult) (string, error) {
	nodeResult := layer.Nodes[0]
	switch nodeResult.Status {
	case models.CheckStatusPass, models.CheckStatusWarn:
		return "", nil
	case models.CheckStatusFail:
		failure := firstL1Failure(nodeResult)
		return "node " + nodeID + " failed L1: " + failure.Assertion, apperrors.NewErrBuildNodeFailed(nodeID, failure.Assertion, failure.Message)
	case models.CheckStatusUnknown, models.CheckStatusSkipped:
		reason := firstL1Note(layer)
		return "node " + nodeID + " has no usable L1 result: " + reason, apperrors.NewErrBuildInconclusive(nodeID, reason)
	}
	return "", apperrors.NewErrBuildInfrastructure(nodeID, firstL1Note(layer))
}

// firstL1Failure is the node's first failure, or a stand-in when the runner reported none.
func firstL1Failure(nodeResult models.NodeResult) models.CheckFailure {
	if len(nodeResult.Failures) > 0 {
		return nodeResult.Failures[0]
	}
	return models.CheckFailure{Assertion: "L1 tests", Message: "failed without a reported assertion", NodeID: nodeResult.ID}
}

// firstL1Note is the layer's first note, else the node's first failure, else the bare status.
func firstL1Note(layer models.LayerResult) string {
	if len(layer.Notes) > 0 {
		return layer.Notes[0]
	}
	nodeResult := layer.Nodes[0]
	if len(nodeResult.Failures) > 0 {
		return nodeResult.Failures[0].Assertion + ": " + nodeResult.Failures[0].Message
	}
	return "L1 status " + string(nodeResult.Status)
}

// buildStatusFor is the result status for the error the build returns: none → built, 6 → failed,
// 7 → blocked, 10 → cancelled, any other → error.
func buildStatusFor(err error) string {
	switch apperrors.ExitCodeFor(err) {
	case apperrors.ExitCodeSuccess:
		return models.BuildStatusBuilt
	case apperrors.ExitCodeCheckFailed:
		return models.BuildStatusFailed
	case apperrors.ExitCodeBlocked:
		return models.BuildStatusBlocked
	case apperrors.ExitCodeCancelled:
		return models.BuildStatusCancelled
	}
	return models.BuildStatusError
}
