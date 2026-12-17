package judgeadapters_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/testutil"
)

// T9: the core judge prompt starts with the task card and passes the fixed thinking level to the core.
func TestCoreJudgePromptStartsWithTaskCardAndSendsThinkingLevel(t *testing.T) {
	core := &codexJudgeFakeCoreAdapter{Result: codexJudgeCompletedResult(`{"score":2}`)}
	request := codexJudgeValidRequest()
	card := "TASK: review_design: judge the spec\nFRAMEWORK: python. Do not propose another one.\nTHE USER ASKED FOR:\n  R1 \"post once\"\nNOT PART OF THIS TASK: rewriting\nOPEN: a missing value\nRETURN: JSON\nTASK: review_design: judge the spec\n"
	request.TaskCard = card
	request.ThinkingLevel = "medium"

	_, err := judgeadapters.NewCoreJudgeAdapter(core, codexJudgeProfile(), &testutil.RecordingEventSink{}).Judge(context.Background(), request)

	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if !strings.HasPrefix(core.Requests[0].Prompt, card) {
		t.Errorf("expected the judge prompt to start with the task card, got %q", core.Requests[0].Prompt[:min(len(core.Requests[0].Prompt), 250)])
	}
	if core.Requests[0].ThinkingLevel != "medium" {
		t.Errorf("expected thinking level medium in the core run, got %q", core.Requests[0].ThinkingLevel)
	}
}
