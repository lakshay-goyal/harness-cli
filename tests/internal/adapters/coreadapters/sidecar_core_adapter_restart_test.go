package coreadapters_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// sidecarCoreCrashScript makes the fake process die during agent.run.
func sidecarCoreCrashScript(client *sidecarCoreFakeClient, crashError error) sidecarCoreFakeRunScript {
	return sidecarCoreFakeRunScript{steps: []sidecarCoreFakeStep{{action: client.breakProcess}}, err: crashError}
}

// newSidecarCoreCrashFixture returns a fixture whose first process crashes in every run, and the client of the second start.
func newSidecarCoreCrashFixture(crashError error) (*sidecarCoreFixture, *sidecarCoreFakeClient) {
	fixture := newSidecarCoreFixture()
	secondClient := newSidecarCoreFakeClient()
	fixture.starter.laterClients = []*sidecarCoreFakeClient{secondClient}
	fixture.client.defaultRunScript = sidecarCoreCrashScript(fixture.client, crashError)
	return fixture, secondClient
}

// RE-6 / PR-2: a run that ends because the process crashed or broke the protocol fails once and is not repeated;
// the next run gets a new process, and the old client is closed.
func TestRunStartsANewSidecarAfterACrash(t *testing.T) {
	testCases := map[string]error{
		"crash":              sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 134, nil),
		"protocol violation": sharederrors.NewErrSidecarProtocolViolation(sidecar.LanguageTypeScript, "it wrote a stdout line longer than 8 bytes"),
	}
	for name, processError := range testCases {
		t.Run(name, func(t *testing.T) {
			fixture, secondClient := newSidecarCoreCrashFixture(processError)

			_, firstError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
			startsAfterCrash := fixture.starter.startCalls()
			secondResult, secondError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
			_, thirdError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

			if !errors.Is(firstError, processError) {
				t.Errorf("expected the first run to return the process error, got %v", firstError)
			}
			if startsAfterCrash != 1 || len(fixture.client.callsTo(sidecarCoreMethodAgentRun)) != 1 {
				t.Errorf("expected the failed run not to be repeated, got %d starts", startsAfterCrash)
			}
			if secondError != nil || thirdError != nil || secondResult.SessionID != "sess-1" {
				t.Errorf("expected the later runs to work, got %+v, %v / %v", secondResult, secondError, thirdError)
			}
			if fixture.starter.startCalls() != 2 || len(secondClient.callsTo(sidecarCoreMethodAgentRun)) != 2 {
				t.Errorf("expected two starts and two runs on the second client, got %d starts", fixture.starter.startCalls())
			}
			if fixture.client.closeCalls() != 1 || secondClient.closeCalls() != 0 {
				t.Errorf("expected only the dead client to be closed, got %d / %d", fixture.client.closeCalls(), secondClient.closeCalls())
			}
		})
	}
}

// RE-6 / PR-2: every run of the dead process ends with the crash error, and one that ends late never touches the new
// process (run with -race).
func TestLateErrorOfTheDeadSidecarKeepsTheNewOne(t *testing.T) {
	crashError := sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil)
	fixture, secondClient := newSidecarCoreCrashFixture(crashError)
	lateRunStarted := make(chan struct{})
	releaseLateRun := make(chan struct{})
	fixture.client.setRunScript("run-late", sidecarCoreFakeRunScript{
		steps: []sidecarCoreFakeStep{{action: func() { close(lateRunStarted); <-releaseLateRun }}}, err: crashError,
	})
	var waitGroup sync.WaitGroup
	var lateError error
	waitGroup.Add(1)
	go func() {
		defer waitGroup.Done()
		_, lateError = fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-late"), &sidecarCoreRecordingSink{})
	}()
	<-lateRunStarted

	_, earlyError := fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-early"), &sidecarCoreRecordingSink{})
	_, newError := fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-new"), &sidecarCoreRecordingSink{})
	close(releaseLateRun)
	waitGroup.Wait()
	_, lastError := fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-last"), &sidecarCoreRecordingSink{})

	if !errors.Is(earlyError, crashError) || !errors.Is(lateError, crashError) {
		t.Errorf("expected both runs of the dead process to end with the crash, got %v / %v", earlyError, lateError)
	}
	if newError != nil || lastError != nil {
		t.Errorf("expected the runs of the new process to work, got %v / %v", newError, lastError)
	}
	if fixture.starter.startCalls() != 2 || secondClient.closeCalls() != 0 {
		t.Errorf("expected the new process to stay, got %d starts and %d closes of it", fixture.starter.startCalls(), secondClient.closeCalls())
	}
}

// RE-6 / PR-2: an ending that says nothing about the process keeps the process.
func TestRunKeepsTheSidecarAfterOtherFailures(t *testing.T) {
	badResultScript := sidecarCoreFakeRunScript{err: sharederrors.NewErrSidecarProtocolViolation(sidecar.LanguageTypeScript, "its result for agent.run does not fit the expected shape")}
	testCases := map[string]sidecarCoreFakeRunScript{
		"upstream error":       {err: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentRun, "overloaded", nil)},
		"budget":               {err: sharederrors.NewErrSidecarBudgetExceeded(sidecarCoreMethodAgentRun, "budget", nil)},
		"one badly shaped run": badResultScript,
		"time limit":           {steps: []sidecarCoreFakeStep{{waitForCallDone: true}}, resultJSON: sidecarCoreDefaultResultJSON},
	}
	for name, script := range testCases {
		t.Run(name, func(t *testing.T) {
			fixture := newSidecarCoreFixture()
			fixture.client.setRunScript("run-1", script)
			runContext, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()

			_, _ = fixture.adapter.Run(runContext, sidecarCoreRequestWithID("run-1"), &sidecarCoreRecordingSink{}) // T21 and T39 check this ending
			_, secondError := fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-2"), &sidecarCoreRecordingSink{})

			if secondError != nil {
				t.Errorf("expected the second run to work, got %v", secondError)
			}
			if fixture.starter.startCalls() != 1 || fixture.client.closeCalls() != 0 {
				t.Errorf("expected the process to stay, got %d starts and %d closes", fixture.starter.startCalls(), fixture.client.closeCalls())
			}
		})
	}
}

// checkedContext tells on checked that a call has just seen a context that is still going.
type checkedContext struct {
	context.Context
	checked chan struct{}
}

// Err returns the state of the context and reports, once for each room in checked, that it was asked.
func (checkedContext checkedContext) Err() error {
	err := checkedContext.Context.Err()
	select {
	case checkedContext.checked <- struct{}{}:
	default:
	}
	return err
}

// RE-6 / PR-2: calls that are cancelled while they wait for the start of another run start no process of their own.
func TestCallsCancelledWhileTheyWaitForAStartStartNothing(t *testing.T) {
	fixture, _ := newSidecarCoreCrashFixture(sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil))
	_, _ = fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{}) // the crash is checked above
	startError := sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 2, nil)
	startIsRunning := make(chan struct{}, 3)
	releaseStart := make(chan struct{})
	fixture.starter.startErrors = []error{nil, startError}
	fixture.starter.startAction = func() { startIsRunning <- struct{}{}; <-releaseStart }
	callersContext, cancel := context.WithCancel(context.Background())
	defer cancel()
	runContext := checkedContext{Context: callersContext, checked: make(chan struct{}, 1)}
	forkContext := checkedContext{Context: callersContext, checked: make(chan struct{}, 1)}
	var waitGroup sync.WaitGroup
	var startingError, runError, forkError error
	var runResult types.AgentRunResult

	waitGroup.Add(3)
	go func() {
		defer waitGroup.Done()
		_, startingError = fixture.adapter.Run(context.Background(), sidecarCoreRequestWithID("run-starting"), &sidecarCoreRecordingSink{})
	}()
	<-startIsRunning
	go func() {
		defer waitGroup.Done()
		runResult, runError = fixture.adapter.Run(runContext, sidecarCoreRequestWithID("run-waiting"), &sidecarCoreRecordingSink{})
	}()
	go func() {
		defer waitGroup.Done()
		_, forkError = fixture.adapter.Fork(forkContext, "sess-1")
	}()
	<-runContext.checked // both calls are past their first check, so only the check after the wait can stop them
	<-forkContext.checked
	cancel()
	close(releaseStart)
	waitGroup.Wait()

	if !errors.Is(startingError, startError) {
		t.Errorf("expected the starting run to return the start error, got %v", startingError)
	}
	if !errors.Is(runError, context.Canceled) || runResult.StopReason != coreadapters.StopReasonAborted || !errors.Is(forkError, context.Canceled) {
		t.Errorf("expected the waiting calls to be cancelled, got %v (%q) / %v", runError, runResult.StopReason, forkError)
	}
	if fixture.starter.startCalls() != 2 {
		t.Errorf("expected only the first process and the failed start, got %d starts", fixture.starter.startCalls())
	}
}

// RE-6 / PR-2: after a crash nothing starts for a cancelled caller or after Close.
func TestNoNewSidecarAfterCloseOrForACancelledCaller(t *testing.T) {
	fixture, secondClient := newSidecarCoreCrashFixture(sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil))
	_, _ = fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{}) // the crash is checked above
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()

	_, cancelledError := fixture.adapter.Run(cancelledContext, sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
	reporter, canTell := fixture.adapter.(interface{ SupportsCustomTools(context.Context) bool })
	if !canTell || reporter.SupportsCustomTools(cancelledContext) {
		t.Error("expected no custom tools for a cancelled caller")
	}
	startsForCancelledCallers := fixture.starter.startCalls() - 1
	closeError := fixture.adapter.Close(context.Background())
	_, closedError := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})

	if !errors.Is(cancelledError, context.Canceled) {
		t.Errorf("expected context.Canceled, got %v", cancelledError)
	}
	var sidecarClosed *sharederrors.ErrSidecarClosed
	if closeError != nil || !errors.As(closedError, &sidecarClosed) {
		t.Errorf("expected Close to work and ErrSidecarClosed after it, got %v / %v", closeError, closedError)
	}
	if startsForCancelledCallers != 0 {
		t.Errorf("expected no start for a cancelled caller, got %d", startsForCancelledCallers)
	}
	if fixture.starter.startCalls() != 1 || fixture.client.closeCalls() != 1 || secondClient.closeCalls() != 0 {
		t.Errorf("expected no new start and one close of the dead client, got %d starts", fixture.starter.startCalls())
	}
}

// RE-6 / PR-2: a fork, a resume and the custom-tools question after a crash go to the new process. A session id the
// new process does not know is its ordinary error, and that keeps the process.
func TestForkAndResumeAfterACrashUseTheNewSidecar(t *testing.T) {
	fixture, secondClient := newSidecarCoreCrashFixture(sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil))
	secondClient.customTools = true
	secondClient.forkResultJSON = `{"session_id":"sess-2"}`
	secondClient.setRunScript("run-lost", sidecarCoreFakeRunScript{err: sharederrors.NewErrSidecarUpstream(sidecarCoreMethodAgentRun, "no session sess-1", nil)})
	reporter, canTell := fixture.adapter.(interface{ SupportsCustomTools(context.Context) bool })
	if !canTell {
		t.Fatal("expected the adapter to say whether it has custom tools")
	}
	resumeRequest := sidecarCoreRequestWithID("run-lost")
	resumeRequest.ResumeSessionID = "sess-1"
	_, _ = fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{}) // the crash is checked above

	hasCustomTools := reporter.SupportsCustomTools(context.Background())
	forkedSessionID, forkError := fixture.adapter.Fork(context.Background(), "sess-1")
	_, resumeError := fixture.adapter.Run(context.Background(), resumeRequest, &sidecarCoreRecordingSink{})

	if !hasCustomTools {
		t.Error("expected the answer of the new process, not the one of the dead process")
	}
	if forkError != nil || forkedSessionID != "sess-2" {
		t.Errorf("expected the fork to work in the new process, got %q, %v", forkedSessionID, forkError)
	}
	var upstreamError *sharederrors.ErrCoreUpstream
	if !errors.As(resumeError, &upstreamError) {
		t.Errorf("expected the clear error of the new process, got %v", resumeError)
	}
	if fixture.starter.startCalls() != 2 {
		t.Errorf("expected two starts, got %d", fixture.starter.startCalls())
	}
}

// RE-6 / PR-2: a crash during a fork is replaced like one during a run.
func TestForkStartsANewSidecarAfterACrash(t *testing.T) {
	fixture := newSidecarCoreFixture()
	secondClient := newSidecarCoreFakeClient()
	secondClient.forkResultJSON = `{"session_id":"sess-2"}`
	fixture.starter.laterClients = []*sidecarCoreFakeClient{secondClient}
	fixture.client.forkError = sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil)
	fixture.client.breakProcess()
	_, _ = fixture.adapter.Fork(context.Background(), "sess-1")

	forkedSessionID, err := fixture.adapter.Fork(context.Background(), "sess-1")

	if err != nil || forkedSessionID != "sess-2" || fixture.starter.startCalls() != 2 {
		t.Errorf("expected the second fork to work in a second process, got %q, %v, %d starts", forkedSessionID, err, fixture.starter.startCalls())
	}
}

// RE-6 / PR-2: a process that dies in every run gives one start and one error for each call, never a loop.
func TestEachRunOfAnAlwaysCrashingSidecarFailsOnce(t *testing.T) {
	crashError := sharederrors.NewErrSidecarCrashed(sidecar.LanguageTypeScript, 1, nil)
	fixture, secondClient := newSidecarCoreCrashFixture(crashError)
	secondClient.defaultRunScript = sidecarCoreCrashScript(secondClient, crashError)

	for call := 1; call <= 2; call++ {
		result, err := fixture.adapter.Run(context.Background(), sidecarCoreBuilderRequest(), &sidecarCoreRecordingSink{})
		if !errors.Is(err, crashError) || result.StopReason != coreadapters.StopReasonError || fixture.starter.startCalls() != call {
			t.Errorf("call %d: expected the crash and one start for each call, got %v and %d starts", call, err, fixture.starter.startCalls())
		}
	}
}

// The fake reports a broken process the way the real client does, or the tests above would prove nothing.
var _ interface {
	types.Client
	Broken() bool
} = (*sidecarCoreFakeClient)(nil)
