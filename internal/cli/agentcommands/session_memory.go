package agentcommands

import (
	"errors"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/agent"
)

// What the screen does when a reflection finishes.
const (
	AfterReflectionNothing = iota
	afterReflectionClear
	AfterReflectionQuit
)

// The /memory sub-commands and their usage lines.
const (
	memorySubcommandRemember = "remember"
	memorySubcommandForget   = "forget"
	memorySubcommandReflect  = "reflect"
	memorySubcommandShow     = "show"
	RememberUsage            = "Usage: /memory remember <global|project> <fact|procedure> <name>: <description>"
	ForgetUsage              = "Usage: /memory forget <global|project> <fact|procedure> <name>"
	MemoryOffNotice          = "Memory is off in this session."
	// memoryAddressFieldCount is how many words come before the name: the sub-command, the scope and the kind.
	memoryAddressFieldCount = 3
)

// ReflectionFinishedMessage is sent when the end-of-session reflection returns.
type ReflectionFinishedMessage struct {
	Outcome agent.ReflectionOutcome
	Err     error
	Next    int // afterReflectionNothing, afterReflectionClear or afterReflectionQuit
}

// reflectionIsDue reports whether leaving or /clear should reflect first: reflection is on, the person is logged in
// and sent a prompt since the last reflection.
func (model *SessionModel) reflectionIsDue() bool {
	return model.Dependencies.ReflectOnExit && model.LoggedIn && model.Session.TurnCount > model.Session.ReflectedTurnCount
}

// startReflection runs the reflection on its own goroutine, like a turn, so Esc or Ctrl-C can stop it.
func (model *SessionModel) startReflection(next int) tea.Cmd {
	reflectionContext, cancel := model.Dependencies.NewTurnContext()
	model.Busy = true
	model.turnStartedAt = time.Now()
	model.CancelTurn = cancel
	model.Print(renderNotice(model.styles, "Reviewing this conversation for memory changes… (esc to skip)"))
	agentService := model.Dependencies.AgentService
	session := model.Session
	prompter := NewScreenPrompter(reflectionContext, model.Sender)
	reflect := func() tea.Msg {
		outcome, err := agentService.ReflectOnSession(reflectionContext, session, prompter)
		return ReflectionFinishedMessage{Outcome: outcome, Err: err, Next: next}
	}
	return tea.Batch(reflect, spinnerTick())
}

// handleReflectionFinished reports what the reflection changed, then clears or quits when that was asked.
func (model *SessionModel) handleReflectionFinished(message ReflectionFinishedMessage) tea.Cmd {
	model.Busy = false
	model.closeQuestion()
	model.switchToPendingModel()
	if model.CancelTurn != nil {
		model.CancelTurn()
		model.CancelTurn = nil
	}
	model.Usage = model.Session.Usage
	model.printReflectionOutcome(message)
	switch message.Next {
	case afterReflectionClear:
		model.clearConversation()
	case AfterReflectionQuit:
		model.QuitAfterPrinted = true
	}
	return nil
}

// printReflectionOutcome prints one line about the reflection, plus one per refused change.
func (model *SessionModel) printReflectionOutcome(message ReflectionFinishedMessage) {
	var cancelledError *agenterrors.ErrAgentTurnCancelled
	if errors.As(message.Err, &cancelledError) {
		model.Print(renderNotice(model.styles, "Skipped saving to memory."))
		return
	}
	if message.Err != nil {
		model.Print(renderErrorLine(model.styles, message.Err.Error()))
		return
	}
	model.Print(renderNotice(model.styles, ReflectionSummary(message.Outcome)))
	for _, refused := range message.Outcome.Refused {
		model.Print(renderNotice(model.styles, "  not saved: "+refused))
	}
}

// ReflectionSummary says in one line what the reflection changed.
func ReflectionSummary(outcome agent.ReflectionOutcome) string {
	if outcome.Skipped {
		return "Nothing new to save to memory."
	}
	changed := outcome.Saved + outcome.Updated + outcome.Forgotten
	if changed == 0 && outcome.Declined == 0 {
		return "Memory unchanged: nothing in this conversation needed remembering."
	}
	summary := fmt.Sprintf("Memory: %d saved, %d updated, %d forgotten", outcome.Saved, outcome.Updated, outcome.Forgotten)
	if outcome.Declined > 0 {
		summary += fmt.Sprintf(", %d declined", outcome.Declined)
	}
	return summary + ". See /memory."
}

// runMemoryCommand runs /memory and its sub-commands. arguments is everything after "/memory".
func (model *SessionModel) runMemoryCommand(arguments string) tea.Cmd {
	memoryService := model.Dependencies.MemoryService
	if memoryService == nil {
		model.Print(renderNotice(model.styles, MemoryOffNotice))
		return nil
	}
	subcommand, _, _ := strings.Cut(arguments, " ")
	switch subcommand {
	case "", memorySubcommandShow:
		model.Print(renderNotice(model.styles, renderMemoryOverview(memoryService.MemoryOverview())))
	case memorySubcommandRemember:
		model.rememberFromCommand(memoryService, arguments)
	case memorySubcommandForget:
		model.forgetFromCommand(memoryService, arguments)
	case memorySubcommandReflect:
		return model.reflectNow()
	default:
		model.Print(renderErrorLine(model.styles, "Unknown /memory command "+subcommand+". Type /help for the list."))
	}
	return nil
}

// rememberFromCommand saves "/memory remember <scope> <kind> <name>: <description>".
func (model *SessionModel) rememberFromCommand(memoryService agent.MemoryService, arguments string) {
	scope, kind, rest, found := splitMemoryAddress(arguments)
	name, description, hasDescription := strings.Cut(rest, ":")
	if !found || !hasDescription {
		model.Print(renderErrorLine(model.styles, RememberUsage))
		return
	}
	request := requests.RememberMemoryRequest{Scope: scope, Kind: kind, Name: strings.TrimSpace(name), Description: strings.TrimSpace(description)}
	replaced, err := memoryService.Remember(request)
	if err != nil {
		model.Print(renderErrorLine(model.styles, err.Error()))
		return
	}
	verb := "Saved"
	if replaced {
		verb = "Updated"
	}
	model.Print(renderNotice(model.styles, verb+" "+scope+" "+kind+" "+request.Name+". New sessions start with it."))
}

// forgetFromCommand deletes "/memory forget <scope> <kind> <name>".
func (model *SessionModel) forgetFromCommand(memoryService agent.MemoryService, arguments string) {
	scope, kind, name, found := splitMemoryAddress(arguments)
	if !found || strings.TrimSpace(name) == "" {
		model.Print(renderErrorLine(model.styles, ForgetUsage))
		return
	}
	if err := memoryService.Forget(requests.ForgetMemoryRequest{Scope: scope, Kind: kind, Name: strings.TrimSpace(name)}); err != nil {
		model.Print(renderErrorLine(model.styles, err.Error()))
		return
	}
	model.Print(renderNotice(model.styles, "Forgot "+scope+" "+kind+" "+strings.TrimSpace(name)+"."))
}

// reflectNow runs the reflection on demand, whether or not reflection on exit is on.
func (model *SessionModel) reflectNow() tea.Cmd {
	if !model.LoggedIn {
		model.Print(renderErrorLine(model.styles, "Not logged in. Type /login to save your OpenRouter API key."))
		return nil
	}
	if model.Session.TurnCount <= model.Session.ReflectedTurnCount {
		model.Print(renderNotice(model.styles, "Nothing new to save to memory."))
		return nil
	}
	return model.startReflection(AfterReflectionNothing)
}

// splitMemoryAddress reads "<sub-command> <scope> <kind> <rest…>" and returns scope, kind and the rest as typed.
func splitMemoryAddress(arguments string) (string, string, string, bool) {
	fields := strings.SplitN(strings.TrimSpace(arguments), " ", memoryAddressFieldCount+1)
	if len(fields) <= memoryAddressFieldCount {
		return "", "", "", false
	}
	return fields[1], fields[2], fields[3], true
}

// renderMemoryOverview draws every memory file with its entries, the folders and the newest episodes.
func renderMemoryOverview(overview agent.MemoryOverview) string {
	var text strings.Builder
	text.WriteString("Memory")
	if overview.GlobalFolder != "" {
		text.WriteString("\n  global:  " + overview.GlobalFolder)
	}
	text.WriteString("\n  project: " + overview.ProjectFolder + "\n")
	text.WriteString(agent.RenderMemoryNotes(overview))
	fmt.Fprintf(&text, "\n## Recent sessions (%d saved in episodes.jsonl)\n", overview.EpisodeCount)
	if len(overview.RecentEpisodes) == 0 {
		text.WriteString("- (no earlier sessions)\n")
	}
	for _, episode := range overview.RecentEpisodes {
		text.WriteString(episode + "\n")
	}
	text.WriteString("\nEdit the files by hand, or use /memory remember and /memory forget.")
	return text.String()
}
