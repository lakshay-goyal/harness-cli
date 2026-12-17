package shared_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

func floatPointer(value float64) *float64 { return &value }

// T1: a resumed run with a priced source adds its own run cost to the build total, not the difference of SDK totals.
func TestRunFinishedWithACostSourceAddsTheRunCostAsItIs(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedSessionRecord(t, fileStore, "a", 0.4703936)
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())
	data := legalRunFinishedData()
	data.SessionID = "a-lint-repair"
	data.ResumedFromSessionID = "a"
	data.RunCostUSD = floatPointer(0.629404)
	data.SessionCostUSD = floatPointer(1.0997976)
	data.Usage = types.Usage{
		Model: "claude-opus-5-5", CostUSD: 0.629404, CostSource: "claude_list_price", SessionCostUSD: 1.0997976,
		SessionModels: []types.SessionModelUsage{{Model: "claude-opus-5-5", InputTokens: 122014, OutputTokens: 29965, CacheReadTokens: 62208}},
	}

	err := service.Emit(runFinishedEvent(t, data))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !costsAreClose(recorder.AddedCostsUSD, []float64{0.629404}) {
		t.Errorf("expected the run cost 0.629404 added, got %v", recorder.AddedCostsUSD)
	}
	savedRecord, err := service.FindSession("a-lint-repair")
	if err != nil {
		t.Fatalf("expected the session record, got %v", err)
	}
	requireCostClose(t, "saved session cost", 1.0997976, savedRecord.SessionCostUSD)
	if len(savedRecord.SessionModels) != 1 || savedRecord.SessionModels[0].InputTokens != 122014 {
		t.Errorf("expected the session models saved, got %+v", savedRecord.SessionModels)
	}
}

// T2: an unknown cost adds nothing to the build cost in USD, adds its tokens to the unknown total,
// and stores run_cost_usd and session_cost_usd as null in the event.
func TestRunFinishedWithAnUnknownCostCountsTokensAndStoresNull(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())
	data := legalRunFinishedData()
	data.Usage = types.Usage{Model: "mystery/model", InputTokens: 1200, OutputTokens: 300, CacheReadTokens: 500, CostSource: "unknown"}

	err := service.Emit(runFinishedEvent(t, data))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(recorder.AddedCostsUSD) != 0 {
		t.Errorf("expected no USD added, got %v", recorder.AddedCostsUSD)
	}
	if len(recorder.UnknownCostTokens) != 1 || recorder.UnknownCostTokens[0] != 2000 {
		t.Errorf("expected 2000 unknown tokens recorded once, got %v", recorder.UnknownCostTokens)
	}
	storedData := decodeDataObject(t, decodeEventLine(t, readEventLogLines(t, fileStore)[0]).Data)
	for _, key := range []string{"run_cost_usd", "session_cost_usd"} {
		value, present := storedData[key]
		if !present || value != nil {
			t.Errorf("expected %s stored as null, got %v (present %v)", key, value, present)
		}
	}
}

// T2: a failed record of unknown tokens is reported, like a failed record of USD.
func TestRunFinishedReportsAFailureToRecordUnknownTokens(t *testing.T) {
	recorder := &testutil.RecordingBuildCostRecorder{UnknownCostErr: testutil.ErrDiskFull}
	service := newTestEventLogService(storage.NewMemoryFileStore(), recorder, shared.NewPassThroughEventRedactor())
	data := legalRunFinishedData()
	data.Usage = types.Usage{Model: "mystery/model", InputTokens: 10, CostSource: "unknown"}

	err := service.Emit(runFinishedEvent(t, data))

	if err == nil {
		t.Fatal("expected an error when the unknown tokens cannot be recorded")
	}
}

// T6: a usage with a blank source (an old event) keeps the old rule: cumulative totals are differenced,
// and no unknown tokens are recorded.
func TestRunFinishedWithABlankCostSourceKeepsTheOldRule(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seedSessionRecord(t, fileStore, "sess-p", 0.30)
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newTestEventLogService(fileStore, recorder, shared.NewPassThroughEventRedactor())
	data := legalRunFinishedData()
	data.SessionID = "sess-q"
	data.ResumedFromSessionID = "sess-p"
	data.Usage.CostUSD = 0.45

	err := service.Emit(runFinishedEvent(t, data))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !costsAreClose(recorder.AddedCostsUSD, []float64{0.15}) || len(recorder.UnknownCostTokens) != 0 {
		t.Errorf("expected 0.15 added and no unknown tokens, got %v and %v", recorder.AddedCostsUSD, recorder.UnknownCostTokens)
	}
}

// T6: an old run_finished payload (no cost_source, no run_cost_usd) still decodes, with the new fields empty.
func TestOldRunFinishedDataDecodesWithEmptyCostFields(t *testing.T) {
	oldJSON := `{"profile_name":"researcher","session_id":"s","stop_reason":"completed","num_turns":3,"usage":{"model":"claude-opus-5-5","input_tokens":1,"output_tokens":2,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.5}}`

	var data types.RunFinishedData
	err := json.Unmarshal([]byte(oldJSON), &data)

	if err != nil {
		t.Fatalf("expected the old payload to decode, got %v", err)
	}
	if data.Usage.CostSource != "" || data.RunCostUSD != nil || data.SessionCostUSD != nil || data.Usage.CostUSD != 0.5 {
		t.Errorf("expected empty new fields and the old cost kept, got %+v", data)
	}
}

// Validation finding 1: a run whose cost is unknown is recorded even when not one token was counted, so no text shows $0.00.
func TestRunFinishedWithAnUnknownCostAndNoTokensIsStillRecorded(t *testing.T) {
	recorder := &testutil.RecordingBuildCostRecorder{}
	service := newTestEventLogService(storage.NewMemoryFileStore(), recorder, shared.NewPassThroughEventRedactor())
	data := legalRunFinishedData()
	data.Usage = types.Usage{Model: "qwen/qwen4-35b-a3b", CostSource: "unknown"}

	err := service.Emit(runFinishedEvent(t, data))

	if err != nil || len(recorder.UnknownCostTokens) != 1 || recorder.UnknownCostTokens[0] != 0 {
		t.Errorf("expected one unknown run with 0 tokens recorded, got %v (error %v)", recorder.UnknownCostTokens, err)
	}
}

// D51: only a cost OpenRouter named itself is recorded as exact.
func TestRunFinishedRecordsWhetherTheCostIsAnEstimate(t *testing.T) {
	testCases := []struct {
		costSource string
		isEstimate bool
	}{
		{costSource: types.CostSourceOpenRouterCost, isEstimate: false},
		{costSource: types.CostSourceOpenRouterListPrice, isEstimate: true},
		{costSource: types.CostSourceClaudeListPrice, isEstimate: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.costSource, func(t *testing.T) {
			recorder := &testutil.RecordingBuildCostRecorder{}
			service := newTestEventLogService(storage.NewMemoryFileStore(), recorder, shared.NewPassThroughEventRedactor())
			data := legalRunFinishedData()
			data.Usage = types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 10, CostUSD: 0.5, CostSource: testCase.costSource}

			err := service.Emit(runFinishedEvent(t, data))

			if err != nil || len(recorder.EstimateFlags) != 1 || recorder.EstimateFlags[0] != testCase.isEstimate {
				t.Errorf("expected estimate %v recorded, got %v (error %v)", testCase.isEstimate, recorder.EstimateFlags, err)
			}
		})
	}
}

// Validation finding 1: the Agent SDK keeps the tokens of a stopped run in the session, so they are added to the saved
// totals; the next run of the session must not pay for them again.
func TestStoppedRunAddsItsTokensToTheSavedSessionTotals(t *testing.T) {
	testCases := []struct {
		name           string
		costSource     string
		sessionCost    float64
		expectedCost   float64
		expectedTokens int
	}{
		{name: "known cost", costSource: types.CostSourceOpenRouterListPrice, sessionCost: 0.75, expectedCost: 0.75, expectedTokens: 1150},
		{name: "unknown cost keeps the saved session cost", costSource: types.CostSourceUnknown, expectedCost: 0.5, expectedTokens: 1150},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			savedRecord := &types.SessionRecord{SessionID: "sess-1", SessionCostUSD: 0.5,
				SessionModels: []types.SessionModelUsage{{Model: "anthropic/claude-opus-5.5", InputTokens: 1000}}}
			if err := sharedrepositories.NewSessionRepository(fileStore).SaveSession(savedRecord); err != nil {
				t.Fatalf("save the session: %v", err)
			}
			service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
			data := legalRunFinishedData()
			data.SessionID, data.ResumedFromSessionID = "sess-1", "sess-1"
			data.Usage = types.Usage{Model: "claude-opus-5-5", InputTokens: 150, CostUSD: 0.25, CostSource: testCase.costSource, SessionCostUSD: testCase.sessionCost}

			if err := service.Emit(runFinishedEvent(t, data)); err != nil {
				t.Fatalf("emit: %v", err)
			}

			record, err := service.FindSession("sess-1")
			if err != nil || len(record.SessionModels) != 1 || record.SessionModels[0].InputTokens != testCase.expectedTokens {
				t.Fatalf("expected one model with %d tokens, got %+v (error %v)", testCase.expectedTokens, record, err)
			}
			requireCostClose(t, "saved session cost", testCase.expectedCost, record.SessionCostUSD)
		})
	}
}

// V05 and V06: the saved record says where the session cost comes from, so the next run can tell a real total from an
// estimate and from an unknown one.
func TestRunFinishedSavesTheSourceOfTheSessionCost(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestEventLogService(fileStore, &testutil.RecordingBuildCostRecorder{}, shared.NewPassThroughEventRedactor())
	data := legalRunFinishedData()
	data.SessionID = "sess-1"
	data.Usage = types.Usage{Model: "qwen/qwen4-35b-a3b", InputTokens: 10, CostUSD: 0.5, CostSource: types.CostSourceOpenRouterCost, SessionCostSource: types.CostSourceUnknown}

	if err := service.Emit(runFinishedEvent(t, data)); err != nil {
		t.Fatalf("emit: %v", err)
	}

	record, err := service.FindSession("sess-1")
	if err != nil || record.SessionCostSource != types.CostSourceUnknown {
		t.Errorf("expected the unknown session cost saved, got %+v (error %v)", record, err)
	}
}
