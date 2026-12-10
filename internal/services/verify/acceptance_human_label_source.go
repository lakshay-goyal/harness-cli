package verify

import (
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
)

// acceptanceHumanLabelSource gives the holistic judge (S48) the user's labels from forge accept (S49).
type acceptanceHumanLabelSource struct {
	acceptanceRepository verifyrepositories.AcceptanceRepository
}

// NewAcceptanceHumanLabelSource returns a HumanLabelSource that reads S49's labels.jsonl.
func NewAcceptanceHumanLabelSource(acceptanceRepository verifyrepositories.AcceptanceRepository) HumanLabelSource {
	return &acceptanceHumanLabelSource{acceptanceRepository: acceptanceRepository}
}

// FindHumanLabels returns the labels of the run's newest session, in file order.
func (source *acceptanceHumanLabelSource) FindHumanLabels(simulationRunID string) ([]HumanLabel, error) {
	// 1. Load every label from the file.
	allLabels, err := source.acceptanceRepository.FindAcceptanceLabels()
	if err != nil {
		return nil, err
	}
	// 2. Find the highest session number this run has.
	newestSession, runHasLabels := findNewestSession(allLabels, simulationRunID)
	humanLabels := []HumanLabel{}
	if !runHasLabels {
		return humanLabels, nil
	}
	// 3. Keep only that session's labels, in file order.
	for _, label := range allLabels {
		if label.SimulationRunID == simulationRunID && label.Session == newestSession {
			humanLabels = append(humanLabels, HumanLabel{OutputID: label.OutputID, Accepted: label.Accepted})
		}
	}
	return humanLabels, nil
}

// findNewestSession returns the highest session of one run, and false when the run has no label.
func findNewestSession(labels []verifymodels.AcceptanceLabel, simulationRunID string) (int, bool) {
	newestSession := 0
	runHasLabels := false
	for _, label := range labels {
		if label.SimulationRunID != simulationRunID {
			continue
		}
		if !runHasLabels || label.Session > newestSession {
			newestSession = label.Session
			runHasLabels = true
		}
	}
	return newestSession, runHasLabels
}
