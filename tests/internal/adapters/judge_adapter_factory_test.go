package adapters_test

import (
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T01 (R24): every judge error has a message, an exit code, an error code, and Unwrap where it wraps.
func TestJudgeErrorsHaveMessagesExitCodesAndErrorCodes(t *testing.T) {
	cause := errors.New("disk full")
	testCases := []struct {
		name            string
		err             error
		expectedMessage string
		expectedExit    int
		expectedCode    string
		expectedWrapped error
	}{
		{"unavailable", verifyerrors.NewErrJudgeUnavailable("codex", `"codex" was not found on PATH`, cause), `the codex judge is unavailable: "codex" was not found on PATH`, 9, "judge_unavailable", cause},
		{"none available", verifyerrors.NewErrNoJudgeAvailable(`"codex" was not found on PATH`, "the sidecar is unavailable"), `no judge is available: codex: "codex" was not found on PATH; fallback: the sidecar is unavailable`, 9, "no_judge_available", nil},
		{"failed", verifyerrors.NewErrJudgeFailed("codex", 1, "Not logged in"), "the codex judge failed (exit code 1): Not logged in", 9, "judge_failed", nil},
		{"timed out", verifyerrors.NewErrJudgeTimedOut("codex", 10*time.Minute), "the codex judge did not answer within 10m0s", 9, "judge_timed_out", nil},
		{"verdict invalid", verifyerrors.NewErrJudgeVerdictInvalid("core", "stop reason max_turns"), "the core judge gave no usable verdict: stop reason max_turns", 9, "judge_verdict_invalid", nil},
		{"preparing", verifyerrors.NewErrPreparingJudge(cause), "could not prepare the judge folder: disk full", 1, "judge_prepare_failed", cause},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExit {
				t.Errorf("expected exit %d, got %d", testCase.expectedExit, sharederrors.ExitCodeFor(testCase.err))
			}
			errorCoder, isCoder := testCase.err.(types.ErrorCoder)
			if !isCoder || errorCoder.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q", testCase.expectedCode)
			}
			if testCase.expectedWrapped != nil && !errors.Is(testCase.err, testCase.expectedWrapped) {
				t.Errorf("expected the error to wrap its cause")
			}
		})
	}

	t.Run("unavailable keeps exec.ErrNotFound reachable (E54)", func(t *testing.T) {
		err := verifyerrors.NewErrJudgeUnavailable("codex", "missing", &exec.Error{Name: "codex", Err: exec.ErrNotFound})

		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("expected errors.Is to reach exec.ErrNotFound")
		}
	})
}

// codexJudgeNotFoundError is what exec.LookPath returns for a missing program.
func codexJudgeNotFoundError() error {
	return &exec.Error{Name: "codex", Err: exec.ErrNotFound}
}

// codexJudgeConfigFor builds a judge config with the defaults for the other settings.
func codexJudgeConfigFor(judgeName string, scriptPath string) types.JudgeConfig {
	return types.JudgeConfig{Judge: judgeName, CodexCommand: "codex", FallbackModel: "claude-fallback", ScriptPath: scriptPath}
}

// T21 (R20, E46): the factory picks the judge FORGE_JUDGE names, and rejects bad combinations.
func TestNewJudgeAdapterFromConfigPicksTheJudge(t *testing.T) {
	t.Run("codex with codex installed runs codex", func(t *testing.T) {
		runner := codexJudgeOkRunner()
		runner.LookPathResult = "/usr/bin/codex"

		judge, err := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		_, judgeError := judge.Judge(context.Background(), codexJudgeValidRequest())

		if judgeError != nil || len(runner.Requests) != 1 {
			t.Errorf("expected one codex run, got %v, %d", judgeError, len(runner.Requests))
		}
	})

	t.Run("core runs the core judge with FellBack false", func(t *testing.T) {
		core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
		runner := codexJudgeOkRunner()

		judge, err := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("core", ""), runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		result, judgeError := judge.Judge(context.Background(), codexJudgeValidRequest())

		if judgeError != nil || result.FellBack || result.ModelFamily != "anthropic" || len(runner.Requests) != 0 {
			t.Errorf("unexpected: %v, %+v, runner calls %d", judgeError, result, len(runner.Requests))
		}
	})

	t.Run("scripted reads the script file", func(t *testing.T) {
		judge, err := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("scripted", fixturePath("judge_only.json")), codexJudgeOkRunner(), nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		request := codexJudgeValidRequest()
		request.RubricText = "Score faithfulness 0-1"

		result, judgeError := judge.Judge(context.Background(), request)

		if judgeError != nil || compactJSON(t, result.VerdictJSON) != `{"pass":true,"score":0.9}` {
			t.Errorf("expected the scripted verdict, got %v, %s", judgeError, result.VerdictJSON)
		}
	})

	t.Run("scripted with a missing script file is an error, not a panic", func(t *testing.T) {
		_, err := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("scripted", "no/such/script.json"), codexJudgeOkRunner(), nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		if err == nil {
			t.Errorf("expected an error")
		}
	})

	t.Run("an unknown judge names FORGE_JUDGE", func(t *testing.T) {
		_, err := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("gpt", ""), codexJudgeOkRunner(), nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInput) || invalidInput.Field != "FORGE_JUDGE" {
			t.Errorf("expected ErrInvalidInput for FORGE_JUDGE, got %v", err)
		}
	})

	t.Run("core with a nil core names core", func(t *testing.T) {
		_, err := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("core", ""), codexJudgeOkRunner(), nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInput) || invalidInput.Field != "core" {
			t.Errorf("expected ErrInvalidInput for core, got %v", err)
		}
	})

	t.Run("a script path is ignored when the judge is codex", func(t *testing.T) {
		_, err := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", "no/such/script.json"), codexJudgeOkRunner(), nil, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		if err != nil {
			t.Errorf("expected the script path to be ignored, got %v", err)
		}
	})
}

// T22 (R21, E31, E32, E38, E51): codex missing means the core answers with FellBack true and the fallback model.
func TestCodexJudgeFallsBackToCoreWhenCodexIsMissing(t *testing.T) {
	t.Run("LookPath fails: the core answers", func(t *testing.T) {
		runner := &codexJudgeFakeProcessRunner{LookPathError: codexJudgeNotFoundError()}
		core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
		judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		result, err := judge.Judge(context.Background(), codexJudgeValidRequest())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !result.FellBack || result.ModelFamily != "anthropic" || compactJSON(t, result.VerdictJSON) != `{"score":2}` {
			t.Errorf("unexpected result: %+v", result)
		}
		if core.Requests[0].Model != "claude-fallback" || len(runner.Requests) != 0 {
			t.Errorf("expected the fallback model and no codex run, got %q, %d", core.Requests[0].Model, len(runner.Requests))
		}
	})

	t.Run("LookPath finds it but the start fails with not found (race)", func(t *testing.T) {
		runner := &codexJudgeFakeProcessRunner{LookPathResult: "/usr/bin/codex", RunError: codexJudgeNotFoundError()}
		core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
		judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		result, err := judge.Judge(context.Background(), codexJudgeValidRequest())

		if err != nil || !result.FellBack || len(core.Requests) != 1 {
			t.Errorf("expected a fallback, got %v, %+v, %d core runs", err, result, len(core.Requests))
		}
	})

	t.Run("LookPath finds it but the start fails for another reason: no fallback", func(t *testing.T) {
		permissionError := &fs.PathError{Op: "fork/exec", Path: "/usr/bin/codex", Err: fs.ErrPermission}
		runner := &codexJudgeFakeProcessRunner{LookPathResult: "/usr/bin/codex", RunError: permissionError}
		core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
		judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

		var unavailable *verifyerrors.ErrJudgeUnavailable
		if !errors.As(err, &unavailable) {
			t.Fatalf("expected ErrJudgeUnavailable, got %v", err)
		}
		if len(core.Requests) != 0 {
			t.Errorf("expected no core call, got %d", len(core.Requests))
		}
	})

	t.Run("LookPath is asked on every call with the configured command", func(t *testing.T) {
		runner := &codexJudgeFakeProcessRunner{LookPathError: codexJudgeNotFoundError()}
		core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
		judgeConfig := codexJudgeConfigFor("codex", "")
		judgeConfig.CodexCommand = "my-codex"
		judge, _ := adapters.NewJudgeAdapterFromConfig(judgeConfig, runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

		_, _ = judge.Judge(context.Background(), codexJudgeValidRequest())
		_, _ = judge.Judge(context.Background(), codexJudgeValidRequest())

		if strings.Join(runner.LookPathPrograms, ",") != "my-codex,my-codex" {
			t.Errorf("expected two LookPath calls for my-codex, got %v", runner.LookPathPrograms)
		}
	})

	t.Run("codex installed mid-session is used on the next call", func(t *testing.T) {
		runner := codexJudgeOkRunner()
		runner.LookPathError = codexJudgeNotFoundError()
		core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
		judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())
		_, _ = judge.Judge(context.Background(), codexJudgeValidRequest())

		runner.LookPathError = nil
		runner.LookPathResult = "/usr/bin/codex"
		result, err := judge.Judge(context.Background(), codexJudgeValidRequest())

		if err != nil || result.FellBack || result.ModelFamily != "openai" {
			t.Errorf("expected a codex verdict, got %v, %+v", err, result)
		}
	})
}

// T23 (R22, E33-E36, E45): exit 9 only when codex and the core are both missing; other core errors pass through.
func TestNoJudgeAvailableWhenCodexAndCoreAreMissing(t *testing.T) {
	sidecarUnavailable := sharederrors.NewErrSidecarUnavailable("typescript", "node not found", nil)
	testCases := []struct {
		name          string
		core          types.CoreAdapter
		expectNoJudge bool
		expectedError error
	}{
		{name: "nil core", core: nil, expectNoJudge: true},
		{name: "sidecar unavailable", core: &codexJudgeFakeCoreAdapter{RunError: sidecarUnavailable}, expectNoJudge: true},
		{name: "sidecar crashed", core: &codexJudgeFakeCoreAdapter{RunError: sharederrors.NewErrSidecarCrashed("typescript", 1, nil)}},
		{name: "context cancelled", core: &codexJudgeFakeCoreAdapter{RunError: context.Canceled}, expectedError: context.Canceled},
		{name: "bad verdict", core: &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`[1]`)}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := &codexJudgeFakeProcessRunner{LookPathError: codexJudgeNotFoundError()}
			judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, testCase.core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

			result, err := judge.Judge(context.Background(), codexJudgeValidRequest())

			var noJudge *verifyerrors.ErrNoJudgeAvailable
			if errors.As(err, &noJudge) != testCase.expectNoJudge || err == nil {
				t.Fatalf("expected ErrNoJudgeAvailable=%v, got %v", testCase.expectNoJudge, err)
			}
			if testCase.expectNoJudge && (sharederrors.ExitCodeFor(err) != 9 || noJudge.PrimaryReason == "" || (testCase.core != nil && noJudge.FallbackReason == "")) {
				t.Errorf("expected exit 9 naming both reasons, got %+v", noJudge)
			}
			if testCase.expectedError != nil && !errors.Is(err, testCase.expectedError) {
				t.Errorf("expected %v, got %v", testCase.expectedError, err)
			}
			if result.FellBack || len(result.VerdictJSON) != 0 {
				t.Errorf("expected no result on failure, got %+v", result)
			}
		})
	}
}

// T24 (R23, E37): codex found but failing is an infra error, and the core is never called.
func TestInstalledCodexThatFailsDoesNotFallBack(t *testing.T) {
	runner := &codexJudgeFakeProcessRunner{LookPathResult: "/usr/bin/codex"}
	runner.Result.ExitCode = 1
	core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
	judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

	_, err := judge.Judge(context.Background(), codexJudgeValidRequest())

	var failed *verifyerrors.ErrJudgeFailed
	if !errors.As(err, &failed) || len(core.Requests) != 0 {
		t.Errorf("expected ErrJudgeFailed and no core run, got %v, %d", err, len(core.Requests))
	}
}

// judgeFactoryForeignModel is a login model that codex cannot run (feature 009).
const judgeFactoryForeignModel = "deepseek/deepseek-v4.1-flash"

// judgeFactoryRequestWithModel is a valid request that names a model.
func judgeFactoryRequestWithModel(model string) types.JudgeRequest {
	request := codexJudgeValidRequest()
	request.Model = model
	return request
}

// S01 T01 (009 R01, D1709, D1722): codex is never given the caller's model, so a foreign login model cannot break it.
func TestCodexJudgeIsNeverGivenTheRequestedModel(t *testing.T) {
	runner := codexJudgeOkRunner()
	runner.LookPathResult = "/usr/bin/codex"
	core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
	judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

	result, err := judge.Judge(context.Background(), judgeFactoryRequestWithModel(judgeFactoryForeignModel))

	if err != nil || result.FellBack {
		t.Fatalf("expected a codex verdict, got %v, %+v", err, result)
	}
	if len(runner.Requests) != 1 {
		t.Fatalf("expected one codex run, got %d", len(runner.Requests))
	}
	commandLine := strings.Join(runner.Requests[0].Command, " ")
	if strings.Contains(commandLine, "--model") || strings.Contains(commandLine, judgeFactoryForeignModel) {
		t.Errorf("expected no --model and no model id in the codex command, got %q", commandLine)
	}
	if len(core.Requests) != 0 {
		t.Errorf("expected no core run, got %d", len(core.Requests))
	}
}

// S01 T02 (009 R02, E12, E13): when codex is missing, the core judge gets the caller's model unchanged.
func TestCoreFallbackJudgeKeepsTheRequestedModel(t *testing.T) {
	testCases := []struct {
		name   string
		runner *codexJudgeFakeProcessRunner
	}{
		{"codex not on PATH", &codexJudgeFakeProcessRunner{LookPathError: codexJudgeNotFoundError()}},
		{"codex vanished before it started", &codexJudgeFakeProcessRunner{LookPathResult: "/usr/bin/codex", RunError: codexJudgeNotFoundError()}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
			judge, _ := adapters.NewJudgeAdapterFromConfig(codexJudgeConfigFor("codex", ""), testCase.runner, core, codexJudgeProfile(), &testutil.RecordingEventSink{}, testutil.FixedClock())

			result, err := judge.Judge(context.Background(), judgeFactoryRequestWithModel(judgeFactoryForeignModel))

			if err != nil || !result.FellBack {
				t.Fatalf("expected a core verdict that fell back, got %v, %+v", err, result)
			}
			if len(core.Requests) != 1 || core.Requests[0].Model != judgeFactoryForeignModel {
				t.Errorf("expected one core run with model %q, got %+v", judgeFactoryForeignModel, core.Requests)
			}
		})
	}
}
