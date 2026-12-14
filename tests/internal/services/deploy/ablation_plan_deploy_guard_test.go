package deploy_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// ablationDeployTestVerifyNote is an l1-only verify gate note (S75 R20).
const ablationDeployTestVerifyNote = "ablated (l1-only): verdict pass on mandatory layers L0, L1; L2, L3, L4 skipped (ablation)"

// ablationDeployTestResearchNote is a no-research gate note (S75 R14).
const ablationDeployTestResearchNote = "ablated (no-research): research skipped, zero gaps"

// ablationFakeDeployService is the wrapped S51 deploy service: it records calls and returns fixed values.
type ablationFakeDeployService struct {
	log        *ablationCallLog
	deployment *deploymodels.Deployment
	outcome    deploymodels.RunOutcome
	err        error
	targets    []string
	scheduled  []bool
	decisions  []deploymodels.ApprovalDecision
}

// Deploy records the target and returns the fixed deployment.
func (service *ablationFakeDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	service.log.record("Deploy")
	service.targets = append(service.targets, target)
	return service.deployment, service.err
}

// Undeploy records the call and returns the fixed deployment.
func (service *ablationFakeDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	service.log.record("Undeploy")
	return service.deployment, service.err
}

// StartRun records the call and returns the fixed outcome.
func (service *ablationFakeDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	service.log.record("StartRun")
	service.scheduled = append(service.scheduled, scheduled)
	return service.outcome, service.err
}

// DecideRun records the decision and returns the fixed outcome.
func (service *ablationFakeDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	service.log.record("DecideRun")
	service.decisions = append(service.decisions, decision)
	return service.outcome, service.err
}

// ablationApproval is an approved gate record with a note.
func ablationApproval(gate sharedmodels.GateName, note string) sharedmodels.GateRecord {
	return sharedmodels.GateRecord{Gate: gate, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderVerifier, DecidedAt: testutil.FixedTime, Note: note}
}

// T39a (S75 R37, D17, E28; finder E40): the deploy decorator refuses Deploy (exit 5) while the latest
// verify_thresholds or gaps_acknowledged record carries an "ablated (" note, checking verify_thresholds first and
// matching the prefix exactly; a newer plain approval clears it; a CurrentState error is returned unchanged; a
// nil state never panics; the wrapped Deploy is only called when nothing refuses.
func TestAblationGuardedDeployRefusesAblatedApprovals(t *testing.T) {
	stateError := sharederrors.NewErrLoadingProject(testutil.ErrDiskFull)
	testCases := []struct {
		name          string
		gates         []sharedmodels.GateRecord
		nilState      bool
		stateError    error
		expectedGate  string // "" = not refused by the guard
		expectedNote  string
		expectedError error // a non-guard error returned unchanged
	}{
		{name: "latest verify gate ablated (E28)", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateGapsAcknowledged, "no gaps"),
			ablationApproval(sharedmodels.GateVerifyThresholds, ablationDeployTestVerifyNote),
		}, expectedGate: "verify_thresholds", expectedNote: ablationDeployTestVerifyNote},
		{name: "latest research gate ablated", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateGapsAcknowledged, ablationDeployTestResearchNote),
			ablationApproval(sharedmodels.GateVerifyThresholds, ""),
		}, expectedGate: "gaps_acknowledged", expectedNote: ablationDeployTestResearchNote},
		{name: "both ablated names verify_thresholds first", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateGapsAcknowledged, ablationDeployTestResearchNote),
			ablationApproval(sharedmodels.GateVerifyThresholds, ablationDeployTestVerifyNote),
		}, expectedGate: "verify_thresholds", expectedNote: ablationDeployTestVerifyNote},
		{name: "plain approval after an ablated one clears the refusal", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateVerifyThresholds, ablationDeployTestVerifyNote),
			ablationApproval(sharedmodels.GateVerifyThresholds, ""),
		}},
		{name: "ablated approval after a plain one is refused", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateVerifyThresholds, ""),
			ablationApproval(sharedmodels.GateVerifyThresholds, ablationDeployTestVerifyNote),
		}, expectedGate: "verify_thresholds", expectedNote: ablationDeployTestVerifyNote},
		{name: "no gates"},
		{name: "a note that only contains the prefix (finder E40)", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateVerifyThresholds, "reviewed: not ablated (l1-only)"),
		}},
		{name: "a mixed-case prefix is not the prefix (finder E40)", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateVerifyThresholds, "Ablated (l1-only): verdict pass"),
		}},
		{name: "an ablated note on another gate is ignored", gates: []sharedmodels.GateRecord{
			ablationApproval(sharedmodels.GateIntentSigned, "ablated (l1-only): odd"),
		}},
		{name: "a nil state never panics (finder E40)", nilState: true},
		{name: "CurrentState error returned unchanged", stateError: stateError, expectedError: stateError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			log := &ablationCallLog{}
			phaseService := newAblationRecordingPhaseService(log, nil)
			if !testCase.nilState {
				phaseService.state = &sharedmodels.ProjectState{SchemaVersion: 1, Gates: testCase.gates}
			}
			if testCase.stateError != nil {
				phaseService.failing["CurrentState"] = testCase.stateError
			}
			inner := &ablationFakeDeployService{log: log, deployment: &deploymodels.Deployment{}}
			guarded := deploy.NewAblationGuardedDeployService(inner, phaseService)

			deployment, err := guarded.Deploy(context.Background(), "local-cron")

			refused := testCase.expectedGate != "" || testCase.expectedError != nil
			if refused == log.has("Deploy") {
				t.Errorf("expected the wrapped Deploy called = %t, got calls %v", !refused, log.calls)
			}
			if testCase.expectedError != nil {
				if !errors.Is(err, testCase.expectedError) {
					t.Errorf("expected the CurrentState error unchanged, got %v", err)
				}
				return
			}
			if testCase.expectedGate == "" {
				if err != nil || deployment != inner.deployment || !reflect.DeepEqual(inner.targets, []string{"local-cron"}) {
					t.Errorf("expected the wrapped deploy result, got %v %v (targets %v)", deployment, err, inner.targets)
				}
				return
			}
			var notDeployableError *bencherrors.ErrAblatedGateNotDeployable
			if !errors.As(err, &notDeployableError) || notDeployableError.Gate != testCase.expectedGate || notDeployableError.Note != testCase.expectedNote {
				t.Fatalf("expected ErrAblatedGateNotDeployable for %s, got %v", testCase.expectedGate, err)
			}
			requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
			if deployment != nil {
				t.Errorf("expected no deployment, got %v", deployment)
			}
		})
	}
}

// T39a (S75 R37): Undeploy, StartRun and DecideRun call the wrapped service unchanged, even while an ablated
// approval is the latest, and never read the state.
func TestAblationGuardedDeployPassesOtherMethodsThrough(t *testing.T) {
	log := &ablationCallLog{}
	phaseService := newAblationRecordingPhaseService(log, nil)
	phaseService.state = &sharedmodels.ProjectState{Gates: []sharedmodels.GateRecord{ablationApproval(sharedmodels.GateVerifyThresholds, ablationDeployTestVerifyNote)}}
	inner := &ablationFakeDeployService{log: log, deployment: &deploymodels.Deployment{}, outcome: deploymodels.RunOutcome{}, err: testutil.ErrDiskFull}
	guarded := deploy.NewAblationGuardedDeployService(inner, phaseService)
	decision := deploymodels.ApprovalDecision{}

	undeployed, undeployError := guarded.Undeploy(context.Background())
	_, startError := guarded.StartRun(context.Background(), true)
	_, decideError := guarded.DecideRun(context.Background(), decision)

	if undeployed != inner.deployment || !errors.Is(undeployError, testutil.ErrDiskFull) {
		t.Errorf("expected Undeploy's result unchanged, got %v %v", undeployed, undeployError)
	}
	if !errors.Is(startError, testutil.ErrDiskFull) || !reflect.DeepEqual(inner.scheduled, []bool{true}) {
		t.Errorf("expected StartRun passed through, got %v %v", startError, inner.scheduled)
	}
	if !errors.Is(decideError, testutil.ErrDiskFull) || len(inner.decisions) != 1 {
		t.Errorf("expected DecideRun passed through, got %v %v", decideError, inner.decisions)
	}
	if !reflect.DeepEqual(log.calls, []string{"Undeploy", "StartRun", "DecideRun"}) {
		t.Errorf("expected only the three wrapped calls, got %v", log.calls)
	}
}
