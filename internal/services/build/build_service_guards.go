package build

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/types"
)

// errBuilderRunAborted is the cause of ErrBuildCancelled when the core reports an aborted builder run.
var errBuilderRunAborted = errors.New("the builder run was aborted")

// guardBuildSettings refuses a project folder that is not absolute and a missing random source (R01).
func (service *buildService) guardBuildSettings() error {
	if !filepath.IsAbs(service.settings.ProjectDirectory) {
		return builderrors.NewErrBuildMisconfigured("ProjectDirectory", "must be an absolute path")
	}
	if service.settings.RandomSource == nil {
		return builderrors.NewErrBuildMisconfigured("RandomSource", "must be set")
	}
	return nil
}

// bodyPathWriter lists the body and prompt paths of a node that a builder may write.
type bodyPathWriter interface {
	PathsFor(node designmodels.SpecNode) ([]string, error)
}

// guardBuilderMayWriteEveryBody refuses the build when the allowlist misses a body or prompt path it would write (R04).
func guardBuilderMayWriteEveryBody(writer bodyPathWriter, spec *designmodels.WorkflowSpec) error {
	for _, node := range spec.Nodes {
		if node.Block != "" || !NodeKindHasBody(node.Kind) {
			continue
		}
		if _, err := writer.PathsFor(node); err != nil {
			return err
		}
	}
	return nil
}

// ReadOnlyBuilderTools keeps only the profile's Read, Glob and Grep tools, in profile order (D03): the builder
// answers with JSON and Forge writes the files, so it never gets a write tool.
func ReadOnlyBuilderTools(profileTools []string) []string {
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
func guardBuilderRunFinished(ctx context.Context, nodeID string, runResult types.AgentRunResult, runError error) error {
	if runError != nil {
		return builderCallError(ctx, nodeID, runError)
	}
	switch runResult.StopReason {
	case coreadapters.StopReasonCompleted:
		return nil
	case coreadapters.StopReasonMaxTurns:
		return builderrors.NewErrBuilderTurnLimit(nodeID)
	case coreadapters.StopReasonBudget:
		return builderrors.NewErrBuilderBudgetExhausted(nodeID)
	case coreadapters.StopReasonAborted:
		return builderrors.NewErrBuildCancelled(errBuilderRunAborted)
	}
	// An error stop, or a stop reason Forge does not know: fail closed and write nothing.
	return builderrors.NewErrBuilderFailed(nodeID, errors.New("the run stopped with reason "+strconv.Quote(runResult.StopReason)))
}

// builderCallError maps an error from CoreAdapter.Run: a done context is a cancel, a typed error keeps its exit
// code, and any other error is ErrBuilderFailed.
func builderCallError(ctx context.Context, nodeID string, runError error) error {
	if ctx.Err() != nil {
		return builderrors.NewErrBuildCancelled(ctx.Err())
	}
	var exitCoder types.ExitCoder
	if errors.As(runError, &exitCoder) {
		return runError
	}
	return builderrors.NewErrBuilderFailed(nodeID, runError)
}

// layerForOneNode returns the layer when it holds exactly the node asked for; otherwise an error_infra layer that
// says so (R18, E16).
func layerForOneNode(nodeID string, layer verifymodels.LayerResult) verifymodels.LayerResult {
	if len(layer.Nodes) == 1 && layer.Nodes[0].ID == nodeID {
		return layer
	}
	return verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusErrorInfra,
		Nodes:  []verifymodels.NodeResult{{ID: nodeID, Status: sharedmodels.CheckStatusErrorInfra}},
		Notes:  []string{"the L1 result does not hold exactly node " + nodeID},
	}
}

// l1StopFor decides what a node's L1 layer means for the build (R19, R20): pass and warn go on (nil error);
// fail, unknown and skipped stop and block the phase with the returned reason; error_infra (and any other status)
// stops without a block, so a retry can run.
func l1StopFor(nodeID string, layer verifymodels.LayerResult) (string, error) {
	nodeResult := layer.Nodes[0]
	switch nodeResult.Status {
	case sharedmodels.CheckStatusPass, sharedmodels.CheckStatusWarn:
		return "", nil
	case sharedmodels.CheckStatusFail:
		failure := firstL1Failure(nodeResult)
		return "node " + nodeID + " failed L1: " + failure.Assertion, builderrors.NewErrBuildNodeFailed(nodeID, failure.Assertion, failure.Message)
	case sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusSkipped:
		reason := firstL1Note(layer)
		return reason, builderrors.NewErrBuildInconclusive(nodeID, reason)
	default:
		return "", builderrors.NewErrBuildInfrastructure(nodeID, infrastructureReason(layer))
	}
}

// firstL1Failure is the node's first failure, or a stand-in when the runner reported none.
func firstL1Failure(nodeResult verifymodels.NodeResult) sharedmodels.CheckFailure {
	if len(nodeResult.Failures) > 0 {
		return nodeResult.Failures[0]
	}
	return sharedmodels.CheckFailure{Assertion: "L1 tests", Message: "failed without a reported assertion", NodeID: nodeResult.ID}
}

// infrastructureReason is why the tests could not finish: the node's first failure, else the layer's first note. The
// first note is often only the version of node.
func infrastructureReason(layer verifymodels.LayerResult) string {
	failures := layer.Nodes[0].Failures
	if len(failures) > 0 {
		return failures[0].Assertion + ": " + failures[0].Message
	}
	return firstL1Note(layer)
}

// firstL1Note is the layer's first note, else the node's first failure, else the bare status.
func firstL1Note(layer verifymodels.LayerResult) string {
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
	switch sharederrors.ExitCodeFor(err) {
	case sharederrors.ExitCodeSuccess:
		return buildmodels.BuildStatusBuilt
	case sharederrors.ExitCodeCheckFailed:
		return buildmodels.BuildStatusFailed
	case sharederrors.ExitCodeBlocked:
		return buildmodels.BuildStatusBlocked
	case sharederrors.ExitCodeCancelled:
		return buildmodels.BuildStatusCancelled
	}
	return buildmodels.BuildStatusError
}
