package app_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	app "harness_cli/internal/app"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// B1: one invocation run id keeps the event log, work, proof and summary together; the summary counts events
// emitted by child run ids such as intake and the quote verifier.
func TestAppRunSummaryCountsEventsOfIntakeAndQuoteRuns(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	application, err := app.NewApplication(types.Config{ForgeDirectory: t.TempDir() + "/.forge"},
		forgeStore, projectStore, testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("NewApplication: %v", err)
	}
	if err := sharedrepositories.NewProjectRepository(forgeStore).SaveProjectState(&sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "demo", Goal: "g", Phase: sharedmodels.PhaseBuild,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{}, Gates: []sharedmodels.GateRecord{},
		CreatedAt: testutil.FixedTime, UpdatedAt: testutil.FixedTime,
	}); err != nil {
		t.Fatalf("SaveProjectState: %v", err)
	}
	events := []types.Event{
		{RunID: "run-20261128T090000-111111", Type: eventadapters.EventTypeQuestion, Data: json.RawMessage(`{"question_id":"q1","text":"q"}`)},
		{RunID: "run-20261128T090000-222222", Type: eventadapters.EventTypeQuestion, Data: json.RawMessage(`{"question_id":"q2","text":"q"}`)},
		{RunID: "run-20261128T090000-222222", Type: eventadapters.EventTypeToolCall, Data: json.RawMessage(`{"tool_use_id":"t1","tool_name":"WebFetch","input":{}}`)},
		{RunID: "run-20261128T090000-222222", Type: eventadapters.EventTypeGateDecision, Data: json.RawMessage(`{"tool_name":"Write","decision":"deny","reason":"no"}`)},
		{RunID: "run-20261128T090000-333333", Type: eventadapters.EventTypeRepair, Data: json.RawMessage(`{"cause":"lint","attempt":1}`)},
		{RunID: "run-20261128T090000-444444", Type: eventadapters.EventTypeRunFinished, Data: json.RawMessage(`{"session_id":"s1","stop_reason":"completed","usage":{"model":"m","input_tokens":100,"output_tokens":20,"cost_usd":0.25,"cost_source":"openrouter_cost"}}`)},
	}
	for _, event := range events {
		if err := application.EventLogService.Emit(event); err != nil {
			t.Fatalf("Emit %s: %v", event.Type, err)
		}
	}
	summary, err := application.RunSummaryService.WriteRunSummary(application.EventRunID, nil)
	if err != nil {
		t.Fatalf("WriteRunSummary: %v", err)
	}
	if summary.Questions != 2 || summary.WebCalls != 1 || summary.DeniedCalls != 1 || summary.Repairs != 1 ||
		summary.Tokens.Input != 100 || summary.Tokens.Output != 20 || summary.CostUSD == nil || *summary.CostUSD != 0.25 ||
		summary.CostSource != types.CostSourceOpenRouterCost {
		t.Fatalf("summary = %+v, want all child run events counted", summary)
	}
	if exists, _ := forgeStore.FileExists("runs/" + application.EventRunID + "/summary.json"); !exists {
		t.Error("summary.json is not under the invocation run folder")
	}
	for _, child := range []string{"run-20261128T090000-111111", "run-20261128T090000-222222", "run-20261128T090000-333333", "run-20261128T090000-444444"} {
		if exists, _ := forgeStore.FileExists("runs/" + child + "/events.jsonl"); exists {
			t.Errorf("event log scattered to child run folder %s", child)
		}
	}
}
