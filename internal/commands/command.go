// Package commands holds every slash command of the `forge` agent session. Each command lives in its own file and
// declares its name, aliases and help lines; All and Lookup are the one registry the session dispatches through.
package commands

import (
	"strings"

	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

// Host is the session screen a slash command acts on.
type Host interface {
	PrintNotice(message string)
	PrintError(message string)
	SessionState() *types.Session
	SessionUsage() types.SessionUsage
	IsLoggedIn() bool
	ToolNames() []string
	MemoryService() types.MemoryService
	ReflectionIsDue() bool
	ClearConversation()
	OpenLogin()
	RunSetupCheck()
}

// Action is the asynchronous work a command asks the screen to start.
type Action int

const (
	// ActionNone means the command only printed something.
	ActionNone Action = iota
	// ActionQuit leaves the session, reflecting first when a reflection is due.
	ActionQuit
	// ActionReflection runs the reflection now; ReflectionNext says what to do when it finishes.
	ActionReflection
	// ActionCompaction runs the compaction in Compaction.
	ActionCompaction
	// ActionResume shows the saved chats to pick from.
	ActionResume
)

// Result is what a command asks the screen to do after it has printed its answer.
type Result struct {
	Action         Action
	ReflectionNext int
	Compaction     requests.CompactConversationRequest
}

// Command is one slash command: what it is called, how /help lists it, and what it runs.
type Command struct {
	Name      string
	Aliases   []string
	HelpLines []string
	Run       func(host Host, arguments string) Result
}

// All returns every slash command in the order /help lists them.
func All() []Command {
	return []Command{
		newHelpCommand(),
		newLoginCommand(),
		newSetupCommand(),
		newModelCommand(),
		newModelsCommand(),
		newEffortCommand(),
		newDifficultyCommand(),
		newToolsCommand(),
		newCostCommand(),
		newLogsCommand(),
		newMemoryCommand(),
		newCompactCommand(),
		newClearCommand(),
		newResumeCommand(),
		newExitCommand(),
	}
}

// Lookup finds the command with name or alias. It reports false when the registry has no such command.
func Lookup(name string) (Command, bool) {
	for _, slashCommand := range All() {
		if slashCommand.Name == name {
			return slashCommand, true
		}
		for _, alias := range slashCommand.Aliases {
			if alias == name {
				return slashCommand, true
			}
		}
	}
	return Command{}, false
}

// HelpText is what /help prints: every command's help lines, then the keys.
func HelpText() string {
	lines := []string{"Commands"}
	for _, slashCommand := range All() {
		lines = append(lines, slashCommand.HelpLines...)
	}
	lines = append(lines, "", "Keys", helpKeys)
	return strings.Join(lines, "\n")
}

// helpKeys lists the keys under the slash command list.
const helpKeys = `  enter              send            ctrl+j / alt+enter   new line
  esc                interrupt       ↑ / ↓                earlier prompts
  ctrl+c             clear, or press twice to leave`

// EchoedLine is the slash command as it is shown in the scrollback. For /memory remember only the first words
// are shown: the name and description may hold a secret that memory is about to refuse, and the scrollback must
// never keep one (like the /login key).
func EchoedLine(fields []string) string {
	isRemember := len(fields) > 1 && fields[0] == "/memory" && fields[1] == memorySubcommandRemember
	if isRemember && len(fields) > memoryAddressFieldCount+1 {
		return strings.Join(fields[:memoryAddressFieldCount+1], " ") + " …"
	}
	return strings.Join(fields, " ")
}
