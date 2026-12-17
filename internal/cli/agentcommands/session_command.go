// Package agentcommands is the bare `forge` command (ADR 0009): the interactive agent screen built on Bubble Tea,
// and `forge -p` for scripts.
package agentcommands

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
	"harness_cli/internal/version"
)

// Flags of the bare `forge` command.
const (
	printFlagName = "print"
	modelFlagName = "model"
)

// AttachSession makes the bare `forge` command start the agent: the interactive screen on a terminal, one prompt
// with -p for scripts, and the help when nothing is a terminal and no prompt is given.
func AttachSession(rootCommand *cobra.Command, services types.SessionServices) {
	rootCommand.Flags().StringP(printFlagName, "p", "", "run one prompt without the interactive screen and print what the agent does")
	rootCommand.Flags().String(modelFlagName, services.Model, "the model the agent thinks with (a Forge or OpenRouter model id)")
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
		printPrompt, err := command.Flags().GetString(printFlagName)
		if err != nil {
			return sharederrors.NewErrInvalidInput(printFlagName, err.Error())
		}
		return runPrintSession(command.Context(), command, launcher.services, model, printPrompt)
	}
	if !isTerminal(command.InOrStdin()) || !isTerminal(command.OutOrStdout()) {
		return command.Help()
	}
	return runInteractiveSession(command.Context(), command, launcher.services, model)
}

// runInteractiveSession runs the full-screen-width session until the user leaves.
func runInteractiveSession(ctx context.Context, command *cobra.Command, services types.SessionServices, model string) error {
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
		MemoryService:     services.MemoryService,
		ReflectOnExit:     services.ReflectOnExit,
	}
	program := tea.NewProgram(NewSessionModel(dependencies, sender),
		tea.WithInput(command.InOrStdin()), tea.WithOutput(command.OutOrStdout()), tea.WithContext(ctx))
	sender.program = program
	observer := ScreenObserver{Sender: sender}
	services.EventObserver.SetListener(observer.forwardEvent)
	defer services.EventObserver.SetListener(nil)
	_, err := program.Run()
	if err != nil && ctx.Err() == nil {
		return sharederrors.NewErrWritingPrompt(err)
	}
	return nil
}

// runPrintSession runs one prompt and prints what the agent does as plain lines. Questions are asked on the
// terminal; piped answers work too. The setup check runs first and never repairs anything with -p.
func runPrintSession(ctx context.Context, command *cobra.Command, services types.SessionServices, model string, prompt string) error {
	if services.SetupCheckService != nil {
		items := services.SetupCheckService.Check(ctx)
		if !shared.SetupCheckIsReady(items) {
			fmt.Fprintln(command.OutOrStdout(), sharedcommands.FormatSetupCheck(items))
			return sharederrors.NewErrSetupIncomplete(setupMissingProblems(items))
		}
	}
	session := services.AgentService.NewSession(model)
	prompter := sharedcommands.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout())
	observer := newPrintObserver(command.OutOrStdout())
	services.EventObserver.SetListener(observer.forwardEvent)
	defer services.EventObserver.SetListener(nil)
	err := services.AgentService.RunTurn(ctx, session, prompt, prompter, observer)
	observer.endLine()
	return err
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
		if !strings.HasPrefix(argument, "--"+modelFlagName+"=") {
			return false
		}
	}
	return isTerminal(os.Stdin) && isTerminal(os.Stdout)
}

// printObserver writes what the agent does as plain text, for `forge -p`.
type printObserver struct {
	output        io.Writer
	streamingKind string // "reasoning", "text" or "" when the last line is complete
}

// newPrintObserver builds the observer.
func newPrintObserver(output io.Writer) *printObserver {
	return &printObserver{output: output}
}

// ReasoningDelta prints reasoning under a "Thinking" line.
func (observer *printObserver) ReasoningDelta(text string) {
	observer.startStream("reasoning", glyphReasoning+" Thinking…\n")
	writeText(observer.output, text)
}

// TextDelta prints the answer behind a bullet.
func (observer *printObserver) TextDelta(text string) {
	observer.startStream("text", glyphBullet+" ")
	writeText(observer.output, text)
}

// ModelCallFinished ends the streamed line.
func (observer *printObserver) ModelCallFinished(*types.Session) {
	observer.endLine()
}

// ToolStarted prints the call.
func (observer *printObserver) ToolStarted(call types.ToolCall) {
	observer.endLine()
	writeText(observer.output, glyphBullet+" "+toolTitle(call.Name)+"("+toolArgumentsSummary(call.Arguments)+")\n")
}

// ToolFinished prints the first lines of the result.
func (observer *printObserver) ToolFinished(_ types.ToolCall, result types.ToolResult) {
	writeText(observer.output, renderToolResult(sessionStyles{}, result, 120)+"\n")
}

// forwardEvent prints a progress line of a phase service's own agent, or a notice from Forge itself.
func (observer *printObserver) forwardEvent(event types.Event) {
	if notice := noticeOfEvent(event); notice != "" {
		observer.endLine()
		writeText(observer.output, SanitizeScreenText(notice)+"\n")
		return
	}
	line := subEventLine(event)
	if line != "" {
		writeText(observer.output, continueIndent+line+"\n")
	}
}

// startStream writes the header of a new stream when the kind changes.
func (observer *printObserver) startStream(kind string, header string) {
	if observer.streamingKind == kind {
		return
	}
	observer.endLine()
	observer.streamingKind = kind
	writeText(observer.output, header)
}

// endLine finishes a streamed line.
func (observer *printObserver) endLine() {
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
