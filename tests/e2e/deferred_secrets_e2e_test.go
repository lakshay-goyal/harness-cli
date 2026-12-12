//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Feature 006: forge new never asks for a secret. It stops after the build with .env and .env.example written,
// and forge resume runs verify and simulate once the user has filled .env.
func TestNewPausesAfterBuildUntilEnvIsFilledThenResumeRunsToSimulate(t *testing.T) {
	workingDirectory := t.TempDir()
	waveSixRequireNode(t)
	waveEightSeedClaimPage(t, workingDirectory, waveNinePageText)
	evalFixtureSetting := waveNineWriteBuildFixtures(t, workingDirectory)
	environment := scriptedWaveEightEnvironment(t, workingDirectory, waveNineMergedScript(t), evalFixtureSetting)
	answersPath := writeAllGatesApprovedAnswers(t, workingDirectory)

	newOutput, newErrors, newExit := runForgeWithEnvironment(t, workingDirectory, environment, "new", waveNineGoal, "--answers", answersPath)
	exampleText := readSecretsTestFile(t, filepath.Join(workingDirectory, ".env.example"))
	envText := readSecretsTestFile(t, filepath.Join(workingDirectory, ".env"))
	gitignoreText := readSecretsTestFile(t, filepath.Join(workingDirectory, ".gitignore"))
	filledEnv := strings.Replace(envText, "GOOGLE_SHEETS_TOKEN=\n", "GOOGLE_SHEETS_TOKEN=e2e-fake-sheets-token # filled by the user\n", 1)
	filledEnv = strings.Replace(filledEnv, "X_API_TOKEN=\n", "X_API_TOKEN=\"e2e-fake-x-token\"\n", 1)
	if err := os.WriteFile(filepath.Join(workingDirectory, ".env"), []byte(filledEnv), 0o600); err != nil {
		t.Fatal(err)
	}
	resumeOutput, resumeErrors, resumeExit := runForgeWithEnvironment(t, workingDirectory, environment, "resume", "--answers", answersPath)
	statusOutput, _, _ := runForgeWithEnvironment(t, workingDirectory, environment, "status")

	if newExit != 5 || !strings.Contains(newErrors, "paused at verify") {
		t.Fatalf("expected forge new to pause at verify with exit 5, got %d\nstdout: %s\nstderr: %s", newExit, newOutput, newErrors)
	}
	if !strings.Contains(newErrors, "GOOGLE_SHEETS_TOKEN, X_API_TOKEN") || !strings.Contains(newErrors, "forge resume") {
		t.Errorf("expected the pause to name the secrets and forge resume: %s", newErrors)
	}
	for _, name := range []string{"GOOGLE_SHEETS_TOKEN=", "X_API_TOKEN="} {
		if !strings.Contains(exampleText, name) || !strings.Contains(envText, name) {
			t.Errorf("expected %s in .env.example and .env:\n%s\n---\n%s", name, exampleText, envText)
		}
	}
	if !strings.Contains(gitignoreText, ".env") {
		t.Errorf("expected .env in .gitignore:\n%s", gitignoreText)
	}
	if resumeExit != 0 {
		t.Fatalf("expected forge resume to finish, got %d\nstdout: %s\nstderr: %s", resumeExit, resumeOutput, resumeErrors)
	}
	if !strings.Contains(waveNineStatusLine(statusOutput, "simulate"), "passed") {
		t.Errorf("expected simulate passed:\n%s", statusOutput)
	}
	for _, output := range []string{newOutput, newErrors, resumeOutput, resumeErrors, statusOutput} {
		if strings.Contains(output, "e2e-fake-sheets-token") || strings.Contains(output, "e2e-fake-x-token") {
			t.Errorf("a secret value reached the output:\n%s", output)
		}
	}
}

// readSecretsTestFile returns the text of a file the run must have written.
func readSecretsTestFile(t *testing.T, path string) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("expected %s to exist: %v", filepath.Base(path), err)
	}
	return string(content)
}
