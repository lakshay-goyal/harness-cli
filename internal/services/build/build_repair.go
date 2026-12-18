package build

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// repairUntilL1Passed diagnoses a failing node, repairs the right part, and tests again. It stops at pass/warn,
// at the hard repair caps, when the same failure returns unchanged, or when the cause is not the builder's.
func (service *buildService) repairUntilL1Passed(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult, result *buildmodels.BuildResult) error {
	lastSignature := ""
	var lastDiagnosis *FailureDiagnosis
	for {
		if refreshed, found := findSpecNode(run.spec, node.ID); found {
			node = refreshed
		}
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
			return attachOptionalDiagnosis(service.stopUnlessL1Passed(node.ID, layer), lastDiagnosis)
		}
		if !service.repairAllowedForRun(run, node.ID) && !service.canEscalateToStronger(ctx, run, node, layer) {
			service.logger.Info("repair loop stops at its hard limit", "node_id", node.ID,
				"node_repairs", run.repairsByNode[node.ID], "build_repairs", run.repairsTotal)
			return attachOptionalDiagnosis(service.stopUnlessL1Passed(node.ID, layer), lastDiagnosis)
		}
		input := service.failureInputForNode(run, node, nodeResult.Failures)
		diagnosis := DiagnoseFailure(ctx, input, service.causeChooser)
		result.Failure = &diagnosis
		copiedDiagnosis := diagnosis
		lastDiagnosis = &copiedDiagnosis
		service.logger.Info("diagnosed node failure", "node_id", node.ID, "cause", diagnosis.Cause,
			"evidence", diagnosis.Evidence, "fix", diagnosis.Fix)
		nextLayer, stopErr := service.applyDiagnosis(ctx, run, node, record, layer, diagnosis, result)
		if stopErr != nil {
			result.Failure = &diagnosis
			return attachDiagnosis(stopErr, diagnosis)
		}
		if nextLayer == nil {
			return nil
		}
		recordL1Result(record, *nextLayer)
		lastSignature = signature
		layer = *nextLayer
		if layer.Nodes[0].Status == sharedmodels.CheckStatusFail {
			run.failedRepairsByNode[node.ID]++
		}
	}
}

// attachOptionalDiagnosis attaches the latest diagnosis when one exists.
func attachOptionalDiagnosis(err error, diagnosis *FailureDiagnosis) error {
	if diagnosis == nil {
		return err
	}
	return attachDiagnosis(err, *diagnosis)
}

// attachDiagnosis puts step, cause, evidence and fix into the returned node failure error.
func attachDiagnosis(err error, diagnosis FailureDiagnosis) error {
	var nodeFailed *builderrors.ErrBuildNodeFailed
	if errors.As(err, &nodeFailed) && nodeFailed.Diagnosis == nil {
		nodeFailed.Diagnosis = &builderrors.FailureDiagnosis{Cause: diagnosis.Cause, NodeID: diagnosis.NodeID, Evidence: diagnosis.Evidence, Fix: diagnosis.Fix}
		return nodeFailed
	}
	return err
}

// findSpecNode returns a node by id from a spec.
func findSpecNode(spec *designmodels.WorkflowSpec, nodeID string) (designmodels.SpecNode, bool) {
	if spec == nil {
		return designmodels.SpecNode{}, false
	}
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return node, true
		}
	}
	return designmodels.SpecNode{}, false
}

// failureInputForNode builds real evidence for the cause table: schemas, example, stub/test and missing_input.
func (service *buildService) failureInputForNode(run *buildRun, node designmodels.SpecNode, failures []sharedmodels.CheckFailure) FailureInput {
	input := FailureInput{NodeID: node.ID, Failures: failures}
	sampleInput, _ := sampleInputAndOutput(node, run.spec)
	if encoded, err := json.Marshal(sampleInput); err == nil {
		input.ExampleRaw = encoded
	}
	boundSchemas := BoundInputSchemas(node, run.spec)
	properties := map[string]designmodels.JSONSchemaSubset{}
	for inputName, raw := range boundSchemas {
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var schema designmodels.JSONSchemaSubset
		if json.Unmarshal(raw, &schema) == nil {
			properties[inputName] = schema
		}
	}
	if len(properties) > 0 {
		input.ExampleSchema = &designmodels.JSONSchemaSubset{Type: "object", Properties: properties}
	}
	text := loweredFailureText(input)
	if strings.Contains(text, "missing_input") {
		field := missingInputField(input)
		input.MissingInput = field
		if field != "" {
			requires := sourceSchemaRequiresField(run.spec, node, field)
			input.SourceSchemaRequiresField = &requires
		}
	}
	if strings.Contains(text, "with the stub step") || strings.Contains(text, "stub step:") {
		input.StubFailed = true
	}
	if isTestInputText(text) {
		input.TestInputInvalid = true
	}
	return input
}

// missingInputField reads the field name after "missing_input" from failure text, or "".
func missingInputField(input FailureInput) string {
	parts := []string{input.Text}
	for _, failure := range input.Failures {
		parts = append(parts, failure.Assertion, failure.Message)
	}
	for _, part := range parts {
		lowered := strings.ToLower(part)
		index := strings.Index(lowered, "missing_input")
		if index < 0 {
			continue
		}
		rest := strings.TrimSpace(part[index+len("missing_input"):])
		rest = strings.TrimLeft(rest, ": ")
		fields := strings.Fields(rest)
		if len(fields) > 0 {
			return strings.Trim(fields[0], "\"'`,.;")
		}
	}
	return ""
}

// sourceSchemaRequiresField says whether the producer schema of the field requires it.
func sourceSchemaRequiresField(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, field string) bool {
	if spec == nil {
		return false
	}
	binding, found := node.In[field]
	if !found {
		return false
	}
	producer, path, ok := ParseOutputBinding(binding)
	if !ok {
		return false
	}
	producerNode, found := findSpecNode(spec, producer)
	if !found || producerNode.Out.Schema == "" {
		return false
	}
	schema, found := spec.Schemas[producerNode.Out.Schema]
	if !found {
		return false
	}
	item := field
	if len(path) > 0 {
		item = path[0]
	}
	for _, required := range schema.Required {
		if required == item {
			return true
		}
	}
	return false
}

// applyDiagnosis performs the repair for one diagnosis and reruns the tests. A nil layer with nil error means
// the failure was repaired without rerunning tests; a non-nil error stops the build.
func (service *buildService) applyDiagnosis(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult, diagnosis FailureDiagnosis, result *buildmodels.BuildResult) (*verifymodels.LayerResult, error) {
	switch diagnosis.Cause {
	case CauseTest:
		if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
			return nil, err
		}
		costBefore := record.CostUSD
		if err := service.regenerateNodeTests(run); err != nil {
			return nil, err
		}
		service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
		return service.retestNode(ctx, run, node)
	case CauseSpec:
		if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
			return nil, err
		}
		costBefore := record.CostUSD
		if err := service.repairSpecForFailure(ctx, node, diagnosis); err != nil {
			return nil, err
		}
		if err := service.reloadSpecAndRegenerateTests(run, node.ID); err != nil {
			return nil, err
		}
		service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
		return service.retestNode(ctx, run, node)
	case CauseTemplate:
		return nil, builderrors.NewErrBuildForgeBug(node.ID, diagnosis.Evidence)
	case CauseEnvironment:
		if DiagnosisAllowsEnvironmentRetry(diagnosis) && !run.environmentRetried[node.ID] {
			if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
				return nil, err
			}
			run.environmentRetried[node.ID] = true
			service.emitRepair(run, node.ID, diagnosis, 0)
			return service.retestNode(ctx, run, node)
		}
		return nil, service.stopUnlessL1Passed(node.ID, layer)
	case CauseCode:
		if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
			return nil, err
		}
		costBefore := record.CostUSD
		if err := service.repairBodyFromBuilder(ctx, run, node, layer.Nodes[0].Failures, diagnosis, record); err != nil {
			return nil, err
		}
		service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
		return service.retestNode(ctx, run, node)
	default:
		return nil, service.stopUnlessL1Passed(node.ID, layer)
	}
}

// beginRepair checks the hard caps and counts one repair attempt.
func (service *buildService) beginRepair(run *buildRun, nodeID string, diagnosis FailureDiagnosis) error {
	if !service.repairAllowedForRun(run, nodeID) {
		return builderrors.NewErrBuildInconclusive(nodeID, "repair limit reached before a "+diagnosis.Cause+" repair")
	}
	service.countRepair(run, nodeID)
	return nil
}

// repairAllowedForRun enforces the hard caps; one extra escalation try is allowed only after two failed repairs
// when the stronger model was explicitly allowed with a recorded yes.
func (service *buildService) repairAllowedForRun(run *buildRun, nodeID string) bool {
	if RepairAllowed(run.repairsByNode[nodeID], run.repairsTotal) {
		return true
	}
	return run.strongerForNode[nodeID] && run.repairsByNode[nodeID] == MaxRepairsPerStep && run.repairsTotal < MaxRepairsPerBuild
}

// canEscalateToStronger asks the person after two failed repairs and returns true only with an allowed stronger model.
func (service *buildService) canEscalateToStronger(ctx context.Context, run *buildRun, node designmodels.SpecNode, layer verifymodels.LayerResult) bool {
	if run.repairsByNode[node.ID] < MaxRepairsPerStep || run.strongerForNode[node.ID] {
		return false
	}
	if service.configService == nil {
		return false
	}
	config, err := service.configService.LoadConfig()
	if err != nil || config == nil {
		return false
	}
	table, err := shared.LoadBenchPassTable(service.projectFileStore)
	if err != nil || shared.StrongerModelSuggestion(config, table) == "" {
		return false
	}
	headless := true
	prompter := shared.PrompterFromContext(ctx)
	if prompter == nil {
		prompter = service.repairPrompter
	}
	if prompteradapters.AsksPerson(prompter) {
		headless = false
		if shared.StrongerModelAllowed(config, false, os.Getenv) {
			run.strongerForNode[node.ID] = true
			return true
		}
		suggestion := shared.StrongerModelSuggestion(config, table)
		question := sharedmodels.Question{
			ID: "build.stronger_model", Kind: sharedmodels.QuestionKindConfirm,
			Text:    "Two repairs failed for node " + node.ID + ". Use the stronger model " + suggestion + " for one more try?",
			Why:     "The stronger model is only used after two failed repairs and only when a model passed the bench.",
			Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerNo,
		}
		answer, askErr := prompter.Ask(question)
		if askErr != nil || len(answer.Values) == 0 || !strings.EqualFold(strings.TrimSpace(answer.Values[0]), sharedmodels.ConfirmAnswerYes) {
			return false
		}
		if recordErr := service.configService.RecordDecision(sharedmodels.ConfigDecision{
			ID: shared.StrongerModelDecisionID, Slot: "confirm", Values: []string{sharedmodels.ConfirmAnswerYes}, Question: question.Text,
		}); recordErr != nil {
			service.logger.Warn("recording the stronger model yes failed", "error", recordErr)
			return false
		}
		run.strongerForNode[node.ID] = true
		return true
	}
	if !shared.StrongerModelAllowed(config, headless, os.Getenv) {
		return false
	}
	run.strongerForNode[node.ID] = true
	return true
}

// repairModelFor picks the model for a repair: base unless the stronger model is escalated for this node.
func (service *buildService) repairModelFor(run *buildRun, nodeID string) string {
	base := run.profile.Model
	if nodeID != "" && run.strongerForNode[nodeID] && service.configService != nil {
		if config, err := service.configService.LoadConfig(); err == nil && config != nil {
			if stronger := shared.RepairModel(base, config, shared.StrongerModelAfterFailedRepairs, true, os.Getenv); stronger != base {
				return stronger
			}
			if stronger := shared.RepairModel(base, config, shared.StrongerModelAfterFailedRepairs, false, os.Getenv); stronger != base {
				return stronger
			}
		}
	}
	return base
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

// emitRepair sends one repair event with the cause, node and the repair's known cost.
func (service *buildService) emitRepair(run *buildRun, nodeID string, diagnosis FailureDiagnosis, costUSD float64) {
	runID := ""
	if service.eventRunID != nil {
		runID = service.eventRunID()
	}
	cause := diagnosis.Cause + " " + nodeID + ": " + diagnosis.Evidence
	var cost *float64
	if costUSD > 0 {
		copied := costUSD
		cost = &copied
	}
	eventadapters.EmitRepairWithCost(service.eventSink, runID, cause, run.repairsByNode[nodeID], cost)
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
	prompter := shared.PrompterFromContext(ctx)
	if prompter == nil {
		prompter = service.repairPrompter
	}
	outcome, err := service.specRepairService.RepairSpec(ctx, types.SpecRepairRequest{
		Reason: "build diagnosis: " + diagnosis.Evidence, PatchJSON: patch,
	}, prompter)
	if err != nil {
		service.logger.Error("spec repair failed", "node_id", node.ID, "error", err)
		return err
	}
	if !outcome.Applied {
		return builderrors.NewErrBuildNodeFailed(node.ID, "spec repair needs your yes", outcome.Suggestion)
	}
	return nil
}

// reloadSpecAndRegenerateTests reloads the edited spec and regenerates tests before retesting a spec repair.
func (service *buildService) reloadSpecAndRegenerateTests(run *buildRun, nodeID string) error {
	reloaded, err := service.specService.GetSpec(buildSpecPathForDefault)
	if err != nil {
		service.logger.Error("reloading the spec after repair failed", "node_id", nodeID, "error", err)
		return err
	}
	if reloaded != nil {
		run.spec = reloaded
	}
	if err := service.regenerateNodeTests(run); err != nil {
		return err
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

// sampleInputJSON returns the real sample input for problem verification.
func sampleInputJSON(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) json.RawMessage {
	input, _ := sampleInputAndOutput(node, spec)
	encoded, err := json.Marshal(input)
	if err != nil {
		return json.RawMessage("null")
	}
	return encoded
}

// diagnoseVerifiedProblems starts a diagnosis before tests when the builder reported a verified problem hint.
func (service *buildService) diagnoseVerifiedProblems(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	verified := VerifyNodeProblems(record.Problems, node, run.spec, service.projectFileStore, sampleInputJSON(node, run.spec))
	if len(verified) == 0 {
		return nil
	}
	return service.applyVerifiedProblem(ctx, run, node, record, result, verified[0], nil)
}

// applyVerifiedProblem diagnoses one verified hint before tests. repairPython is set on the Python path.
func (service *buildService) applyVerifiedProblem(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult, verified VerifiedNodeProblem, pythonRepair func(context.Context, *buildRun, designmodels.SpecNode, string, []sharedmodels.CheckFailure, *buildmodels.NodeBuildRecord) error) error {
	diagnosis := DiagnoseFailure(ctx, VerifiedProblemCause(verified, node.ID), service.causeChooser)
	result.Failure = &diagnosis
	service.logger.Info("diagnosing a builder-reported problem before tests", "node_id", node.ID, "kind", verified.Kind,
		"cause", diagnosis.Cause, "evidence", diagnosis.Evidence, "fix", diagnosis.Fix)
	failure := []sharedmodels.CheckFailure{{Assertion: verified.Kind, Message: verified.Detail, NodeID: node.ID}}
	switch diagnosis.Cause {
	case CauseTest:
		if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
			return err
		}
		costBefore := record.CostUSD
		if err := service.regenerateNodeTests(run); err != nil {
			return err
		}
		service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
		return nil
	case CauseSpec:
		if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
			return err
		}
		costBefore := record.CostUSD
		if err := service.repairSpecForFailure(ctx, node, diagnosis); err != nil {
			return err
		}
		if err := service.reloadSpecAndRegenerateTests(run, node.ID); err != nil {
			return err
		}
		service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
		return nil
	case CauseCode:
		if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
			return err
		}
		costBefore := record.CostUSD
		var repairErr error
		if pythonRepair != nil {
			repairErr = pythonRepair(ctx, run, node, diagnosis.Fix, failure, record)
		} else {
			repairErr = service.repairBodyFromBuilder(ctx, run, node, failure, diagnosis, record)
		}
		if repairErr != nil {
			return repairErr
		}
		service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
		return nil
	case CauseTemplate:
		return builderrors.NewErrBuildForgeBug(node.ID, diagnosis.Evidence)
	default:
		return builderrors.NewErrBuildNodeFailed(node.ID, verified.Kind, verified.Detail)
	}
}
