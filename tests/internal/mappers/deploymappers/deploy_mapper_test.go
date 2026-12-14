package deploymappers_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	deploymappers "harness_cli/internal/mappers/deploymappers"

	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/models/deploymodels"
)

// deployMapperRunID is the run id of the mapper fixtures.
const deployMapperRunID = "run-20261130T120002-0a1b2c"

// deployMapperJSONKeys returns the top-level keys of the value marshalled as JSON.
func deployMapperJSONKeys(t *testing.T, value any) map[string]json.RawMessage {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("could not marshal: %v", err)
	}
	keys := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatalf("could not read the JSON back: %v", err)
	}
	return keys
}

// T42 (R36, §4.7): every To…DTO copies the fields, prints times as RFC 3339 UTC (nil or zero → ""), keeps names only for
// secrets, uses snake_case JSON keys, and gives empty lists (not null) for no runs or approvals.
func TestDeployMapperBuildsDTOs(t *testing.T) {
	t.Run("deployment", func(t *testing.T) {
		liveAt := time.Date(2026, 12, 1, 10, 0, 0, 0, time.FixedZone("CET", 3600))
		deployment := &deploymodels.Deployment{
			SchemaVersion: 1, Target: deploymodels.DeployTargetLocalCron, Scheduler: "crontab", EntryID: "forge-1a2b3c4d5e6f",
			Status: deploymodels.DeploymentStatusCanary, Autonomy: "L2", CanaryRunsRequired: 3, GoodCanaryRuns: 1,
			Schedule: "0 9,13,18 * * 1-5", TimeZone: "Europe/Berlin", ScheduleMode: deploymodels.ScheduleModeCalendar, InstalledSchedule: "0 9,13,18 * * 1-5",
			DeployedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), RequiredSecrets: []string{"ANTHROPIC_API_KEY", "X_API_TOKEN"},
		}

		canaryDTO := deploymappers.ToDeploymentDTO(deployment)
		deployment.LiveAt = &liveAt
		liveDTO := deploymappers.ToDeploymentDTO(deployment)

		expected := deploydtos.DeploymentDTO{
			EntryID: "forge-1a2b3c4d5e6f", Scheduler: "crontab", Status: "canary", Autonomy: "L2", Schedule: "0 9,13,18 * * 1-5",
			TimeZone: "Europe/Berlin", ScheduleMode: "calendar", InstalledSchedule: "0 9,13,18 * * 1-5", GoodCanaryRuns: 1, CanaryRunsRequired: 3,
			RequiredSecrets: []string{"ANTHROPIC_API_KEY", "X_API_TOKEN"}, DeployedAt: "2026-11-28T09:00:00Z", LiveAt: "",
		}
		if !reflect.DeepEqual(canaryDTO, expected) {
			t.Errorf("expected %+v, got %+v", expected, canaryDTO)
		}
		if liveDTO.LiveAt != "2026-12-01T09:00:00Z" {
			t.Errorf("expected live_at in UTC, got %q", liveDTO.LiveAt)
		}
		keys := deployMapperJSONKeys(t, canaryDTO)
		for _, key := range []string{"entry_id", "scheduler", "status", "time_zone", "schedule_mode", "installed_schedule", "good_canary_runs", "canary_runs_required", "required_secrets", "deployed_at"} {
			if _, found := keys[key]; !found {
				t.Errorf("expected JSON key %q, got %v", key, keys)
			}
		}
		if _, found := keys["live_at"]; found {
			t.Errorf("expected live_at omitted when empty")
		}
	})

	t.Run("run outcome", func(t *testing.T) {
		outcome := deploymodels.RunOutcome{RunID: deployMapperRunID, Status: deploymodels.RunStatusWaitingApproval, Trigger: deploymodels.RunTriggerSchedule,
			Canary: true, AutoApproved: 2, DeploymentStatus: deploymodels.DeploymentStatusCanary, GoodCanaryRuns: 1, CanaryRunsRequired: 3}

		outcomeDTO := deploymappers.ToRunOutcomeDTO(outcome)

		expected := deploydtos.RunOutcomeDTO{RunID: deployMapperRunID, Status: "waiting_approval", Trigger: "schedule", DeploymentStatus: "canary",
			Canary: true, AutoApproved: 2, GoodCanaryRuns: 1, CanaryRunsRequired: 3}
		if !reflect.DeepEqual(outcomeDTO, expected) {
			t.Errorf("expected %+v, got %+v", expected, outcomeDTO)
		}
		if _, found := deployMapperJSONKeys(t, outcomeDTO)["deployment_status"]; !found {
			t.Errorf("expected snake_case JSON keys")
		}
	})

	t.Run("run list", func(t *testing.T) {
		finishedAt := time.Date(2026, 11, 30, 12, 0, 9, 0, time.UTC)
		entries := []deploymodels.RunIndexEntry{
			{RunID: deployMapperRunID, Status: deploymodels.RunStatusSucceeded, Trigger: deploymodels.RunTriggerSchedule, Canary: true,
				StartedAt: time.Date(2026, 11, 30, 12, 0, 2, 0, time.UTC), FinishedAt: &finishedAt},
			{RunID: "run-20261130T110000-ffffff", Status: deploymodels.RunStatusRunning, Trigger: deploymodels.RunTriggerManual, ErrorCode: "",
				StartedAt: time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC)},
		}

		listDTO := deploymappers.ToRunListDTO(entries)
		emptyDTO := deploymappers.ToRunListDTO(nil)

		expectedFirst := deploydtos.RunRowDTO{RunID: deployMapperRunID, Status: "succeeded", Trigger: "schedule", StartedAt: "2026-11-30T12:00:02Z",
			FinishedAt: "2026-11-30T12:00:09Z", Canary: true}
		if len(listDTO.Runs) != 2 || !reflect.DeepEqual(listDTO.Runs[0], expectedFirst) || listDTO.Runs[1].FinishedAt != "" {
			t.Errorf("unexpected rows %+v", listDTO.Runs)
		}
		emptyJSON, err := json.Marshal(emptyDTO)
		if err != nil || string(emptyJSON) != `{"runs":[]}` {
			t.Errorf("expected {\"runs\":[]}, got %s (%v)", emptyJSON, err)
		}
	})

	t.Run("run log", func(t *testing.T) {
		runLog := &deploymodels.RunLog{
			RunID:   deployMapperRunID,
			Entries: []deploymodels.RunIndexEntry{{RunID: deployMapperRunID, Status: deploymodels.RunStatusFailed, Trigger: deploymodels.RunTriggerManual, ErrorCode: "runtime_exit_1", StartedAt: time.Date(2026, 11, 30, 12, 0, 2, 0, time.UTC)}},
			Record:  &deploymodels.RuntimeRunRecord{RunID: deployMapperRunID, Version: "1.0.0", SpecHash: "9f2c", Mode: "live"},
			Spans:   []deploymodels.TraceSpan{{NodeID: "draft", Status: "ok", LatencyMS: 1840, CostUSD: 0.0123, Output: json.RawMessage(`{"text":"hi"}`)}},
			Output:  "=== manual attempt ===\n",
		}

		logDTO := deploymappers.ToRunLogDTO(runLog)
		runLog.Record = nil
		withoutRecord := deploymappers.ToRunLogDTO(runLog)

		if logDTO.RunID != deployMapperRunID || logDTO.Version != "1.0.0" || logDTO.SpecHash != "9f2c" || logDTO.Mode != "live" || logDTO.Output != "=== manual attempt ===\n" {
			t.Errorf("unexpected log %+v", logDTO)
		}
		if len(logDTO.Entries) != 1 || logDTO.Entries[0].ErrorCode != "runtime_exit_1" {
			t.Errorf("unexpected entries %+v", logDTO.Entries)
		}
		expectedSpan := deploydtos.SpanDTO{NodeID: "draft", Status: "ok", LatencyMS: 1840, CostUSD: 0.0123, Output: json.RawMessage(`{"text":"hi"}`)}
		if len(logDTO.Spans) != 1 || !reflect.DeepEqual(logDTO.Spans[0], expectedSpan) {
			t.Errorf("expected %+v, got %+v", expectedSpan, logDTO.Spans)
		}
		if withoutRecord.Version != "" || withoutRecord.SpecHash != "" || withoutRecord.Mode != "" {
			t.Errorf("expected empty record fields without run.json, got %+v", withoutRecord)
		}
	})

	t.Run("approvals", func(t *testing.T) {
		pending := []deploymodels.PendingApproval{{RunID: deployMapperRunID, Expired: true, Entry: deploymodels.ApprovalEntry{
			NodeID: "approve", Channel: "cli", Summary: "would post to x: hello", Payload: json.RawMessage(`{"text":"hello"}`),
			RequestedAt: "2026-12-01T18:00:03.000Z", TimeoutAt: "2026-12-02T18:00:03.000Z",
		}}}

		listDTO := deploymappers.ToApprovalListDTO(pending)
		emptyDTO := deploymappers.ToApprovalListDTO(nil)

		expected := deploydtos.ApprovalRowDTO{RunID: deployMapperRunID, NodeID: "approve", Channel: "cli", Summary: "would post to x: hello",
			RequestedAt: "2026-12-01T18:00:03Z", TimeoutAt: "2026-12-02T18:00:03Z", Payload: json.RawMessage(`{"text":"hello"}`), Expired: true}
		if len(listDTO.Approvals) != 1 || !reflect.DeepEqual(listDTO.Approvals[0], expected) {
			t.Errorf("expected %+v, got %+v", expected, listDTO.Approvals)
		}
		emptyJSON, err := json.Marshal(emptyDTO)
		if err != nil || string(emptyJSON) != `{"approvals":[]}` {
			t.Errorf("expected {\"approvals\":[]}, got %s (%v)", emptyJSON, err)
		}
		rowJSON, err := json.Marshal(listDTO.Approvals[0])
		if err != nil || !strings.Contains(string(rowJSON), `"node_id"`) || !strings.Contains(string(rowJSON), `"timeout_at"`) {
			t.Errorf("expected snake_case JSON keys, got %s", rowJSON)
		}
	})
}
