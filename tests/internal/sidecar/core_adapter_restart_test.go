package sidecar_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	sidecar "harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// realProcessStarter starts the fake sidecar as a real process and counts the starts.
type realProcessStarter struct {
	spec       types.ProcessSpec
	startCount int
}

func (starter *realProcessStarter) Language() string { return starter.spec.Language }

func (starter *realProcessStarter) StartSidecar(ctx context.Context, handlers types.Handlers) (types.Client, error) {
	starter.startCount++
	return sidecar.Start(ctx, starter.spec, handlers)
}

// droppingSink takes every event and keeps none.
type droppingSink struct{}

func (droppingSink) Emit(types.Event) error { return nil }

// runRealSidecar makes one agent run with the prompt.
func runRealSidecar(t *testing.T, adapter types.CoreAdapter, prompt string) (types.AgentRunResult, error) {
	t.Helper()
	return adapter.Run(context.Background(), types.AgentRunRequest{
		RunID: "run-1", ProfileName: sharedmodels.ProfileBuilder, Prompt: prompt, Model: "m", WorkingDirectory: t.TempDir(),
	}, droppingSink{})
}

// RE-6 / PR-2 with real processes, for both host languages: the run of the crash fails with the host's last words,
// the next run works in a new process, and no process is left.
func TestCoreAdapterReplacesACrashedProcess(t *testing.T) {
	for _, language := range []string{sidecar.LanguageTypeScript, sidecar.LanguagePython} {
		t.Run(language, func(t *testing.T) {
			pidFilePath := newPIDFilePath(t)
			spec := newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath,
				fakeHelloResultEnvName+`={"protocol_version":1,"language":"`+language+`","sdk_version":"1","capabilities":["agent.run","agent.abort"]}`)
			spec.Language = language
			starter := &realProcessStarter{spec: spec}
			adapter := coreadapters.NewSidecarCoreAdapter(starter, nil)

			_, crashError := runRealSidecar(t, adapter, fakeCrashPrompt)
			requireProcessGone(t, pidFilePath)
			result, secondError := runRealSidecar(t, adapter, "work")
			_, thirdError := runRealSidecar(t, adapter, "work")
			closeError := adapter.Close(context.Background())

			var crashedError *sharederrors.ErrSidecarCrashed
			if !errors.As(crashError, &crashedError) || !strings.Contains(crashError.Error(), fakeCrashReason) {
				t.Errorf("expected the crash with its reason, got %v", crashError)
			}
			if secondError != nil || thirdError != nil || result.SessionID != "sess-1" {
				t.Errorf("expected the later runs to work, got %+v, %v / %v", result, secondError, thirdError)
			}
			if starter.startCount != 2 {
				t.Errorf("expected two starts, got %d", starter.startCount)
			}
			if closeError != nil {
				t.Errorf("expected Close to work, got %v", closeError)
			}
			requireProcessGone(t, pidFilePath)
		})
	}
}

// RE-6 / PR-2: the core judge has no process of its own. It asks the shared core, so it also works again after a crash.
func TestCoreJudgeWorksAgainAfterACrash(t *testing.T) {
	spec := newFakeProcessSpec(t, fakeHelloResultEnvName+`={"protocol_version":1,"language":"python","sdk_version":"1","capabilities":["agent.run","agent.abort"]}`)
	spec.Language = sidecar.LanguagePython
	adapter := coreadapters.NewSidecarCoreAdapter(&realProcessStarter{spec: spec}, nil)
	profile := sharedmodels.AgentProfile{Name: sharedmodels.ProfileJudge, Model: "m"}
	judge := judgeadapters.NewCoreJudgeAdapter(adapter, profile, droppingSink{})
	request := types.JudgeRequest{RunID: "judge-1", RubricText: fakeCrashPrompt, MaterialsJSON: json.RawMessage(`{}`), OutputSchemaJSON: json.RawMessage(`{}`)}

	_, crashError := judge.Judge(context.Background(), request)
	request.RubricText = "score it"
	result, secondError := judge.Judge(context.Background(), request)
	closeError := adapter.Close(context.Background())

	var crashedError *sharederrors.ErrSidecarCrashed
	if !errors.As(crashError, &crashedError) {
		t.Errorf("expected the first verdict to fail with the crash, got %v", crashError)
	}
	if secondError != nil || string(result.VerdictJSON) != `{"score":2}` {
		t.Errorf("expected the second verdict, got %s, %v", result.VerdictJSON, secondError)
	}
	if closeError != nil {
		t.Errorf("expected Close to work, got %v", closeError)
	}
}

// RE-6 / PR-2: a host that dies at every start fails each call once with its reason, and leaves no process.
func TestCoreAdapterFailsEachCallWhenTheHostDiesAtEveryStart(t *testing.T) {
	pidFilePath := newPIDFilePath(t)
	starter := &realProcessStarter{spec: newFakeProcessSpec(t, fakePIDFileEnvName+"="+pidFilePath,
		fakeBeforeHelloEnvName+"="+fakeExitOneBeforeHello, fakeStartStderrEnvName+"=no SDK here")}
	adapter := coreadapters.NewSidecarCoreAdapter(starter, nil)

	for call := 1; call <= 3; call++ {
		_, err := runRealSidecar(t, adapter, "work")
		if err == nil || !strings.Contains(err.Error(), "no SDK here") {
			t.Errorf("call %d: expected the reason of the failed start, got %v", call, err)
		}
		if starter.startCount != call {
			t.Errorf("call %d: expected one start for each call, got %d", call, starter.startCount)
		}
		requireProcessGone(t, pidFilePath)
	}
}
