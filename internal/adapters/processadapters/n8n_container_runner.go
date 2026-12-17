package processadapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"harness_cli/internal/types"
)

// n8nContainerTimeout bounds one docker call of the optional n8n check.
const n8nContainerTimeout = 5 * time.Minute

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
	output := types.N8nContainerRun{Available: true}
	for index := 0; index < runs; index++ {
		result, err := runner.runDocker(ctx, directory, "execute", "--file=/work/workflow.json", "--rawData")
		if err != nil {
			return types.N8nContainerRun{}, err
		}
		output.RunExitCodes = append(output.RunExitCodes, result.ExitCode)
		output.Stdout = append(output.Stdout, result.Stdout...)
		output.Stderr = append(output.Stderr, result.Stderr...)
		output.Runs = append(output.Runs, parseN8nJSONOutput(result.Stdout))
		if result.ExitCode != 0 {
			break
		}
	}
	if len(output.RunExitCodes) > 0 {
		output.ExitCode = output.RunExitCodes[len(output.RunExitCodes)-1]
	}
	return output, nil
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
		"-v", directory + ":/work",
		"-v", filepath.Join(directory, "n8n-data") + ":/home/node/.n8n",
		"-w", "/work", runner.image,
	}
	command = append(command, arguments...)
	runCtx, cancel := context.WithTimeout(ctx, n8nContainerTimeout)
	defer cancel()
	return runner.processRunner.Run(runCtx, types.ProcessRequest{Command: command, WorkingDirectory: directory, Timeout: n8nContainerTimeout})
}

// parseN8nJSONOutput reads the last JSON object of stdout, or returns nil when there is none. It accepts one
// object across several lines, log lines before, between and after objects, and nested objects. The exact format of
// the real n8n image's execute --rawData output has not been verified here while the pinned image is unavailable
// (S02-107).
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
