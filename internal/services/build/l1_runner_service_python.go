package build

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// pythonEnvironmentNotReadyAssertion is the failure assertion when a Python product cannot run its node tests.
const pythonEnvironmentNotReadyAssertion = "python is available"

// pythonTestReport is the JSON line `main.py --test-node <id>` prints.
type pythonTestReport struct {
	Test    string `json:"test"`
	Cases   int    `json:"cases"`
	Mutants int    `json:"mutants"`
	Failure string `json:"failure"`
}

// isDirectPythonProduct reports whether a product is built directly for Python and has its own node tests.
func isDirectPythonProduct(program shared.ProductProgram) bool {
	return program.Runtime == shared.RuntimePython && program.Status == shared.TestStatusTested
}

// runPythonNodeTests runs each node's shared cases through the Python product's main.py --test-node.
func (service *L1RunnerServiceImpl) runPythonNodeTests(ctx context.Context, program shared.ProductProgram, nodes []designmodels.SpecNode) (verifymodels.LayerResult, error) {
	if err := ctx.Err(); err != nil {
		return verifymodels.LayerResult{}, err
	}
	pythonPath, reason, err := service.pythonNodeTestEnvironment(ctx, program)
	if err != nil {
		return verifymodels.LayerResult{}, err
	}
	if pythonPath == "" {
		return pythonProductUnavailableLayer(nodes, reason), nil
	}
	projectDirectory := service.TestFileRunner.projectFileStore.RootDirectory()
	productDirectory := filepath.Join(projectDirectory, filepath.FromSlash(program.Directory))
	results, err := service.runPythonNodeTestsForNodes(ctx, pythonPath, productDirectory, nodes)
	if err != nil {
		return verifymodels.LayerResult{}, err
	}
	return pythonNodeTestsLayer(results), nil
}

// pythonNodeTestEnvironment returns the Python path when ready, else the reason it cannot run.
func (service *L1RunnerServiceImpl) pythonNodeTestEnvironment(ctx context.Context, program shared.ProductProgram) (string, string, error) {
	environment, err := service.environmentChecker.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: program.Framework})
	if ctx.Err() != nil {
		return "", "", ctx.Err()
	}
	if err == nil && environment.Status == types.ProductEnvironmentReady && environment.PythonPath != "" {
		return environment.PythonPath, "", nil
	}
	reason := environment.Reason
	if reason == "" && err != nil {
		reason = err.Error()
	}
	if reason == "" {
		reason = "the Python environment is not ready"
	}
	return "", reason, nil
}

// runPythonNodeTestsForNodes runs one node test per node and keeps the results in order.
func (service *L1RunnerServiceImpl) runPythonNodeTestsForNodes(ctx context.Context, pythonPath string, productDirectory string, nodes []designmodels.SpecNode) ([]verifymodels.NodeResult, error) {
	results := []verifymodels.NodeResult{}
	for _, node := range nodes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, resultErr := service.runOnePythonNodeTest(ctx, pythonPath, productDirectory, node)
		if resultErr != nil {
			return nil, resultErr
		}
		results = append(results, result)
	}
	return results, nil
}

// pythonProductUnavailableLayer gives every node an error_infra result that says why Python cannot run the tests.
func pythonProductUnavailableLayer(nodes []designmodels.SpecNode, reason string) verifymodels.LayerResult {
	results := []verifymodels.NodeResult{}
	for _, node := range nodes {
		result := nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, pythonEnvironmentNotReadyAssertion,
			"python is not available: "+reason)
		results = append(results, attachNodeIdentity(result, node))
	}
	return verifymodels.LayerResult{Status: sharedmodels.CheckStatusErrorInfra, Nodes: results}
}

// runOnePythonNodeTest runs main.py --test-node <node id> in the product folder and reads its result.
func (service *L1RunnerServiceImpl) runOnePythonNodeTest(ctx context.Context, pythonPath string, productDirectory string, node designmodels.SpecNode) (verifymodels.NodeResult, error) {
	runResult, runErr := service.pythonRunner.Run(ctx, types.NodeRunRequest{
		Program:   pythonPath,
		Directory: productDirectory,
		Arguments: []string{pythonEntryFile, pythonTestNodeFlag, node.ID},
		Timeout:   DefaultNodeTestFileTimeout,
	})
	if ctx.Err() != nil {
		return verifymodels.NodeResult{}, ctx.Err()
	}
	if runErr != nil {
		result := nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, "python runs", "python did not finish: "+runErr.Error())
		return attachNodeIdentity(result, node), nil //nolint:nilerr // a failed python node run is recorded as an error_infra result
	}
	result := pythonNodeTestResult(node.ID, runResult)
	return attachNodeIdentity(cutLongFailureMessages(result), node), nil
}

// pythonNodeTestResult turns one main.py --test-node run into a node result.
func pythonNodeTestResult(nodeID string, runResult types.NodeRunResult) verifymodels.NodeResult {
	if runResult.ExitCode != 0 {
		message := strings.TrimSpace(string(runResult.Stderr))
		if message == "" {
			message = strings.TrimSpace(string(runResult.Stdout))
		}
		if message == "" {
			message = "python exited with code " + strconv.Itoa(runResult.ExitCode)
		}
		return nodeResultWithFailure(sharedmodels.CheckStatusFail, pythonTestFailedAssert, message)
	}
	report, ok := parsePythonTestReport(string(runResult.Stdout))
	if !ok {
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, "python test report",
			"the last line of main.py --test-node "+nodeID+" is not a JSON result")
	}
	if report.Test != "ok" || report.Failure != "" {
		message := report.Failure
		if message == "" {
			message = "python shared cases failed"
		}
		return nodeResultWithFailure(sharedmodels.CheckStatusFail, pythonTestFailedAssert, message)
	}
	return verifymodels.NodeResult{
		Status: sharedmodels.CheckStatusPass,
		Metrics: map[string]string{
			"cases": strconv.Itoa(report.Cases), "mutants": strconv.Itoa(report.Mutants),
		},
	}
}

// parsePythonTestReport reads the last non-empty JSON object line main.py printed.
func parsePythonTestReport(stdout string) (pythonTestReport, bool) {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line == "" {
			continue
		}
		var report pythonTestReport
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			return pythonTestReport{}, false
		}
		return report, true
	}
	return pythonTestReport{}, false
}

// pythonNodeTestsLayer combines the Python node results into the L1 layer.
func pythonNodeTestsLayer(results []verifymodels.NodeResult) verifymodels.LayerResult {
	statuses := make([]sharedmodels.CheckStatus, 0, len(results))
	for _, result := range results {
		statuses = append(statuses, result.Status)
	}
	return verifymodels.LayerResult{
		Status: shared.CombineCheckStatuses(statuses),
		Nodes:  results,
		Notes:  []string{"ran " + strconv.Itoa(len(results)) + " python node test runs"},
	}
}
