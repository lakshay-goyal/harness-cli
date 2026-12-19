package adapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"harness_cli/internal/adapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Needs adapters.NewJudgeAdapterFromConfig and ModelCallData (feature 012, slice 2).

// judgeEventsModelCalls decodes the model_call events of a sink.
func judgeEventsModelCalls(t *testing.T, sink *testutil.RecordingEventSink) []types.ModelCallData {
	t.Helper()
	calls := []types.ModelCallData{}
	for _, event := range sink.Events {
		if event.Type != eventadapters.EventTypeModelCall {
			continue
		}
		var data types.ModelCallData
		if err := json.Unmarshal(event.Data, &data); err != nil {
			t.Fatalf("event data is not ModelCallData: %s", event.Data)
		}
		calls = append(calls, data)
	}
	return calls
}

// T3 (S08-018, S08-024): every judge kind that FORGE_JUDGE can name gives exactly one model_call per call.
func TestEveryJudgeKindSendsExactlyOneModelCallPerCall(t *testing.T) {
	testCases := []struct {
		name             string
		config           types.JudgeConfig
		runner           *codexJudgeFakeProcessRunner
		core             *codexJudgeFakeCoreAdapter
		expectedProvider string
	}{
		{"codex", codexJudgeConfigFor("codex", ""), codexJudgeOkRunner(), &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}, "codex"},
		{"core", codexJudgeConfigFor("core", ""), codexJudgeOkRunner(), &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}, "core"},
		{"scripted", codexJudgeConfigFor("scripted", fixturePath("judge_only.json")), codexJudgeOkRunner(), nil, "scripted"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			sink := &testutil.RecordingEventSink{}
			judge, err := adapters.NewJudgeAdapterFromConfig(testCase.config, testCase.runner, coreOrNil(testCase.core), codexJudgeProfile(), sink, testutil.FixedClock())
			if err != nil {
				t.Fatalf("expected the judge, got %v", err)
			}

			_, judgeError := judge.Judge(context.Background(), codexJudgeValidRequest())

			calls := judgeEventsModelCalls(t, sink)
			if judgeError != nil || len(calls) != 1 || len(sink.Events) != 1 {
				t.Fatalf("expected one model_call and no other event, got %+v (%v)", sink.Events, judgeError)
			}
			if calls[0].Provider != testCase.expectedProvider || calls[0].Result != eventadapters.ModelCallResultOK {
				t.Errorf("expected provider %q and result ok, got %+v", testCase.expectedProvider, calls[0])
			}
		})
	}
}

// coreOrNil keeps a nil *fake from becoming a non-nil interface.
func coreOrNil(core *codexJudgeFakeCoreAdapter) types.CoreAdapter {
	if core == nil {
		return nil
	}
	return core
}

// T3: a judge that fails gives one model_call with the result error, for the codex and the core judge.
func TestAFailingJudgeStillSendsOneModelCall(t *testing.T) {
	t.Run("core", func(t *testing.T) {
		core := &codexJudgeFakeCoreAdapter{RunError: errors.New("the core broke")}
		sink := &testutil.RecordingEventSink{}
		judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("core", ""), codexJudgeOkRunner(), core, codexJudgeProfile(), sink, testutil.FixedClock())

		_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

		calls := judgeEventsModelCalls(t, sink)
		if err == nil || len(calls) != 1 || calls[0].Result != eventadapters.ModelCallResultError {
			t.Errorf("expected the error and one model_call with result error, got %v, %+v", err, calls)
		}
	})

	t.Run("codex", func(t *testing.T) {
		runner := &codexJudgeFakeProcessRunner{LookPathResult: "/usr/bin/codex", WriteVerdictFile: false}
		sink := &testutil.RecordingEventSink{}
		judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, nil, codexJudgeProfile(), sink, testutil.FixedClock())

		_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

		calls := judgeEventsModelCalls(t, sink)
		if err == nil || len(calls) != 1 || calls[0].Result != eventadapters.ModelCallResultError || calls[0].Provider != "codex" {
			t.Errorf("expected the error and one codex model_call with result error, got %v, %+v", err, calls)
		}
	})
}

// T3: when codex vanishes at start and the core takes over, both calls are reported: codex with error, then core.
func TestFallbackReportsBothTheCodexCallAndTheCoreCall(t *testing.T) {
	runner := &codexJudgeFakeProcessRunner{LookPathResult: "/usr/bin/codex", RunError: codexJudgeNotFoundError()}
	core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
	sink := &testutil.RecordingEventSink{}
	judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), sink, testutil.FixedClock())

	result, err := judge.Judge(context.Background(), codexJudgeValidRequest())

	if err != nil || !result.FellBack {
		t.Fatalf("expected a fallback answer, got %+v, %v", result, err)
	}
	calls := judgeEventsModelCalls(t, sink)
	if len(calls) != 2 {
		t.Fatalf("expected two model_call events (codex, then core), got %+v", calls)
	}
	if calls[0].Provider != "codex" || calls[0].Result != eventadapters.ModelCallResultError {
		t.Errorf("expected the codex call first, with result error, got %+v", calls[0])
	}
	if calls[1].Provider != "core" || calls[1].Result != eventadapters.ModelCallResultOK || calls[1].Model != "claude-sonnet-5-5" {
		t.Errorf("expected the core call second, ok, got %+v", calls[1])
	}
}

// T3: when codex is not installed at all, it is never called, so only the core call is reported.
func TestFallbackWithoutCodexReportsOnlyTheCoreCall(t *testing.T) {
	runner := &codexJudgeFakeProcessRunner{LookPathError: codexJudgeNotFoundError()}
	core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
	sink := &testutil.RecordingEventSink{}
	judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), sink, testutil.FixedClock())

	_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

	calls := judgeEventsModelCalls(t, sink)
	if err != nil || len(calls) != 1 || calls[0].Provider != "core" {
		t.Errorf("expected one core model_call, got %v, %+v", err, calls)
	}
}

// T3: judges see nothing new: the core request and the codex prompt are the same with and without events.
func TestJudgesBuiltWithEventsSendTheSamePrompts(t *testing.T) {
	request := codexJudgeValidRequest()
	request.Role = "quote_verifier"
	plainCore := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
	eventCore := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
	plainRunner := codexJudgeOkRunner()
	eventRunner := codexJudgeOkRunner()
	plainJudge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("core", ""), plainRunner, plainCore, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
	eventJudge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("core", ""), eventRunner, eventCore, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
	plainCodex, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), plainRunner, nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
	eventCodex, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), eventRunner, nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
	plainRunner.LookPathResult, eventRunner.LookPathResult = "/usr/bin/codex", "/usr/bin/codex"

	_, _ = plainJudge.Judge(context.Background(), codexJudgeValidRequest())
	_, _ = eventJudge.Judge(context.Background(), request)
	_, _ = plainCodex.Judge(context.Background(), codexJudgeValidRequest())
	_, _ = eventCodex.Judge(context.Background(), request)

	if len(plainCore.Requests) != 1 || len(eventCore.Requests) != 1 {
		t.Fatalf("expected one core run each, got %d and %d", len(plainCore.Requests), len(eventCore.Requests))
	}
	plainRequest, eventRequest := plainCore.Requests[0], eventCore.Requests[0]
	plainRequest.WorkingDirectory, eventRequest.WorkingDirectory = "", ""
	if !reflect.DeepEqual(plainRequest, eventRequest) {
		t.Errorf("the core request changed:\n%+v\nvs\n%+v", plainRequest, eventRequest)
	}
	if len(plainRunner.Requests) != 1 || len(eventRunner.Requests) != 1 || !bytes.Equal(plainRunner.Requests[0].Stdin, eventRunner.Requests[0].Stdin) {
		t.Errorf("the codex prompt on stdin changed or codex did not run once each")
	}
}
