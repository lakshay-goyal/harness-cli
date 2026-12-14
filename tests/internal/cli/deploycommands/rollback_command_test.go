package deploycommands_test

import (
	"reflect"
	"strings"
	"testing"

	deploycommands "harness_cli/internal/cli/deploycommands"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/deploy"
)

// versionCommandRollbackOutput is the exact output of a rollback from v1.3.0 to v1.2.0 (R29, D22).
const versionCommandRollbackOutput = "Rolled back: v1.2.0 is live again (was v1.3.0).\n" +
	"The deployed schedule still runs the installed project; forge update installs v1.2.0 into it.\n"

// versionCommandRollbackChange is the change the fake service returns for a rollback from v1.3.0 to v1.2.0.
func versionCommandRollbackChange() deploymodels.LiveVersionChange {
	return deploymodels.LiveVersionChange{Kind: deploymodels.LiveVersionChangeRollback, FromVersion: "v1.3.0", ToVersion: "v1.2.0", Cause: deploymodels.RollbackCauseUser}
}

// T33 (R29, D22; E15, E19, E32; finder E47, E61): forge rollback calls Rollback with cause user (and --to passed
// through, an empty --to meaning no target), prints both lines exactly, passes service errors through once, and
// refuses positional arguments before the service.
func TestRollbackCommandSwapsPointerAndPrints(t *testing.T) {
	requestCases := []struct {
		name        string
		arguments   []string
		wantRequest deploy.RollbackRequest
	}{
		{name: "no flag", arguments: []string{}, wantRequest: deploy.RollbackRequest{ToVersion: "", Cause: deploymodels.RollbackCauseUser}},
		{name: "--to", arguments: []string{"--to", "v1.2.0"}, wantRequest: deploy.RollbackRequest{ToVersion: "v1.2.0", Cause: deploymodels.RollbackCauseUser}},
		{name: "--to=", arguments: []string{"--to="}, wantRequest: deploy.RollbackRequest{ToVersion: "", Cause: deploymodels.RollbackCauseUser}},
	}
	for _, testCase := range requestCases {
		t.Run(testCase.name, func(t *testing.T) {
			versionService := &versionCommandFakeService{rollbackChange: versionCommandRollbackChange()}

			result := clitest.RunCommand(t, deploycommands.NewRollbackCommand(versionService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if result.Stdout != versionCommandRollbackOutput {
				t.Errorf("unexpected output %q, want %q", result.Stdout, versionCommandRollbackOutput)
			}
			if !reflect.DeepEqual(versionService.rollbackRequests, []deploy.RollbackRequest{testCase.wantRequest}) {
				t.Errorf("expected one request %+v, got %+v", testCase.wantRequest, versionService.rollbackRequests)
			}
		})
	}

	errorCases := []struct {
		name         string
		serviceError error
		wantExitCode int
	}{
		{name: "never live", serviceError: &deployerrors.ErrVersionNeverLive{Version: "v1.3.0"}, wantExitCode: sharederrors.ExitCodeGateNotPassed},
		{name: "nothing live", serviceError: &deployerrors.ErrNoLiveVersion{}, wantExitCode: sharederrors.ExitCodeNotFound},
	}
	for _, testCase := range errorCases {
		t.Run(testCase.name, func(t *testing.T) {
			versionService := &versionCommandFakeService{rollbackError: testCase.serviceError}

			result := clitest.RunCommand(t, deploycommands.NewRollbackCommand(versionService), "", "--to", "v1.3.0")

			if result.ExitCode != testCase.wantExitCode || result.Stdout != "" {
				t.Errorf("expected exit %d and no stdout, got %d and %q", testCase.wantExitCode, result.ExitCode, result.Stdout)
			}
			if result.Stderr != "Error: "+testCase.serviceError.Error()+"\n" {
				t.Errorf("expected the service error printed once, got %q", result.Stderr)
			}
		})
	}

	t.Run("positional argument", func(t *testing.T) {
		versionService := &versionCommandFakeService{rollbackChange: versionCommandRollbackChange()}

		result := clitest.RunCommand(t, deploycommands.NewRollbackCommand(versionService), "", "v1.2.0")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, "arguments") {
			t.Errorf("expected exit 2 naming arguments, got %d and %q", result.ExitCode, result.Stderr)
		}
		if len(versionService.rollbackRequests) != 0 {
			t.Errorf("expected no Rollback call, got %+v", versionService.rollbackRequests)
		}
	})
}

// T47 (§4.9, D18; finder E62): a flag error (an unknown flag, or --to without a value) is a usage error with exit 2,
// printed once, and the service is never called.
func TestHistoryAndRollbackCommandsRefuseBadFlags(t *testing.T) {
	testCases := []struct {
		name      string
		command   string
		arguments []string
	}{
		{name: "rollback --to without a value", command: "rollback", arguments: []string{"--to"}},
		{name: "rollback unknown flag", command: "rollback", arguments: []string{"--force"}},
		{name: "history --json", command: "history", arguments: []string{"--json"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			versionService := &versionCommandFakeService{history: versionCommandHistory(), rollbackChange: versionCommandRollbackChange()}
			command := deploycommands.NewHistoryCommand(versionService)
			if testCase.command == "rollback" {
				command = deploycommands.NewRollbackCommand(versionService)
			}

			result := clitest.RunCommand(t, command, "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%q)", result.ExitCode, result.Stderr)
			}
			if strings.Count(result.Stderr, "Error: ") != 1 || result.Stdout != "" {
				t.Errorf("expected one error line and no stdout, got %q and %q", result.Stderr, result.Stdout)
			}
			if versionService.historyCalls != 0 || len(versionService.rollbackRequests) != 0 {
				t.Error("expected no service call")
			}
		})
	}
}
