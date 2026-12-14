package deploycommands_test

import (
	"encoding/json"
	"reflect"
	"testing"

	deploycommands "harness_cli/internal/cli/deploycommands"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
)

// deployCommandApprovalRunID is the run of the S27 §4.6 approval example.
const deployCommandApprovalRunID = "run-20261201T180000-0a1b2c"

// deployCommandPending is one pending and one expired approval.
func deployCommandPending() []deploymodels.PendingApproval {
	return []deploymodels.PendingApproval{
		{RunID: deployCommandApprovalRunID, Entry: deploymodels.ApprovalEntry{NodeID: "approve", Status: deploymodels.ApprovalStatusPending, Channel: "cli",
			Summary: "would post to x: Shipping notes for week 49", Payload: json.RawMessage(`{"text":"Shipping notes for week 49"}`),
			RequestedAt: "2026-12-01T18:00:03.000Z", TimeoutAt: "2026-12-02T18:00:03.000Z"}},
		{RunID: "run-20261130T090000-bbbbbb", Expired: true, Entry: deploymodels.ApprovalEntry{NodeID: "publish", Status: deploymodels.ApprovalStatusPending, Channel: "cli",
			Summary: "would post to x: old", Payload: json.RawMessage(`{}`), RequestedAt: "2026-11-30T09:00:03.000Z", TimeoutAt: "2026-12-01T09:00:03.000Z"}},
	}
}

// T47 (R27, R28, R29, R36, §4.8; finder E43): `forge approvals` prints one line per pending approval with an
// `[expired]` suffix, `No pending approvals.` when there are none, and --json; `forge approve <id> --node approve`
// sends a cli approval and prints the outcome; `forge reject` sends the reason; reject without --reason and approve
// with 0 or 2 run ids are exit 2 before the service.
func TestApprovalCommandsListApproveAndReject(t *testing.T) {
	t.Run("list", func(t *testing.T) {
		approvalService := &deployCommandFakeApprovalService{pending: deployCommandPending()}

		result := clitest.RunCommand(t, deploycommands.NewApprovalsCommand(approvalService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got %d (%q)", result.ExitCode, result.Stderr)
		}
		expectedLines := []string{
			deployCommandApprovalRunID + ` approve cli "would post to x: Shipping notes for week 49" (expires 2026-12-02T18:00:03Z)`,
			`run-20261130T090000-bbbbbb publish cli "would post to x: old" (expires 2026-12-01T09:00:03Z) [expired]`,
		}
		if lines := deployCommandNormalisedLines(result.Stdout); !reflect.DeepEqual(lines, expectedLines) {
			t.Errorf("expected\n%q\ngot\n%q", expectedLines, lines)
		}
	})

	t.Run("none", func(t *testing.T) {
		result := clitest.RunCommand(t, deploycommands.NewApprovalsCommand(&deployCommandFakeApprovalService{pending: []deploymodels.PendingApproval{}}), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "No pending approvals.\n" {
			t.Errorf("expected `No pending approvals.`, got %q", result.Stdout)
		}
	})

	t.Run("json", func(t *testing.T) {
		result := clitest.RunCommand(t, deploycommands.NewApprovalsCommand(&deployCommandFakeApprovalService{pending: deployCommandPending()}), "", "--json")

		object := deployCommandRequireOneJSONObject(t, result.Stdout)
		var rows []map[string]json.RawMessage
		if err := json.Unmarshal(object["approvals"], &rows); err != nil || len(rows) != 2 || string(rows[1]["expired"]) != "true" {
			t.Errorf("expected two approval rows, the second expired, got %s (%v)", object["approvals"], err)
		}
	})

	t.Run("approve", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{outcome: deploymodels.RunOutcome{RunID: deployCommandApprovalRunID, Status: deploymodels.RunStatusSucceeded, Trigger: deploymodels.RunTriggerResume}}

		result := clitest.RunCommand(t, deploycommands.NewApproveCommand(deployService), "", deployCommandApprovalRunID, "--node", "approve")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "Approved "+deployCommandApprovalRunID+"/approve; run succeeded\n" {
			t.Errorf("expected the approve line, got %d and %q (%q)", result.ExitCode, result.Stdout, result.Stderr)
		}
		expected := []deploymodels.ApprovalDecision{{RunID: deployCommandApprovalRunID, NodeID: "approve", Decision: deploymodels.ApprovalStatusApproved, DecidedBy: deploymodels.ApprovalDeciderCLI}}
		if !reflect.DeepEqual(deployService.decisions, expected) {
			t.Errorf("expected %+v, got %+v", expected, deployService.decisions)
		}
	})

	t.Run("reject", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{outcome: deploymodels.RunOutcome{RunID: deployCommandApprovalRunID, Status: deploymodels.RunStatusFailed,
			Trigger: deploymodels.RunTriggerResume, FailedNode: "approve", ErrorCode: "approval_rejected"}}

		result := clitest.RunCommand(t, deploycommands.NewRejectCommand(deployService), "", deployCommandApprovalRunID, "--reason", "bad tone", "--node", "approve")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != "Rejected "+deployCommandApprovalRunID+"/approve; run failed (approval_rejected)\n" {
			t.Errorf("expected the reject line, got %d and %q (%q)", result.ExitCode, result.Stdout, result.Stderr)
		}
		expected := []deploymodels.ApprovalDecision{{RunID: deployCommandApprovalRunID, NodeID: "approve", Decision: deploymodels.ApprovalStatusRejected,
			DecidedBy: deploymodels.ApprovalDeciderCLI, Reason: "bad tone"}}
		if !reflect.DeepEqual(deployService.decisions, expected) {
			t.Errorf("expected %+v, got %+v", expected, deployService.decisions)
		}
	})

	t.Run("service error keeps its code", func(t *testing.T) {
		deployService := &deployCommandFakeDeployService{err: deployerrors.NewErrApprovalExpired(deployCommandApprovalRunID, "approve", "2026-12-02T18:00:03Z")}

		result := clitest.RunCommand(t, deploycommands.NewApproveCommand(deployService), "", deployCommandApprovalRunID, "--node", "approve")

		if result.ExitCode != sharederrors.ExitCodeConflict || result.Stdout != "" {
			t.Errorf("expected exit 4 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})

	refusedCases := []struct {
		name      string
		arguments []string
		reject    bool
	}{
		{name: "reject without --reason", arguments: []string{deployCommandApprovalRunID}, reject: true},
		{name: "approve without a run id", arguments: []string{}},
		{name: "approve with two run ids", arguments: []string{deployCommandApprovalRunID, "run-20261130T090000-bbbbbb"}},
	}
	for _, refusedCase := range refusedCases {
		t.Run(refusedCase.name, func(t *testing.T) {
			deployService := &deployCommandFakeDeployService{}
			command := deploycommands.NewApproveCommand(deployService)
			if refusedCase.reject {
				command = deploycommands.NewRejectCommand(deployService)
			}

			result := clitest.RunCommand(t, command, "", refusedCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput || deployService.totalCalls() != 0 {
				t.Errorf("expected exit 2 before the service, got %d (%q)", result.ExitCode, result.Stderr)
			}
		})
	}
}
