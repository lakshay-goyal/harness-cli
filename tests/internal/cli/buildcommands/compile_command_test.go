package buildcommands_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	buildcommands "harness_cli/internal/cli/buildcommands"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// compileCommandFakeService is a CompileService that records the flags it got and returns a fixed answer.
type compileCommandFakeService struct {
	result               buildmodels.CompileResult
	err                  error
	calls                int
	receivedTargetName   string
	receivedOutDirectory string
}

// Compile records the target and folder and returns the fixed answer.
func (service *compileCommandFakeService) Compile(ctx context.Context, targetName string, outDirectory string) (buildmodels.CompileResult, error) {
	service.calls++
	service.receivedTargetName = targetName
	service.receivedOutDirectory = outDirectory
	return service.result, service.err
}

// TargetNames returns the one registered target.
func (service *compileCommandFakeService) TargetNames() []string {
	return []string{buildmodels.CompileTargetTypeScript}
}

// CheckTargetCanCompile is not used by the compile command.
func (service *compileCommandFakeService) CheckTargetCanCompile(string, *designmodels.WorkflowSpec, *intakemodels.IntentContract) error {
	return nil
}

// compileCommandSuccessResult is the §4.10 example: 41 files, 38 templated, 3 LLM-owned, 5 nodes, checked.
func compileCommandSuccessResult() buildmodels.CompileResult {
	files := []string{}
	for index := 0; index < 41; index++ {
		files = append(files, fmt.Sprintf("file_%02d.ts", index))
	}
	return buildmodels.CompileResult{
		Target:         buildmodels.CompileTargetTypeScript,
		OutDirectory:   "/home/user/my-x-scheduler",
		Files:          files,
		TemplatedFiles: 38,
		LLMFiles:       3,
		LLMOwnedFiles:  []string{"file_00.ts", "file_01.ts", "file_02.ts"},
		KeptFiles:      []string{},
		SpecHash:       strings.Repeat("ab", 32),
		SpecID:         "x-scheduled-posts",
		NodeCount:      5,
		Checked:        true,
		NodeVersion:    "v22.18.0",
	}
}

// T34 (R01): a good compile prints the §4.10 summary and exits 0.
func TestCompileCommandPrintsTheSummary(t *testing.T) {
	compileService := &compileCommandFakeService{result: compileCommandSuccessResult()}

	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(compileService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedText := "Compiled spec x-scheduled-posts to typescript in /home/user/my-x-scheduler\n" +
		"  files:  41 (templated 38, LLM-owned 3, kept 0)\n" +
		"  check:  node v22.18.0 loaded src/main.ts (5 nodes)\n"
	if result.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, result.Stdout)
	}
}

// T34 (R01, F03): a target without a node check prints "check: not run" instead of the node line.
func TestCompileCommandPrintsCheckNotRunForAnUncheckedTarget(t *testing.T) {
	uncheckedResult := compileCommandSuccessResult()
	uncheckedResult.Target = "n8n"
	uncheckedResult.Checked = false
	uncheckedResult.NodeVersion = ""
	compileService := &compileCommandFakeService{result: uncheckedResult}

	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(compileService), "", "--target", "n8n")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedText := "Compiled spec x-scheduled-posts to n8n in /home/user/my-x-scheduler\n" +
		"  files:  41 (templated 38, LLM-owned 3, kept 0)\n" +
		"  check:  not run (the n8n target has no node check)\n"
	if result.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, result.Stdout)
	}
}

// Slice 22 re-review F9: an unchecked simple agent-sdk project says this project's shape was not checked, not that
// the target has no node check (the target checks engine projects).
func TestCompileCommandPrintsProjectShapeNotCheckedForUncheckedAgentSDK(t *testing.T) {
	uncheckedResult := compileCommandSuccessResult()
	uncheckedResult.Target = "agent-sdk"
	uncheckedResult.Checked = false
	uncheckedResult.NodeVersion = ""
	compileService := &compileCommandFakeService{result: uncheckedResult}

	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(compileService), "", "--target", "agent-sdk")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedText := "Compiled spec x-scheduled-posts to agent-sdk in /home/user/my-x-scheduler\n" +
		"  files:  41 (templated 38, LLM-owned 3, kept 0)\n" +
		"  check:  not run (the agent-sdk target does not check this project's shape)\n"
	if result.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, result.Stdout)
	}
}

// Review F05: a checked python-family project says python ran main.py, not node.
func TestCompileCommandPrintsThePythonCheckForAPythonTarget(t *testing.T) {
	pythonResult := compileCommandSuccessResult()
	pythonResult.Target = "crewai"
	pythonResult.OutDirectory = "/home/user/my-x-scheduler/exports/crewai"
	pythonResult.NodeVersion = ""
	compileService := &compileCommandFakeService{result: pythonResult}

	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(compileService), "", "--target", "crewai")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedText := "Compiled spec x-scheduled-posts to crewai in /home/user/my-x-scheduler/exports/crewai\n" +
		"  files:  41 (templated 38, LLM-owned 3, kept 0)\n" +
		"  check:  python loaded main.py (5 nodes)\n"
	if result.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, result.Stdout)
	}
}

// T35 (R02, R03, E03, E07): --target and --out reach the service as given (default typescript and no folder);
// an extra argument is a usage error (exit 2) and the service is not called.
func TestCompileCommandPassesTargetAndOutFlags(t *testing.T) {
	testCases := []struct {
		name                 string
		arguments            []string
		expectedTargetName   string
		expectedOutDirectory string
	}{
		{name: "defaults", arguments: []string{}, expectedTargetName: "typescript", expectedOutDirectory: ""},
		{name: "both flags", arguments: []string{"--target", "n8n", "--out", "my project"}, expectedTargetName: "n8n", expectedOutDirectory: "my project"},
		{name: "out only", arguments: []string{"--out=build"}, expectedTargetName: "typescript", expectedOutDirectory: "build"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			compileService := &compileCommandFakeService{result: compileCommandSuccessResult()}

			result := clitest.RunCommand(t, buildcommands.NewCompileCommand(compileService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if compileService.receivedTargetName != testCase.expectedTargetName || compileService.receivedOutDirectory != testCase.expectedOutDirectory {
				t.Errorf("expected (%q, %q), got (%q, %q)", testCase.expectedTargetName, testCase.expectedOutDirectory, compileService.receivedTargetName, compileService.receivedOutDirectory)
			}
		})
	}
	compileService := &compileCommandFakeService{result: compileCommandSuccessResult()}

	extraArgumentResult := clitest.RunCommand(t, buildcommands.NewCompileCommand(compileService), "", "x")

	if extraArgumentResult.ExitCode != sharederrors.ExitCodeInvalidInput || compileService.calls != 0 {
		t.Errorf("expected exit 2 without calling the service, got exit %d and %d calls", extraArgumentResult.ExitCode, compileService.calls)
	}
}

// T36 (R04, R26, §4.4): every failure prints exactly one error line and exits with the error's code.
func TestCompileCommandMapsErrorsToExitCodes(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedExitCode int
		expectedText     string
	}{
		{name: "unknown target", err: builderrors.NewErrUnknownCompileTarget("n8n", []string{"typescript"}), expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedText: `unknown compile target "n8n"`},
		{name: "unsupported spec", err: builderrors.NewErrCompileSpecUnsupported("publish", "uses", "uses must look like mcp:<connector>/<operation>"), expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedText: `cannot compile node "publish" field uses`},
		{name: "spec missing", err: designerrors.NewErrSpecNotFound(".forge/spec.yaml"), expectedExitCode: sharederrors.ExitCodeNotFound, expectedText: "no workflow spec"},
		{name: "check failed", err: builderrors.NewErrCompileCheckFailed(1, "SyntaxError: Unexpected token"), expectedExitCode: sharederrors.ExitCodeCheckFailed, expectedText: "the compiled project does not load (node exit 1): SyntaxError: Unexpected token"},
		{name: "node missing", err: builderrors.NewErrNodeNotInstalled("node", errors.New("executable file not found")), expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, expectedText: "node is not installed or cannot start"},
		{name: "render failed", err: builderrors.NewErrRenderingTemplate("typescript/nodes/llm/src/nodes/NODE_ID/node.ts.tmpl", errors.New("bad field")), expectedExitCode: sharederrors.ExitCodeInternalError, expectedText: "rendering template typescript/nodes/llm/src/nodes/NODE_ID/node.ts.tmpl"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			compileService := &compileCommandFakeService{err: testCase.err}

			result := clitest.RunCommand(t, buildcommands.NewCompileCommand(compileService), "")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
			}
			errorLines := strings.Split(strings.TrimSuffix(result.Stderr, "\n"), "\n")
			if len(errorLines) != 1 || !strings.HasPrefix(errorLines[0], "Error: ") || !strings.Contains(errorLines[0], testCase.expectedText) {
				t.Errorf("expected one error line holding %q, got %q", testCase.expectedText, result.Stderr)
			}
			if result.Stdout != "" {
				t.Errorf("expected no summary on failure, got %q", result.Stdout)
			}
		})
	}
}

// Slice 22 F3: an agent-sdk compile says node loaded src/main.ts, never python loaded main.py.
func TestCompileCommandPrintsTheNodeCheckForAgentSDK(t *testing.T) {
	agentResult := compileCommandSuccessResult()
	agentResult.Target = "agent-sdk"
	agentResult.OutDirectory = "/home/user/my-x-scheduler/exports/agent-sdk"
	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(&compileCommandFakeService{result: agentResult}), "", "--target", "agent-sdk")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expected := "  check:  node v22.18.0 loaded src/main.ts (5 nodes)\n"
	if !strings.HasSuffix(result.Stdout, expected) || strings.Contains(result.Stdout, "python") {
		t.Errorf("expected agent-sdk node check ending %q, got:\n%s", expected, result.Stdout)
	}
}

// Slice 22 F3: an agent-sdk product built but not run says node loaded src/main.ts, not python loaded main.py.
func TestCompileCommandPrintsAgentSDKBuiltNotRunWithNodeWording(t *testing.T) {
	agentResult := compileCommandSuccessResult()
	agentResult.Target = "agent-sdk"
	agentResult.OutDirectory = "/home/user/my-x-scheduler/exports/agent-sdk"
	agentResult.BuiltNotRun = true
	agentResult.NotRunReason = "its packages are not installed"
	result := clitest.RunCommand(t, buildcommands.NewCompileCommand(&compileCommandFakeService{result: agentResult}), "", "--target", "agent-sdk")

	expected := "  check:  built, not run: node v22.18.0 loaded src/main.ts (5 nodes), but it cannot run yet: its packages are not installed\n"
	if !strings.HasSuffix(result.Stdout, expected) || strings.Contains(result.Stdout, "python") {
		t.Errorf("expected %q, got:\n%s", expected, result.Stdout)
	}
}
