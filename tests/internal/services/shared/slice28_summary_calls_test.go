package shared_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/adapters/eventadapters"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// S08-038/S10-048: summary.json gains calls by tool, repeats avoided, refused calls and answers by place.
func TestSlice28SummaryCountsCallsByToolRepeatsRefusedAndAnswersByPlace(t *testing.T) {
	service, store := newSummaryTestService(t)
	eventRepository := sharedrepositories.NewEventRepository(store)

	events := []types.Event{
		summaryTestEvent(t, "run-summary", 101, 1000, eventadapters.EventTypeToolCall, types.ToolCallData{ToolUseID: "r1", ToolName: "read_page", Input: json.RawMessage(`{"url":"https://docs.crewai.com"}`)}),
		summaryTestEvent(t, "run-summary", 102, 2000, eventadapters.EventTypeToolCall, types.ToolCallData{ToolUseID: "r2", ToolName: "search_web", Input: json.RawMessage(`{"query":"crewai tokens"}`)}),
		summaryTestEvent(t, "run-summary", 103, 3000, eventadapters.EventTypeGateDecision,
			types.GateDecisionData{ToolName: "read_page", Decision: "deny", Reason: shared.ToolBudgetRepeatText + "\nCrewAI tokens"}),
		summaryTestEvent(t, "run-summary", 104, 4000, eventadapters.EventTypeGateDecision,
			types.GateDecisionData{ToolName: "write", Decision: "deny", Reason: shared.ToolBudgetLastTurnPrompt}),
		summaryTestEvent(t, "run-summary", 105, 5000, eventadapters.EventTypeAnswer,
			types.AnswerData{QuestionID: "Q1", Text: "Used tokens are in token_usage", Place: "official_page", Status: "answered"}),
		summaryTestEvent(t, "run-summary", 106, 6000, eventadapters.EventTypeAnswer,
			types.AnswerData{QuestionID: "Q2", Text: "not found", Place: "unknown", Status: "unknown"}),
	}
	for _, event := range events {
		if err := eventRepository.AppendEvent(event); err != nil {
			t.Fatalf("append event: %v", err)
		}
	}

	summary, err := service.BuildRunSummary("run-summary", nil)
	if err != nil {
		t.Fatalf("BuildRunSummary: %v", err)
	}

	if summary.CallsByTool["read_page"] != 1 || summary.CallsByTool["search_web"] != 1 {
		t.Errorf("expected calls by tool read_page=1 search_web=1, got %v", summary.CallsByTool)
	}
	if summary.RepeatsAvoided != 1 {
		t.Errorf("expected 1 repeat avoided, got %d", summary.RepeatsAvoided)
	}
	if summary.RefusedCalls != 3 {
		t.Errorf("expected 2 new plus 1 fixture refused calls, got %d", summary.RefusedCalls)
	}
	if summary.AnswersByPlace["official_page"] != 1 || summary.AnswersByPlace["unknown"] != 1 {
		t.Errorf("expected answers by place official_page=1 unknown=1, got %v", summary.AnswersByPlace)
	}
}
