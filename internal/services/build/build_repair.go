package build

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"regexp"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/benchmodels"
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
		nextLayer, diagnosis, signature, done, stopErr := service.repairRound(ctx, run, node, record, layer, result, lastSignature, lastDiagnosis)
		if done {
			return stopErr
		}
		lastDiagnosis = diagnosis
		recordL1Result(record, *nextLayer)
		lastSignature = signature
		layer = *nextLayer
	}
}

// repairRound runs one diagnosis and repair round, reporting done when the loop must stop.
func (service *buildService) repairRound(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult, result *buildmodels.BuildResult, lastSignature string, lastDiagnosis *FailureDiagnosis) (*verifymodels.LayerResult, *FailureDiagnosis, string, bool, error) {
	nodeResult := layer.Nodes[0]
	if nodeResult.Status == sharedmodels.CheckStatusPass || nodeResult.Status == sharedmodels.CheckStatusWarn {
		return nil, nil, "", true, nil
	}
	if nodeResult.Status != sharedmodels.CheckStatusFail {
		return nil, nil, "", true, service.stopUnlessL1Passed(node.ID, layer)
	}
	failure := firstL1Failure(nodeResult)
	signature := failure.Assertion + "\x00" + failure.Message
	if signature == lastSignature && run.repairsByNode[node.ID] > 0 {
		service.logger.Info("repair loop stops: the same failure returned unchanged", "node_id", node.ID)
		return nil, nil, "", true, attachOptionalDiagnosis(service.stopUnlessL1Passed(node.ID, layer), lastDiagnosis)
	}
	if !service.repairAllowedForRun(run, node.ID) && !service.canEscalateToStronger(ctx, run, node) {
		service.logger.Info("repair loop stops at its hard limit", "node_id", node.ID,
			"node_repairs", run.repairsByNode[node.ID], "build_repairs", run.repairsTotal)
		return nil, nil, "", true, attachOptionalDiagnosis(service.stopUnlessL1Passed(node.ID, layer), lastDiagnosis)
	}
	input := service.failureInputForNode(run, node, nodeResult.Failures)
	input.RecordUsage = recordUsageFunc(record)
	diagnosis := DiagnoseFailure(ctx, input, service.causeChooser)
	result.Failure = &diagnosis
	copiedDiagnosis := diagnosis
	service.logger.Info("diagnosed node failure", "node_id", node.ID, "cause", diagnosis.Cause,
		"evidence", diagnosis.Evidence, "fix", diagnosis.Fix)
	nextLayer, stopErr := service.applyDiagnosis(ctx, run, node, record, layer, diagnosis)
	if stopErr != nil {
		result.Failure = &diagnosis
		return nil, nil, "", true, attachDiagnosis(stopErr, diagnosis)
	}
	if nextLayer == nil {
		return nil, &copiedDiagnosis, signature, true, nil
	}
	return nextLayer, &copiedDiagnosis, signature, false, nil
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

// recordUsageFunc adds one chooser call's usage to a node record, which finishBuild adds to the build result.
func recordUsageFunc(record *buildmodels.NodeBuildRecord) func(types.Usage) {
	return func(usage types.Usage) {
		record.CostUSD += usage.CostUSD
		record.UnknownCostTokens += shared.UnknownCostTokensOf(usage)
		record.CostQuality = shared.MergeCostQuality(record.CostQuality, shared.CostQualityOf(usage))
	}
}

// failureInputForNode builds real evidence for the cause table: schemas, the actual fixture example, stub/test
// failure text and the real missing_input field.
func (service *buildService) failureInputForNode(run *buildRun, node designmodels.SpecNode, failures []sharedmodels.CheckFailure) FailureInput {
	input := FailureInput{NodeID: node.ID, Failures: failures}
	input.ExampleSchema = exampleSchemaForNode(node, run.spec)
	text := loweredFailureText(input)
	input = service.populateExampleInput(run, node, input)
	applyFailureTextFlags(&input, text, run.spec, node)
	return input
}

// exampleSchemaForNode builds the object schema of the node's known bound input schemas.
func exampleSchemaForNode(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) *designmodels.JSONSchemaSubset {
	boundSchemas := BoundInputSchemas(node, spec)
	properties := map[string]designmodels.JSONSchemaSubset{}
	for inputName, raw := range boundSchemas {
		if len(raw) == 0 || string(raw) == jsonNullText {
			continue
		}
		var schema designmodels.JSONSchemaSubset
		if json.Unmarshal(raw, &schema) == nil {
			properties[inputName] = schema
		}
	}
	if len(properties) == 0 {
		return nil
	}
	return &designmodels.JSONSchemaSubset{Type: "object", Properties: properties}
}

// populateExampleInput fills the example from the real fixture, else from a generated sample.
func (service *buildService) populateExampleInput(run *buildRun, node designmodels.SpecNode, input FailureInput) FailureInput {
	raw, missing, found := service.actualFixtureInput(run, node, input.ExampleSchema, originalFailureText(input))
	if found && missing {
		input.ExampleMissing = true
		return input
	}
	if found {
		input.ExampleRaw = raw
		return input
	}
	sampleInput, _ := sampleInputAndOutput(node, run.spec)
	if encoded, err := json.Marshal(sampleInput); err == nil {
		input.ExampleRaw = encoded
	}
	return input
}

// applyFailureTextFlags sets the missing-input, stub and test-input flags from the lowered failure text.
func applyFailureTextFlags(input *FailureInput, text string, spec *designmodels.WorkflowSpec, node designmodels.SpecNode) {
	if isMissingInputFailureText(text) {
		field := missingInputField(*input)
		input.MissingInput = field
		if field != "" {
			requires := sourceSchemaRequiresField(spec, node, field)
			input.SourceSchemaRequiresField = &requires
		}
	}
	if isStubFailureText(text) {
		input.StubFailed = true
	}
	if isTestInputText(text) {
		input.TestInputInvalid = true
	}
}

// actualFixtureInput reads the real fixture inputs of a node from the test store, so an invalid fixture is
// diagnosed from its actual bytes rather than from a generated valid sample.
func (service *buildService) actualFixtureInput(run *buildRun, node designmodels.SpecNode, schema *designmodels.JSONSchemaSubset, failureText string) (json.RawMessage, bool, bool) {
	store := service.fixtureStoreFor(run)
	if store == nil {
		return nil, false, false
	}
	paths := fixturePathsFromFailureText(failureText)
	namedPaths := len(paths) > 0
	if !namedPaths {
		paths = listFixturePaths(store, node.ID)
	}
	return scanFixtureInputs(store, paths, namedPaths, schema)
}

// fixtureStoreFor returns the store fixtures live in: the test store when set, else the project store.
func (service *buildService) fixtureStoreFor(run *buildRun) types.FileStore {
	if run.testFileStore != nil {
		return run.testFileStore
	}
	return service.projectFileStore
}

// listFixturePaths lists the node's generated fixture files when the failure names none.
func listFixturePaths(store types.FileStore, nodeID string) []string {
	paths := []string{}
	for _, folder := range []string{"tests/fixtures/" + nodeID + "/cases", "tests/fixtures/" + nodeID + "/mutants"} {
		listed, err := store.ListFiles(folder)
		if err != nil {
			continue
		}
		paths = append(paths, listed...)
	}
	return paths
}

// fixtureInputState is what one fixture file means for identifying the node's inputs.
type fixtureInputState int

const (
	fixtureInputSkip fixtureInputState = iota
	fixtureInputValid
	fixtureInputMissing
	fixtureInputInvalid
)

// scanFixtureInputs walks fixture paths and returns the first valid or invalid input found.
func scanFixtureInputs(store types.FileStore, paths []string, namedPaths bool, schema *designmodels.JSONSchemaSubset) (json.RawMessage, bool, bool) {
	var firstValid json.RawMessage
	for _, fixturePath := range paths {
		content, err := store.ReadFile(fixturePath)
		if err != nil {
			if namedPaths {
				return nil, true, true
			}
			continue
		}
		raw, state := readFixtureInput(content, schema)
		switch state {
		case fixtureInputMissing:
			return nil, true, true
		case fixtureInputInvalid:
			return raw, false, true
		case fixtureInputSkip:
			continue
		case fixtureInputValid:
			if len(firstValid) == 0 {
				firstValid = raw
			}
		}
	}
	if len(firstValid) > 0 {
		return firstValid, false, true
	}
	return nil, false, false
}

// readFixtureInput decode one fixture file's inputs and reports a missing, invalid or valid input object.
func readFixtureInput(content []byte, schema *designmodels.JSONSchemaSubset) (json.RawMessage, fixtureInputState) {
	var file struct {
		Inputs json.RawMessage `json:"inputs"`
	}
	if json.Unmarshal(content, &file) != nil {
		return nil, fixtureInputSkip
	}
	trimmed := strings.TrimSpace(string(file.Inputs))
	if trimmed == "" || strings.HasPrefix(trimmed, jsonNullText) || trimmed[0] != '{' {
		return nil, fixtureInputMissing
	}
	raw := append(json.RawMessage(nil), file.Inputs...)
	if schema != nil && !exampleMatchesSchema(raw, *schema) {
		return raw, fixtureInputInvalid
	}
	return raw, fixtureInputValid
}

// fixturePathsFromFailureText returns the fixture files named in failure text, even when a named file is missing
// (the test-kit failure "fixture ... is missing" must still be diagnosed from its real path).
func fixturePathsFromFailureText(failureText string) []string {
	paths := []string{}
	for _, field := range strings.Fields(failureText) {
		candidate := strings.Trim(field, "\"'`,.;:()[]{}")
		if !strings.Contains(candidate, "fixtures/") || !strings.HasSuffix(candidate, ".json") {
			continue
		}
		paths = append(paths, candidate)
	}
	return paths
}

// originalFailureText joins the failure messages with their original case.
func originalFailureText(input FailureInput) string {
	parts := []string{input.Text}
	for _, failure := range input.Failures {
		parts = append(parts, failure.Assertion, failure.Message)
	}
	return strings.Join(parts, "\n")
}

// missingInputFieldPatterns read the bound field from the real TypeScript and Python runtime messages.
var missingInputFieldPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)needs\s+field\s+([A-Za-z_][A-Za-z0-9_]*)`),
	regexp.MustCompile(`(?i)has\s+no\s+field\s+([A-Za-z_][A-Za-z0-9_]*)`),
	regexp.MustCompile(`(?i)missing_input[^A-Za-z0-9_]{0,12}field[ =:]+([A-Za-z_][A-Za-z0-9_]*)`),
}

// missingInputIdentifierPattern is the identifier shape of a legacy "missing_input: fieldName" token.
var missingInputIdentifierPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// missing_input_ignored_words are English words that follow missing_input in real runtime text but are not fields.
var missingInputIgnoredWords = map[string]bool{
	"node": true, "needs": true, "has": true, "no": true, "field": true, "output": true, "of": true,
	"the": true, "which": true, "none": true, "message": true, "code": true,
}

// isMissingInputFailureText reports real missing_input failure text from the runtime or tests.
func isMissingInputFailureText(text string) bool {
	return strings.Contains(text, "missing_input") || strings.Contains(text, "needs field ") || strings.Contains(text, "has no field ")
}

// isStubFailureText reports the real failure text of the unwritten TypeScript and Python body stubs.
func isStubFailureText(text string) bool {
	needles := []string{"not_built", "has no body yet", "has no block body", "has an unknown kind"}
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

// missingInputField reads the bound field name from real failure text such as
// "node guard needs field subject of draft, which has none" or legacy "missing_input: subject".
func missingInputField(input FailureInput) string {
	for _, part := range failureParts(input) {
		if field := fieldFromMissingInputPatterns(part); field != "" {
			return field
		}
		if field := fieldFromLegacyMissingInput(part); field != "" {
			return field
		}
	}
	return ""
}

// failureParts joins the failure text with every assertion and message as a flat list.
func failureParts(input FailureInput) []string {
	parts := []string{input.Text}
	for _, failure := range input.Failures {
		parts = append(parts, failure.Assertion, failure.Message)
	}
	return parts
}

// fieldFromMissingInputPatterns reads a field name from the known runtime message patterns.
func fieldFromMissingInputPatterns(part string) string {
	for _, pattern := range missingInputFieldPatterns {
		if match := pattern.FindStringSubmatch(part); len(match) == 2 {
			return match[1]
		}
	}
	return ""
}

// fieldFromLegacyMissingInput reads the field name after a legacy "missing_input:" token.
func fieldFromLegacyMissingInput(part string) string {
	index := strings.Index(strings.ToLower(part), "missing_input")
	if index < 0 {
		return ""
	}
	rest := strings.TrimLeft(strings.TrimSpace(part[index+len("missing_input"):]), "\": ")
	for _, token := range strings.Fields(rest) {
		cleaned := strings.Trim(token, "\"'`,.;:()[]{}")
		if cleaned == "" || missingInputIgnoredWords[strings.ToLower(cleaned)] {
			continue
		}
		if missingInputIdentifierPattern.MatchString(cleaned) {
			return cleaned
		}
	}
	return ""
}

// sourceSchemaRequiresField says whether the producer schema of the field requires it.
func sourceSchemaRequiresField(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, field string) bool {
	if spec == nil {
		return false
	}
	for inputName, binding := range node.In {
		producer, path, ok := ParseOutputBinding(binding)
		if !ok {
			continue
		}
		item := inputName
		if len(path) > 0 {
			item = path[0]
		}
		if !strings.EqualFold(field, inputName) && !strings.EqualFold(field, item) {
			continue
		}
		return producerSchemaRequires(spec, producer, item)
	}
	return false
}

// producerSchemaRequires reports whether the producer node's output schema requires the field.
func producerSchemaRequires(spec *designmodels.WorkflowSpec, producerID string, field string) bool {
	producerNode, found := findSpecNode(spec, producerID)
	if !found || producerNode.Out.Schema == "" {
		return false
	}
	schema, found := spec.Schemas[producerNode.Out.Schema]
	if !found {
		return false
	}
	for _, required := range schema.Required {
		if strings.EqualFold(required, field) {
			return true
		}
	}
	return false
}

// applyDiagnosis performs the repair for one diagnosis and reruns the tests. A nil layer with nil error means
// the failure was repaired without rerunning tests; a non-nil error stops the build.
func (service *buildService) applyDiagnosis(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult, diagnosis FailureDiagnosis) (*verifymodels.LayerResult, error) {
	switch diagnosis.Cause {
	case CauseTest:
		return service.applyTestCause(ctx, run, node, record, diagnosis)
	case CauseSpec:
		return service.applySpecCause(ctx, run, node, record, diagnosis)
	case CauseTemplate:
		return nil, builderrors.NewErrBuildForgeBug(node.ID, diagnosis.Evidence)
	case CauseEnvironment:
		return service.applyEnvironmentCause(ctx, run, node, layer, diagnosis)
	case CauseCode:
		return service.applyCodeCause(ctx, run, node, record, layer, diagnosis)
	default:
		return nil, service.stopUnlessL1Passed(node.ID, layer)
	}
}

// applyTestCause regenerates the node's tests and retests it.
func (service *buildService) applyTestCause(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, diagnosis FailureDiagnosis) (*verifymodels.LayerResult, error) {
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return nil, err
	}
	costBefore := record.CostUSD
	if err := service.regenerateNodeTests(run); err != nil {
		return nil, err
	}
	service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
	return service.retestNode(ctx, run, node)
}

// applySpecCause repairs the spec for the failure, reloads it and retests the node.
func (service *buildService) applySpecCause(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, diagnosis FailureDiagnosis) (*verifymodels.LayerResult, error) {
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
}

// applyEnvironmentCause retries a transient environment failure once, else stops unless L1 passed.
func (service *buildService) applyEnvironmentCause(ctx context.Context, run *buildRun, node designmodels.SpecNode, layer verifymodels.LayerResult, diagnosis FailureDiagnosis) (*verifymodels.LayerResult, error) {
	if !DiagnosisAllowsEnvironmentRetry(diagnosis) || run.environmentRetried[node.ID] {
		return nil, service.stopUnlessL1Passed(node.ID, layer)
	}
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return nil, err
	}
	run.environmentRetried[node.ID] = true
	service.emitRepair(run, node.ID, diagnosis, 0)
	return service.retestNode(ctx, run, node)
}

// applyCodeCause asks the builder to repair the node body and retests it.
func (service *buildService) applyCodeCause(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, layer verifymodels.LayerResult, diagnosis FailureDiagnosis) (*verifymodels.LayerResult, error) {
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return nil, err
	}
	costBefore := record.CostUSD
	if err := service.repairBodyFromBuilder(ctx, run, node, layer.Nodes[0].Failures, diagnosis, record); err != nil {
		return nil, err
	}
	service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
	return service.retestNode(ctx, run, node)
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
func (service *buildService) canEscalateToStronger(ctx context.Context, run *buildRun, node designmodels.SpecNode) bool {
	if run.repairsByNode[node.ID] < MaxRepairsPerStep || run.strongerForNode[node.ID] || run.repairsTotal >= MaxRepairsPerBuild {
		return false
	}
	config, table, ok := service.escalationSettings()
	if !ok {
		return false
	}
	prompter := shared.PrompterFromContext(ctx)
	if prompter == nil {
		prompter = service.repairPrompter
	}
	var allowed bool
	if prompteradapters.AsksPerson(prompter) {
		allowed = service.askStrongerModel(config, table, prompter, node.ID)
	} else {
		allowed = shared.StrongerModelAllowed(config, true, os.Getenv)
	}
	if allowed {
		run.strongerForNode[node.ID] = true
	}
	return allowed
}

// escalationSettings loads the config and bench table when a stronger model is available to suggest.
func (service *buildService) escalationSettings() (*sharedmodels.ProjectConfig, benchmodels.BenchModelTable, bool) {
	if service.configService == nil {
		return nil, benchmodels.BenchModelTable{}, false
	}
	config, err := service.configService.LoadConfig()
	if err != nil || config == nil {
		return nil, benchmodels.BenchModelTable{}, false
	}
	table, err := shared.LoadBenchPassTable(service.projectFileStore)
	if err != nil || shared.StrongerModelSuggestion(config, table) == "" {
		return nil, benchmodels.BenchModelTable{}, false
	}
	return config, table, true
}

// askStrongerModel asks the person once for the stronger model and records the yes.
func (service *buildService) askStrongerModel(config *sharedmodels.ProjectConfig, table benchmodels.BenchModelTable, prompter types.Prompter, nodeID string) bool {
	if shared.StrongerModelAllowed(config, false, os.Getenv) {
		return true
	}
	suggestion := shared.StrongerModelSuggestion(config, table)
	question := sharedmodels.Question{
		ID: "build.stronger_model", Kind: sharedmodels.QuestionKindConfirm,
		Text:    "Two repairs failed for node " + nodeID + ". Use the stronger model " + suggestion + " for one more try?",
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
	return true
}

// repairModelFor picks the model for a repair: base unless the stronger model is escalated for this node.
func (service *buildService) repairModelFor(run *buildRun, nodeID string) string {
	base := run.profile.Model
	if nodeID == "" || !run.strongerForNode[nodeID] || service.configService == nil {
		return base
	}
	config, err := service.configService.LoadConfig()
	if err != nil || config == nil {
		return base
	}
	if stronger := shared.RepairModel(base, config, shared.StrongerModelAfterFailedRepairs, true, os.Getenv); stronger != base {
		return stronger
	}
	if stronger := shared.RepairModel(base, config, shared.StrongerModelAfterFailedRepairs, false, os.Getenv); stronger != base {
		return stronger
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
		return json.RawMessage(jsonNullText)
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
	input := VerifiedProblemCause(verified, node.ID)
	input.RecordUsage = recordUsageFunc(record)
	diagnosis := DiagnoseFailure(ctx, input, service.causeChooser)
	result.Failure = &diagnosis
	service.logger.Info("diagnosing a builder-reported problem before tests", "node_id", node.ID, "kind", verified.Kind,
		"cause", diagnosis.Cause, "evidence", diagnosis.Evidence, "fix", diagnosis.Fix)
	failure := []sharedmodels.CheckFailure{{Assertion: verified.Kind, Message: verified.Detail, NodeID: node.ID}}
	switch diagnosis.Cause {
	case CauseTest:
		return service.applyVerifiedTestCause(run, node, record, diagnosis)
	case CauseSpec:
		return service.applyVerifiedSpecCause(ctx, run, node, record, diagnosis)
	case CauseCode:
		return service.applyVerifiedCodeCause(ctx, run, node, record, diagnosis, failure, pythonRepair)
	case CauseTemplate:
		return builderrors.NewErrBuildForgeBug(node.ID, diagnosis.Evidence)
	default:
		return builderrors.NewErrBuildNodeFailed(node.ID, verified.Kind, verified.Detail)
	}
}

// applyVerifiedTestCause regenerates the node's tests for a verified test problem.
func (service *buildService) applyVerifiedTestCause(run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, diagnosis FailureDiagnosis) error {
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return err
	}
	costBefore := record.CostUSD
	if err := service.regenerateNodeTests(run); err != nil {
		return err
	}
	service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
	return nil
}

// applyVerifiedSpecCause repairs the spec for a verified spec problem and regenerates the tests.
func (service *buildService) applyVerifiedSpecCause(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, diagnosis FailureDiagnosis) error {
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
}

// applyVerifiedCodeCause repairs the node body for a verified code problem.
func (service *buildService) applyVerifiedCodeCause(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, diagnosis FailureDiagnosis, failure []sharedmodels.CheckFailure, pythonRepair func(context.Context, *buildRun, designmodels.SpecNode, string, []sharedmodels.CheckFailure, *buildmodels.NodeBuildRecord) error) error {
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
}
