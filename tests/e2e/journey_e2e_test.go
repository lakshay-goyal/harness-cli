//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// journeySecretValue is planted in the environment as FORGE_TEST_PLANTED_KEY; no step may print it (R08).
const journeySecretValue = "sk-ant-journey-000000000000000000000000"

// requireNodeForJourney skips the test with "node >= 22.18 not available" when node is missing or older (D06).
func requireNodeForJourney(t *testing.T) {
	t.Helper()

	output, nodeError := exec.Command("node", "--version").Output()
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

// T07 (R06, R08, E05, E06, E07): the PRD journey from an idea to a scheduled run, on the real binary with fakes.
// T08 (R07, E04): without Node >= 22.18 the same test skips with "node >= 22.18 not available".
func TestUserJourneyFromIdeaToScheduledRun(t *testing.T) {
	requireNodeForJourney(t)
	dir := t.TempDir()
	waveEightSeedClaimPage(t, dir, waveNinePageText)
	evalFixtureSetting := waveNineWriteBuildFixtures(t, dir)
	environment := scriptedWaveEightEnvironment(t, dir, waveNineMergedScript(t), evalFixtureSetting,
		"FORGE_TEST_PLANTED_KEY="+journeySecretValue, "TZ=UTC",
		"ANTHROPIC_API_KEY="+journeySecretValue, "GOOGLE_SHEETS_TOKEN=journey-sheets-token", "X_API_TOKEN=journey-x-token",
		"FORGE_CRONTAB_COMMAND=/nonexistent/crontab", "FORGE_LAUNCHCTL_COMMAND=/nonexistent/launchctl")
	answers := writeAllGatesApprovedAnswers(t, dir)

	// Step 1: forge new.
	newOutput := journeyStep(t, dir, environment, 0, "new", waveNineGoal, "--answers", answers)
	if !strings.Contains(newOutput, "Done:") || !strings.Contains(newOutput, "forge deploy") {
		t.Errorf("expected a Done: line naming forge deploy:\n%s", newOutput)
	}

	// Step 2: forge status.
	statusOutput := journeyStep(t, dir, environment, 0, "status")
	for _, phase := range []string{"verify", "simulate"} {
		if !strings.Contains(waveNineStatusLine(statusOutput, phase), "passed") {
			t.Errorf("expected %s passed:\n%s", phase, statusOutput)
		}
	}

	// Step 3: forge report.
	journeyStep(t, dir, environment, 0, "report")
	// The page is written next to the report JSON, in .forge/reports (D12); the project folder is checked too.
	pages, _ := filepath.Glob(filepath.Join(dir, ".forge", "reports", "verify-*.html"))
	projectPages, _ := filepath.Glob(filepath.Join(dir, "reports", "verify-*.html"))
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

	// Step 5: forge runs start.
	startOutput := journeyStep(t, dir, environment, 0, "runs", "start")
	runDirectories, _ := filepath.Glob(filepath.Join(dir, ".forge", "runs", "*"))
	if len(runDirectories) != 1 {
		t.Fatalf("expected one run folder, got %v", runDirectories)
	}
	if !strings.Contains(startOutput, "succeeded") && !strings.Contains(startOutput, "waiting_approval") {
		t.Errorf("expected succeeded or waiting_approval:\n%s", startOutput)
	}

	// Step 6: forge runs.
	runsOutput := journeyStep(t, dir, environment, 0, "runs")
	if !strings.Contains(runsOutput, filepath.Base(runDirectories[0])) {
		t.Errorf("expected the run id %s in:\n%s", filepath.Base(runDirectories[0]), runsOutput)
	}

	// Step 7: forge monitor.
	alertsPath := filepath.Join(dir, ".forge", "monitor", "alerts.jsonl")
	alertsBefore, _ := os.ReadFile(alertsPath)
	journeyStep(t, dir, environment, 0, "monitor")
	if alertsAfter, _ := os.ReadFile(alertsPath); string(alertsAfter) != string(alertsBefore) {
		t.Errorf("monitor must not add an alert line:\n%s", alertsAfter)
	}

	// Step 8: forge undeploy.
	journeyStep(t, dir, environment, 0, "undeploy")
	if count := journeySchedulerEntryCount(t, dir); count != 0 {
		t.Errorf("expected no scheduler entry after undeploy, got %d", count)
	}
}
