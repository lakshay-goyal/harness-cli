package monitor_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/services/design"
)

// liveProbeUpdateCandidateWorkspace is the FORGE_DIR-relative project folder of the candidate workspace (S63 D01).
const liveProbeUpdateCandidateWorkspace = "updates/current/candidate/project"

// liveProbeStatusRecordingWorkspaceRepository passes every call on and records the status of each saved record.
type liveProbeStatusRecordingWorkspaceRepository struct {
	monitorrepositories.UpdateWorkspaceRepository
	savedStatuses []string
}

// SaveCurrentUpdate records the status and saves the record.
func (repository *liveProbeStatusRecordingWorkspaceRepository) SaveCurrentUpdate(record *monitormodels.UpdateRecord) error {
	repository.savedStatuses = append(repository.savedStatuses, record.Status)
	return repository.UpdateWorkspaceRepository.SaveCurrentUpdate(record)
}

// liveProbePlanAddingSpecDiffService is the kit's S52 service, with extra findings and live_read_probe in every plan.
type liveProbePlanAddingSpecDiffService struct {
	design.SpecDiffService
	addedFindings []designmodels.ChangeFinding
}

// PlanReverify returns S52's plan with the added findings and the live_read_probe check.
func (service *liveProbePlanAddingSpecDiffService) PlanReverify(diff designmodels.SpecDiff, impact designmodels.ImpactAnalysis) designmodels.ReverifyPlan {
	plan := service.SpecDiffService.PlanReverify(diff, impact)
	plan.Findings = append(plan.Findings, service.addedFindings...)
	if !updateTestContains(plan.ExtraChecks, designmodels.ExtraCheckLiveReadProbe) {
		plan.ExtraChecks = append(plan.ExtraChecks, designmodels.ExtraCheckLiveReadProbe)
	}
	return plan
}

// liveProbeRecordStatuses wraps the kit's workspace repository so a test can read every saved status.
func liveProbeRecordStatuses(kit *updateTestKit) *liveProbeStatusRecordingWorkspaceRepository {
	recorder := &liveProbeStatusRecordingWorkspaceRepository{UpdateWorkspaceRepository: kit.dependencies.WorkspaceRepository}
	kit.dependencies.WorkspaceRepository = recorder
	return recorder
}

// liveProbeCandidateWithChangedUses is the live spec with one node's `uses` changed, so S52 plans a connector_change
// finding on that node and lists live_read_probe.
func liveProbeCandidateWithChangedUses(t *testing.T, nodeID string) *designmodels.WorkflowSpec {
	t.Helper()

	spec := updateTestLiveSpec(t)
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == nodeID {
			spec.Nodes[index].Uses += "_v2"
		}
	}
	return spec
}

// liveProbeProposeCandidate makes the architect propose the given candidate spec.
func liveProbeProposeCandidate(t *testing.T, kit *updateTestKit, candidate *designmodels.WorkflowSpec) {
	t.Helper()

	kit.core.replies = []updateCoreReply{{structuredOutput: updateTestProposalJSON(t, candidate)}}
}

// liveProbeIndex returns the position of the first value equal to wanted, or -1.
func liveProbeIndex(values []string, wanted string) int {
	for index, value := range values {
		if value == wanted {
			return index
		}
	}
	return -1
}

// T27 (R28, R29; spec E26; finder E62): when the plan lists live_read_probe the update saves probing between shadowing
// and accepting, probes the candidate workspace's read nodes of the connector_change findings with the candidate's
// secrets and the update id, and a probe error fails the update unchanged through S63 R30.
func TestUpdateRunsLiveProbeWhenPlanListsIt(t *testing.T) {
	t.Run("a passed probe between shadow and accept", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		liveProbeProposeCandidate(t, kit, liveProbeCandidateWithChangedUses(t, "next_post"))
		recorder := liveProbeRecordStatuses(kit)

		_, err := kit.runUpdate(t, monitor.UpdateRequest{Change: updateTestChange})

		if err != nil {
			t.Fatalf("expected the update to reach the canary, got %v", err)
		}
		shadowing := liveProbeIndex(recorder.savedStatuses, monitormodels.UpdateStatusShadowing)
		probing := liveProbeIndex(recorder.savedStatuses, deploymodels.UpdateStatusProbing)
		accepting := liveProbeIndex(recorder.savedStatuses, monitormodels.UpdateStatusAccepting)
		if shadowing < 0 || probing < 0 || accepting < 0 || (shadowing >= probing || probing >= accepting) {
			t.Errorf("expected shadowing → probing → accepting, got %v", recorder.savedStatuses)
		}
		shadowCall := updateTestIndexOf(kit.callOrder, "RunShadow")
		probeCall := updateTestIndexOf(kit.callOrder, "ProbeWorkspace")
		acceptCall := updateTestIndexOf(kit.callOrder, "candidate RecordGate")
		if shadowCall < 0 || probeCall < 0 || acceptCall < 0 || (shadowCall >= probeCall || probeCall >= acceptCall) {
			t.Errorf("expected RunShadow → ProbeWorkspace → accept gate, got %v", kit.callOrder)
		}
		wantTarget := deploymodels.LiveProbeTarget{
			Trigger:                   deploymodels.LiveProbeTriggerUpdate,
			TriggerDetail:             updateTestUpdateID,
			WorkspaceProjectDirectory: liveProbeUpdateCandidateWorkspace,
			NodeIDs:                   []string{"next_post"},
			SecretNames:               []string{"X_API_TOKEN", "GOOGLE_SHEETS_TOKEN"},
		}
		if !reflect.DeepEqual(kit.liveProbe.workspaceTargets, []deploymodels.LiveProbeTarget{wantTarget}) {
			t.Errorf("expected one ProbeWorkspace with\n%+v\ngot\n%+v", wantTarget, kit.liveProbe.workspaceTargets)
		}
		if len(kit.liveProbe.liveRequests) != 0 {
			t.Error("expected the live project never probed by an update")
		}
	})

	failureCases := []struct {
		name          string
		probeError    error
		wantExitCode  int
		wantErrorCode string
	}{
		{name: "E26 scope_missing", probeError: deployerrors.NewErrLiveProbeFailed(liveProbeTestRunID, deploymodels.LiveProbeStatusFailed, []string{"next_post scope_missing (unauthorized 403)"}), wantExitCode: sharederrors.ExitCodeCheckFailed, wantErrorCode: "live_probe_failed"},
		{name: "finder E62 cancelled during the probe", probeError: deployerrors.NewErrLiveProbeCancelled(liveProbeTestRunID), wantExitCode: sharederrors.ExitCodeCancelled, wantErrorCode: "live_probe_cancelled"},
		{name: "a secret is missing", probeError: deployerrors.NewErrLiveProbeSecretMissing([]string{"X_API_TOKEN"}), wantExitCode: sharederrors.ExitCodeDependencyUnavailable, wantErrorCode: "live_probe_secret_missing"},
	}
	for _, failureCase := range failureCases {
		t.Run(failureCase.name+" fails the update and leaves live untouched", func(t *testing.T) {
			kit := newUpdateTestKit(t)
			liveProbeProposeCandidate(t, kit, liveProbeCandidateWithChangedUses(t, "next_post"))
			kit.liveProbe.record = liveProbeTestFailedRecord()
			kit.liveProbe.err = failureCase.probeError
			before := kit.liveSnapshot(t)

			_, err := kit.runUpdate(t, monitor.UpdateRequest{Change: updateTestChange})

			if !errors.Is(err, failureCase.probeError) {
				t.Fatalf("expected the probe error unchanged, got %v", err)
			}
			updateTestAssertExit(t, err, failureCase.wantExitCode)
			kit.assertFailedHistory(t, failureCase.wantErrorCode)
			kit.assertLiveUnchanged(t, before)
			kit.assertNoCurrentFiles(t)
			if kit.deployService.undeployCalls != 0 || updateTestIndexOf(kit.callOrder, "candidate RecordGate") >= 0 {
				t.Errorf("expected no accept and no install, got %v", kit.callOrder)
			}
		})
	}
}

// T28 (R28; spec E25; Q03): a connector_change only on a write node runs no probe, logs that the probe does not apply
// and goes on to accept.
func TestUpdateSkipsLiveProbeWhenNoReadNodeUsesChangedConnector(t *testing.T) {
	kit := newUpdateTestKit(t)
	liveProbeProposeCandidate(t, kit, liveProbeCandidateWithChangedUses(t, "record"))

	_, err := kit.runUpdate(t, monitor.UpdateRequest{Change: updateTestChange})

	if err != nil {
		t.Fatalf("expected the update to reach the canary, got %v", err)
	}
	plan := kit.record(t, updateTestCurrentPath).Plan
	if plan == nil || !updateTestContains(plan.ExtraChecks, designmodels.ExtraCheckLiveReadProbe) {
		t.Fatalf("expected the plan to list live_read_probe, got %+v", plan)
	}
	if kit.liveProbe.calls() != 0 {
		t.Errorf("expected no probe, got %d calls", kit.liveProbe.calls())
	}
	if len(liveProbeLogLines(kit.logBuffer.String(), "level=INFO", "live read probe not applicable")) != 1 {
		t.Errorf("expected one Info line \"live read probe not applicable\", got:\n%s", kit.logBuffer.String())
	}
	if updateTestIndexOf(kit.callOrder, "candidate RecordGate") < 0 {
		t.Errorf("expected the update to reach accept, got %v", kit.callOrder)
	}
}

// T29 (R30; spec E27): without live_read_probe in the plan, or in reinstall mode, no probe runs and probing is never saved.
func TestUpdateWithoutProbeCheckKeepsStageSequence(t *testing.T) {
	t.Run("the plan does not list live_read_probe", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		recorder := liveProbeRecordStatuses(kit)

		_, err := kit.runUpdate(t, monitor.UpdateRequest{Change: updateTestChange})

		if err != nil {
			t.Fatalf("expected the update to reach the canary, got %v", err)
		}
		plan := kit.record(t, updateTestCurrentPath).Plan
		if plan == nil || updateTestContains(plan.ExtraChecks, designmodels.ExtraCheckLiveReadProbe) {
			t.Fatalf("expected a plan without live_read_probe, got %+v", plan)
		}
		if kit.liveProbe.calls() != 0 || updateTestContains(recorder.savedStatuses, deploymodels.UpdateStatusProbing) {
			t.Errorf("expected no probe and no probing status, got %d calls and %v", kit.liveProbe.calls(), recorder.savedStatuses)
		}
		wantStatuses := []string{monitormodels.UpdateStatusPreparing, monitormodels.UpdateStatusProposing, monitormodels.UpdateStatusPlanning, monitormodels.UpdateStatusBuilding, monitormodels.UpdateStatusVerifying, monitormodels.UpdateStatusShadowing, monitormodels.UpdateStatusAccepting}
		if !liveProbeStatusesInOrder(recorder.savedStatuses, wantStatuses) {
			t.Errorf("expected S63's stage order %v within %v", wantStatuses, recorder.savedStatuses)
		}
	})

	t.Run("E27 reinstall", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.seedRolledBackVersion(t, "")
		recorder := liveProbeRecordStatuses(kit)

		result, err := kit.service(t).ReinstallLiveVersion(kit.ctx)

		if err != nil || result.Status != monitormodels.UpdateStatusReinstalled {
			t.Fatalf("expected a reinstall, got %+v and %v", result, err)
		}
		if kit.liveProbe.calls() != 0 || updateTestContains(recorder.savedStatuses, deploymodels.UpdateStatusProbing) {
			t.Errorf("expected no probe and no probing status, got %d calls and %v", kit.liveProbe.calls(), recorder.savedStatuses)
		}
	})
}

// liveProbeStatusesInOrder reports whether every wanted status appears, in order, without probing between them.
func liveProbeStatusesInOrder(saved []string, wanted []string) bool {
	position := 0
	for _, status := range saved {
		if position < len(wanted) && status == wanted[position] {
			position++
		}
	}
	return position == len(wanted)
}

// T30 (R31): a nil LiveProbeService still builds (S63's R42 checks are unchanged); an update that must probe a read
// node then fails closed with ErrLiveProbeUnavailable (exit 9), and one whose change touches only a write node goes on.
func TestUpdateWithoutLiveProbeServiceFailsClosedOnlyWhenAReadNodeMustBeProbed(t *testing.T) {
	t.Run("NewUpdateService accepts a nil LiveProbeService", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.dependencies.LiveProbeService = nil

		UpdateService, err := monitor.NewUpdateService(kit.dependencies)

		if err != nil || UpdateService == nil {
			t.Errorf("expected a service without a probe, got %v", err)
		}
	})

	t.Run("a read node to probe fails the update with live_probe_unavailable", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.dependencies.LiveProbeService = nil
		liveProbeProposeCandidate(t, kit, liveProbeCandidateWithChangedUses(t, "next_post"))
		before := kit.liveSnapshot(t)

		_, err := kit.runUpdate(t, monitor.UpdateRequest{Change: updateTestChange})

		var unavailableError *deployerrors.ErrLiveProbeUnavailable
		if !errors.As(err, &unavailableError) {
			t.Fatalf("expected ErrLiveProbeUnavailable, got %v", err)
		}
		updateTestAssertExit(t, err, sharederrors.ExitCodeDependencyUnavailable)
		kit.assertFailedHistory(t, "live_probe_unavailable")
		kit.assertLiveUnchanged(t, before)
		if kit.deployService.undeployCalls != 0 {
			t.Error("expected nothing installed")
		}
		if !strings.Contains(err.Error(), "live_read_probe") {
			t.Errorf("expected the message to name live_read_probe, got %q", err.Error())
		}
	})

	t.Run("E25 a write-only change reaches the canary without a probe service", func(t *testing.T) {
		kit := newUpdateTestKit(t)
		kit.dependencies.LiveProbeService = nil
		liveProbeProposeCandidate(t, kit, liveProbeCandidateWithChangedUses(t, "record"))

		_, err := kit.runUpdate(t, monitor.UpdateRequest{Change: updateTestChange})

		if err != nil {
			t.Errorf("expected the update to reach the canary, got %v", err)
		}
	})
}

// T41 (R28; finder E58, E59): the probed node list holds each read node of the connector_change findings once, in
// candidate spec order; write nodes, other classes and ids that are not in the candidate are left out.
func TestUpdateProbeNodeListIsUniqueReadNodesInSpecOrder(t *testing.T) {
	kit := newUpdateTestKit(t)
	candidate := updateTestLiveSpec(t)
	candidate.Nodes = append(candidate.Nodes, designmodels.SpecNode{
		ID: "fetch_mentions", Kind: designmodels.NodeKindAction, Uses: "mcp:x/list_mentions", Effects: designmodels.NodeEffectRead,
		In: map[string]string{"row": "next_post.out"}, Out: designmodels.NodeOutput{Schema: "PostRow"},
	})
	candidate.Edges = append(candidate.Edges, [2]string{"next_post", "fetch_mentions"})
	liveProbeProposeCandidate(t, kit, candidate)
	kit.dependencies.SpecDiffService = &liveProbePlanAddingSpecDiffService{SpecDiffService: kit.specDiffService, addedFindings: []designmodels.ChangeFinding{
		{Class: designmodels.ChangeClassConnector, NodeID: "fetch_mentions", Path: "forge.lock", Detail: "x 1.0 → 1.1"},
		{Class: designmodels.ChangeClassConnector, NodeID: "next_post", Path: "forge.lock", Detail: "google-sheets 2.0 → 2.1"},
		{Class: designmodels.ChangeClassConnector, NodeID: "next_post", Path: "uses", Detail: "duplicate finding"},
		{Class: designmodels.ChangeClassConnector, NodeID: "record", Path: "forge.lock", Detail: "google-sheets 2.0 → 2.1"},
		{Class: designmodels.ChangeClassConnector, NodeID: "ghost", Path: "forge.lock", Detail: "gone from the candidate"},
		{Class: designmodels.ChangeClassLogic, NodeID: "fetch_mentions", Path: "added", Detail: "not a connector change"},
	}}

	_, err := kit.runUpdate(t, monitor.UpdateRequest{Change: updateTestChange})

	if err != nil {
		t.Fatalf("expected the update to reach the canary, got %v", err)
	}
	if len(kit.liveProbe.workspaceTargets) != 1 {
		t.Fatalf("expected one ProbeWorkspace, got %d", len(kit.liveProbe.workspaceTargets))
	}
	if nodeIDs := kit.liveProbe.workspaceTargets[0].NodeIDs; !reflect.DeepEqual(nodeIDs, []string{"next_post", "fetch_mentions"}) {
		t.Errorf("expected [next_post fetch_mentions], got %v", nodeIDs)
	}
}
