package deploycommands_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	deploycommands "harness_cli/internal/cli/deploycommands"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
)

// T43 (R01, R02, R36, R40, §4.8; finder E43, E47): forge deploy sends local-cron by default, prints the three §4.8 lines
// (the secrets line only when there are names), --json prints one object, a bad or blank --target is exit 2, and a
// service error keeps its exit code with nothing on stdout.
func TestDeployCommandPrintsSummaryAndJSON(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment()}

		result := clitest.RunCommand(t, deploycommands.NewDeployCommand(deployService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		expected := "Deployed forge-1a2b3c4d5e6f with crontab (canary: 0 of 3 good runs)\n" +
			"Schedule: 0 9,13,18 * * 1-5 (Europe/Berlin, calendar)\n" +
			"Needs in the scheduler environment: X_API_TOKEN\n"
		if result.Stdout != expected {
			t.Errorf("expected\n%s\ngot\n%s", expected, result.Stdout)
		}
		if !reflect.DeepEqual(deployService.deployTargets, []string{deploymodels.DeployTargetLocalCron}) {
			t.Errorf("expected the default target local-cron, got %v", deployService.deployTargets)
		}
	})

	t.Run("no secrets", func(t *testing.T) {
		deployment := deployCommandDeployment()
		deployment.RequiredSecrets = []string{}
		deployService := &deployCommandFakeDeployService{deployment: deployment}

		result := clitest.RunCommand(t, deploycommands.NewDeployCommand(deployService), "")

		lines := deployCommandNormalisedLines(result.Stdout)
		if result.ExitCode != sharederrors.ExitCodeSuccess || len(lines) != 2 {
			t.Errorf("expected two lines without the secrets line, got %q", result.Stdout)
		}
	})

	t.Run("json", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment()}

		result := clitest.RunCommand(t, deploycommands.NewDeployCommand(deployService), "", "--json")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		object := deployCommandRequireOneJSONObject(t, result.Stdout)
		entryID := ""
		if err := json.Unmarshal(object["entry_id"], &entryID); err != nil || entryID != "forge-1a2b3c4d5e6f" {
			t.Errorf("expected entry_id forge-1a2b3c4d5e6f, got %q (%v) in %s", entryID, err, result.Stdout)
		}
		requiredSecrets := []string{}
		if err := json.Unmarshal(object["required_secrets"], &requiredSecrets); err != nil || !reflect.DeepEqual(requiredSecrets, []string{"X_API_TOKEN"}) {
			t.Errorf("expected required_secrets [X_API_TOKEN], got %v (%v) in %s", requiredSecrets, err, result.Stdout)
		}
	})

	for _, target := range []string{"n8n", ""} {
		t.Run("target "+target, func(t *testing.T) {
			deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment(), rejectBadTargets: true}

			result := clitest.RunCommand(t, deploycommands.NewDeployCommand(deployService), "", "--target", target)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput || result.Stdout != "" {
				t.Errorf("expected exit 2 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
			}
		})
	}

	t.Run("service error", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{err: sharederrors.NewErrGateNotApproved("simulation_accepted", "deploy", "none")}

		result := clitest.RunCommand(t, deploycommands.NewDeployCommand(deployService), "")

		if result.ExitCode != sharederrors.ExitCodeGateNotPassed || result.Stdout != "" {
			t.Errorf("expected exit 5 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})
}

// T44 (R16, §4.8; finder E43): forge undeploy prints `Undeployed <id> (<scheduler>)`; a service error keeps its exit
// code; an extra argument or --json is refused before the service runs.
func TestUndeployCommandPrintsResult(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		deployment := deployCommandDeployment()
		deployment.Status = deploymodels.DeploymentStatusUndeployed
		deployService := &deployCommandFakeDeployService{deployment: deployment}

		result := clitest.RunCommand(t, deploycommands.NewUndeployCommand(deployService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "Undeployed forge-1a2b3c4d5e6f (crontab)\n" {
			t.Errorf("expected the undeploy line, got %d and %q (%q)", result.ExitCode, result.Stdout, result.Stderr)
		}
	})

	t.Run("nothing deployed", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{err: deployerrors.NewErrDeploymentNotFound(".forge/deploy/deployment.json")}

		result := clitest.RunCommand(t, deploycommands.NewUndeployCommand(deployService), "")

		if result.ExitCode != sharederrors.ExitCodeNotFound || result.Stdout != "" {
			t.Errorf("expected exit 3 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})

	for _, arguments := range [][]string{{"extra"}, {"--json"}} {
		t.Run("refuses "+arguments[0], func(t *testing.T) {
			deployService := &deployCommandFakeDeployService{deployment: deployCommandDeployment()}

			result := clitest.RunCommand(t, deploycommands.NewUndeployCommand(deployService), "", arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || deployService.totalCalls() != 0 {
				t.Errorf("expected a failure before the service, got %d with %d calls", result.ExitCode, deployService.totalCalls())
			}
		})
	}
}

// deployCommandS51Text is S51's §4.8 deploy summary of deployCommandDeployment.
const deployCommandS51Text = "Deployed forge-1a2b3c4d5e6f with crontab (canary: 0 of 3 good runs)\n" +
	"Schedule: 0 9,13,18 * * 1-5 (Europe/Berlin, calendar)\n" +
	"Needs in the scheduler environment: X_API_TOKEN\n"

// newDeployCommandFakeProbeDeployService wraps a fresh S51 fake that deploys deployCommandDeployment.
func newDeployCommandFakeProbeDeployService() *deployCommandFakeProbeDeployService {
	return &deployCommandFakeProbeDeployService{deployCommandFakeDeployService: &deployCommandFakeDeployService{deployment: deployCommandDeployment()}}
}

// T26 (S77 R26, R27; spec E23, E24; finder E56): without --probe the probe-aware command is S51's deploy byte for
// byte; --probe calls DeployWithProbe once and prints the probe block then S51's lines (or one ProbedDeploymentDTO);
// a probe failure prints the block when a record came back and returns the error; --probe on newDeployCommand is exit 9.
func TestDeployCommandProbeFlag(t *testing.T) {
	t.Run("E23 without --probe the output is S51's", func(t *testing.T) {
		service := newDeployCommandFakeProbeDeployService()

		result := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(service), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != deployCommandS51Text {
			t.Errorf("expected S51's output byte for byte, got %d and\n%s", result.ExitCode, result.Stdout)
		}
		if len(service.probeTargets) != 0 || !reflect.DeepEqual(service.deployTargets, []string{deploymodels.DeployTargetLocalCron}) {
			t.Errorf("expected one plain Deploy and no probe, got %v and %v", service.deployTargets, service.probeTargets)
		}
	})

	t.Run("E23 without --probe, --json is S51's object", func(t *testing.T) {
		probeAware := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(newDeployCommandFakeProbeDeployService()), "", "--json")
		plain := clitest.RunCommand(t, deploycommands.NewDeployCommand(&deployCommandFakeDeployService{deployment: deployCommandDeployment()}), "", "--json")

		if probeAware.ExitCode != sharederrors.ExitCodeSuccess || probeAware.Stdout != plain.Stdout {
			t.Errorf("expected the same JSON as S51, got\n%s\nand\n%s", probeAware.Stdout, plain.Stdout)
		}
	})

	t.Run("--probe text: the probe block, then S51's lines", func(t *testing.T) {
		service := newDeployCommandFakeProbeDeployService()
		service.probed = &deploymodels.ProbedDeployment{Probe: probeCommandPassedRecord(), Deployment: deployCommandDeployment()}

		result := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(service), "", "--probe")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != probeCommandPassedText+deployCommandS51Text {
			t.Errorf("expected the probe block then S51's lines, got %d and\n%s", result.ExitCode, result.Stdout)
		}
		if !reflect.DeepEqual(service.probeTargets, []string{deploymodels.DeployTargetLocalCron}) || len(service.deployTargets) != 0 {
			t.Errorf("expected one DeployWithProbe(local-cron) and no plain Deploy, got %v and %v", service.probeTargets, service.deployTargets)
		}
	})

	t.Run("--probe --json prints one ProbedDeploymentDTO", func(t *testing.T) {
		service := newDeployCommandFakeProbeDeployService()
		service.probed = &deploymodels.ProbedDeployment{Probe: probeCommandPassedRecord(), Deployment: deployCommandDeployment()}

		result := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(service), "", "--probe", "--json")

		object := deployCommandRequireOneJSONObject(t, result.Stdout)
		probe := map[string]json.RawMessage{}
		deployment := map[string]json.RawMessage{}
		if err := json.Unmarshal(object["probe"], &probe); err != nil || string(probe["run_id"]) != `"`+probeCommandRunID+`"` {
			t.Errorf("expected probe.run_id %s, got %s (%v)", probeCommandRunID, object["probe"], err)
		}
		if err := json.Unmarshal(object["deployment"], &deployment); err != nil || string(deployment["entry_id"]) != `"forge-1a2b3c4d5e6f"` {
			t.Errorf("expected deployment.entry_id forge-1a2b3c4d5e6f, got %s (%v)", object["deployment"], err)
		}
	})

	t.Run("--probe passes --target through", func(t *testing.T) {
		service := newDeployCommandFakeProbeDeployService()
		service.probeErr = sharederrors.NewErrInvalidInput("target", "must be local-cron")

		result := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(service), "", "--probe", "--target", "n8n")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || !reflect.DeepEqual(service.probeTargets, []string{"n8n"}) {
			t.Errorf("expected exit 2 after DeployWithProbe(n8n), got %d and %v", result.ExitCode, service.probeTargets)
		}
	})

	t.Run("a probe failure prints the block and is exit 6", func(t *testing.T) {
		service := newDeployCommandFakeProbeDeployService()
		service.probed = &deploymodels.ProbedDeployment{Probe: probeCommandFailedRecord()}
		service.probeErr = deployerrors.NewErrLiveProbeFailed(probeCommandRunID, deploymodels.LiveProbeStatusFailed, []string{"fetch_mentions scope_missing (unauthorized 403)"})

		result := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(service), "", "--probe")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed || result.Stdout != probeCommandFailedText {
			t.Errorf("expected exit 6 and only the probe block, got %d and\n%s", result.ExitCode, result.Stdout)
		}
	})

	t.Run("E22 a deploy error after a passed probe keeps its exit code", func(t *testing.T) {
		service := newDeployCommandFakeProbeDeployService()
		service.probed = &deploymodels.ProbedDeployment{Probe: probeCommandPassedRecord()}
		service.probeErr = deployerrors.NewErrAlreadyDeployed("forge-1a2b3c4d5e6f", deploymodels.DeploymentStatusLive)

		result := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(service), "", "--probe")

		if result.ExitCode != sharederrors.ExitCodeConflict || result.Stdout != probeCommandPassedText {
			t.Errorf("expected exit 4 after the probe block, got %d and\n%s", result.ExitCode, result.Stdout)
		}
	})

	noRecordCases := []struct {
		name      string
		arguments []string
	}{
		{name: "text", arguments: []string{"--probe"}},
		{name: "finder E56 json", arguments: []string{"--probe", "--json"}},
	}
	for _, noRecordCase := range noRecordCases {
		t.Run("a probe failure with no record prints nothing ("+noRecordCase.name+")", func(t *testing.T) {
			service := newDeployCommandFakeProbeDeployService()
			service.probeErr = deployerrors.NewErrLiveProbeSecretMissing([]string{"X_API_TOKEN"})

			result := clitest.RunCommand(t, deploycommands.NewDeployCommandWithProbe(service), "", noRecordCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeDependencyUnavailable || result.Stdout != "" {
				t.Errorf("expected exit 9 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
			}
		})
	}

	t.Run("E24 --probe on a command built without a probe service is exit 9 with no call", func(t *testing.T) {
		service := &deployCommandFakeDeployService{deployment: deployCommandDeployment()}

		result := clitest.RunCommand(t, deploycommands.NewDeployCommand(service), "", "--probe")

		var unavailableError *deployerrors.ErrLiveProbeUnavailable
		if result.ExitCode != sharederrors.ExitCodeDependencyUnavailable || result.Stdout != "" || service.totalCalls() != 0 {
			t.Errorf("expected exit 9, no stdout and no call, got %d, %q and %d calls", result.ExitCode, result.Stdout, service.totalCalls())
		}
		if !strings.Contains(result.Stderr, deployerrors.NewErrLiveProbeUnavailable().Error()) {
			t.Errorf("expected the %T message on stderr, got %q", unavailableError, result.Stderr)
		}
	})
}
