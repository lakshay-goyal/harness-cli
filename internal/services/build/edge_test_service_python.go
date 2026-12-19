package build

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Edge test report texts of a Python product.
const (
	pythonEdgeEnvironmentAssertion = "python is available"
	pythonEdgeRunsAssertion        = "python edge test runs"
	pythonEdgeReportAssertion      = "python edge test report"
	pythonEdgeFailedAssertion      = "python edge test"
	pythonEdgeEntryFile            = "main.py"
	pythonEdgeTestFlag             = "--edge-test"
	pythonEdgeDirectory            = "tests/edges"
	pythonEdgeConnectorFixturePath = "tests/fixtures/connector_responses.json"
)

// pythonEdgeReport is the JSON line `main.py --edge-test <case>` prints.
type pythonEdgeReport struct {
	Edge    string `json:"edge"`
	Samples int    `json:"samples"`
	Failure string `json:"failure"`
}

// runPythonEdgeTests runs one Python edge test per testable edge and builds the L2 layer.
func (service *edgeTestService) runPythonEdgeTests(ctx context.Context, program shared.ProductProgram, spec *designmodels.WorkflowSpec, plans []*edgePlan, notes []string) (verifymodels.LayerResult, error) {
	if err := ctx.Err(); err != nil {
		return verifymodels.LayerResult{}, err
	}
	pythonPath, environmentErr := service.pythonEdgeEnvironment(ctx, program, plans)
	if environmentErr != nil {
		return verifymodels.LayerResult{}, environmentErr
	}
	if pythonPath == "" {
		return service.buildLayer(plans, notes, ""), nil
	}
	if err := service.copyPythonEdgeConnectorFixture(program); err != nil {
		return verifymodels.LayerResult{}, err
	}
	productDirectory := filepath.Join(service.projectFileStore.RootDirectory(), filepath.FromSlash(program.Directory))
	if err := service.runEveryPythonEdge(ctx, program, pythonPath, productDirectory, spec, plans); err != nil {
		return verifymodels.LayerResult{}, err
	}
	return service.buildLayer(plans, notes, ""), nil
}

// pythonEdgeEnvironment returns the Python path when the environment is ready, or "" after marking plans infra.
func (service *edgeTestService) pythonEdgeEnvironment(ctx context.Context, program shared.ProductProgram, plans []*edgePlan) (string, error) {
	environment, err := service.environmentChecker.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: program.Framework})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err == nil && environment.Status == types.ProductEnvironmentReady && environment.PythonPath != "" {
		return environment.PythonPath, nil
	}
	reason := environment.Reason
	if reason == "" && err != nil {
		reason = err.Error()
	}
	if reason == "" {
		reason = "the Python environment is not ready"
	}
	edgeMarkTestablePlansAsInfra(plans, pythonEdgeEnvironmentAssertion, "python is not available: "+reason)
	return "", nil
}

// runEveryPythonEdge runs the Python edge test of every testable plan in order.
func (service *edgeTestService) runEveryPythonEdge(ctx context.Context, program shared.ProductProgram, pythonPath string, productDirectory string, spec *designmodels.WorkflowSpec, plans []*edgePlan) error {
	for _, plan := range plans {
		if !plan.testable {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := service.runOnePythonEdge(ctx, program, pythonPath, productDirectory, spec, plan); err != nil {
			return err
		}
	}
	return nil
}

// copyPythonEdgeConnectorFixture copies the project's connector fixture into the product, where --eval-node reads it.
func (service *edgeTestService) copyPythonEdgeConnectorFixture(program shared.ProductProgram) error {
	content, err := service.projectFileStore.ReadFile(pythonEdgeConnectorFixturePath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	targetPath := program.Directory + "/" + pythonEdgeConnectorFixturePath
	if err := service.projectFileStore.WriteFile(targetPath, content); err != nil {
		return err
	}
	return nil
}

// runOnePythonEdge writes one edge case into the product, runs `main.py --edge-test` and sets the plan result.
func (service *edgeTestService) runOnePythonEdge(ctx context.Context, program shared.ProductProgram, pythonPath string, productDirectory string, spec *designmodels.WorkflowSpec, plan *edgePlan) error {
	caseJSON, err := json.MarshalIndent(service.buildEdgeCase(spec, plan.compatibility), "", "  ")
	if err != nil {
		edgeMarkPlanAsInfra(plan, edgeFileWriteAssertionText, "cannot build the edge case: "+err.Error())
		return nil //nolint:nilerr // a failed case build is recorded on the plan as an infra result
	}
	relativeFilePath := pythonEdgeDirectory + "/" + plan.result.From + "__" + plan.result.To + ".case.json"
	productFilePath := program.Directory + "/" + relativeFilePath
	if writeErr := service.projectFileStore.WriteFile(productFilePath, caseJSON); writeErr != nil {
		edgeMarkPlanAsInfra(plan, edgeFileWriteAssertionText, "cannot write "+productFilePath+": "+writeErr.Error())
		return nil //nolint:nilerr // a failed case write is recorded on the plan as an infra result
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	runResult, runErr := service.pythonRunner.Run(ctx, types.NodeRunRequest{
		Program:   pythonPath,
		Directory: productDirectory,
		Arguments: []string{pythonEdgeEntryFile, pythonEdgeTestFlag, relativeFilePath},
		Timeout:   DefaultNodeTestFileTimeout,
	})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	plan.ran = true
	if runErr != nil {
		edgeApplyRunResult(plan, nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, pythonEdgeRunsAssertion,
			"python did not finish: "+runErr.Error()))
		return nil //nolint:nilerr // a failed run is recorded on the plan as an infra result
	}
	edgeApplyRunResult(plan, pythonEdgeRunResult(runResult))
	return nil
}

// pythonEdgeRunResult turns one main.py --edge-test run into a node result.
func pythonEdgeRunResult(runResult types.NodeRunResult) verifymodels.NodeResult {
	report, ok := parsePythonEdgeReport(string(runResult.Stdout))
	if !ok {
		return pythonEdgeMissingReportResult(runResult)
	}
	if report.Edge == "ok" && runResult.ExitCode == 0 {
		return verifymodels.NodeResult{
			Status:  sharedmodels.CheckStatusPass,
			Metrics: map[string]string{"samples": strconv.Itoa(report.Samples)},
		}
	}
	return pythonEdgeReportFailure(report, runResult.ExitCode)
}

// pythonEdgeMissingReportResult reports a run whose stdout has no JSON report line.
func pythonEdgeMissingReportResult(runResult types.NodeRunResult) verifymodels.NodeResult {
	if runResult.ExitCode == 0 {
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, pythonEdgeReportAssertion,
			"the last line of main.py --edge-test is not a JSON result")
	}
	message := strings.TrimSpace(string(runResult.Stderr))
	if message == "" {
		message = strings.TrimSpace(string(runResult.Stdout))
	}
	if message == "" {
		message = "python exited with code " + strconv.Itoa(runResult.ExitCode)
	}
	return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, pythonEdgeReportAssertion,
		"the last line of main.py --edge-test is not a JSON result: "+message)
}

// pythonEdgeReportFailure turns a parsed report that did not pass into a node result.
func pythonEdgeReportFailure(report pythonEdgeReport, exitCode int) verifymodels.NodeResult {
	if report.Edge == "failed" {
		message := report.Failure
		if message == "" {
			message = "a python edge sample failed"
		}
		return nodeResultWithFailure(sharedmodels.CheckStatusFail, pythonEdgeFailedAssertion, message)
	}
	if report.Edge == "error_infra" {
		message := report.Failure
		if message == "" {
			message = "the python edge test could not run"
		}
		return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, pythonEdgeRunsAssertion, message)
	}
	message := report.Failure
	if message == "" {
		message = "python exited with code " + strconv.Itoa(exitCode) + " but reported no failing sample"
	}
	return nodeResultWithFailure(sharedmodels.CheckStatusErrorInfra, pythonEdgeRunsAssertion, message)
}

// parsePythonEdgeReport reads the last non-empty JSON object line main.py printed.
func parsePythonEdgeReport(stdout string) (pythonEdgeReport, bool) {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line == "" {
			continue
		}
		var report pythonEdgeReport
		if err := json.Unmarshal([]byte(line), &report); err != nil {
			return pythonEdgeReport{}, false
		}
		return report, true
	}
	return pythonEdgeReport{}, false
}
