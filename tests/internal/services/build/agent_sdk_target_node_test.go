package build_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// agentSDKNodeCompileInto compiles a spec on the embedded templates into a folder of the local file system.
func agentSDKNodeCompileInto(t *testing.T, projectFolder string, useMinimalSpec bool) {
	t.Helper()

	spec := newAgentSDKJobSearchSpec()
	if useMinimalSpec {
		spec = newAgentSDKMinimalSpec()
	}
	_, err := newAgentSDKRealTargetForTest(t).Compile(spec, agentSDKJobSearchIntent(), storage.NewLocalFileStore(projectFolder))
	if err != nil {
		t.Fatalf("expected the spec to compile, got %v", err)
	}
}

// T23 (R24): the compiled golden project passes its own --check with real node; skipped when node >= 22.18 is missing.
func TestCompiledAgentProjectPassesItsCheckWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	agentSDKNodeCompileInto(t, projectFolder, false)

	checkOutput, checkErrors, checkExitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "src/main.ts", "--check")

	expectedLine := `{"ok":true,"nodes":1,"spec_hash":"` + typeScriptTargetTestHash + `","framework":"agent-sdk","framework_available":true}`
	firstLine, _, _ := strings.Cut(checkOutput, "\n")
	if checkExitCode != 0 || strings.TrimSuffix(firstLine, "\r") != expectedLine {
		t.Errorf("expected exit 0 and %s, got exit %d\nstdout:\n%s\nstderr:\n%s", expectedLine, checkExitCode, checkOutput, checkErrors)
	}
}

// T24 (R20–R30): the helper tests of the embedded project pass with real node; skipped when node >= 22.18 is missing.
func TestAgentSDKHelperTestsPassWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	agentSDKNodeCopyAssets(t, projectFolder)

	testOutput, testErrors, testExitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "--test", "src/forge/*.test.ts")

	if testExitCode != 0 {
		t.Errorf("expected the helper tests to pass, got exit %d\nstdout:\n%s\nstderr:\n%s", testExitCode, testOutput, testErrors)
	}
}

// agentSDKNodeCopyAssets copies every file under agentsdk/project (tests included) into a folder.
func agentSDKNodeCopyAssets(t *testing.T, projectFolder string) {
	t.Helper()

	walkError := fs.WalkDir(assets.AgentSDKTemplateFiles, assets.AgentSDKProjectTemplateDirectory, func(sourcePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		relativePath := strings.TrimPrefix(strings.TrimPrefix(sourcePath, assets.AgentSDKProjectTemplateDirectory), "/")
		destinationPath := filepath.Join(projectFolder, filepath.FromSlash(relativePath))
		if entry.IsDir() {
			return os.MkdirAll(destinationPath, 0o755)
		}
		content, readError := fs.ReadFile(assets.AgentSDKTemplateFiles, sourcePath)
		if readError != nil {
			return readError
		}
		return os.WriteFile(destinationPath, content, 0o644)
	})
	if walkError != nil {
		t.Fatalf("could not copy the embedded project: %v", walkError)
	}
}

// T54 (R25, E29, E38): the compiled project prints usage and exits 2 for no flag, an unknown flag, a bad run id, a repeated or valueless --run-id.
func TestCompiledAgentProjectRejectsBadArgumentsWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	agentSDKNodeCompileInto(t, projectFolder, true)
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "no flag", arguments: []string{"src/main.ts"}},
		{name: "unknown flag", arguments: []string{"src/main.ts", "--simulate"}},
		{name: "bad run id", arguments: []string{"src/main.ts", "--run-once", "--run-id", "bad"}},
		{name: "run id without a value", arguments: []string{"src/main.ts", "--run-once", "--run-id"}},
		{name: "run id twice", arguments: []string{"src/main.ts", "--run-once", "--run-id", "run-20261128T070000-a1b2c3", "--run-id", "run-20261128T070000-a1b2c4"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			standardOutput, standardError, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, testCase.arguments...)

			if exitCode != 2 || strings.TrimSpace(standardError) == "" || strings.TrimSpace(standardOutput) != "" {
				t.Errorf("expected exit 2, a message on stderr and nothing on stdout, got %d\nstdout:\n%s\nstderr:\n%s", exitCode, standardOutput, standardError)
			}
			if _, err := os.Stat(filepath.Join(projectFolder, ".forge")); err == nil {
				t.Errorf("expected no run record for a refused run")
			}
		})
	}
}

// agentSDKNodeSaveKey saves a test OpenRouter key in the project's .forge folder, as `forge login` does (ADR 0008).
func agentSDKNodeSaveKey(t *testing.T, projectFolder string) {
	t.Helper()

	credentialsStore := storage.NewLocalFileStore(filepath.Join(projectFolder, ".forge"))
	if err := sharedrepositories.NewCredentialsRepository(credentialsStore).SaveCredentials(testutil.LoggedInCredentials()); err != nil {
		t.Fatalf("could not save the test key: %v", err)
	}
}

// ADR 0008: --run-once without a saved OpenRouter key exits 2 and says to run forge login, before loading the SDK.
func TestCompiledAgentProjectRunOnceWithoutASavedKeyExitsTwoWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	agentSDKNodeCompileInto(t, projectFolder, true)

	standardOutput, standardError, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "src/main.ts", "--run-once")

	if exitCode != 2 || !strings.Contains(standardError, "run `forge login`") || strings.Contains(standardError, "npm install") {
		t.Errorf("expected exit 2 and the forge login hint, got %d\nstdout:\n%s\nstderr:\n%s", exitCode, standardOutput, standardError)
	}
}

// T55 (R25, E28): --run-once without npm install exits 2 with the install hint, and writes no run record. The project
// is logged in (ADR 0008), so the run gets as far as loading the SDK.
func TestCompiledAgentProjectRunOnceWithoutTheSDKExitsTwoWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	projectFolder := t.TempDir()
	agentSDKNodeCompileInto(t, projectFolder, true)
	agentSDKNodeSaveKey(t, projectFolder)

	standardOutput, standardError, exitCode := typeScriptNodeRun(t, nodeCommand, projectFolder, "src/main.ts", "--run-once")

	if exitCode != 2 || !strings.Contains(standardError, "@anthropic-ai/claude-agent-sdk is not installed; run npm install") {
		t.Errorf("expected exit 2 and the install hint, got %d\nstdout:\n%s\nstderr:\n%s", exitCode, standardOutput, standardError)
	}
}

// agentEvalNodeRun runs `node src/main.ts --eval-case ...` in a compiled project and returns stdout, stderr and the exit code.
func agentEvalNodeRun(t *testing.T, nodeCommand string, projectFolder string, caseFile string, runID string, fixturesFolder string) (string, string, int) {
	t.Helper()

	return typeScriptNodeRun(t, nodeCommand, projectFolder, "src/main.ts", "--eval-case", caseFile, "--run-id", runID, "--fixtures", fixturesFolder)
}

// T56 (R39, E56): `--eval-case` reads its case file, run id and fixtures, and stops with the §4.9 message for each bad input.
func TestCompiledAgentProjectEvalCaseModeWithRealNode(t *testing.T) {
	nodeCommand := typeScriptNodeCommandOrSkip(t)
	minimalFolder := t.TempDir()
	agentSDKNodeCompileInto(t, minimalFolder, true)
	agentSDKNodeSaveKey(t, minimalFolder)
	jobSearchFolder := t.TempDir()
	agentSDKNodeCompileInto(t, jobSearchFolder, false)
	emptyFixtures := t.TempDir()
	goodCase := `{"inputs":{}}`
	for _, folder := range []string{minimalFolder, jobSearchFolder} {
		if err := os.WriteFile(filepath.Join(folder, "eval_case.json"), []byte(goodCase), 0o644); err != nil {
			t.Fatalf("could not write the case file: %v", err)
		}
	}
	badCaseFolder := t.TempDir()
	agentSDKNodeCompileInto(t, badCaseFolder, true)
	if err := os.WriteFile(filepath.Join(badCaseFolder, "eval_case.json"), []byte(`{"input":{}}`), 0o644); err != nil {
		t.Fatalf("could not write the case file: %v", err)
	}
	testCases := []struct {
		name            string
		projectFolder   string
		caseFile        string
		runID           string
		expectedMessage string
	}{
		{"reaches the SDK load", minimalFolder, "eval_case.json", "agent-eval-x", "@anthropic-ai/claude-agent-sdk is not installed; run npm install"},
		{"missing case file", minimalFolder, "nothing.json", "agent-eval-x", "nothing.json is missing"},
		{"bad case shape", badCaseFolder, "eval_case.json", "agent-eval-x", `eval case file must be {"inputs": {…}}`},
		{"bad run id", minimalFolder, "eval_case.json", "run-1", "--run-id must look like agent-eval-<hash>-<node>-<case>"},
		{"connector without a fixture file", jobSearchFolder, "eval_case.json", "agent-eval-x", `no fixture file for connector "`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			standardOutput, standardError, exitCode := agentEvalNodeRun(t, nodeCommand, testCase.projectFolder, testCase.caseFile, testCase.runID, emptyFixtures)

			if exitCode != 2 || !strings.Contains(standardError, testCase.expectedMessage) || strings.Contains(standardError, "usage: node") {
				t.Errorf("expected exit 2 and %q, got %d\nstdout:\n%s\nstderr:\n%s", testCase.expectedMessage, exitCode, standardOutput, standardError)
			}
		})
	}
}
