package processadapters_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T3: the pinned n8n container runs with no internet, a temporary folder, and is never pulled automatically.
func TestN8nContainerRunnerUsesPinnedImageNoNetworkAndTemporaryFolder(t *testing.T) {
	process := testutil.NewFakeProcessRunner()
	process.Paths["docker"] = "/usr/local/bin/docker"
	process.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		joined := strings.Join(request.Command, " ")
		if strings.Contains(joined, "image inspect") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		if strings.Contains(joined, "execute") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0, Stdout: []byte("{\"ok\":true}\n")}}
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
	if len(runResult.Runs) != 2 || runResult.Runs[0]["ok"] != true {
		t.Errorf("expected parsed run output, got %+v", runResult.Runs)
	}
	lines := process.CommandLines()
	if len(lines) < 4 {
		t.Fatalf("expected image inspect, import and two executes, got %v", lines)
	}
	runLines := 0
	tempDirectory := ""
	for _, line := range lines {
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
		if strings.Contains(line, ":/work") && tempDirectory == "" {
			index := strings.Index(line, "-v ")
			rest := line[index+len("-v "):]
			tempDirectory = strings.SplitN(rest, ":/work", 2)[0]
		}
	}
	if runLines != 3 {
		t.Errorf("expected one import and two execute container runs, got %d in %v", runLines, lines)
	}
	if tempDirectory == "" {
		t.Fatal("expected a temporary folder mounted into the container")
	}
	if _, err := os.Stat(tempDirectory); !os.IsNotExist(err) {
		t.Errorf("temporary folder %s must be removed after the check (err %v)", tempDirectory, err)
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
