package build

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"strings"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// The product runtime used for deriving check examples from earlier steps.
const (
	exampleRunTimeout         = 30 * time.Second
	exampleMainFile           = "src/main.ts"
	exampleEvalNodeFlag       = "--eval-node"
	exampleCaseFlag           = "--case"
	exampleTempFilePattern    = "forge-example-*.json"
	exampleRuntimeUnsupported = "the product runtime cannot derive an example for this step kind"
)

// typeScriptCheckExampleRunner runs one compiled TypeScript step in simulate mode through --eval-node.
type typeScriptCheckExampleRunner struct {
	nodeRunner       types.NodeRunner
	projectDirectory string
}

// NewTypeScriptCheckExampleRunner builds the product-runtime example runner for a compiled project folder.
func NewTypeScriptCheckExampleRunner(nodeRunner types.NodeRunner, projectDirectory string) types.CheckExampleRunner {
	return &typeScriptCheckExampleRunner{nodeRunner: nodeRunner, projectDirectory: projectDirectory}
}

// RunExample runs one pure step body on the inputs and returns its JSON output.
func (runner *typeScriptCheckExampleRunner) RunExample(request types.ExampleRunRequest) (json.RawMessage, error) {
	ctx := exampleRunContext(request.Context)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if runner == nil || runner.nodeRunner == nil || strings.TrimSpace(runner.projectDirectory) == "" {
		return nil, builderrors.NewErrExampleRun(request.Node.ID, "the product runtime is not configured", nil)
	}
	if !exampleRuntimeAllowsKind(request.Node.Kind) {
		return nil, builderrors.NewErrExampleRun(request.Node.ID, exampleRuntimeUnsupported, nil)
	}
	casePath, cleanup, err := runner.writeCaseFile(request.Inputs)
	if err != nil {
		return nil, builderrors.NewErrExampleRun(request.Node.ID, "could not write the example case file", err)
	}
	defer cleanup()
	result, err := runner.runEvalNode(ctx, request.Node.ID, casePath)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, builderrors.NewErrExampleRun(request.Node.ID, "the product runtime could not run the step", err)
	}
	return readExampleEvalResult(request.Node.ID, result)
}

// exampleRunContext returns ctx, or a background context when the request has none.
func exampleRunContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

// exampleRuntimeAllowsKind keeps the runtime to pure body steps that never need connectors or a model.
func exampleRuntimeAllowsKind(kind string) bool {
	return kind == designmodels.NodeKindTransform || kind == designmodels.NodeKindBranch
}

// writeCaseFile writes {"inputs": ...} to a temporary file and returns its path and cleanup.
func (runner *typeScriptCheckExampleRunner) writeCaseFile(inputs json.RawMessage) (string, func(), error) {
	file, err := os.CreateTemp("", exampleTempFilePattern)
	if err != nil {
		return "", func() {}, err
	}
	casePath := file.Name()
	cleanup := func() { _ = os.Remove(casePath) }
	content, err := json.Marshal(map[string]json.RawMessage{"inputs": inputs})
	if err != nil {
		_ = file.Close()
		cleanup()
		return "", func() {}, err
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		cleanup()
		return "", func() {}, err
	}
	if err := file.Close(); err != nil {
		cleanup()
		return "", func() {}, err
	}
	return casePath, cleanup, nil
}

// runEvalNode runs node src/main.ts --eval-node <id> --case <file> in the project folder.
func (runner *typeScriptCheckExampleRunner) runEvalNode(parent context.Context, nodeID string, casePath string) (types.NodeRunResult, error) {
	ctx, cancel := context.WithTimeout(parent, exampleRunTimeout)
	defer cancel()
	arguments := []string{exampleMainFile, exampleEvalNodeFlag, nodeID, exampleCaseFlag, casePath}
	return runner.nodeRunner.Run(ctx, types.NodeRunRequest{
		Directory: runner.projectDirectory,
		Arguments: arguments,
		Timeout:   exampleRunTimeout,
	})
}

// readExampleEvalResult reads the last JSON line of --eval-node and returns its output when status is ok.
func readExampleEvalResult(nodeID string, result types.NodeRunResult) (json.RawMessage, error) {
	lines := bytes.Split(bytes.TrimSpace(result.Stdout), []byte("\n"))
	if len(lines) == 0 || len(bytes.TrimSpace(lines[len(lines)-1])) == 0 {
		return nil, builderrors.NewErrExampleRun(nodeID, "the example run printed no result line", nil)
	}
	var line struct {
		Status     string          `json:"status"`
		Output     json.RawMessage `json:"output"`
		InfraError string          `json:"infra_error"`
		ErrorText  string          `json:"error"`
	}
	if err := json.Unmarshal(lines[len(lines)-1], &line); err != nil {
		return nil, builderrors.NewErrExampleRun(nodeID, "the example run printed invalid JSON", err)
	}
	if line.Status != "ok" {
		return nil, builderrors.NewErrExampleRun(nodeID, "the example run did not return ok", nil)
	}
	return line.Output, nil
}
