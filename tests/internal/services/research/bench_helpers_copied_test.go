package research_test

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// Test helpers copied from the bench package tests, because a test can only use helpers of its own package.

// ablationCallLog is one ordered list of calls shared by several fakes, so a test can check the call order
// across services (for example StartPhase → VerifyUntilGreen → AppendAudit).
type ablationCallLog struct {
	calls []string
}

// record appends one call.
func (log *ablationCallLog) record(call string) {
	log.calls = append(log.calls, call)
}

// callsStartingWith lists the calls whose text starts with one of the prefixes, in order.
func (log *ablationCallLog) callsStartingWith(prefixes ...string) []string {
	found := []string{}
	for _, recorded := range log.calls {
		for _, prefix := range prefixes {
			if strings.HasPrefix(recorded, prefix) {
				found = append(found, recorded)
				break
			}
		}
	}
	return found
}

// ablationRecordingPhaseService records every call of the S03 PhaseService. With inner set it passes the call on
// to the real service; without it every call succeeds and CurrentState returns state. failing scripts an error
// per method name ("StartPhase", "RecordGate", "CompletePhase", "BlockPhase", "AppendAudit", "CurrentState").
type ablationRecordingPhaseService struct {
	inner        types.PhaseService
	log          *ablationCallLog
	state        *sharedmodels.ProjectState
	failing      map[string]error
	gates        []sharedmodels.GateRecord
	audits       []sharedmodels.AuditEntry
	blockReasons []string
}

// newAblationRecordingPhaseService builds a recording phase service on a call log; inner may be nil.
func newAblationRecordingPhaseService(log *ablationCallLog, inner types.PhaseService) *ablationRecordingPhaseService {
	return &ablationRecordingPhaseService{inner: inner, log: log, failing: map[string]error{}}
}

// CurrentState records the call and returns the scripted error, the real state or the scripted state.
func (service *ablationRecordingPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	service.log.record("CurrentState")
	if err := service.failing["CurrentState"]; err != nil {
		return nil, err
	}
	if service.inner != nil {
		return service.inner.CurrentState()
	}
	return service.state, nil
}

// StartPhase records the call and fails or passes it on.
func (service *ablationRecordingPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	service.log.record("StartPhase(" + string(phase) + ")")
	if err := service.failing["StartPhase"]; err != nil {
		return err
	}
	if service.inner != nil {
		return service.inner.StartPhase(phase)
	}
	return nil
}

// RecordGate records the call and the gate, then fails or passes it on.
func (service *ablationRecordingPhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	service.log.record("RecordGate(" + string(gate.Gate) + ")")
	service.gates = append(service.gates, gate)
	if err := service.failing["RecordGate"]; err != nil {
		return err
	}
	if service.inner != nil {
		return service.inner.RecordGate(gate)
	}
	return nil
}

// CompletePhase records the call and fails or passes it on.
func (service *ablationRecordingPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	service.log.record("CompletePhase(" + string(phase) + ")")
	if err := service.failing["CompletePhase"]; err != nil {
		return err
	}
	if service.inner != nil {
		return service.inner.CompletePhase(phase)
	}
	return nil
}

// BlockPhase records the call and the reason, then fails or passes it on.
func (service *ablationRecordingPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	service.log.record("BlockPhase(" + string(phase) + ")")
	service.blockReasons = append(service.blockReasons, reason)
	if err := service.failing["BlockPhase"]; err != nil {
		return err
	}
	if service.inner != nil {
		return service.inner.BlockPhase(phase, reason)
	}
	return nil
}

// AddBuildCost records the call and passes it on.
func (service *ablationRecordingPhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	service.log.record("AddBuildCost")
	if service.inner != nil {
		return service.inner.AddBuildCost(costUSD, isEstimate)
	}
	return nil
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (service *ablationRecordingPhaseService) AddUnknownCostTokens(tokens int) error {
	service.log.record("AddUnknownCostTokens")
	if service.inner != nil {
		return service.inner.AddUnknownCostTokens(tokens)
	}
	return nil
}

// AddCodexUsage is the same for one Codex call.
func (service *ablationRecordingPhaseService) AddCodexUsage(tokens int) error {
	service.log.record("AddCodexUsage")
	if service.inner != nil {
		return service.inner.AddCodexUsage(tokens)
	}
	return nil
}

// ContinuePhase changes nothing, like the real one.
func (*ablationRecordingPhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (service *ablationRecordingPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.BlockPhase(phase, reason)
}

// AppendAudit records the call and the entry, then fails or passes it on.
func (service *ablationRecordingPhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	service.log.record("AppendAudit(" + entry.Kind + ")")
	service.audits = append(service.audits, entry)
	if err := service.failing["AppendAudit"]; err != nil {
		return err
	}
	if service.inner != nil {
		return service.inner.AppendAudit(entry)
	}
	return nil
}

// ListAudit passes through, or returns the recorded entries.
func (service *ablationRecordingPhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	if service.inner != nil {
		return service.inner.ListAudit()
	}
	return service.audits, nil
}

// ablationTestReason is the reason of every unknown-ablation error (S75 R02, R03, R05, R23).
const ablationTestReason = "must be one of no-research, l1-only"

// ablationRequireInvalidAblation fails unless err is ErrInvalidInput for the field "ablation" (exit 2).
func ablationRequireInvalidAblation(t *testing.T, err error) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != "ablation" || invalidInputError.Reason != ablationTestReason {
		t.Errorf("expected ablation: %s, got %s: %s", ablationTestReason, invalidInputError.Field, invalidInputError.Reason)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
}

func (service *ablationRecordingPhaseService) SetDifficulty(sharedmodels.ComplexityScore) error {
	return nil
}
func (service *ablationRecordingPhaseService) SetThinkingFallback(string, string) error { return nil }

// SetUserDifficulty records the user's difficulty number for this fake.
func (service *ablationRecordingPhaseService) SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error) {
	score := sharedmodels.ComplexityScore{Number: number, SetBy: sharedmodels.ComplexitySetByUser}
	return score, service.SetDifficulty(score)
}

// RecordThinkingFallback reports a changed fallback for this fake.
func (service *ablationRecordingPhaseService) RecordThinkingFallback(model string, level string) (bool, error) {
	return false, nil
}
