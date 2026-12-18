package monitor_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// Feature 012 slice 2 (D91 point 7): a proposal that is asked again leaves one repair event with its first problem.
func TestUpdateSendsARepairEventForABadProposal(t *testing.T) {
	kit := newUpdateTestKit(t)
	validProposal := updateTestProposalJSON(t, updateTestCandidateSpec(t))
	kit.core.replies = []updateCoreReply{{structuredOutput: ""}, {structuredOutput: validProposal}}

	_, err := kit.rawService(t).UpdateWithRequest(kit.ctx, types.UpdateRequest{Change: updateTestChange}, kit.prompter)

	if err != nil {
		t.Fatalf("expected the repaired proposal to pass, got %v", err)
	}
	repairs := []types.RepairData{}
	for _, event := range kit.eventSink.Events {
		if event.Type != eventadapters.EventTypeRepair {
			continue
		}
		var repair types.RepairData
		if err := json.Unmarshal(event.Data, &repair); err != nil {
			t.Fatalf("expected repair data, got %s", event.Data)
		}
		repairs = append(repairs, repair)
	}
	if len(repairs) != 1 || repairs[0].Attempt != 1 || !strings.Contains(repairs[0].Cause, "no structured output") {
		t.Errorf("expected one repair event for the empty output, attempt 1, got %+v", repairs)
	}
}
