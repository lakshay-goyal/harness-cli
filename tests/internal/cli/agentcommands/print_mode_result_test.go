package agentcommands_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// scriptedTurnAgent runs the turn a test wrote. It counts the turns, so a test can see that none was started.
type scriptedTurnAgent struct {
	printModeAgent
	turn  func(prompter types.Prompter, observer types.Observer) error
	usage types.SessionUsage // what the session has cost at the end of the turn
	turns int
}

func (agentService *scriptedTurnAgent) RunTurn(_ context.Context, session *types.Session, prompt string, prompter types.Prompter, observer types.Observer) error {
	agentService.turns++
	agentService.gotPrompts = append(agentService.gotPrompts, prompt)
	session.Usage = agentService.usage
	return agentService.turn(prompter, observer)
}

// projectStateService answers CurrentState only.
type projectStateService struct {
	types.PhaseService
	state *sharedmodels.ProjectState
	err   error
}

func (service projectStateService) CurrentState() (*sharedmodels.ProjectState, error) {
	return service.state, service.err
}

// newScriptedPrintRoot builds the root command for one scripted turn, in a project whose build phase is blocked.
func newScriptedPrintRoot(agentService types.AgentService, setupCheckService types.SetupCheckService) *cobra.Command {
	rootCommand := &cobra.Command{Use: "forge"}
	state := &sharedmodels.ProjectState{BuildCostUSD: 1.25, Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{
		sharedmodels.PhaseBuild: {Status: sharedmodels.PhaseStatusBlocked, BlockedReason: "an old failure"},
	}}
	agentcommands.AttachSession(rootCommand, types.SessionServices{AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"},
		EventObserver: shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor()),
		Model:         "claude-opus-5-5", ProjectDirectory: "/project", PhaseService: projectStateService{state: state}, SetupCheckService: setupCheckService})
	return rootCommand
}

// runScriptedPrint runs `forge -p` with one scripted turn.
func runScriptedPrint(t *testing.T, turn func(types.Prompter, types.Observer) error, standardInput string, arguments ...string) types.CommandResult {
	t.Helper()
	return clitest.RunCommand(t, newScriptedPrintRoot(&scriptedTurnAgent{turn: turn}, nil), standardInput, arguments...)
}

// finishTool reports one tool call and its result like the agent service does.
func finishTool(observer types.Observer, toolName string, result types.ToolResult) {
	call := types.ToolCall{ID: "call", Name: toolName, Arguments: "{}"}
	observer.ToolStarted(call)
	observer.ToolFinished(call, result)
}

// askText asks one free-text question like ask_user does, and gives the model an error when there is no answer.
func askText(prompter types.Prompter, observer types.Observer, text string) string {
	answer, err := prompter.Ask(sharedmodels.Question{ID: "agent.ask_user", Text: text, Kind: sharedmodels.QuestionKindFreeText})
	if err != nil {
		finishTool(observer, "ask_user", types.ToolResult{Text: "error: " + err.Error(), IsError: true, ExitCode: sharederrors.ExitCodeFor(err)})
		return ""
	}
	finishTool(observer, "ask_user", types.ToolResult{Text: answer.Values[0]})
	return answer.Values[0]
}

// The tool results of these tests.
var (
	toolWorked         = types.ToolResult{Text: "ok"}
	toolCheckFailed    = types.ToolResult{Text: "error: 2 steps failed", IsError: true, ExitCode: sharederrors.ExitCodeCheckFailed, ErrorCode: "build_failed"}
	toolRefusedAsLoop  = types.ToolResult{Text: "not run: run_build failed twice", IsError: true}
	toolEndedBlocked   = types.ToolResult{Text: `{"verdict": "fail"}`, ExitCode: sharederrors.ExitCodeBlocked, ErrorCode: "fix_budget_exhausted"}
	toolInvalidRequest = types.ToolResult{Text: "error: no such file", IsError: true, ExitCode: sharederrors.ExitCodeInvalidInput}
)

// scriptedToolCall is one finished tool call of a scripted turn.
type scriptedToolCall struct {
	name   string
	result types.ToolResult
}

// 013 HE-2: the last call of every stage in this turn decides the exit code. Reads never count, and the build phase
// that is blocked from an earlier run does not count either.
func TestPrintModeExitsWithTheFailureOfAStage(t *testing.T) {
	testCases := []struct {
		name         string
		calls        []scriptedToolCall
		wantExitCode int
		wantText     string
	}{
		{name: "only an answer, with an old blocked phase", wantExitCode: 0},
		{name: "a failed build", calls: []scriptedToolCall{{"run_build", toolCheckFailed}},
			wantExitCode: sharederrors.ExitCodeCheckFailed, wantText: "the build stage did not finish: run_build: 2 steps failed"},
		{name: "a failed build, then a good one", calls: []scriptedToolCall{{"run_build", toolCheckFailed}, {"run_build", toolWorked}}, wantExitCode: 0},
		{name: "a good build, then a failed one", calls: []scriptedToolCall{{"run_build", toolWorked}, {"run_build", toolCheckFailed}},
			wantExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "a failed repair, then a good new design", calls: []scriptedToolCall{{"repair_spec", toolInvalidRequest}, {"run_design", toolWorked}}, wantExitCode: 0},
		{name: "a good build does not clear a failed verify", calls: []scriptedToolCall{{"run_verify", toolCheckFailed}, {"run_build", toolWorked}},
			wantExitCode: sharederrors.ExitCodeCheckFailed, wantText: "the verify stage"},
		{name: "the first open failure is the cause of the later one", calls: []scriptedToolCall{{"run_design", toolCheckFailed}, {"run_build", toolInvalidRequest}},
			wantExitCode: sharederrors.ExitCodeCheckFailed, wantText: "the design stage"},
		{name: "a refused third call keeps the real failure", calls: []scriptedToolCall{{"run_build", toolCheckFailed}, {"run_build", toolRefusedAsLoop}},
			wantExitCode: sharederrors.ExitCodeCheckFailed, wantText: "2 steps failed"},
		{name: "a blocked verify", calls: []scriptedToolCall{{"run_verify", toolEndedBlocked}},
			wantExitCode: sharederrors.ExitCodeBlocked, wantText: "it ended blocked and needs a person (fix_budget_exhausted)"},
		{name: "failed reads", calls: []scriptedToolCall{{"read_project_file", toolInvalidRequest}, {"grep_project", toolInvalidRequest}, {"show_spec", toolInvalidRequest}}, wantExitCode: 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			turn := func(_ types.Prompter, observer types.Observer) error {
				for _, call := range testCase.calls {
					finishTool(observer, call.name, call.result)
				}
				observer.TextDelta("All said.")
				return nil
			}

			result := runScriptedPrint(t, turn, "", "-p", "go")

			if result.ExitCode != testCase.wantExitCode || !strings.Contains(result.Stderr, testCase.wantText) {
				t.Errorf("exit = %d, stderr = %q; want %d and %q", result.ExitCode, result.Stderr, testCase.wantExitCode, testCase.wantText)
			}
			if !strings.Contains(result.Stdout, "All said.") {
				t.Errorf("stdout = %q, want the answer on it as before", result.Stdout)
			}
		})
	}
}

// 013 HE-2: a turn that ends with its own error keeps that error.
func TestPrintModeKeepsTheErrorOfTheTurnItself(t *testing.T) {
	turn := func(prompter types.Prompter, observer types.Observer) error {
		askText(prompter, observer, "How often?")
		finishTool(observer, "run_build", toolCheckFailed)
		return sharederrors.NewErrInvalidInput("prompt", "the turn's own error")
	}

	result := runScriptedPrint(t, turn, "", "-p", "go")

	if result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, "the turn's own error") {
		t.Errorf("exit = %d, stderr = %q; want the turn's own error", result.ExitCode, result.Stderr)
	}
}

// 013 HE-2: a question that got no answer needs a person: exit 7, whatever the agent did afterwards.
func TestPrintModeExitsWithSevenWhenAQuestionHasNoAnswer(t *testing.T) {
	answersWithoutTheQuestion := writeAnswerFile(t, `{"schema_version":1,"answers":{"other":"x"}}`)
	testCases := []struct {
		name          string
		standardInput string
		arguments     []string
		wantExitCode  int
	}{
		{name: "stdin is closed", arguments: []string{"-p", "go"}, wantExitCode: sharederrors.ExitCodeBlocked},
		{name: "stdin has the answer", standardInput: "every hour\n", arguments: []string{"-p", "go"}, wantExitCode: sharederrors.ExitCodeSuccess},
		{name: "the answer file has no entry", standardInput: "every hour\n", arguments: []string{"-p", "go", "--answers", answersWithoutTheQuestion}, wantExitCode: sharederrors.ExitCodeBlocked},
		{name: "stdin gave the prompt", standardInput: "go", arguments: []string{"-p", "-"}, wantExitCode: sharederrors.ExitCodeBlocked},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			turn := func(prompter types.Prompter, observer types.Observer) error {
				askText(prompter, observer, "How often should it run?")
				finishTool(observer, "run_build", toolWorked)
				return nil
			}

			result := runScriptedPrint(t, turn, testCase.standardInput, testCase.arguments...)

			if result.ExitCode != testCase.wantExitCode {
				t.Fatalf("exit = %d, want %d; stderr = %q", result.ExitCode, testCase.wantExitCode, result.Stderr)
			}
			if testCase.wantExitCode != 0 && (!strings.Contains(result.Stderr, "How often should it run?") || !strings.Contains(result.Stderr, "agent.ask_user")) {
				t.Errorf("stderr = %q, want the question and the id for the answer file", result.Stderr)
			}
		})
	}
}

// signQuestion has the shape of the signature question: no is the default, but Forge needs a yes to go on.
func signQuestion() sharedmodels.Question {
	return sharedmodels.Question{ID: "agent.sign_intent", Kind: sharedmodels.QuestionKindConfirm, Text: "Sign the contract?",
		Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerYes}
}

// 013 HE-2: an answer file without an entry for the signature stops the work at a gate that nobody decided, so the run is
// no success. A yes and a no from the file are answers of the user.
func TestPrintModeExitsWithSevenWhenTheAnswerFileLeavesAGateOpen(t *testing.T) {
	testCases := []struct {
		name         string
		answers      string
		wantExitCode int
		wantQuestion string
	}{
		{name: "no entry", answers: `{"schedule":"daily"}`, wantExitCode: sharederrors.ExitCodeBlocked, wantQuestion: "Sign the contract?"},
		{name: "a blank entry", answers: `{"agent.sign_intent":""}`, wantExitCode: sharederrors.ExitCodeBlocked, wantQuestion: "Sign the contract?"},
		{name: "a yes", answers: `{"agent.sign_intent":"yes"}`},
		{name: "a no", answers: `{"agent.sign_intent":"no"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			turn := func(prompter types.Prompter, observer types.Observer) error {
				_, err := prompter.Ask(signQuestion())
				finishTool(observer, "sign_intent", types.ToolResult{Text: "the user did not sign the intent; ask what they want to change"})
				return err
			}
			answerFile := writeAnswerFile(t, `{"schema_version":1,"answers":`+testCase.answers+`}`)

			result := runScriptedPrint(t, turn, "", "-p", "go", "--json", "--answers", answerFile)

			sessionDTO := decodeOnlyJSON(t, result.Stdout)
			if result.ExitCode != testCase.wantExitCode || sessionDTO.ExitCode != testCase.wantExitCode || sessionDTO.Question != testCase.wantQuestion {
				t.Errorf("exit = %d, JSON = %+v; want %d and question %q", result.ExitCode, sessionDTO, testCase.wantExitCode, testCase.wantQuestion)
			}
			if testCase.wantExitCode != 0 && !strings.Contains(result.Stderr, "agent.sign_intent") {
				t.Errorf("stderr = %q, want the id for the answer file", result.Stderr)
			}
		})
	}
}

// 013 HE-2: a question that is answered when it is asked again is not open any more; another one still is.
func TestPrintModeForgetsAnOpenQuestionThatIsAnsweredLater(t *testing.T) {
	testCases := []struct {
		name          string
		standardInput string
		wantExitCode  int
	}{
		{name: "answered the second time", standardInput: strings.Repeat("maybe\n", 4) + "yes\n", wantExitCode: sharederrors.ExitCodeSuccess},
		{name: "never answered", standardInput: strings.Repeat("maybe\n", 4), wantExitCode: sharederrors.ExitCodeBlocked},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			turn := func(prompter types.Prompter, _ types.Observer) error {
				_, firstError := prompter.Ask(signQuestion())
				if firstError == nil {
					t.Error("the first question was answered, want too many wrong answers")
				}
				_, _ = prompter.Ask(signQuestion())
				return nil
			}

			result := runScriptedPrint(t, turn, testCase.standardInput, "-p", "go")

			if result.ExitCode != testCase.wantExitCode {
				t.Errorf("exit = %d, stderr = %q; want %d", result.ExitCode, result.Stderr, testCase.wantExitCode)
			}
		})
	}
}

// 013 HE-2: Forge can do without an answer to an offer. It counts only when the stage did not work without it.
func TestPrintModeCountsAnUnansweredOfferOnlyWhenTheStageFails(t *testing.T) {
	testCases := []struct {
		name         string
		verifyResult types.ToolResult
		wantExitCode int
	}{
		{name: "verify passes without it", verifyResult: toolWorked, wantExitCode: sharederrors.ExitCodeSuccess},
		{name: "verify fails without it", verifyResult: toolCheckFailed, wantExitCode: sharederrors.ExitCodeBlocked},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			phaseService := projectStateService{state: &sharedmodels.ProjectState{}}
			turn := func(prompter types.Prompter, observer types.Observer) error {
				if raised, err := shared.AskToRaiseThinking(phaseService, prompter, "two repairs failed"); raised || err != nil {
					t.Errorf("raised = %v, err = %v; want a no", raised, err)
				}
				finishTool(observer, "run_verify", testCase.verifyResult)
				return nil
			}

			result := runScriptedPrint(t, turn, "", "-p", "verify it")

			if result.ExitCode != testCase.wantExitCode || !strings.Contains(result.Stdout, "Raise the thinking") {
				t.Errorf("exit = %d, stdout = %q, stderr = %q; want %d after the offer", result.ExitCode, result.Stdout, result.Stderr, testCase.wantExitCode)
			}
		})
	}
}

// 013 HE-2: the stage that failed for want of an answer still needs a person after another stage worked.
func TestPrintModeKeepsAnUnansweredOfferWhileItsStageIsUnfinished(t *testing.T) {
	inputClosed := types.ToolResult{Text: "error: no answer", IsError: true, ExitCode: sharederrors.ExitCodeCancelled, ErrorCode: "prompt_input_closed"}
	offer := sharedmodels.Question{ID: "research.from_scratch", Text: "Start again?", Kind: sharedmodels.QuestionKindConfirm,
		Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerNo}
	turn := func(prompter types.Prompter, observer types.Observer) error {
		if _, err := prompter.Ask(offer); err == nil {
			t.Error("the closed input answered the question")
		}
		finishTool(observer, "run_research", inputClosed)
		finishTool(observer, "render_report", toolWorked)
		return nil
	}

	result := runScriptedPrint(t, turn, "", "-p", "go", "--json")

	printed := decodeOnlyJSON(t, result.Stdout)
	if result.ExitCode != sharederrors.ExitCodeBlocked || printed.Question != offer.Text {
		t.Errorf("exit = %d, question = %q; want 7 and the open question", result.ExitCode, printed.Question)
	}
}

// 013 HE-1: entries of the answer file without an effect are named on stderr, and stdout stays the result.
func TestPrintModeNamesTheAnswersItDidNotUse(t *testing.T) {
	answerFile := writeAnswerFile(t, `{"schema_version":1,"answers":{"agent.ask_user":"daily","owner_timezone":"Asia/Tokyo","budget":"1"}}`)
	turn := func(prompter types.Prompter, observer types.Observer) error {
		askText(prompter, observer, "How often?")
		return nil
	}

	result := runScriptedPrint(t, turn, "", "-p", "go", "--json", "--answers", answerFile)

	decodeOnlyJSON(t, result.Stdout)
	if result.ExitCode != 0 || !strings.Contains(result.Stderr, "had no effect") || !strings.Contains(result.Stderr, ": budget, owner_timezone\n") {
		t.Errorf("exit = %d, stderr = %q; want the two entries that nobody asked for", result.ExitCode, result.Stderr)
	}
}

// 013 HE-1: the prompter of a turn shows the answers of the file to the intake. An answer that was read is not unused.
func TestPrintModeShowsTheAnswerFileToTheIntake(t *testing.T) {
	answerFile := writeAnswerFile(t, `{"schema_version":1,"answers":{"budget":"$1 per month"}}`)
	turn := func(prompter types.Prompter, _ types.Observer) error {
		budget, isFound := prompteradapters.AnswerForSlot(prompter, "budget")
		if !isFound || len(budget) != 1 || budget[0] != "$1 per month" || prompteradapters.AnswerFilePath(prompter) != answerFile {
			t.Errorf("budget = %q (found %v), path = %q; want the file's", budget, isFound, prompteradapters.AnswerFilePath(prompter))
		}
		return nil
	}

	result := runScriptedPrint(t, turn, "", "-p", "go", "--answers", answerFile)

	if result.ExitCode != 0 || strings.Contains(result.Stderr, "had no effect") {
		t.Errorf("exit = %d, stderr = %q; want no warning", result.ExitCode, result.Stderr)
	}
}

// writeAnswerFile saves an answer file and returns its path.
func writeAnswerFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// 013 HE-1: `-p -` sends the piped text as the prompt, without its last line ending.
func TestPrintModeReadsThePromptFromStdin(t *testing.T) {
	agentService := &scriptedTurnAgent{turn: func(types.Prompter, types.Observer) error { return nil }}

	result := clitest.RunCommand(t, newScriptedPrintRoot(agentService, nil), "explain this log\nERROR line two\n", "-p", "-")

	if result.ExitCode != 0 || len(agentService.gotPrompts) != 1 || agentService.gotPrompts[0] != "explain this log\nERROR line two" {
		t.Fatalf("exit = %d, prompts = %q, stderr = %q; want the whole piped text as the prompt", result.ExitCode, agentService.gotPrompts, result.Stderr)
	}
}

// 013 HE-1: the answers come from a file, from stdin with `--answers -`, and from stdin without the flag as before.
func TestPrintModeTakesTheAnswersFromTheNamedPlace(t *testing.T) {
	answerFile := writeAnswerFile(t, `{"schema_version":1,"answers":{"agent.ask_user":"from the file"}}`)
	testCases := []struct {
		name          string
		standardInput string
		arguments     []string
		wantAnswers   string
	}{
		{name: "a file, stdin gives the prompt", standardInput: "go", arguments: []string{"-p", "-", "--answers", answerFile}, wantAnswers: "from the file, from the file"},
		{name: "stdin, named", standardInput: "one\ntwo\n", arguments: []string{"-p", "go", "--answers", "-"}, wantAnswers: "one, two"},
		{name: "stdin, not named", standardInput: "one\ntwo\n", arguments: []string{"-p", "go"}, wantAnswers: "one, two"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gotAnswers := ""
			turn := func(prompter types.Prompter, observer types.Observer) error {
				gotAnswers = askText(prompter, observer, "First?") + ", " + askText(prompter, observer, "Second?")
				return nil
			}

			result := runScriptedPrint(t, turn, testCase.standardInput, testCase.arguments...)

			if result.ExitCode != 0 || gotAnswers != testCase.wantAnswers {
				t.Errorf("exit = %d, answers = %q, stderr = %q; want %q", result.ExitCode, gotAnswers, result.Stderr, testCase.wantAnswers)
			}
		})
	}
}

// 013 HE-1, HE-5: flags that cannot work together, and an answer file that is not there, stop before a turn starts.
func TestPrintModeRefusesBadFlagsBeforeATurnStarts(t *testing.T) {
	testCases := []struct {
		name         string
		arguments    []string
		wantExitCode int
		wantText     string
	}{
		{name: "both from stdin", arguments: []string{"-p", "-", "--answers", "-"}, wantExitCode: 2, wantText: "stdin already gives the prompt"},
		{name: "an empty answers path", arguments: []string{"-p", "go", "--answers", ""}, wantExitCode: 2, wantText: "--answers"},
		{name: "answers without a prompt", arguments: []string{"--answers", "a.json"}, wantExitCode: 2, wantText: "works only together with -p"},
		{name: "json without a prompt", arguments: []string{"--json"}, wantExitCode: 2, wantText: "works only together with -p"},
		{name: "no such answer file", arguments: []string{"-p", "go", "--answers", "/does/not/exist.json"}, wantExitCode: 3, wantText: "/does/not/exist.json"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			agentService := &scriptedTurnAgent{turn: func(types.Prompter, types.Observer) error { return nil }}

			result := clitest.RunCommand(t, newScriptedPrintRoot(agentService, nil), "x\n", testCase.arguments...)

			if result.ExitCode != testCase.wantExitCode || !strings.Contains(result.Stderr, testCase.wantText) || result.Stdout != "" || agentService.turns != 0 {
				t.Errorf("exit = %d, stdout = %q, stderr = %q, turns = %d; want %d, %q and no turn",
					result.ExitCode, result.Stdout, result.Stderr, agentService.turns, testCase.wantExitCode, testCase.wantText)
			}
		})
	}
}

// 013 HE-3: `forge -p -` that waits for its prompt ends soon after Ctrl-C or SIGTERM.
func TestPrintModeStopsWaitingForThePromptWhenTheContextEnds(t *testing.T) {
	silentInput, inputWriter := io.Pipe()
	defer inputWriter.Close()
	rootCommand := newScriptedPrintRoot(&scriptedTurnAgent{}, nil)
	rootCommand.SetArgs([]string{"-p", "-"})
	rootCommand.SetIn(silentInput)
	rootCommand.SetOut(io.Discard)
	rootCommand.SetErr(io.Discard)
	rootCommand.SilenceErrors, rootCommand.SilenceUsage = true, true
	ctx, cancel := context.WithCancel(context.Background())
	commandError := make(chan error, 1)
	go func() { commandError <- rootCommand.ExecuteContext(ctx) }()
	time.Sleep(20 * time.Millisecond) // let the command reach its blocking read

	cancel()

	select {
	case err := <-commandError:
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
			t.Errorf("error = %v, want exit 10", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("forge -p - still waits 2 seconds after the cancel")
	}
}

// 013 HE-2, HE-3: Ctrl-C at the "Continue?" question of the step limit is a cancel (10). The agent service turns every
// missing answer to it into its step limit error (7), which would tell a script that a person must answer.
func TestPrintModeCancelledAtTheStepLimitExitsWithTen(t *testing.T) {
	silentInput, inputWriter := io.Pipe()
	defer inputWriter.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rootCommand := newScriptedPrintRoot(&scriptedTurnAgent{turn: func(prompter types.Prompter, _ types.Observer) error {
		time.AfterFunc(20*time.Millisecond, cancel)
		_, _ = prompter.Ask(sharedmodels.Question{ID: agent.ContinueQuestionID, Text: agent.ContinueQuestionText, Kind: sharedmodels.QuestionKindConfirm})
		return agenterrors.NewErrTooManyAgentSteps(agent.MaxAgentStepsPerTurn)
	}}, nil)
	var standardOutput strings.Builder
	rootCommand.SilenceErrors, rootCommand.SilenceUsage = true, true
	rootCommand.SetArgs([]string{"-p", "loop", "--json"})
	rootCommand.SetIn(silentInput)
	rootCommand.SetOut(&standardOutput)
	rootCommand.SetErr(io.Discard)

	err := rootCommand.ExecuteContext(ctx)

	sessionDTO := decodeOnlyJSON(t, standardOutput.String())
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled || sessionDTO.ExitCode != sharederrors.ExitCodeCancelled || sessionDTO.Status != "failed" {
		t.Errorf("error = %v, JSON = %+v; want exit 10 in both", err, sessionDTO)
	}
}

// decodeOnlyJSON reads stdout as exactly one JSON object.
func decodeOnlyJSON(t *testing.T, standardOutput string) shareddtos.PrintSessionDTO {
	t.Helper()
	var sessionDTO shareddtos.PrintSessionDTO
	decoder := json.NewDecoder(strings.NewReader(standardOutput))
	if err := decoder.Decode(&sessionDTO); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, standardOutput)
	}
	if _, err := decoder.Token(); err != io.EOF {
		t.Fatalf("stdout holds more than one JSON object:\n%s", standardOutput)
	}
	return sessionDTO
}

// 013 HE-5: with --json stdout is one JSON object and stderr has all other lines.
func TestPrintModeJSONHasTheResultOfTheRun(t *testing.T) {
	verifyResult := types.ToolResult{Text: `{"verdict": "pass", "report_path": ".forge/reports/verify-1.json"}`}
	turn := func(prompter types.Prompter, observer types.Observer) error {
		observer.ReasoningDelta("I check first.")
		observer.TextDelta("I verify it now.")
		finishTool(observer, "run_verify", verifyResult)
		askText(prompter, observer, "Which name?")
		observer.TextDelta("The report ")
		observer.TextDelta("is ready.")
		return nil
	}
	agentService := &scriptedTurnAgent{turn: turn, usage: types.SessionUsage{CostUSD: 0.5, UnknownCostTokens: 12, HasUnknownCost: true}}

	result := clitest.RunCommand(t, newScriptedPrintRoot(agentService, nil), "daily\n", "-p", "go", "--json")

	sessionDTO := decodeOnlyJSON(t, result.Stdout)
	if sessionDTO.Status != "done" || sessionDTO.ExitCode != 0 || result.ExitCode != 0 || sessionDTO.Answer != "The report is ready." {
		t.Errorf("exit = %d, JSON = %+v; want done and only the last answer", result.ExitCode, sessionDTO)
	}
	if sessionDTO.ReportPath != ".forge/reports/verify-1.json" || len(sessionDTO.Phases) != 8 || sessionDTO.Phases[3].Status != "blocked" {
		t.Errorf("JSON = %+v, want the report path and the eight phases", sessionDTO)
	}
	if sessionDTO.Cost.Chat.KnownUSD != 0.5 || sessionDTO.Cost.Chat.UnknownCostTokens != 12 || sessionDTO.Cost.Project.KnownUSD != 1.25 {
		t.Errorf("cost = %+v, want the chat and the project cost", sessionDTO.Cost)
	}
	for _, wanted := range []string{"I check first.", "I verify it now.", "Which name?", "The report is ready."} {
		if !strings.Contains(result.Stderr, wanted) {
			t.Errorf("stderr = %q, want %q in it", result.Stderr, wanted)
		}
	}
}

// 013 HE-5: the JSON is there too when the run fails, and its exit code is the exit code of the process.
func TestPrintModeJSONIsPrintedForEveryFailure(t *testing.T) {
	testCases := []struct {
		name         string
		turn         func(types.Prompter, types.Observer) error
		setup        types.SetupCheckService
		arguments    []string
		wantStatus   string
		wantExitCode int
		wantQuestion string
	}{
		{name: "the turn fails", turn: func(types.Prompter, types.Observer) error { return sharederrors.NewErrNotLoggedIn("/project") },
			wantStatus: "needs_person", wantExitCode: sharederrors.ExitCodeBlocked},
		{name: "a stage fails", turn: func(_ types.Prompter, observer types.Observer) error {
			finishTool(observer, "run_build", toolCheckFailed)
			return nil
		}, wantStatus: "failed", wantExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "nobody answers", turn: func(prompter types.Prompter, observer types.Observer) error {
			askText(prompter, observer, "How often?")
			askText(prompter, observer, "And where?")
			return nil
		}, wantStatus: "needs_person", wantExitCode: sharederrors.ExitCodeBlocked, wantQuestion: "How often?"},
		{name: "the setup is not complete", setup: &sessionSetupService{items: sessionMissingHelperItems()},
			wantStatus: "failed", wantExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "the answer file is missing", arguments: []string{"--answers", "/does/not/exist.json"},
			wantStatus: "failed", wantExitCode: sharederrors.ExitCodeNotFound},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rootCommand := newScriptedPrintRoot(&scriptedTurnAgent{turn: testCase.turn}, testCase.setup)

			result := clitest.RunCommand(t, rootCommand, "", append([]string{"-p", "go", "--json"}, testCase.arguments...)...)

			sessionDTO := decodeOnlyJSON(t, result.Stdout)
			if sessionDTO.Status != testCase.wantStatus || sessionDTO.ExitCode != testCase.wantExitCode || result.ExitCode != testCase.wantExitCode {
				t.Errorf("exit = %d, JSON = %+v; want %s with %d", result.ExitCode, sessionDTO, testCase.wantStatus, testCase.wantExitCode)
			}
			if sessionDTO.Question != testCase.wantQuestion || !strings.Contains(result.Stderr, "Error: ") {
				t.Errorf("question = %q, stderr = %q; want %q and the error on stderr", sessionDTO.Question, result.Stderr, testCase.wantQuestion)
			}
		})
	}
}

// 013 HE-5: a paid summary call reaches the session after the last model call the observer sees. Its cost is in the JSON,
// also when the turn then fails.
func TestPrintModeJSONHasTheWholeCostOfAFailedTurn(t *testing.T) {
	turn := func(_ types.Prompter, observer types.Observer) error {
		observer.ModelCallFinished(&types.Session{Usage: types.SessionUsage{CostUSD: 0.5}})
		return sharederrors.NewErrNotLoggedIn("/project")
	}
	agentService := &scriptedTurnAgent{turn: turn, usage: types.SessionUsage{CostUSD: 0.75}}

	result := clitest.RunCommand(t, newScriptedPrintRoot(agentService, nil), "", "-p", "go", "--json")

	if sessionDTO := decodeOnlyJSON(t, result.Stdout); sessionDTO.Cost.Chat.KnownUSD != 0.75 {
		t.Errorf("cost = %+v, want everything the session has cost", sessionDTO.Cost.Chat)
	}
}

// 013 HE-5: phases that cannot be read are said on stderr; the JSON still comes.
func TestPrintModeJSONSaysWhenThePhasesCannotBeRead(t *testing.T) {
	testCases := []struct {
		name       string
		stateError error
		wantsLine  bool
	}{
		{name: "no project yet", stateError: sharederrors.NewErrProjectNotFound("/project")},
		{name: "a broken state file", stateError: sharederrors.NewErrInvalidInput("state.json", "is broken"), wantsLine: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rootCommand := &cobra.Command{Use: "forge"}
			agentcommands.AttachSession(rootCommand, types.SessionServices{
				AgentService:  &scriptedTurnAgent{turn: func(types.Prompter, types.Observer) error { return nil }},
				EventObserver: discardEventLogForSetup(), PhaseService: projectStateService{err: testCase.stateError},
			})

			result := clitest.RunCommand(t, rootCommand, "", "-p", "go", "--json")

			if sessionDTO := decodeOnlyJSON(t, result.Stdout); result.ExitCode != 0 || sessionDTO.Phases == nil || len(sessionDTO.Phases) != 0 {
				t.Errorf("exit = %d, phases = %v; want an empty list", result.ExitCode, sessionDTO.Phases)
			}
			if hasLine := strings.Contains(result.Stderr, "is broken"); hasLine != testCase.wantsLine {
				t.Errorf("stderr = %q, wants the reason: %v", result.Stderr, testCase.wantsLine)
			}
		})
	}
}

// The advice of a failed turn must work in forge -p too, where there is no /login or /model and where a run
// goes on with the chat only with --continue.
func TestPrintModeErrorsSayWhatHelpsOutsideTheChat(t *testing.T) {
	filteredAnswer := testutil.AssistantText("I can")
	filteredAnswer.FinishReason = "content_filter"
	cutAnswer := testutil.AssistantText("")
	cutAnswer.FinishReason = "length"
	testCases := []struct {
		name      string
		answer    testutil.ScriptedChatCall
		wantParts []string
	}{
		{"a refused key", testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 401, Body: "User not found."}}, []string{"forge login"}},
		{"an unknown model", testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 404, Body: "No endpoints found."}}, []string{"--model"}},
		{"no credits", testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 402, Body: "Insufficient credits"}}, []string{"run forge -p again with --continue"}},
		{"a too long conversation", testutil.ScriptedChatCall{Err: &openrouteradapters.ChatStatusError{StatusCode: 413, Body: "too large"}}, []string{"run forge -p again with --continue", "--model"}},
		{"a filtered answer", testutil.ScriptedChatCall{Response: filteredAnswer}, []string{"run forge -p again with --continue", "--model"}},
		{"an incomplete answer", testutil.ScriptedChatCall{Response: cutAnswer}, []string{"run forge -p again with --continue", "--model"}},
		{"too many steps", testutil.ScriptedChatCall{Response: testutil.AssistantToolCall("call", "no_such_tool", "{}")}, []string{"run forge -p again with --continue"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{})
			agentService := agent.NewAgentService(types.AgentDependencies{ChatClient: &testutil.FakeChatClient{Fallback: &testCase.answer},
				Tools: toolbox, Logger: testutil.DiscardLogger()})

			result := clitest.RunCommand(t, newScriptedPrintRoot(agentService, nil), "", "-p", "go")

			if result.ExitCode == 0 {
				t.Fatal("exit code = 0, want a failed run")
			}
			for _, wantPart := range testCase.wantParts {
				if !strings.Contains(result.Stderr, wantPart) {
					t.Errorf("stderr = %q, want it to name %q", result.Stderr, wantPart)
				}
			}
		})
	}
}
