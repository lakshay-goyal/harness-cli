package verify_test

import (
	"slices"
	"testing"

	"harness_cli/internal/models/sharedmodels"
)

// D102 point 2: forge accept goes on with a simulation that still runs, so the events get their phase_started again when
// the last command was cancelled. A phase that does not run is started instead.
func TestCollectAcceptanceContinuesARunningSimulation(t *testing.T) {
	for status, expected := range map[sharedmodels.PhaseStatus][]sharedmodels.ProjectPhase{
		sharedmodels.PhaseStatusRunning: {sharedmodels.PhaseSimulate},
		sharedmodels.PhaseStatusPending: nil,
	} {
		setup := newAcceptanceSetup(t)
		setup.phase.simulateStatus = status

		_, err := setup.collect(acceptanceTestRunID)

		if err != nil || !slices.Equal(setup.phase.continued, expected) {
			t.Errorf("status %s: expected the continued phases %v, got %v (%v)", status, expected, setup.phase.continued, err)
		}
	}
}
