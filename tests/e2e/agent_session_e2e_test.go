//go:build e2e

package e2e

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/repositories/intakerepositories"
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

// printProjectWithChat returns a folder with a saved key and the environment of a chat model that gives these answers.
func printProjectWithChat(t *testing.T, answers ...scriptedChatAnswer) (string, []string, *scriptedOpenRouterChat) {
	t.Helper()
	workingDirectory := t.TempDir()
	saveE2EOpenRouterKey(t, workingDirectory)
	fakeServer := &scriptedOpenRouterChat{answers: answers}
	httpServer := httptest.NewServer(fakeServer)
	t.Cleanup(httpServer.Close)
	return workingDirectory, []string{"FORGE_CORE=scripted", "FORGE_AGENT_API_BASE_URL=" + httpServer.URL + "/api"}, fakeServer
}

// 013 HE-1, HE-2, HE-5: a script pipes the prompt in and reads the result: run_build cannot start without a project, so
// the JSON on stdout and the process have the exit code of that error.
func TestForgePrintModeJSONReportsAFailedStageToAScript(t *testing.T) {
	workingDirectory, environment, fakeServer := printProjectWithChat(t,
		scriptedChatAnswer{toolName: "run_build", arguments: `{}`}, scriptedChatAnswer{text: "There is no project yet."})

	standardOutput, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "build the digest from stdin\n", environment, "-p", "-", "--json")

	var printed shareddtos.PrintSessionDTO
	if err := json.Unmarshal([]byte(standardOutput), &printed); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, standardOutput)
	}
	if exitCode != sharederrors.ExitCodeNotFound || printed.ExitCode != exitCode || printed.Status != "failed" || printed.Answer != "There is no project yet." {
		t.Errorf("exit = %d, JSON = %+v, stderr = %q; want exit 3 in both", exitCode, printed, errorOutput)
	}
	if !strings.Contains(errorOutput, "the build stage did not finish") || !strings.Contains(errorOutput, "Run build") {
		t.Errorf("stderr = %q, want the error and the tool lines", errorOutput)
	}
	if len(fakeServer.requestBodies) == 0 || !strings.Contains(fakeServer.requestBodies[0], "build the digest from stdin") {
		t.Errorf("requests = %v, want the piped text as the prompt", fakeServer.requestBodies)
	}
}

// 013 HE-2: a question that finds stdin closed ends with exit 7, although the agent then says goodbye. An answer file
// answers the same question.
func TestForgePrintModeExitsWithSevenWhenNobodyAnswers(t *testing.T) {
	question := scriptedChatAnswer{toolName: "ask_user", arguments: `{"question":"How often should it run?"}`}
	workingDirectory, environment, _ := printProjectWithChat(t, question, scriptedChatAnswer{text: "Tell me later."}, question, scriptedChatAnswer{text: "Thanks."})

	_, closedErrors, closedExitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "-p", "build a digest")
	if err := os.WriteFile(filepath.Join(workingDirectory, "answers.json"), []byte(`{"schema_version":1,"answers":{"agent.ask_user":"every hour"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, answeredErrors, answeredExitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "-p", "build a digest", "--answers", "answers.json")

	if closedExitCode != sharederrors.ExitCodeBlocked || !strings.Contains(closedErrors, "How often should it run?") {
		t.Errorf("without an answer: exit = %d, stderr = %q; want 7 and the question", closedExitCode, closedErrors)
	}
	if answeredExitCode != 0 {
		t.Errorf("with an answer file: exit = %d, stderr = %q; want 0", answeredExitCode, answeredErrors)
	}
}

// 013 HE-1, HE-2: a script gives the requirements in an answer file, but no yes for the signature. The run stops there with
// exit 7. An answer that did not reach the contract is named on stderr, so none is lost in silence.
func TestForgePrintModeWithAnAnswerFileStopsAtTheSignature(t *testing.T) {
	workingDirectory, environment, _ := printProjectWithChat(t,
		scriptedChatAnswer{toolName: "start_project", arguments: `{"goal":"` + waveFourGoal + `"}`},
		scriptedChatAnswer{toolName: "sign_intent", arguments: `{}`}, scriptedChatAnswer{text: "All set."})
	scriptPath := filepath.Join(workingDirectory, "core_script.json")
	if err := os.WriteFile(scriptPath, []byte(waveFourCoreScript), 0o600); err != nil {
		t.Fatal(err)
	}
	answersPath := waveFourWriteAnswers(t, workingDirectory, `{"schema_version":1,"answers":{"autonomy":"L1","accounts":"Notion",
		"schedule":"daily 07:00","outputs":"a page in my Notion workspace","budget":"$1 per month","owner_timezone":"Asia/Tokyo"}}`)
	environment = append(environment, "FORGE_CORE_SCRIPT="+scriptPath, "FORGE_JUDGE=scripted")

	standardOutput, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "-p", "go", "--answers", answersPath, "--json")

	var printed shareddtos.PrintSessionDTO
	if err := json.Unmarshal([]byte(standardOutput), &printed); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, standardOutput)
	}
	if exitCode != sharederrors.ExitCodeBlocked || printed.ExitCode != exitCode || printed.Status != "needs_person" || !strings.Contains(printed.Question, "Sign the intent contract") {
		t.Errorf("exit = %d, JSON = %+v, stderr = %q; want 7 and the signature question", exitCode, printed, errorOutput)
	}
	intent, err := intakerepositories.NewIntentRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))).FindIntent()
	if err != nil || intent == nil {
		t.Fatalf("intent = %v, err = %v; want a draft", intent, err)
	}
	if intent.Budget.LLMUSDPerMonth != 1 || intent.OwnerTimezone != "Asia/Tokyo" {
		t.Errorf("budget = %v, timezone = %q; want the values of the answer file", intent.Budget.LLMUSDPerMonth, intent.OwnerTimezone)
	}
	if _, warning, _ := strings.Cut(errorOutput, "had no effect"); strings.Contains(warning, "budget") || strings.Contains(warning, "owner_timezone") {
		t.Errorf("stderr = %q; want no warning about entries that were used", errorOutput)
	}
}

// 013 HE-3: one SIGTERM ends a waiting question with exit 10, although stdin stays open.
func TestForgePrintModeEndsAWaitingQuestionOnTheFirstSignal(t *testing.T) {
	workingDirectory, environment, _ := printProjectWithChat(t, scriptedChatAnswer{toolName: "ask_user", arguments: `{"question":"How often should it run?"}`})
	command := exec.CommandContext(t.Context(), forgeBinaryPath, "-p", "build a digest")
	command.Dir = workingDirectory
	command.Env = forgeEnvironment(workingDirectory, environment...)
	silentInput, err := command.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer silentInput.Close()
	standardOutput, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(standardOutput)
	sawQuestion := false
	for !sawQuestion && lines.Scan() {
		sawQuestion = strings.Contains(lines.Text(), "How often should it run?")
	}
	if !sawQuestion {
		t.Fatal("the question was not printed")
	}
	time.Sleep(200 * time.Millisecond) // the first match can be the tool line, just before the question

	signalledAt := time.Now()
	if err := command.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	waitError := command.Wait()

	var exitError *exec.ExitError
	if !errors.As(waitError, &exitError) || exitError.ExitCode() != sharederrors.ExitCodeCancelled {
		t.Errorf("wait = %v, want exit 10", waitError)
	}
	if waited := time.Since(signalledAt); waited > 5*time.Second {
		t.Errorf("forge ended %s after the signal, want at once", waited)
	}
}
