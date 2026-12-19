//go:build e2e

package e2e

import (
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// T11: with the scripted model, web actions, refusals and a tool_limit event are in events.jsonl.
func TestScriptedModelToolLimitsWriteWebActionsRefusalsAndToolLimitEvent(t *testing.T) {
	workingDirectory := t.TempDir()

	bestPractice := waveNineFacetEntry("best_practice", []string{waveNineSourceQuote}, 0)
	bestPractice["tool_calls"] = []any{
		map[string]any{"id": "w1", "tool": "read_page", "input": map[string]any{"url": "https://example.com/a"}, "result": "How experts run this process by hand: cadence"},
		map[string]any{"id": "w2", "tool": "read_page", "input": map[string]any{"url": "https://example.com/b"}, "result": "Sequencing and follow-up timing for experts"},
		map[string]any{"id": "w3", "tool": "WebSearch", "input": map[string]any{"query": "crewai tokens limit"}, "result": "never run"},
		map[string]any{"id": "w4", "tool": "read_page", "input": map[string]any{"url": "https://example.com/a"}, "result": "never run"},
	}
	platform := waveNineFacetEntry("platform", []string{waveNineSourceQuote}, 0)
	platform["tool_calls"] = []any{
		map[string]any{"id": "p1", "tool": "read_page", "input": map[string]any{"url": "https://example.com/platform"}, "result": "API availability and tier for the platform"},
	}
	script := waveNineResearchScript(t, []string{waveNineSourceQuote}, bestPractice, platform)
	environment := waveNineResearchProject(t, workingDirectory, script)
	answersPath := waveNineGapAnswers(t, workingDirectory)

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "research", "--answers", answersPath)
	if exitCode != 0 {
		t.Fatalf("expected exit 0, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}

	events := liveEventsOfPipeline(t, workingDirectory)
	allowed, denied, toolCalls, toolLimits := 0, 0, 0, 0
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypeGateDecision:
			var decision types.GateDecisionData
			liveEventsDecode(t, event, &decision)
			if decision.Decision == "allow" {
				allowed++
			}
			if decision.Decision == "deny" && decision.Reason != "" {
				denied++
			}
		case eventadapters.EventTypeToolCall:
			var call types.ToolCallData
			liveEventsDecode(t, event, &call)
			if call.ToolName == "WebSearch" || call.ToolName == "read_page" {
				toolCalls++
			}
		case eventadapters.EventTypeToolLimit:
			var limit types.ToolLimitData
			liveEventsDecode(t, event, &limit)
			if limit.Role != "researcher" || limit.Tool == "" || limit.Count == 0 || limit.Reason == "" {
				t.Errorf("expected a complete tool_limit event, got %+v", limit)
			}
			toolLimits++
		}
	}
	if allowed == 0 || denied == 0 {
		t.Errorf("expected allowed web actions and refusals, got %d allowed and %d denied", allowed, denied)
	}
	if toolCalls < 2 {
		t.Errorf("expected at least two web actions in the events, got %d", toolCalls)
	}
	if toolLimits == 0 {
		t.Errorf("expected a tool_limit event in events.jsonl")
	}
}
