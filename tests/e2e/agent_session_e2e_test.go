//go:build e2e

package e2e

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// fakeOpenRouterChat answers the first chat call with reasoning and a project_status tool call, and every later
// call with a short text answer. It records each request body. It runs on loopback only, so no network is used.
type fakeOpenRouterChat struct {
	mutex          sync.Mutex
	requestBodies  []string
	authorizations []string
}

func (server *fakeOpenRouterChat) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, _ := io.ReadAll(request.Body)
	server.mutex.Lock()
	server.requestBodies = append(server.requestBodies, string(body))
	server.authorizations = append(server.authorizations, request.Header.Get("Authorization"))
	callNumber := len(server.requestBodies)
	server.mutex.Unlock()

	writer.Header().Set("Content-Type", "text/event-stream")
	events := []string{
		`data: {"choices":[{"delta":{"content":"No project yet. Tell me the goal."},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"cost":0.001}}`,
	}
	if callNumber == 1 {
		events = []string{
			`data: {"choices":[{"delta":{"reasoning":"First I check the project."}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"project_status","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`,
		}
	}
	for _, event := range append(events, "data: [DONE]") {
		_, _ = io.WriteString(writer, event+"\n\n")
	}
}

// ADR 0009: `forge -p` runs one agent turn: the model's reasoning, its tool call, the tool's result and its answer
// are printed, and the tool result reaches the next model call.
func TestForgePrintModeRunsOneAgentTurnAgainstOpenRouter(t *testing.T) {
	workingDirectory := t.TempDir()
	saveE2EOpenRouterKey(t, workingDirectory)
	fakeServer := &fakeOpenRouterChat{}
	httpServer := httptest.NewServer(fakeServer)
	defer httpServer.Close()

	standardOutput, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory,
		forgeEnvironment(workingDirectory, "FORGE_CORE=scripted", "FORGE_AGENT_API_BASE_URL="+httpServer.URL+"/api"),
		"-p", "email me a daily digest")

	if exitCode != 0 {
		t.Fatalf("exit = %d, stderr = %q", exitCode, errorOutput)
	}
	for _, want := range []string{"First I check the project.", "Project status", "project_exists", "No project yet."} {
		if !strings.Contains(standardOutput, want) {
			t.Fatalf("stdout = %q, want %q in it", standardOutput, want)
		}
	}
	if len(fakeServer.requestBodies) != 2 || !strings.Contains(fakeServer.requestBodies[1], `"tool_call_id":"call_1"`) {
		t.Fatalf("requests = %v, want a second call carrying the tool result", fakeServer.requestBodies)
	}
	if !strings.HasPrefix(fakeServer.authorizations[0], "Bearer ") || !strings.Contains(fakeServer.requestBodies[0], `"model":"deepseek/deepseek-v4.1-flash"`) {
		t.Fatalf("first request auth = %q, body = %q", fakeServer.authorizations[0], fakeServer.requestBodies[0])
	}
}

// D1695: the agent thinks with the model `forge login` saved next to the key; FORGE_AGENT_MODEL still overrides it.
func TestForgePrintModeUsesTheModelSavedByLogin(t *testing.T) {
	testCases := []struct {
		name          string
		environment   []string
		expectedModel string
	}{
		{name: "saved model", environment: nil, expectedModel: "deepseek/deepseek-r1"},
		{name: "environment overrides it", environment: []string{"FORGE_AGENT_MODEL=openai/gpt-5"}, expectedModel: "openai/gpt-5"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			workingDirectory := t.TempDir()
			credentials := testutil.LoggedInCredentials()
			credentials.Model = "deepseek/deepseek-r1"
			credentialsStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
			if err := sharedrepositories.NewCredentialsRepository(credentialsStore).SaveCredentials(credentials); err != nil {
				t.Fatal(err)
			}
			fakeServer := &fakeOpenRouterChat{}
			httpServer := httptest.NewServer(fakeServer)
			defer httpServer.Close()
			environment := append([]string{"FORGE_CORE=scripted", "FORGE_AGENT_API_BASE_URL=" + httpServer.URL + "/api"}, testCase.environment...)

			_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory,
				forgeEnvironment(workingDirectory, environment...), "-p", "email me a daily digest")

			if exitCode != 0 || len(fakeServer.requestBodies) == 0 {
				t.Fatalf("exit = %d, stderr = %q, requests = %d", exitCode, errorOutput, len(fakeServer.requestBodies))
			}
			if !strings.Contains(fakeServer.requestBodies[0], `"model":"`+testCase.expectedModel+`"`) {
				t.Errorf("first request = %q, want model %s", fakeServer.requestBodies[0], testCase.expectedModel)
			}
		})
	}
}

// ADR 0009: without a saved key, `forge -p` stops before any model call and tells the user to run forge login.
func TestForgePrintModeWithoutLoginStopsBeforeCallingTheModel(t *testing.T) {
	workingDirectory := t.TempDir()
	fakeServer := &fakeOpenRouterChat{}
	httpServer := httptest.NewServer(fakeServer)
	defer httpServer.Close()

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory,
		forgeEnvironment(workingDirectory, "FORGE_AGENT_API_BASE_URL="+httpServer.URL+"/api"),
		"-p", "email me a daily digest")

	if exitCode == 0 || !strings.Contains(errorOutput, "forge login") || len(fakeServer.requestBodies) != 0 {
		t.Fatalf("exit = %d, stderr = %q, model calls = %d", exitCode, errorOutput, len(fakeServer.requestBodies))
	}
}

// ADR 0009: the help shows only forge and forge login. The phase commands are not registered for a user, so
// running one by hand exits 2 instead of invoking a phase.
func TestForgeHelpShowsOnlyTheAgentAndLogin(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)

	standardOutput, _, exitCode := runForgeAsUser(t, workingDirectory, environment, "--help")
	_, versionErrors, versionExitCode := runForgeAsUser(t, workingDirectory, environment, "version")

	commandList := standardOutput[strings.Index(standardOutput, "Available Commands:"):strings.Index(standardOutput, "Flags:")]
	if exitCode != 0 || !strings.Contains(commandList, "login") || strings.Contains(commandList, "intake") || strings.Contains(commandList, "simulate") {
		t.Fatalf("exit = %d, command list = %q", exitCode, commandList)
	}
	if versionExitCode != 2 || !strings.Contains(versionErrors, "unknown command") {
		t.Fatalf("user `forge version` exit = %d, stderr = %q; want exit 2 with an unknown command", versionExitCode, versionErrors)
	}
}

// The user-facing CLI has no phase or scripting command: typing one is an unknown command (exit 2) and starts no
// work. The same capabilities stay inside the agent session and the phase services.
func TestUserCannotRunPhaseOrScriptingCommands(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory)

	commands := [][]string{
		{"intake", "post to X"}, {"research"}, {"design"}, {"build"}, {"verify"}, {"simulate"},
		{"new", "post to X"}, {"resume"}, {"exec", "--json", "post to X"}, {"bench", "run"},
		{"deploy"}, {"runs"}, {"monitor"}, {"status"}, {"lint"},
	}
	for _, arguments := range commands {
		standardOutput, errorOutput, exitCode := runForgeAsUser(t, workingDirectory, environment, arguments...)
		if exitCode != 2 || standardOutput != "" {
			t.Errorf("forge %v: expected exit 2 and no stdout, got %d, stdout %q, stderr %q", arguments, exitCode, standardOutput, errorOutput)
			continue
		}
		if !strings.Contains(errorOutput, "unknown command") && !strings.Contains(errorOutput, "unknown flag") {
			t.Errorf("forge %v: expected an unknown command or flag error, got %q", arguments, errorOutput)
		}
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge")); !os.IsNotExist(err) {
		t.Errorf("expected no project folder created by a refused command, got %v", err)
	}
}
