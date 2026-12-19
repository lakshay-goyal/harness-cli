package verify_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
)

// Needs the repair event type and types.RepairData (feature 012, slice 2).

// T3 (S08-019): every repair try of the fix loop sends one repair event with the cause and the attempt number.
func TestRunFixLoopSendsOneRepairEventPerTry(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

	_, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	repairs := []types.RepairData{}
	for _, event := range fixture.eventSink.Events {
		if event.Type != eventadapters.EventTypeRepair {
			continue
		}
		var data types.RepairData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("event data is not RepairData: %s", event.Data)
		}
		repairs = append(repairs, data)
	}
	if len(repairs) != 1 {
		t.Fatalf("expected one repair event for the one try, got %+v", repairs)
	}
	if repairs[0].Attempt != 1 || repairs[0].Cause == "" {
		t.Errorf("expected attempt 1 and a cause, got %+v", repairs[0])
	}
	if !strings.Contains(repairs[0].Cause, "draft") {
		t.Errorf("expected the cause to name the failing node draft, got %q", repairs[0].Cause)
	}
}
