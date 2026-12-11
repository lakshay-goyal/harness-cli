//go:build e2e

package e2e

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/testutil"
)

// journeySecretValue is planted in the environment as FORGE_TEST_PLANTED_KEY; no step may print it (R08).
const journeySecretValue = "sk-ant-journey-000000000000000000000000"

// journeyDeployedRunNotRunReason is why steps 5 and 6 of the journey do not run (orchestrator decision I).
const journeyDeployedRunNotRunReason = "NOT RUN: a deployed run-once executes live connectors; there is no fixture mode for deployed runs yet (open item)"

// requireNodeForJourney skips the test with "node >= 22.18 not available" when node is missing or older (D06).
func requireNodeForJourney(t *testing.T) {
	t.Helper()

	output, nodeError := exec.CommandContext(t.Context(), "node", "--version").Output()
	if nodeError != nil || !waveTwoVersionIsAtLeast(string(output), 22, 18) {
		t.Skip("node >= 22.18 not available")
	}
}

// journeyStep runs one forge command, checks its exit code and the secret rule, and returns stdout.
func journeyStep(t *testing.T, workingDirectory string, environment []string, wantExit int, arguments ...string) string {
	t.Helper()

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)

	if exitCode != wantExit {
		t.Fatalf("forge %v exited %d, want %d\nstdout: %s\nstderr: %s", arguments, exitCode, wantExit, standardOutput, errorOutput)
	}
	if strings.Contains(standardOutput, journeySecretValue) || strings.Contains(errorOutput, journeySecretValue) {
		t.Errorf("forge %v printed the planted secret", arguments)
	}
	if strings.Contains(standardOutput, testutil.TestOpenRouterAPIKey) || strings.Contains(errorOutput, testutil.TestOpenRouterAPIKey) {
		t.Errorf("forge %v printed the saved OpenRouter key", arguments)
	}
	if strings.Contains(standardOutput, `"kind":`) {
		t.Errorf("forge %v printed a JSONL line; only forge exec does", arguments)
	}
	return standardOutput
}

// journeySchedulerEntryCount reads the fake deployer's state file and counts its entries.
func journeySchedulerEntryCount(t *testing.T, workingDirectory string) int {
	t.Helper()

	content, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "deploy", "fake_scheduler.json"))
	if err != nil {
		t.Fatalf("could not read the fake scheduler file: %v", err)
	}
	var schedulerFile struct {
		Entries map[string]json.RawMessage `json:"entries"`
	}
	if err := json.Unmarshal(content, &schedulerFile); err != nil {
		t.Fatal(err)
	}
	return len(schedulerFile.Entries)
}

// journeyApprovedGates reads .forge/state.json and returns the names of the gates with an approved decision.
func journeyApprovedGates(t *testing.T, workingDirectory string) map[string]bool {
	t.Helper()

	var state struct {
		Gates []struct {
			Gate     string `json:"gate"`
			Decision string `json:"decision"`
		} `json:"gates"`
	}
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "state.json"), &state); err != nil {
		t.Fatalf("state.json is not JSON: %v", err)
	}
	approvedGates := map[string]bool{}
	for _, record := range state.Gates {
		if record.Decision == "approved" {
			approvedGates[record.Gate] = true
		}
	}
	return approvedGates
}

// journeyReadAlerts returns the alerts file text; a missing file is empty, any other read error fails the test.
func journeyReadAlerts(t *testing.T, alertsPath string) string {
	t.Helper()

	content, err := os.ReadFile(alertsPath)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatalf("could not read the alerts file: %v", err)
	}
	return string(content)
}

// T07 (R06, R08, E05, E06, E07): the PRD journey from an idea to a scheduled run, on the real binary with fakes.
// T08 (R07, E04): without Node >= 22.18 the same test skips with "node >= 22.18 not available".
func TestUserJourneyFromIdeaToScheduledRun(t *testing.T) {
	requireNodeForJourney(t)
	dir := t.TempDir()
	waveEightSeedClaimPage(t, dir, waveNinePageText)
	evalFixtureSetting := waveNineWriteBuildFixtures(t, dir)
	environment := scriptedWaveEightEnvironment(t, dir, waveNineMergedScript(t), evalFixtureSetting,
		"FORGE_TEST_PLANTED_KEY="+journeySecretValue, "TZ=UTC",
		"GOOGLE_SHEETS_TOKEN=journey-sheets-token", "X_API_TOKEN=journey-x-token",
		"FORGE_CRONTAB_COMMAND=/nonexistent/crontab", "FORGE_LAUNCHCTL_COMMAND=/nonexistent/launchctl")
	answers := writeAllGatesApprovedAnswers(t, dir)
	saveE2EOpenRouterKey(t, dir) // the user ran forge login (ADR 0008)

	// Step 1: forge new.
	newOutput := journeyStep(t, dir, environment, 0, "new", waveNineGoal, "--answers", answers)
	if !strings.Contains(newOutput, "Done:") || !strings.Contains(newOutput, "forge deploy") {
		t.Errorf("expected a Done: line naming forge deploy:\n%s", newOutput)
	}
	for _, phase := range []string{"intake", "research", "design", "build", "verify", "simulate"} {
		if phaseStatus := waveSevenPhaseStatus(t, dir, environment, phase); phaseStatus != "passed" {
			t.Errorf("after forge new, expected %s passed, got %q", phase, phaseStatus)
		}
	}
	if deployStatus := waveSevenPhaseStatus(t, dir, environment, "deploy"); deployStatus != "pending" {
		t.Errorf("after forge new, expected deploy pending, got %q", deployStatus)
	}

	// Step 2: forge status.
	statusOutput := journeyStep(t, dir, environment, 0, "status")
	for _, phase := range []string{"verify", "simulate"} {
		if !strings.Contains(waveNineStatusLine(statusOutput, phase), "passed") {
			t.Errorf("expected %s passed:\n%s", phase, statusOutput)
		}
	}

	approvedGates := journeyApprovedGates(t, dir)
	for _, gateName := range []string{"verify_thresholds", "simulation_accepted"} {
		if !approvedGates[gateName] {
			t.Errorf("expected the gate %s approved, approved gates: %v", gateName, approvedGates)
		}
	}

	// Step 3: forge report.
	journeyStep(t, dir, environment, 0, "report")
	// The page is written next to the report JSON, in .forge/reports (D12); the project folder is checked too.
	pages, err := filepath.Glob(filepath.Join(dir, ".forge", "reports", "verify-*.html"))
	if err != nil {
		t.Fatal(err)
	}
	projectPages, err := filepath.Glob(filepath.Join(dir, "reports", "verify-*.html"))
	if err != nil {
		t.Fatal(err)
	}
	pages = append(pages, projectPages...)
	if len(pages) != 1 {
		t.Fatalf("expected one verify report page, got %v", pages)
	}
	pageText, err := os.ReadFile(pages[0])
	if err != nil || strings.Contains(string(pageText), "<script") {
		t.Errorf("the report page must exist and hold no <script (%v)", err)
	}

	// Step 4: forge deploy.
	journeyStep(t, dir, environment, 0, "deploy", "--target", "local-cron")
	if count := journeySchedulerEntryCount(t, dir); count != 1 {
		t.Errorf("expected one scheduler entry after deploy, got %d", count)
	}

	// Steps 5 and 6: a deployed run-once executes live connectors; there is no fixture mode for it yet (open item,
	// same as S53 T16). Step 6 lists the run id of step 5, so it cannot run without it. Both report NOT RUN.
	t.Run("step 5 runs start", func(t *testing.T) {
		t.Skip(journeyDeployedRunNotRunReason)
	})
	t.Run("step 6 runs", func(t *testing.T) {
		t.Skip(journeyDeployedRunNotRunReason)
	})

	// ADR 0008: the saved OpenRouter key is in credentials.json and nowhere else under .forge.
	journeyRequireKeyOnlyInCredentials(t, dir)

	// Step 7: forge monitor.
	alertsPath := filepath.Join(dir, ".forge", "monitor", "alerts.jsonl")
	alertsBefore := journeyReadAlerts(t, alertsPath)
	journeyStep(t, dir, environment, 0, "monitor")
	if alertsAfter := journeyReadAlerts(t, alertsPath); alertsAfter != alertsBefore {
		t.Errorf("monitor must not add an alert line:\n%s", alertsAfter)
	}

	// Step 8: forge undeploy.
	journeyStep(t, dir, environment, 0, "undeploy")
	if count := journeySchedulerEntryCount(t, dir); count != 0 {
		t.Errorf("expected no scheduler entry after undeploy, got %d", count)
	}
}

// journeyRequireKeyOnlyInCredentials fails when any file under .forge other than credentials.json holds the key.
func journeyRequireKeyOnlyInCredentials(t *testing.T, workingDirectory string) {
	t.Helper()

	forgeFolder := filepath.Join(workingDirectory, ".forge")
	walkError := filepath.WalkDir(forgeFolder, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filePath == filepath.Join(forgeFolder, "credentials.json") {
			return err
		}
		content, readError := os.ReadFile(filePath)
		if readError != nil {
			return readError
		}
		if strings.Contains(string(content), testutil.TestOpenRouterAPIKey) {
			t.Errorf("%s holds the saved OpenRouter key", filePath)
		}
		return nil
	})
	if walkError != nil {
		t.Fatalf("could not scan %s: %v", forgeFolder, walkError)
	}
}
