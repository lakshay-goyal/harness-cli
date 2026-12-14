package monitor_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	monitorservice "harness_cli/internal/services/monitor"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/testutil"
)

// postRunDecoratorWorld is a decorator on fakes, plus handles to read what the fakes saw.
type postRunDecoratorWorld struct {
	inner     *postRunFakeDeployService
	monitor   *postRunFakeMonitorService
	notifier  *postRunFakeFailureNotificationService
	service   deploy.DeployService
	logBuffer *bytes.Buffer
	callOrder []string
}

// postRunNewDecoratorWorld builds the decorator on fakes; the inner fake returns the given outcome and error.
func postRunNewDecoratorWorld(t *testing.T, outcome deploymodels.RunOutcome, innerError error) *postRunDecoratorWorld {
	t.Helper()

	world := &postRunDecoratorWorld{
		inner:    &postRunFakeDeployService{outcome: outcome, err: innerError},
		monitor:  &postRunFakeMonitorService{},
		notifier: &postRunFakeFailureNotificationService{},
	}
	world.inner.callOrder = &world.callOrder
	world.monitor.callOrder = &world.callOrder
	world.notifier.callOrder = &world.callOrder
	logger, logBuffer := postRunLogger()
	world.logBuffer = logBuffer
	service, err := monitorservice.NewMonitoredDeployService(world.inner, world.monitor, world.notifier, logger)
	if err != nil {
		t.Fatalf("arrange: could not build the decorator: %v", err)
	}
	world.service = service
	return world
}

// postRunCallBoth runs StartRun and DecideRun as two named calls, so a table can cover both methods.
type postRunCallBoth struct {
	name string
	call func(service deploy.DeployService) (deploymodels.RunOutcome, error)
}

// postRunBothMethods are the two methods the decorator adds behaviour to.
func postRunBothMethods() []postRunCallBoth {
	return []postRunCallBoth{
		{name: "StartRun", call: func(service deploy.DeployService) (deploymodels.RunOutcome, error) {
			return service.StartRun(context.Background(), true)
		}},
		{name: "DecideRun", call: func(service deploy.DeployService) (deploymodels.RunOutcome, error) {
			return service.DecideRun(context.Background(), deploymodels.ApprovalDecision{RunID: "run-a-01", NodeID: "send", Decision: "approved", DecidedBy: "ana"})
		}},
	}
}

// T03 (R17, E25): a nil argument is ErrPostRunMonitorsMisconfigured (exit 1) naming the first nil one.
func TestNewMonitoredDeployServiceRejectsNilArguments(t *testing.T) {
	logger, _ := postRunLogger()
	inner := &postRunFakeDeployService{}
	monitor := &postRunFakeMonitorService{}
	notifier := &postRunFakeFailureNotificationService{}
	testCases := []struct {
		name            string
		build           func() (deploy.DeployService, error)
		expectedSetting string
	}{
		{"nil inner", func() (deploy.DeployService, error) {
			return monitorservice.NewMonitoredDeployService(nil, monitor, notifier, logger)
		}, "inner"},
		{"nil monitor", func() (deploy.DeployService, error) {
			return monitorservice.NewMonitoredDeployService(inner, nil, notifier, logger)
		}, "monitorService"},
		{"nil notifier", func() (deploy.DeployService, error) {
			return monitorservice.NewMonitoredDeployService(inner, monitor, nil, logger)
		}, "failureNotificationService"},
		{"nil logger", func() (deploy.DeployService, error) {
			return monitorservice.NewMonitoredDeployService(inner, monitor, notifier, nil)
		}, "logger"},
		{"all nil names the first", func() (deploy.DeployService, error) {
			return monitorservice.NewMonitoredDeployService(nil, nil, nil, nil)
		}, "inner"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service, err := testCase.build()

			var misconfigured *monitorerrors.ErrPostRunMonitorsMisconfigured
			if !errors.As(err, &misconfigured) {
				t.Fatalf("expected ErrPostRunMonitorsMisconfigured, got %v", err)
			}
			if service != nil {
				t.Errorf("expected no service with an error")
			}
			if misconfigured.Setting != testCase.expectedSetting {
				t.Errorf("expected the error to name %q, got %q", testCase.expectedSetting, misconfigured.Setting)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || misconfigured.ErrorCode() != "post_run_monitors_misconfigured" {
				t.Errorf("expected exit 1 and code post_run_monitors_misconfigured, got %d and %q", sharederrors.ExitCodeFor(err), misconfigured.ErrorCode())
			}
			expectedMessage := "post-run monitors are not set up: " + testCase.expectedSetting + " is missing"
			if err.Error() != expectedMessage {
				t.Errorf("expected %q, got %q", expectedMessage, err.Error())
			}
		})
	}
}

// T04 (R01): Deploy and Undeploy go to inner once, return its values, and call no monitor and no notifier.
func TestMonitoredDeployServicePassesDeployAndUndeployThrough(t *testing.T) {
	world := postRunNewDecoratorWorld(t, deploymodels.RunOutcome{}, errors.New("inner failed"))
	world.inner.deployment = &deploymodels.Deployment{Target: deploymodels.DeployTargetLocalCron, Status: deploymodels.DeploymentStatusCanary}

	deployed, deployError := world.service.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)
	undeployed, undeployError := world.service.Undeploy(context.Background())

	if deployed != world.inner.deployment || undeployed != world.inner.deployment {
		t.Errorf("expected the inner deployment back from both calls")
	}
	if !errors.Is(deployError, world.inner.err) || !errors.Is(undeployError, world.inner.err) {
		t.Errorf("expected the inner error back unchanged, got %v and %v", deployError, undeployError)
	}
	if !reflect.DeepEqual(world.inner.deployTargets, []string{deploymodels.DeployTargetLocalCron}) || world.inner.undeployCalls != 1 {
		t.Errorf("expected one Deploy and one Undeploy on inner, got %v and %d", world.inner.deployTargets, world.inner.undeployCalls)
	}
	if world.monitor.calls != 0 || len(world.notifier.requests) != 0 {
		t.Errorf("expected no monitor and no notifier call, got %d and %d", world.monitor.calls, len(world.notifier.requests))
	}
}

// T05 (R02, R16, E01): StartRun and DecideRun pass the same arguments to inner once and first, and return inner's
// failed outcome and error unchanged, even when the monitor and the notifier fail.
func TestMonitoredDeployServiceReturnsInnerResultUnchanged(t *testing.T) {
	innerError := sharederrors.NewErrInvalidInput("run", "inner said no")
	for _, method := range postRunBothMethods() {
		t.Run(method.name, func(t *testing.T) {
			failedOutcome := postRunFailedOutcome("run-a-01", "runtime_exit_1")
			failedOutcome.Canary = true
			failedOutcome.GoodCanaryRuns = 2
			world := postRunNewDecoratorWorld(t, failedOutcome, innerError)
			world.monitor.err = errors.New("monitor exploded")
			world.notifier.err = monitorerrors.NewErrSavingNotification(testutil.ErrDiskFull)

			outcome, err := method.call(world.service)

			if outcome != failedOutcome || !errors.Is(err, innerError) {
				t.Errorf("expected the inner outcome and error unchanged, got %+v and %v", outcome, err)
			}
			if len(world.inner.startScheduled)+len(world.inner.decisions) != 1 {
				t.Errorf("expected inner called exactly once")
			}
			if method.name == "StartRun" && !reflect.DeepEqual(world.inner.startScheduled, []bool{true}) {
				t.Errorf("expected scheduled=true passed on, got %v", world.inner.startScheduled)
			}
			if method.name == "DecideRun" && (len(world.inner.decisions) != 1 || world.inner.decisions[0].NodeID != "send" || world.inner.decisions[0].DecidedBy != "ana") {
				t.Errorf("expected the decision passed on unchanged, got %+v", world.inner.decisions)
			}
			if len(world.callOrder) == 0 || world.callOrder[0] != "inner" {
				t.Errorf("expected inner to be called first, got order %v", world.callOrder)
			}
		})
	}
}

// T06 (R03, E02-E04, E24, E26-E28; finder E-A01..E-A04): only a non-blank run id with status succeeded or failed,
// with or without an error, runs the post-run step.
func TestMonitoredDeployServiceRunsOnlyAfterFinishedRuns(t *testing.T) {
	someError := errors.New("inner error")
	testCases := []struct {
		name        string
		outcome     deploymodels.RunOutcome
		innerError  error
		expectsStep bool
	}{
		{"succeeded", deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusSucceeded}, nil, true},
		{"failed", postRunFailedOutcome("run-a-01", "runtime_exit_1"), nil, true},
		{"failed with error", postRunFailedOutcome("run-a-01", "runtime_exit_1"), someError, true},
		{"succeeded with error", deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusSucceeded}, someError, true},
		{"canary failed", deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusFailed, Canary: true}, nil, true},
		{"rejected approval ends failed", postRunFailedOutcome("run-a-01", "approval_rejected"), nil, true},
		{"zero outcome with error", deploymodels.RunOutcome{}, someError, false},
		{"skipped", deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusSkipped, Reason: "lock held"}, nil, false},
		{"refused", deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusRefused}, nil, false},
		{"waiting approval", deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusWaitingApproval}, nil, false},
		{"running", deploymodels.RunOutcome{RunID: "run-a-01", Status: deploymodels.RunStatusRunning}, nil, false},
		{"failed with blank run id", deploymodels.RunOutcome{Status: deploymodels.RunStatusFailed}, nil, false},
		{"not a fire time", deploymodels.RunOutcome{}, nil, false},
	}

	for _, method := range postRunBothMethods() {
		for _, testCase := range testCases {
			t.Run(method.name+" "+testCase.name, func(t *testing.T) {
				world := postRunNewDecoratorWorld(t, testCase.outcome, testCase.innerError)

				outcome, err := method.call(world.service)

				if outcome != testCase.outcome || !errors.Is(err, testCase.innerError) {
					t.Errorf("expected the inner result unchanged, got %+v and %v", outcome, err)
				}
				expectedCalls := 0
				if testCase.expectsStep {
					expectedCalls = 1
				}
				if world.monitor.calls != expectedCalls || len(world.notifier.requests) != expectedCalls {
					t.Errorf("expected %d monitor and notifier calls, got %d and %d", expectedCalls, world.monitor.calls, len(world.notifier.requests))
				}
				if testCase.expectsStep && world.notifier.requests[0].Outcome != testCase.outcome {
					t.Errorf("expected the notifier to get the run outcome, got %+v", world.notifier.requests[0].Outcome)
				}
			})
		}
	}
}

// T07 (R04, E23): a cancelled context skips the step with one Info line and leaves the result unchanged.
func TestMonitoredDeployServiceSkipsWhenContextIsCancelled(t *testing.T) {
	failedOutcome := postRunFailedOutcome("run-a-01", "runtime_exit_1")
	world := postRunNewDecoratorWorld(t, failedOutcome, nil)
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()

	outcome, err := world.service.StartRun(cancelledContext, false)

	if outcome != failedOutcome || err != nil {
		t.Errorf("expected the inner result unchanged, got %+v and %v", outcome, err)
	}
	if world.monitor.calls != 0 || len(world.notifier.requests) != 0 {
		t.Errorf("expected no monitor and no notifier call")
	}
	logText := world.logBuffer.String()
	if strings.Count(logText, "post-run monitors skipped: context cancelled") != 1 || !strings.Contains(logText, "level=INFO") {
		t.Errorf("expected exactly one Info skip line, got:\n%s", logText)
	}
}

// T08 (R05, E05, E06; finder E-A08..E-A12): a tripped report is used and not logged as a failure; any other error
// is a Warn with its code, and the report is dropped even when one came with it; the notifier is still called once.
func TestMonitoredDeployServiceUsesTrippedReportAndLogsOtherMonitorErrors(t *testing.T) {
	failedOutcome := postRunFailedOutcome("run-a-01", "unauthorized")
	trippedReport := *postRunReport(monitormodels.MonitorStatusTripped)
	tripped := monitorerrors.NewErrMonitorTripped([]string{monitormodels.MonitorCheckAuth})

	t.Run("tripped report is used and is not a failure", func(t *testing.T) {
		world := postRunNewDecoratorWorld(t, failedOutcome, nil)
		world.monitor.report, world.monitor.err = trippedReport, tripped

		_, _ = world.service.StartRun(context.Background(), false)

		if len(world.notifier.requests) != 1 || world.notifier.requests[0].Report == nil || world.notifier.requests[0].Report.SpecHash != postRunTestSpecHash {
			t.Fatalf("expected one request with the report, got %+v", world.notifier.requests)
		}
		if strings.Contains(world.logBuffer.String(), "level=WARN") || strings.Contains(world.logBuffer.String(), "level=ERROR") {
			t.Errorf("expected nothing logged as a failure, got:\n%s", world.logBuffer.String())
		}
	})

	t.Run("a nil error with a report is the normal path", func(t *testing.T) {
		world := postRunNewDecoratorWorld(t, failedOutcome, nil)
		world.monitor.report = trippedReport

		_, _ = world.service.StartRun(context.Background(), false)

		if len(world.notifier.requests) != 1 || world.notifier.requests[0].Report == nil {
			t.Errorf("expected the report to reach the notifier, got %+v", world.notifier.requests)
		}
	})

	otherErrors := map[string]error{
		"nothing deployed": monitorerrors.NewErrNothingDeployed(""),
		"storage error":    testutil.ErrDiskFull,
		"context error":    context.Canceled,
	}
	for name, monitorError := range otherErrors {
		t.Run("other error: "+name, func(t *testing.T) {
			world := postRunNewDecoratorWorld(t, failedOutcome, nil)
			world.monitor.report, world.monitor.err = trippedReport, monitorError

			_, _ = world.service.StartRun(context.Background(), false)

			if len(world.notifier.requests) != 1 || world.notifier.requests[0].Report != nil {
				t.Fatalf("expected one request with a nil report, got %+v", world.notifier.requests)
			}
			if len(postRunLogLinesWith(world.logBuffer, "level=WARN")) != 1 {
				t.Errorf("expected exactly one Warn line, got:\n%s", world.logBuffer.String())
			}
		})
	}

	t.Run("nothing deployed logs its error code", func(t *testing.T) {
		world := postRunNewDecoratorWorld(t, failedOutcome, nil)
		world.monitor.err = monitorerrors.NewErrNothingDeployed("")

		_, _ = world.service.StartRun(context.Background(), false)

		if !strings.Contains(world.logBuffer.String(), "nothing_deployed") {
			t.Errorf("expected the error code in the Warn line, got:\n%s", world.logBuffer.String())
		}
	})
}

// T09 (R06, R18): a notifier error is a Warn and nothing reaches the caller; one Debug summary line carries the
// run id, the count recorded and whether a report was used.
func TestMonitoredDeployServiceLogsNotifierErrorAndReturnsNothing(t *testing.T) {
	failedOutcome := postRunFailedOutcome("run-a-01", "runtime_exit_1")

	t.Run("notifier error", func(t *testing.T) {
		world := postRunNewDecoratorWorld(t, failedOutcome, nil)
		world.notifier.err = monitorerrors.NewErrSavingNotification(testutil.ErrDiskFull)

		outcome, err := world.service.StartRun(context.Background(), false)

		if outcome != failedOutcome || err != nil {
			t.Errorf("expected the inner result only, got %+v and %v", outcome, err)
		}
		warnLines := postRunLogLinesWith(world.logBuffer, "level=WARN")
		if len(warnLines) != 1 || !strings.Contains(warnLines[0], "notification_save_failed") {
			t.Errorf("expected one Warn line with the error code, got:\n%s", world.logBuffer.String())
		}
	})

	t.Run("debug summary with nothing recorded", func(t *testing.T) {
		world := postRunNewDecoratorWorld(t, failedOutcome, nil)

		_, _ = world.service.StartRun(context.Background(), false)

		debugLines := postRunLogLinesWith(world.logBuffer, "level=DEBUG", "run-a-01")
		if len(debugLines) != 1 {
			t.Fatalf("expected one Debug summary line with the run id, got:\n%s", world.logBuffer.String())
		}
	})

	t.Run("debug summary counts what was recorded", func(t *testing.T) {
		world := postRunNewDecoratorWorld(t, failedOutcome, nil)
		world.monitor.report = *postRunReport(monitormodels.MonitorStatusOK)
		world.notifier.result = monitorservice.FailureNotificationResult{Recorded: []monitormodels.Notification{{Key: "a"}, {Key: "b"}}}

		_, _ = world.service.StartRun(context.Background(), false)

		debugLines := postRunLogLinesWith(world.logBuffer, "level=DEBUG", "run-a-01")
		if len(debugLines) != 1 || !strings.Contains(debugLines[0], "2") || !strings.Contains(debugLines[0], "true") {
			t.Errorf("expected the count 2 and report true in the Debug line, got %v", debugLines)
		}
	})
}

// T20 (R02, R05, R06, R16): the decorator and a real notification service on a memory store: three failed StartRun
// calls write one streak line, outcomes are unchanged, and no run file is written by S81.
func TestMonitoredDeployServiceEndToEndWithRealNotificationService(t *testing.T) {
	harness := postRunNewHarness(t, nil, postRunPolicy(monitormodels.NotificationEventConsecutiveFailures))
	logger, _ := postRunLogger()
	inner := &postRunFakeDeployService{}
	monitor := &postRunFakeMonitorService{err: monitorerrors.NewErrNothingDeployed("")}
	decorated, err := monitorservice.NewMonitoredDeployService(inner, monitor, harness.service, logger)
	if err != nil {
		t.Fatalf("arrange: %v", err)
	}

	for index := 1; index <= 3; index++ {
		failedOutcome := postRunFailedOutcome(postRunRunID(index), "runtime_exit_1")
		inner.outcome = failedOutcome
		postRunAppendIndex(t, harness, postRunIndexEntry(failedOutcome.RunID, deploymodels.RunStatusFailed, postRunStart(index), "runtime_exit_1"))

		outcome, runError := decorated.StartRun(context.Background(), false)

		if outcome != failedOutcome || runError != nil {
			t.Errorf("call %d: expected the inner outcome unchanged, got %+v and %v", index, outcome, runError)
		}
	}

	notifications := postRunListNotifications(t, harness)
	if len(notifications) != 1 || notifications[0].Key != "3_consecutive_failures:"+postRunRunID(1) {
		t.Fatalf("expected one streak line keyed by the first run, got %+v", notifications)
	}
	if monitor.calls != 3 {
		t.Errorf("expected the monitor called once per run, got %d", monitor.calls)
	}
	for _, untouchedFile := range []string{"deploy/deployment.json"} {
		if exists, _ := harness.memoryStore.FileExists(untouchedFile); exists {
			t.Errorf("expected %s untouched", untouchedFile)
		}
	}
}
