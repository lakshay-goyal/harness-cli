//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// 013 AL-2: the connection breaks while the model thinks. `forge -p` says so, asks again and finishes with exit 0. The
// second request holds nothing of the lost reasoning.
func TestForgePrintModeAsksAgainWhenTheModelIsLostWhileThinking(t *testing.T) {
	workingDirectory := t.TempDir()
	saveE2EOpenRouterKey(t, workingDirectory)
	requestBodies := []string{} // the turn makes one call at a time, so no lock is needed
	httpServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		body, _ := io.ReadAll(request.Body)
		requestBodies = append(requestBodies, string(body))
		if len(requestBodies) == 1 {
			_, _ = io.WriteString(writer, `data: {"choices":[{"delta":{"reasoning":"A lost thought."}}]}`+"\n\n")
			_ = http.NewResponseController(writer).Flush()
			panic(http.ErrAbortHandler) // closes the connection at once
		}
		_, _ = io.WriteString(writer, `data: {"choices":[{"delta":{"reasoning":"A new thought."}}]}`+"\n\n"+
			`data: {"choices":[{"delta":{"content":"Tell me the goal."},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	}))
	defer httpServer.Close()

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory,
		forgeEnvironment(workingDirectory, "FORGE_CORE=scripted", "FORGE_AGENT_API_BASE_URL="+httpServer.URL+"/api"), "-p", "hello")

	want := "A lost thought.\nThe connection to the model was lost while it was thinking. Forge asks again in 1 s.\n✻ Thinking…\nA new thought.\n⏺ Tell me the goal.\n"
	if exitCode != 0 || !strings.Contains(standardOutput, want) {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q; want %q in it", exitCode, standardOutput, errorOutput, want)
	}
	if len(requestBodies) != 2 || requestBodies[0] != requestBodies[1] {
		t.Errorf("requests = %q, want the same request twice", requestBodies)
	}
}
