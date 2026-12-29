package shared_test

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// longStructuredAnswer is one complete JSON answer of about 2,000 tokens, over the answer limit.
func longStructuredAnswer() string {
	return `{"text":"` + strings.Repeat("a long answer ", 580) + `"}`
}

// 013 PQ-3: a complete JSON answer over the limit is paid for once and returned as it is, whatever the role is.
// One log line names the role and the size.
func TestRunModelCallReturnsALongStructuredAnswerAsItIs(t *testing.T) {
	longAnswer := longStructuredAnswer()
	roles := []string{types.ModelRoleBuildNode, types.ModelRoleFixLoop, types.ModelRoleEvalSet, types.ModelRoleResearchFacet, types.ModelRoleDesign}
	for _, role := range roles {
		t.Run(role, func(t *testing.T) {
			core := &attemptsCore{attempts: []scriptedAttempt{{usage: firstAttemptUsage, structured: longAnswer}, {usage: secondAttemptUsage, structured: `{"text":"short"}`}}}
			sink := &testutil.RecordingEventSink{}
			var logBuffer bytes.Buffer

			result, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-1", Model: "m", TokenBudget: 200000},
				role, "", sink, testutil.FixedClock(), nil, slog.New(slog.NewTextHandler(&logBuffer, nil)))

			requireNoError(t, err, "RunModelCall")
			if len(core.requests) != 1 || result.Usage.CostUSD != firstAttemptUsage.CostUSD {
				t.Errorf("expected one paid call, got %d calls and $%.2f", len(core.requests), result.Usage.CostUSD)
			}
			if string(result.StructuredOutputJSON) != longAnswer || len(result.AnswerParts) != 0 {
				t.Errorf("expected the whole first answer and no parts, got %d of %d bytes and %d parts", len(result.StructuredOutputJSON), len(longAnswer), len(result.AnswerParts))
			}
			if modelCalls := modelCallRunIDsOf(sink); len(modelCalls) != 1 {
				t.Errorf("expected one model_call event, got %d", len(modelCalls))
			}
			logText := logBuffer.String()
			if strings.Count(logText, "\n") != 1 || !strings.Contains(logText, "role="+role) || !strings.Contains(logText, "tokens=2033") {
				t.Errorf("expected one log line with the role and the size, got %q", logText)
			}
		})
	}
}

// 013 PQ-3: a JSON answer within the limit writes no log line about its length.
func TestRunModelCallDoesNotLogAStructuredAnswerWithinTheLimit(t *testing.T) {
	core := &attemptsCore{attempts: []scriptedAttempt{{usage: firstAttemptUsage, structured: `{"text":"short"}`}}}
	var logBuffer bytes.Buffer

	_, err := shared.RunModelCall(context.Background(), core, types.AgentRunRequest{RunID: "run-1", Model: "m"},
		types.ModelRoleBuildNode, "", &testutil.RecordingEventSink{}, testutil.FixedClock(), nil, slog.New(slog.NewTextHandler(&logBuffer, nil)))

	requireNoError(t, err, "RunModelCall")
	if logBuffer.Len() != 0 {
		t.Errorf("expected no log line, got %q", logBuffer.String())
	}
}
