package shared_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice30Round2Core counts its runs and answers each one with the same result.
type slice30Round2Core struct {
	runs   int
	result types.AgentRunResult
}

func (core *slice30Round2Core) Run(context.Context, types.AgentRunRequest, types.EventSink) (types.AgentRunResult, error) {
	core.runs++
	return core.result, nil
}

func (core *slice30Round2Core) Fork(context.Context, string) (string, error) { return "", nil }

// Round 2 major: SplitAnswer never cuts a long JSON answer in the middle.
func TestSlice30Round2SplitAnswerDoesNotCutJSON(t *testing.T) {
	text := `{"text":"` + strings.Repeat("x", 7000) + `"}`
	parts := shared.SplitAnswer(text)
	if len(parts) != 1 || parts[0] != text {
		t.Fatalf("structured JSON must stay whole, got %d parts", len(parts))
	}
}

// Round 2 major: a too-long plain answer is actually split into result.AnswerParts, not only logged.
func TestSlice30Round2RunModelCallSplitsPlainAnswerIntoParts(t *testing.T) {
	text := strings.Repeat("line of answer text\n", 1200)
	core := &slice30Round2Core{result: types.AgentRunResult{FinalText: text, StopReason: coreadapters.StopReasonCompleted}}
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, nil))
	result, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-part", Model: "m"}, "design", "", &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, logger)
	if err != nil {
		t.Fatalf("RunModelCall: %v", err)
	}
	if core.runs != 1 {
		t.Errorf("plain answer split must not retry, got %d calls", core.runs)
	}
	if len(result.AnswerParts) < 2 || strings.Join(result.AnswerParts, "") != text {
		t.Errorf("AnswerParts = %d parts (joined equal %v), want split parts", len(result.AnswerParts), strings.Join(result.AnswerParts, "") == text)
	}
	if !strings.Contains(logBuffer.String(), "split into parts") {
		t.Errorf("expected split log, got %q", logBuffer.String())
	}
}

// Round 2 minor: intake task rules block drops whole and is logged.
func TestSlice30Round2DropTaskRulesPlainBlock(t *testing.T) {
	prompt := `<rules name="task_rules">` + strings.Repeat("rule ", 2000) + `</rules>` + "\n" + strings.Repeat("fixed ", 40)
	fit := shared.DropNamedPromptBlocks(50, prompt, []string{"task_rules"}, testutil.DiscardLogger())
	if len(fit.Dropped) != 1 || fit.Dropped[0] != "task_rules" {
		t.Errorf("dropped = %v, want task_rules", fit.Dropped)
	}
	if strings.Contains(fit.Text, "rule rule") {
		t.Errorf("task_rules block was not removed whole: %q", fit.Text)
	}
}
