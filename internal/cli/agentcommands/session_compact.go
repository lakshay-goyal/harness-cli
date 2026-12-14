package agentcommands

import (
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/types"
)

// handleCompactionFinished reports what /compact changed.
func (model *SessionModel) handleCompactionFinished(message types.CompactionFinishedMessage) tea.Cmd {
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
func compactionSummary(outcome types.CompactionOutcome) string {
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
