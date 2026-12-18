package bench_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

// Fakes shared by the S75 ablation tests. Every package-level name starts with "ablation" so it never clashes
// with the fakes other specs add to this package.

// ablationCallLog is one ordered list of calls shared by several fakes, so a test can check the call order
// across services (for example StartPhase → VerifyUntilGreen → AppendAudit).
type ablationCallLog struct {
	calls []string
}

// record appends one call.
func (log *ablationCallLog) record(call string) {
	log.calls = append(log.calls, call)
}

// has says whether the call was made.
func (log *ablationCallLog) has(call string) bool {
	for _, recorded := range log.calls {
		if recorded == call {
			return true
		}
	}
	return false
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

// ablationFakeFixLoopService is the wrapped S62 fix loop: it records each request and returns the scripted results.
type ablationFakeFixLoopService struct {
	log             *ablationCallLog
	report          *verifymodels.VerifyReport
	blocked         *verifymodels.BlockedReport
	err             error
	outcome         types.FixLoopOutcome
	fixLoopError    error
	verifyRequests  []requests.VerifyRequest
	fixLoopRequests []types.FixLoopRequest
}

// VerifyUntilGreen records the request and returns the scripted report, blocked report and error.
func (service *ablationFakeFixLoopService) VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, *verifymodels.BlockedReport, error) {
	service.log.record("VerifyUntilGreen")
	service.verifyRequests = append(service.verifyRequests, request)
	return service.report, service.blocked, service.err
}

// RunFixLoop records the request and returns the scripted outcome and error.
func (service *ablationFakeFixLoopService) RunFixLoop(ctx context.Context, request types.FixLoopRequest) (types.FixLoopOutcome, error) {
	service.log.record("RunFixLoop")
	service.fixLoopRequests = append(service.fixLoopRequests, request)
	return service.outcome, service.fixLoopError
}

// ablationFakeResearchFacetService is the wrapped S30 facet service: it records calls and returns one claim.
type ablationFakeResearchFacetService struct {
	log        *ablationCallLog
	resetError error
}

// RunFacets records the call and returns one claim, so a test sees when it was called by mistake.
func (service *ablationFakeResearchFacetService) RunFacets(ctx context.Context, intent *intakemodels.IntentContract) ([]researchmodels.Claim, error) {
	service.log.record("RunFacets")
	return []researchmodels.Claim{{ID: "C1"}}, nil
}

// ResetFacets records the call and returns the scripted error.
func (service *ablationFakeResearchFacetService) ResetFacets() error {
	service.log.record("ResetFacets")
	return service.resetError
}

// ablationTestLogger returns a text logger writing into a buffer, so a test can check log lines.
func ablationTestLogger() (*slog.Logger, *bytes.Buffer) {
	logOutput := &bytes.Buffer{}
	return slog.New(slog.NewTextHandler(logOutput, nil)), logOutput
}

// ablationRequireLogLine fails unless one log line holds every one of the parts.
func ablationRequireLogLine(t *testing.T, logOutput *bytes.Buffer, parts ...string) {
	t.Helper()
	for _, line := range strings.Split(logOutput.String(), "\n") {
		if ablationLineHasAll(line, parts) {
			return
		}
	}
	t.Errorf("expected a log line with %q, got:\n%s", parts, logOutput.String())
}

// ablationLineHasAll says whether the line contains every part.
func ablationLineHasAll(line string, parts []string) bool {
	for _, part := range parts {
		if !strings.Contains(line, part) {
			return false
		}
	}
	return true
}

// ablationPassedReport is a verify report with the verdict and mandatory layers.
func ablationPassedReport(verdict string, mandatoryLayers ...string) *verifymodels.VerifyReport {
	return &verifymodels.VerifyReport{SchemaVersion: 1, Workflow: "job-search-agent", Verdict: verdict, MandatoryLayers: mandatoryLayers}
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
