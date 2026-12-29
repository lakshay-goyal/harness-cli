package shared_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// summaryTestRedactor redacts with the real secret scanner.
type summaryTestRedactor struct{}

func (summaryTestRedactor) RedactText(text string) string {
	return shared.RedactText(text, shared.NewSecretScanner())
}

func summaryTestEvent(t *testing.T, runID string, seq int64, elapsedMS int64, eventType string, payload any) types.Event {
	t.Helper()
	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	return types.Event{
		At:            time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC).Add(time.Duration(elapsedMS) * time.Millisecond),
		RunID:         runID,
		Type:          eventType,
		Data:          data,
		SchemaVersion: 2,
		Seq:           seq,
		ElapsedMS:     elapsedMS,
	}
}

func newSummaryTestService(t *testing.T) (types.RunSummaryService, *storage.MemoryFileStore) {
	t.Helper()
	store := storage.NewMemoryFileStore()
	state := &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          "demo", Goal: "g", Phase: sharedmodels.PhaseBuild,
		Phases:     map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{},
		Gates:      []sharedmodels.GateRecord{},
		Difficulty: &sharedmodels.ComplexityScore{Number: 2, Points: 5, Reasons: []sharedmodels.ComplexityReason{}, SetBy: sharedmodels.ComplexitySetByForge},
		CreatedAt:  testutil.FixedTime, UpdatedAt: testutil.FixedTime,
	}
	if err := sharedrepositories.NewProjectRepository(store).SaveProjectState(state); err != nil {
		t.Fatal(err)
	}
	if err := intakerepositories.NewIntentRepository(store).SaveIntent(&intakemodels.IntentContract{
		SchemaVersion: 1, Goal: "g", Target: &sharedmodels.ProductTarget{Framework: "crewai"},
		Trigger: intakemodels.IntentTrigger{Type: "manual"}, SuccessCriteria: []intakemodels.SuccessCriterion{},
	}); err != nil {
		t.Fatal(err)
	}
	if err := researchrepositories.NewResearchRepository(store).AppendClaims([]researchmodels.Claim{{ID: "C1"}, {ID: "C2"}}); err != nil {
		t.Fatal(err)
	}
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "spec", Intent: "intent", Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes: []designmodels.SpecNode{{ID: "draft", Kind: designmodels.NodeKindLLM, RateLimit: "research://claims/C1"}},
	}
	if err := designrepositories.NewSpecRepository(store).SaveSpec("spec.yaml", spec); err != nil {
		t.Fatal(err)
	}
	proofStore := verifyrepositories.NewRunProofRepository(store)
	if err := proofStore.SaveProofSheet("run-summary", &verifymodels.ProofSheet{
		SchemaVersion: 1, Product: "x", Framework: "crewai", FrameworkSteps: 1,
		Rows: []verifymodels.ProofRow{
			{ID: "a", Label: "a", Status: verifymodels.ProofStatusPassed},
			{ID: "b", Label: "b", Status: verifymodels.ProofStatusPassed},
			{ID: "c", Label: "c", Status: verifymodels.ProofStatusPassed},
			{ID: "d", Label: "d", Status: verifymodels.ProofStatusPassed},
			{ID: "e", Label: "e", Status: verifymodels.ProofStatusPassed},
			{ID: "f", Label: "f", Status: verifymodels.ProofStatusPassed},
			{ID: "real_email", Label: "real", Status: verifymodels.ProofStatusNotDone},
		},
	}); err != nil {
		t.Fatal(err)
	}
	eventRepository := sharedrepositories.NewEventRepository(store)
	cost := 0.31
	events := []types.Event{
		summaryTestEvent(t, "run-summary", 1, 0, eventadapters.EventTypeRunStarted, types.RunStartedData{ProfileName: "builder", Model: "m"}),
		summaryTestEvent(t, "run-summary", 2, 1000, eventadapters.EventTypeQuestion, types.QuestionData{QuestionID: "q1", Text: "q"}),
		summaryTestEvent(t, "run-summary", 3, 2000, eventadapters.EventTypeQuestion, types.QuestionData{QuestionID: "q2", Text: "q"}),
		summaryTestEvent(t, "run-summary", 4, 3000, eventadapters.EventTypeQuestion, types.QuestionData{QuestionID: "q3", Text: "q"}),
		summaryTestEvent(t, "run-summary", 5, 4000, eventadapters.EventTypeQuestion, types.QuestionData{QuestionID: "q4", Text: "q"}),
		summaryTestEvent(t, "run-summary", 6, 60000, eventadapters.EventTypeWaitingForUser, types.WaitingForUserData{QuestionID: "q1", State: "ended", Result: "answered", WaitedMS: 60000}),
		summaryTestEvent(t, "run-summary", 7, 70000, eventadapters.EventTypeToolCall, types.ToolCallData{ToolUseID: "t1", ToolName: "WebFetch", Input: json.RawMessage(`{}`)}),
		summaryTestEvent(t, "run-summary", 8, 80000, eventadapters.EventTypeToolCall, types.ToolCallData{ToolUseID: "t2", ToolName: "WebSearch", Input: json.RawMessage(`{}`)}),
		summaryTestEvent(t, "run-summary", 9, 90000, eventadapters.EventTypeToolCall, types.ToolCallData{ToolUseID: "t3", ToolName: "web_search", Input: json.RawMessage(`{}`)}),
		summaryTestEvent(t, "run-summary", 10, 100000, eventadapters.EventTypeToolCall, types.ToolCallData{ToolUseID: "t4", ToolName: "Bash", Input: json.RawMessage(`{}`)}),
		summaryTestEvent(t, "run-summary", 11, 110000, eventadapters.EventTypeGateDecision, types.GateDecisionData{ToolName: "Write", Decision: "deny", Reason: "no"}),
		summaryTestEvent(t, "run-summary", 12, 120000, eventadapters.EventTypeRepair, types.RepairData{Cause: "lint", Attempt: 1}),
		summaryTestEvent(t, "run-summary", 13, 130000, eventadapters.EventTypeFrameworkCheck, map[string]string{"stage": "build", "expected": "typescript", "found": "typescript", "source": "config.json", "result": "ok"}),
		summaryTestEvent(t, "run-summary", 14, 140000, eventadapters.EventTypeFrameworkCheck, map[string]string{"stage": "verify", "expected": "typescript", "found": "typescript", "source": "config.json", "result": "ok"}),
		summaryTestEvent(t, "run-summary", 15, 300000, eventadapters.EventTypeRunFinished, types.RunFinishedData{
			ProfileName: "builder", SessionID: "sess-1", StopReason: "completed",
			Usage:      types.Usage{Model: "m", InputTokens: 100, OutputTokens: 50, CacheReadTokens: 10, CacheWriteTokens: 5, CostUSD: 0.31, CostSource: types.CostSourceOpenRouterListPrice},
			RunCostUSD: &cost, SessionCostUSD: &cost,
		}),
	}
	for index := range events {
		events[index].Seq = int64(index + 1) // keep the stored lines in the intended order
		if err := eventRepository.AppendEvent(events[index]); err != nil {
			t.Fatalf("append event %d: %v", index, err)
		}
	}
	service := shared.NewRunSummaryService(types.RunSummaryDependencies{
		SummaryRepository:  sharedrepositories.NewRunSummaryRepository(store),
		EventRepository:    eventRepository,
		ProjectRepository:  sharedrepositories.NewProjectRepository(store),
		IntentRepository:   intakerepositories.NewIntentRepository(store),
		ResearchRepository: researchrepositories.NewResearchRepository(store),
		SpecRepository:     designrepositories.NewSpecRepository(store),
		ProofRepository:    proofStore,
		Redactor:           summaryTestRedactor{},
	})
	return service, store
}

// T5 (S08-037): summary.json has exactly the documented schema and fields, for each run result.
func TestRunSummaryWritesExactSchemaAndFields(t *testing.T) {
	service, store := newSummaryTestService(t)

	summary, err := service.WriteRunSummary("run-summary", nil)
	if err != nil {
		t.Fatalf("WriteRunSummary: %v", err)
	}
	if summary.Result != sharedmodels.RunResultReady || summary.Target != "crewai" || summary.Complexity != 2 ||
		summary.FrameworkChecks != "2 of 2" || summary.MinutesWorking != 4 || summary.MinutesWaiting != 1 ||
		summary.CostUSD == nil || *summary.CostUSD != 0.31 || summary.CostSource != types.CostSourceOpenRouterListPrice ||
		summary.Tokens.Input != 100 || summary.Tokens.Output != 50 || summary.Tokens.Cached != 15 ||
		summary.Questions != 4 || summary.WebCalls != 3 || summary.FactsUsed != 1 || summary.FactsKept != 2 ||
		summary.DeniedCalls != 1 || summary.Repairs != 1 ||
		summary.Proof.Passed != 6 || summary.Proof.Failed != 0 || summary.Proof.NotRun != 1 {
		t.Fatalf("unexpected summary %+v", summary)
	}
	raw, err := store.ReadFile("runs/run-summary/summary.json")
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	expectedTop := []string{"schema_version", "run_id", "target", "complexity", "framework_checks", "result",
		"minutes_working", "minutes_waiting", "cost_usd", "cost_source", "unknown_cost_tokens", "codex_calls", "codex_tokens",
		"tokens", "questions", "web_calls",
		"calls_by_tool", "repeats_avoided", "refused_calls", "answers_by_place",
		"facts_used", "facts_kept", "denied_calls", "repairs", "proof"}
	if len(fields) != len(expectedTop) {
		t.Fatalf("summary fields = %v, want exactly %v", mapKeys(fields), expectedTop)
	}
	for _, key := range expectedTop {
		if _, found := fields[key]; !found {
			t.Errorf("summary is missing field %q", key)
		}
	}
	var tokens map[string]json.RawMessage
	if err := json.Unmarshal(fields["tokens"], &tokens); err != nil || len(tokens) != 3 {
		t.Errorf("tokens = %s (%v), want input, output, cached", fields["tokens"], err)
	}
	for _, key := range []string{"input", "output", "cached"} {
		if _, found := tokens[key]; !found {
			t.Errorf("tokens is missing %q", key)
		}
	}
	var proof map[string]json.RawMessage
	if err := json.Unmarshal(fields["proof"], &proof); err != nil || len(proof) != 3 {
		t.Errorf("proof = %s (%v), want passed, failed, not_run", fields["proof"], err)
	}
	for _, key := range []string{"passed", "failed", "not_run"} {
		if _, found := proof[key]; !found {
			t.Errorf("proof is missing %q", key)
		}
	}

	needsYou, err := service.BuildRunSummary("run-summary", sharederrors.NewErrGateNotApproved("intent_signed", "intake", ""))
	if err != nil || needsYou.Result != sharedmodels.RunResultNeedsYou {
		t.Errorf("needs_you result = %+v (%v)", needsYou, err)
	}
	failed, err := service.BuildRunSummary("run-summary", errors.New("boom"))
	if err != nil || failed.Result != sharedmodels.RunResultFailed {
		t.Errorf("failed result = %+v (%v)", failed, err)
	}
}

func mapKeys(fields map[string]json.RawMessage) []string {
	keys := []string{}
	for key := range fields {
		keys = append(keys, key)
	}
	sortStrings(keys)
	return keys
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}

// T5 (D118): a secret never reaches summary.json.
func TestRunSummaryRedactsSecrets(t *testing.T) {
	store := storage.NewMemoryFileStore()
	secret := "sk-ant-api03-" + strings.Repeat("a1B2", 10)
	if err := intakerepositories.NewIntentRepository(store).SaveIntent(&intakemodels.IntentContract{
		SchemaVersion: 1, Goal: "g", Target: &sharedmodels.ProductTarget{Framework: secret},
		Trigger: intakemodels.IntentTrigger{Type: "manual"}, SuccessCriteria: []intakemodels.SuccessCriterion{},
	}); err != nil {
		t.Fatal(err)
	}
	service := shared.NewRunSummaryService(types.RunSummaryDependencies{
		SummaryRepository: sharedrepositories.NewRunSummaryRepository(store),
		EventRepository:   sharedrepositories.NewEventRepository(store),
		IntentRepository:  intakerepositories.NewIntentRepository(store),
		Redactor:          summaryTestRedactor{},
	})
	summary, err := service.WriteRunSummary("run-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := store.ReadFile("runs/run-secret/summary.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secret) || strings.Contains(summary.Target, secret) {
		t.Fatalf("summary holds the secret: %s", data)
	}
}

// M2: the summary reads events in readable mode and reports the corrupt lines it skipped.
func TestRunSummaryLogsSkippedCorruptLines(t *testing.T) {
	store := storage.NewMemoryFileStore()
	eventRepository := sharedrepositories.NewEventRepository(store)
	const runID = "run-summary-corrupt"
	event := summaryTestEvent(t, runID, 1, 0, eventadapters.EventTypeQuestion, types.QuestionData{QuestionID: "q1", Text: "q"})
	if err := eventRepository.AppendEvent(event); err != nil {
		t.Fatalf("AppendEvent: %v", err)
	}
	if err := store.AppendFile("runs/"+runID+"/events.jsonl", []byte("\n")); err != nil {
		t.Fatalf("AppendFile: %v", err)
	}
	var logText bytes.Buffer
	service := shared.NewRunSummaryService(types.RunSummaryDependencies{
		SummaryRepository: sharedrepositories.NewRunSummaryRepository(store),
		EventRepository:   eventRepository,
		Logger:            slog.New(slog.NewTextHandler(&logText, nil)),
	})
	summary, err := service.BuildRunSummary(runID, nil)
	if err != nil {
		t.Fatalf("BuildRunSummary: %v", err)
	}
	if summary.Questions != 1 {
		t.Errorf("questions = %d, want 1", summary.Questions)
	}
	if !strings.Contains(logText.String(), "skipped_lines=1") {
		t.Errorf("expected skipped_lines=1 in %q", logText.String())
	}
}

// M1: a shared run folder holds both the model_call of a judge/helper call and its core run_finished event; the
// summary counts that usage and cost once, while a separate builder run is still counted.
func TestRunSummaryDoesNotDoubleCountModelCallAndRunFinishedOfTheSameCall(t *testing.T) {
	store := storage.NewMemoryFileStore()
	eventRepository := sharedrepositories.NewEventRepository(store)
	judgeCost := 0.2
	judgeUsage := types.Usage{Model: "m", InputTokens: 100, OutputTokens: 50, CacheReadTokens: 7, CacheWriteTokens: 8, CostUSD: judgeCost, CostSource: types.CostSourceOpenRouterCost}
	builderCost := 0.5
	events := []types.Event{
		summaryTestEvent(t, "run-shared", 1, 0, eventadapters.EventTypeRunFinished, types.RunFinishedData{
			ProfileName: "judge", SessionID: "sess-judge", StopReason: "completed", Usage: judgeUsage, RunCostUSD: &judgeCost,
		}),
		summaryTestEvent(t, "run-shared", 2, 1000, eventadapters.EventTypeModelCall, types.ModelCallData{
			Role: "quote_verifier", Provider: eventadapters.ModelProviderCore, Model: "m", InputTokens: 100, OutputTokens: 50,
			Result: eventadapters.ModelCallResultOK, CostUSD: &judgeCost, CostSource: types.CostSourceOpenRouterCost,
		}),
		summaryTestEvent(t, "run-shared", 3, 2000, eventadapters.EventTypeRunFinished, types.RunFinishedData{
			ProfileName: "builder", SessionID: "sess-builder", StopReason: "completed",
			Usage:      types.Usage{Model: "m", InputTokens: 200, OutputTokens: 100, CacheReadTokens: 5, CostUSD: builderCost, CostSource: types.CostSourceOpenRouterCost},
			RunCostUSD: &builderCost,
		}),
	}
	for _, event := range events {
		if err := eventRepository.AppendEvent(event); err != nil {
			t.Fatalf("append event: %v", err)
		}
	}
	service := shared.NewRunSummaryService(types.RunSummaryDependencies{
		SummaryRepository: sharedrepositories.NewRunSummaryRepository(store),
		EventRepository:   eventRepository,
	})
	summary, err := service.WriteRunSummary("run-shared", nil)
	if err != nil {
		t.Fatalf("WriteRunSummary: %v", err)
	}
	if summary.Tokens.Input != 300 || summary.Tokens.Output != 150 || summary.Tokens.Cached != 20 ||
		summary.CostUSD == nil || *summary.CostUSD != 0.7 || summary.CostSource != types.CostSourceOpenRouterCost {
		t.Fatalf("summary = %+v, want judge call counted once plus builder run", summary)
	}
}
