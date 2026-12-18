package build

import (
	"context"
	"encoding/json"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/types"
)

// repairUntilL1Passed diagnoses a failing node, repairs the right part, and tests again. It stops at pass/warn,
// at the hard repair caps, when the same failure returns unchanged, or when the cause is not the builder's.
func (service *buildService) repairUntilL1Passed(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult, result *buildmodels.BuildResult) error {
	lastSignature := ""
	for {
		nodeResult := layer.Nodes[0]
		if nodeResult.Status == sharedmodels.CheckStatusPass || nodeResult.Status == sharedmodels.CheckStatusWarn {
			return nil
		}
		if nodeResult.Status != sharedmodels.CheckStatusFail {
			return service.stopUnlessL1Passed(node.ID, layer)
		}
		failure := firstL1Failure(nodeResult)
		signature := failure.Assertion + "\x00" + failure.Message
		if signature == lastSignature && run.repairsByNode[node.ID] > 0 {
			service.logger.Info("repair loop stops: the same failure returned unchanged", "node_id", node.ID)
			return service.stopUnlessL1Passed(node.ID, layer)
		}
		if !RepairAllowed(run.repairsByNode[node.ID], run.repairsTotal) {
			service.logger.Info("repair loop stops at its hard limit", "node_id", node.ID,
				"node_repairs", run.repairsByNode[node.ID], "build_repairs", run.repairsTotal)
			return service.stopUnlessL1Passed(node.ID, layer)
		}
		diagnosis := DiagnoseFailure(ctx, failureInputFromNodeFailures(node.ID, nodeResult.Failures), service.causeChooser)
		result.Failure = &diagnosis
		service.logger.Info("diagnosed node failure", "node_id", node.ID, "cause", diagnosis.Cause,
			"evidence", diagnosis.Evidence, "fix", diagnosis.Fix)
		nextLayer, stopErr := service.applyDiagnosis(ctx, run, node, record, layer, diagnosis, result)
		if stopErr != nil {
			return stopErr
		}
		if nextLayer == nil {
			return nil
		}
		recordL1Result(record, *nextLayer)
		lastSignature = signature
		layer = *nextLayer
	}
}

// failureInputFromNodeFailures builds the diagnosis input of one node's failures and infers missing_input.
func failureInputFromNodeFailures(nodeID string, failures []sharedmodels.CheckFailure) FailureInput {
	input := FailureInput{NodeID: nodeID, Failures: failures}
	text := loweredFailureText(input)
	if strings.Contains(text, "missing_input") {
		input.MissingInput = "missing_input"
		// The source schema does not require the field unless the failure proves otherwise.
		requires := false
		input.SourceSchemaRequiresField = &requires
	}
	return input
}

// applyDiagnosis performs the repair for one diagnosis and reruns the tests. A nil layer with nil error means
// the failure was repaired without rerunning tests; a non-nil error stops the build.
func (service *buildService) applyDiagnosis(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult, diagnosis FailureDiagnosis, result *buildmodels.BuildResult) (*verifymodels.LayerResult, error) {
	switch diagnosis.Cause {
	case CauseTest:
		if err := service.regenerateNodeTests(run); err != nil {
			return nil, err
		}
		service.countRepair(run, node.ID)
		return service.retestNode(ctx, run, node)
	case CauseSpec:
		if err := service.repairSpecForFailure(ctx, node, diagnosis); err != nil {
			return nil, err
		}
		service.countRepair(run, node.ID)
		return service.retestNode(ctx, run, node)
	case CauseTemplate:
		return nil, builderrors.NewErrBuildForgeBug(node.ID, diagnosis.Evidence)
	case CauseEnvironment:
		if DiagnosisAllowsEnvironmentRetry(diagnosis) && !run.environmentRetried[node.ID] {
			run.environmentRetried[node.ID] = true
			return service.retestNode(ctx, run, node)
		}
		return nil, service.stopUnlessL1Passed(node.ID, layer)
	case CauseCode:
		if !RepairAllowed(run.repairsByNode[node.ID], run.repairsTotal) {
			return nil, service.stopUnlessL1Passed(node.ID, layer)
		}
		service.countRepair(run, node.ID)
		service.emitRepair(run, node.ID, diagnosis)
		if err := service.repairBodyFromBuilder(ctx, run, node, layer.Nodes[0].Failures, diagnosis, record); err != nil {
			return nil, err
		}
		return service.retestNode(ctx, run, node)
	default:
		return nil, service.stopUnlessL1Passed(node.ID, layer)
	}
}

// retestNode runs the node's L1 tests again after a repair.
func (service *buildService) retestNode(ctx context.Context, run *buildRun, node designmodels.SpecNode) (*verifymodels.LayerResult, error) {
	layer, err := service.runNodeL1(ctx, run, node.ID)
	if err != nil {
		return nil, err
	}
	return &layer, nil
}

// countRepair adds one repair to the node and build counters.
func (service *buildService) countRepair(run *buildRun, nodeID string) {
	run.repairsByNode[nodeID]++
	run.repairsTotal++
}

// emitRepair sends one repair event with the cause and node (the builder's cost goes on its model_call event).
func (service *buildService) emitRepair(run *buildRun, nodeID string, diagnosis FailureDiagnosis) {
	runID := ""
	if service.eventRunID != nil {
		runID = service.eventRunID()
	}
	cause := diagnosis.Cause + " " + nodeID + ": " + diagnosis.Evidence
	eventadapters.EmitRepair(service.eventSink, runID, cause, run.repairsByNode[nodeID])
}

// regenerateNodeTests writes the node tests and example fixtures again without calling the builder.
func (service *buildService) regenerateNodeTests(run *buildRun) error {
	if service.testGenerationService == nil {
		return nil
	}
	_, err := service.generateBuildNodeTests(run.spec, run.testFileStore)
	if err != nil {
		service.logger.Error("regenerating node tests failed", "error", err)
		return err
	}
	return nil
}

// repairSpecForFailure asks repair_spec for a small patch. A signed promise change needs the person's yes.
func (service *buildService) repairSpecForFailure(ctx context.Context, node designmodels.SpecNode, diagnosis FailureDiagnosis) error {
	if service.specRepairService == nil {
		return builderrors.NewErrBuildNodeFailed(node.ID, "spec repair", diagnosis.Fix)
	}
	patch := specRepairPatchForNode(node, diagnosis)
	outcome, err := service.specRepairService.RepairSpec(ctx, types.SpecRepairRequest{
		Reason: "build diagnosis: " + diagnosis.Evidence, PatchJSON: patch,
	}, service.repairPrompter)
	if err != nil {
		service.logger.Error("spec repair failed", "node_id", node.ID, "error", err)
		return err
	}
	if !outcome.Applied {
		return builderrors.NewErrBuildNodeFailed(node.ID, "spec repair needs your yes", outcome.Suggestion)
	}
	return nil
}

// specRepairPatchForNode builds the small repair_spec patch for a diagnosed spec failure.
func specRepairPatchForNode(node designmodels.SpecNode, diagnosis FailureDiagnosis) []byte {
	rules := append([]string{}, node.Rules...)
	rules = append(rules, "Handle the missing input as the source schema says: "+diagnosis.Fix)
	encoded, err := json.Marshal(map[string]any{"changes": []map[string]any{{
		"op": "set", "node": node.ID, "field": "rules", "value": rules,
	}}})
	if err != nil {
		return []byte(`{"changes":[]}`)
	}
	return encoded
}

// repairBodyFromBuilder asks the builder for a repaired body with the failures and diagnosis quoted.
func (service *buildService) repairBodyFromBuilder(ctx context.Context, run *buildRun, node designmodels.SpecNode, failures []sharedmodels.CheckFailure, diagnosis FailureDiagnosis, record *buildmodels.NodeBuildRecord) error {
	nodeHash := NodeSpecHash(run.spec, node)
	currentBody, _, err := run.writer.CurrentBody(node.ID, nodeHash)
	if err != nil {
		return err
	}
	currentPrompt, err := CurrentPromptOf(run.writer, node)
	if err != nil {
		return err
	}
	allowedPaths, err := run.writer.PathsFor(node)
	if err != nil {
		return err
	}
	promptInput := types.NodePromptInput{
		Node: node, Spec: run.spec, Intent: run.intent,
		CurrentBody: currentBody, CurrentPrompt: currentPrompt,
		EarlierFailures: failures, AnswerProblem: diagnosis.Fix, Repair: true,
	}
	output, err := service.askBuilderForBody(ctx, run, promptInput, allowedPaths, record)
	if err != nil {
		return err
	}
	record.Problems = output.Problems
	writtenPaths, err := run.writer.WriteNodeBody(node, output, nodeHash)
	if err != nil {
		service.logger.Error("writing a repaired node body failed", "node_id", node.ID, "error", err)
		return err
	}
	record.Files = append(record.Files, writtenPaths...)
	return nil
}

// diagnoseVerifiedProblems starts a diagnosis before tests when the builder reported a verified problem hint.
func (service *buildService) diagnoseVerifiedProblems(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	verified := VerifyNodeProblems(record.Problems, node, run.spec, service.projectFileStore, nil)
	if len(verified) == 0 {
		return nil
	}
	diagnosis := DiagnoseFailure(ctx, VerifiedProblemCause(verified[0], node.ID), service.causeChooser)
	result.Failure = &diagnosis
	service.logger.Info("diagnosing a builder-reported problem before tests", "node_id", node.ID, "kind", verified[0].Kind,
		"cause", diagnosis.Cause, "evidence", diagnosis.Evidence)
	switch diagnosis.Cause {
	case CauseTest:
		service.countRepair(run, node.ID)
		return service.regenerateNodeTests(run)
	case CauseCode:
		if !RepairAllowed(run.repairsByNode[node.ID], run.repairsTotal) {
			return builderrors.NewErrBuildNodeFailed(node.ID, "verified problem", verified[0].Detail)
		}
		service.countRepair(run, node.ID)
		service.emitRepair(run, node.ID, diagnosis)
		return service.repairBodyFromBuilder(ctx, run, node, []sharedmodels.CheckFailure{{Assertion: verified[0].Kind, Message: verified[0].Detail, NodeID: node.ID}}, diagnosis, record)
	case CauseSpec:
		return service.repairSpecForFailure(ctx, node, diagnosis)
	case CauseTemplate:
		return builderrors.NewErrBuildForgeBug(node.ID, diagnosis.Evidence)
	default:
		return builderrors.NewErrBuildNodeFailed(node.ID, verified[0].Kind, verified[0].Detail)
	}
}
