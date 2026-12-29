//go:build e2e

package e2e

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// scriptedOpenRouterChat answers chat calls from a fixed list of model answers, in order, and records each request
// body. An answer with a tool name calls that tool; an answer without one is text and ends the turn. It runs on
// loopback only, so no network is used.
type scriptedOpenRouterChat struct {
	mutex         sync.Mutex
	answers       []scriptedChatAnswer
	requestBodies []string
}

// scriptedChatAnswer is one model answer: a tool call (toolName and arguments) or text.
type scriptedChatAnswer struct {
	toolName  string
	arguments string
	text      string
}

func (server *scriptedOpenRouterChat) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	server.mutex.Lock()
	server.requestBodies = append(server.requestBodies, string(body))
	callNumber := len(server.requestBodies)
	server.mutex.Unlock()

	answer := scriptedChatAnswer{text: "done"}
	if callNumber <= len(server.answers) {
		answer = server.answers[callNumber-1]
	}
	writer.Header().Set("Content-Type", "text/event-stream")
	event, err := scriptedChatEvent(callNumber, answer)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusInternalServerError)
		return
	}
	_, _ = io.WriteString(writer, "data: "+event+"\n\n")
	_, _ = io.WriteString(writer, "data: [DONE]\n\n")
}

// scriptedChatEvent encodes one answer as a streamed chat chunk.
func scriptedChatEvent(callNumber int, answer scriptedChatAnswer) (string, error) {
	delta := map[string]any{"content": answer.text}
	finishReason := "stop"
	if answer.toolName != "" {
		toolCall := map[string]any{"index": 0, "id": "call_" + strconv.Itoa(callNumber), "type": "function",
			"function": map[string]any{"name": answer.toolName, "arguments": answer.arguments}}
		delta = map[string]any{"tool_calls": []any{toolCall}}
		finishReason = "tool_calls"
	}
	chunk := map[string]any{
		"choices": []any{map[string]any{"delta": delta, "finish_reason": finishReason}},
		"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "cost": 0.001},
	}
	encoded, err := json.Marshal(chunk)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

// lastToolResultOf returns the content of the last tool message in a recorded chat request body.
func lastToolResultOf(t *testing.T, requestBody string) string {
	t.Helper()

	var request struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(requestBody), &request); err != nil {
		t.Fatalf("could not decode the chat request: %v", err)
	}
	lastToolResult := ""
	for _, message := range request.Messages {
		if message.Role == "tool" {
			lastToolResult = message.Content
		}
	}
	return lastToolResult
}

// 009 S03 T13 (R18, R19): a replay of 2026-12-13. The judge always fails and the agent calls run_research three
// times, the last with from_scratch. The researchers run once (each facet entry may be used once), every claim is
// kept as unverified with judge_error, the second result gives the judge advice, and the third call is refused
// before any confirm question is asked.
func TestAgentDoesNotLoopResearchWhenTheJudgeFails(t *testing.T) {
	workingDirectory := t.TempDir()
	fakeServer := &scriptedOpenRouterChat{answers: []scriptedChatAnswer{
		{toolName: "run_research", arguments: `{}`},
		{toolName: "run_research", arguments: `{}`},
		{toolName: "run_research", arguments: `{"from_scratch":true}`},
		{text: "The judge could not check the claims. Please fix the judge."},
	}}
	httpServer := httptest.NewServer(fakeServer)
	defer httpServer.Close()
	script := failSoftResearchScript(t, failSoftJudgeFailureEntry(""))
	environment := waveNineResearchProject(t, workingDirectory, script, "FORGE_AGENT_API_BASE_URL="+httpServer.URL+"/api")
	saveE2EOpenRouterKey(t, workingDirectory)
	// The seeded project holds one verified claim from an earlier run; 2026-12-13 started with none, so remove it.
	if err := os.Remove(filepath.Join(workingDirectory, ".forge", "runs", "current", "work", "research", "claims.jsonl")); err != nil {
		t.Fatalf("could not remove the seeded claims: %v", err)
	}

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "-p", "research my workflow")

	// 013 HE-2: research did not finish, so the run fails although the agent wrote a last answer.
	if exitCode == 0 || !strings.Contains(errorOutput, "the research stage did not finish: run_research") {
		t.Fatalf("expected the exit code of the failed research, got %d\nstdout: %s\nstderr: %s", exitCode, standardOutput, errorOutput)
	}
	if len(fakeServer.requestBodies) != 4 {
		t.Fatalf("expected 4 model calls, got %d\nstdout: %s\nstderr: %s", len(fakeServer.requestBodies), standardOutput, errorOutput)
	}
	secondResult := lastToolResultOf(t, fakeServer.requestBodies[2])
	if !strings.Contains(secondResult, "judge could not check the claims") {
		t.Errorf("expected the second run_research result to give the judge advice, got: %s", secondResult)
	}
	thirdResult := lastToolResultOf(t, fakeServer.requestBodies[3])
	if !strings.HasPrefix(thirdResult, "not run: run_research failed twice") {
		t.Errorf("expected the third run_research call to be refused, got: %s", thirdResult)
	}
	claimLines := failSoftClaimLines(t, workingDirectory)
	if len(claimLines) != len(waveNineFacets) {
		t.Fatalf("expected %d saved claims (facets ran once, nothing wiped), got %d", len(waveNineFacets), len(claimLines))
	}
	for _, line := range claimLines {
		if !strings.Contains(line, `"status":"unverified"`) || !strings.Contains(line, `"unchecked_reason":"judge_error"`) {
			t.Errorf("expected every claim unverified with judge_error: %s", line)
		}
	}
	if strings.Contains(standardOutput+errorOutput, "Forget all research") {
		t.Errorf("expected no from_scratch question to be asked\nstdout: %s\nstderr: %s", standardOutput, errorOutput)
	}
}
