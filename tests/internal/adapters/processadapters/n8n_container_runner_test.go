package processadapters_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// n8nSuccessStdout returns a realistic n8n 2.50.14 execute --rawOutput envelope with one node output item.
func n8nSuccessStdout(nodeName string, itemJSON string) []byte {
	return []byte(`{"status":"success","finished":true,"data":{"resultData":{"runData":{"` + nodeName +
		`":[{"data":{"main":[[{"json":` + itemJSON + `}]]}}]}}}}`)
}

// T3: the pinned n8n container runs with no internet, a temporary folder, and is never pulled automatically.
func TestN8nContainerRunnerUsesPinnedImageNoNetworkAndTemporaryFolder(t *testing.T) {
	process := testutil.NewFakeProcessRunner()
	process.Paths["docker"] = "/usr/local/bin/docker"
	process.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		joined := strings.Join(request.Command, " ")
		if strings.Contains(joined, "image inspect") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		if strings.Contains(joined, " execute ") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0, Stdout: n8nSuccessStdout("Code", `{"ok":true}`)}}
		}
		return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
	}
	runner := processadapters.NewN8nContainerRunner(process, processadapters.DescribeN8nImage("2.50.14"))
	if image := processadapters.DescribeN8nImage("2.50.14"); image != "n8nio/n8n:2.50.14" {
		t.Errorf("image = %q", image)
	}

	importResult, err := runner.ImportWorkflow(context.Background(), []byte(`{"name":"t","nodes":[],"connections":{}}`))
	if err != nil || !importResult.Available || importResult.ExitCode != 0 {
		t.Fatalf("import = %+v %v", importResult, err)
	}
	runResult, err := runner.ExecuteWorkflow(context.Background(), []byte(`{"name":"t","nodes":[],"connections":{}}`), 2)
	if err != nil || !runResult.Available || len(runResult.RunExitCodes) != 2 {
		t.Fatalf("execute = %+v %v", runResult, err)
	}
	if len(runResult.Runs) != 2 {
		t.Fatalf("expected parsed run output, got %+v", runResult.Runs)
	}
	code, ok := runResult.Runs[0]["Code"].(map[string]any)
	codeOK, codeOKIsBool := code["ok"].(bool)
	if !ok || !codeOKIsBool || !codeOK {
		t.Errorf("expected parsed Code node output, got %+v", runResult.Runs[0])
	}
	lines := process.CommandLines()
	if len(lines) < 5 {
		t.Fatalf("expected image inspect, imports and two executes, got %v", lines)
	}
	runLines := 0
	tempDirectory := ""
	executeLines := 0
	importLines := 0
	for _, line := range lines {
		if strings.Contains(line, " import:workflow ") {
			importLines++
			wantedInput := "--input=/work/workflow.json"
			if importLines == 2 {
				wantedInput = "--input=/work/workflow.run.json"
			}
			if !strings.Contains(line, wantedInput) {
				t.Errorf("import %d must use %s, got %q", importLines, wantedInput, line)
			}
		}
		if strings.Contains(line, " execute ") {
			executeLines++
			if !strings.Contains(line, "--id=forge-check-workflow") || !strings.Contains(line, "--rawOutput") {
				t.Errorf("execute must use the imported id and --rawOutput, got %q", line)
			}
			if strings.Contains(line, "--file=") || strings.Contains(line, "--rawData") {
				t.Errorf("execute must not use the deprecated --file flag or old --rawData flag, got %q", line)
			}
		}
		if !strings.Contains(line, " run ") && !strings.HasPrefix(line, "/usr/local/bin/docker run ") {
			continue
		}
		runLines++
		if !strings.Contains(line, "--network none") || !strings.Contains(line, "--rm") || !strings.Contains(line, "n8nio/n8n:2.50.14") {
			t.Errorf("container run must use --rm --network none and the pinned image, got %q", line)
		}
		if strings.Contains(line, " pull ") {
			t.Errorf("the container runner must never pull the image, got %q", line)
		}
		expectedUser := fmt.Sprintf("--user %d:%d", os.Getuid(), os.Getgid())
		if !strings.Contains(line, expectedUser) {
			t.Errorf("container run must use the host user ids so the mounted workflow and data folder are readable and writable, want %q in %q", expectedUser, line)
		}
		if !strings.Contains(line, "-e HOME=/home/node") {
			t.Errorf("container run must set HOME=/home/node so the real n8n image writes its config into the mounted n8n-data folder, got %q", line)
		}
		if strings.Contains(line, ":/work") && tempDirectory == "" {
			index := strings.Index(line, "-v ")
			rest := line[index+len("-v "):]
			tempDirectory = strings.SplitN(rest, ":/work", 2)[0]
		}
	}
	if runLines != 4 || importLines != 2 || executeLines != 2 {
		t.Errorf("expected one product import, one test-copy import and two execute container runs, got %d run lines, %d imports, %d executes in %v", runLines, importLines, executeLines, lines)
	}
	if tempDirectory == "" {
		t.Fatal("expected a temporary folder mounted into the container")
	}
	if _, err := os.Stat(tempDirectory); !os.IsNotExist(err) {
		t.Errorf("temporary folder %s must be removed after the check (err %v)", tempDirectory, err)
	}
}

// Re-validation: the runner writes the exact workflow JSON into the mounted temporary folder for a --network none
// execution and removes the folder afterwards (real pinned image unavailable).
func TestN8nContainerRunnerWritesWorkflowForNoNetworkExecution(t *testing.T) {
	process := testutil.NewFakeProcessRunner()
	process.Paths["docker"] = "/usr/local/bin/docker"
	workflowJSON := []byte(`{"name":"forge shared block case: http.read","nodes":[{"name":"Read page","type":"n8n-nodes-base.code","parameters":{"jsCode":"return [{json: {forge_offline_http: true}}];"}}],"connections":{}}`)
	written := ""
	directory := ""
	process.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		joined := strings.Join(request.Command, " ")
		if strings.Contains(joined, "image inspect") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		if strings.Contains(joined, " execute ") {
			directory = request.WorkingDirectory
			content, err := os.ReadFile(filepath.Join(directory, "workflow.json"))
			if err != nil {
				return &testutil.FakeAnswer{Err: err}
			}
			written = string(content)
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0, Stdout: n8nSuccessStdout("Code", `{"forge_offline_http":true}`)}}
		}
		return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
	}
	runner := processadapters.NewN8nContainerRunner(process, "n8nio/n8n:2.50.14")
	result, err := runner.ExecuteWorkflow(context.Background(), workflowJSON, 1)
	if err != nil || !result.Available || len(result.RunExitCodes) != 1 || result.RunExitCodes[0] != 0 {
		t.Fatalf("execute = %+v %v", result, err)
	}
	if written != string(workflowJSON) {
		t.Errorf("mounted workflow.json = %q, want %q", written, workflowJSON)
	}
	if directory == "" {
		t.Fatal("expected the execute request to use the mounted temporary folder")
	}
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Errorf("temporary folder %s must be removed after the execution (err %v)", directory, err)
	}
	executeLines := 0
	for _, line := range process.CommandLines() {
		if !strings.Contains(line, " execute ") {
			continue
		}
		executeLines++
		if !strings.Contains(line, "--network none") || !strings.Contains(line, "n8nio/n8n:2.50.14") {
			t.Errorf("execute run must use --network none and the pinned image, got %q", line)
		}
		if strings.Contains(line, " pull ") {
			t.Errorf("execute run must never pull the image, got %q", line)
		}
	}
	if executeLines != 1 {
		t.Errorf("expected one execute run, got %d in %v", executeLines, process.CommandLines())
	}
}

// R10 (slice 19 review): execute output with logs before a multi-line JSON object is parsed too.
func TestN8nContainerRunnerParsesMultiLineJSONOutput(t *testing.T) {
	process := testutil.NewFakeProcessRunner()
	process.Paths["docker"] = "/usr/local/bin/docker"
	process.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		joined := strings.Join(request.Command, " ")
		if strings.Contains(joined, "image inspect") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		if strings.Contains(joined, " execute ") {
			stdout := "n8n log line\n{\n  \"status\": \"success\",\n  \"finished\": true,\n  \"data\": {\"resultData\": {\"runData\": {\"Code\": [{\"data\": {\"main\": [[{\"json\": {\"ok\": true}}]]}}]}}}\n}\n"
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0, Stdout: []byte(stdout)}}
		}
		return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
	}
	runner := processadapters.NewN8nContainerRunner(process, "n8nio/n8n:2.50.14")
	result, err := runner.ExecuteWorkflow(context.Background(), []byte(`{"name":"t","nodes":[],"connections":{}}`), 1)
	if err != nil || !result.Available || len(result.Runs) != 1 {
		t.Fatalf("expected multi-line JSON output parsed, got %+v %v", result, err)
	}
	code, ok := result.Runs[0]["Code"].(map[string]any)
	codeOK, codeOKIsBool := code["ok"].(bool)
	if !ok || !codeOKIsBool || !codeOK {
		t.Errorf("expected Code node output parsed, got %+v", result.Runs[0])
	}
}

// Slice 19 re-review m2: logs after the JSON object and several JSON objects are tolerated; the last object wins.
func TestN8nContainerRunnerParsesJSONWithTrailingLogLinesAndMultipleObjects(t *testing.T) {
	process := testutil.NewFakeProcessRunner()
	process.Paths["docker"] = "/usr/local/bin/docker"
	process.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		joined := strings.Join(request.Command, " ")
		if strings.Contains(joined, "image inspect") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		if !strings.Contains(joined, " execute ") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		stdout := "n8n log line\n{\"run\":\"first\"}\ntrailing log after first { not json }\n" +
			string(n8nSuccessStdout("Code", `{"run":"second","nested":{"ok":true}}`)) + "\n2026-12-18T00:00:00Z finished\n"
		return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0, Stdout: []byte(stdout)}}
	}
	runner := processadapters.NewN8nContainerRunner(process, "n8nio/n8n:2.50.14")
	result, err := runner.ExecuteWorkflow(context.Background(), []byte(`{"name":"t","nodes":[],"connections":{}}`), 1)
	if err != nil || !result.Available || len(result.Runs) != 1 {
		t.Fatalf("expected the run output parsed, got %+v %v", result, err)
	}
	code, ok := result.Runs[0]["Code"].(map[string]any)
	if !ok || code["run"] != "second" {
		t.Errorf("expected the last JSON object to win, got %+v", result.Runs[0])
	}
	nested, ok := code["nested"].(map[string]any)
	nestedOK, nestedOKIsBool := nested["ok"].(bool)
	if !ok || !nestedOKIsBool || !nestedOK {
		t.Errorf("expected the nested object kept intact, got %+v", code)
	}
}

// Slice 19 n8n fixes: n8n 2.50.14 exits 0 on a non-success or missing execute output; the runner must report a
// failed run, not a pass with empty output.
func TestN8nContainerRunnerTreatsFailedOrMissingExecuteOutputAsFailure(t *testing.T) {
	cases := []struct {
		name   string
		stdout string
	}{
		{name: "exit 0 with no output", stdout: "n8n Task Broker ready on 127.0.0.1, port 5679\n"},
		{name: "exit 0 with an error status envelope", stdout: `{"status":"error","finished":true,"data":{"resultData":{"runData":{}}}}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			process := testutil.NewFakeProcessRunner()
			process.Paths["docker"] = "/usr/local/bin/docker"
			process.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
				joined := strings.Join(request.Command, " ")
				if strings.Contains(joined, "image inspect") {
					return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
				}
				if strings.Contains(joined, " execute ") {
					return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0, Stdout: []byte(testCase.stdout)}}
				}
				return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
			}
			runner := processadapters.NewN8nContainerRunner(process, "n8nio/n8n:2.50.14")
			result, err := runner.ExecuteWorkflow(context.Background(), []byte(`{"name":"t","nodes":[],"connections":{}}`), 1)
			if err != nil || !result.Available {
				t.Fatalf("execute = %+v %v", result, err)
			}
			if len(result.RunExitCodes) != 1 || result.RunExitCodes[0] == 0 {
				t.Errorf("a failed or missing execute output must be a non-zero run, got %+v", result.RunExitCodes)
			}
			if len(result.Runs) != 1 || result.Runs[0] != nil {
				t.Errorf("a failed or missing execute output must not have parsed run output, got %+v", result.Runs)
			}
		})
	}
}

// T3: docker/image unavailable returns Available false with a reason, never an error or a pass.
func TestN8nContainerRunnerReportsUnavailableWithoutRunning(t *testing.T) {
	t.Run("no docker", func(t *testing.T) {
		process := testutil.NewFakeProcessRunner()
		runner := processadapters.NewN8nContainerRunner(process, "n8nio/n8n:2.50.14")
		result, err := runner.ImportWorkflow(context.Background(), []byte(`{}`))
		if err != nil || result.Available || !strings.Contains(result.UnavailableReason, "docker is not installed") {
			t.Errorf("expected not available with docker reason, got %+v %v", result, err)
		}
	})
	t.Run("image missing", func(t *testing.T) {
		process := testutil.NewFakeProcessRunner()
		process.Paths["docker"] = "/usr/local/bin/docker"
		process.Handler = func(types.ProcessRequest) *testutil.FakeAnswer {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("No such image")}}
		}
		runner := processadapters.NewN8nContainerRunner(process, "n8nio/n8n:2.50.14")
		result, err := runner.ExecuteWorkflow(context.Background(), []byte(`{}`), 2)
		if err != nil || result.Available || !strings.Contains(result.UnavailableReason, "not available locally") {
			t.Errorf("expected not available with missing image reason, got %+v %v", result, err)
		}
		if len(process.CommandLines()) != 1 || !strings.Contains(process.CommandLines()[0], "image inspect") {
			t.Errorf("must only inspect the image, never pull or run: %v", process.CommandLines())
		}
	})
}
