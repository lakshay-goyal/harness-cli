package cli

import (
	"encoding/json"
	"reflect"
	"testing"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// T43 (R01, R02, R36, R40, §4.8; finder E43, E47): forge deploy sends local-cron by default, prints the three §4.8 lines
// (the secrets line only when there are names), --json prints one object, a bad or blank --target is exit 2, and a
// service error keeps its exit code with nothing on stdout.
func TestDeployCommandPrintsSummaryAndJSON(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment()}

		result := runCommandForTest(t, newDeployCommand(deployService), "")

		if result.ExitCode != apperrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		expected := "Deployed forge-1a2b3c4d5e6f with crontab (canary: 0 of 3 good runs)\n" +
			"Schedule: 0 9,13,18 * * 1-5 (Europe/Berlin, calendar)\n" +
			"Needs in the scheduler environment: ANTHROPIC_API_KEY, X_API_TOKEN\n"
		if result.Stdout != expected {
			t.Errorf("expected\n%s\ngot\n%s", expected, result.Stdout)
		}
		if !reflect.DeepEqual(deployService.deployTargets, []string{models.DeployTargetLocalCron}) {
			t.Errorf("expected the default target local-cron, got %v", deployService.deployTargets)
		}
	})

	t.Run("no secrets", func(t *testing.T) {
		deployment := deployCommandDeployment()
		deployment.RequiredSecrets = []string{}
		deployService := &deployCommandFakeDeployService{deployment: deployment}

		result := runCommandForTest(t, newDeployCommand(deployService), "")

		lines := deployCommandNormalisedLines(result.Stdout)
		if result.ExitCode != apperrors.ExitCodeSuccess || len(lines) != 2 {
			t.Errorf("expected two lines without the secrets line, got %q", result.Stdout)
		}
	})

	t.Run("json", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment()}

		result := runCommandForTest(t, newDeployCommand(deployService), "", "--json")

		if result.ExitCode != apperrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		object := deployCommandRequireOneJSONObject(t, result.Stdout)
		entryID := ""
		if err := json.Unmarshal(object["entry_id"], &entryID); err != nil || entryID != "forge-1a2b3c4d5e6f" {
			t.Errorf("expected entry_id forge-1a2b3c4d5e6f, got %q (%v) in %s", entryID, err, result.Stdout)
		}
		requiredSecrets := []string{}
		if err := json.Unmarshal(object["required_secrets"], &requiredSecrets); err != nil || !reflect.DeepEqual(requiredSecrets, []string{"ANTHROPIC_API_KEY", "X_API_TOKEN"}) {
			t.Errorf("expected required_secrets [ANTHROPIC_API_KEY X_API_TOKEN], got %v (%v) in %s", requiredSecrets, err, result.Stdout)
		}
	})

	for _, target := range []string{"n8n", ""} {
		t.Run("target "+target, func(t *testing.T) {
			deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment(), rejectBadTargets: true}

			result := runCommandForTest(t, newDeployCommand(deployService), "", "--target", target)

			if result.ExitCode != apperrors.ExitCodeInvalidInput || result.Stdout != "" {
				t.Errorf("expected exit 2 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
			}
		})
	}

	t.Run("service error", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{err: apperrors.NewErrGateNotApproved("simulation_accepted", "deploy", "none")}

		result := runCommandForTest(t, newDeployCommand(deployService), "")

		if result.ExitCode != apperrors.ExitCodeGateNotPassed || result.Stdout != "" {
			t.Errorf("expected exit 5 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})
}

// T44 (R16, §4.8; finder E43): forge undeploy prints `Undeployed <id> (<scheduler>)`; a service error keeps its exit
// code; an extra argument or --json is refused before the service runs.
func TestUndeployCommandPrintsResult(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		deployment := deployCommandDeployment()
		deployment.Status = models.DeploymentStatusUndeployed
		deployService := &deployCommandFakeDeployService{deployment: deployment}

		result := runCommandForTest(t, newUndeployCommand(deployService), "")

		if result.ExitCode != apperrors.ExitCodeSuccess || result.Stdout != "Undeployed forge-1a2b3c4d5e6f (crontab)\n" {
			t.Errorf("expected the undeploy line, got %d and %q (%q)", result.ExitCode, result.Stdout, result.Stderr)
		}
	})

	t.Run("nothing deployed", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{err: apperrors.NewErrDeploymentNotFound(".forge/deploy/deployment.json")}

		result := runCommandForTest(t, newUndeployCommand(deployService), "")

		if result.ExitCode != apperrors.ExitCodeNotFound || result.Stdout != "" {
			t.Errorf("expected exit 3 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})

	for _, arguments := range [][]string{{"extra"}, {"--json"}} {
		t.Run("refuses "+arguments[0], func(t *testing.T) {
			deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment()}

			result := runCommandForTest(t, newUndeployCommand(deployService), "", arguments...)

			if result.ExitCode == apperrors.ExitCodeSuccess || deployService.totalCalls() != 0 {
				t.Errorf("expected a failure before the service, got %d with %d calls", result.ExitCode, deployService.totalCalls())
			}
		})
	}
}
