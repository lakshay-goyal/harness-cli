package agentcommands

import (
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
)

// SetDifficulty changes the saved difficulty number from the /difficulty command (Go only, no model call).
func (model *SessionModel) SetDifficulty(number int) error {
	if model.Dependencies.PhaseService == nil {
		return nil
	}
	previousNumber := model.CurrentDifficulty()
	if model.Session != nil && model.Session.DifficultyNumber != 0 {
		previousNumber = model.Session.DifficultyNumber
	}
	if err := intake.SetUserDifficulty(model.Dependencies.PhaseService, number); err != nil {
		return err
	}
	if model.Session != nil {
		if !model.Session.ReasoningEffortSetByUser && model.Session.ReasoningEffort == shared.ChatEffortForNumber(previousNumber) {
			model.Session.ReasoningEffort = shared.ChatEffortForNumber(number)
		}
		model.Session.DifficultyNumber = number
	}
	return nil
}

// CurrentDifficulty returns the saved difficulty number, or 3 when none was saved yet.
func (model *SessionModel) CurrentDifficulty() int {
	if model.Dependencies.PhaseService == nil {
		return 3
	}
	state, err := model.Dependencies.PhaseService.CurrentState()
	if err != nil || state == nil || state.Difficulty == nil || state.Difficulty.Number < 1 || state.Difficulty.Number > 5 {
		return 3
	}
	return state.Difficulty.Number
}
