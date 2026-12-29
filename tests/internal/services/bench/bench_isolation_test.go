package bench_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/models/benchmodels"
)

// benchIsolationProjectDirectory is an absolute project folder with a space in it (E17).
const benchIsolationProjectDirectory = "/work/bench project"

// benchIsolationRunID is the run id of the isolation fixtures.
const benchIsolationRunID = "run-20261128T090000-0a1b2c"

// benchIsolationTaskID is the task id of the isolation fixtures.
const benchIsolationTaskID = "job-search-agent"

// benchIsolationFakeAnthropicKey is an obviously fake secret value, 28 bytes long.
const benchIsolationFakeAnthropicKey = "fake-anthropic-key-for-tests"

// benchIsolationWorkspace returns the planned workspace of the isolation fixtures.
func benchIsolationWorkspace() types.BenchWorkspace {
	return bench.PlanBenchWorkspace(benchIsolationProjectDirectory, ".forge-bench", benchIsolationRunID, benchIsolationTaskID)
}

// T01 (R13; E17): every folder of a task sits under its task folder, the persona sits beside the workspace and not
// inside it, and a project folder with a space is used as given.
func TestPlanBenchWorkspacePutsPersonaOutsideTheWorkspace(t *testing.T) {
	expectedTaskFolder := filepath.Join(benchIsolationProjectDirectory, ".forge-bench", "runs", benchIsolationRunID, benchIsolationTaskID)

	workspace := benchIsolationWorkspace()

	if workspace.TaskFolderRelative != ".forge-bench/runs/"+benchIsolationRunID+"/"+benchIsolationTaskID {
		t.Errorf("unexpected relative task folder %q", workspace.TaskFolderRelative)
	}
	if workspace.TaskFolder != expectedTaskFolder {
		t.Errorf("expected task folder %q, got %q", expectedTaskFolder, workspace.TaskFolder)
	}
	if workspace.WorkspaceFolder != filepath.Join(expectedTaskFolder, "workspace") {
		t.Errorf("unexpected workspace folder %q", workspace.WorkspaceFolder)
	}
	if workspace.ForgeFolder != filepath.Join(expectedTaskFolder, "workspace", ".forge") {
		t.Errorf("unexpected Forge folder %q", workspace.ForgeFolder)
	}
	if workspace.TemporaryFolder != filepath.Join(expectedTaskFolder, "tmp") {
		t.Errorf("unexpected temporary folder %q", workspace.TemporaryFolder)
	}
	if workspace.ForgeHomeFolder != filepath.Join(expectedTaskFolder, "forge-home") {
		t.Errorf("unexpected Forge home folder %q", workspace.ForgeHomeFolder)
	}
	if workspace.PersonaPath != filepath.Join(expectedTaskFolder, "persona.yaml") {
		t.Errorf("unexpected persona path %q", workspace.PersonaPath)
	}
	if strings.HasPrefix(workspace.PersonaPath, workspace.WorkspaceFolder+string(filepath.Separator)) {
		t.Errorf("the persona %q must not be inside the workspace %q", workspace.PersonaPath, workspace.WorkspaceFolder)
	}
}

// T02 (R15; E18, E19, E20, finder E49, E50, E51): the child's environment holds only allowlisted parent variables,
// relative path variables are made absolute, the six set variables win, and the list is sorted and never nil.
func TestBuildBenchEnvironmentKeepsOnlyAllowlistedVariables(t *testing.T) {
	workspace := benchIsolationWorkspace()
	setVariables := []string{
		"FORGE_DEPLOYER=fake",
		"FORGE_DIR=" + workspace.ForgeFolder,
		"FORGE_HOME=" + workspace.ForgeHomeFolder,
		"FORGE_INTERNAL_COMMANDS=1",
		"FORGE_PROJECT_DIR=" + workspace.WorkspaceFolder,
		"TMPDIR=" + workspace.TemporaryFolder,
	}
	testCases := []struct {
		name                string
		baseEnvironment     []string
		expectedEnvironment []string
	}{
		{
			name: "the §4.3 example drops tokens and parent Forge folders",
			baseEnvironment: []string{
				"PATH=/usr/bin", "HOME=/home/sam", "ANTHROPIC_API_KEY=" + benchIsolationFakeAnthropicKey,
				"GITHUB_TOKEN=fake-github-token", "SLACK_TOKEN=fake-slack-token", "FORGE_DIR=/real/.forge",
				"FORGE_PROJECT_DIR=/real", "FORGE_HOME=/home/sam/.forge", "FORGE_DEPLOYER=live", "TMPDIR=/var/tmp", "FORGE_CORE_SCRIPT=fixtures/core.jsonl",
			},
			expectedEnvironment: []string{
				"ANTHROPIC_API_KEY=" + benchIsolationFakeAnthropicKey,
				"FORGE_CORE_SCRIPT=" + filepath.Join(benchIsolationProjectDirectory, "fixtures", "core.jsonl"),
				setVariables[0], setVariables[1], setVariables[2], setVariables[3], setVariables[4],
				"HOME=/home/sam",
				"PATH=/usr/bin",
				setVariables[5],
			},
		},
		{
			name:                "an absolute path variable is kept as is",
			baseEnvironment:     []string{"CODEX_HOME=/home/sam/.codex"},
			expectedEnvironment: []string{"CODEX_HOME=/home/sam/.codex", setVariables[0], setVariables[1], setVariables[2], setVariables[3], setVariables[4], setVariables[5]},
		},
		{
			name:                "an empty base environment gives exactly the six set variables",
			baseEnvironment:     []string{},
			expectedEnvironment: setVariables,
		},
		{
			name:                "a nil base environment gives exactly the six set variables",
			baseEnvironment:     nil,
			expectedEnvironment: setVariables,
		},
		{
			name:                "a set but empty path variable is passed as is and never becomes the project folder",
			baseEnvironment:     []string{"FORGE_CORE_SCRIPT="},
			expectedEnvironment: []string{"FORGE_CORE_SCRIPT=", setVariables[0], setVariables[1], setVariables[2], setVariables[3], setVariables[4], setVariables[5]},
		},
		{
			name:                "a malformed entry is dropped and the last duplicate wins",
			baseEnvironment:     []string{"NOEQUALSSIGN", "PATH=/first/bin", "PATH=/last/bin", "=nameless"},
			expectedEnvironment: []string{setVariables[0], setVariables[1], setVariables[2], setVariables[3], setVariables[4], "PATH=/last/bin", setVariables[5]},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			environment := bench.BuildBenchEnvironment(testCase.baseEnvironment, benchIsolationProjectDirectory, workspace)

			if environment == nil {
				t.Fatal("expected a non-nil environment: a nil Env inherits the whole parent environment")
			}
			if !reflect.DeepEqual(environment, testCase.expectedEnvironment) {
				t.Errorf("expected environment\n%q\ngot\n%q", testCase.expectedEnvironment, environment)
			}
		})
	}
}

// TE-3: two tasks never share a Forge home, so a research answer one task saved cannot help the next one.
func TestBuildBenchEnvironmentGivesEveryTaskItsOwnForgeHome(t *testing.T) {
	baseEnvironment := []string{"HOME=/home/sam", "FORGE_HOME=/home/sam/.forge"}
	firstWorkspace := bench.PlanBenchWorkspace(benchIsolationProjectDirectory, ".forge-bench", benchIsolationRunID, "job-search-agent")
	secondWorkspace := bench.PlanBenchWorkspace(benchIsolationProjectDirectory, ".forge-bench", benchIsolationRunID, "social-weekly-post")

	firstHome := benchIsolationForgeHome(t, bench.BuildBenchEnvironment(baseEnvironment, benchIsolationProjectDirectory, firstWorkspace))
	secondHome := benchIsolationForgeHome(t, bench.BuildBenchEnvironment(baseEnvironment, benchIsolationProjectDirectory, secondWorkspace))

	if firstHome == secondHome {
		t.Errorf("both tasks use the Forge home %q", firstHome)
	}
	if !strings.HasPrefix(firstHome, firstWorkspace.TaskFolder+string(filepath.Separator)) {
		t.Errorf("the Forge home %q is outside the task folder %q", firstHome, firstWorkspace.TaskFolder)
	}
	if !strings.HasPrefix(secondHome, secondWorkspace.TaskFolder+string(filepath.Separator)) {
		t.Errorf("the Forge home %q is outside the task folder %q", secondHome, secondWorkspace.TaskFolder)
	}
}

// benchIsolationForgeHome returns the FORGE_HOME value of a child environment.
func benchIsolationForgeHome(t *testing.T, environment []string) string {
	t.Helper()

	for _, entry := range environment {
		if forgeHome, found := strings.CutPrefix(entry, "FORGE_HOME="); found {
			return forgeHome
		}
	}
	t.Fatalf("no FORGE_HOME in %q", environment)
	return ""
}

// T03 (R14; E16, E17): the argv runs forge exec with the persona, stops after simulate, and passes the goal after
// "--", so a goal that starts with "-" is never read as a flag; paths with spaces are single items.
func TestBuildBenchExecCommandPassesTheGoalAfterDoubleDash(t *testing.T) {
	workspace := benchIsolationWorkspace()
	binaryPath := "/opt/forge tools/bin/forge"

	command := bench.BuildBenchExecCommand(binaryPath, workspace, "-x daily")

	expectedCommand := []string{binaryPath, "exec", "--json", "--persona", workspace.PersonaPath, "--stop-after", "simulate", "--", "-x daily"}
	if !reflect.DeepEqual(command, expectedCommand) {
		t.Errorf("expected argv\n%q\ngot\n%q", expectedCommand, command)
	}
	if bench.BenchStopAfterPhase != "simulate" {
		t.Errorf("expected the runner to stop after simulate, got %q", bench.BenchStopAfterPhase)
	}
}

// T04 (R19; E28, E29, finder E34, E35): every secret value of at least 8 bytes is replaced with [redacted]; shorter
// or empty values and non-secret variables are left alone; a secret that holds another one is replaced whole.
func TestRedactBenchOutputScrubsSecretValues(t *testing.T) {
	testCases := []struct {
		name           string
		environment    []string
		output         string
		expectedOutput string
	}{
		{
			name:           "the anthropic key in stderr",
			environment:    []string{"ANTHROPIC_API_KEY=" + benchIsolationFakeAnthropicKey, "PATH=/usr/local/bin"},
			output:         "calling with " + benchIsolationFakeAnthropicKey + " from /usr/local/bin\n",
			expectedOutput: "calling with [redacted] from /usr/local/bin\n",
		},
		{
			name:           "every occurrence of the openai key",
			environment:    []string{"OPENAI_API_KEY=fake-openai-key"},
			output:         "fake-openai-key and again fake-openai-key",
			expectedOutput: "[redacted] and again [redacted]",
		},
		{
			name:           "exactly 8 bytes is scrubbed",
			environment:    []string{"OPENAI_API_KEY=12345678"},
			output:         "key=12345678.",
			expectedOutput: "key=[redacted].",
		},
		{
			name:           "7 bytes is not scrubbed",
			environment:    []string{"OPENAI_API_KEY=1234567"},
			output:         "key=1234567.",
			expectedOutput: "key=1234567.",
		},
		{
			name:           "an empty value changes nothing",
			environment:    []string{"ANTHROPIC_API_KEY="},
			output:         "nothing secret here",
			expectedOutput: "nothing secret here",
		},
		{
			name:           "a non-secret variable is never scrubbed",
			environment:    []string{"HOME=/home/sam-the-user", "FORGE_CORE_SCRIPT=/home/sam-the-user/core.jsonl"},
			output:         "read /home/sam-the-user/core.jsonl",
			expectedOutput: "read /home/sam-the-user/core.jsonl",
		},
		{
			name:           "a secret holding another secret is replaced whole (longest first)",
			environment:    []string{"OPENAI_API_KEY=abcdefgh", "ANTHROPIC_API_KEY=abcdefgh12345678"},
			output:         "abcdefgh12345678 and abcdefgh",
			expectedOutput: "[redacted] and [redacted]",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			redacted := bench.RedactBenchOutput([]byte(testCase.output), testCase.environment)

			if string(redacted) != testCase.expectedOutput {
				t.Errorf("expected %q, got %q", testCase.expectedOutput, string(redacted))
			}
		})
	}
}

// T05 (R18; finder E37, E38): only non-blank lines count, and every one must be a JSON object on its own.
func TestCountBenchEventLinesAcceptsOnlyJSONObjects(t *testing.T) {
	longObjectLine := `{"text":"` + strings.Repeat("x", 70*1024) + `"}`
	testCases := []struct {
		name               string
		stdout             string
		expectedLines      int
		expectedWellFormed bool
	}{
		{name: "empty", stdout: "", expectedLines: 0, expectedWellFormed: true},
		{name: "blank lines only", stdout: "\n  \n\t\n", expectedLines: 0, expectedWellFormed: true},
		{name: "two objects with a blank line between", stdout: "{\"a\":1}\n\n{\"b\":2}\n", expectedLines: 2, expectedWellFormed: true},
		{name: "an empty object counts", stdout: "{}\n", expectedLines: 1, expectedWellFormed: true},
		{name: "an array line", stdout: "{\"a\":1}\n[1,2]\n", expectedLines: 2, expectedWellFormed: false},
		{name: "a log line", stdout: "level=INFO msg=hello\n", expectedLines: 1, expectedWellFormed: false},
		{name: "CRLF line ends", stdout: "{\"a\":1}\r\n{\"b\":2}\r\n", expectedLines: 2, expectedWellFormed: true},
		{name: "no final newline", stdout: "{\"a\":1}\n{\"b\":2}", expectedLines: 2, expectedWellFormed: true},
		{name: "leading spaces before an object", stdout: "   {\"a\":1}\n", expectedLines: 1, expectedWellFormed: true},
		{name: "a line longer than 64 KiB", stdout: longObjectLine + "\n", expectedLines: 1, expectedWellFormed: true},
		{name: "null", stdout: "null\n", expectedLines: 1, expectedWellFormed: false},
		{name: "a number", stdout: "1\n", expectedLines: 1, expectedWellFormed: false},
		{name: "a string", stdout: "\"x\"\n", expectedLines: 1, expectedWellFormed: false},
		{name: "two objects on one line", stdout: "{\"a\":1} {\"b\":2}\n", expectedLines: 1, expectedWellFormed: false},
		{name: "a cut-off object", stdout: "{\"a\":\n", expectedLines: 1, expectedWellFormed: false},
		{name: "a byte order mark", stdout: "\xEF\xBB\xBF{\"a\":1}\n", expectedLines: 1, expectedWellFormed: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lines, wellFormed := bench.CountBenchEventLines([]byte(testCase.stdout))

			if lines != testCase.expectedLines || wellFormed != testCase.expectedWellFormed {
				t.Errorf("expected (%d, %v), got (%d, %v)", testCase.expectedLines, testCase.expectedWellFormed, lines, wellFormed)
			}
		})
	}
}

// benchIsolationJSONResult is a finished child that printed two JSON object lines and exited with exitCode.
func benchIsolationJSONResult(exitCode int) types.ProcessResult {
	return types.ProcessResult{ExitCode: exitCode, Stdout: []byte("{\"type\":\"start\"}\n{\"type\":\"end\"}\n")}
}

// T06 (R17, R18; §4.4, finder E03, E04, E05, E39): one case per row of the classification table; the first match
// wins, so a cancelled run beats a timeout and a timeout beats any output.
func TestClassifyBenchTaskOutcomeFollowsTheTable(t *testing.T) {
	jsonOutput := benchIsolationJSONResult(0)
	truncatedOutput := benchIsolationJSONResult(0)
	truncatedOutput.StdoutTruncated = true
	testCases := []struct {
		name            string
		runContextError error
		runError        error
		result          types.ProcessResult
		expectedStatus  benchmodels.BenchTaskStatus
		expectedReason  benchmodels.BenchInfraReason
	}{
		{name: "1 cancelled run beats a timeout", runContextError: context.Canceled, runError: context.DeadlineExceeded, result: jsonOutput, expectedStatus: benchmodels.BenchTaskStatusCancelled, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "1 cancelled run without a run error", runContextError: context.Canceled, result: jsonOutput, expectedStatus: benchmodels.BenchTaskStatusCancelled, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "2 timeout", runError: fmt.Errorf("waiting: %w", context.DeadlineExceeded), result: jsonOutput, expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonTimeout},
		{name: "3 start failed", runError: errors.New("fork/exec: permission denied"), result: jsonOutput, expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonStartFailed},
		{name: "3 a per-task cancel that is not the run's is a start failure", runError: context.Canceled, expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonStartFailed},
		{name: "4 truncated stdout", result: truncatedOutput, expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonOutputTruncated},
		{name: "5 exit 0", result: benchIsolationJSONResult(0), expectedStatus: benchmodels.BenchTaskStatusCompleted, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "5 exit 5", result: benchIsolationJSONResult(5), expectedStatus: benchmodels.BenchTaskStatusCompleted, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "5 exit 6", result: benchIsolationJSONResult(6), expectedStatus: benchmodels.BenchTaskStatusCompleted, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "5 exit 7", result: benchIsolationJSONResult(7), expectedStatus: benchmodels.BenchTaskStatusCompleted, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "5 exit 8", result: benchIsolationJSONResult(8), expectedStatus: benchmodels.BenchTaskStatusCompleted, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "5 exit 10 of the child itself", result: benchIsolationJSONResult(10), expectedStatus: benchmodels.BenchTaskStatusCompleted, expectedReason: benchmodels.BenchInfraReasonNone},
		{name: "6 exit 0 with empty stdout", result: types.ProcessResult{ExitCode: 0}, expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonMalformedOutput},
		{name: "6 exit 8 with a log line", result: types.ProcessResult{ExitCode: 8, Stdout: []byte("level=INFO msg=refused\n")}, expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonMalformedOutput},
		{name: "7 exit 1", result: benchIsolationJSONResult(1), expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonInternalError},
		{name: "8 exit 9", result: benchIsolationJSONResult(9), expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonDependencyUnavailable},
		{name: "9 exit 2", result: benchIsolationJSONResult(2), expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonHarnessError},
		{name: "9 exit 3", result: benchIsolationJSONResult(3), expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonHarnessError},
		{name: "9 exit 4", result: benchIsolationJSONResult(4), expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonHarnessError},
		{name: "10 killed by a signal", result: benchIsolationJSONResult(-1), expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonCrashed},
		{name: "10 an unknown code", result: benchIsolationJSONResult(127), expectedStatus: benchmodels.BenchTaskStatusErrorInfra, expectedReason: benchmodels.BenchInfraReasonCrashed},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			status, reason := bench.ClassifyBenchTaskOutcome(testCase.runContextError, testCase.runError, testCase.result)

			if status != testCase.expectedStatus || reason != testCase.expectedReason {
				t.Errorf("expected %s/%q, got %s/%q", testCase.expectedStatus, testCase.expectedReason, status, reason)
			}
		})
	}
}

// T30 (R28; finder E27, E43): every task that is not completed is listed as "<status>:<reason>"; a run where all
// completed, and a nil run, give an empty map that is not nil.
func TestBenchInfraBlockedTasksListsEveryTaskNotCompleted(t *testing.T) {
	mixedRun := &benchmodels.BenchRun{Tasks: []benchmodels.BenchTaskRun{
		{TaskID: "job-search-agent", Status: benchmodels.BenchTaskStatusCompleted},
		{TaskID: "social-weekly-post", Status: benchmodels.BenchTaskStatusErrorInfra, InfraReason: benchmodels.BenchInfraReasonTimeout},
		{TaskID: "monthly-invoicing", Status: benchmodels.BenchTaskStatusCancelled},
		{TaskID: "weekly-sales-report", Status: benchmodels.BenchTaskStatusPending},
	}}
	allCompletedRun := &benchmodels.BenchRun{Tasks: []benchmodels.BenchTaskRun{
		{TaskID: "job-search-agent", Status: benchmodels.BenchTaskStatusCompleted},
	}}

	mixedBlocked := bench.BenchInfraBlockedTasks(mixedRun)
	completedBlocked := bench.BenchInfraBlockedTasks(allCompletedRun)
	nilRunBlocked := bench.BenchInfraBlockedTasks(nil)

	expectedBlocked := map[string]string{
		"social-weekly-post":  "error_infra:timeout",
		"monthly-invoicing":   "cancelled:",
		"weekly-sales-report": "pending:",
	}
	if !reflect.DeepEqual(mixedBlocked, expectedBlocked) {
		t.Errorf("expected %v, got %v", expectedBlocked, mixedBlocked)
	}
	if completedBlocked == nil || len(completedBlocked) != 0 {
		t.Errorf("expected an empty non-nil map when every task completed, got %#v", completedBlocked)
	}
	if nilRunBlocked == nil || len(nilRunBlocked) != 0 {
		t.Errorf("expected an empty non-nil map for a nil run, got %#v", nilRunBlocked)
	}
}
