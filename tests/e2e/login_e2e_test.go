//go:build e2e

package e2e

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// saveE2EOpenRouterKey saves a fake OpenRouter key in <workingDirectory>/.forge, as `forge login` does once OpenRouter
// accepts a key (ADR 0008). The e2e tests never reach the network, so they do not run forge login itself.
func saveE2EOpenRouterKey(t *testing.T, workingDirectory string) {
	t.Helper()

	credentialsStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	if err := sharedrepositories.NewCredentialsRepository(credentialsStore).SaveCredentials(testutil.LoggedInCredentials()); err != nil {
		t.Fatalf("could not save the test OpenRouter key: %v", err)
	}
}

// runForgeWithStandardInput runs the built binary in workingDirectory with standardInput piped in.
func runForgeWithStandardInput(t *testing.T, workingDirectory string, standardInput string, arguments ...string) (string, string, int) {
	t.Helper()

	command := exec.CommandContext(t.Context(), forgeBinaryPath, arguments...)
	command.Dir = workingDirectory
	command.Env = withInternalCommands(forgeEnvironment(workingDirectory))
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

// ADR 0008: forge login with no key on standard input exits 2 and saves nothing (no network call is made).
func TestLoginWithoutAKeyExitsTwoAndSavesNothing(t *testing.T) {
	workingDirectory := t.TempDir()

	_, errorOutput, exitCode := runForgeWithStandardInput(t, workingDirectory, "\n", "login")

	if exitCode != 2 || !strings.Contains(errorOutput, "api key") {
		t.Errorf("expected exit 2 naming the api key, got %d: %s", exitCode, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "credentials.json")); !os.IsNotExist(err) {
		t.Errorf("expected no credentials file, got %v", err)
	}
}

// D1695: forge login asks for the model after the key; a model id that is not one exits 2 before any network call.
func TestLoginWithABadModelExitsTwoAndSavesNothing(t *testing.T) {
	workingDirectory := t.TempDir()

	standardOutput, errorOutput, exitCode := runForgeWithStandardInput(t, workingDirectory,
		"sk-or-v1-not-a-real-key-0123456789\ndeep seek; rm\n", "login")

	if exitCode != 2 || !strings.Contains(errorOutput, "model") || !strings.Contains(standardOutput, "Model for the forge agent") {
		t.Errorf("expected the model question and exit 2 naming the model, got %d: %s%s", exitCode, standardOutput, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "credentials.json")); !os.IsNotExist(err) {
		t.Errorf("expected no credentials file, got %v", err)
	}
}

// D1696: forge login asks for the framework after the model; one Forge cannot build exits 2 before any network call.
func TestLoginWithAnUnknownFrameworkExitsTwoAndSavesNothing(t *testing.T) {
	workingDirectory := t.TempDir()

	standardOutput, errorOutput, exitCode := runForgeWithStandardInput(t, workingDirectory,
		"sk-or-v1-not-a-real-key-0123456789\n\ncobol\n", "login")

	if exitCode != 2 || !strings.Contains(errorOutput, "framework") || !strings.Contains(standardOutput, "Framework Forge builds your workflows with") {
		t.Errorf("expected the framework question and exit 2 naming the framework, got %d: %s%s", exitCode, standardOutput, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "credentials.json")); !os.IsNotExist(err) {
		t.Errorf("expected no credentials file, got %v", err)
	}
}

// ADR 0008: a key typed as an argument is refused with exit 2 and never printed back.
func TestLoginWithTheKeyAsAnArgumentDoesNotPrintIt(t *testing.T) {
	workingDirectory := t.TempDir()
	typedKey := "sk-or-" + "v1-typed-on-the-command-line"

	standardOutput, errorOutput, exitCode := runForgeWithStandardInput(t, workingDirectory, "", "login", typedKey)

	if exitCode != 2 {
		t.Errorf("expected exit 2, got %d: %s", exitCode, errorOutput)
	}
	if strings.Contains(standardOutput+errorOutput, typedKey) {
		t.Errorf("the key was printed back:\n%s%s", standardOutput, errorOutput)
	}
}

// ADR 0008: with the real sidecar core and no saved key, a step that calls a model stops and says to run forge login.
func TestModelCallWithoutLoginSaysToRunForgeLogin(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory, "FORGE_CORE=sidecar-ts", "ANTHROPIC_API_KEY=a-shell-key-forge-must-not-use")
	waveFourInit(t, workingDirectory, environment)
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "intake", waveFourGoal, "--answers", answersPath)

	if exitCode == 0 || !strings.Contains(errorOutput, "run `forge login`") {
		t.Errorf("expected a failure that says to run forge login, got %d: %s", exitCode, errorOutput)
	}
}

// ADR 0008 (review F02): a command that calls no model never reads credentials.json, so a broken file does not
// print errors on every command, and forge login (which replaces it) still runs cleanly.
func TestCorruptCredentialsDoNotDisturbCommandsWithoutModelCalls(t *testing.T) {
	workingDirectory := t.TempDir()
	writeForgeFile(t, workingDirectory, "credentials.json", []byte("not json"))

	_, versionErrors, versionExit := runForgeWithStandardInput(t, workingDirectory, "", "version")
	_, loginErrors, loginExit := runForgeWithStandardInput(t, workingDirectory, "\n", "login")

	if versionExit != 0 || versionErrors != "" {
		t.Errorf("expected forge version to exit 0 with no stderr, got %d: %q", versionExit, versionErrors)
	}
	if loginExit != 2 || strings.Contains(loginErrors, "level=ERROR") {
		t.Errorf("expected forge login to reach its own check (exit 2) without log errors, got %d: %q", loginExit, loginErrors)
	}
}
