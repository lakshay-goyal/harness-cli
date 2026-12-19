package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"strings"
	"testing"

	pipeline "harness_cli/internal/services/pipeline"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/testutil"
)

// pipelineDeployHint is the hint of a finished pipeline (R19).
const pipelineDeployHint = "forge deploy --target local-cron"

// pipelineIntakeHint is the hint of a pipeline paused at intake (§4.5).
const pipelineIntakeHint = `sign the intent with "forge intent sign", then run "forge resume"`

// pipelineSignQuestionText is the text of the sign question (§4.5).
const pipelineSignQuestionText = "Sign the intent contract in .forge/intent.yaml and start research?"

// pipelineNewRequest is a `forge new` request with the test goal.
func pipelineNewRequest(stopAfter sharedmodels.ProjectPhase) pipelinemodels.PipelineRequest {
	return pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: pipelineTestGoal, StopAfter: stopAfter}
}

// pipelineEventIndex returns the index of the first pipeline_step event of a phase with a status, or -1.
func pipelineEventIndex(t *testing.T, events []types.Event, phase sharedmodels.ProjectPhase, status string) int {
	t.Helper()
	for index, record := range pipelineDecodeEvents(t, events) {
		if record.eventType == pipelinemodels.PipelineEventTypeStep && record.data.Phase == string(phase) && record.data.Status == status {
			return index
		}
	}
	return -1
}

// pipelinePhaseChangedIndex returns the index of the first phase_changed event with that phase and status, or -1.
func pipelinePhaseChangedIndex(t *testing.T, events []types.Event, phase sharedmodels.ProjectPhase, status sharedmodels.PhaseStatus) int {
	t.Helper()
	for index, event := range events {
		if event.Type != eventadapters.EventTypePhaseChanged {
			continue
		}
		var data types.PhaseChangedData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("could not decode phase_changed data %s: %v", event.Data, err)
		}
		if data.Phase == string(phase) && data.Status == string(status) {
			return index
		}
	}
	return -1
}

// pipelinePhaseChangedCount counts the phase_changed events naming a phase.
func pipelinePhaseChangedCount(t *testing.T, events []types.Event, phase sharedmodels.ProjectPhase) int {
	t.Helper()
	count := 0
	for _, event := range events {
		if event.Type != eventadapters.EventTypePhaseChanged {
			continue
		}
		var data types.PhaseChangedData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("could not decode phase_changed data %s: %v", event.Data, err)
		}
		if data.Phase == string(phase) {
			count++
		}
	}
	return count
}

// T04 (S69 R01, E01, E02, E25; edge case EC22): bad input is refused before anything is written or emitted.
func TestRunPipelineWithBadRequestReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name          string
		request       pipelinemodels.PipelineRequest
		nilPrompter   bool
		nilSink       bool
		expectedField string
	}{
		{name: "blank goal (E01)", request: pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: ""}, expectedField: "goal"},
		{name: "goal of spaces (E01)", request: pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: "   "}, expectedField: "goal"},
		{name: "goal of 501 runes (E02)", request: pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: strings.Repeat("é", 501)}, expectedField: "goal"},
		{name: "unknown mode", request: pipelinemodels.PipelineRequest{Mode: "deploy", Goal: pipelineTestGoal}, expectedField: "mode"},
		{name: "empty mode", request: pipelinemodels.PipelineRequest{Mode: "", Goal: pipelineTestGoal}, expectedField: "mode"},
		{name: "stop after deploy (E25)", request: pipelineNewRequest(sharedmodels.PhaseDeploy), expectedField: "stop_after"},
		{name: "stop after monitor", request: pipelineNewRequest(sharedmodels.PhaseMonitor), expectedField: "stop_after"},
		{name: "stop after in upper case", request: pipelineNewRequest("INTAKE"), expectedField: "stop_after"},
		{name: "stop after with spaces", request: pipelineNewRequest(" research "), expectedField: "stop_after"},
		{name: "stop after unknown phase", request: pipelineNewRequest("launch"), expectedField: "stop_after"},
		{name: "nil prompter", request: pipelineNewRequest(""), nilPrompter: true, expectedField: "prompter"},
		{name: "nil sink", request: pipelineNewRequest(""), nilSink: true, expectedField: "sink"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			var prompter types.Prompter = fixture.prompter
			if testCase.nilPrompter {
				prompter = nil
			}
			var sink types.EventSink = fixture.sink
			if testCase.nilSink {
				sink = nil
			}

			_, err := fixture.newService().RunPipeline(context.Background(), testCase.request, prompter, sink)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q", testCase.expectedField, invalidInputError.Field)
			}
			if fixture.projectExists() || len(fixture.calls) != 0 {
				t.Errorf("expected nothing written and no call, got project=%t calls=%v", fixture.projectExists(), fixture.calls)
			}
			if len(fixture.sink.Events) != 0 || len(fixture.eventLog.Events) != 0 {
				t.Errorf("expected no event, got %d and %d", len(fixture.sink.Events), len(fixture.eventLog.Events))
			}
		})
	}

	t.Run("goal of 500 runes with emoji and accents reaches intake unchanged (E02)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		unicodeGoal := strings.Repeat("é", 499) + "🚀"
		request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: unicodeGoal, StopAfter: sharedmodels.PhaseIntake}

		_, err := fixture.newService().RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(fixture.intakeService.intakeRequests) != 1 || fixture.intakeService.intakeRequests[0].Goal != unicodeGoal {
			t.Errorf("expected the goal passed to intake unchanged, got %+v", fixture.intakeService.intakeRequests)
		}
	})
}

// pipelineTestContextKey is the key of the context value T18 puts into the run.
type pipelineTestContextKey struct{}

// T05 (S69 R02, R03, E05, E06) and T18 (004 R01, R10): forge new creates the project only when none exists.
func TestRunNewInitsProjectOnlyWhenNoneExists(t *testing.T) {
	t.Run("no project yet", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		runContext := context.WithValue(context.Background(), pipelineTestContextKey{}, "the run")

		err := fixture.newService().RunNew(runContext, pipelineTestGoal, fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedRequest := requests.InitProjectRequest{Name: pipelineTestProjectName, Goal: pipelineTestGoal}
		if len(fixture.projectService.initRequests) != 1 || fixture.projectService.initRequests[0] != expectedRequest {
			t.Errorf("expected one InitProject %+v, got %+v", expectedRequest, fixture.projectService.initRequests)
		}
		if len(fixture.projectService.initContexts) != 1 || fixture.projectService.initContexts[0].Value(pipelineTestContextKey{}) != "the run" {
			t.Errorf("expected InitProject to get the run's context, got %v", fixture.projectService.initContexts)
		}
		// T18 (R10.2): forge new prints and emits nothing new about git or FORGE.md.
		allEvents := []types.Event{}
		allEvents = append(allEvents, fixture.sink.Events...)
		allEvents = append(allEvents, fixture.eventLog.Events...)
		for _, event := range allEvents {
			eventText := event.Type + string(event.Data)
			if strings.Contains(eventText, "FORGE.md") || strings.Contains(eventText, "Git:") || strings.Contains(eventText, "git skipped") {
				t.Errorf("expected no event about git or FORGE.md, got %s", eventText)
			}
		}
		forgeIndexExists, existsErr := fixture.projectFileStore.FileExists("FORGE.md")
		if existsErr != nil || !forgeIndexExists {
			t.Errorf("expected FORGE.md in the fixture's project store, got exists=%v err=%v", forgeIndexExists, existsErr)
		}
		if len(fixture.gitRunner.InsideCheckDirectories) != 1 {
			t.Errorf("expected git to be asked once, got %v", fixture.gitRunner.InsideCheckDirectories)
		}
	})

	t.Run("after forge init with every phase pending (E05)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.initProject()

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if pipelineCallsContain(fixture.calls, "InitProject") {
			t.Errorf("expected no InitProject call, got %v", fixture.calls)
		}
		if len(fixture.intakeService.intakeRequests) != 1 || fixture.intakeService.intakeRequests[0].Goal != pipelineTestGoal {
			t.Errorf("expected the interview to use the given goal, got %+v", fixture.intakeService.intakeRequests)
		}
	})

	t.Run("research already passed (E06)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseResearch))
		stateBefore := fixture.state()

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		var alreadyStartedError *pipelineerrors.ErrPipelineAlreadyStarted
		if !errors.As(err, &alreadyStartedError) {
			t.Fatalf("expected ErrPipelineAlreadyStarted, got %v", err)
		}
		pipelineAssertExitCode(t, err, sharederrors.ExitCodeConflict)
		if alreadyStartedError.Phase != string(sharedmodels.PhaseIntake) || alreadyStartedError.Status != string(sharedmodels.PhaseStatusPassed) {
			t.Errorf("expected phase intake passed, got %q %q", alreadyStartedError.Phase, alreadyStartedError.Status)
		}
		if len(fixture.calls) != 0 {
			t.Errorf("expected no call, got %v", fixture.calls)
		}
		if !reflect.DeepEqual(fixture.state(), stateBefore) {
			t.Error("expected the project state unchanged")
		}
	})
}

// T06 (S69 R04, R07, R09, R10, R12, R19, E31): forge new runs every phase in the §4.4 order and never deploys.
func TestRunNewRunsEveryPhaseInOrderAndNeverDeploys(t *testing.T) {
	fixture := newPipelineTestFixture(t)

	err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedCalls := []string{
		"InitProject",
		"GetIntent", "RunIntake", "Ask(" + pipeline.PipelineSignQuestionID + ")", "SignIntent",
		"StartPhase(research)", "GetIntent", "RunFacets", "FindClaims", "VerifyClaims", "LoadOrAnalyzeGaps(false)", "DecideGaps",
		"RunDesign(1)",
		"Build",
		"VerifyUntilGreen",
		"SimulatePhase", "CollectAcceptance(" + pipelineTestSimulationRunID + ")",
	}
	if !reflect.DeepEqual(fixture.calls, expectedCalls) {
		t.Errorf("expected calls\n%v\ngot\n%v", expectedCalls, fixture.calls)
	}
	if len(fixture.prompter.questions) != 1 {
		t.Errorf("expected the sign question asked once, got %d questions", len(fixture.prompter.questions))
	}
	expectedIntakeRequest := requests.IntakeRequest{Goal: pipelineTestGoal}
	if len(fixture.intakeService.intakeRequests) != 1 || !reflect.DeepEqual(fixture.intakeService.intakeRequests[0], expectedIntakeRequest) {
		t.Errorf("expected intake request %+v, got %+v", expectedIntakeRequest, fixture.intakeService.intakeRequests)
	}
	// The person said yes to a question that named typescript, so signing for typescript does not ask again (D89, F1).
	expectedSignRequest := requests.SignIntentRequest{SignedBy: requests.DefaultSignerName, Prompter: fixture.prompter, ConfirmedFramework: "typescript"}
	if len(fixture.intakeService.signRequests) != 1 || fixture.intakeService.signRequests[0] != expectedSignRequest {
		t.Errorf("expected sign request %+v, got %+v", expectedSignRequest, fixture.intakeService.signRequests)
	}
	if len(fixture.fixLoopService.requests) != 1 || !reflect.DeepEqual(fixture.fixLoopService.requests[0], requests.VerifyRequest{}) {
		t.Errorf("expected one full verify request, got %+v", fixture.fixLoopService.requests)
	}
	expectedSimulateRequest := requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: true, Seed: simulate.DefaultSimulationSeed}
	if len(fixture.simulationService.requests) != 1 || fixture.simulationService.requests[0] != expectedSimulateRequest {
		t.Errorf("expected simulate request %+v, got %+v", expectedSimulateRequest, fixture.simulationService.requests)
	}
	if len(fixture.gapService.decidePrompters) != 1 || fixture.gapService.decidePrompters[0] != types.Prompter(fixture.prompter) {
		t.Error("expected DecideGaps to get the caller's prompter")
	}
	if len(fixture.designService.prompters) != 1 || fixture.designService.prompters[0] != types.Prompter(fixture.prompter) {
		t.Error("expected RunDesign to get the caller's prompter")
	}
	for _, phase := range pipelineTestOrderedPhases {
		if status := fixture.phaseStatus(phase); status != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected %s passed, got %s", phase, status)
		}
	}
	if status := fixture.phaseStatus(sharedmodels.PhaseDeploy); status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected deploy to stay pending, got %s", status)
	}
	finished := pipelineFinishedEvents(t, fixture.sink.Events)
	if len(finished) != 1 {
		t.Fatalf("expected one pipeline_finished event, got %d", len(finished))
	}
	if finished[0].Status != string(pipelinemodels.PipelineStatusFinished) || finished[0].Hint != pipelineDeployHint || finished[0].Phase != string(sharedmodels.PhaseSimulate) {
		t.Errorf("expected finished at simulate with the deploy hint, got %+v", finished[0])
	}
}

// T07 (S69 R08, E12, E13): an existing intent is never interviewed again.
func TestRunPipelineIntakeStepSkipsInterviewWhenIntentExists(t *testing.T) {
	t.Run("unsigned draft asks the sign question (E12)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{sharedmodels.PhaseIntake: sharedmodels.PhaseStatusRunning})
		fixture.intentService.intent = testutil.NewJobSearchIntent()
		request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume, StopAfter: sharedmodels.PhaseIntake}

		_, err := fixture.newService().RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if pipelineCallsContain(fixture.calls, "RunIntake") {
			t.Errorf("expected no second interview, got %v", fixture.calls)
		}
		if !pipelineCallsContain(fixture.calls, "Ask("+pipeline.PipelineSignQuestionID+")") || !pipelineCallsContain(fixture.calls, "SignIntent") {
			t.Errorf("expected the sign question and SignIntent, got %v", fixture.calls)
		}
	})

	t.Run("signed intent signs again without asking (E13)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{sharedmodels.PhaseIntake: sharedmodels.PhaseStatusRunning})
		fixture.intentService.intent = pipelineSignedIntent()
		request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume, StopAfter: sharedmodels.PhaseIntake}

		_, err := fixture.newService().RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if pipelineCallsContain(fixture.calls, "RunIntake") || len(fixture.prompter.questions) != 0 {
			t.Errorf("expected no interview and no question, got %v", fixture.calls)
		}
		if len(pipelineCallsWithPrefix(fixture.calls, "SignIntent")) != 1 {
			t.Errorf("expected SignIntent once, got %v", fixture.calls)
		}
		if status := fixture.phaseStatus(sharedmodels.PhaseIntake); status != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected intake passed, got %s", status)
		}
	})
}

// T08 (S69 R09, R15, E14): a "no" to the sign question pauses at intake with exit 5.
func TestRunNewWithSignAnsweredNoPausesAtIntake(t *testing.T) {
	testCases := []struct {
		name        string
		answer      []string
		usedDefault bool
	}{
		{name: "answered no", answer: []string{sharedmodels.ConfirmAnswerNo}},
		{name: "answer file without the question id takes the default no", answer: []string{sharedmodels.ConfirmAnswerNo}, usedDefault: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			fixture.prompter.signAnswer = testCase.answer
			fixture.prompter.signUsedDefault = testCase.usedDefault

			err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

			var pausedError *pipelineerrors.ErrPipelinePaused
			if !errors.As(err, &pausedError) {
				t.Fatalf("expected ErrPipelinePaused, got %v", err)
			}
			pipelineAssertExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
			if pausedError.Phase != string(sharedmodels.PhaseIntake) || pausedError.Gate != string(sharedmodels.GateIntentSigned) || pausedError.Hint != pipelineIntakeHint {
				t.Errorf("expected intake / intent_signed / intake hint, got %+v", pausedError)
			}
			if pipelineCallsContain(fixture.calls, "SignIntent") || pipelineCallsContain(fixture.calls, "StartPhase(research)") {
				t.Errorf("expected no signing and no research, got %v", fixture.calls)
			}
			if status := fixture.phaseStatus(sharedmodels.PhaseIntake); status != sharedmodels.PhaseStatusRunning {
				t.Errorf("expected intake running, got %s", status)
			}
			paused, found := pipelineFindStep(pipelineStepEvents(t, fixture.sink.Events), sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusPaused)
			if !found {
				t.Fatal("expected a paused pipeline_step event for intake")
			}
			if paused.ExitCode != sharederrors.ExitCodeGateNotPassed || paused.ErrorCode != "pipeline_paused" || paused.Hint != pipelineIntakeHint {
				t.Errorf("expected exit 5, pipeline_paused and the intake hint, got %+v", paused)
			}
			if logText := fixture.logOutput.String(); strings.Contains(logText, "level=ERROR") || !strings.Contains(logText, "level=INFO") {
				t.Errorf("expected the pause logged at info and never as an error, got %q", logText)
			}
		})
	}
}

// T09 (S69 R13, E15, E16, E18, E19, E21, E23; edge cases EC14, EC39, EC42): a step error stops the pipeline and is
// returned unchanged; the stopped event carries its exit and error codes.
func TestRunNewPassesStepErrorsThroughUnchanged(t *testing.T) {
	testCases := []struct {
		name             string
		phase            sharedmodels.ProjectPhase
		stepError        error
		failingCall      string
		finalStatus      sharedmodels.PhaseStatus
		expectedExitCode int
	}{
		{name: "use policy refuses the goal (E15)", phase: sharedmodels.PhaseIntake, failingCall: "RunIntake",
			stepError: sharederrors.NewErrRequestRefused("spam", []string{"P1"}, []string{"bulk unsolicited messages"}, nil), expectedExitCode: sharederrors.ExitCodePolicyRefused},
		{name: "signing fails (EC14)", phase: sharedmodels.PhaseIntake, finalStatus: sharedmodels.PhaseStatusRunning,
			stepError: intakeerrors.NewErrIntentNotSignable([]string{"trigger is missing"}), expectedExitCode: sharederrors.ExitCodeGateNotPassed},
		{name: "intent unreadable is not read as no intent", phase: sharedmodels.PhaseIntake, failingCall: "GetIntent",
			stepError: intakeerrors.NewErrIntentMalformed(".forge/intent.yaml", testutil.ErrDiskFull), expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "research facets fail", phase: sharedmodels.PhaseResearch, failingCall: "RunFacets",
			stepError: researcherrors.NewErrResearchFacetsFailed([]string{"platform"}, []string{"timeout"}), expectedExitCode: sharederrors.ExitCodeBlocked},
		{name: "claims cannot be read (EC42)", phase: sharedmodels.PhaseResearch, failingCall: "FindClaims",
			stepError: researcherrors.NewErrLoadingResearch("claims.jsonl", testutil.ErrDiskFull), expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "quote check aborted (EC42)", phase: sharedmodels.PhaseResearch, failingCall: "VerifyClaims",
			stepError: researcherrors.NewErrQuoteVerificationAborted("judge down", testutil.ErrDiskFull), expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "gap analysis fails", phase: sharedmodels.PhaseResearch, failingCall: "LoadOrAnalyzeGaps",
			stepError: researcherrors.NewErrGapOutputInvalid("gaps[0].id", "is missing", nil), expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "must gap rejected (E16)", phase: sharedmodels.PhaseResearch, finalStatus: sharedmodels.PhaseStatusBlocked,
			stepError: researcherrors.NewErrMustGapRejected([]string{"G1"}), expectedExitCode: sharederrors.ExitCodeBlocked},
		{name: "step error although the phase passed (EC39)", phase: sharedmodels.PhaseDesign, finalStatus: sharedmodels.PhaseStatusPassed,
			stepError: designerrors.NewErrNoPickableVariant([]string{"a", "b"}, nil), expectedExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "L1 failure in build (E18)", phase: sharedmodels.PhaseBuild, finalStatus: sharedmodels.PhaseStatusBlocked,
			stepError: builderrors.NewErrBuildNodeFailed("draft_post", "A1", "expected one post"), expectedExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "Ctrl-C inside a step (E23)", phase: sharedmodels.PhaseBuild, finalStatus: sharedmodels.PhaseStatusRunning,
			stepError: builderrors.NewErrBuildCancelled(context.Canceled), expectedExitCode: sharederrors.ExitCodeCancelled},
		{name: "fix budget spent (E19)", phase: sharedmodels.PhaseVerify, finalStatus: sharedmodels.PhaseStatusBlocked,
			stepError: verifyerrors.NewErrFixBudgetExhausted(".forge/reports/blocked.json", "budget", "draft_post", "L1", "A1", 3), expectedExitCode: sharederrors.ExitCodeBlocked},
		{name: "fix builder unavailable", phase: sharedmodels.PhaseVerify, finalStatus: sharedmodels.PhaseStatusRunning,
			stepError: verifyerrors.NewErrFixBuilderUnavailable("draft_post", testutil.ErrDiskFull), expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "simulation rejected (E21)", phase: sharedmodels.PhaseSimulate, finalStatus: sharedmodels.PhaseStatusBlocked,
			stepError: verifyerrors.NewErrSimulationRejected(pipelineTestSimulationRunID, 3, 7), expectedExitCode: sharederrors.ExitCodeBlocked},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			if testCase.failingCall != "" {
				fixture.failingCalls[testCase.failingCall] = testCase.stepError
			} else {
				fixture.outcomes[testCase.phase] = pipelineStepOutcome{err: testCase.stepError, finalStatus: testCase.finalStatus}
			}

			err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

			if !errors.Is(err, testCase.stepError) {
				t.Fatalf("expected the step error unchanged, got %v", err)
			}
			pipelineAssertExitCode(t, err, testCase.expectedExitCode)
			steps := pipelineStepEvents(t, fixture.sink.Events)
			stopped, found := pipelineFindStep(steps, testCase.phase, pipelinemodels.PipelineStepStatusStopped)
			if !found {
				t.Fatalf("expected a stopped event for %s, got %+v", testCase.phase, steps)
			}
			var errorCoder types.ErrorCoder
			errors.As(testCase.stepError, &errorCoder)
			if stopped.ExitCode != testCase.expectedExitCode || stopped.ErrorCode != errorCoder.ErrorCode() {
				t.Errorf("expected exit %d and code %q on the stopped event, got %+v", testCase.expectedExitCode, errorCoder.ErrorCode(), stopped)
			}
			if !strings.Contains(fixture.logOutput.String(), "level=ERROR") {
				t.Errorf("expected the step error logged as an error, got %q", fixture.logOutput.String())
			}
			for index, phase := range pipelineTestOrderedPhases {
				if index > pipelineTestPhaseIndex(testCase.phase) && pipelineHasStartedStep(steps, phase) {
					t.Errorf("expected no step after %s, but %s started", testCase.phase, phase)
				}
			}
		})
	}
}

// pipelineTestPhaseIndex returns the 0-based position of a phase among the six.
func pipelineTestPhaseIndex(phase sharedmodels.ProjectPhase) int {
	for index, orderedPhase := range pipelineTestOrderedPhases {
		if orderedPhase == phase {
			return index
		}
	}
	return -1
}

// T10 (S69 R14, R15, R16, E17, E20): a step that returns no error but leaves its phase un-passed pauses or blocks.
func TestRunNewChecksThePhaseAfterEveryStep(t *testing.T) {
	t.Run("design left running is a pause (E17)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.outcomes[sharedmodels.PhaseDesign] = pipelineStepOutcome{finalStatus: sharedmodels.PhaseStatusRunning}

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		var pausedError *pipelineerrors.ErrPipelinePaused
		if !errors.As(err, &pausedError) {
			t.Fatalf("expected ErrPipelinePaused, got %v", err)
		}
		pipelineAssertExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
		if pausedError.Phase != string(sharedmodels.PhaseDesign) || pausedError.Gate != string(sharedmodels.GateVariantPicked) || pausedError.Hint != pipeline.PipelineResumeHint(sharedmodels.PhaseDesign) {
			t.Errorf("expected design / variant_picked / design hint, got %+v", pausedError)
		}
		if pipelineCallsContain(fixture.calls, "Build") {
			t.Errorf("expected no build, got %v", fixture.calls)
		}
	})

	t.Run("verify left pending is a pause", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.outcomes[sharedmodels.PhaseVerify] = pipelineStepOutcome{finalStatus: sharedmodels.PhaseStatusPending}

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		var pausedError *pipelineerrors.ErrPipelinePaused
		if !errors.As(err, &pausedError) {
			t.Fatalf("expected ErrPipelinePaused, got %v", err)
		}
		if pausedError.Phase != string(sharedmodels.PhaseVerify) || pausedError.Hint != `run "forge resume"` {
			t.Errorf("expected verify with the plain resume hint, got %+v", pausedError)
		}
		if pipelineCallsContain(fixture.calls, "SimulatePhase") {
			t.Errorf("expected no simulation, got %v", fixture.calls)
		}
	})

	t.Run("build blocked without an error (E20)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.outcomes[sharedmodels.PhaseBuild] = pipelineStepOutcome{finalStatus: sharedmodels.PhaseStatusBlocked, blockedReason: "node draft_post failed L1"}

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		var blockedError *pipelineerrors.ErrPipelinePhaseBlocked
		if !errors.As(err, &blockedError) {
			t.Fatalf("expected ErrPipelinePhaseBlocked, got %v", err)
		}
		pipelineAssertExitCode(t, err, sharederrors.ExitCodeBlocked)
		if blockedError.Phase != string(sharedmodels.PhaseBuild) || blockedError.Status != string(sharedmodels.PhaseStatusBlocked) || blockedError.Reason != "node draft_post failed L1" {
			t.Errorf("expected build blocked with the reason, got %+v", blockedError)
		}
		if _, found := pipelineFindStep(pipelineStepEvents(t, fixture.sink.Events), sharedmodels.PhaseBuild, pipelinemodels.PipelineStepStatusStopped); !found {
			t.Error("expected a stopped event for build")
		}
		if pipelineCallsContain(fixture.calls, "VerifyUntilGreen") {
			t.Errorf("expected no verify, got %v", fixture.calls)
		}
	})
}

// T11 (S69 R17, E22): Ctrl-C between steps starts no further step and keeps the finished phase passed.
func TestRunNewCancelledBetweenStepsReturnsCancelled(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture.outcomes[sharedmodels.PhaseBuild] = pipelineStepOutcome{afterStep: cancel}

	err := fixture.newService().RunNew(ctx, pipelineTestGoal, fixture.prompter, fixture.sink)

	var cancelledError *pipelineerrors.ErrPipelineCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrPipelineCancelled, got %v", err)
	}
	pipelineAssertExitCode(t, err, sharederrors.ExitCodeCancelled)
	if cancelledError.Phase != string(sharedmodels.PhaseVerify) {
		t.Errorf("expected the cancel before verify, got %q", cancelledError.Phase)
	}
	if pipelineCallsContain(fixture.calls, "VerifyUntilGreen") {
		t.Errorf("expected no verify, got %v", fixture.calls)
	}
	if status := fixture.phaseStatus(sharedmodels.PhaseBuild); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected build to stay passed, got %s", status)
	}
	steps := pipelineStepEvents(t, fixture.sink.Events)
	if pipelineHasStartedStep(steps, sharedmodels.PhaseVerify) {
		t.Error("expected no started event for verify")
	}
	lastStep := steps[len(steps)-1]
	if lastStep.Status != string(pipelinemodels.PipelineStepStatusStopped) || lastStep.ExitCode != sharederrors.ExitCodeCancelled || lastStep.ErrorCode != "pipeline_cancelled" {
		t.Errorf("expected a last stopped event with exit 10, got %+v", lastStep)
	}
}

// T12 (S69 R18, E24): StopAfter ends the run after that phase with status stopped_after.
func TestRunPipelineStopsAfterTheRequestedPhase(t *testing.T) {
	t.Run("stop after research (E24)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)

		result, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseResearch), fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if pipelineCallsContain(fixture.calls, "RunDesign(1)") {
			t.Errorf("expected design never called, got %v", fixture.calls)
		}
		if result.Status != pipelinemodels.PipelineStatusStoppedAfter || result.LastPhase != sharedmodels.PhaseResearch {
			t.Errorf("expected stopped_after at research, got %q at %q", result.Status, result.LastPhase)
		}
		finished := pipelineFinishedEvents(t, fixture.sink.Events)
		if len(finished) != 1 || finished[0].Status != string(pipelinemodels.PipelineStatusStoppedAfter) || finished[0].Phase != string(sharedmodels.PhaseResearch) {
			t.Errorf("expected one stopped_after event at research, got %+v", finished)
		}
		if status := fixture.phaseStatus(sharedmodels.PhaseDesign); status != sharedmodels.PhaseStatusPending {
			t.Errorf("expected design pending, got %s", status)
		}
	})

	t.Run("stop after simulate is the same as blank", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)

		result, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseSimulate), fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result.Status != pipelinemodels.PipelineStatusFinished {
			t.Errorf("expected finished, got %q", result.Status)
		}
	})
}

// T13 (S69 R05, R06, E07, E08, E09, D02): resume starts at the first of the six phases that has not passed.
func TestResumeStartsAtTheFirstPhaseNotPassed(t *testing.T) {
	t.Run("no project (E07)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)

		err := fixture.newService().Resume(context.Background(), fixture.prompter, fixture.sink)

		var notFoundError *sharederrors.ErrProjectNotFound
		if !errors.As(err, &notFoundError) {
			t.Fatalf("expected ErrProjectNotFound, got %v", err)
		}
		pipelineAssertExitCode(t, err, sharederrors.ExitCodeNotFound)
		if len(fixture.calls) != 0 || fixture.projectExists() {
			t.Errorf("expected no call and no project, got %v", fixture.calls)
		}
	})

	t.Run("all six passed (E08)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseSimulate))

		err := fixture.newService().Resume(context.Background(), fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(fixture.calls) != 0 {
			t.Errorf("expected no step, got %v", fixture.calls)
		}
		if steps := pipelineStepEvents(t, fixture.sink.Events); len(steps) != 0 {
			t.Errorf("expected no pipeline_step event, got %+v", steps)
		}
		finished := pipelineFinishedEvents(t, fixture.sink.Events)
		if len(finished) != 1 || finished[0].Status != string(pipelinemodels.PipelineStatusFinished) {
			t.Errorf("expected one finished event, got %+v", finished)
		}
	})

	t.Run("build left running after a crash (E09)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		statuses := pipelinePassedUpTo(sharedmodels.PhaseDesign)
		statuses[sharedmodels.PhaseBuild] = sharedmodels.PhaseStatusRunning
		fixture.saveStatuses(statuses)
		fixture.intentService.intent = pipelineSignedIntent()

		err := fixture.newService().Resume(context.Background(), fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(fixture.calls) == 0 || fixture.calls[0] != "Build" {
			t.Errorf("expected the resume to start at Build, got %v", fixture.calls)
		}
		if status := fixture.phaseStatus(sharedmodels.PhaseSimulate); status != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected simulate passed, got %s", status)
		}
	})

	t.Run("stale design runs again like a pending one", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		statuses := pipelinePassedUpTo(sharedmodels.PhaseResearch)
		statuses[sharedmodels.PhaseDesign] = sharedmodels.PhaseStatusStale
		statuses[sharedmodels.PhaseBuild] = sharedmodels.PhaseStatusStale
		fixture.saveStatuses(statuses)
		fixture.intentService.intent = pipelineSignedIntent()

		err := fixture.newService().Resume(context.Background(), fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(fixture.calls) == 0 || fixture.calls[0] != "RunDesign(1)" {
			t.Errorf("expected the resume to start at design, got %v", fixture.calls)
		}
	})
}

// T14 (S69 R10, R11, E10, E11, E27; edge case EC23): forge research resets facets, refreshes the gaps and stops after research.
func TestRunResearchResetsFacetsAndRefreshesGaps(t *testing.T) {
	t.Run("after design passed (E10)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseDesign))
		fixture.intentService.intent = pipelineSignedIntent()

		err := fixture.newService().RunResearch(context.Background(), fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(fixture.calls) == 0 || fixture.calls[0] != "StartPhase(research)" {
			t.Fatalf("expected StartPhase(research) first, got %v", fixture.calls)
		}
		resetIndex := pipelineCallIndex(fixture.calls, "ResetFacets")
		if resetIndex < 0 || resetIndex > pipelineCallIndex(fixture.calls, "RunFacets") {
			t.Errorf("expected ResetFacets before RunFacets, got %v", fixture.calls)
		}
		if !pipelineCallsContain(fixture.calls, "LoadOrAnalyzeGaps(true)") || pipelineCallsContain(fixture.calls, "LoadOrAnalyzeGaps(false)") {
			t.Errorf("expected the gaps refreshed, got %v", fixture.calls)
		}
		if !pipelineCallsContain(fixture.calls, "DecideGaps") || pipelineCallsContain(fixture.calls, "RunDesign(1)") {
			t.Errorf("expected DecideGaps and no design, got %v", fixture.calls)
		}
		if status := fixture.phaseStatus(sharedmodels.PhaseResearch); status != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected research passed, got %s", status)
		}
		if status := fixture.phaseStatus(sharedmodels.PhaseDesign); status != sharedmodels.PhaseStatusStale {
			t.Errorf("expected design stale, got %s", status)
		}
	})

	t.Run("before intake passed (E11)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.initProject()

		err := fixture.newService().RunResearch(context.Background(), fixture.prompter, fixture.sink)

		pipelineAssertExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
		if pipelineCallsContain(fixture.calls, "ResetFacets") {
			t.Errorf("expected no reset, got %v", fixture.calls)
		}
	})

	t.Run("a failed reset stops research before the facets run", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseDesign))
		fixture.intentService.intent = pipelineSignedIntent()
		resetError := researcherrors.NewErrSavingFacetProgress("facet_progress.json", testutil.ErrDiskFull)
		fixture.failingCalls["ResetFacets"] = resetError

		err := fixture.newService().RunResearch(context.Background(), fixture.prompter, fixture.sink)

		if !errors.Is(err, resetError) {
			t.Fatalf("expected the reset error unchanged, got %v", err)
		}
		pipelineAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
		if _, found := pipelineFindStep(pipelineStepEvents(t, fixture.sink.Events), sharedmodels.PhaseResearch, pipelinemodels.PipelineStepStatusStopped); !found {
			t.Errorf("expected a stopped event for research, got %+v", fixture.sink.Events)
		}
		if pipelineCallsContain(fixture.calls, "RunFacets") || pipelineCallsContain(fixture.calls, "DecideGaps") {
			t.Errorf("expected no facets and no gap decision after a failed reset, got %v", fixture.calls)
		}
	})

	t.Run("no unverified claims after facets (E27)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseIntake))
		fixture.intentService.intent = pipelineSignedIntent()
		fixture.researchFacetService.claims = []researchmodels.Claim{pipelineTestClaim("C1", researchmodels.ClaimStatusVerified)}

		err := fixture.newService().RunResearch(context.Background(), fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if pipelineCallsContain(fixture.calls, "VerifyClaims") {
			t.Errorf("expected no quote check, got %v", fixture.calls)
		}
	})

	t.Run("stop after intake is ignored in research mode (EC23)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseIntake))
		fixture.intentService.intent = pipelineSignedIntent()
		request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResearch, StopAfter: sharedmodels.PhaseIntake}

		result, err := fixture.newService().RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !pipelineCallsContain(fixture.calls, "DecideGaps") || result.LastPhase != sharedmodels.PhaseResearch {
			t.Errorf("expected research to run to its end, got last phase %q and calls %v", result.LastPhase, fixture.calls)
		}
		if pipelineCallsContain(fixture.calls, "RunDesign(1)") {
			t.Errorf("expected no design, got %v", fixture.calls)
		}
	})
}

// T15 (S69 R10, D11): blank and unverified claims go to the quote verifier; verified claims do not.
func TestResearchStepVerifiesEveryUnverifiedClaim(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.researchFacetService.claims = []researchmodels.Claim{
		pipelineTestClaim("C1", ""),
		pipelineTestClaim("C2", researchmodels.ClaimStatusUnverified),
		pipelineTestClaim("C3", researchmodels.ClaimStatusVerified),
	}

	_, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseResearch), fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.quoteVerifierService.claimsSent) != 1 {
		t.Fatalf("expected one VerifyClaims call, got %d", len(fixture.quoteVerifierService.claimsSent))
	}
	sentIdentifiers := []string{}
	for _, claim := range fixture.quoteVerifierService.claimsSent[0] {
		sentIdentifiers = append(sentIdentifiers, claim.ID)
	}
	if !reflect.DeepEqual(sentIdentifiers, []string{"C1", "C2"}) {
		t.Errorf("expected C1 and C2 sent, got %v", sentIdentifiers)
	}
}

// T15b (S69 R10, E33): when research already passed just before DecideGaps, the decision is skipped.
func TestResearchStepSkipsDecideWhenResearchAlreadyPassed(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.gapService.passResearchBeforeDecide = true

	result, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseResearch), fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error (no ErrGapsAlreadyDecided), got %v", err)
	}
	if pipelineCallsContain(fixture.calls, "DecideGaps") {
		t.Errorf("expected DecideGaps skipped, got %v", fixture.calls)
	}
	if result.Status != pipelinemodels.PipelineStatusStoppedAfter || fixture.phaseStatus(sharedmodels.PhaseResearch) != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected research passed and stopped_after, got %q", result.Status)
	}
}

// T15c (S69 R27, E34, D17): a step that moves its phase emits one phase_changed before its end pipeline_step event.
func TestRunNewEmitsPhaseChangedWhenAStepMovesItsPhase(t *testing.T) {
	t.Run("every phase moves from pending to passed", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		for _, phase := range pipelineTestOrderedPhases {
			startedIndex := pipelineEventIndex(t, fixture.sink.Events, phase, string(pipelinemodels.PipelineStepStatusStarted))
			changedIndex := pipelinePhaseChangedIndex(t, fixture.sink.Events, phase, sharedmodels.PhaseStatusPassed)
			passedIndex := pipelineEventIndex(t, fixture.sink.Events, phase, string(pipelinemodels.PipelineStepStatusPassed))
			if changedIndex < 0 || changedIndex < startedIndex || changedIndex > passedIndex {
				t.Errorf("%s: expected started (%d) < phase_changed (%d) < passed (%d)", phase, startedIndex, changedIndex, passedIndex)
			}
			if count := pipelinePhaseChangedCount(t, fixture.sink.Events, phase); count != 1 {
				t.Errorf("%s: expected one phase_changed on the sink, got %d", phase, count)
			}
			if count := pipelinePhaseChangedCount(t, fixture.eventLog.Events, phase); count != 1 {
				t.Errorf("%s: expected one phase_changed in the event log, got %d", phase, count)
			}
		}
	})

	t.Run("build blocked with an error (E34)", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		buildError := builderrors.NewErrBuildNodeFailed("draft_post", "A1", "expected one post")
		fixture.outcomes[sharedmodels.PhaseBuild] = pipelineStepOutcome{err: buildError, finalStatus: sharedmodels.PhaseStatusBlocked}

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		if !errors.Is(err, buildError) {
			t.Fatalf("expected the build error, got %v", err)
		}
		changedIndex := pipelinePhaseChangedIndex(t, fixture.sink.Events, sharedmodels.PhaseBuild, sharedmodels.PhaseStatusBlocked)
		stoppedIndex := pipelineEventIndex(t, fixture.sink.Events, sharedmodels.PhaseBuild, string(pipelinemodels.PipelineStepStatusStopped))
		if changedIndex < 0 || changedIndex > stoppedIndex {
			t.Errorf("expected phase_changed {build, blocked} (%d) before the stopped event (%d)", changedIndex, stoppedIndex)
		}
	})

	t.Run("no phase_changed when the status did not change", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		simulationError := simulateerrors.NewErrSimulationNotBuilt(".forge/build/workflow.ts")
		fixture.failingCalls["SimulatePhase"] = simulationError

		err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

		if !errors.Is(err, simulationError) {
			t.Fatalf("expected the simulation error, got %v", err)
		}
		if count := pipelinePhaseChangedCount(t, fixture.sink.Events, sharedmodels.PhaseSimulate); count != 0 {
			t.Errorf("expected no phase_changed for simulate, got %d", count)
		}
	})
}

// T16 (S69 R20, R22, E32, D07, D16): every step event carries the phase cost and the total; the result holds them.
func TestRunNewEmitsCostPerPhase(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.outcomes[sharedmodels.PhaseIntake] = pipelineStepOutcome{costUSD: 0.42}
	fixture.outcomes[sharedmodels.PhaseResearch] = pipelineStepOutcome{costUSD: 0.40}

	result, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(""), fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	steps := pipelineStepEvents(t, fixture.sink.Events)
	intakePassed, _ := pipelineFindStep(steps, sharedmodels.PhaseIntake, pipelinemodels.PipelineStepStatusPassed)
	researchStarted, _ := pipelineFindStep(steps, sharedmodels.PhaseResearch, pipelinemodels.PipelineStepStatusStarted)
	researchPassed, _ := pipelineFindStep(steps, sharedmodels.PhaseResearch, pipelinemodels.PipelineStepStatusPassed)
	if !pipelineAlmostEqual(intakePassed.PhaseCostUSD, 0.42) || !pipelineAlmostEqual(intakePassed.TotalCostUSD, 0.42) {
		t.Errorf("expected intake phase 0.42 total 0.42, got %+v", intakePassed)
	}
	if !pipelineAlmostEqual(researchStarted.PhaseCostUSD, 0) || !pipelineAlmostEqual(researchStarted.TotalCostUSD, 0.42) {
		t.Errorf("expected research started with total 0.42, got %+v", researchStarted)
	}
	if !pipelineAlmostEqual(researchPassed.PhaseCostUSD, 0.40) || !pipelineAlmostEqual(researchPassed.TotalCostUSD, 0.82) {
		t.Errorf("expected research phase 0.40 total 0.82, got %+v", researchPassed)
	}
	if researchPassed.Step != 2 || researchPassed.StepCount != 6 {
		t.Errorf("expected step 2 of 6, got %d of %d", researchPassed.Step, researchPassed.StepCount)
	}
	if !pipelineAlmostEqual(result.TotalCostUSD, 0.82) || result.Mode != pipelinemodels.PipelineModeNew || result.Status != pipelinemodels.PipelineStatusFinished {
		t.Errorf("expected a finished new run costing 0.82, got %+v", result)
	}
	if !reflect.DeepEqual(result.Steps, steps) {
		t.Errorf("expected the result steps to equal the pipeline_step events\nresult: %+v\nevents: %+v", result.Steps, steps)
	}
	if !regexp.MustCompile(pipelineTestRunIDPattern).MatchString(result.RunID) {
		t.Errorf("expected a run-<UTC>-<6 hex> id, got %q", result.RunID)
	}
	if !result.StartedAt.Equal(testutil.FixedTime) || !result.FinishedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected start and finish at the fixed time, got %v and %v", result.StartedAt, result.FinishedAt)
	}
	for _, event := range fixture.sink.Events {
		if event.RunID != result.RunID || !event.At.Equal(testutil.FixedTime) || event.SchemaVersion != eventadapters.CurrentEventSchemaVersion {
			t.Errorf("expected run id %q, the fixed time and schema %d, got %+v", result.RunID, eventadapters.CurrentEventSchemaVersion, event)
		}
	}
}

// T17 (S69 R21, E26, D14; edge case EC36): a failing sink or event log is logged and the run goes on.
func TestRunNewContinuesWhenTheSinkFails(t *testing.T) {
	testCases := []struct {
		name          string
		sinkFails     bool
		eventLogFails bool
		expectHealthy func(fixture *pipelineTestFixture) []types.Event
	}{
		{name: "the caller's sink fails (E26)", sinkFails: true,
			expectHealthy: func(fixture *pipelineTestFixture) []types.Event { return fixture.eventLog.Events }},
		{name: "the event log fails", eventLogFails: true,
			expectHealthy: func(fixture *pipelineTestFixture) []types.Event { return fixture.sink.Events }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			failingSink := &pipelineAlwaysFailingSink{}
			dependencies := fixture.dependencies()
			var sink types.EventSink = fixture.sink
			if testCase.sinkFails {
				sink = failingSink
			}
			if testCase.eventLogFails {
				dependencies.EventLog = failingSink
			}
			service := pipeline.NewPipelineService(dependencies, types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})

			err := service.RunNew(context.Background(), pipelineTestGoal, fixture.prompter, sink)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if status := fixture.phaseStatus(sharedmodels.PhaseSimulate); status != sharedmodels.PhaseStatusPassed {
				t.Errorf("expected every step to run, simulate is %s", status)
			}
			if finished := pipelineFinishedEvents(t, testCase.expectHealthy(fixture)); len(finished) != 1 {
				t.Errorf("expected the healthy receiver to get the finished event, got %d", len(finished))
			}
			if failingSink.calls == 0 {
				t.Error("expected the failing receiver to be called")
			}
			if !strings.Contains(fixture.logOutput.String(), "level=WARN") {
				t.Errorf("expected a warning in the log, got %q", fixture.logOutput.String())
			}
		})
	}
}

// T18 (S69 R01, E30): a failing random source stops the run before anything is written.
func TestRunNewWithFailingRandomSourceReturnsPrepareError(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	dependencies := fixture.dependencies()
	dependencies.RandomSource = pipelineFailingRandomSource{}
	service := pipeline.NewPipelineService(dependencies, types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})

	err := service.RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

	var prepareError *pipelineerrors.ErrPreparingPipeline
	if !errors.As(err, &prepareError) {
		t.Fatalf("expected ErrPreparingPipeline, got %v", err)
	}
	pipelineAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
	if fixture.projectExists() || len(fixture.calls) != 0 || len(fixture.sink.Events) != 0 {
		t.Errorf("expected nothing written, no call and no event, got project=%t calls=%v", fixture.projectExists(), fixture.calls)
	}
}

// T30 (S69 R14, R16, D03; edge case EC03): a status the code does not know after a step fails closed as blocked.
func TestRunNewTreatsAnUnknownPhaseStatusAfterAStepAsBlocked(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.outcomes[sharedmodels.PhaseBuild] = pipelineStepOutcome{afterStep: func() {
		fixture.phaseService.editState = func(state *sharedmodels.ProjectState) {
			record := state.Phases[sharedmodels.PhaseBuild]
			record.Status = "done"
			state.Phases[sharedmodels.PhaseBuild] = record
		}
	}}

	err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

	var blockedError *pipelineerrors.ErrPipelinePhaseBlocked
	if !errors.As(err, &blockedError) {
		t.Fatalf("expected ErrPipelinePhaseBlocked, got %v", err)
	}
	pipelineAssertExitCode(t, err, sharederrors.ExitCodeBlocked)
	if blockedError.Phase != string(sharedmodels.PhaseBuild) || blockedError.Status != "done" {
		t.Errorf("expected build with status done, got %+v", blockedError)
	}
	if pipelineCallsContain(fixture.calls, "VerifyUntilGreen") {
		t.Errorf("expected no verify, got %v", fixture.calls)
	}
}

// T31 (S69 R02, R05, R14; edge cases EC04, EC06, EC37): project and state errors pass through unchanged and
// are never read as "passed".
func TestRunPipelinePassesProjectAndStateErrorsThroughUnchanged(t *testing.T) {
	runNew := func(fixture *pipelineTestFixture) error {
		return fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)
	}
	resume := func(fixture *pipelineTestFixture) error {
		return fixture.newService().Resume(context.Background(), fixture.prompter, fixture.sink)
	}
	testCases := []struct {
		name          string
		expectedError error
		arrange       func(fixture *pipelineTestFixture, expectedError error)
		act           func(fixture *pipelineTestFixture) error
		forbidden     string
	}{
		{name: "state unreadable at the start of new (EC06)", expectedError: sharederrors.NewErrProjectStateCorrupt("phases is missing"),
			arrange: func(fixture *pipelineTestFixture, expectedError error) {
				fixture.phaseService.stateError = expectedError
			},
			act: runNew, forbidden: "InitProject"},
		{name: "project cannot be saved (EC37)", expectedError: sharederrors.NewErrSavingProject(testutil.ErrDiskFull),
			arrange: func(fixture *pipelineTestFixture, expectedError error) {
				fixture.projectService.initError = expectedError
			},
			act: runNew, forbidden: "GetIntent"},
		{name: "state unreadable at the start of resume", expectedError: sharederrors.NewErrProjectStateCorrupt("phases is missing"),
			arrange: func(fixture *pipelineTestFixture, expectedError error) {
				fixture.initProject()
				fixture.phaseService.stateError = expectedError
			},
			act: resume, forbidden: "GetIntent"},
		{name: "state unreadable after a step (EC04)", expectedError: sharederrors.NewErrLoadingProject(testutil.ErrDiskFull),
			arrange: func(fixture *pipelineTestFixture, expectedError error) {
				fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseDesign))
				fixture.intentService.intent = pipelineSignedIntent()
				fixture.outcomes[sharedmodels.PhaseBuild] = pipelineStepOutcome{afterStep: func() { fixture.phaseService.stateError = expectedError }}
			},
			act: resume, forbidden: "VerifyUntilGreen"},
		{name: "state unreadable at the start of a step", expectedError: sharederrors.NewErrLoadingProject(testutil.ErrDiskFull),
			arrange: func(fixture *pipelineTestFixture, expectedError error) {
				fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseIntake))
				fixture.intentService.intent = pipelineSignedIntent()
				fixture.phaseService.stateError = expectedError
				fixture.phaseService.stateErrorOnRead = 2 // read 1 plans the run, read 2 starts the research step
			},
			act: resume, forbidden: "StartPhase(research)"},
		{name: "state unreadable before the gap decision", expectedError: sharederrors.NewErrLoadingProject(testutil.ErrDiskFull),
			arrange: func(fixture *pipelineTestFixture, expectedError error) {
				fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseIntake))
				fixture.intentService.intent = pipelineSignedIntent()
				fixture.phaseService.stateError = expectedError
				fixture.phaseService.stateErrorOnRead = 3 // read 3 checks research just before DecideGaps
			},
			act: resume, forbidden: "DecideGaps"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			testCase.arrange(fixture, testCase.expectedError)

			err := testCase.act(fixture)

			if !errors.Is(err, testCase.expectedError) {
				t.Fatalf("expected %v unchanged, got %v", testCase.expectedError, err)
			}
			if pipelineCallsContain(fixture.calls, testCase.forbidden) {
				t.Errorf("expected no %s call, got %v", testCase.forbidden, fixture.calls)
			}
		})
	}
}

// T32 (S69 R03; edge cases EC08, EC09): forge new on a project where any of the six phases is not pending
// returns ErrPipelineAlreadyStarted naming the first such phase and changes nothing, whatever the new goal.
func TestRunNewOnAStartedProjectReturnsAlreadyStartedForAnyNonPendingPhase(t *testing.T) {
	testCases := []struct {
		name           string
		statuses       map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus
		expectedPhase  sharedmodels.ProjectPhase
		expectedStatus sharedmodels.PhaseStatus
	}{
		{name: "intake running after a pause", statuses: map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{sharedmodels.PhaseIntake: sharedmodels.PhaseStatusRunning},
			expectedPhase: sharedmodels.PhaseIntake, expectedStatus: sharedmodels.PhaseStatusRunning},
		{name: "intake blocked", statuses: map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{sharedmodels.PhaseIntake: sharedmodels.PhaseStatusBlocked},
			expectedPhase: sharedmodels.PhaseIntake, expectedStatus: sharedmodels.PhaseStatusBlocked},
		{name: "only design stale", statuses: map[sharedmodels.ProjectPhase]sharedmodels.PhaseStatus{sharedmodels.PhaseDesign: sharedmodels.PhaseStatusStale},
			expectedPhase: sharedmodels.PhaseDesign, expectedStatus: sharedmodels.PhaseStatusStale},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			fixture.saveStatuses(testCase.statuses)
			stateBefore := fixture.state()

			err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

			var alreadyStartedError *pipelineerrors.ErrPipelineAlreadyStarted
			if !errors.As(err, &alreadyStartedError) {
				t.Fatalf("expected ErrPipelineAlreadyStarted, got %v", err)
			}
			pipelineAssertExitCode(t, err, sharederrors.ExitCodeConflict)
			if alreadyStartedError.Phase != string(testCase.expectedPhase) || alreadyStartedError.Status != string(testCase.expectedStatus) {
				t.Errorf("expected %s %s, got %q %q", testCase.expectedPhase, testCase.expectedStatus, alreadyStartedError.Phase, alreadyStartedError.Status)
			}
			if !strings.Contains(err.Error(), `run "forge resume"`) || strings.Contains(err.Error(), pipelineTestGoal) {
				t.Errorf("expected the resume hint and not the new goal in %q", err.Error())
			}
			if len(fixture.calls) != 0 || !reflect.DeepEqual(fixture.state(), stateBefore) {
				t.Errorf("expected nothing changed, got calls %v", fixture.calls)
			}
		})
	}
}

// T33 (S69 R07; edge case EC10): resume with intake pending and no intent interviews with the goal from state.json.
func TestResumeWithoutIntentInterviewsWithTheStateGoal(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.initProject()
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume, StopAfter: sharedmodels.PhaseIntake}

	_, err := fixture.newService().RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.intakeService.intakeRequests) != 1 || fixture.intakeService.intakeRequests[0].Goal != "post to X" {
		t.Errorf("expected the interview to use the state goal, got %+v", fixture.intakeService.intakeRequests)
	}
}

// T34 (S69 §4.4; edge case EC13): resume at research with intent.yaml deleted returns S04's ErrIntentNotFound unchanged.
func TestResumeAtResearchWithoutIntentReturnsIntentNotFound(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseIntake))

	err := fixture.newService().Resume(context.Background(), fixture.prompter, fixture.sink)

	var intentNotFoundError *intakeerrors.ErrIntentNotFound
	if !errors.As(err, &intentNotFoundError) {
		t.Fatalf("expected ErrIntentNotFound, got %v", err)
	}
	pipelineAssertExitCode(t, err, sharederrors.ExitCodeNotFound)
	if pipelineCallsContain(fixture.calls, "RunFacets") {
		t.Errorf("expected no facets, got %v", fixture.calls)
	}
}

// T35 (S69 §4.5, R09; edge case EC15): only an answer of exactly [yes] signs; everything else is no.
func TestRunNewSignQuestionAcceptsOnlyExactlyYes(t *testing.T) {
	testCases := []struct {
		name         string
		answer       []string
		expectSigned bool
	}{
		{name: "exactly yes", answer: []string{"yes"}, expectSigned: true},
		{name: "yes and no", answer: []string{"yes", "no"}},
		{name: "upper case YES", answer: []string{"YES"}},
		{name: "yes with a space", answer: []string{" yes"}},
		{name: "y", answer: []string{"y"}},
		{name: "empty values", answer: []string{}},
		{name: "nil values", answer: nil},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			fixture.prompter.signAnswer = testCase.answer

			_, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseIntake), fixture.prompter, fixture.sink)

			signed := pipelineCallsContain(fixture.calls, "SignIntent")
			if signed != testCase.expectSigned {
				t.Fatalf("expected signed=%t, got calls %v", testCase.expectSigned, fixture.calls)
			}
			if testCase.expectSigned && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
			var pausedError *pipelineerrors.ErrPipelinePaused
			if !testCase.expectSigned && !errors.As(err, &pausedError) {
				t.Errorf("expected ErrPipelinePaused, got %v", err)
			}
		})
	}
}

// T36 (S69 R09; edge cases EC16, EC45): a prompter error at the sign question passes through and is never read as "no".
func TestRunNewSignQuestionErrorPassesThrough(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	promptError := sharederrors.NewErrPromptInputClosed(pipeline.PipelineSignQuestionID)
	fixture.prompter.signError = promptError

	err := fixture.newService().RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

	if !errors.Is(err, promptError) {
		t.Fatalf("expected the prompter error unchanged, got %v", err)
	}
	var pausedError *pipelineerrors.ErrPipelinePaused
	if errors.As(err, &pausedError) {
		t.Error("expected the prompter error, not a pause")
	}
	pipelineAssertExitCode(t, err, sharederrors.ExitCodeCancelled)
	if pipelineCallsContain(fixture.calls, "SignIntent") {
		t.Errorf("expected no signing, got %v", fixture.calls)
	}
}

// T37 (S69 §4.5, D05, Q04; edge case EC17): the sign question is one confirm with default no, built from the intent
// without panicking on an empty contract.
func TestRunNewSignQuestionIsAConfirmWithDefaultNo(t *testing.T) {
	testCases := []struct {
		name              string
		draft             *intakemodels.IntentContract
		expectedWhyPrefix string
	}{
		{name: "job-search intent", draft: testutil.NewJobSearchIntent(),
			expectedWhyPrefix: `4 success criteria · autonomy L1 · trigger schedule. Signing fixes what Forge will build; review it with "forge intent show".`},
		{name: "empty contract", draft: &intakemodels.IntentContract{Goal: pipelineTestGoal}, expectedWhyPrefix: "0 success criteria"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newPipelineTestFixture(t)
			fixture.intakeService.draft = testCase.draft
			fixture.prompter.signAnswer = []string{sharedmodels.ConfirmAnswerNo}

			_, _ = fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseIntake), fixture.prompter, fixture.sink)

			if len(fixture.prompter.questions) != 1 {
				t.Fatalf("expected one question, got %d", len(fixture.prompter.questions))
			}
			question := fixture.prompter.questions[0]
			if pipeline.PipelineSignQuestionID != "pipeline.sign_intent" || question.ID != pipeline.PipelineSignQuestionID || question.Slot != "" {
				t.Errorf("expected id pipeline.sign_intent and no slot, got %q %q", question.ID, question.Slot)
			}
			if question.Kind != sharedmodels.QuestionKindConfirm || question.Default != sharedmodels.ConfirmAnswerNo || question.Recommended != sharedmodels.ConfirmAnswerYes {
				t.Errorf("expected a confirm with default no and recommended yes, got %+v", question)
			}
			if question.Text != pipelineSignQuestionText {
				t.Errorf("expected text %q, got %q", pipelineSignQuestionText, question.Text)
			}
			// The fixture's check service names typescript; every sign question starts with that line.
			expectedWhyStart := "Framework: typescript (from your login) · " + testCase.expectedWhyPrefix
			if !strings.HasPrefix(question.Why, expectedWhyStart) {
				t.Errorf("expected why to start with %q, got %q", expectedWhyStart, question.Why)
			}
		})
	}
}

// T38 (S69 R17, R01; edge case EC18): a context cancelled before the run starts creates no project.
func TestRunNewWithCancelledContextCreatesNoProject(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := fixture.newService().RunNew(ctx, pipelineTestGoal, fixture.prompter, fixture.sink)

	var cancelledError *pipelineerrors.ErrPipelineCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrPipelineCancelled, got %v", err)
	}
	pipelineAssertExitCode(t, err, sharederrors.ExitCodeCancelled)
	if cancelledError.Phase != string(sharedmodels.PhaseIntake) {
		t.Errorf("expected the cancel before intake, got %q", cancelledError.Phase)
	}
	if fixture.projectExists() || len(fixture.calls) != 0 {
		t.Errorf("expected no project and no call, got %v", fixture.calls)
	}
}

// T39 (S69 R17, R19; edge case EC19): a cancel that arrives while the last step passes still finishes the run.
func TestRunNewCancelledDuringTheLastStepStillFinishes(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fixture.outcomes[sharedmodels.PhaseSimulate] = pipelineStepOutcome{afterStep: cancel}

	err := fixture.newService().RunNew(ctx, pipelineTestGoal, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	finished := pipelineFinishedEvents(t, fixture.sink.Events)
	if len(finished) != 1 || finished[0].Status != string(pipelinemodels.PipelineStatusFinished) {
		t.Errorf("expected one finished event, got %+v", finished)
	}
}

// T40 (S69 R18; edge case EC21): StopAfter naming a phase that already passed before the resume runs no step.
func TestRunPipelineStopAfterAPhaseThatAlreadyPassedRunsNoStep(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseResearch))
	fixture.intentService.intent = pipelineSignedIntent()
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume, StopAfter: sharedmodels.PhaseIntake}

	result, err := fixture.newService().RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(fixture.calls) != 0 {
		t.Errorf("expected no step, got %v", fixture.calls)
	}
	finished := pipelineFinishedEvents(t, fixture.sink.Events)
	if result.Status != pipelinemodels.PipelineStatusStoppedAfter || len(finished) != 1 || finished[0].Status != string(pipelinemodels.PipelineStatusStoppedAfter) {
		t.Errorf("expected stopped_after, got %q and %+v", result.Status, finished)
	}
}

// T41 (S69 R20; edge case EC31): a total that went down during a step never gives a negative phase cost.
func TestRunNewNeverReportsANegativePhaseCost(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.outcomes[sharedmodels.PhaseIntake] = pipelineStepOutcome{costUSD: 0.5}
	fixture.outcomes[sharedmodels.PhaseResearch] = pipelineStepOutcome{afterStep: func() {
		fixture.phaseService.editState = func(state *sharedmodels.ProjectState) { state.BuildCostUSD -= 0.3 }
	}}

	_, err := fixture.newService().RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseResearch), fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, step := range pipelineStepEvents(t, fixture.sink.Events) {
		if step.PhaseCostUSD < 0 {
			t.Errorf("expected no negative phase cost, got %+v", step)
		}
	}
	researchPassed, found := pipelineFindStep(pipelineStepEvents(t, fixture.sink.Events), sharedmodels.PhaseResearch, pipelinemodels.PipelineStepStatusPassed)
	if !found || researchPassed.PhaseCostUSD != 0 {
		t.Errorf("expected research phase cost 0, got %+v", researchPassed)
	}
}

// T42 (S69 R13, R20; edge case EC33): the stopped event of a failing step carries the cost the step spent.
func TestRunNewStoppedEventCarriesThePhaseCostSoFar(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseDesign))
	fixture.intentService.intent = pipelineSignedIntent()
	buildError := builderrors.NewErrBuildNodeFailed("draft_post", "A1", "expected one post")
	fixture.outcomes[sharedmodels.PhaseBuild] = pipelineStepOutcome{err: buildError, finalStatus: sharedmodels.PhaseStatusBlocked, costUSD: 0.25}

	err := fixture.newService().Resume(context.Background(), fixture.prompter, fixture.sink)

	if !errors.Is(err, buildError) {
		t.Fatalf("expected the build error, got %v", err)
	}
	stopped, found := pipelineFindStep(pipelineStepEvents(t, fixture.sink.Events), sharedmodels.PhaseBuild, pipelinemodels.PipelineStepStatusStopped)
	if !found || !pipelineAlmostEqual(stopped.PhaseCostUSD, 0.25) || !pipelineAlmostEqual(stopped.TotalCostUSD, 0.25) {
		t.Errorf("expected the stopped event to carry phase 0.25 total 0.25, got %+v", stopped)
	}
}

// T43 (S69 R21; edge case EC35): a pipeline built without an event log still runs and reports to the sink.
func TestRunNewWithoutAnEventLogStillRuns(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	dependencies := fixture.dependencies()
	dependencies.EventLog = nil
	service := pipeline.NewPipelineService(dependencies, types.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})

	err := service.RunNew(context.Background(), pipelineTestGoal, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if finished := pipelineFinishedEvents(t, fixture.sink.Events); len(finished) != 1 {
		t.Errorf("expected one finished event on the sink, got %d", len(finished))
	}
}
