package verify

import (
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// verifyDependencyCheck is one dependency of the verify service and whether it was given.
type verifyDependencyCheck struct {
	name    string
	missing bool
}

// guardVerifyDependencies returns ErrVerifyMisconfigured naming the first missing dependency.
// Only HTMLWriter and AgentEvalRunner may be nil (R28, D15); a nil FrameworkChangeService is an error on first use.
func guardVerifyDependencies(dependencies types.VerifyDependencies) error {
	checks := []verifyDependencyCheck{
		{name: shared.DependencyNamePhaseService, missing: dependencies.PhaseService == nil},
		{name: shared.DependencyNameSpecService, missing: dependencies.SpecService == nil},
		{name: "IntentRepository", missing: dependencies.IntentRepository == nil},
		{name: "LintService", missing: dependencies.LintService == nil},
		{name: "CostService", missing: dependencies.CostService == nil},
		{name: "NodeTestService", missing: dependencies.NodeTestService == nil},
		{name: "LLMEvalService", missing: dependencies.LLMEvalService == nil},
		{name: "TrajectoryEvalService", missing: dependencies.TrajectoryEvalService == nil},
		{name: "EvalRepository", missing: dependencies.EvalRepository == nil},
		{name: "EventRepository", missing: dependencies.EventRepository == nil},
		{name: "EdgeTestService", missing: dependencies.EdgeTestService == nil},
		{name: "SimulationService", missing: dependencies.SimulationService == nil},
		{name: "HolisticJudgeService", missing: dependencies.HolisticJudgeService == nil},
		{name: "TraceabilityService", missing: dependencies.TraceabilityService == nil},
		{name: "ReportRepository", missing: dependencies.ReportRepository == nil},
		{name: "Clock", missing: dependencies.Clock == nil},
		{name: shared.DependencyNameLogger, missing: dependencies.Logger == nil},
	}
	for _, check := range checks {
		if check.missing {
			return verifyerrors.NewErrVerifyMisconfigured(check.name)
		}
	}
	return nil
}

// guardVerifyNodesExist returns ErrInvalidInput when --node or a scoped node id names no node of the spec (R04).
func guardVerifyNodesExist(spec *designmodels.WorkflowSpec, request requests.VerifyRequest) error {
	if request.NodeID != "" && !build.SpecHasNode(spec, request.NodeID) {
		return sharederrors.NewErrInvalidInput("node", "no node "+request.NodeID+" in spec.yaml")
	}
	for _, scopedNodeID := range request.ScopedNodeIDs {
		if !build.SpecHasNode(spec, scopedNodeID) {
			return sharederrors.NewErrInvalidInput("scoped_node_ids", "no node "+scopedNodeID+" in spec.yaml")
		}
	}
	return nil
}

// shouldVerifyLayerRun reports whether the ladder may still start a layer: it has not stopped, it did not take the
// fast path, and the layer is not above the top layer of the request.
func shouldVerifyLayerRun(run *verifyRun, layerName string) bool {
	if run.stopped || run.fastPath {
		return false
	}
	return verifyLayerIndex(layerName) <= verifyLayerIndex(run.topLayer)
}

// isMandatoryVerifyLayer reports whether a layer is mandatory before the fast-path decision: every layer up to the
// top one, except L2 when the spec has no data edge (D05), and except L1/L2 for n8n (checked by the n8n container).
func isMandatoryVerifyLayer(run *verifyRun, layerName string) bool {
	return shared.ContainsLayerName(mandatoryVerifyLayersForRun(run), layerName)
}

// mandatoryVerifyLayersForRun returns the mandatory layers of one run. For n8n the Node test-file layers L1 and L2
// are not checked here; the n8n container check and proof in L3 cover the product instead.
func mandatoryVerifyLayersForRun(run *verifyRun) []string {
	layers := MandatoryVerifyLayers(run.topLayer, run.fastPath, run.dataEdges)
	if run.runtime != shared.RuntimeN8n {
		return layers
	}
	filtered := []string{}
	for _, layerName := range layers {
		if layerName == verifymodels.LayerL1 || layerName == verifymodels.LayerL2 {
			continue
		}
		filtered = append(filtered, layerName)
	}
	return filtered
}

// shouldStopVerifyLadder reports whether a just-finished layer stops the ladder (R06): it is mandatory, it did not
// pass or warn, and a higher layer was asked for.
func shouldStopVerifyLadder(run *verifyRun, layerName string, layer verifymodels.LayerResult) bool {
	if run.stopped || !isMandatoryVerifyLayer(run, layerName) || LadderMayContinue(layer) {
		return false
	}
	return verifyLayerIndex(layerName) < verifyLayerIndex(run.topLayer)
}

// verifyLayerIndex is the position of a layer in the ladder, or -1 for a name the ladder does not have.
func verifyLayerIndex(layerName string) int {
	for index, ladderLayerName := range verifyLadderOrder {
		if ladderLayerName == layerName {
			return index
		}
	}
	return -1
}
