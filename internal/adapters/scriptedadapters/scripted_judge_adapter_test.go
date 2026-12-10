package scriptedadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/scriptedadapters"
	"harness_cli/internal/apperrors/sharederrors"
)

// loadJudge builds a scripted judge and stops the test when the script does not load.
func loadJudge(t *testing.T, scriptPath string) judgeadapters.JudgeAdapter {
	t.Helper()
	judge, err := scriptedadapters.NewScriptedJudgeAdapter(scriptPath)
	if err != nil {
		t.Fatalf("expected the script %s to load, got %v", scriptPath, err)
	}
	return judge
}

// T17 (R14): the scripted judge replays a verdict, reports unmatched and failure entries, and honours a cancelled context.
func TestScriptedJudgeReplaysMatchesAndFailures(t *testing.T) {
	scriptPath := fixturePath("judge_only.json")

	t.Run("a matching entry returns its verdict", func(t *testing.T) {
		judge := loadJudge(t, scriptPath)

		result, err := judge.Judge(context.Background(), judgeadapters.JudgeRequest{RunID: "run-1", RubricText: "Score faithfulness 0-1", MaterialsJSON: json.RawMessage(`{"claims":[]}`)})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if compactJSON(t, result.VerdictJSON) != `{"pass":true,"score":0.9}` {
			t.Errorf("expected the scripted verdict, got %s", result.VerdictJSON)
		}
		if result.ModelFamily != "gpt" || result.FellBack || result.Usage.Model != "gpt-5" || result.Usage.CostUSD != 0.004 {
			t.Errorf("unexpected result: %+v", result)
		}
	})

	t.Run("no matching entry is unmatched with exit 9", func(t *testing.T) {
		judge := loadJudge(t, scriptPath)

		_, err := judge.Judge(context.Background(), judgeadapters.JudgeRequest{RunID: "run-1", RubricText: "Score style"})

		var unmatchedError *sharederrors.ErrScriptedCallUnmatched
		if !errors.As(err, &unmatchedError) {
			t.Fatalf("expected ErrScriptedCallUnmatched, got %v", err)
		}
		if unmatchedError.Kind != "judge" || unmatchedError.Path != scriptPath {
			t.Errorf("unexpected error fields: %+v", unmatchedError)
		}
		expectedMessage := `scripted judge has no entry for rubric "Score style" (script ` + scriptPath + `)`
		if err.Error() != expectedMessage {
			t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected exit code 9, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("a failure entry returns ErrCoreUpstream", func(t *testing.T) {
		judge := loadJudge(t, scriptPath)

		_, err := judge.Judge(context.Background(), judgeadapters.JudgeRequest{RunID: "run-1", RubricText: "Score completeness"})

		var upstreamError *sharederrors.ErrCoreUpstream
		if !errors.As(err, &upstreamError) {
			t.Fatalf("expected ErrCoreUpstream, got %v", err)
		}
		if upstreamError.Message != "judge overloaded" {
			t.Errorf("expected the failure message, got %q", upstreamError.Message)
		}
	})

	t.Run("a cancelled context returns the context error", func(t *testing.T) {
		judge := loadJudge(t, scriptPath)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := judge.Judge(ctx, judgeadapters.JudgeRequest{RunID: "run-1", RubricText: "Score faithfulness"})

		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected context.Canceled, got %v", err)
		}
	})

	t.Run("a used-up max_uses entry passes to the next match", func(t *testing.T) {
		judge := loadJudge(t, writeScriptFile(t, scriptWithJudgeEntries(
			`{"rubric_contains":"","materials_contains":"","max_uses":1,"result":{"verdict":{"pass":true},"model_family":"first"}}`,
			`{"rubric_contains":"","materials_contains":"","result":{"verdict":{"pass":false},"model_family":"second"}}`,
		)))

		firstResult, firstError := judge.Judge(context.Background(), judgeadapters.JudgeRequest{RubricText: "any"})
		secondResult, secondError := judge.Judge(context.Background(), judgeadapters.JudgeRequest{RubricText: "any"})

		if firstError != nil || secondError != nil {
			t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
		}
		if firstResult.ModelFamily != "first" || secondResult.ModelFamily != "second" {
			t.Errorf("expected first then second, got %q then %q", firstResult.ModelFamily, secondResult.ModelFamily)
		}
	})
}

// T45 (R14, edge case E28): materials_contains is a plain substring of the raw materials bytes.
func TestScriptedJudgeMatchesMaterialsAsRawText(t *testing.T) {
	scriptContent := scriptWithJudgeEntries(
		`{"rubric_contains":"","materials_contains":"<a&b>","result":{"verdict":{"pass":true},"model_family":"html"}}`,
		`{"rubric_contains":"","materials_contains":"","result":{"verdict":{"pass":true},"model_family":"fallback"}}`,
	)
	testCases := []struct {
		name                string
		materialsJSON       json.RawMessage
		expectedModelFamily string
	}{
		{name: "raw HTML characters match", materialsJSON: json.RawMessage(`{"note":"<a&b>"}`), expectedModelFamily: "html"},
		{name: "escaped characters are not decoded first", materialsJSON: json.RawMessage(`{"note":"\u003ca\u0026b\u003e"}`), expectedModelFamily: "fallback"},
		{name: "nil materials match only an empty materials_contains", materialsJSON: nil, expectedModelFamily: "fallback"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			judge := loadJudge(t, writeScriptFile(t, scriptContent))

			result, err := judge.Judge(context.Background(), judgeadapters.JudgeRequest{RubricText: "any", MaterialsJSON: testCase.materialsJSON})

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if result.ModelFamily != testCase.expectedModelFamily {
				t.Errorf("expected model family %q, got %q", testCase.expectedModelFamily, result.ModelFamily)
			}
		})
	}
}
