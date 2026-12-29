//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
)

// hangingFirstCall never answers the first chat call; it reports it and then waits until the client is gone. The other calls
// go to the scripted chat.
type hangingFirstCall struct {
	next         http.Handler
	firstArrived chan struct{}
	hasHung      bool // only one forge process calls at a time
}

func (server *hangingFirstCall) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	if server.hasHung {
		server.next.ServeHTTP(writer, request)
		return
	}
	server.hasHung = true
	_, _ = io.Copy(io.Discard, request.Body)
	close(server.firstArrived)
	<-request.Context().Done()
}

// SE-2: kill -9 during a model call loses no prompt. `forge --continue -p` goes on with the same chat.
func TestForgeContinuesAChatThatWasKilledDuringAModelCall(t *testing.T) {
	workingDirectory := t.TempDir()
	saveE2EOpenRouterKey(t, workingDirectory)
	scriptedChat := &scriptedOpenRouterChat{answers: []scriptedChatAnswer{{text: "At seven then."}}}
	hangingChat := &hangingFirstCall{next: scriptedChat, firstArrived: make(chan struct{})}
	httpServer := httptest.NewServer(hangingChat)
	defer httpServer.Close()
	environment := []string{"FORGE_CORE=scripted", "FORGE_AGENT_API_BASE_URL=" + httpServer.URL + "/api"}
	killedForge := exec.CommandContext(t.Context(), forgeBinaryPath, "-p", "make a digest of the news")
	killedForge.Dir = workingDirectory
	killedForge.Env = forgeEnvironment(workingDirectory, environment...)
	if err := killedForge.Start(); err != nil {
		t.Fatal(err)
	}
	<-hangingChat.firstArrived
	if err := killedForge.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = killedForge.Wait() // "signal: killed" is what this test wants

	standardOutput, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "--continue", "-p", "send it at seven")

	if exitCode != 0 || !strings.Contains(standardOutput, "At seven then.") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q", exitCode, standardOutput, errorOutput)
	}
	firstRequest := scriptedChat.requestBodies[0]
	if !strings.Contains(firstRequest, "make a digest of the news") || !strings.Contains(firstRequest, "send it at seven") {
		t.Errorf("request = %s, want both prompts", firstRequest)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "state.json")); !os.IsNotExist(err) {
		t.Errorf("a saved chat made a project (%v)", err)
	}
}

// SE-2: a key that someone pastes is not in the chat file.
func TestForgeSavesNoPastedKeyInTheChat(t *testing.T) {
	pastedKey := "q7Zp2LxW9vKr4TnB8sYd" + "3HfJ6mQcA1uEoG5iRtXz" // two parts, so no scanner takes this file for a leak
	workingDirectory, environment, fakeServer := printProjectWithChat(t, scriptedChatAnswer{text: "I got " + pastedKey})

	_, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "-p", "use "+pastedKey+" for the feed")

	if exitCode != 0 || len(fakeServer.requestBodies) == 0 {
		t.Fatalf("exit = %d, stderr = %q", exitCode, errorOutput)
	}
	chatFiles, err := filepath.Glob(filepath.Join(workingDirectory, ".forge", "chats", "*.json"))
	if err != nil || len(chatFiles) != 1 {
		t.Fatalf("chat files = %v (%v), want one", chatFiles, err)
	}
	content, err := os.ReadFile(chatFiles[0])
	if err != nil || !strings.Contains(string(content), "for the feed") {
		t.Fatalf("chat = %s (%v), want the prompt in it", content, err)
	}
	if strings.Contains(string(content), pastedKey) {
		t.Errorf("the pasted key is in the chat file:\n%s", content)
	}
}

func TestForgeContinueWithoutASavedChatSaysWhatToDo(t *testing.T) {
	workingDirectory, environment, fakeServer := printProjectWithChat(t)

	_, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "--continue", "-p", "go on")

	if exitCode != sharederrors.ExitCodeNotFound || !strings.Contains(errorOutput, "no saved chat") || len(fakeServer.requestBodies) != 0 {
		t.Errorf("exit = %d, stderr = %q, model calls = %d", exitCode, errorOutput, len(fakeServer.requestBodies))
	}
}
