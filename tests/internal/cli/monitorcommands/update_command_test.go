package monitorcommands_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"

	monitorcommands "harness_cli/internal/cli/monitorcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
)

// updateCommandTestUpdateID is the update id of the spec §4.1 example.
const updateCommandTestUpdateID = "upd-20261128T090000-0a1b2c"

// updateCommandCanaryOutput is the exact §4.8 text after `forge update "<change>"` reaches the canary.
const updateCommandCanaryOutput = "Update upd-20261128T090000-0a1b2c: v2.0.0 (major) is in canary, 0 of 3 good runs; v1.2.0 stays pinned.\n" +
	"changed: draft, publish_linkedin\n" +
	"re-verified in L1: publish_linkedin, record\n" +
	"report: reports/verify-2026-11-28T09-00.json\n" +
	"shadow: 15 expected differences, 0 unexpected\n" +
	"next: forge update --check\n"

// updateCommandAcceptQuestion is the question the fake service asks to prove where prompts go.
var updateCommandAcceptQuestion = sharedmodels.Question{
	ID:      "update_accept",
	Text:    "Accept v2.0.0 after the shadow run? UPDATEQUESTIONMARKER",
	Kind:    sharedmodels.QuestionKindConfirm,
	Default: sharedmodels.ConfirmAnswerNo,
}

// updateCommandFakeService records every call and answers scripted results and errors.
type updateCommandFakeService struct {
	calls           []string
	updateRequests  []types.UpdateRequest
	updateResult    monitormodels.UpdateResult
	updateError     error
	checkResult     monitormodels.UpdateResult
	checkError      error
	abortResult     monitormodels.UpdateResult
	abortError      error
	reinstallResult monitormodels.UpdateResult
	reinstallError  error
	askQuestion     bool
	answers         []sharedmodels.Answer
}

func (service *updateCommandFakeService) Update(ctx context.Context, change string, prompter types.Prompter) (monitormodels.UpdateResult, error) {
	return service.UpdateWithRequest(ctx, types.UpdateRequest{Change: change}, prompter)
}

func (service *updateCommandFakeService) UpdateWithRequest(ctx context.Context, request types.UpdateRequest, prompter types.Prompter) (monitormodels.UpdateResult, error) {
	service.calls = append(service.calls, "update")
	service.updateRequests = append(service.updateRequests, request)
	if service.askQuestion {
		answer, err := prompter.Ask(updateCommandAcceptQuestion)
		if err != nil {
			return monitormodels.UpdateResult{}, err
		}
		service.answers = append(service.answers, answer)
	}
	return service.updateResult, service.updateError
}

func (service *updateCommandFakeService) CheckUpdate(ctx context.Context) (monitormodels.UpdateResult, error) {
	service.calls = append(service.calls, "check")
	return service.checkResult, service.checkError
}

func (service *updateCommandFakeService) AbortUpdate(ctx context.Context) (monitormodels.UpdateResult, error) {
	service.calls = append(service.calls, "abort")
	return service.abortResult, service.abortError
}

func (service *updateCommandFakeService) ReinstallLiveVersion(ctx context.Context, prompter types.Prompter) (monitormodels.UpdateResult, error) {
	service.calls = append(service.calls, "reinstall")
	return service.reinstallResult, service.reinstallError
}

// updateCommandCanaryResult is the result of an update that reached the canary (spec §4.1 and §4.8 example).
func updateCommandCanaryResult() monitormodels.UpdateResult {
	return monitormodels.UpdateResult{
		UpdateID:           updateCommandTestUpdateID,
		Status:             monitormodels.UpdateStatusCanary,
		LiveVersion:        "v1.2.0",
		CandidateVersion:   "v2.0.0",
		Bump:               designmodels.VersionBumpMajor,
		ChangedNodeIDs:     []string{"draft", "publish_linkedin"},
		ScopedNodeIDs:      []string{"publish_linkedin", "record"},
		ReportPath:         "reports/verify-2026-11-28T09-00.json",
		Shadow:             &monitormodels.ShadowComparison{BaselineStatus: "pass", CandidateStatus: "pass", ExpectedDifferences: 15, UnexpectedDifferences: 0, Differences: []monitormodels.ShadowDifference{}, Passed: true},
		CanaryRunsRequired: 3,
		GoodCanaryRuns:     0,
	}
}

// updateCommandResultWith is the canary result with another status and good-run count.
func updateCommandResultWith(status string, goodCanaryRuns int) monitormodels.UpdateResult {
	result := updateCommandCanaryResult()
	result.Status = status
	result.GoodCanaryRuns = goodCanaryRuns
	return result
}

// updateCommandDecodeOneObject decodes stdout as exactly one JSON object, or fails the test.
func updateCommandDecodeOneObject(t *testing.T, stdout string) map[string]any {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(stdout))
	var object map[string]any
	if err := decoder.Decode(&object); err != nil {
		t.Fatalf("expected one JSON object on stdout, got %q (%v)", stdout, err)
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		t.Fatalf("expected nothing after the JSON object, got %q", stdout)
	}
	if !strings.Contains(stdout, "\n  \"") {
		t.Errorf("expected indented JSON, got %q", stdout)
	}
	return object
}

// T30 (R40; spec E40; finder E04, E05): any argument mix other than exactly one of a change, --check, --abort and
// --reinstall, or --trigger/--detail/--claims without a change, is exit 2 field arguments before the service runs;
// --trigger, --detail and --claims C7,C12 reach the UpdateRequest.
func TestUpdateCommandRejectsBadArgumentCombinations(t *testing.T) {
	badArguments := [][]string{
		{},
		{"a", "--check"},
		{"a", "b"},
		{"--claims", "C7"},
		{"--trigger", "monitor_alert"},
		{"--detail", "why"},
		{"--check", "--abort"},
		{"--reinstall", "--check"},
		{"--abort", "--reinstall"},
		{"--trigger", "monitor_alert", "--check"},
		{"--detail", "why", "--reinstall"},
		{"--claims", "C7", "--abort"},
		{"--json"},
	}
	for _, arguments := range badArguments {
		t.Run(strings.Join(arguments, " "), func(t *testing.T) {
			updateService := &updateCommandFakeService{updateResult: updateCommandCanaryResult()}

			result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Fatalf("expected exit 2, got %d (stderr %q)", result.ExitCode, result.Stderr)
			}
			if !strings.Contains(result.Stderr, "invalid arguments") || result.Stdout != "" {
				t.Errorf("expected one invalid arguments error and no stdout, got %q and %q", result.Stderr, result.Stdout)
			}
			if len(updateService.calls) != 0 {
				t.Errorf("expected the service never called, got %v", updateService.calls)
			}
		})
	}

	t.Run("flags reach the request", func(t *testing.T) {
		updateService := &updateCommandFakeService{updateResult: updateCommandCanaryResult()}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--trigger", "research_expiry", "--detail", "claims went stale", "--claims", "C7,C12", "research claims C7 and C12 changed")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if len(updateService.updateRequests) != 1 {
			t.Fatalf("expected one update request, got %+v", updateService.updateRequests)
		}
		request := updateService.updateRequests[0]
		if request.Change != "research claims C7 and C12 changed" || request.TriggerKind != "research_expiry" || request.TriggerDetail != "claims went stale" {
			t.Errorf("expected the change, trigger and detail passed through, got %+v", request)
		}
		if strings.Join(request.ChangedClaims, ",") != "C7,C12" {
			t.Errorf("expected ChangedClaims [C7 C12], got %#v", request.ChangedClaims)
		}
	})

	t.Run("a change alone", func(t *testing.T) {
		updateService := &updateCommandFakeService{updateResult: updateCommandCanaryResult()}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "also post to LinkedIn")

		if result.ExitCode != sharederrors.ExitCodeSuccess || len(updateService.updateRequests) != 1 {
			t.Fatalf("expected one update, got exit %d and %+v", result.ExitCode, updateService.updateRequests)
		}
		request := updateService.updateRequests[0]
		if request.Change != "also post to LinkedIn" || request.TriggerKind != "" || request.TriggerDetail != "" || len(request.ChangedClaims) != 0 {
			t.Errorf("expected only the change, got %+v", request)
		}
	})
}

// T31 (R01, R34, R35, R37, R41; spec E41; finder E37): the canary summary, the --check and --abort lines and the
// --json object are printed exactly; with --json stdout holds only the JSON object and the prompter writes to stderr.
func TestUpdateCommandPrintsCanarySummaryAndJSON(t *testing.T) {
	t.Run("canary summary", func(t *testing.T) {
		updateService := &updateCommandFakeService{updateResult: updateCommandCanaryResult()}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "also post to LinkedIn")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != updateCommandCanaryOutput {
			t.Errorf("unexpected output\n%s\nwant\n%s", result.Stdout, updateCommandCanaryOutput)
		}
	})

	lineCases := []struct {
		name      string
		arguments []string
		service   *updateCommandFakeService
		want      string
	}{
		{name: "check waiting", arguments: []string{"--check"}, service: &updateCommandFakeService{checkResult: updateCommandResultWith(monitormodels.UpdateStatusCanary, 1)}, want: "Canary of v2.0.0: 1 of 3 good runs; no monitor tripped.\n"},
		{name: "check promoted", arguments: []string{"--check"}, service: &updateCommandFakeService{checkResult: updateCommandResultWith(monitormodels.UpdateStatusPromoted, 3)}, want: "Promoted v2.0.0: it is live (was v1.2.0).\n"},
		{name: "abort", arguments: []string{"--abort"}, service: &updateCommandFakeService{abortResult: updateCommandResultWith(monitormodels.UpdateStatusAborted, 0)}, want: "Aborted update upd-20261128T090000-0a1b2c; v1.2.0 serves.\n"},
	}
	for _, testCase := range lineCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(testCase.service), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != testCase.want {
				t.Errorf("expected exit 0 and %q, got %d and %q (stderr %q)", testCase.want, result.ExitCode, result.Stdout, result.Stderr)
			}
		})
	}

	t.Run("E41 check --json while waiting", func(t *testing.T) {
		updateService := &updateCommandFakeService{checkResult: updateCommandResultWith(monitormodels.UpdateStatusCanary, 1)}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--check", "--json")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		object := updateCommandDecodeOneObject(t, result.Stdout)
		if object["update_id"] != updateCommandTestUpdateID || object["status"] != "canary" || object["candidate_version"] != "v2.0.0" {
			t.Errorf("expected the snake_case result fields, got %v", object)
		}
		if object["good_canary_runs"] != float64(1) || object["canary_runs_required"] != float64(3) {
			t.Errorf("expected 1 of 3 good runs, got %v and %v", object["good_canary_runs"], object["canary_runs_required"])
		}
		for _, key := range []string{"live_version", "bump", "changed_node_ids", "scoped_node_ids", "report_path", "shadow", "cause", "reasons"} {
			if _, found := object[key]; !found {
				t.Errorf("expected the key %s in the JSON object", key)
			}
		}
	})

	t.Run("finder E37 prompts go to stderr with --json", func(t *testing.T) {
		updateService := &updateCommandFakeService{updateResult: updateCommandCanaryResult(), askQuestion: true}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "yes\n", "also post to LinkedIn", "--json")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		object := updateCommandDecodeOneObject(t, result.Stdout)
		if object["status"] != "canary" {
			t.Errorf("expected the canary result, got %v", object)
		}
		if strings.Contains(result.Stdout, "UPDATEQUESTIONMARKER") || !strings.Contains(result.Stderr, "UPDATEQUESTIONMARKER") {
			t.Errorf("expected the question on stderr only, got stdout %q and stderr %q", result.Stdout, result.Stderr)
		}
		if len(updateService.answers) != 1 || strings.Join(updateService.answers[0].Values, ",") != sharedmodels.ConfirmAnswerYes {
			t.Errorf("expected the answer read from the command's stdin, got %+v", updateService.answers)
		}
	})
}

// T32 (R33, R41; finder E48): a rollback prints its result (text or JSON) first and then the error once with exit 6;
// any other error prints nothing on stdout, also with --json.
func TestUpdateCommandPrintsRollbackBeforeError(t *testing.T) {
	rolledBackResult := updateCommandResultWith(monitormodels.UpdateStatusRolledBack, 1)
	rolledBackResult.Cause = monitormodels.UpdateCauseMonitorTrip
	rolledBackResult.Reasons = []string{"llm_cost: month to date 112% of budget"}
	rolledBackError := monitorerrors.NewErrUpdateRolledBack("v2.0.0", monitormodels.UpdateCauseMonitorTrip, rolledBackResult.Reasons)

	t.Run("text", func(t *testing.T) {
		updateService := &updateCommandFakeService{checkResult: rolledBackResult, checkError: rolledBackError}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--check")

		wantOutput := "Rolled back: v2.0.0 was stopped (monitor_trip); v1.2.0 serves again.\n- llm_cost: month to date 112% of budget\n"
		if result.Stdout != wantOutput {
			t.Errorf("unexpected output %q, want %q", result.Stdout, wantOutput)
		}
		if result.ExitCode != sharederrors.ExitCodeCheckFailed || result.Stderr != "Error: "+rolledBackError.Error()+"\n" {
			t.Errorf("expected exit 6 and the error once, got %d and %q", result.ExitCode, result.Stderr)
		}
	})

	t.Run("json", func(t *testing.T) {
		updateService := &updateCommandFakeService{checkResult: rolledBackResult, checkError: rolledBackError}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--check", "--json")

		object := updateCommandDecodeOneObject(t, result.Stdout)
		if object["status"] != "rolled_back" || object["cause"] != "monitor_trip" {
			t.Errorf("expected the rolled back result, got %v", object)
		}
		if result.ExitCode != sharederrors.ExitCodeCheckFailed || strings.Count(result.Stderr, "Error: ") != 1 {
			t.Errorf("expected exit 6 and the error once, got %d and %q", result.ExitCode, result.Stderr)
		}
	})

	otherErrors := []struct {
		name      string
		arguments []string
		service   *updateCommandFakeService
		wantExit  int
	}{
		{name: "check with no update", arguments: []string{"--check"}, service: &updateCommandFakeService{checkError: monitorerrors.NewErrNoUpdateInProgress()}, wantExit: sharederrors.ExitCodeNotFound},
		{name: "check --json with no update", arguments: []string{"--check", "--json"}, service: &updateCommandFakeService{checkError: monitorerrors.NewErrNoUpdateInProgress()}, wantExit: sharederrors.ExitCodeNotFound},
		{name: "update --json refused", arguments: []string{"x", "--json"}, service: &updateCommandFakeService{updateError: monitorerrors.NewErrUpdateNeedsLiveDeployment(deploymodels.DeploymentStatusCanary)}, wantExit: sharederrors.ExitCodeGateNotPassed},
	}
	for _, testCase := range otherErrors {
		t.Run(testCase.name, func(t *testing.T) {
			result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(testCase.service), "", testCase.arguments...)

			if result.ExitCode != testCase.wantExit || result.Stdout != "" || strings.Count(result.Stderr, "Error: ") != 1 {
				t.Errorf("expected exit %d, no stdout and one error line, got %d, %q and %q", testCase.wantExit, result.ExitCode, result.Stdout, result.Stderr)
			}
		})
	}
}

// V01, D76: an abort that brought a version back which cannot run yet says so after its result, with the repair command;
// --json has the same text.
func TestUpdateCommandAbortPrintsTheWarningOfTheRestoredVersion(t *testing.T) {
	aborted := updateCommandResultWith(monitormodels.UpdateStatusAborted, 0)
	aborted.Warning = "its Python environment is not ready; run forge update --reinstall"
	updateService := &updateCommandFakeService{abortResult: aborted}

	result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--abort")

	if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasSuffix(result.Stdout, "Warning: its Python environment is not ready; run forge update --reinstall.\n") {
		t.Errorf("exit = %d, stdout = %q; want the warning last", result.ExitCode, result.Stdout)
	}
	jsonResult := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--abort", "--json")
	if warning := updateCommandDecodeOneObject(t, jsonResult.Stdout)["warning"]; warning != aborted.Warning {
		t.Errorf("warning = %v, want %q", warning, aborted.Warning)
	}
}

// T38 (R06, R40, R45, R47; spec E44): --reinstall prints the reinstalled or nothing-to-do line, refuses a change next
// to it with exit 2, and the live-mismatch error of a plain update reaches the user once with exit 4.
func TestUpdateCommandReinstallPrintsResult(t *testing.T) {
	reinstalled := monitormodels.UpdateResult{UpdateID: updateCommandTestUpdateID, Status: monitormodels.UpdateStatusReinstalled, LiveVersion: "v1.2.0", CandidateVersion: "v1.2.0", ReportPath: "reports/verify-2026-11-28T09-00.json", CanaryRunsRequired: 3}
	repaired := monitormodels.UpdateResult{Status: monitormodels.UpdateStatusRepaired, LiveVersion: "v1.2.0", CandidateVersion: "v1.2.0"}
	upToDate := monitormodels.UpdateResult{Status: monitormodels.UpdateStatusUpToDate, LiveVersion: "v1.2.0", CandidateVersion: "v1.2.0"}
	lineCases := []struct {
		name   string
		result monitormodels.UpdateResult
		want   string
	}{
		{name: "reinstalled", result: reinstalled, want: "Reinstalled v1.2.0: it is deployed again (canary of 3 runs); report: reports/verify-2026-11-28T09-00.json.\n"},
		{name: "only the Python packages", result: repaired, want: "Installed the Python packages of the deployed version again; its next run can start.\n"},
		{name: "up to date", result: upToDate, want: "Nothing to reinstall: v1.2.0 is already deployed.\n"},
	}
	for _, testCase := range lineCases {
		t.Run(testCase.name, func(t *testing.T) {
			updateService := &updateCommandFakeService{reinstallResult: testCase.result}

			result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--reinstall")

			if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != testCase.want {
				t.Errorf("expected exit 0 and %q, got %d and %q (stderr %q)", testCase.want, result.ExitCode, result.Stdout, result.Stderr)
			}
			if strings.Join(updateService.calls, ",") != "reinstall" {
				t.Errorf("expected one ReinstallLiveVersion call, got %v", updateService.calls)
			}
		})
	}

	t.Run("reinstall with a change", func(t *testing.T) {
		updateService := &updateCommandFakeService{reinstallResult: upToDate}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "--reinstall", "x")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, "invalid arguments") || len(updateService.calls) != 0 {
			t.Errorf("expected exit 2 field arguments before the service, got %d, %q and %v", result.ExitCode, result.Stderr, updateService.calls)
		}
	})

	t.Run("E44 update after a rollback", func(t *testing.T) {
		mismatch := monitorerrors.NewErrUpdateLiveMismatch("the deployment", "versions/v1.1.0/meta.json", strings.Repeat("9f", 32), strings.Repeat("4d", 32))
		updateService := &updateCommandFakeService{updateError: mismatch}

		result := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "x")

		if result.ExitCode != sharederrors.ExitCodeConflict || result.Stdout != "" || result.Stderr != "Error: "+mismatch.Error()+"\n" {
			t.Errorf("expected exit 4 and the mismatch error once, got %d, %q and %q", result.ExitCode, result.Stdout, result.Stderr)
		}
	})
}

// 012 slice 8, round 2: the user reads which schema names Forge corrected; without a correction nothing is printed.
func TestUpdateCommandPrintsTheCorrectedSchemaNames(t *testing.T) {
	result := updateCommandCanaryResult()
	result.SchemaNote = "Schema names corrected: digest is now Digest."
	updateService := &updateCommandFakeService{updateResult: result}

	output := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "publish on LinkedIn too")

	if output.ExitCode != sharederrors.ExitCodeSuccess || !strings.Contains(output.Stdout, "\nSchema names corrected: digest is now Digest.\nnext: forge update --check\n") {
		t.Errorf("expected the line before the next step, got %+v", output)
	}
}

// 012 slice 8 review 2, R02: every warning of the proposal is printed on its own line before the next step.
func TestUpdateCommandPrintsTheWarnings(t *testing.T) {
	result := updateCommandCanaryResult()
	result.Warnings = []string{"lint warning L0-17 nodes[1].on_fail: the generated project ignores this text"}
	updateService := &updateCommandFakeService{updateResult: result}

	output := clitest.RunCommand(t, monitorcommands.NewUpdateCommand(updateService), "", "publish on LinkedIn too")

	if !strings.Contains(output.Stdout, "\nWarning: lint warning L0-17 nodes[1].on_fail: the generated project ignores this text\nnext: forge update --check\n") {
		t.Errorf("expected the warning line before the next step, got %+v", output)
	}
}
