package agentcommands

import (
	"harness_cli/internal/services/intake"
)

// SetDifficulty changes the saved difficulty number from the /difficulty command (Go only, no model call).
func (model *SessionModel) SetDifficulty(number int) error {
	if model.Dependencies.PhaseService == nil {
		return nil
	}
	return intake.SetUserDifficulty(model.Dependencies.PhaseService, number)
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
