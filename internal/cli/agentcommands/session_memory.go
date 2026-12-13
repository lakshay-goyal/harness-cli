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
	afterReflectionNothing = iota
	afterReflectionClear
	afterReflectionQuit
)

// The /memory sub-commands and their usage lines.
const (
	memorySubcommandRemember = "remember"
	memorySubcommandForget   = "forget"
	memorySubcommandReflect  = "reflect"
	memorySubcommandShow     = "show"
	rememberUsage            = "Usage: /memory remember <global|project> <fact|procedure> <name>: <description>"
	forgetUsage              = "Usage: /memory forget <global|project> <fact|procedure> <name>"
	memoryOffNotice          = "Memory is off in this session."
	// memoryAddressFieldCount is how many words come before the name: the sub-command, the scope and the kind.
	memoryAddressFieldCount = 3
)

// reflectionFinishedMessage is sent when the end-of-session reflection returns.
type reflectionFinishedMessage struct {
	outcome agent.ReflectionOutcome
	err     error
	next    int // afterReflectionNothing, afterReflectionClear or afterReflectionQuit
}

// reflectionIsDue reports whether leaving or /clear should reflect first: reflection is on, the person is logged in
// and sent a prompt since the last reflection.
func (model *sessionModel) reflectionIsDue() bool {
	return model.dependencies.reflectOnExit && model.loggedIn && model.session.TurnCount > model.session.ReflectedTurnCount
}

// startReflection runs the reflection on its own goroutine, like a turn, so Esc or Ctrl-C can stop it.
func (model *sessionModel) startReflection(next int) tea.Cmd {
	reflectionContext, cancel := model.dependencies.newTurnContext()
	model.busy = true
	model.turnStartedAt = time.Now()
	model.cancelTurn = cancel
	model.print(renderNotice(model.styles, "Reviewing this conversation for memory changes… (esc to skip)"))
	agentService := model.dependencies.agentService
	session := model.session
	prompter := newScreenPrompter(reflectionContext, model.sender)
	reflect := func() tea.Msg {
		outcome, err := agentService.ReflectOnSession(reflectionContext, session, prompter)
		return reflectionFinishedMessage{outcome: outcome, err: err, next: next}
	}
	return tea.Batch(reflect, spinnerTick())
}

// handleReflectionFinished reports what the reflection changed, then clears or quits when that was asked.
func (model *sessionModel) handleReflectionFinished(message reflectionFinishedMessage) tea.Cmd {
	model.busy = false
	model.closeQuestion()
	model.switchToPendingModel()
	if model.cancelTurn != nil {
		model.cancelTurn()
		model.cancelTurn = nil
	}
	model.usage = model.session.Usage
	model.printReflectionOutcome(message)
	switch message.next {
	case afterReflectionClear:
		model.clearConversation()
	case afterReflectionQuit:
		model.quitAfterPrinted = true
	}
	return nil
}

// printReflectionOutcome prints one line about the reflection, plus one per refused change.
func (model *sessionModel) printReflectionOutcome(message reflectionFinishedMessage) {
	var cancelledError *agenterrors.ErrAgentTurnCancelled
	if errors.As(message.err, &cancelledError) {
		model.print(renderNotice(model.styles, "Skipped saving to memory."))
		return
	}
	if message.err != nil {
		model.print(renderErrorLine(model.styles, message.err.Error()))
		return
	}
	model.print(renderNotice(model.styles, reflectionSummary(message.outcome)))
	for _, refused := range message.outcome.Refused {
		model.print(renderNotice(model.styles, "  not saved: "+refused))
	}
}

// reflectionSummary says in one line what the reflection changed.
func reflectionSummary(outcome agent.ReflectionOutcome) string {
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
func (model *sessionModel) runMemoryCommand(arguments string) tea.Cmd {
	memoryService := model.dependencies.memoryService
	if memoryService == nil {
		model.print(renderNotice(model.styles, memoryOffNotice))
		return nil
	}
	subcommand, _, _ := strings.Cut(arguments, " ")
	switch subcommand {
	case "", memorySubcommandShow:
		model.print(renderNotice(model.styles, renderMemoryOverview(memoryService.MemoryOverview())))
	case memorySubcommandRemember:
		model.rememberFromCommand(memoryService, arguments)
	case memorySubcommandForget:
		model.forgetFromCommand(memoryService, arguments)
	case memorySubcommandReflect:
		return model.reflectNow()
	default:
		model.print(renderErrorLine(model.styles, "Unknown /memory command "+subcommand+". Type /help for the list."))
	}
	return nil
}

// rememberFromCommand saves "/memory remember <scope> <kind> <name>: <description>".
func (model *sessionModel) rememberFromCommand(memoryService agent.MemoryService, arguments string) {
	scope, kind, rest, found := splitMemoryAddress(arguments)
	name, description, hasDescription := strings.Cut(rest, ":")
	if !found || !hasDescription {
		model.print(renderErrorLine(model.styles, rememberUsage))
		return
	}
	request := requests.RememberMemoryRequest{Scope: scope, Kind: kind, Name: strings.TrimSpace(name), Description: strings.TrimSpace(description)}
	replaced, err := memoryService.Remember(request)
	if err != nil {
		model.print(renderErrorLine(model.styles, err.Error()))
		return
	}
	verb := "Saved"
	if replaced {
		verb = "Updated"
	}
	model.print(renderNotice(model.styles, verb+" "+scope+" "+kind+" "+request.Name+". New sessions start with it."))
}

// forgetFromCommand deletes "/memory forget <scope> <kind> <name>".
func (model *sessionModel) forgetFromCommand(memoryService agent.MemoryService, arguments string) {
	scope, kind, name, found := splitMemoryAddress(arguments)
	if !found || strings.TrimSpace(name) == "" {
		model.print(renderErrorLine(model.styles, forgetUsage))
		return
	}
	if err := memoryService.Forget(requests.ForgetMemoryRequest{Scope: scope, Kind: kind, Name: strings.TrimSpace(name)}); err != nil {
		model.print(renderErrorLine(model.styles, err.Error()))
		return
	}
	model.print(renderNotice(model.styles, "Forgot "+scope+" "+kind+" "+strings.TrimSpace(name)+"."))
}

// reflectNow runs the reflection on demand, whether or not reflection on exit is on.
func (model *sessionModel) reflectNow() tea.Cmd {
	if !model.loggedIn {
		model.print(renderErrorLine(model.styles, "Not logged in. Type /login to save your OpenRouter API key."))
		return nil
	}
	if model.session.TurnCount <= model.session.ReflectedTurnCount {
		model.print(renderNotice(model.styles, "Nothing new to save to memory."))
		return nil
	}
	return model.startReflection(afterReflectionNothing)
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
