package shared

import "harness_cli/internal/types"

// candidateCostRecorder counts every model call of an update's candidate in the live project and in the candidate. The
// live project keeps the cost also when the candidate is thrown away. The candidate's own total is what its verify
// report shows.
type candidateCostRecorder struct {
	live      types.BuildCostRecorder
	candidate types.BuildCostRecorder
}

// NewCandidateCostRecorder returns a BuildCostRecorder that counts in both projects, the live one first.
func NewCandidateCostRecorder(live types.BuildCostRecorder, candidate types.BuildCostRecorder) types.BuildCostRecorder {
	return candidateCostRecorder{live: live, candidate: candidate}
}

// AddBuildCost adds the cost to both projects.
func (recorder candidateCostRecorder) AddBuildCost(costUSD float64, isEstimate bool) error {
	if err := recorder.live.AddBuildCost(costUSD, isEstimate); err != nil {
		return err
	}
	return recorder.candidate.AddBuildCost(costUSD, isEstimate)
}

// AddUnknownCostTokens adds the tokens without a price to both projects.
func (recorder candidateCostRecorder) AddUnknownCostTokens(tokens int) error {
	if err := recorder.live.AddUnknownCostTokens(tokens); err != nil {
		return err
	}
	return recorder.candidate.AddUnknownCostTokens(tokens)
}

// AddCodexUsage counts the Codex call in both projects.
func (recorder candidateCostRecorder) AddCodexUsage(tokens int) error {
	if err := recorder.live.AddCodexUsage(tokens); err != nil {
		return err
	}
	return recorder.candidate.AddCodexUsage(tokens)
}
