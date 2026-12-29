// Package agentcommands is the bare `forge` command (ADR 0009): the interactive agent screen built on Bubble Tea,
// and `forge -p` for scripts.
package agentcommands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
	"harness_cli/internal/version"
)

// Flags of the bare `forge` command.
const (
	printFlagName   = "print"
	modelFlagName   = "model"
	answersFlagName = "answers"
	jsonFlagName    = "json"
	// continueFlagName goes on with the newest saved chat, on the screen and with -p.
	continueFlagName = "continue"
)

// maxPipedPromptBytes bounds what `forge -p -` reads. It is above the longest prompt the agent service takes, so a
// longer text is refused there and never cut in silence.
const maxPipedPromptBytes = 64 << 10

// interruptedTurnWaitLimit is how long `forge` waits after the screen closed for a turn it interrupted.
const interruptedTurnWaitLimit = 5 * time.Second

// AttachSession makes the bare `forge` command start the agent: the interactive screen on a terminal, one prompt
// with -p for scripts, and the help when nothing is a terminal and no prompt is given.
func AttachSession(rootCommand *cobra.Command, services types.SessionServices) {
	rootCommand.Flags().StringP(printFlagName, "p", "", "run one prompt without the interactive screen and print what the agent does; - reads the prompt from stdin")
	rootCommand.Flags().String(modelFlagName, services.Model, "the model the agent thinks with (a Forge or OpenRouter model id)")
	rootCommand.Flags().String(answersFlagName, "", "with -p: take the answers to questions from this JSON file; - reads one answer per line from stdin, like without the flag")
	rootCommand.Flags().Bool(jsonFlagName, false, "with -p: print one JSON object with the result on stdout, and everything else on stderr")
	rootCommand.Flags().Bool(continueFlagName, false, "go on with the newest saved chat of this project; type /resume in the chat to pick an older one")
	launcher := sessionLauncher{services: services}
	rootCommand.RunE = launcher.run
}

// sessionLauncher starts the session the flags ask for.
type sessionLauncher struct {
	services types.SessionServices
}

// run picks print mode, the interactive screen, or the help.
func (launcher sessionLauncher) run(command *cobra.Command, arguments []string) error {
	model, err := command.Flags().GetString(modelFlagName)
	if err != nil {
		return sharederrors.NewErrInvalidInput(modelFlagName, err.Error())
	}
	if command.Flags().Changed(printFlagName) {
		request, err := readPrintRequest(command)
		if err != nil {
			return err
		}
		return runPrintSession(command.Context(), command, launcher.services, model, request)
	}
	for _, flagName := range []string{answersFlagName, jsonFlagName} {
		if command.Flags().Changed(flagName) {
			return sharederrors.NewErrInvalidInput("--"+flagName, "works only together with -p")
		}
	}
	if !isTerminal(command.InOrStdin()) || !isTerminal(command.OutOrStdout()) {
		return command.Help()
	}
	return runInteractiveSession(command.Context(), command, launcher.services, model)
}

// readPrintRequest reads and checks the flags of `forge -p`.
func readPrintRequest(command *cobra.Command) (requests.PrintSessionRequest, error) {
	prompt, promptError := command.Flags().GetString(printFlagName)
	answersPath, answersError := command.Flags().GetString(answersFlagName)
	asJSON, jsonError := command.Flags().GetBool(jsonFlagName)
	if err := errors.Join(promptError, answersError, jsonError); err != nil {
		return requests.PrintSessionRequest{}, sharederrors.NewErrInvalidInput(printFlagName, err.Error())
	}
	request := requests.PrintSessionRequest{
		Prompt: prompt, HasAnswers: command.Flags().Changed(answersFlagName), AnswersPath: answersPath, AsJSON: asJSON,
	}
	return request, request.Validate()
}

// runInteractiveSession runs the full-screen-width session until the user leaves.
func runInteractiveSession(ctx context.Context, command *cobra.Command, services types.SessionServices, model string) error {
	// Open the chat first: when there is none, the person sees only the error.
	chatToGoOnWith, err := continuedSession(command, services, model)
	if err != nil {
		return err
	}
	// Ask the terminal for its background colour now, before Bubble Tea reads stdin; otherwise the answer to the
	// colour query lands in the prompt box. Lip Gloss keeps the answer.
	lipgloss.SetHasDarkBackground(lipgloss.HasDarkBackground())
	sender := &MessageSender{}
	dependencies := types.SessionDependencies{
		AgentService:      services.AgentService,
		LoginService:      services.LoginService,
		SetupCheckService: services.SetupCheckService,
		Version:           version.Version,
		Folder:            displayFolder(services.ProjectDirectory),
		Model:             model,
		NewTurnContext:    newTurnContextFrom(ctx),
		PhaseService:      services.PhaseService,
		MemoryService:     services.MemoryService,
		ReflectOnExit:     services.ReflectOnExit,
		CurrentTime:       services.CurrentTime,
		ConfigService:     services.ConfigService,
		ProcessRunner:     services.ProcessRunner,
		ChatService:       services.ChatService,
		ContinuedSession:  chatToGoOnWith,
	}
	sessionModel := NewSessionModel(dependencies, sender) //nolint:contextcheck // refreshSetupCheck builds its own turn context through NewTurnContext.
	program := NewSessionProgram(ctx, sessionModel, command.InOrStdin(), command.OutOrStdout())
	sender.program = program
	observer := ScreenObserver{Sender: sender}
	services.EventObserver.SetListener(observer.forwardEvent)
	defer services.EventObserver.SetListener(nil)
	_, err = program.Run()
	sessionModel.LeaveChat(command.OutOrStdout(), interruptedTurnWaitLimit)
	if err != nil && ctx.Err() == nil {
		return sharederrors.NewErrWritingPrompt(err)
	}
	return nil
}

// NewSessionProgram builds the Bubble Tea program that draws the session screen until the context ends. The
// context already ends on SIGINT and SIGTERM (cli.Execute). Bubble Tea must not listen for them too: its own handler and
// the ended context wait for each other, and then Forge never stops.
func NewSessionProgram(ctx context.Context, sessionModel *SessionModel, input io.Reader, output io.Writer) *tea.Program {
	return tea.NewProgram(sessionModel, tea.WithInput(input), tea.WithOutput(output), tea.WithContext(ctx),
		tea.WithoutSignalHandler())
}

// runPrintSession is `forge -p`: it runs one prompt and prints what the agent does as plain lines. Its error is the
// exit code a script sees. With --json stdout gets only the result, also of a run that failed.
func runPrintSession(ctx context.Context, command *cobra.Command, services types.SessionServices, model string, request requests.PrintSessionRequest) error {
	if !request.AsJSON {
		return runPrintTurn(ctx, command, services, model, request, newPrintObserver(command.OutOrStdout()))
	}
	observer := newPrintObserver(command.ErrOrStderr())
	turnError := runPrintTurn(ctx, command, services, model, request, observer)
	printError := printSessionJSON(command, services.PhaseService, &observer.result, turnError)
	if turnError != nil {
		return turnError
	}
	return printError
}

// runPrintTurn runs the one turn of `forge -p` and says what went wrong in it. The setup check runs first and never
// repairs anything with -p.
func runPrintTurn(ctx context.Context, command *cobra.Command, services types.SessionServices, model string, request requests.PrintSessionRequest, observer *printObserver) error {
	// 1. Check the setup before anything is read or paid.
	if err := checkPrintSetup(ctx, services.SetupCheckService, observer.output); err != nil {
		return err
	}
	// 2. Read the prompt, and decide who answers the questions.
	prompt, err := readPrintPrompt(ctx, command.InOrStdin(), request.Prompt)
	if err != nil {
		return err
	}
	clock := services.CurrentTime
	if clock == nil {
		clock = time.Now
	}
	heartbeat := shared.NewHeartbeat(clock)
	prompter, err := newAnswerSource(sharedcommands.WithCommandHeartbeat(ctx, heartbeat), command.InOrStdin(), observer.output, request)
	if err != nil {
		return err
	}
	// 3. Start a new chat, or go on with the newest one.
	session, err := continuedSession(command, services, model)
	if err != nil {
		return err
	}
	if session == nil {
		session = services.AgentService.NewSession(model)
	}
	usageBefore := session.Usage
	observer.phaseUsage = newPhaseUsage(usageBefore)
	// 4. Run the turn. The events of the stages and a heartbeat are printed while it runs.
	observer.heartbeat = heartbeat
	services.EventObserver.SetListener(observer.forwardEvent)
	defer services.EventObserver.SetListener(nil)
	heartbeat.Start("working")
	stopWatching := sharedcommands.WatchHeartbeat(ctx, heartbeat, services.HeartbeatTicks, func(beat types.HeartbeatBeat) {
		observer.printHeartbeat(beat)
	})
	turnError := services.AgentService.RunTurn(ctx, session, prompt, printPrompter{inner: prompter, result: &observer.result}, observer)
	stopWatching()
	heartbeat.Stop()
	observer.endLine()
	observer.result.usage = usageSince(usageBefore, session.Usage)
	observer.closePrintedChat(services.ChatService, session)
	printUnusedAnswers(command.ErrOrStderr(), prompter)
	// 5. A turn that stopped after Ctrl-C or SIGTERM is cancelled, whatever a service made of the unanswered question.
	if turnError != nil && ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	// 6. A turn without an error is no success yet: a question may be open, or a stage may not be done.
	if turnError != nil {
		return turnError
	}
	return observer.result.problem()
}

// checkPrintSetup prints the setup list and returns an error when something is missing.
func checkPrintSetup(ctx context.Context, setupCheckService types.SetupCheckService, output io.Writer) error {
	if setupCheckService == nil {
		return nil
	}
	items := setupCheckService.Check(ctx)
	if shared.SetupCheckIsReady(items) {
		return nil
	}
	fmt.Fprintln(output, sharedcommands.FormatSetupCheck(items))
	return sharederrors.NewErrSetupIncomplete(setupMissingProblems(items))
}

// readPrintPrompt returns the prompt of -p, or the whole text of stdin for `-p -`. Ctrl-C ends the wait for it.
func readPrintPrompt(ctx context.Context, input io.Reader, prompt string) (string, error) {
	if prompt != requests.StandardInputMark {
		return prompt, nil
	}
	reader := sharedcommands.NewLineReader(func() (string, error) {
		text, err := io.ReadAll(io.LimitReader(input, maxPipedPromptBytes))
		return string(text), err
	})
	text, err := reader.ReadLine(ctx)
	if err != nil {
		return "", sharedcommands.WrapInputError(err)
	}
	return strings.TrimSpace(text), nil
}

// newAnswerSource returns who answers the questions: the answer file, or the terminal or pipe on stdin.
func newAnswerSource(ctx context.Context, input io.Reader, output io.Writer, request requests.PrintSessionRequest) (types.Prompter, error) {
	if request.HasAnswers && request.AnswersPath != requests.StandardInputMark {
		return prompteradapters.NewAnswerFilePrompter(request.AnswersPath)
	}
	return sharedcommands.NewTerminalPrompter(ctx, input, output), nil
}

// setupMissingProblems turns missing setup items into the setup_incomplete error entries.
func setupMissingProblems(items []types.SetupCheckItem) []sharederrors.SetupMissingItem {
	problems := []sharederrors.SetupMissingItem{}
	for _, item := range shared.SetupCheckMissingItems(items) {
		problems = append(problems, sharederrors.SetupMissingItem{Name: item.Name, Status: item.Status, Found: item.Found, Fix: item.Fix})
	}
	return problems
}

// isTerminal reports whether the stream is a terminal (a character device).
func isTerminal(stream any) bool {
	file, isFile := stream.(*os.File)
	if !isFile {
		return false
	}
	information, err := file.Stat()
	if err != nil {
		return false
	}
	return information.Mode()&os.ModeCharDevice != 0
}

// displayFolder shortens the home folder to ~.
func displayFolder(folder string) string {
	homeFolder, err := os.UserHomeDir()
	if err != nil || homeFolder == "" {
		return folder
	}
	if folder == homeFolder || strings.HasPrefix(folder, homeFolder+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(folder, homeFolder)
	}
	return folder
}

// IsInteractiveLaunch reports whether these arguments start the interactive screen: no command, no -p, and a
// terminal on both ends. Execute uses it to send logs to a file, so they never draw over the screen.
func IsInteractiveLaunch(arguments []string) bool {
	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]
		if argument == "--"+modelFlagName {
			index++
			continue
		}
		isModel := strings.HasPrefix(argument, "--"+modelFlagName+"=")
		isContinue := argument == "--"+continueFlagName || strings.HasPrefix(argument, "--"+continueFlagName+"=")
		if !isModel && !isContinue {
			return false
		}
	}
	return isTerminal(os.Stdin) && isTerminal(os.Stdout)
}

// printObserver writes what the agent does as plain text, for `forge -p`. The mutex keeps a heartbeat that a
// ticker prints from another goroutine in order with the streamed lines.
type printObserver struct {
	mutex         sync.Mutex
	output        io.Writer
	streamingKind string // "reasoning", "text" or "" when the last line is complete
	heartbeat     types.Heartbeat
	result        printTurnResult
	phaseUsage    phaseUsage // what the phases of the chat used
}

// newPrintObserver builds the observer.
func newPrintObserver(output io.Writer) *printObserver {
	return &printObserver{output: output}
}

// ReasoningDelta prints reasoning under a "Thinking" line.
func (observer *printObserver) ReasoningDelta(text string) {
	observer.noteActivity()
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	observer.startStreamLocked("reasoning", glyphReasoning+" Thinking…\n")
	writeText(observer.output, text)
}

// TextDelta prints the answer behind a bullet.
func (observer *printObserver) TextDelta(text string) {
	observer.noteActivity()
	observer.result.answer.WriteString(text)
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	observer.startStreamLocked("text", glyphBullet+" ")
	writeText(observer.output, text)
}

// noteActivity tells the heartbeat that the model streams, so "Still working" never breaks into an answer.
func (observer *printObserver) noteActivity() {
	if observer.heartbeat != nil {
		observer.heartbeat.NoteActivity()
	}
}

// ModelCallFinished ends the streamed line.
func (observer *printObserver) ModelCallFinished(*types.Session) { observer.endLine() }

// ToolStarted prints the call.
func (observer *printObserver) ToolStarted(call types.ToolCall) {
	observer.result.answer.Reset() // text before a tool call is not the answer
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	observer.endLineLocked()
	writeText(observer.output, glyphBullet+" "+toolTitle(call.Name)+"("+toolArgumentsSummary(call.Arguments)+")\n")
}

// ToolFinished prints the first lines of the result and remembers how the stage ended.
func (observer *printObserver) ToolFinished(call types.ToolCall, result types.ToolResult) {
	observer.result.noteToolResult(call, result)
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	writeText(observer.output, renderToolResult(sessionStyles{}, result, 120)+"\n")
}

// forwardEvent notes the event for the heartbeat, then prints a progress line of a phase service's own agent, or a
// notice from Forge itself.
func (observer *printObserver) forwardEvent(event types.Event) {
	if observer.heartbeat != nil {
		observer.heartbeat.NoteEvent(event)
	}
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	observer.phaseUsage.addEvent(event)
	if notice := noticeOfEvent(event); notice != "" {
		observer.endLineLocked()
		writeText(observer.output, SanitizeScreenText(notice)+"\n")
		return
	}
	line := subEventLine(event)
	if line != "" {
		writeText(observer.output, continueIndent+line+"\n")
	}
}

// printHeartbeat ends the streamed line and prints one heartbeat line.
func (observer *printObserver) printHeartbeat(beat types.HeartbeatBeat) {
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	observer.endLineLocked()
	writeText(observer.output, shared.HeartbeatText(beat)+"\n")
}

// startStreamLocked writes the header of a new stream when the kind changes. The caller holds mutex.
func (observer *printObserver) startStreamLocked(kind string, header string) {
	if observer.streamingKind == kind {
		return
	}
	observer.endLineLocked()
	observer.streamingKind = kind
	writeText(observer.output, header)
}

// endLine finishes a streamed line.
func (observer *printObserver) endLine() {
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	observer.endLineLocked()
}

// endLineLocked finishes a streamed line. The caller holds mutex.
func (observer *printObserver) endLineLocked() {
	if observer.streamingKind == "" {
		return
	}
	observer.streamingKind = ""
	writeText(observer.output, "\n")
}

// writeText writes to the output; a failed write to the user's terminal cannot be reported anywhere better.
func writeText(output io.Writer, text string) {
	_, _ = io.WriteString(output, SanitizeScreenText(text))
}
