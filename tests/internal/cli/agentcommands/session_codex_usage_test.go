package agentcommands_test

import (
	"testing"

	"harness_cli/internal/types"
)

// Feature 012 slice 2: the Codex calls of the session's phases show up in /cost, next to the session's own usage.
func TestSessionUsageCountsCodexCalls(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Route(types.CodexCallMessage{Tokens: 1200})
	model.Route(types.CodexCallMessage{Tokens: 800})
	model.Route(types.ModelCallFinishedMessage{Usage: types.SessionUsage{CostUSD: 0.5}})

	usage := model.SessionUsage()

	if usage.CodexCalls != 2 || usage.CodexTokens != 2000 || usage.CostUSD != 0.5 {
		t.Errorf("expected 2 Codex calls, 2000 tokens and $0.50, got %+v", usage)
	}
}
