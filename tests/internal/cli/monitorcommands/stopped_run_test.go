package monitorcommands_test

import (
	"strings"
	"testing"
	"time"

	monitorcommands "harness_cli/internal/cli/monitorcommands"

	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/deploymodels"
)

// m4: `forge runs` shows why a scheduled run was refused, as text and as JSON. Other runs look as before.
func TestRunsShowsTheReasonOfARefusedRun(t *testing.T) {
	startedAt := time.Date(2026, 11, 30, 12, 0, 2, 0, time.UTC)
	runQueryService := &deployCommandFakeRunQueryService{runs: []deploymodels.RunIndexEntry{
		{RunID: "run-2", Status: deploymodels.RunStatusRefused, Trigger: deploymodels.RunTriggerSchedule, ErrorCode: "framework_mismatch", Reason: "the signed contract is for n8n", StartedAt: startedAt},
		{RunID: "run-1", Status: deploymodels.RunStatusFailed, Trigger: deploymodels.RunTriggerSchedule, ErrorCode: "boom", Reason: "publish failed", StartedAt: startedAt},
	}}

	text := clitest.RunCommand(t, monitorcommands.NewRunsCommand(runQueryService, nil), "")
	asJSON := clitest.RunCommand(t, monitorcommands.NewRunsCommand(runQueryService, nil), "", "--json")

	expectedText := "run-2 refused schedule 2026-11-30T12:00:02Z framework_mismatch: the signed contract is for n8n\n" +
		"run-1 failed schedule 2026-11-30T12:00:02Z boom\n"
	if text.Stdout != expectedText {
		t.Errorf("text = %q, want %q", text.Stdout, expectedText)
	}
	if !strings.Contains(asJSON.Stdout, `"reason": "the signed contract is for n8n"`) || strings.Contains(asJSON.Stdout, "publish failed") {
		t.Errorf("JSON = %s, want only the refused run's reason", asJSON.Stdout)
	}
}
