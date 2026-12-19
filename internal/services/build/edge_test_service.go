package build

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// EdgeTestDirectory is where the edge tests are written, relative to the project root.
const EdgeTestDirectory = "tests/edges"

// EdgeHarnessFilePath is the shared harness every edge test imports.
const EdgeHarnessFilePath = "tests/edges/edge_harness.ts"

// DefaultEdgeSamples is how many seeded samples each edge test runs.
const DefaultEdgeSamples = 3

// CurrentEdgeCaseSchemaVersion is the version of the edge case JSON in a generated test file.
const CurrentEdgeCaseSchemaVersion = 1

// Texts used in edge results, notes and failures.
const (
	edgeNoEdgesNote                = "spec has no edges"
	edgeNodeAvailableAssertionText = "node is available"
	edgeFileWriteAssertionText     = "edge test file is written"
	edgeRunAssertionText           = "edge test runs"
	edgeN8nNotCheckedNote          = "not checked: n8n products run in n8n, not with node; L2 edge tests are not checked here (covered by the n8n container check/proof)"
)

// DefaultEdgeTestSettings returns the default settings.
func DefaultEdgeTestSettings() types.EdgeTestSettings {
	return types.EdgeTestSettings{SpecPath: designmodels.DefaultSpecPath, SamplesPerEdge: DefaultEdgeSamples}
}

// EdgeTestFilePath returns "tests/edges/<from>__<to>.test.ts".
func EdgeTestFilePath(from string, to string) string {
	return fmt.Sprintf("%s/%s__%s.test.ts", EdgeTestDirectory, from, to)
}

// edgeTestService is the implementation of EdgeTestService.
type edgeTestService struct {
	specService        types.SpecService
	testFileRunner     types.EdgeTestFileRunner
	pythonRunner       types.NodeRunner
	environmentChecker types.ProductEnvironmentChecker
	projectFileStore   types.FileStore
	settings           types.EdgeTestSettings
	logger             *slog.Logger
}

// NewEdgeTestService builds the L2 edge test service.
func NewEdgeTestService(
	specService types.SpecService,
	testFileRunner types.EdgeTestFileRunner,
	projectFileStore types.FileStore,
	settings types.EdgeTestSettings,
	logger *slog.Logger,
) types.EdgeTestService {
	return NewEdgeTestServiceWithPython(specService, testFileRunner, nil, nil, projectFileStore, settings, logger)
}

// NewEdgeTestServiceWithPython builds the L2 edge test service for TypeScript and directly built Python products.
func NewEdgeTestServiceWithPython(
	specService types.SpecService,
	testFileRunner types.EdgeTestFileRunner,
	pythonRunner types.NodeRunner,
	environmentChecker types.ProductEnvironmentChecker,
	projectFileStore types.FileStore,
	settings types.EdgeTestSettings,
	logger *slog.Logger,
) types.EdgeTestService {
	return &edgeTestService{
		specService:        specService,
		testFileRunner:     testFileRunner,
		pythonRunner:       pythonRunner,
		environmentChecker: environmentChecker,
		projectFileStore:   projectFileStore,
		settings:           settings,
		logger:             logger,
	}
}

// edgeCase is the JSON that sits inside a generated edge test file (§4.3).
type edgeCase struct {
	SchemaVersion int                                      `json:"schema_version"`
	From          string                                   `json:"from"`
	To            string                                   `json:"to"`
	Samples       int                                      `json:"samples"`
	Nodes         map[string]edgeCaseNode                  `json:"nodes"`
	Schemas       map[string]designmodels.JSONSchemaSubset `json:"schemas"`
}

// edgeCaseNode is one node of the edge case JSON.
type edgeCaseNode struct {
	Kind      string              `json:"kind"`
	OutSchema string              `json:"out_schema,omitempty"`
	Inputs    []types.EdgeBinding `json:"inputs"`
}

// edgePlan is one edge on its way through the run: the static check, the result so far, and whether to test it.
type edgePlan struct {
	compatibility types.EdgeCompatibility
	result        verifymodels.EdgeResult
	testable      bool
	ran           bool // the test file was run (the runner answered)
}

// RunEdgeTests checks every edge of the spec: first the static schema check, then the TypeScript data-flow test.
func (service *edgeTestService) RunEdgeTests(ctx context.Context) (verifymodels.LayerResult, error) {
	// 1. Stop early when the run was already cancelled.
	if err := guardEdgeContextIsNotDone(ctx); err != nil {
		return verifymodels.LayerResult{}, err
	}
	// 2. Load the spec. Its errors are returned unchanged.
	spec, err := service.specService.GetSpec(service.specPath())
	if err != nil {
		return verifymodels.LayerResult{}, err
	}
	if layer, finished := service.skippedEdgeLayer(spec); finished {
		return layer, nil
	}
	// 3. Run the static check on every distinct edge, in spec order.
	plans, notes := service.planEdges(spec)
	// 4. A directly built Python product runs its own edge tests, never the TypeScript harness.
	if layer, ran, pythonErr := service.runPythonEdgesIfDirect(ctx, spec, plans, notes); ran || pythonErr != nil {
		return layer, pythonErr
	}
	// 5. Make sure node and the shared harness are ready. Failures become error_infra edges.
	nodeVersion, err := service.prepareNodeAndHarness(ctx, plans)
	if err != nil {
		return verifymodels.LayerResult{}, err
	}
	// 6. Write and run one test file per testable edge.
	if err := service.runEdgeTestFiles(ctx, spec, plans); err != nil {
		return verifymodels.LayerResult{}, err
	}
	// 7. Build the layer, then log it.
	layer := service.buildLayer(plans, notes, nodeVersion)
	service.logFinished(layer)
	return layer, nil
}

// skippedEdgeLayer returns a finished layer for a spec that has nothing to run here: n8n products or no edges.
func (service *edgeTestService) skippedEdgeLayer(spec *designmodels.WorkflowSpec) (verifymodels.LayerResult, bool) {
	if specTargetsN8n(spec) {
		layer := verifymodels.LayerResult{Status: sharedmodels.CheckStatusUnknown, Notes: []string{edgeN8nNotCheckedNote}}
		service.logFinished(layer)
		return layer, true
	}
	if len(spec.Edges) == 0 {
		return verifymodels.LayerResult{Status: sharedmodels.CheckStatusUnknown, Notes: []string{edgeNoEdgesNote}}, true
	}
	return verifymodels.LayerResult{}, false
}

// runPythonEdgesIfDirect runs the Python edge tests when the spec targets a directly built Python product.
func (service *edgeTestService) runPythonEdgesIfDirect(ctx context.Context, spec *designmodels.WorkflowSpec, plans []*edgePlan, notes []string) (verifymodels.LayerResult, bool, error) {
	program, programError := shared.ProductProgramFor(spec.Target)
	if programError == nil && isDirectPythonProduct(program) && service.pythonRunner != nil && service.environmentChecker != nil {
		layer, err := service.runPythonEdgeTests(ctx, program, spec, plans, notes)
		if err != nil {
			return verifymodels.LayerResult{}, true, err
		}
		service.logFinished(layer)
		return layer, true, nil
	}
	return verifymodels.LayerResult{}, false, nil
}

// specPath returns the configured spec path, or the default one.
func (service *edgeTestService) specPath() string {
	if service.settings.SpecPath == "" {
		return designmodels.DefaultSpecPath
	}
	return service.settings.SpecPath
}

// samplesPerEdge returns the configured sample count, or the default one.
func (service *edgeTestService) samplesPerEdge() int {
	if service.settings.SamplesPerEdge < 1 {
		return DefaultEdgeSamples
	}
	return service.settings.SamplesPerEdge
}

// planEdges runs the static check once per distinct [from, to] pair and adds a note for each control edge.
func (service *edgeTestService) planEdges(spec *designmodels.WorkflowSpec) ([]*edgePlan, []string) {
	plans := []*edgePlan{}
	notes := []string{}
	seenEdges := map[[2]string]bool{}
	for _, edgePair := range spec.Edges {
		if seenEdges[edgePair] {
			continue
		}
		seenEdges[edgePair] = true

		compatibility := CheckEdgeCompatibility(spec, edgePair[0], edgePair[1])
		plan := &edgePlan{
			compatibility: compatibility,
			result:        verifymodels.EdgeResult{From: edgePair[0], To: edgePair[1], Status: compatibility.Status, Failures: compatibility.Failures},
			testable:      guardEdgeIsTestable(compatibility),
		}
		plans = append(plans, plan)
		if compatibility.Status == sharedmodels.CheckStatusSkipped {
			notes = append(notes, fmt.Sprintf("edge %s → %s carries no data", edgePair[0], edgePair[1]))
		}
	}
	return plans, notes
}

// prepareNodeAndHarness checks node once and writes the shared harness once.
// It returns the node version ("" when node was not checked). Only a cancelled context is returned as an error.
func (service *edgeTestService) prepareNodeAndHarness(ctx context.Context, plans []*edgePlan) (string, error) {
	if !edgePlansHaveTestableEdge(plans) {
		return "", nil
	}
	nodeVersion, versionError := service.testFileRunner.CheckVersion(ctx)
	if err := guardEdgeContextIsNotDone(ctx); err != nil {
		return "", err
	}
	if versionError != nil {
		message := "node is not available: " + versionError.Error()
		edgeMarkTestablePlansAsInfra(plans, edgeNodeAvailableAssertionText, message)
		return "", nil //nolint:nilerr // an unavailable node is recorded on the plans as an infra result
	}

	writeError := service.projectFileStore.WriteFile(EdgeHarnessFilePath, assets.EdgeHarnessTS)
	if err := guardEdgeContextIsNotDone(ctx); err != nil {
		return "", err
	}
	if writeError != nil {
		edgeMarkTestablePlansAsInfra(plans, edgeFileWriteAssertionText, "cannot write the edge harness: "+writeError.Error())
	}
	return nodeVersion, nil
}

// runEdgeTestFiles writes and runs the test file of every edge that is still testable, one after another.
func (service *edgeTestService) runEdgeTestFiles(ctx context.Context, spec *designmodels.WorkflowSpec, plans []*edgePlan) error {
	for _, plan := range plans {
		if !plan.testable {
			continue
		}
		if err := service.writeAndRunOneEdge(ctx, spec, plan); err != nil {
			return err
		}
	}
	return nil
}

// writeAndRunOneEdge writes the test file of one edge, runs it and sets the edge status.
func (service *edgeTestService) writeAndRunOneEdge(ctx context.Context, spec *designmodels.WorkflowSpec, plan *edgePlan) error {
	testFilePath := EdgeTestFilePath(plan.result.From, plan.result.To)
	fileBytes, buildError := service.buildEdgeTestFile(spec, plan.compatibility)
	if buildError != nil {
		edgeMarkPlanAsInfra(plan, edgeFileWriteAssertionText, "cannot write "+testFilePath+": "+buildError.Error())
		return nil //nolint:nilerr // a failed test-file build is recorded on the plan as an infra result
	}

	writeError := service.projectFileStore.WriteFile(testFilePath, fileBytes)
	if err := guardEdgeContextIsNotDone(ctx); err != nil {
		return err
	}
	if writeError != nil {
		edgeMarkPlanAsInfra(plan, edgeFileWriteAssertionText, "cannot write "+testFilePath+": "+writeError.Error())
		return nil //nolint:nilerr // a failed test-file write is recorded on the plan as an infra result
	}

	runResult, runError := service.testFileRunner.RunTestFile(ctx, testFilePath)
	if err := guardEdgeContextIsNotDone(ctx); err != nil {
		return err
	}
	if runError != nil {
		edgeMarkPlanAsInfra(plan, edgeRunAssertionText, "cannot run "+testFilePath+": "+runError.Error())
		return nil //nolint:nilerr // a failed test run is recorded on the plan as an infra result
	}
	plan.ran = true
	edgeApplyRunResult(plan, runResult)
	return nil
}

// buildEdgeTestFile puts the edge case JSON into the test template (the one marker is replaced once).
func (service *edgeTestService) buildEdgeTestFile(spec *designmodels.WorkflowSpec, compatibility types.EdgeCompatibility) ([]byte, error) {
	// This cannot fail in practice (the case holds only strings, numbers, lists and maps), but errors are never ignored.
	caseJSON, err := json.MarshalIndent(service.buildEdgeCase(spec, compatibility), "", "  ")
	if err != nil {
		return nil, err
	}
	return bytes.Replace(assets.EdgeTestTemplate, []byte(assets.EdgeCaseMarker), caseJSON, 1), nil
}

// buildEdgeCase collects the producer, the consumer, the nodes their bindings name, and those nodes' schemas.
func (service *edgeTestService) buildEdgeCase(spec *designmodels.WorkflowSpec, compatibility types.EdgeCompatibility) edgeCase {
	result := edgeCase{
		SchemaVersion: CurrentEdgeCaseSchemaVersion,
		From:          compatibility.From,
		To:            compatibility.To,
		Samples:       service.samplesPerEdge(),
		Nodes:         map[string]edgeCaseNode{},
		Schemas:       map[string]designmodels.JSONSchemaSubset{},
	}
	for _, nodeID := range []string{compatibility.From, compatibility.To} {
		edgeAddNodeAndItsProducers(spec, nodeID, &result)
	}
	return result
}

// buildLayer joins the edge results, the notes and the layer status.
func (service *edgeTestService) buildLayer(plans []*edgePlan, notes []string, nodeVersion string) verifymodels.LayerResult {
	layer := verifymodels.LayerResult{Edges: []verifymodels.EdgeResult{}, Notes: notes}
	statuses := []sharedmodels.CheckStatus{}
	testedEdges := 0
	for _, plan := range plans {
		layer.Edges = append(layer.Edges, plan.result)
		statuses = append(statuses, plan.result.Status)
		if plan.ran {
			testedEdges++
		}
	}
	layer.Status = shared.CombineCheckStatuses(statuses)
	if nodeVersion != "" {
		layer.Notes = append(layer.Notes, "node "+nodeVersion)
	}
	layer.Notes = append(layer.Notes, fmt.Sprintf("tested %d data edges", testedEdges))
	return layer
}

// logFinished writes one info record, and one warn record per error_infra edge. It never logs test output.
func (service *edgeTestService) logFinished(layer verifymodels.LayerResult) {
	service.logger.Info("l2 edge tests finished", "status", string(layer.Status), "edges", len(layer.Edges))
	for _, edge := range layer.Edges {
		if edge.Status == sharedmodels.CheckStatusErrorInfra {
			service.logger.Warn("l2 edge test could not run", "from", edge.From, "to", edge.To)
		}
	}
}

// edgePlansHaveTestableEdge says whether at least one edge still needs its test file.
func edgePlansHaveTestableEdge(plans []*edgePlan) bool {
	for _, plan := range plans {
		if plan.testable {
			return true
		}
	}
	return false
}

// edgeMarkTestablePlansAsInfra gives every testable edge status error_infra with one failure.
func edgeMarkTestablePlansAsInfra(plans []*edgePlan, assertion string, message string) {
	for _, plan := range plans {
		if plan.testable {
			edgeMarkPlanAsInfra(plan, assertion, message)
		}
	}
}

// edgeMarkPlanAsInfra gives one edge status error_infra with one failure for the consumer, and stops it from running.
func edgeMarkPlanAsInfra(plan *edgePlan, assertion string, message string) {
	plan.testable = false
	plan.result.Status = sharedmodels.CheckStatusErrorInfra
	plan.result.Failures = []sharedmodels.CheckFailure{{Assertion: assertion, Message: message, NodeID: plan.result.To}}
}

// edgeApplyRunResult combines the static status with the run status; compatibility failures come first.
func edgeApplyRunResult(plan *edgePlan, runResult verifymodels.NodeResult) {
	plan.result.Status = shared.CombineCheckStatuses([]sharedmodels.CheckStatus{plan.compatibility.Status, runResult.Status})
	failures := append([]sharedmodels.CheckFailure{}, plan.compatibility.Failures...)
	for _, failure := range runResult.Failures {
		if failure.NodeID == "" {
			failure.NodeID = plan.result.To
		}
		failures = append(failures, failure)
	}
	plan.result.Failures = failures
}

// edgeAddNodeAndItsProducers adds a node, its schema, and every node its bindings name (one level deep).
func edgeAddNodeAndItsProducers(spec *designmodels.WorkflowSpec, nodeID string, result *edgeCase) {
	node := schemaFindNode(spec, nodeID)
	if node == nil {
		return
	}
	edgeAddOneNode(spec, *node, result)
	for _, binding := range NodeInputBindings(*node) {
		producer := schemaFindNode(spec, binding.Producer)
		if producer != nil {
			edgeAddOneNode(spec, *producer, result)
		}
	}
}

// edgeAddOneNode adds one node and the schema it declares.
func edgeAddOneNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, result *edgeCase) {
	result.Nodes[node.ID] = edgeCaseNode{Kind: node.Kind, OutSchema: node.Out.Schema, Inputs: NodeInputBindings(node)}
	schema, found := spec.Schemas[node.Out.Schema]
	if node.Out.Schema != "" && found {
		result.Schemas[node.Out.Schema] = schema
	}
}
