package verify_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// verifyLadderTrajectoryRig is a real event log and a real spec service on memory stores.
type verifyLadderTrajectoryRig struct {
	forgeStore      *storage.MemoryFileStore
	eventRepository sharedrepositories.EventRepository
	specService     design.SpecService
	spec            *designmodels.WorkflowSpec
	specHash        string
	eventCount      int
}

// newVerifyLadderTrajectoryRig returns a rig whose spec has agent nodes triage, tri and tri_age.
func newVerifyLadderTrajectoryRig(t *testing.T) *verifyLadderTrajectoryRig {
	t.Helper()

	forgeStore := storage.NewMemoryFileStore()
	specService := design.NewSpecService(designrepositories.NewSpecRepository(forgeStore), testutil.DiscardLogger())
	spec := verifyLadderSpecWithNodes(
		designmodels.SpecNode{ID: "triage", Kind: designmodels.NodeKindAgent},
		designmodels.SpecNode{ID: "tri", Kind: designmodels.NodeKindAgent},
		designmodels.SpecNode{ID: "tri_age", Kind: designmodels.NodeKindAgent},
	)
	specHash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return &verifyLadderTrajectoryRig{
		forgeStore:      forgeStore,
		eventRepository: sharedrepositories.NewEventRepository(forgeStore),
		specService:     specService,
		spec:            spec,
		specHash:        specHash,
	}
}

// appendEvent writes one event with its payload, a second apart from the one before.
func (rig *verifyLadderTrajectoryRig) appendEvent(t *testing.T, runID string, eventType string, payload any) {
	t.Helper()

	data, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("could not encode the payload: %v", err)
	}
	rig.appendRawEvent(t, runID, eventType, data)
}

// appendRawEvent writes one event whose data is the given bytes.
func (rig *verifyLadderTrajectoryRig) appendRawEvent(t *testing.T, runID string, eventType string, data []byte) {
	t.Helper()

	event := eventadapters.Event{
		At:            testutil.FixedTime.Add(time.Duration(rig.eventCount) * time.Second),
		RunID:         runID,
		Type:          eventType,
		Data:          data,
		SchemaVersion: eventadapters.CurrentEventSchemaVersion,
	}
	rig.eventCount++
	if err := rig.eventRepository.AppendEvent(event); err != nil {
		t.Fatalf("could not append the event: %v", err)
	}
}

// collect runs the source for one node of the rig's spec.
func (rig *verifyLadderTrajectoryRig) collect(t *testing.T, nodeID string) ([]verify.AgentTrajectory, error) {
	t.Helper()

	source := verify.NewEventLogTrajectorySource(rig.eventRepository, rig.specService)
	for _, node := range rig.spec.Nodes {
		if node.ID == nodeID {
			return source.CollectTrajectories(context.Background(), rig.spec, node)
		}
	}
	t.Fatalf("no node %s in the rig spec", nodeID)
	return nil, nil
}

// verifyLadderToolCall is the payload of one tool_call event.
func verifyLadderToolCall(toolUseID string) eventadapters.ToolCallData {
	return eventadapters.ToolCallData{ToolUseID: toolUseID, ToolName: "Read", Input: json.RawMessage(`{"path":"inbox.json"}`)}
}

// T09 (R22, D14; spec E33, E36; finder E34): only this node's agent-eval runs of this spec hash are grouped, in first-seen order.
func TestEventLogTrajectorySourceGroupsOnlyThisNodesRunsForThisSpec(t *testing.T) {
	rig := newVerifyLadderTrajectoryRig(t)
	firstRunID := verify.AgentEvalRunID(rig.specHash, "triage", "c1")
	secondRunID := verify.AgentEvalRunID(rig.specHash, "triage", "case-2")
	rig.appendEvent(t, "build-20261128-draft", eventadapters.EventTypeToolCall, verifyLadderToolCall("b1"))
	rig.appendEvent(t, firstRunID, eventadapters.EventTypeToolCall, verifyLadderToolCall("t1"))
	rig.appendEvent(t, verify.AgentEvalRunID(rig.specHash, "tri_age", "c9"), eventadapters.EventTypeToolCall, verifyLadderToolCall("x1"))
	rig.appendEvent(t, verify.AgentEvalRunID(rig.specHash, "tri", "c7"), eventadapters.EventTypeToolCall, verifyLadderToolCall("y1"))
	rig.appendEvent(t, firstRunID, eventadapters.EventTypeToolResult, eventadapters.ToolResultData{ToolUseID: "t1", Text: "[3 items]"})
	rig.appendEvent(t, "agent-eval-000000000000-triage-c1", eventadapters.EventTypeToolCall, verifyLadderToolCall("old"))
	rig.appendEvent(t, secondRunID, eventadapters.EventTypeAssistantText, eventadapters.AssistantTextData{Text: "done"})
	rig.appendEvent(t, firstRunID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "completed"})
	rig.appendEvent(t, "agent-eval-"+rig.specHash[:12]+"-triage-", eventadapters.EventTypeToolCall, verifyLadderToolCall("blank"))
	rig.appendEvent(t, secondRunID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "max_turns"})

	triageTrajectories, triageErr := rig.collect(t, "triage")
	triTrajectories, triErr := rig.collect(t, "tri")

	if firstRunID != "agent-eval-"+rig.specHash[:12]+"-triage-c1" {
		t.Errorf("unexpected run id format %q", firstRunID)
	}
	if triageErr != nil || triErr != nil {
		t.Fatalf("expected no errors, got %v and %v", triageErr, triErr)
	}
	if len(triageTrajectories) != 2 {
		t.Fatalf("expected 2 triage trajectories, got %+v", triageTrajectories)
	}
	first := triageTrajectories[0]
	if first.RunID != firstRunID || first.CaseID != "c1" || first.StopReason != "completed" || len(first.Steps) != 2 {
		t.Errorf("unexpected first trajectory %+v", first)
	}
	second := triageTrajectories[1]
	if second.RunID != secondRunID || second.CaseID != "case-2" || second.FinalText != "done" || second.StopReason != "max_turns" {
		t.Errorf("unexpected second trajectory %+v", second)
	}
	if len(triTrajectories) != 1 || triTrajectories[0].CaseID != "c7" {
		t.Errorf("expected only tri's own run (not tri_age's), got %+v", triTrajectories)
	}
}

// T10 (R23; spec E34, E35): outcome checks are read in order, a bad run keeps only its infra reason,
// a broken event log is an error, and only the last 50 runs are kept.
func TestEventLogTrajectorySourceReadsOutcomeChecksAndFailsClosed(t *testing.T) {
	t.Run("outcome checks in event order", func(t *testing.T) {
		rig := newVerifyLadderTrajectoryRig(t)
		runID := verify.AgentEvalRunID(rig.specHash, "triage", "c1")
		rig.appendEvent(t, runID, eventadapters.EventTypeToolCall, verifyLadderToolCall("t1"))
		rig.appendEvent(t, runID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "completed"})
		rig.appendEvent(t, runID, verify.OutcomeCheckEventType, verify.OutcomeCheckEventData{Assertion: "tracker has 3 rows", Passed: true})
		rig.appendEvent(t, runID, verify.OutcomeCheckEventType, verify.OutcomeCheckEventData{Assertion: "no duplicate rows", Passed: false, Message: "row 2 twice"})

		trajectories, err := rig.collect(t, "triage")

		if err != nil || len(trajectories) != 1 {
			t.Fatalf("expected one trajectory, got %+v and %v", trajectories, err)
		}
		expectedOutcome := verify.TrajectoryOutcome{Checked: true, Checks: []verify.OutcomeCheck{
			{Assertion: "tracker has 3 rows", Passed: true},
			{Assertion: "no duplicate rows", Passed: false, Message: "row 2 twice"},
		}}
		if !reflect.DeepEqual(trajectories[0].Outcome, expectedOutcome) {
			t.Errorf("expected outcome %+v, got %+v", expectedOutcome, trajectories[0].Outcome)
		}
	})

	t.Run("no outcome events", func(t *testing.T) {
		rig := newVerifyLadderTrajectoryRig(t)
		runID := verify.AgentEvalRunID(rig.specHash, "triage", "c1")
		rig.appendEvent(t, runID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "completed"})

		trajectories, err := rig.collect(t, "triage")

		if err != nil || len(trajectories) != 1 {
			t.Fatalf("expected one trajectory, got %+v and %v", trajectories, err)
		}
		if trajectories[0].Outcome.Checked {
			t.Errorf("expected Checked false without outcome_check events")
		}
	})

	badRuns := []struct {
		name      string
		eventType string
		data      string
	}{
		{name: "E34 malformed outcome_check", eventType: verify.OutcomeCheckEventType, data: `{"assertion":"x","passed":"yes"}`},
		{name: "malformed tool_call", eventType: eventadapters.EventTypeToolCall, data: `{"tool_use_id":7}`},
	}
	for _, badRun := range badRuns {
		t.Run(badRun.name, func(t *testing.T) {
			rig := newVerifyLadderTrajectoryRig(t)
			runID := verify.AgentEvalRunID(rig.specHash, "triage", "c1")
			rig.appendEvent(t, runID, eventadapters.EventTypeToolCall, verifyLadderToolCall("t1"))
			rig.appendEvent(t, runID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "completed"})
			rig.appendRawEvent(t, runID, badRun.eventType, []byte(badRun.data))

			trajectories, err := rig.collect(t, "triage")

			if err != nil || len(trajectories) != 1 {
				t.Fatalf("expected one trajectory and no error, got %+v and %v", trajectories, err)
			}
			trajectory := trajectories[0]
			if trajectory.InfraReason == "" {
				t.Errorf("expected an infra reason")
			}
			onlyIdentity := verify.AgentTrajectory{RunID: runID, CaseID: "c1", InfraReason: trajectory.InfraReason}
			if !reflect.DeepEqual(trajectory, onlyIdentity) {
				t.Errorf("expected only run id, case id and infra reason, got %+v", trajectory)
			}
		})
	}

	t.Run("corrupt events.jsonl", func(t *testing.T) {
		rig := newVerifyLadderTrajectoryRig(t)
		if err := rig.forgeStore.WriteFile("events.jsonl", []byte("not json\n")); err != nil {
			t.Fatalf("could not write the log: %v", err)
		}

		_, err := rig.collect(t, "triage")

		var corruptError *sharederrors.ErrEventLogCorrupt
		if !errors.As(err, &corruptError) {
			t.Errorf("expected ErrEventLogCorrupt, got %v", err)
		}
	})

	t.Run("unreadable events.jsonl", func(t *testing.T) {
		rig := newVerifyLadderTrajectoryRig(t)
		source := verify.NewEventLogTrajectorySource(sharedrepositories.NewEventRepository(testutil.FailingFileStore{}), rig.specService)

		_, err := source.CollectTrajectories(context.Background(), rig.spec, rig.spec.Nodes[0])

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the read error, got %v", err)
		}
	})

	t.Run("E35 only the last 50 runs", func(t *testing.T) {
		rig := newVerifyLadderTrajectoryRig(t)
		for caseNumber := 1; caseNumber <= 60; caseNumber++ {
			runID := verify.AgentEvalRunID(rig.specHash, "triage", fmt.Sprintf("c%02d", caseNumber))
			rig.appendEvent(t, runID, eventadapters.EventTypeRunFinished, eventadapters.RunFinishedData{StopReason: "completed"})
		}

		trajectories, err := rig.collect(t, "triage")

		if err != nil || len(trajectories) != verify.MaxAgentEvalRunsPerNode {
			t.Fatalf("expected %d trajectories, got %d and %v", verify.MaxAgentEvalRunsPerNode, len(trajectories), err)
		}
		if trajectories[0].CaseID != "c11" || trajectories[len(trajectories)-1].CaseID != "c60" {
			t.Errorf("expected c11 … c60, got %s … %s", trajectories[0].CaseID, trajectories[len(trajectories)-1].CaseID)
		}
	})
}
