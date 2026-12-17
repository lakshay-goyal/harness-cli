package build

import (
	"context"
	"log/slog"
	"strconv"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// DefaultL1WorkerLimit is how many node test files run at the same time.
const DefaultL1WorkerLimit = 4

// NodeTestDirectory is where S39 writes one test file per node, relative to the project root.
const NodeTestDirectory = "tests/nodes"

// nodeTestFileSuffix ends the name of every node test file.
const nodeTestFileSuffix = ".test.ts"

// nodeUnavailableAssertion names the check that fails when node is not installed.
const nodeUnavailableAssertion = "node is available"

// noNodesNote is the layer note of a spec without nodes.
const noNodesNote = "spec has no nodes"

// DefaultL1RunnerSettings returns the default L1 settings.
func DefaultL1RunnerSettings() types.L1RunnerSettings {
	return types.L1RunnerSettings{SpecPath: designmodels.DefaultSpecPath, WorkerLimit: DefaultL1WorkerLimit}
}

// NodeTestFilePath returns "tests/nodes/<nodeID>.test.ts".
func NodeTestFilePath(nodeID string) string {
	return NodeTestDirectory + "/" + nodeID + nodeTestFileSuffix
}

// L1RunnerServiceImpl is the default L1RunnerService implementation.
type L1RunnerServiceImpl struct {
	specService        types.SpecService
	TestFileRunner     *NodeTestFileRunner
	pythonRunner       types.NodeRunner
	environmentChecker types.ProductEnvironmentChecker
	Settings           types.L1RunnerSettings
	logger             *slog.Logger
}

// NewL1RunnerService builds the L1 runner.
func NewL1RunnerService(
	specService types.SpecService,
	testFileRunner *NodeTestFileRunner,
	settings types.L1RunnerSettings,
	logger *slog.Logger,
) types.L1RunnerService {
	return NewL1RunnerServiceWithPython(specService, testFileRunner, nil, nil, settings, logger)
}

// NewL1RunnerServiceWithPython builds the L1 runner for TypeScript and directly built Python products.
func NewL1RunnerServiceWithPython(
	specService types.SpecService,
	testFileRunner *NodeTestFileRunner,
	pythonRunner types.NodeRunner,
	environmentChecker types.ProductEnvironmentChecker,
	settings types.L1RunnerSettings,
	logger *slog.Logger,
) types.L1RunnerService {
	return &L1RunnerServiceImpl{
		specService:        specService,
		TestFileRunner:     testFileRunner,
		pythonRunner:       pythonRunner,
		environmentChecker: environmentChecker,
		Settings:           settings,
		logger:             logger,
	}
}

// RunNodeTests runs the test file of each chosen node and returns the L1 layer.
func (service *L1RunnerServiceImpl) RunNodeTests(ctx context.Context, nodeIDs []string) (verifymodels.LayerResult, error) {
	// 1. Stop at once when the run is already cancelled.
	if err := guardContextIsNotDone(ctx); err != nil {
		return verifymodels.LayerResult{}, err
	}

	// 2. Load the spec; its error comes back unchanged.
	spec, err := service.specService.GetSpec(service.specPath())
	if err != nil {
		return verifymodels.LayerResult{}, err
	}

	// 3. Choose the nodes to run (bad ids are exit-2 errors).
	selectedNodes, err := selectNodesToRun(spec, nodeIDs)
	if err != nil {
		return verifymodels.LayerResult{}, err
	}
	if len(selectedNodes) == 0 {
		return service.buildLayerWithoutNodes(), nil
	}

	// 3b. A directly built Python product runs its own node tests, never the TypeScript test files.
	program, programError := shared.ProductProgramFor(spec.Target)
	if programError == nil && program.Runtime == shared.RuntimePython && service.pythonRunner != nil && service.environmentChecker != nil {
		layer, err := service.runPythonNodeTests(ctx, program, selectedNodes)
		if err != nil {
			return verifymodels.LayerResult{}, err
		}
		service.logLayerFinished(layer)
		return layer, nil
	}

	// 4. Ask node for its version once. When node is missing, every node is error_infra.
	nodeVersion, versionError := service.TestFileRunner.CheckVersion(ctx)
	if versionError != nil {
		return service.buildLayerWhenNodeIsMissing(ctx, selectedNodes, versionError)
	}

	// 5. Run every node's test file with a limited number of workers.
	nodeResults, err := service.runNodeTestFiles(ctx, selectedNodes)
	if err != nil {
		return verifymodels.LayerResult{}, err
	}

	// 6. Build the layer and log what happened.
	layer := buildL1Layer(nodeResults, nodeVersion)
	service.logLayerFinished(layer)
	return layer, nil
}

// buildLayerWithoutNodes returns the unknown layer of a spec without nodes and logs it.
func (service *L1RunnerServiceImpl) buildLayerWithoutNodes() verifymodels.LayerResult {
	layer := verifymodels.LayerResult{Status: sharedmodels.CheckStatusUnknown, Notes: []string{noNodesNote}}
	service.logLayerFinished(layer)
	return layer
}

// specPath returns the configured spec path or the default one.
func (service *L1RunnerServiceImpl) specPath() string {
	if strings.TrimSpace(service.Settings.SpecPath) == "" {
		return designmodels.DefaultSpecPath
	}
	return service.Settings.SpecPath
}

// selectNodesToRun returns the chosen nodes in spec order, each once. Without ids it returns every node.
func selectNodesToRun(spec *designmodels.WorkflowSpec, nodeIDs []string) ([]designmodels.SpecNode, error) {
	if len(nodeIDs) == 0 {
		return spec.Nodes, nil
	}
	if err := guardNodeIDsAreNotBlank(nodeIDs); err != nil {
		return nil, err
	}
	if err := guardNodeIDsExistInSpec(spec, nodeIDs); err != nil {
		return nil, err
	}

	chosenIDs := map[string]bool{}
	for _, nodeID := range nodeIDs {
		chosenIDs[strings.TrimSpace(nodeID)] = true
	}
	selectedNodes := []designmodels.SpecNode{}
	for _, node := range spec.Nodes {
		if chosenIDs[node.ID] {
			selectedNodes = append(selectedNodes, node)
		}
	}
	return selectedNodes, nil
}

// buildLayerWhenNodeIsMissing returns the context error when the run was cancelled,
// otherwise a layer where every node is error_infra.
func (service *L1RunnerServiceImpl) buildLayerWhenNodeIsMissing(ctx context.Context, nodes []designmodels.SpecNode, versionError error) (verifymodels.LayerResult, error) {
	if err := guardContextIsNotDone(ctx); err != nil {
		return verifymodels.LayerResult{}, err
	}
	layer := verifymodels.LayerResult{
		Status: sharedmodels.CheckStatusErrorInfra,
		Nodes:  nodeUnavailableResults(nodes, versionError),
	}
	service.logLayerFinished(layer)
	return layer, nil
}

// nodeUnavailableResults gives every node an error_infra result that says node is not available.
func nodeUnavailableResults(nodes []designmodels.SpecNode, versionError error) []verifymodels.NodeResult {
	nodeResults := []verifymodels.NodeResult{}
	for _, node := range nodes {
		unavailableResult := nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, nodeUnavailableAssertion, "node is not available: "+versionError.Error())
		nodeResults = append(nodeResults, attachNodeIdentity(unavailableResult, node))
	}
	return nodeResults
}

// l1NodeTask runs the test file of one node and keeps the result.
type l1NodeTask struct {
	service *L1RunnerServiceImpl
	node    designmodels.SpecNode
	result  verifymodels.NodeResult
}

// run runs the node's test file. It returns an error only when ctx is done.
func (task *l1NodeTask) run(ctx context.Context) error {
	fileResult, err := task.service.TestFileRunner.RunTestFile(ctx, NodeTestFilePath(task.node.ID))
	if err != nil {
		return err
	}
	task.result = attachNodeIdentity(fileResult, task.node)
	return nil
}

// runNodeTestFiles runs one test file per node and returns the results in the order of nodes.
// It returns the context's error when the run is cancelled.
func (service *L1RunnerServiceImpl) runNodeTestFiles(ctx context.Context, nodes []designmodels.SpecNode) ([]verifymodels.NodeResult, error) {
	nodeTasks := []*l1NodeTask{}
	taskFunctions := []func(context.Context) error{}
	for _, node := range nodes {
		task := &l1NodeTask{service: service, node: node}
		nodeTasks = append(nodeTasks, task)
		taskFunctions = append(taskFunctions, task.run)
	}

	taskErrors := shared.RunBounded(ctx, taskFunctions, service.WorkerLimit())
	for _, taskError := range taskErrors {
		if taskError != nil {
			return nil, taskError
		}
	}

	nodeResults := []verifymodels.NodeResult{}
	for _, task := range nodeTasks {
		nodeResults = append(nodeResults, task.result)
	}
	return nodeResults, nil
}

// WorkerLimit returns the configured number of workers, or the default when it is below 1.
func (service *L1RunnerServiceImpl) WorkerLimit() int {
	if service.Settings.WorkerLimit < 1 {
		return DefaultL1WorkerLimit
	}
	return service.Settings.WorkerLimit
}

// attachNodeIdentity sets the node's id and kind on its result and the node id on each failure.
func attachNodeIdentity(result verifymodels.NodeResult, node designmodels.SpecNode) verifymodels.NodeResult {
	result.ID = node.ID
	result.Kind = node.Kind
	for failureIndex := range result.Failures {
		result.Failures[failureIndex].NodeID = node.ID
	}
	return result
}

// buildL1Layer combines the node statuses into the layer status and adds the two notes.
func buildL1Layer(nodeResults []verifymodels.NodeResult, nodeVersion string) verifymodels.LayerResult {
	nodeStatuses := []sharedmodels.CheckStatus{}
	for _, nodeResult := range nodeResults {
		nodeStatuses = append(nodeStatuses, nodeResult.Status)
	}
	return verifymodels.LayerResult{
		Status: shared.CombineCheckStatuses(nodeStatuses),
		Nodes:  nodeResults,
		Notes:  []string{"node " + nodeVersion, "ran " + strconv.Itoa(len(nodeResults)) + " node test files"},
	}
}

// logLayerFinished logs one info record, and one warn record per node that could not run.
// It logs ids and statuses only, never test output.
func (service *L1RunnerServiceImpl) logLayerFinished(layer verifymodels.LayerResult) {
	service.logger.Info("l1 tests finished", "status", string(layer.Status), "nodes", len(layer.Nodes))
	for _, nodeResult := range layer.Nodes {
		if nodeResult.Status == sharedmodels.CheckStatusErrorInfra {
			service.logger.Warn("l1 node tests could not run", "node", nodeResult.ID)
		}
	}
}
