package intake_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// S08-018: every interviewer call sends one model_call with its role, model and tokens, also when the call fails.
func TestRunIntakeSendsOneModelCallForEveryInterviewerCall(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.core.script(intakeTestTaskPropose, intakeCoreReply{err: errors.New("the core is down")})

	_, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	allCalls, _ := testutil.SplitModelCalls(t, harness.sink.Events)
	modelCalls := []types.ModelCallData{}
	for _, call := range allCalls {
		if call.Role == types.ModelRoleInterviewer {
			modelCalls = append(modelCalls, call)
		}
	}
	if len(allCalls) != len(harness.core.requests) || len(modelCalls) != 2 {
		t.Fatalf("expected one model_call for each call, got %d events, %d requests, %d interviewer calls", len(allCalls), len(harness.core.requests), len(modelCalls))
	}
	failed, worked := modelCalls[0], modelCalls[1]
	if failed.Role != types.ModelRoleInterviewer || failed.Result != eventadapters.ModelCallResultError || failed.Model == "" {
		t.Errorf("expected the failed call with its role and the asked model, got %+v", failed)
	}
	if worked.Role != types.ModelRoleInterviewer || worked.Provider != eventadapters.ModelProviderCore || worked.Result != eventadapters.ModelCallResultOK ||
		worked.Model != intakeTestProfileModel || worked.InputTokens != 100 || worked.OutputTokens != 50 {
		t.Errorf("expected an ok call with 100 and 50 tokens, got %+v", worked)
	}
}

// S08-018: a call that the user cancelled is in the log too.
func TestRunIntakeSendsTheModelCallOfACancelledCall(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	harness.core.cancelOnTask = intakeTestTaskPropose
	harness.core.cancelFunction = cancel

	_, err := harness.service.RunIntake(ctx, intakeTestRequest(), harness.prompter)

	if err == nil {
		t.Fatal("expected the cancel to end the interview")
	}
	allCalls, _ := testutil.SplitModelCalls(t, harness.sink.Events)
	interviewerCalls := []types.ModelCallData{}
	for _, call := range allCalls {
		if call.Role == types.ModelRoleInterviewer {
			interviewerCalls = append(interviewerCalls, call)
		}
	}
	if len(interviewerCalls) != 1 || interviewerCalls[0].Provider != eventadapters.ModelProviderCore || interviewerCalls[0].Result != eventadapters.ModelCallResultError {
		t.Fatalf("expected one failed interviewer model_call, got %+v", interviewerCalls)
	}
}
