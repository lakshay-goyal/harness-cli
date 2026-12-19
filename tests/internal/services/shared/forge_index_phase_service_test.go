package shared_test

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The phase decorator tests use two fakes that write into one shared call log, so a test can check the order of
// the calls across both. No mocking library is used.

// phaseDecoratorTestSecretLine looks like a secret a user pasted into FORGE.md; it must never reach a log.
const phaseDecoratorTestSecretLine = "OPENROUTER_API_KEY=sk-or-test-not-a-real-key"

// phaseDecoratorTestPhaseService is a PhaseService that records its calls and returns what the test sets.
type phaseDecoratorTestPhaseService struct {
	callLog           *[]string
	completeError     error
	currentState      *sharedmodels.ProjectState
	currentStateError error
	startError        error
	recordGateError   error
	blockError        error
	addBuildCostError error
	appendAuditError  error
	auditEntries      []sharedmodels.AuditEntry
	listAuditError    error
}

// setAllErrors makes every method of the fake return the given error.
func (service *phaseDecoratorTestPhaseService) setAllErrors(err error) {
	service.currentStateError = err
	service.startError = err
	service.recordGateError = err
	service.blockError = err
	service.addBuildCostError = err
	service.appendAuditError = err
	service.listAuditError = err
}

// CurrentState records the call and returns the set state and error.
func (service *phaseDecoratorTestPhaseService) CurrentState() (*sharedmodels.ProjectState, error) {
	*service.callLog = append(*service.callLog, "CurrentState")
	return service.currentState, service.currentStateError
}

// StartPhase records the call with its phase.
func (service *phaseDecoratorTestPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("StartPhase(%s)", phase))
	return service.startError
}

// RecordGate records the call with its gate and decision.
func (service *phaseDecoratorTestPhaseService) RecordGate(gate sharedmodels.GateRecord) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("RecordGate(%s,%s)", gate.Gate, gate.Decision))
	return service.recordGateError
}

// CompletePhase records the call with its phase.
func (service *phaseDecoratorTestPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("CompletePhase(%s)", phase))
	return service.completeError
}

// BlockPhase records the call with its phase and reason.
func (service *phaseDecoratorTestPhaseService) BlockPhase(phase sharedmodels.ProjectPhase, reason string) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("BlockPhase(%s,%s)", phase, reason))
	return service.blockError
}

// AddBuildCost records the call with its amount.
func (service *phaseDecoratorTestPhaseService) AddBuildCost(costUSD float64, isEstimate bool) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("AddBuildCost(%v)", costUSD))
	return service.addBuildCostError
}

// AddUnknownCostTokens is the same for tokens without a known price.
func (service *phaseDecoratorTestPhaseService) AddUnknownCostTokens(tokens int) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("AddUnknownCostTokens(%v)", tokens))
	return service.addBuildCostError
}

// AddCodexUsage is the same for one Codex call.
func (service *phaseDecoratorTestPhaseService) AddCodexUsage(tokens int) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("AddCodexUsage(%v)", tokens))
	return service.addBuildCostError
}

// ContinuePhase changes nothing, like the real one.
func (*phaseDecoratorTestPhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase is the same as BlockPhase: both stop the phase with a reason.
func (service *phaseDecoratorTestPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	return service.BlockPhase(phase, reason)
}

// AppendAudit records the call with the kind of the entry.
func (service *phaseDecoratorTestPhaseService) AppendAudit(entry sharedmodels.AuditEntry) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("AppendAudit(%s)", entry.Kind))
	return service.appendAuditError
}

// ListAudit records the call and returns the set entries and error.
func (service *phaseDecoratorTestPhaseService) ListAudit() ([]sharedmodels.AuditEntry, error) {
	*service.callLog = append(*service.callLog, "ListAudit")
	return service.auditEntries, service.listAuditError
}

// phaseDecoratorTestForgeIndexService is a ForgeIndexService that records its calls and returns what the test sets.
type phaseDecoratorTestForgeIndexService struct {
	callLog  *[]string
	addError error
}

// CreateForgeIndex records the call.
func (service *phaseDecoratorTestForgeIndexService) CreateForgeIndex(string, string) (sharedmodels.ForgeIndexWriteResult, error) {
	*service.callLog = append(*service.callLog, "CreateForgeIndex")
	return sharedmodels.ForgeIndexWriteResult{}, nil
}

// AddIndexPointsForPhase records the call with its phase and returns the set error.
func (service *phaseDecoratorTestForgeIndexService) AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error {
	*service.callLog = append(*service.callLog, fmt.Sprintf("AddIndexPointsForPhase(%s)", phase))
	return service.addError
}

// ReadForgeIndexText records the call.
func (service *phaseDecoratorTestForgeIndexService) ReadForgeIndexText() (string, error) {
	*service.callLog = append(*service.callLog, "ReadForgeIndexText")
	return "", nil
}

// newPhaseDecoratorTestFakes returns the two fakes, both writing into one call log.
func newPhaseDecoratorTestFakes() (*phaseDecoratorTestPhaseService, *phaseDecoratorTestForgeIndexService, *[]string) {
	callLog := []string{}
	phaseFake := &phaseDecoratorTestPhaseService{callLog: &callLog}
	forgeIndexFake := &phaseDecoratorTestForgeIndexService{callLog: &callLog}
	return phaseFake, forgeIndexFake, &callLog
}

// forgeDecoratorTestRequireCallLog fails unless the call log holds exactly the wanted calls, in order.
func forgeDecoratorTestRequireCallLog(t *testing.T, callLog *[]string, wantedCalls ...string) {
	t.Helper()

	if strings.Join(*callLog, "|") != strings.Join(wantedCalls, "|") {
		t.Errorf("expected calls %v, got %v", wantedCalls, *callLog)
	}
}

// forgeDecoratorTestCountWarnLines counts the log lines of warn level.
func forgeDecoratorTestCountWarnLines(logText string) int {
	count := 0
	for _, line := range strings.Split(logText, "\n") {
		if strings.Contains(line, "level=WARN") {
			count++
		}
	}
	return count
}

// forgeDecoratorTestRequireOneWarnLineWith fails unless exactly one line is of warn level and that line holds every wanted part.
func forgeDecoratorTestRequireOneWarnLineWith(t *testing.T, logText string, wantedParts ...string) {
	t.Helper()

	if forgeDecoratorTestCountWarnLines(logText) != 1 {
		t.Fatalf("expected exactly one warn line, got log:\n%s", logText)
	}
	for _, line := range strings.Split(logText, "\n") {
		if !strings.Contains(line, "level=WARN") {
			continue
		}
		for _, wantedPart := range wantedParts {
			if !strings.Contains(line, wantedPart) {
				t.Errorf("expected the warn line to hold %q, got %q", wantedPart, line)
			}
		}
	}
}

// forgeDecoratorTestRequireIntakePassed fails unless state.json says intake is passed.
func forgeDecoratorTestRequireIntakePassed(t *testing.T, service types.PhaseService) {
	t.Helper()

	state, err := service.CurrentState()
	requireNoError(t, err, "CurrentState")
	if state.Phases[sharedmodels.PhaseIntake].Status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected intake passed, got %q", state.Phases[sharedmodels.PhaseIntake].Status)
	}
}

// forgeDecoratorTestNewRealForgeIndexingPhaseService builds the real phase service on the forge store and the real
// ForgeIndexService on the project store, joined by the decorator. The two stores are always different.
func forgeDecoratorTestNewRealForgeIndexingPhaseService(forgeStore types.FileStore, projectStore types.FileStore, logger *slog.Logger) types.PhaseService {
	phaseService := newTestPhaseService(forgeStore, newTestClock().currentTime)
	forgeIndexService := shared.NewForgeIndexService(sharedrepositories.NewForgeIndexRepository(projectStore), types.ForgeIndexSettings{}, logger)
	return shared.NewForgeIndexingPhaseService(phaseService, forgeIndexService, logger)
}

// forgeDecoratorTestCreateInitForgeIndex writes the real init FORGE.md of project demo into the project store.
func forgeDecoratorTestCreateInitForgeIndex(t *testing.T, projectStore types.FileStore) {
	t.Helper()

	forgeIndexService := shared.NewForgeIndexService(sharedrepositories.NewForgeIndexRepository(projectStore), types.ForgeIndexSettings{}, testutil.DiscardLogger())
	_, err := forgeIndexService.CreateForgeIndex("demo", "post to X")
	requireNoError(t, err, "creating FORGE.md")
}

// T01 (R12.1, R12.3): the inner call happens first, then the index points of the same phase, once each.
func TestForgeIndexingPhaseServiceAddsIndexPointsAfterThePhasePasses(t *testing.T) {
	phaseFake, forgeIndexFake, callLog := newPhaseDecoratorTestFakes()
	logger, logBuffer := newBufferLoggerForTest()
	service := shared.NewForgeIndexingPhaseService(phaseFake, forgeIndexFake, logger)

	err := service.CompletePhase(sharedmodels.PhaseResearch)

	requireNoError(t, err, "CompletePhase")
	forgeDecoratorTestRequireCallLog(t, callLog, "CompletePhase(research)", "AddIndexPointsForPhase(research)")
	if logBuffer.Len() != 0 {
		t.Errorf("expected an empty log, got %q", logBuffer.String())
	}
}

// T02 (R12.2, E19): an inner error comes back as the same value; nothing is added and nothing is logged.
func TestForgeIndexingPhaseServiceReturnsTheInnerErrorAndAddsNothing(t *testing.T) {
	testCases := []struct {
		name       string
		innerError error
	}{
		{name: "phase not running", innerError: sharederrors.NewErrPhaseNotRunning("research", "pending")},
		{name: "gate not approved", innerError: sharederrors.NewErrGateNotApproved("research_approved", "research", "rejected")},
		{name: "plain failure", innerError: errors.New("save failed")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			phaseFake, forgeIndexFake, callLog := newPhaseDecoratorTestFakes()
			phaseFake.completeError = testCase.innerError
			logger, logBuffer := newBufferLoggerForTest()
			service := shared.NewForgeIndexingPhaseService(phaseFake, forgeIndexFake, logger)

			err := service.CompletePhase(sharedmodels.PhaseResearch)

			if err != testCase.innerError { //nolint:errorlint // R12.2: the inner error must come back unwrapped
				t.Errorf("expected the identical inner error, got %v", err)
			}
			forgeDecoratorTestRequireCallLog(t, callLog, "CompletePhase(research)")
			if logBuffer.Len() != 0 {
				t.Errorf("expected an empty log, got %q", logBuffer.String())
			}
		})
	}
}

// T03 (R12.4, E21): any index error gives nil and exactly one warn line with the phase and the error.
func TestForgeIndexingPhaseServiceLogsAWarningWhenTheIndexFails(t *testing.T) {
	testCases := []struct {
		name       string
		indexError error
	}{
		{name: "reading error", indexError: sharederrors.NewErrReadingForgeIndex("/project/FORGE.md", errors.New("read failed"))},
		{name: "writing error", indexError: sharederrors.NewErrWritingForgeIndex("/project/FORGE.md", errors.New("write failed"))},
		{name: "plain error", indexError: errors.New("something else")},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			phaseFake, forgeIndexFake, callLog := newPhaseDecoratorTestFakes()
			forgeIndexFake.addError = testCase.indexError
			logger, logBuffer := newBufferLoggerForTest()
			service := shared.NewForgeIndexingPhaseService(phaseFake, forgeIndexFake, logger)

			err := service.CompletePhase(sharedmodels.PhaseResearch)

			requireNoError(t, err, "CompletePhase")
			forgeDecoratorTestRequireCallLog(t, callLog, "CompletePhase(research)", "AddIndexPointsForPhase(research)")
			forgeDecoratorTestRequireOneWarnLineWith(t, logBuffer.String(), shared.PhaseDecoratorIndexFailedLog, "phase=research", "error=")
		})
	}
}

// T04 (R12.5): the seven other methods pass their arguments in and the fake's results and errors out.
func TestForgeIndexingPhaseServicePassesOtherMethodsThrough(t *testing.T) {
	expectedState := &sharedmodels.ProjectState{Name: "demo"}
	expectedEntries := []sharedmodels.AuditEntry{{Kind: "gate_decision"}}
	errStart := errors.New("start failed")
	errGate := errors.New("gate failed")
	errBlock := errors.New("block failed")
	errCost := errors.New("cost failed")
	errAppend := errors.New("append failed")
	testCases := []struct {
		name         string
		expectedCall string
		expectedErr  error
		call         func(t *testing.T, service types.PhaseService) error
	}{
		{"CurrentState", "CurrentState", errors.New("state failed"), func(t *testing.T, service types.PhaseService) error {
			t.Helper()
			state, err := service.CurrentState()
			if state != expectedState {
				t.Errorf("expected the fake's state, got %v", state)
			}
			return err
		}},
		{"StartPhase", "StartPhase(design)", errStart, func(_ *testing.T, service types.PhaseService) error {
			return service.StartPhase(sharedmodels.PhaseDesign)
		}},
		{"RecordGate", "RecordGate(intent_signed,approved)", errGate, func(_ *testing.T, service types.PhaseService) error {
			return service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved))
		}},
		{"BlockPhase", "BlockPhase(build,out of money)", errBlock, func(_ *testing.T, service types.PhaseService) error {
			return service.BlockPhase(sharedmodels.PhaseBuild, "out of money")
		}},
		{"AddBuildCost", "AddBuildCost(1.25)", errCost, func(_ *testing.T, service types.PhaseService) error {
			return service.AddBuildCost(1.25, false)
		}},
		{"AppendAudit", "AppendAudit(phase_blocked)", errAppend, func(_ *testing.T, service types.PhaseService) error {
			return service.AppendAudit(sharedmodels.AuditEntry{Kind: sharedmodels.AuditKindPhaseBlocked})
		}},
		{"ListAudit", "ListAudit", errors.New("list failed"), func(t *testing.T, service types.PhaseService) error {
			t.Helper()
			entries, err := service.ListAudit()
			if len(entries) != len(expectedEntries) || entries[0].Kind != expectedEntries[0].Kind {
				t.Errorf("expected the fake's entries, got %v", entries)
			}
			return err
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			phaseFake, forgeIndexFake, callLog := newPhaseDecoratorTestFakes()
			phaseFake.currentState, phaseFake.auditEntries = expectedState, expectedEntries
			phaseFake.setAllErrors(testCase.expectedErr)
			logger, logBuffer := newBufferLoggerForTest()
			service := shared.NewForgeIndexingPhaseService(phaseFake, forgeIndexFake, logger)

			err := testCase.call(t, service)

			if !errors.Is(err, testCase.expectedErr) {
				t.Errorf("expected %v, got %v", testCase.expectedErr, err)
			}
			forgeDecoratorTestRequireCallLog(t, callLog, testCase.expectedCall)
			if logBuffer.Len() != 0 {
				t.Errorf("expected an empty log, got %q", logBuffer.String())
			}
		})
	}
}

// T05 (R12.6, E22): with the real services the intake points reach FORGE.md once; with no FORGE.md none is made.
func TestForgeIndexingPhaseServiceWithRealServicesGrowsForgeIndex(t *testing.T) {
	t.Run("a FORGE.md grows once", func(t *testing.T) {
		forgeStore, projectStore := newInitializedStore(t), storage.NewMemoryFileStore()
		forgeDecoratorTestCreateInitForgeIndex(t, projectStore)
		service := forgeDecoratorTestNewRealForgeIndexingPhaseService(forgeStore, projectStore, testutil.DiscardLogger())

		approveAndCompleteIntake(t, service)

		fileData, err := projectStore.ReadFile(sharedrepositories.ForgeIndexFileName)
		requireNoError(t, err, "reading FORGE.md")
		if count := strings.Count(string(fileData), ".forge/intent.yaml"); count != 1 {
			t.Errorf("expected .forge/intent.yaml listed once, got %d times in:\n%s", count, fileData)
		}
		forgeDecoratorTestRequireIntakePassed(t, service)
	})
	t.Run("no FORGE.md stays missing", func(t *testing.T) {
		forgeStore, projectStore := newInitializedStore(t), storage.NewMemoryFileStore()
		service := forgeDecoratorTestNewRealForgeIndexingPhaseService(forgeStore, projectStore, testutil.DiscardLogger())

		approveAndCompleteIntake(t, service)

		exists, err := projectStore.FileExists(sharedrepositories.ForgeIndexFileName)
		requireNoError(t, err, "checking FORGE.md")
		if exists {
			t.Error("expected no FORGE.md to be created")
		}
	})
}

// T06 (R12.7, E21): FORGE.md cannot be written, yet the phase stays passed, nil comes back and one warn line is logged.
func TestForgeIndexingPhaseServiceKeepsThePhasePassedWhenForgeIndexCannotBeWritten(t *testing.T) {
	forgeStore, projectStore := newInitializedStore(t), storage.NewMemoryFileStore()
	forgeDecoratorTestCreateInitForgeIndex(t, projectStore)
	logger, logBuffer := newBufferLoggerForTest()
	service := forgeDecoratorTestNewRealForgeIndexingPhaseService(forgeStore, writeFailingFileStore{MemoryFileStore: projectStore}, logger)

	approveAndCompleteIntake(t, service)

	forgeDecoratorTestRequireIntakePassed(t, service)
	forgeDecoratorTestRequireOneWarnLineWith(t, logBuffer.String(), shared.PhaseDecoratorIndexFailedLog, "phase=intake", "error=")
}

// T18 (R09.3, R12.4): a secret in FORGE.md is never written to the log, even when the write fails.
func TestForgeIndexingPhaseServiceNeverLogsForgeIndexText(t *testing.T) {
	forgeStore, projectStore := newInitializedStore(t), storage.NewMemoryFileStore()
	forgeDecoratorTestCreateInitForgeIndex(t, projectStore)
	initialData, err := projectStore.ReadFile(sharedrepositories.ForgeIndexFileName)
	requireNoError(t, err, "reading FORGE.md")
	withSecret := string(initialData) + "\n" + phaseDecoratorTestSecretLine + "\n"
	requireNoError(t, projectStore.WriteFile(sharedrepositories.ForgeIndexFileName, []byte(withSecret)), "adding the secret line")
	logger, logBuffer := newBufferLoggerForTest()
	service := forgeDecoratorTestNewRealForgeIndexingPhaseService(forgeStore, writeFailingFileStore{MemoryFileStore: projectStore}, logger)

	approveAndCompleteIntake(t, service)

	forgeDecoratorTestRequireOneWarnLineWith(t, logBuffer.String(), shared.PhaseDecoratorIndexFailedLog)
	if strings.Contains(logBuffer.String(), phaseDecoratorTestSecretLine) || strings.Contains(logBuffer.String(), "sk-or-test") {
		t.Errorf("the log holds FORGE.md text: %q", logBuffer.String())
	}
}

func (service *phaseDecoratorTestPhaseService) SetDifficulty(sharedmodels.ComplexityScore) error {
	return nil
}
func (service *phaseDecoratorTestPhaseService) SetUserDifficulty(int) (sharedmodels.ComplexityScore, error) {
	return sharedmodels.ComplexityScore{}, nil
}
func (service *phaseDecoratorTestPhaseService) SetThinkingFallback(string, string) error { return nil }
func (service *phaseDecoratorTestPhaseService) RecordThinkingFallback(string, string) (bool, error) {
	return false, nil
}
