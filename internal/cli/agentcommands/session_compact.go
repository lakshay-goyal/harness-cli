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

// compactionFinishedMessage is sent when /compact returns.
type compactionFinishedMessage struct {
	outcome agent.CompactionOutcome
	err     error
}

// runCompactCommand runs "/compact", "/compact lossless" or "/compact <what to keep>" on its own goroutine, like a
// turn, so Esc can stop the summary call. arguments is everything after "/compact".
func (model *sessionModel) runCompactCommand(arguments string) tea.Cmd {
	request := requests.CompactConversationRequest{Focus: arguments}
	if strings.EqualFold(arguments, compactLosslessArgument) {
		request = requests.CompactConversationRequest{LosslessOnly: true}
	}
	if err := request.Validate(); err != nil {
		model.print(renderErrorLine(model.styles, err.Error()))
		return nil
	}
	if !request.LosslessOnly && !model.loggedIn {
		model.print(renderErrorLine(model.styles, "Not logged in. Type /login, or use /compact lossless (no model call)."))
		return nil
	}
	compactionContext, cancel := model.dependencies.newTurnContext()
	model.busy = true
	model.turnStartedAt = time.Now()
	model.cancelTurn = cancel
	model.print(renderNotice(model.styles, "Compacting the conversation… (esc to stop)"))
	agentService := model.dependencies.agentService
	session := model.session
	compact := func() tea.Msg {
		outcome, err := agentService.CompactSession(compactionContext, session, request)
		return compactionFinishedMessage{outcome: outcome, err: err}
	}
	return tea.Batch(compact, spinnerTick())
}

// handleCompactionFinished reports what /compact changed.
func (model *sessionModel) handleCompactionFinished(message compactionFinishedMessage) tea.Cmd {
	model.busy = false
	if model.cancelTurn != nil {
		model.cancelTurn()
		model.cancelTurn = nil
	}
	model.switchToPendingModel()
	model.usage = model.session.Usage
	var cancelledError *agenterrors.ErrAgentTurnCancelled
	switch {
	case errors.As(message.err, &cancelledError):
		model.print(renderNotice(model.styles, "Stopped before the summary. "+compactionSummary(message.outcome)))
	case message.err != nil:
		model.print(renderErrorLine(model.styles, message.err.Error()))
		model.print(renderNotice(model.styles, compactionSummary(message.outcome)))
	default:
		model.print(renderNotice(model.styles, compactionSummary(message.outcome)))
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
