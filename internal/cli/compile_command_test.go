package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// compileCommandFakeService is a CompileService that records the flags it got and returns a fixed answer.
type compileCommandFakeService struct {
	result               models.CompileResult
	err                  error
	calls                int
	receivedTargetName   string
	receivedOutDirectory string
}

// Compile records the target and folder and returns the fixed answer.
func (service *compileCommandFakeService) Compile(ctx context.Context, targetName string, outDirectory string) (models.CompileResult, error) {
	service.calls++
	service.receivedTargetName = targetName
	service.receivedOutDirectory = outDirectory
	return service.result, service.err
}

// TargetNames returns the one registered target.
func (service *compileCommandFakeService) TargetNames() []string {
	return []string{models.CompileTargetTypeScript}
}

// compileCommandSuccessResult is the §4.10 example: 41 files, 38 templated, 3 LLM-owned, 5 nodes, checked.
func compileCommandSuccessResult() models.CompileResult {
	files := []string{}
	for index := 0; index < 41; index++ {
		files = append(files, fmt.Sprintf("file_%02d.ts", index))
	}
	return models.CompileResult{
		Target:         models.CompileTargetTypeScript,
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

	result := runCommandForTest(t, newCompileCommand(compileService), "")

	if result.ExitCode != apperrors.ExitCodeSuccess || result.Stderr != "" {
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

	result := runCommandForTest(t, newCompileCommand(compileService), "", "--target", "n8n")

	if result.ExitCode != apperrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedText := "Compiled spec x-scheduled-posts to n8n in /home/user/my-x-scheduler\n" +
		"  files:  41 (templated 38, LLM-owned 3, kept 0)\n" +
		"  check:  not run (the n8n target has no node check)\n"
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

			result := runCommandForTest(t, newCompileCommand(compileService), "", testCase.arguments...)

			if result.ExitCode != apperrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if compileService.receivedTargetName != testCase.expectedTargetName || compileService.receivedOutDirectory != testCase.expectedOutDirectory {
				t.Errorf("expected (%q, %q), got (%q, %q)", testCase.expectedTargetName, testCase.expectedOutDirectory, compileService.receivedTargetName, compileService.receivedOutDirectory)
			}
		})
	}
	compileService := &compileCommandFakeService{result: compileCommandSuccessResult()}

	extraArgumentResult := runCommandForTest(t, newCompileCommand(compileService), "", "x")

	if extraArgumentResult.ExitCode != apperrors.ExitCodeInvalidInput || compileService.calls != 0 {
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
		{name: "unknown target", err: apperrors.NewErrUnknownCompileTarget("n8n", []string{"typescript"}), expectedExitCode: apperrors.ExitCodeInvalidInput, expectedText: `unknown compile target "n8n"`},
		{name: "unsupported spec", err: apperrors.NewErrCompileSpecUnsupported("publish", "uses", "uses must look like mcp:<connector>/<operation>"), expectedExitCode: apperrors.ExitCodeInvalidInput, expectedText: `cannot compile node "publish" field uses`},
		{name: "spec missing", err: apperrors.NewErrSpecNotFound(".forge/spec.yaml"), expectedExitCode: apperrors.ExitCodeNotFound, expectedText: "no workflow spec"},
		{name: "check failed", err: apperrors.NewErrCompileCheckFailed(1, "SyntaxError: Unexpected token"), expectedExitCode: apperrors.ExitCodeCheckFailed, expectedText: "the compiled project does not load (node exit 1): SyntaxError: Unexpected token"},
		{name: "node missing", err: apperrors.NewErrNodeNotInstalled("node", errors.New("executable file not found")), expectedExitCode: apperrors.ExitCodeDependencyUnavailable, expectedText: "node is not installed or cannot start"},
		{name: "render failed", err: apperrors.NewErrRenderingTemplate("typescript/nodes/llm/src/nodes/NODE_ID/node.ts.tmpl", errors.New("bad field")), expectedExitCode: apperrors.ExitCodeInternalError, expectedText: "rendering template typescript/nodes/llm/src/nodes/NODE_ID/node.ts.tmpl"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			compileService := &compileCommandFakeService{err: testCase.err}

			result := runCommandForTest(t, newCompileCommand(compileService), "")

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
