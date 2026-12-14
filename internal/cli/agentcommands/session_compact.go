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

// compactLosslessArgument makes /compact run only the steps that lose nothing.
const compactLosslessArgument = "lossless"

// CompactionFinishedMessage is sent when /compact returns.
type CompactionFinishedMessage struct {
	Outcome agent.CompactionOutcome
	Err     error
}

// runCompactCommand runs "/compact", "/compact lossless" or "/compact <what to keep>" on its own goroutine, like a
// turn, so Esc can stop the summary call. arguments is everything after "/compact".
func (model *SessionModel) runCompactCommand(arguments string) tea.Cmd {
	request := requests.CompactConversationRequest{Focus: arguments}
	if strings.EqualFold(arguments, compactLosslessArgument) {
		request = requests.CompactConversationRequest{LosslessOnly: true}
	}
	if err := request.Validate(); err != nil {
		model.Print(renderErrorLine(model.styles, err.Error()))
		return nil
	}
	if !request.LosslessOnly && !model.LoggedIn {
		model.Print(renderErrorLine(model.styles, "Not logged in. Type /login, or use /compact lossless (no model call)."))
		return nil
	}
	compactionContext, cancel := model.Dependencies.NewTurnContext()
	model.Busy = true
	model.turnStartedAt = time.Now()
	model.CancelTurn = cancel
	model.Print(renderNotice(model.styles, "Compacting the conversation… (esc to stop)"))
	agentService := model.Dependencies.AgentService
	session := model.Session
	compact := func() tea.Msg {
		outcome, err := agentService.CompactSession(compactionContext, session, request)
		return CompactionFinishedMessage{Outcome: outcome, Err: err}
	}
	return tea.Batch(compact, spinnerTick())
}

// handleCompactionFinished reports what /compact changed.
func (model *SessionModel) handleCompactionFinished(message CompactionFinishedMessage) tea.Cmd {
	model.Busy = false
	if model.CancelTurn != nil {
		model.CancelTurn()
		model.CancelTurn = nil
	}
	model.switchToPendingModel()
	model.Usage = model.Session.Usage
	var cancelledError *agenterrors.ErrAgentTurnCancelled
	switch {
	case errors.As(message.Err, &cancelledError):
		model.Print(renderNotice(model.styles, "Stopped before the summary. "+compactionSummary(message.Outcome)))
	case message.Err != nil:
		model.Print(renderErrorLine(model.styles, message.Err.Error()))
		model.Print(renderNotice(model.styles, compactionSummary(message.Outcome)))
	default:
		model.Print(renderNotice(model.styles, compactionSummary(message.Outcome)))
	}
	return nil
}

// compactionSummary says what each kind of step did, lossless first, with the size before and after.
func compactionSummary(outcome agent.CompactionOutcome) string {
	if outcome.Skipped {
		return "Nothing to compact yet."
	}
	lines := []string{
		fmt.Sprintf("Context: ~%s → ~%s tokens", compactNumber(outcome.TokensBefore), compactNumber(outcome.TokensAfter)),
		fmt.Sprintf("  lossless: %s characters tidied · %d duplicate results kept once · %d results moved to .forge/context/",
			compactNumber(outcome.CharactersTidied), outcome.Deduplicated, outcome.Offloaded),
		fmt.Sprintf("  lossy:    %d results cleared · %d older messages summarized", outcome.Cleared, outcome.SummarizedMessages),
	}
	return strings.Join(lines, "\n")
}
