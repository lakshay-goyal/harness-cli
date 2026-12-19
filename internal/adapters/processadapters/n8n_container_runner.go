package processadapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"harness_cli/internal/types"
)

// n8nContainerTimeout bounds one docker call of the optional n8n check.
const n8nContainerTimeout = 5 * time.Minute

// n8nImagePullTimeout bounds the download of the pinned image the person agreed to.
const n8nImagePullTimeout = 20 * time.Minute

// n8nCheckWorkflowID is the temporary top-level workflow id used to import and execute a test copy in the
// pinned n8n 2.50.14 image, because `n8n execute` requires --id after the workflow is imported.
const n8nCheckWorkflowID = "forge-check-workflow"

// dockerN8nContainerRunner runs the pinned n8n image as an optional check tool. It never pulls an image, never
// uses the network (--network none) and uses a temporary folder that is removed after the call.
type dockerN8nContainerRunner struct {
	processRunner types.ProcessRunner
	image         string
}

// NewN8nContainerRunner returns the n8n container runner for the pinned image, for example n8nio/n8n:2.50.14.
func NewN8nContainerRunner(processRunner types.ProcessRunner, image string) types.N8nContainerRunner {
	return &dockerN8nContainerRunner{processRunner: processRunner, image: image}
}

// ImportWorkflow checks the image is available locally, then imports workflowJSON in a temporary n8n container.
func (runner *dockerN8nContainerRunner) ImportWorkflow(ctx context.Context, workflowJSON []byte) (types.N8nContainerRun, error) {
	available, reason := runner.available(ctx)
	if !available {
		return types.N8nContainerRun{Available: false, UnavailableReason: reason}, nil
	}
	directory, cleanup, err := runner.writeWorkflow(workflowJSON)
	if err != nil {
		return types.N8nContainerRun{}, err
	}
	defer cleanup()
	result, err := runner.runDocker(ctx, directory, "import:workflow", "--input=/work/workflow.json")
	if err != nil {
		return types.N8nContainerRun{}, err
	}
	return types.N8nContainerRun{Available: true, ExitCode: result.ExitCode, Stdout: result.Stdout, Stderr: result.Stderr}, nil
}

// ExecuteWorkflow checks the image is available locally, then runs workflowJSON `runs` times in temporary n8n
// containers sharing a temporary data folder, so Remove Duplicates can keep its memory between the two runs.
func (runner *dockerN8nContainerRunner) ExecuteWorkflow(ctx context.Context, workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
	available, reason := runner.available(ctx)
	if !available {
		return types.N8nContainerRun{Available: false, UnavailableReason: reason}, nil
	}
	if runs < 1 {
		runs = 1
	}
	directory, cleanup, err := runner.writeWorkflow(workflowJSON)
	if err != nil {
		return types.N8nContainerRun{}, err
	}
	defer cleanup()
	workflowFile, workflowID, err := runner.writeRunnableWorkflow(directory, workflowJSON)
	if err != nil {
		return types.N8nContainerRun{}, err
	}
	importResult, err := runner.runDocker(ctx, directory, "import:workflow", "--input=/work/"+workflowFile)
	if err != nil {
		return types.N8nContainerRun{}, err
	}
	output := types.N8nContainerRun{Available: true}
	if importResult.ExitCode != 0 {
		return n8nImportFailedOutput(importResult), nil
	}
	if err := runner.runExecutions(ctx, directory, workflowID, runs, &output); err != nil {
		return types.N8nContainerRun{}, err
	}
	if len(output.RunExitCodes) > 0 {
		output.ExitCode = output.RunExitCodes[len(output.RunExitCodes)-1]
	}
	return output, nil
}

func n8nImportFailedOutput(importResult types.ProcessResult) types.N8nContainerRun {
	return types.N8nContainerRun{
		Available:    true,
		RunExitCodes: []int{importResult.ExitCode},
		ExitCode:     importResult.ExitCode,
		Stdout:       append([]byte{}, importResult.Stdout...),
		Stderr:       append([]byte{}, importResult.Stderr...),
	}
}

func (runner *dockerN8nContainerRunner) runExecutions(ctx context.Context, directory string, workflowID string, runs int, output *types.N8nContainerRun) error {
	for index := 0; index < runs; index++ {
		result, err := runner.runDocker(ctx, directory, "execute", "--id="+workflowID, "--rawOutput")
		if err != nil {
			return err
		}
		if appendN8nExecutionResult(output, result) != 0 {
			break
		}
	}
	return nil
}

func appendN8nExecutionResult(output *types.N8nContainerRun, result types.ProcessResult) int {
	outputs, succeeded := parseN8nExecutionOutput(result.Stdout)
	exitCode := result.ExitCode
	if exitCode == 0 && !succeeded {
		// n8n 2.50.14 catches execute errors and exits 0; an error status, missing JSON or missing run
		// output is a failed run, never a pass.
		exitCode = 1
	}
	output.RunExitCodes = append(output.RunExitCodes, exitCode)
	output.Stdout = append(output.Stdout, result.Stdout...)
	output.Stderr = append(output.Stderr, result.Stderr...)
	if succeeded {
		output.Runs = append(output.Runs, outputs)
	} else {
		output.Runs = append(output.Runs, nil)
	}
	return exitCode
}

// writeRunnableWorkflow returns the workflow file to import and its workflow id. A workflow without a top-level
// id gets a separate copy with the temporary id so the test-copy JSON written by the service stays unchanged.
func (runner *dockerN8nContainerRunner) writeRunnableWorkflow(directory string, workflowJSON []byte) (string, string, error) {
	var document map[string]any
	if err := json.Unmarshal(workflowJSON, &document); err != nil {
		return "", "", err
	}
	if id, _ := document["id"].(string); strings.TrimSpace(id) != "" {
		return "workflow.json", id, nil
	}
	document["id"] = n8nCheckWorkflowID
	runnable, err := json.Marshal(document)
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(filepath.Join(directory, "workflow.run.json"), runnable, 0o600); err != nil {
		return "", "", err
	}
	return "workflow.run.json", n8nCheckWorkflowID, nil
}

// available checks docker and the image without pulling anything.
func (runner *dockerN8nContainerRunner) available(ctx context.Context) (bool, string) {
	docker, err := runner.processRunner.LookPath("docker")
	if err != nil {
		return false, "docker is not installed"
	}
	runCtx, cancel := context.WithTimeout(ctx, n8nContainerTimeout)
	defer cancel()
	result, err := runner.processRunner.Run(runCtx, types.ProcessRequest{Command: []string{docker, "image", "inspect", runner.image}, Timeout: n8nContainerTimeout})
	if err != nil {
		return false, "docker could not be started: " + err.Error()
	}
	if result.ExitCode != 0 {
		return false, "the pinned n8n image " + runner.image + " is not available locally"
	}
	return true, ""
}

// writeWorkflow writes workflowJSON into a fresh temporary folder and returns its path and cleanup.
func (runner *dockerN8nContainerRunner) writeWorkflow(workflowJSON []byte) (string, func(), error) {
	directory, err := os.MkdirTemp("", "forge-n8n-check-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(directory) }
	if err := os.WriteFile(filepath.Join(directory, "workflow.json"), workflowJSON, 0o600); err != nil {
		cleanup()
		return "", nil, err
	}
	if err := os.MkdirAll(filepath.Join(directory, "n8n-data"), 0o700); err != nil {
		cleanup()
		return "", nil, err
	}
	return directory, cleanup, nil
}

// runDocker runs one n8n CLI command in the pinned image with no network and the temporary folder mounted.
func (runner *dockerN8nContainerRunner) runDocker(ctx context.Context, directory string, arguments ...string) (types.ProcessResult, error) {
	docker, err := runner.processRunner.LookPath("docker")
	if err != nil {
		return types.ProcessResult{}, err
	}
	// Run the container as the host user so the mounted workflow (0600) and n8n-data (0700) are readable
	// and writable by the n8nio image's process on Linux Docker as well as Docker Desktop.
	command := []string{
		docker, "run", "--rm", "--network", "none",
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		"-e", "HOME=/home/node",
		"-e", "N8N_USER_FOLDER=/home/node",
		// Turn off optional startup services of the n8n CLI so a --network none check does not try them and
		// starts faster; Code nodes still execute in the pinned image.
		"-e", "N8N_DIAGNOSTICS_ENABLED=false",
		"-e", "N8N_TEMPLATES_ENABLED=false",
		"-e", "N8N_RUNNERS_ENABLED=false",
		"-v", directory + ":/work",
		"-v", filepath.Join(directory, "n8n-data") + ":/home/node/.n8n",
		"-w", "/work", runner.image,
	}
	command = append(command, arguments...)
	runCtx, cancel := context.WithTimeout(ctx, n8nContainerTimeout)
	defer cancel()
	return runner.processRunner.Run(runCtx, types.ProcessRequest{Command: command, WorkingDirectory: directory, Timeout: n8nContainerTimeout})
}

// parseN8nExecutionOutput reads the n8n 2.50.14 execute --rawOutput JSON envelope. It returns the map of node
// names to their output items and true only for a finished execution whose status is "success". Log lines before
// the JSON envelope are tolerated; missing JSON or a non-success execution returns false.
func parseN8nExecutionOutput(stdout []byte) (map[string]any, bool) {
	execution := parseN8nJSONOutput(stdout)
	if execution == nil {
		return nil, false
	}
	data, _ := execution["data"].(map[string]any)
	resultData, _ := data["resultData"].(map[string]any)
	runData, hasRunData := resultData["runData"].(map[string]any)
	if !hasRunData {
		return nil, false
	}
	outputs := extractN8nRunOutputs(runData)
	status, _ := execution["status"].(string)
	if status != "success" {
		return outputs, false
	}
	if finished, hasFinished := execution["finished"].(bool); hasFinished && !finished {
		return outputs, false
	}
	return outputs, true
}

// extractN8nRunOutputs turns n8n's runData map into node name -> output item JSON, matching what the test
// container stand-in returns. A node with one item is a map, a node with several items is a list.
func extractN8nRunOutputs(runData map[string]any) map[string]any {
	outputs := map[string]any{}
	for nodeName, rawRuns := range runData {
		items := extractN8nRunItems(rawRuns)
		if len(items) == 1 {
			outputs[nodeName] = items[0]
		} else if len(items) > 1 {
			outputs[nodeName] = items
		}
	}
	return outputs
}

func extractN8nRunItems(rawRuns any) []any {
	runs, _ := rawRuns.([]any)
	items := []any{}
	for _, rawRun := range runs {
		items = append(items, extractN8nRunDataItems(rawRun)...)
	}
	return items
}

func extractN8nRunDataItems(rawRun any) []any {
	run, _ := rawRun.(map[string]any)
	data, _ := run["data"].(map[string]any)
	mainOutputs, _ := data["main"].([]any)
	items := []any{}
	for _, rawOutput := range mainOutputs {
		outputItems, _ := rawOutput.([]any)
		items = append(items, extractN8nItemJSON(outputItems)...)
	}
	return items
}

func extractN8nItemJSON(outputItems []any) []any {
	items := []any{}
	for _, rawItem := range outputItems {
		item, _ := rawItem.(map[string]any)
		if jsonItem, hasJSON := item["json"]; hasJSON {
			items = append(items, jsonItem)
		}
	}
	return items
}

// parseN8nJSONOutput reads the last JSON object of stdout, or returns nil when there is none. It accepts one
// object across several lines, log lines before, between and after objects, and nested objects.
func parseN8nJSONOutput(stdout []byte) map[string]any {
	trimmed := bytes.TrimSpace(stdout)
	if len(trimmed) == 0 {
		return nil
	}
	var last map[string]any
	found := false
	for index := 0; index < len(trimmed); index++ {
		if trimmed[index] != '{' {
			continue
		}
		decoder := json.NewDecoder(bytes.NewReader(trimmed[index:]))
		var parsed map[string]any
		if err := decoder.Decode(&parsed); err != nil {
			continue
		}
		last, found = parsed, true
		// Skip the whole decoded object so nested braces are not read as separate objects.
		index += int(decoder.InputOffset()) - 1
	}
	if !found {
		return nil
	}
	return last
}

// DescribeN8nImage returns the docker image name for the pinned n8n version.
func DescribeN8nImage(version string) string {
	return fmt.Sprintf("n8nio/n8n:%s", version)
}

// NewN8nImageInstaller returns the installer of the pinned n8n image, for example n8nio/n8n:2.50.14.
func NewN8nImageInstaller(processRunner types.ProcessRunner, image string) types.N8nImageInstaller {
	return &dockerN8nContainerRunner{processRunner: processRunner, image: image}
}

// ImageName is the pinned image.
func (runner *dockerN8nContainerRunner) ImageName() string {
	return runner.image
}

// ImageMissing reports true when docker is installed and runs, and the pinned image is not on this computer.
func (runner *dockerN8nContainerRunner) ImageMissing(ctx context.Context) bool {
	available, reason := runner.available(ctx)
	return !available && strings.HasSuffix(reason, "is not available locally")
}

// PullImage downloads the pinned image with docker pull.
func (runner *dockerN8nContainerRunner) PullImage(ctx context.Context) error {
	docker, err := runner.processRunner.LookPath("docker")
	if err != nil {
		return err
	}
	pullCtx, cancel := context.WithTimeout(ctx, n8nImagePullTimeout)
	defer cancel()
	result, err := runner.processRunner.Run(pullCtx, types.ProcessRequest{Command: []string{docker, "pull", runner.image}, Timeout: n8nImagePullTimeout})
	if err != nil {
		return err
	}
	if result.ExitCode != 0 {
		return &N8nImagePullError{Image: runner.image, ExitCode: result.ExitCode, Output: strings.TrimSpace(string(result.Stderr))}
	}
	return nil
}

// N8nImagePullError is a docker pull of the pinned image that exited with an error.
type N8nImagePullError struct {
	Image    string
	ExitCode int
	Output   string
}

func (e *N8nImagePullError) Error() string {
	return fmt.Sprintf("docker pull %s exited with %d: %s", e.Image, e.ExitCode, e.Output)
}
