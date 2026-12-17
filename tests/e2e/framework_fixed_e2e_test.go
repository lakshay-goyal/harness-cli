//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// runForgeWithInputAndEnvironment runs the built binary with standard input and extra environment entries.
func runForgeWithInputAndEnvironment(t *testing.T, workingDirectory string, standardInput string, extraEnvironment []string, arguments ...string) (string, string, int) {
	t.Helper()

	command := exec.CommandContext(t.Context(), forgeBinaryPath, arguments...)
	command.Dir = workingDirectory
	command.Env = withInternalCommands(forgeEnvironment(workingDirectory, extraEnvironment...))
	command.Stdin = strings.NewReader(standardInput)
	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput

	err := command.Run()
	var exitError *exec.ExitError
	if err != nil && !errors.As(err, &exitError) {
		t.Fatalf("could not run forge: %v", err)
	}
	if exitError != nil {
		return standardOutput.String(), errorOutput.String(), exitError.ExitCode()
	}
	return standardOutput.String(), errorOutput.String(), 0
}

// T8 (S01-136): the real binary asks the framework once, and a second login keeps it. The key check goes to a local
// server named by FORGE_AGENT_API_BASE_URL, so the test never reaches the network (this needs the key check to
// honour that variable, like the agent's chat client does).
func TestLoginTwiceKeepsTheFirstFrameworkWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	keyServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	defer keyServer.Close()
	environment := []string{"FORGE_AGENT_API_BASE_URL=" + keyServer.URL + "/api"}
	key := testutil.TestOpenRouterAPIKey

	firstOutput, firstErrors, firstExit := runForgeWithInputAndEnvironment(t, workingDirectory, key+"\n\ncrewai\n", environment, "login")
	secondOutput, secondErrors, secondExit := runForgeWithInputAndEnvironment(t, workingDirectory, key+"\n\npython\n", environment, "login")

	if firstExit != 0 || !strings.Contains(firstOutput, "This is fixed for this project after you press Enter.") {
		t.Fatalf("first login: exit %d, stdout %q, stderr %q", firstExit, firstOutput, firstErrors)
	}
	if secondExit != 0 {
		t.Fatalf("second login: exit %d, stdout %q, stderr %q", secondExit, secondOutput, secondErrors)
	}
	if strings.Contains(secondOutput, "Framework Forge builds your workflows with") ||
		!strings.Contains(secondOutput, "Framework for this project: crewai. It cannot be changed here.") {
		t.Errorf("second login stdout = %q, want no question and the fixed message", secondOutput)
	}
	configBytes, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "config.json"))
	if err != nil {
		t.Fatalf("config.json: %v", err)
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(configBytes, &config); err != nil || config.Framework != "crewai" {
		t.Errorf("config = %s (%v), want framework crewai kept", configBytes, err)
	}
	if credentialsBytes, readErr := os.ReadFile(filepath.Join(workingDirectory, ".forge", "credentials.json")); readErr != nil ||
		strings.Contains(string(credentialsBytes), `"framework"`) {
		t.Errorf("credentials.json = %s (%v), want no framework copy", credentialsBytes, readErr)
	}
}

// T8 (S01-136): `forge login --help` no longer offers to change the framework with start_project.
func TestLoginHelpDoesNotMentionChangingTheFrameworkWithStartProject(t *testing.T) {
	workingDirectory := t.TempDir()

	standardOutput, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", nil, "login", "--help")

	if exitCode != 0 {
		t.Fatalf("exit = %d, stderr = %q", exitCode, errorOutput)
	}
	if strings.Contains(standardOutput, "or with start_project") || !strings.Contains(standardOutput, "fixed") {
		t.Errorf("help = %q, want no \"or with start_project\" and a word about the fixed framework", standardOutput)
	}
}

// T6 (S01-038..046): after the user edits the framework in config.json of a signed project, the real binary stops the
// next stage with exit 6, also without a person, and changes neither the contract nor the state.
func TestAChangedFrameworkStopsTheNextStageWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := waveFourIntakeDraft(t)
	_, signErrors, signExit := runForgeWithEnvironment(t, workingDirectory, environment, "intent", "sign")
	if signExit != 0 {
		t.Fatalf("sign exited %d: %s", signExit, signErrors)
	}
	configPath := filepath.Join(workingDirectory, ".forge", "config.json")
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &config); err != nil || config.Framework == "" {
		t.Fatalf("config after signing = %+v (%v), want the framework saved", config, err)
	}
	config.Framework = "crewai"
	configBytes, err := json.Marshal(config)
	if err != nil {
		t.Fatalf("could not write the config: %v", err)
	}
	if err := os.WriteFile(configPath, configBytes, 0o600); err != nil {
		t.Fatalf("could not edit config.json: %v", err)
	}
	intentBefore := readForgeFile(t, workingDirectory, "intent.yaml")
	stateBefore := readForgeFile(t, workingDirectory, "state.json")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "design", "--variants", "2")

	if exitCode != 6 || !strings.Contains(errorOutput, "crewai") {
		t.Errorf("exit = %d, stderr = %q; want 6 and the new framework named", exitCode, errorOutput)
	}
	if !bytes.Equal(intentBefore, readForgeFile(t, workingDirectory, "intent.yaml")) || !bytes.Equal(stateBefore, readForgeFile(t, workingDirectory, "state.json")) {
		t.Error("the stopped stage changed intent.yaml or state.json")
	}
}
