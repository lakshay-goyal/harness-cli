//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// slowOpenRouterChat waits before answering so the silent time reaches 15 seconds.
type slowOpenRouterChat struct {
	delay time.Duration
}

func (server slowOpenRouterChat) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	time.Sleep(server.delay)
	writer.Header().Set("Content-Type", "text/event-stream")
	_, _ = io.WriteString(writer,
		"data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"cost\":0.001}}\n\n"+
			"data: [DONE]\n\n")
}

// T8 (S08-072, S08-077): `forge -p` says what it is working on after 15 silent seconds.
func TestPrintModePrintsAHeartbeatAfterFifteenSilentSeconds(t *testing.T) {
	workingDirectory := t.TempDir()
	saveE2EOpenRouterKey(t, workingDirectory)
	httpServer := httptest.NewServer(slowOpenRouterChat{delay: 16 * time.Second})
	defer httpServer.Close()

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory,
		forgeEnvironment(workingDirectory, "FORGE_AGENT_API_BASE_URL="+httpServer.URL+"/api", "FORGE_CORE=scripted"),
		"-p", "email me a daily digest")

	if exitCode != 0 {
		t.Fatalf("exit = %d, stderr = %q", exitCode, errorOutput)
	}
	if !strings.Contains(standardOutput, "Still working") || !strings.Contains(standardOutput, "15 s") {
		t.Fatalf("stdout = %q, want a heartbeat with 15 s in it", standardOutput)
	}
}
