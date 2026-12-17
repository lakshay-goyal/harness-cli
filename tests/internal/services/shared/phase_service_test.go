package shared_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"strings"
	"testing"
	"time"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// About concurrency (edge case E38, D23, Q01): PhaseService is used by one goroutine at a time and has no
// lock. Two callers at once could lose an update, and the last writer wins. That is the contract, not a
// bug, so no test runs two callers at once.

// File names the phase service reads and writes inside the forge folder.
const (
	testStateFileName = "state.json"
	testAuditFileName = "audit.jsonl"
)

// newTestPhaseService builds a real phase service on top of any FileStore.
func newTestPhaseService(fileStore types.FileStore, currentTime func() time.Time) types.PhaseService {
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	auditRepository := sharedrepositories.NewAuditRepository(fileStore)
	return shared.NewPhaseService(projectRepository, auditRepository, testutil.DiscardLogger(), currentTime)
}

// newInitializedStore returns a memory store that holds a project made by `forge init`.
func newInitializedStore(t *testing.T) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	_, err := newTestProjectService(fileStore).InitProject(context.Background(), requests.InitProjectRequest{Name: "demo", Goal: "post to X"})
	if err != nil {
		t.Fatalf("init failed: %v", err)
	}
	return fileStore
}

// testClock is a clock the test moves forward by hand.
type testClock struct {
	now time.Time
}

// newTestClock starts a clock at testutil.FixedTime.
func newTestClock() *testClock {
	return &testClock{now: testutil.FixedTime}
}

func (clock *testClock) currentTime() time.Time {
	return clock.now
}

func (clock *testClock) advance(duration time.Duration) {
	clock.now = clock.now.Add(duration)
}

// writeFailingFileStore is a memory store whose WriteFile always fails; appends still work.
type writeFailingFileStore struct {
	*storage.MemoryFileStore
}

func (store writeFailingFileStore) WriteFile(string, []byte) error {
	return testutil.ErrDiskFull
}

// appendFailingFileStore is a memory store whose AppendFile always fails; writes still work.
type appendFailingFileStore struct {
	*storage.MemoryFileStore
}

func (store appendFailingFileStore) AppendFile(string, []byte) error {
	return testutil.ErrDiskFull
}

// readFailingFileStore is a memory store whose ReadFile fails with readError for one file.
type readFailingFileStore struct {
	*storage.MemoryFileStore
	failingFileName string
	readError       error
}

func (store readFailingFileStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == store.failingFileName {
		return nil, store.readError
	}
	return store.MemoryFileStore.ReadFile(relativePath)
}

// existsFailingFileStore is a memory store whose FileExists always fails, like a permission-denied stat.
type existsFailingFileStore struct {
	*storage.MemoryFileStore
}

func (store existsFailingFileStore) FileExists(string) (bool, error) {
	return false, fs.ErrPermission
}

// requireNoError stops the test when a setup or action step failed.
func requireNoError(t *testing.T, err error, action string) {
	t.Helper()

	if err != nil {
		t.Fatalf("%s failed: %v", action, err)
	}
}

// isJSONTrue reports whether a decoded JSON value is the boolean true.
func isJSONTrue(value any) bool {
	flag, isBool := value.(bool)
	return isBool && flag
}

// requireExitCode checks the exit code the CLI would use for err.
func requireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (error: %v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// requireInvalidInputField fails unless err is an ErrInvalidInput for the field, with exit code 2.
func requireInvalidInputField(t *testing.T, err error, field string) *sharederrors.ErrInvalidInput {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput for %q, got %v", field, err)
	}
	if invalidInputError.Field != field {
		t.Errorf("expected field %q, got %q", field, invalidInputError.Field)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	return invalidInputError
}

// requirePhaseNotRunning fails unless err is an ErrPhaseNotRunning for the phase with the status, exit 5.
func requirePhaseNotRunning(t *testing.T, err error, phase string, status string) {
	t.Helper()

	var notRunningError *sharederrors.ErrPhaseNotRunning
	if !errors.As(err, &notRunningError) {
		t.Fatalf("expected ErrPhaseNotRunning, got %v", err)
	}
	if notRunningError.Phase != phase || notRunningError.Status != status {
		t.Errorf("expected phase %q status %q, got %q %q", phase, status, notRunningError.Phase, notRunningError.Status)
	}
	expectedMessage := `phase "` + phase + `" is not running (it is ` + status + `)`
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
}

// requirePhaseOutOfOrder fails unless err is an ErrPhaseOutOfOrder naming both phases and the status, exit 5.
func requirePhaseOutOfOrder(t *testing.T, err error, phase string, requiredPhase string, requiredStatus string) {
	t.Helper()

	var outOfOrderError *sharederrors.ErrPhaseOutOfOrder
	if !errors.As(err, &outOfOrderError) {
		t.Fatalf("expected ErrPhaseOutOfOrder, got %v", err)
	}
	if outOfOrderError.Phase != phase || outOfOrderError.RequiredPhase != requiredPhase || outOfOrderError.RequiredPhaseStatus != requiredStatus {
		t.Errorf("expected %q/%q/%q, got %+v", phase, requiredPhase, requiredStatus, outOfOrderError)
	}
	requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
}

// requireGateNotApproved fails unless err is an ErrGateNotApproved for intake with the latest decision, exit 5.
func requireGateNotApproved(t *testing.T, err error, latestDecision string) {
	t.Helper()

	var notApprovedError *sharederrors.ErrGateNotApproved
	if !errors.As(err, &notApprovedError) {
		t.Fatalf("expected ErrGateNotApproved, got %v", err)
	}
	if notApprovedError.Gate != "intent_signed" || notApprovedError.Phase != "intake" || notApprovedError.LatestDecision != latestDecision {
		t.Errorf("expected intent_signed/intake/%q, got %+v", latestDecision, notApprovedError)
	}
	expectedMessage := `cannot complete phase "intake": gate "intent_signed" is not approved (latest decision: ` + latestDecision + `)`
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
}

// loadStoredState reads state.json back through a fresh repository.
func loadStoredState(t *testing.T, fileStore types.FileStore) *sharedmodels.ProjectState {
	t.Helper()

	state, err := sharedrepositories.NewProjectRepository(fileStore).FindProjectState()
	requireNoError(t, err, "loading the stored state")
	return state
}

// readStoredBytes returns the raw bytes of a stored file, or nil when it does not exist.
func readStoredBytes(t *testing.T, fileStore types.FileStore, fileName string) []byte {
	t.Helper()

	data, err := fileStore.ReadFile(fileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	requireNoError(t, err, "reading "+fileName)
	return data
}

// requireStoredBytesUnchanged fails when a stored file differs from what it was before the action.
func requireStoredBytesUnchanged(t *testing.T, fileStore types.FileStore, fileName string, before []byte) {
	t.Helper()

	if after := readStoredBytes(t, fileStore, fileName); !bytes.Equal(after, before) {
		t.Errorf("expected %s unchanged, it changed from\n%s\nto\n%s", fileName, before, after)
	}
}

// listStoredAudit reads audit.jsonl back through a fresh repository.
func listStoredAudit(t *testing.T, fileStore types.FileStore) []sharedmodels.AuditEntry {
	t.Helper()

	entries, err := sharedrepositories.NewAuditRepository(fileStore).FindAuditEntries()
	requireNoError(t, err, "reading the audit log")
	return entries
}

// newVersionTwoState builds a state with all eight phases pending and every phase up to lastPassed passed.
// Pass "" to leave every phase pending.
func newVersionTwoState(lastPassed sharedmodels.ProjectPhase) *sharedmodels.ProjectState {
	state := &sharedmodels.ProjectState{
		SchemaVersion: 2,
		Name:          "demo",
		Goal:          "post to X",
		Phase:         sharedmodels.PhaseIntake,
		Phases:        map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{},
		Gates:         []sharedmodels.GateRecord{},
		CreatedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}
	stillPassing := lastPassed != ""
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		record := sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPending}
		if stillPassing {
			record = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPassed, Attempts: 1}
		}
		state.Phases[phaseGate.Phase] = record
		if phaseGate.Phase == lastPassed {
			stillPassing = false
		}
	}
	return state
}

// saveState stores a hand-made state, the way a hand edit or an old run would leave it.
func saveState(t *testing.T, fileStore types.FileStore, state *sharedmodels.ProjectState) {
	t.Helper()

	requireNoError(t, sharedrepositories.NewProjectRepository(fileStore).SaveProjectState(state), "saving the test state")
}

// writeRawFile stores raw bytes under a file name.
func writeRawFile(t *testing.T, fileStore types.FileStore, fileName string, content string) {
	t.Helper()

	requireNoError(t, fileStore.WriteFile(fileName, []byte(content)), "writing "+fileName)
}

// runningPhase returns a running record started at the given time.
func runningPhase(startedAt time.Time) sharedmodels.PhaseRecord {
	return sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusRunning, Attempts: 1, StartedAt: &startedAt}
}

// gateDecision returns a gate record for intent_signed with the given decision, decided by the user.
func gateDecision(decision string) sharedmodels.GateRecord {
	return sharedmodels.GateRecord{Gate: sharedmodels.GateIntentSigned, Decision: decision, DecidedBy: sharedmodels.GateDeciderUser}
}

// approveAndCompleteIntake starts intake, approves its gate and completes it.
func approveAndCompleteIntake(t *testing.T, service types.PhaseService) {
	t.Helper()

	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved)), "approving intent_signed")
	requireNoError(t, service.CompletePhase(sharedmodels.PhaseIntake), "completing intake")
}

// T14 (R07): starting intake on a new project makes it running and saves that.
func TestStartPhaseIntakeOnANewProjectSetsItRunning(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.StartPhase(sharedmodels.PhaseIntake)

	requireNoError(t, err, "StartPhase(intake)")
	state := loadStoredState(t, fileStore)
	intake := state.Phases[sharedmodels.PhaseIntake]
	if intake.Status != sharedmodels.PhaseStatusRunning || intake.Attempts != 1 {
		t.Errorf("expected running with 1 attempt, got %+v", intake)
	}
	if intake.StartedAt == nil || !intake.StartedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected started_at %v, got %v", testutil.FixedTime, intake.StartedAt)
	}
	if intake.FinishedAt != nil || intake.ResumedAt != nil {
		t.Errorf("expected no finished_at or resumed_at, got %+v", intake)
	}
	if state.Phase != sharedmodels.PhaseIntake {
		t.Errorf("expected project phase intake, got %q", state.Phase)
	}
}

// T15 (R08, E08): research cannot start unless intake passed; the error names the status and nothing is saved.
func TestStartPhaseBeforePreviousPhasePassedReturnsPhaseOutOfOrder(t *testing.T) {
	testCases := []struct {
		name         string
		intakeStatus sharedmodels.PhaseStatus
	}{
		{name: "pending", intakeStatus: sharedmodels.PhaseStatusPending},
		{name: "running", intakeStatus: sharedmodels.PhaseStatusRunning},
		{name: "blocked", intakeStatus: sharedmodels.PhaseStatusBlocked},
		{name: "stale", intakeStatus: sharedmodels.PhaseStatusStale},
		{name: "unknown status done", intakeStatus: sharedmodels.PhaseStatus("done")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			state := newVersionTwoState("")
			state.Phases[sharedmodels.PhaseIntake] = sharedmodels.PhaseRecord{Status: testCase.intakeStatus, Attempts: 1}
			saveState(t, fileStore, state)
			stateBefore := readStoredBytes(t, fileStore, testStateFileName)
			service := newTestPhaseService(fileStore, testutil.FixedClock())

			err := service.StartPhase(sharedmodels.PhaseResearch)

			requirePhaseOutOfOrder(t, err, "research", "intake", string(testCase.intakeStatus))
			if !strings.Contains(err.Error(), "(it is "+string(testCase.intakeStatus)+")") {
				t.Errorf("expected the message to name the status, got %q", err.Error())
			}
			requireStoredBytesUnchanged(t, fileStore, testStateFileName, stateBefore)
		})
	}
}

// T16 (R07, R09, E16): re-running research marks design and build stale, leaves verify pending and audits it once.
func TestStartPhaseAgainMarksLaterPhasesStaleAndAuditsIt(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	firstStart := testutil.FixedTime
	firstFinish := testutil.FixedTime.Add(10 * time.Minute)
	state := newVersionTwoState(sharedmodels.PhaseDesign)
	state.Phases[sharedmodels.PhaseResearch] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPassed, Attempts: 1, StartedAt: &firstStart, FinishedAt: &firstFinish}
	state.Phases[sharedmodels.PhaseBuild] = runningPhase(firstFinish)
	saveState(t, fileStore, state)
	clock := newTestClock()
	clock.advance(time.Hour)
	service := newTestPhaseService(fileStore, clock.currentTime)

	err := service.StartPhase(sharedmodels.PhaseResearch)

	requireNoError(t, err, "StartPhase(research)")
	storedState := loadStoredState(t, fileStore)
	if storedState.Phases[sharedmodels.PhaseDesign].Status != sharedmodels.PhaseStatusStale || storedState.Phases[sharedmodels.PhaseBuild].Status != sharedmodels.PhaseStatusStale {
		t.Errorf("expected design and build stale, got %+v", storedState.Phases)
	}
	if storedState.Phases[sharedmodels.PhaseVerify].Status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected verify to stay pending, got %q", storedState.Phases[sharedmodels.PhaseVerify].Status)
	}
	research := storedState.Phases[sharedmodels.PhaseResearch]
	if research.Status != sharedmodels.PhaseStatusRunning || research.Attempts != 2 || research.FinishedAt != nil {
		t.Errorf("expected research running, 2 attempts, no finished_at, got %+v", research)
	}
	if research.StartedAt == nil || !research.StartedAt.Equal(clock.now) {
		t.Errorf("expected a new started_at %v, got %v", clock.now, research.StartedAt)
	}
	if !storedState.UpdatedAt.Equal(clock.now) {
		t.Errorf("expected updated_at %v, got %v", clock.now, storedState.UpdatedAt)
	}
	auditEntries := listStoredAudit(t, fileStore)
	if len(auditEntries) != 1 {
		t.Fatalf("expected one audit entry, got %+v", auditEntries)
	}
	expectedEntry := sharedmodels.AuditEntry{
		SchemaVersion: 1, At: clock.now, Kind: sharedmodels.AuditKindPhasesMarkedStale, Subject: "research",
		Detail: "design, build marked stale because research started again", By: "forge",
	}
	if !sameAuditEntry(auditEntries[0], expectedEntry) {
		t.Errorf("expected %+v, got %+v", expectedEntry, auditEntries[0])
	}
}

// T17 (R09, E17): starting intake when nothing later has started writes no audit entry.
func TestStartPhaseWithNothingLaterStartedWritesNoAuditEntry(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.StartPhase(sharedmodels.PhaseIntake)

	requireNoError(t, err, "StartPhase(intake)")
	auditEntries, listError := service.ListAudit()
	requireNoError(t, listError, "ListAudit")
	if len(auditEntries) != 0 {
		t.Errorf("expected no audit entries, got %+v", auditEntries)
	}
}

// T18 (R10, E09): after a crash a new service resumes the running phase and the earlier approval still counts.
func TestStartPhaseOnARunningPhaseResumesAndKeepsTheApproval(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newTestClock()
	serviceBeforeCrash := newTestPhaseService(fileStore, clock.currentTime)
	requireNoError(t, serviceBeforeCrash.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	requireNoError(t, serviceBeforeCrash.RecordGate(gateDecision(sharedmodels.GateDecisionApproved)), "approving intent_signed")
	clock.advance(30 * time.Minute)
	serviceAfterCrash := newTestPhaseService(fileStore, clock.currentTime)

	resumeError := serviceAfterCrash.StartPhase(sharedmodels.PhaseIntake)
	completeError := serviceAfterCrash.CompletePhase(sharedmodels.PhaseIntake)

	requireNoError(t, resumeError, "resuming intake")
	requireNoError(t, completeError, "completing intake after the resume")
	intake := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseIntake]
	if intake.Status != sharedmodels.PhaseStatusPassed || intake.Attempts != 2 {
		t.Errorf("expected passed after 2 attempts, got %+v", intake)
	}
	if intake.StartedAt == nil || !intake.StartedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected started_at kept at %v, got %v", testutil.FixedTime, intake.StartedAt)
	}
	if intake.ResumedAt == nil || !intake.ResumedAt.Equal(clock.now) {
		t.Errorf("expected resumed_at %v, got %v", clock.now, intake.ResumedAt)
	}
}

// T19 (R10, R26): a fresh service instance sees a phase that was left running.
func TestCurrentStateReportsAPhaseLeftRunningAfterACrash(t *testing.T) {
	fileStore := newInitializedStore(t)
	requireNoError(t, newTestPhaseService(fileStore, testutil.FixedClock()).StartPhase(sharedmodels.PhaseIntake), "starting intake")
	freshService := newTestPhaseService(fileStore, testutil.FixedClock())

	state, err := freshService.CurrentState()

	requireNoError(t, err, "CurrentState")
	intake := state.Phases[sharedmodels.PhaseIntake]
	if intake.Status != sharedmodels.PhaseStatusRunning || intake.Attempts != 1 || intake.StartedAt == nil || !intake.StartedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected intake running since %v with 1 attempt, got %+v", testutil.FixedTime, intake)
	}
}

// T20 (R11, D14): a gate decision gets the service time, is saved, and is audited with the note.
func TestRecordGateWhilePhaseRunningSavesTheDecisionAndAuditsIt(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newTestClock()
	service := newTestPhaseService(fileStore, clock.currentTime)
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	clock.advance(5 * time.Minute)
	gateRecord := gateDecision(sharedmodels.GateDecisionApproved)
	gateRecord.Note = "looks good"
	gateRecord.DecidedAt = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

	err := service.RecordGate(gateRecord)

	requireNoError(t, err, "RecordGate")
	gates := loadStoredState(t, fileStore).Gates
	if len(gates) != 1 || gates[0].Gate != sharedmodels.GateIntentSigned || gates[0].Note != "looks good" {
		t.Fatalf("expected one saved gate record, got %+v", gates)
	}
	if !gates[0].DecidedAt.Equal(clock.now) {
		t.Errorf("expected decided_at %v (caller time ignored), got %v", clock.now, gates[0].DecidedAt)
	}
	auditEntries := listStoredAudit(t, fileStore)
	expectedEntry := sharedmodels.AuditEntry{
		SchemaVersion: 1, At: clock.now, Kind: sharedmodels.AuditKindGateDecision, Subject: "intent_signed",
		Detail: "approved by user: looks good", By: "user",
	}
	if len(auditEntries) != 1 || !sameAuditEntry(auditEntries[0], expectedEntry) {
		t.Errorf("expected %+v, got %+v", expectedEntry, auditEntries)
	}
}

// T21 (R12): an unknown gate, decision or decider is invalid input naming the field; nothing is saved.
func TestRecordGateRejectsInvalidInput(t *testing.T) {
	testCases := []struct {
		name          string
		gate          sharedmodels.GateName
		decision      string
		decidedBy     string
		expectedField string
	}{
		{name: "unknown gate", gate: "x", decision: "approved", decidedBy: "user", expectedField: "gate"},
		{name: "unknown decision", gate: sharedmodels.GateIntentSigned, decision: "maybe", decidedBy: "user", expectedField: "decision"},
		{name: "unknown decider", gate: sharedmodels.GateIntentSigned, decision: "approved", decidedBy: "bot", expectedField: "decided_by"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			service := newTestPhaseService(fileStore, testutil.FixedClock())
			requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
			stateBefore := readStoredBytes(t, fileStore, testStateFileName)

			err := service.RecordGate(sharedmodels.GateRecord{Gate: testCase.gate, Decision: testCase.decision, DecidedBy: testCase.decidedBy})

			_ = requireInvalidInputField(t, err, testCase.expectedField)
			requireStoredBytesUnchanged(t, fileStore, testStateFileName, stateBefore)
			if auditEntries := listStoredAudit(t, fileStore); len(auditEntries) != 0 {
				t.Errorf("expected no audit entry, got %+v", auditEntries)
			}
		})
	}
	t.Run("unknown gate message", func(t *testing.T) {
		service := newTestPhaseService(newInitializedStore(t), testutil.FixedClock())

		err := service.RecordGate(sharedmodels.GateRecord{Gate: "x", Decision: "approved", DecidedBy: "user"})

		if err == nil || err.Error() != `invalid gate: unknown gate "x"` {
			t.Errorf("unexpected error %v", err)
		}
	})
}

// T22 (R13): a gate cannot be recorded while its phase is not running.
func TestRecordGateWhenItsPhaseIsNotRunningReturnsPhaseNotRunning(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	stateBefore := readStoredBytes(t, fileStore, testStateFileName)

	err := service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved))

	requirePhaseNotRunning(t, err, "intake", "pending")
	requireStoredBytesUnchanged(t, fileStore, testStateFileName, stateBefore)
	if auditEntries := listStoredAudit(t, fileStore); len(auditEntries) != 0 {
		t.Errorf("expected no audit entry, got %+v", auditEntries)
	}
}

// T23 (R14): an approved gate lets the running phase pass, with finished_at set to now.
func TestCompletePhaseWithApprovedGateMarksItPassed(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newTestClock()
	service := newTestPhaseService(fileStore, clock.currentTime)
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved)), "approving intent_signed")
	clock.advance(5 * time.Minute)

	err := service.CompletePhase(sharedmodels.PhaseIntake)

	requireNoError(t, err, "CompletePhase(intake)")
	state := loadStoredState(t, fileStore)
	intake := state.Phases[sharedmodels.PhaseIntake]
	if intake.Status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected intake passed, got %q", intake.Status)
	}
	if intake.FinishedAt == nil || !intake.FinishedAt.Equal(clock.now) {
		t.Errorf("expected finished_at %v, got %v", clock.now, intake.FinishedAt)
	}
	if !state.UpdatedAt.Equal(clock.now) {
		t.Errorf("expected updated_at %v, got %v", clock.now, state.UpdatedAt)
	}
}

// T24 (R15, E14, E15): without an approval for this run, completing fails, names the latest decision and saves nothing.
func TestCompletePhaseWithoutApprovalForThisRunReturnsGateNotApproved(t *testing.T) {
	testCases := []struct {
		name                   string
		arrange                func(t *testing.T, service types.PhaseService, clock *testClock)
		expectedLatestDecision string
	}{
		{
			name: "no record",
			arrange: func(t *testing.T, service types.PhaseService, clock *testClock) {
				t.Helper()

				requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
			},
			expectedLatestDecision: "none",
		},
		{
			name: "rejected",
			arrange: func(t *testing.T, service types.PhaseService, clock *testClock) {
				t.Helper()

				requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
				requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionRejected)), "rejecting")
			},
			expectedLatestDecision: "rejected",
		},
		{
			name: "approved then rejected",
			arrange: func(t *testing.T, service types.PhaseService, clock *testClock) {
				t.Helper()

				requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
				requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved)), "approving")
				clock.advance(time.Minute)
				requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionRejected)), "rejecting")
			},
			expectedLatestDecision: "rejected",
		},
		{
			name: "approved in an earlier run",
			arrange: func(t *testing.T, service types.PhaseService, clock *testClock) {
				t.Helper()

				approveAndCompleteIntake(t, service)
				clock.advance(time.Hour)
				requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "re-running intake")
			},
			expectedLatestDecision: "approved before this run started",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			clock := newTestClock()
			service := newTestPhaseService(fileStore, clock.currentTime)
			testCase.arrange(t, service, clock)
			clock.advance(time.Minute)
			stateBefore := readStoredBytes(t, fileStore, testStateFileName)

			err := service.CompletePhase(sharedmodels.PhaseIntake)

			requireGateNotApproved(t, err, testCase.expectedLatestDecision)
			requireStoredBytesUnchanged(t, fileStore, testStateFileName, stateBefore)
		})
	}
}

// T25 (R14, D20): monitor has no gate, so it passes without any gate record.
func TestCompletePhaseMonitorNeedsNoGate(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	saveState(t, fileStore, newVersionTwoState(sharedmodels.PhaseDeploy))
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.StartPhase(sharedmodels.PhaseMonitor), "starting monitor")

	err := service.CompletePhase(sharedmodels.PhaseMonitor)

	requireNoError(t, err, "CompletePhase(monitor)")
	if status := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseMonitor].Status; status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected monitor passed, got %q", status)
	}
}

// T26 (R16, E13): completing or blocking a phase that is not running fails with exit 5 and saves nothing.
func TestCompleteOrBlockPhaseWhenNotRunningReturnsPhaseNotRunning(t *testing.T) {
	testCases := []struct {
		name           string
		arrange        func(t *testing.T, service types.PhaseService)
		act            func(service types.PhaseService) error
		expectedStatus string
	}{
		{
			name: "complete a pending phase",
			arrange: func(t *testing.T, service types.PhaseService) {
				t.Helper()
			},
			act:            func(service types.PhaseService) error { return service.CompletePhase(sharedmodels.PhaseIntake) },
			expectedStatus: "pending",
		},
		{
			name:           "complete a passed phase twice",
			arrange:        approveAndCompleteIntake,
			act:            func(service types.PhaseService) error { return service.CompletePhase(sharedmodels.PhaseIntake) },
			expectedStatus: "passed",
		},
		{
			name: "block a pending phase",
			arrange: func(t *testing.T, service types.PhaseService) {
				t.Helper()
			},
			act: func(service types.PhaseService) error {
				return service.BlockPhase(sharedmodels.PhaseIntake, "no sources")
			},
			expectedStatus: "pending",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			service := newTestPhaseService(fileStore, testutil.FixedClock())
			testCase.arrange(t, service)
			stateBefore := readStoredBytes(t, fileStore, testStateFileName)

			err := testCase.act(service)

			requirePhaseNotRunning(t, err, "intake", testCase.expectedStatus)
			requireStoredBytesUnchanged(t, fileStore, testStateFileName, stateBefore)
		})
	}
}

// T27 (R17): blocking a running phase stores the trimmed reason and finished_at, and audits it.
func TestBlockPhaseRecordsTheReasonAndAuditsIt(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newTestClock()
	service := newTestPhaseService(fileStore, clock.currentTime)
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	clock.advance(7 * time.Minute)

	err := service.BlockPhase(sharedmodels.PhaseIntake, "  fix budget spent on node draft \n")

	requireNoError(t, err, "BlockPhase(intake)")
	intake := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseIntake]
	if intake.Status != sharedmodels.PhaseStatusBlocked || intake.BlockedReason != "fix budget spent on node draft" {
		t.Errorf("expected blocked with the trimmed reason, got %+v", intake)
	}
	if intake.FinishedAt == nil || !intake.FinishedAt.Equal(clock.now) {
		t.Errorf("expected finished_at %v, got %v", clock.now, intake.FinishedAt)
	}
	expectedEntry := sharedmodels.AuditEntry{
		SchemaVersion: 1, At: clock.now, Kind: sharedmodels.AuditKindPhaseBlocked, Subject: "intake",
		Detail: "fix budget spent on node draft", By: "forge",
	}
	if auditEntries := listStoredAudit(t, fileStore); len(auditEntries) != 1 || !sameAuditEntry(auditEntries[0], expectedEntry) {
		t.Errorf("expected %+v, got %+v", expectedEntry, auditEntries)
	}
}

// T28 (R18, E19): a blank reason is invalid input for field reason.
func TestBlockPhaseWithBlankReasonReturnsInvalidInput(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")

	err := service.BlockPhase(sharedmodels.PhaseIntake, "   ")

	_ = requireInvalidInputField(t, err, "reason")
	if err.Error() != "invalid reason: is required" {
		t.Errorf("unexpected message %q", err.Error())
	}
	if status := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseIntake].Status; status != sharedmodels.PhaseStatusRunning {
		t.Errorf("expected intake still running, got %q", status)
	}
}

// T29 (R07): starting a blocked phase again clears the reason and counts a second attempt.
func TestStartPhaseAfterBlockClearsTheReason(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	requireNoError(t, service.BlockPhase(sharedmodels.PhaseIntake, "no sources"), "blocking intake")

	err := service.StartPhase(sharedmodels.PhaseIntake)

	requireNoError(t, err, "restarting intake")
	intake := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseIntake]
	if intake.Status != sharedmodels.PhaseStatusRunning || intake.BlockedReason != "" || intake.Attempts != 2 || intake.FinishedAt != nil {
		t.Errorf("expected running, no reason, 2 attempts, no finished_at, got %+v", intake)
	}
}

// T30 (R19): build costs add up and are saved.
func TestAddBuildCostAddsUp(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	firstError := service.AddBuildCost(0.25, false)
	secondError := service.AddBuildCost(0.5, false)

	requireNoError(t, firstError, "adding 0.25")
	requireNoError(t, secondError, "adding 0.5")
	if cost := loadStoredState(t, fileStore).BuildCostUSD; cost != 0.75 {
		t.Errorf("expected build cost 0.75, got %v", cost)
	}
}

// T31 (R19, E18): a negative, NaN or infinite amount is invalid input and the cost stays as it was.
func TestAddBuildCostRejectsInvalidAmounts(t *testing.T) {
	testCases := []struct {
		name    string
		costUSD float64
	}{
		{name: "negative", costUSD: -0.1},
		{name: "not a number", costUSD: math.NaN()},
		{name: "infinite", costUSD: math.Inf(1)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			service := newTestPhaseService(fileStore, testutil.FixedClock())
			requireNoError(t, service.AddBuildCost(0.25, false), "adding 0.25")

			err := service.AddBuildCost(testCase.costUSD, false)

			_ = requireInvalidInputField(t, err, "cost_usd")
			if err.Error() != "invalid cost_usd: must be a finite amount of 0 or more" {
				t.Errorf("unexpected message %q", err.Error())
			}
			if cost := loadStoredState(t, fileStore).BuildCostUSD; cost != 0.25 {
				t.Errorf("expected the cost to stay 0.25, got %v", cost)
			}
		})
	}
}

// T32 (R20, D14): AppendAudit stamps the service time and schema version 1, ignoring the caller's time.
func TestAppendAuditStampsTimeAndSchemaVersion(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	entry := sharedmodels.AuditEntry{At: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC), Kind: "gap_override", Subject: "gap-1", Detail: "accepted by user", By: "user"}

	err := service.AppendAudit(entry)

	requireNoError(t, err, "AppendAudit")
	auditEntries := listStoredAudit(t, fileStore)
	if len(auditEntries) != 1 {
		t.Fatalf("expected one entry, got %+v", auditEntries)
	}
	if !auditEntries[0].At.Equal(testutil.FixedTime) || auditEntries[0].SchemaVersion != 1 {
		t.Errorf("expected at %v and schema version 1, got %+v", testutil.FixedTime, auditEntries[0])
	}
	if auditEntries[0].Kind != "gap_override" || auditEntries[0].Subject != "gap-1" || auditEntries[0].By != "user" {
		t.Errorf("expected the caller's fields kept, got %+v", auditEntries[0])
	}
}

// T33 (R20): a blank kind or by is invalid input and nothing is appended.
func TestAppendAuditRejectsBlankKindOrBy(t *testing.T) {
	testCases := []struct {
		name          string
		entry         sharedmodels.AuditEntry
		expectedField string
	}{
		{name: "empty kind", entry: sharedmodels.AuditEntry{Kind: "", Subject: "gap-1", By: "user"}, expectedField: "kind"},
		{name: "blank by", entry: sharedmodels.AuditEntry{Kind: "gap_override", Subject: "gap-1", By: "  "}, expectedField: "by"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			service := newTestPhaseService(fileStore, testutil.FixedClock())

			err := service.AppendAudit(testCase.entry)

			invalidInputError := requireInvalidInputField(t, err, testCase.expectedField)
			if invalidInputError.Reason != "is required" {
				t.Errorf("expected reason \"is required\", got %q", invalidInputError.Reason)
			}
			if readStoredBytes(t, fileStore, testAuditFileName) != nil {
				t.Error("expected no audit file to be written")
			}
		})
	}
}

// T34 (R21, E11): when the audit append fails, RecordGate returns ErrSavingAudit and state.json is untouched.
func TestRecordGateWhenAuditAppendFailsLeavesStateUnchanged(t *testing.T) {
	memoryStore := newInitializedStore(t)
	requireNoError(t, newTestPhaseService(memoryStore, testutil.FixedClock()).StartPhase(sharedmodels.PhaseIntake), "starting intake")
	stateBefore := readStoredBytes(t, memoryStore, testStateFileName)
	service := newTestPhaseService(appendFailingFileStore{MemoryFileStore: memoryStore}, testutil.FixedClock())

	err := service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved))

	var savingAuditError *sharederrors.ErrSavingAudit
	if !errors.As(err, &savingAuditError) {
		t.Fatalf("expected ErrSavingAudit, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Error("expected the storage error to be kept")
	}
	if err.Error() != "could not append to the audit log: disk full" {
		t.Errorf("unexpected message %q", err.Error())
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	requireStoredBytesUnchanged(t, memoryStore, testStateFileName, stateBefore)
}

// T34, extended (R21, D13): when the audit append fails, BlockPhase and a StartPhase that marks phases stale
// return ErrSavingAudit and leave state.json untouched.
func TestBlockOrStartPhaseWhenAuditAppendFailsLeavesStateUnchanged(t *testing.T) {
	testCases := []struct {
		name    string
		arrange func(t *testing.T, fileStore *storage.MemoryFileStore)
		act     func(service types.PhaseService) error
	}{
		{
			name: "BlockPhase",
			arrange: func(t *testing.T, fileStore *storage.MemoryFileStore) {
				t.Helper()

				state := newVersionTwoState("")
				state.Phases[sharedmodels.PhaseIntake] = runningPhase(testutil.FixedTime)
				saveState(t, fileStore, state)
			},
			act: func(service types.PhaseService) error {
				return service.BlockPhase(sharedmodels.PhaseIntake, "no sources")
			},
		},
		{
			name: "StartPhase marking later phases stale",
			arrange: func(t *testing.T, fileStore *storage.MemoryFileStore) {
				t.Helper()

				saveState(t, fileStore, newVersionTwoState(sharedmodels.PhaseDesign))
			},
			act: func(service types.PhaseService) error { return service.StartPhase(sharedmodels.PhaseResearch) },
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			testCase.arrange(t, memoryStore)
			stateBefore := readStoredBytes(t, memoryStore, testStateFileName)
			service := newTestPhaseService(appendFailingFileStore{MemoryFileStore: memoryStore}, testutil.FixedClock())

			err := testCase.act(service)

			var savingAuditError *sharederrors.ErrSavingAudit
			if !errors.As(err, &savingAuditError) {
				t.Fatalf("expected ErrSavingAudit, got %v", err)
			}
			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Error("expected the storage error to be kept")
			}
			requireExitCode(t, err, sharederrors.ExitCodeInternalError)
			requireStoredBytesUnchanged(t, memoryStore, testStateFileName, stateBefore)
		})
	}
}

// T35 (R24, E12): when state.json cannot be written the service returns ErrSavingProject with the cause.
func TestPhaseServiceReturnsSavingErrorWhenStateWriteFails(t *testing.T) {
	memoryStore := newInitializedStore(t)
	service := newTestPhaseService(writeFailingFileStore{MemoryFileStore: memoryStore}, testutil.FixedClock())

	err := service.StartPhase(sharedmodels.PhaseIntake)

	var savingError *sharederrors.ErrSavingProject
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingProject, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Error("expected the storage error to be kept")
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
}

// T36 (R24, E04): corrupt bytes are wrapped in ErrLoadingProject and keep ErrProjectStateCorrupt.
func TestPhaseServiceWrapsCorruptStateInLoadingError(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	writeRawFile(t, fileStore, testStateFileName, `{"schema_version": 2, "na`)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	_, err := service.CurrentState()

	var loadingError *sharederrors.ErrLoadingProject
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingProject, got %v", err)
	}
	var corruptError *sharederrors.ErrProjectStateCorrupt
	if !errors.As(err, &corruptError) {
		t.Errorf("expected the cause ErrProjectStateCorrupt to be kept, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
}

// T37 (R22): ListAudit returns entries in order, or ErrLoadingAudit for a corrupt line.
func TestListAuditReturnsEntriesInOrderOrLoadingError(t *testing.T) {
	t.Run("two entries in order", func(t *testing.T) {
		service := newTestPhaseService(newInitializedStore(t), testutil.FixedClock())
		requireNoError(t, service.AppendAudit(sharedmodels.AuditEntry{Kind: "first_kind", By: "user"}), "first append")
		requireNoError(t, service.AppendAudit(sharedmodels.AuditEntry{Kind: "second_kind", By: "forge"}), "second append")

		auditEntries, err := service.ListAudit()

		requireNoError(t, err, "ListAudit")
		if len(auditEntries) != 2 || auditEntries[0].Kind != "first_kind" || auditEntries[1].Kind != "second_kind" {
			t.Errorf("expected both entries in order, got %+v", auditEntries)
		}
	})

	t.Run("corrupt line", func(t *testing.T) {
		fileStore := newInitializedStore(t)
		service := newTestPhaseService(fileStore, testutil.FixedClock())
		requireNoError(t, service.AppendAudit(sharedmodels.AuditEntry{Kind: "first_kind", By: "user"}), "first append")
		requireNoError(t, fileStore.AppendFile(testAuditFileName, []byte("not json\n")), "appending a bad line")

		_, err := service.ListAudit()

		var loadingAuditError *sharederrors.ErrLoadingAudit
		if !errors.As(err, &loadingAuditError) {
			t.Fatalf("expected ErrLoadingAudit, got %v", err)
		}
		var auditCorruptError *sharederrors.ErrAuditCorrupt
		if !errors.As(err, &auditCorruptError) || auditCorruptError.LineNumber != 2 {
			t.Errorf("expected ErrAuditCorrupt on line 2, got %v", err)
		}
		if !strings.HasPrefix(err.Error(), "could not read the audit log: audit.jsonl line 2 is not a valid audit entry: ") {
			t.Errorf("unexpected message %q", err.Error())
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	})
}

// T38 (R23, E23): every method run before `forge init` returns ErrProjectNotFound (exit 3).
func TestPhaseServiceWithoutProjectReturnsProjectNotFound(t *testing.T) {
	testCases := []struct {
		name string
		act  func(service types.PhaseService) error
	}{
		{name: "CurrentState", act: func(service types.PhaseService) error {
			_, err := service.CurrentState()
			return err
		}},
		{name: "StartPhase", act: func(service types.PhaseService) error { return service.StartPhase(sharedmodels.PhaseIntake) }},
		{name: "RecordGate", act: func(service types.PhaseService) error {
			return service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved))
		}},
		{name: "CompletePhase", act: func(service types.PhaseService) error { return service.CompletePhase(sharedmodels.PhaseIntake) }},
		{name: "BlockPhase", act: func(service types.PhaseService) error {
			return service.BlockPhase(sharedmodels.PhaseIntake, "no sources")
		}},
		{name: "AddBuildCost", act: func(service types.PhaseService) error { return service.AddBuildCost(0.25, false) }},
		{name: "AppendAudit", act: func(service types.PhaseService) error {
			return service.AppendAudit(sharedmodels.AuditEntry{Kind: "gap_override", By: "user"})
		}},
		{name: "ListAudit", act: func(service types.PhaseService) error {
			_, err := service.ListAudit()
			return err
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestPhaseService(storage.NewMemoryFileStore(), testutil.FixedClock())

			err := testCase.act(service)

			var notFoundError *sharederrors.ErrProjectNotFound
			if !errors.As(err, &notFoundError) {
				t.Fatalf("expected ErrProjectNotFound, got %v", err)
			}
			requireExitCode(t, err, sharederrors.ExitCodeNotFound)
		})
	}
}

// T39 (R23, E24): a phase name outside the eight phases is invalid input for field phase.
func TestPhaseServiceRejectsUnknownPhase(t *testing.T) {
	testCases := []struct {
		name string
		act  func(service types.PhaseService) error
	}{
		{name: "StartPhase", act: func(service types.PhaseService) error { return service.StartPhase("review") }},
		{name: "CompletePhase", act: func(service types.PhaseService) error { return service.CompletePhase("review") }},
		{name: "BlockPhase", act: func(service types.PhaseService) error { return service.BlockPhase("review", "no sources") }},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestPhaseService(newInitializedStore(t), testutil.FixedClock())

			err := testCase.act(service)

			_ = requireInvalidInputField(t, err, "phase")
			if err.Error() != `invalid phase: unknown phase "review"` {
				t.Errorf("unexpected message %q", err.Error())
			}
		})
	}
}

// T55 (§4.2, edge case E04): `phases: null` or an unknown key in phases does not stop StartPhase(intake).
func TestStartPhaseWorksWithNullPhasesOrAnUnknownPhaseKey(t *testing.T) {
	testCases := []struct {
		name   string
		phases string
	}{
		{name: "phases is null", phases: `null`},
		{name: "unknown phase key", phases: `{"review": {"status": "passed", "attempts": 1}}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			writeRawFile(t, fileStore, testStateFileName, `{"schema_version": 2, "name": "demo", "goal": "post to X", "phase": "intake", "phases": `+testCase.phases+`, "gates": [], "build_cost_usd": 0, "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}`)
			service := newTestPhaseService(fileStore, testutil.FixedClock())

			err := service.StartPhase(sharedmodels.PhaseIntake)

			requireNoError(t, err, "StartPhase(intake)")
			if status := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseIntake].Status; status != sharedmodels.PhaseStatusRunning {
				t.Errorf("expected intake running, got %q", status)
			}
		})
	}
}

// T56 (R24, edge case E07): a state.json that exists but cannot be read gives ErrLoadingProject with the cause.
func TestPhaseServiceWrapsStateReadFailureInLoadingError(t *testing.T) {
	testCases := []struct {
		name      string
		readError error
	}{
		{name: "permission denied", readError: fs.ErrPermission},
		{name: "removed between the check and the read", readError: fs.ErrNotExist},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := readFailingFileStore{MemoryFileStore: newInitializedStore(t), failingFileName: testStateFileName, readError: testCase.readError}
			service := newTestPhaseService(fileStore, testutil.FixedClock())

			_, err := service.CurrentState()

			var loadingError *sharederrors.ErrLoadingProject
			if !errors.As(err, &loadingError) {
				t.Fatalf("expected ErrLoadingProject, got %v", err)
			}
			if !errors.Is(err, testCase.readError) {
				t.Errorf("expected the cause %v to be kept, got %v", testCase.readError, err)
			}
			requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		})
	}
}

// T56, extended (R24): when checking for the project itself fails, the service returns ErrLoadingProject with the cause.
func TestPhaseServiceWrapsProjectCheckFailureInLoadingError(t *testing.T) {
	fileStore := existsFailingFileStore{MemoryFileStore: newInitializedStore(t)}
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	_, err := service.CurrentState()

	var loadingError *sharederrors.ErrLoadingProject
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingProject, got %v", err)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("expected the cause to be kept, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
}

// T57 (R22, edge case E16): an audit.jsonl that cannot be read gives ErrLoadingAudit with the cause.
func TestListAuditWrapsReadFailureInLoadingAuditError(t *testing.T) {
	memoryStore := newInitializedStore(t)
	requireNoError(t, newTestPhaseService(memoryStore, testutil.FixedClock()).AppendAudit(sharedmodels.AuditEntry{Kind: "gap_override", By: "user"}), "appending")
	fileStore := readFailingFileStore{MemoryFileStore: memoryStore, failingFileName: testAuditFileName, readError: fs.ErrPermission}
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	_, err := service.ListAudit()

	var loadingAuditError *sharederrors.ErrLoadingAudit
	if !errors.As(err, &loadingAuditError) {
		t.Fatalf("expected ErrLoadingAudit, got %v", err)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Errorf("expected the cause to be kept, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
}

// T58 (R23, edge case E10): phase names match exactly: no blank, no other case, no spaces.
func TestPhaseServiceMatchesPhaseNamesExactly(t *testing.T) {
	testCases := []struct {
		name  string
		phase sharedmodels.ProjectPhase
	}{
		{name: "empty", phase: ""},
		{name: "capitalised", phase: "Intake"},
		{name: "leading space", phase: " intake"},
		{name: "trailing space", phase: "intake "},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			service := newTestPhaseService(fileStore, testutil.FixedClock())
			stateBefore := readStoredBytes(t, fileStore, testStateFileName)

			err := service.StartPhase(testCase.phase)

			_ = requireInvalidInputField(t, err, "phase")
			requireStoredBytesUnchanged(t, fileStore, testStateFileName, stateBefore)
		})
	}
}

// T59 (R12, edge case E11): gate, decision and decided_by match exactly; blank values never reach the audit.
func TestRecordGateMatchesNamesExactly(t *testing.T) {
	testCases := []struct {
		name          string
		gate          sharedmodels.GateName
		decision      string
		decidedBy     string
		expectedField string
	}{
		{name: "empty gate", gate: "", decision: "approved", decidedBy: "user", expectedField: "gate"},
		{name: "gate in capitals", gate: "INTENT_SIGNED", decision: "approved", decidedBy: "user", expectedField: "gate"},
		{name: "decision in capitals", gate: sharedmodels.GateIntentSigned, decision: "APPROVED", decidedBy: "user", expectedField: "decision"},
		{name: "empty decision", gate: sharedmodels.GateIntentSigned, decision: "", decidedBy: "user", expectedField: "decision"},
		{name: "empty decided_by", gate: sharedmodels.GateIntentSigned, decision: "approved", decidedBy: "", expectedField: "decided_by"},
		{name: "decided_by capitalised", gate: sharedmodels.GateIntentSigned, decision: "approved", decidedBy: "User", expectedField: "decided_by"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			service := newTestPhaseService(fileStore, testutil.FixedClock())
			requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")

			err := service.RecordGate(sharedmodels.GateRecord{Gate: testCase.gate, Decision: testCase.decision, DecidedBy: testCase.decidedBy})

			_ = requireInvalidInputField(t, err, testCase.expectedField)
			if auditEntries := listStoredAudit(t, fileStore); len(auditEntries) != 0 {
				t.Errorf("expected no audit entry, got %+v", auditEntries)
			}
		})
	}
}

// T60 (§4.2, edge case E13): a whitespace-only note adds no ": <note>"; a multi-line note stays on one audit line.
func TestRecordGateAuditDetailHandlesBlankAndMultiLineNotes(t *testing.T) {
	testCases := []struct {
		name           string
		note           string
		expectedDetail string
	}{
		{name: "whitespace-only note", note: " \t ", expectedDetail: "approved by user"},
		{name: "multi-line note", note: "line one\nline two", expectedDetail: "approved by user: line one\nline two"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := newInitializedStore(t)
			service := newTestPhaseService(fileStore, testutil.FixedClock())
			requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
			gateRecord := gateDecision(sharedmodels.GateDecisionApproved)
			gateRecord.Note = testCase.note

			err := service.RecordGate(gateRecord)

			requireNoError(t, err, "RecordGate")
			auditEntries := listStoredAudit(t, fileStore)
			if len(auditEntries) != 1 || auditEntries[0].Detail != testCase.expectedDetail {
				t.Errorf("expected detail %q, got %+v", testCase.expectedDetail, auditEntries)
			}
			if lineCount := strings.Count(string(readStoredBytes(t, fileStore, testAuditFileName)), "\n"); lineCount != 1 {
				t.Errorf("expected one audit line, got %d", lineCount)
			}
		})
	}
}

// T61 (R20, edge case E17): AppendAudit overwrites a caller schema_version, and accepts a new kind and blank subject/detail.
func TestAppendAuditOverwritesCallerSchemaVersionAndAcceptsNewKinds(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.AppendAudit(sharedmodels.AuditEntry{SchemaVersion: 7, Kind: "gap_override", Subject: "", Detail: "", By: "user"})

	requireNoError(t, err, "AppendAudit")
	auditEntries := listStoredAudit(t, fileStore)
	if len(auditEntries) != 1 || auditEntries[0].SchemaVersion != 1 || auditEntries[0].Kind != "gap_override" {
		t.Errorf("expected one gap_override entry with schema version 1, got %+v", auditEntries)
	}
}

// T62 (R19, edge case E18): 0 and -0 are allowed; a sum that would overflow to infinity is rejected.
func TestAddBuildCostAcceptsZeroAndRejectsAnOverflowingTotal(t *testing.T) {
	t.Run("zero and negative zero", func(t *testing.T) {
		fileStore := newInitializedStore(t)
		service := newTestPhaseService(fileStore, testutil.FixedClock())

		zeroError := service.AddBuildCost(0, false)
		negativeZeroError := service.AddBuildCost(math.Copysign(0, -1), false)

		requireNoError(t, zeroError, "adding 0")
		requireNoError(t, negativeZeroError, "adding -0")
		if cost := loadStoredState(t, fileStore).BuildCostUSD; cost != 0 {
			t.Errorf("expected build cost 0, got %v", cost)
		}
	})

	t.Run("total overflows", func(t *testing.T) {
		fileStore := newInitializedStore(t)
		service := newTestPhaseService(fileStore, testutil.FixedClock())
		requireNoError(t, service.AddBuildCost(math.MaxFloat64, false), "adding the largest float")

		err := service.AddBuildCost(math.MaxFloat64, false)

		_ = requireInvalidInputField(t, err, "cost_usd")
		if cost := loadStoredState(t, fileStore).BuildCostUSD; cost != math.MaxFloat64 {
			t.Errorf("expected the cost unchanged, got %v", cost)
		}
	})
}

// T63 (R17, R18, edge case E20): unicode spaces count as blank; inner newlines in a reason are kept.
func TestBlockPhaseTreatsUnicodeSpaceAsBlankAndKeepsInnerNewlines(t *testing.T) {
	t.Run("only unicode spaces", func(t *testing.T) {
		fileStore := newInitializedStore(t)
		service := newTestPhaseService(fileStore, testutil.FixedClock())
		requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")

		err := service.BlockPhase(sharedmodels.PhaseIntake, "\u00a0\u2003\u00a0")

		_ = requireInvalidInputField(t, err, "reason")
	})

	t.Run("inner newline kept", func(t *testing.T) {
		fileStore := newInitializedStore(t)
		service := newTestPhaseService(fileStore, testutil.FixedClock())
		requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")

		err := service.BlockPhase(sharedmodels.PhaseIntake, "\u00a0 first line\nsecond line\t")

		requireNoError(t, err, "BlockPhase")
		if reason := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseIntake].BlockedReason; reason != "first line\nsecond line" {
			t.Errorf("expected the trimmed reason with its inner newline, got %q", reason)
		}
	})
}

// T64 (R16, edge case E21): blocking twice fails the second time and writes only one audit entry.
func TestBlockPhaseTwiceReturnsPhaseNotRunning(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	requireNoError(t, service.BlockPhase(sharedmodels.PhaseIntake, "no sources"), "first block")

	err := service.BlockPhase(sharedmodels.PhaseIntake, "no sources")

	requirePhaseNotRunning(t, err, "intake", "blocked")
	if auditEntries := listStoredAudit(t, fileStore); len(auditEntries) != 1 {
		t.Errorf("expected one phase_blocked entry, got %+v", auditEntries)
	}
}

// T65 (R11, edge case E21): recording a gate twice keeps both decisions in gates and in the audit.
func TestRecordGateTwiceKeepsBothDecisions(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")

	firstError := service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved))
	secondError := service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved))

	requireNoError(t, firstError, "first RecordGate")
	requireNoError(t, secondError, "second RecordGate")
	if gates := loadStoredState(t, fileStore).Gates; len(gates) != 2 {
		t.Errorf("expected two gate records, got %+v", gates)
	}
	if auditEntries := listStoredAudit(t, fileStore); len(auditEntries) != 2 {
		t.Errorf("expected two gate_decision entries, got %+v", auditEntries)
	}
}

// T66 (R10, edge case E22): every resume adds an attempt, keeps started_at and moves resumed_at.
func TestStartPhaseResumedTwiceCountsEveryAttempt(t *testing.T) {
	fileStore := newInitializedStore(t)
	clock := newTestClock()
	service := newTestPhaseService(fileStore, clock.currentTime)
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "first start")
	clock.advance(10 * time.Minute)
	requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "first resume")
	clock.advance(10 * time.Minute)

	err := service.StartPhase(sharedmodels.PhaseIntake)

	requireNoError(t, err, "second resume")
	intake := loadStoredState(t, fileStore).Phases[sharedmodels.PhaseIntake]
	if intake.Attempts != 3 || intake.StartedAt == nil || !intake.StartedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected 3 attempts and started_at %v, got %+v", testutil.FixedTime, intake)
	}
	if intake.ResumedAt == nil || !intake.ResumedAt.Equal(clock.now) {
		t.Errorf("expected resumed_at %v, got %v", clock.now, intake.ResumedAt)
	}
}

// T67 (R08, D08, edge case E23): the order guard also applies to a resume; a running phase whose earlier
// phase is not passed cannot be resumed.
func TestStartPhaseResumeStillNeedsThePreviousPhasePassed(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	state := newVersionTwoState("")
	state.Phases[sharedmodels.PhaseIntake] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusStale, Attempts: 1}
	state.Phases[sharedmodels.PhaseResearch] = runningPhase(testutil.FixedTime)
	saveState(t, fileStore, state)
	stateBefore := readStoredBytes(t, fileStore, testStateFileName)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.StartPhase(sharedmodels.PhaseResearch)

	requirePhaseOutOfOrder(t, err, "research", "intake", "stale")
	requireStoredBytesUnchanged(t, fileStore, testStateFileName, stateBefore)
}

// T68 (R09, R10, edge case E24): resuming a phase also marks later running or passed phases stale and audits it.
func TestStartPhaseResumeMarksLaterRunningPhasesStale(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	state := newVersionTwoState(sharedmodels.PhaseIntake)
	state.Phases[sharedmodels.PhaseResearch] = runningPhase(testutil.FixedTime)
	state.Phases[sharedmodels.PhaseDesign] = runningPhase(testutil.FixedTime)
	state.Phases[sharedmodels.PhaseBuild] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusBlocked, Attempts: 1, BlockedReason: "no budget"}
	saveState(t, fileStore, state)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.StartPhase(sharedmodels.PhaseResearch)

	requireNoError(t, err, "resuming research")
	storedState := loadStoredState(t, fileStore)
	if storedState.Phases[sharedmodels.PhaseDesign].Status != sharedmodels.PhaseStatusStale || storedState.Phases[sharedmodels.PhaseBuild].Status != sharedmodels.PhaseStatusStale {
		t.Errorf("expected design and build stale, got %+v", storedState.Phases)
	}
	if storedState.Phases[sharedmodels.PhaseResearch].StartedAt == nil || !storedState.Phases[sharedmodels.PhaseResearch].StartedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected research started_at kept, got %+v", storedState.Phases[sharedmodels.PhaseResearch])
	}
	auditEntries := listStoredAudit(t, fileStore)
	if len(auditEntries) != 1 || auditEntries[0].Kind != sharedmodels.AuditKindPhasesMarkedStale || auditEntries[0].Detail != "design, build marked stale because research started again" {
		t.Errorf("expected one phases_marked_stale entry for design, build, got %+v", auditEntries)
	}
}

// T69 (R14, D11, edge case E25): an approval at the very start time counts, and times compare as instants,
// not as text, even in another time zone.
func TestCompletePhaseComparesApprovalAndStartAsInstants(t *testing.T) {
	testCases := []struct {
		name            string
		decidedAt       string
		expectedToCount bool
	}{
		{name: "same instant", decidedAt: "2026-11-28T09:00:00Z", expectedToCount: true},
		{name: "same instant in another zone", decidedAt: "2026-11-28T11:00:00+02:00", expectedToCount: true},
		{name: "one second earlier in another zone", decidedAt: "2026-11-28T10:59:59+02:00", expectedToCount: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			writeRawFile(t, fileStore, testStateFileName, `{"schema_version": 2, "name": "demo", "goal": "post to X", "phase": "intake",
  "phases": {"intake": {"status": "running", "attempts": 1, "started_at": "2026-11-28T09:00:00Z"}},
  "gates": [{"gate": "intent_signed", "decision": "approved", "decided_by": "user", "decided_at": "`+testCase.decidedAt+`"}],
  "build_cost_usd": 0, "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}`)
			service := newTestPhaseService(fileStore, testutil.FixedClock())

			err := service.CompletePhase(sharedmodels.PhaseIntake)

			if testCase.expectedToCount {
				requireNoError(t, err, "CompletePhase(intake)")
				return
			}
			requireGateNotApproved(t, err, "approved before this run started")
		})
	}
}

// T70 (R15, edge case E26): with two decisions at the same instant, the one recorded last is the latest.
func TestCompletePhaseUsesTheLastRecordedDecisionWhenTimesAreEqual(t *testing.T) {
	t.Run("approved then rejected", func(t *testing.T) {
		service := newTestPhaseService(newInitializedStore(t), testutil.FixedClock())
		requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
		requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved)), "approving")
		requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionRejected)), "rejecting")

		err := service.CompletePhase(sharedmodels.PhaseIntake)

		requireGateNotApproved(t, err, "rejected")
	})

	t.Run("rejected then approved", func(t *testing.T) {
		service := newTestPhaseService(newInitializedStore(t), testutil.FixedClock())
		requireNoError(t, service.StartPhase(sharedmodels.PhaseIntake), "starting intake")
		requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionRejected)), "rejecting")
		requireNoError(t, service.RecordGate(gateDecision(sharedmodels.GateDecisionApproved)), "approving")

		err := service.CompletePhase(sharedmodels.PhaseIntake)

		requireNoError(t, err, "CompletePhase(intake)")
	})
}

// T71 (R16, D20, edge case E27): monitor needs no gate, but it still has to be running to complete.
func TestCompletePhaseMonitorWhenNotRunningReturnsPhaseNotRunning(t *testing.T) {
	fileStore := newInitializedStore(t)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.CompletePhase(sharedmodels.PhaseMonitor)

	requirePhaseNotRunning(t, err, "monitor", "pending")
}

// T72 (R08, §4.2, edge case E28): a phase missing from the phases map counts as pending in the order error.
func TestStartPhaseWithMissingPreviousRecordReportsItPending(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	state := newVersionTwoState("")
	delete(state.Phases, sharedmodels.PhaseIntake)
	saveState(t, fileStore, state)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.StartPhase(sharedmodels.PhaseResearch)

	requirePhaseOutOfOrder(t, err, "research", "intake", "pending")
	if err.Error() != `cannot start phase "research": phase "intake" must pass first (it is pending)` {
		t.Errorf("unexpected message %q", err.Error())
	}
}

// T73 (R24, D13, edge case E29): if the state save fails after the audit append, the audit keeps the entry
// and state.json stays as it was, for BlockPhase and for a StartPhase that marks phases stale.
func TestStateSaveFailureAfterAuditAppendLeavesStateUnchanged(t *testing.T) {
	testCases := []struct {
		name              string
		arrange           func(t *testing.T, fileStore *storage.MemoryFileStore)
		act               func(service types.PhaseService) error
		expectedAuditKind string
	}{
		{
			name: "BlockPhase",
			arrange: func(t *testing.T, fileStore *storage.MemoryFileStore) {
				t.Helper()

				state := newVersionTwoState("")
				state.Phases[sharedmodels.PhaseIntake] = runningPhase(testutil.FixedTime)
				saveState(t, fileStore, state)
			},
			act: func(service types.PhaseService) error {
				return service.BlockPhase(sharedmodels.PhaseIntake, "no sources")
			},
			expectedAuditKind: sharedmodels.AuditKindPhaseBlocked,
		},
		{
			name: "StartPhase marking later phases stale",
			arrange: func(t *testing.T, fileStore *storage.MemoryFileStore) {
				t.Helper()

				saveState(t, fileStore, newVersionTwoState(sharedmodels.PhaseDesign))
			},
			act:               func(service types.PhaseService) error { return service.StartPhase(sharedmodels.PhaseResearch) },
			expectedAuditKind: sharedmodels.AuditKindPhasesMarkedStale,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			memoryStore := storage.NewMemoryFileStore()
			testCase.arrange(t, memoryStore)
			stateBefore := readStoredBytes(t, memoryStore, testStateFileName)
			service := newTestPhaseService(writeFailingFileStore{MemoryFileStore: memoryStore}, testutil.FixedClock())

			err := testCase.act(service)

			var savingError *sharederrors.ErrSavingProject
			if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
				t.Fatalf("expected ErrSavingProject keeping disk full, got %v", err)
			}
			requireStoredBytesUnchanged(t, memoryStore, testStateFileName, stateBefore)
			auditEntries := listStoredAudit(t, memoryStore)
			if len(auditEntries) != 1 || auditEntries[0].Kind != testCase.expectedAuditKind {
				t.Errorf("expected one %s entry written ahead, got %+v", testCase.expectedAuditKind, auditEntries)
			}
		})
	}
}

// T74 (R03, D04, edge case E39): the first save after loading a v1 file writes one version 3 file with all eight phases.
func TestFirstSaveAfterLoadingAVersionOneFileWritesVersionThree(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	writeRawFile(t, fileStore, testStateFileName, `{"schema_version": 1, "name": "demo", "goal": "post to X", "phase": "design", "owner": "someone", "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}`)
	service := newTestPhaseService(fileStore, testutil.FixedClock())

	err := service.AddBuildCost(0.5, false)

	requireNoError(t, err, "AddBuildCost")
	var storedDocument struct {
		SchemaVersion int                        `json:"schema_version"`
		Phases        map[string]json.RawMessage `json:"phases"`
		BuildCostUSD  float64                    `json:"build_cost_usd"`
	}
	requireNoError(t, json.Unmarshal(readStoredBytes(t, fileStore, testStateFileName), &storedDocument), "decoding the saved file")
	if storedDocument.SchemaVersion != 3 || len(storedDocument.Phases) != 8 || storedDocument.BuildCostUSD != 0.5 {
		t.Errorf("expected version 3 with 8 phases and cost 0.5, got %+v", storedDocument)
	}
	storedState := loadStoredState(t, fileStore)
	if storedState.Phases[sharedmodels.PhaseResearch].Status != sharedmodels.PhaseStatusPassed || storedState.Phases[sharedmodels.PhaseDesign].Status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected research passed and design pending, got %+v", storedState.Phases)
	}
}

// sameAuditEntry compares two audit entries field by field, with times compared as instants.
func sameAuditEntry(got sharedmodels.AuditEntry, want sharedmodels.AuditEntry) bool {
	if !got.At.Equal(want.At) {
		return false
	}
	return got.SchemaVersion == want.SchemaVersion && got.Kind == want.Kind && got.Subject == want.Subject &&
		got.Detail == want.Detail && got.By == want.By
}

// Spec §4.5: every phase error carries the machine-readable error code of the contract.
func TestPhaseErrorsCarryTheContractErrorCodes(t *testing.T) {
	testCases := []struct {
		name              string
		err               error
		expectedErrorCode string
	}{
		{name: "phase out of order", err: sharederrors.NewErrPhaseOutOfOrder("build", "design", "stale"), expectedErrorCode: "phase_out_of_order"},
		{name: "gate not approved", err: sharederrors.NewErrGateNotApproved("intent_signed", "intake", "rejected"), expectedErrorCode: "gate_not_approved"},
		{name: "phase not running", err: sharederrors.NewErrPhaseNotRunning("verify", "pending"), expectedErrorCode: "phase_not_running"},
		{name: "unsupported state version", err: sharederrors.NewErrUnsupportedProjectStateVersion(3, 2), expectedErrorCode: "project_state_version_unsupported"},
		{name: "state corrupt", err: sharederrors.NewErrProjectStateCorrupt("not a JSON object"), expectedErrorCode: "project_state_corrupt"},
		{name: "audit corrupt", err: sharederrors.NewErrAuditCorrupt(3, testutil.ErrDiskFull), expectedErrorCode: "audit_corrupt"},
		{name: "audit entry invalid", err: sharederrors.NewErrAuditEntryInvalid("kind is missing"), expectedErrorCode: "audit_entry_invalid"},
		{name: "saving audit", err: sharederrors.NewErrSavingAudit(testutil.ErrDiskFull), expectedErrorCode: "audit_save_failed"},
		{name: "loading audit", err: sharederrors.NewErrLoadingAudit(testutil.ErrDiskFull), expectedErrorCode: "audit_load_failed"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, hasErrorCode := testCase.err.(types.ErrorCoder)

			if !hasErrorCode {
				t.Fatalf("expected %T to have ErrorCode()", testCase.err)
			}
			if codedError.ErrorCode() != testCase.expectedErrorCode {
				t.Errorf("expected error code %q, got %q", testCase.expectedErrorCode, codedError.ErrorCode())
			}
		})
	}
}

// B01: a design rerun after repair_spec accepts the spec_repaired gate from this run.
func TestCompletePhaseDesignAcceptsSpecRepairedFromThisRun(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	state := newVersionTwoState(sharedmodels.PhaseResearch)
	state.Gates = append(state.Gates, sharedmodels.GateRecord{
		Gate: sharedmodels.GateVariantPicked, Decision: sharedmodels.GateDecisionApproved,
		DecidedBy: sharedmodels.GateDeciderUser, DecidedAt: testutil.FixedTime,
	})
	saveState(t, fileStore, state)
	clock := newTestClock()
	clock.advance(time.Hour)
	service := newTestPhaseService(fileStore, clock.currentTime)

	requireNoError(t, service.StartPhase(sharedmodels.PhaseDesign), "StartPhase(design)")
	requireNoError(t, service.RecordGate(sharedmodels.GateRecord{
		Gate: sharedmodels.GateSpecRepaired, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser,
	}), "RecordGate(spec_repaired)")
	requireNoError(t, service.CompletePhase(sharedmodels.PhaseDesign), "CompletePhase(design)")

	storedState := loadStoredState(t, fileStore)
	if storedState.Phases[sharedmodels.PhaseDesign].Status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected design passed, got %+v", storedState.Phases[sharedmodels.PhaseDesign])
	}
}

// B01: a rejected spec_repaired gate does not let the design rerun pass.
func TestCompletePhaseDesignRefusesRejectedSpecRepaired(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	state := newVersionTwoState(sharedmodels.PhaseResearch)
	saveState(t, fileStore, state)
	clock := newTestClock()
	clock.advance(time.Hour)
	service := newTestPhaseService(fileStore, clock.currentTime)

	requireNoError(t, service.StartPhase(sharedmodels.PhaseDesign), "StartPhase(design)")
	requireNoError(t, service.RecordGate(sharedmodels.GateRecord{
		Gate: sharedmodels.GateSpecRepaired, Decision: sharedmodels.GateDecisionRejected, DecidedBy: sharedmodels.GateDeciderUser,
	}), "RecordGate(spec_repaired rejected)")
	err := service.CompletePhase(sharedmodels.PhaseDesign)

	if err == nil || !strings.Contains(err.Error(), "gate_not_approved") && !strings.Contains(err.Error(), "spec_repaired") {
		t.Errorf("expected gate_not_approved naming spec_repaired, got %v", err)
	}
}
