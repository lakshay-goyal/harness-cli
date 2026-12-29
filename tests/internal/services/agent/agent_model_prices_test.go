package agent_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// fakeSessionModelPrices counts the refreshes of a session and answers err.
type fakeSessionModelPrices struct {
	err       error
	refreshes int
}

func (prices *fakeSessionModelPrices) FindModelPrice(string) (types.ModelListPrice, bool) {
	return types.ModelListPrice{}, false
}

func (prices *fakeSessionModelPrices) ModelNotice(string) string { return "" }

func (prices *fakeSessionModelPrices) RefreshModelPrices(context.Context) error { return nil }

func (prices *fakeSessionModelPrices) RefreshModelPricesIfStale(context.Context) error {
	prices.refreshes++
	return prices.err
}

// T5: a session checks the age of the price list once, on its first turn, and a failed download is only a warning.
func TestRunTurnRefreshesOldModelPricesOnTheFirstTurnOnly(t *testing.T) {
	modelPrices := &fakeSessionModelPrices{err: errors.New("openrouter is down")}
	chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
		{Response: testutil.AssistantText("one")}, {Response: testutil.AssistantText("two")},
	}}
	logOutput := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logOutput, nil))
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), Logger: logger}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	agentService := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: toolbox, Logger: logger, ModelPrices: modelPrices})
	session := agentService.NewSession("claude-opus-5-5")

	for _, prompt := range []string{"first", "second"} {
		if err := agentService.RunTurn(context.Background(), session, prompt, &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
			t.Fatalf("turn %s: %v", prompt, err)
		}
	}

	if modelPrices.refreshes != 1 {
		t.Errorf("expected one refresh in two turns, got %d", modelPrices.refreshes)
	}
	if !strings.Contains(logOutput.String(), "refreshing the model price list failed") {
		t.Errorf("expected a warning, got %q", logOutput.String())
	}
}

// T6: the tokens of a model call without a cost are kept in the session's usage.
func TestRunTurnAddsTokensWithoutAPriceToTheSessionUsage(t *testing.T) {
	answer := testutil.AssistantText("done")
	answer.Usage = types.ChatUsage{PromptTokens: 100, CompletionTokens: 20, UnknownCostTokens: 120}
	agentService := newTestAgent(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: answer}}}, t.TempDir())
	session := agentService.NewSession("claude-opus-5-5")

	err := agentService.RunTurn(context.Background(), session, "hi", &testutil.FakeQuestionPrompter{}, &recordingObserver{})

	if err != nil || session.Usage.UnknownCostTokens != 120 || session.Usage.CostUSD != 0 {
		t.Errorf("expected 120 tokens without a price, got %+v (%v)", session.Usage, err)
	}
}

// F04: a call with an unknown cost and no counted token still marks the session's usage as unknown, and the mark stays
// when a later call has a known cost.
func TestRunTurnKeepsTheUnknownCostMarkOfACallWithoutTokens(t *testing.T) {
	unknownCall := testutil.AssistantText("done")
	unknownCall.Usage = types.ChatUsage{CostIsUnknown: true}
	knownCall := testutil.AssistantText("again")
	knownCall.Usage = types.ChatUsage{PromptTokens: 10, CompletionTokens: 5, CostUSD: 0.01}
	agentService := newTestAgent(&testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{{Response: unknownCall}, {Response: knownCall}}}, t.TempDir())
	session := agentService.NewSession("claude-opus-5-5")

	for _, prompt := range []string{"first", "second"} {
		if err := agentService.RunTurn(context.Background(), session, prompt, &testutil.FakeQuestionPrompter{}, &recordingObserver{}); err != nil {
			t.Fatalf("turn %s: %v", prompt, err)
		}
	}

	if !session.Usage.HasUnknownCost || session.Usage.CostUSD != 0.01 {
		t.Errorf("expected the unknown mark with the known $0.01, got %+v", session.Usage)
	}
}
