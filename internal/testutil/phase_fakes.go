package testutil

import (
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ContinuedPhasesRecorder is a real PhaseService that also writes down which running phases a service went on with.
type ContinuedPhasesRecorder struct {
	types.PhaseService
	Continued []sharedmodels.ProjectPhase
}

// ContinuePhase writes the phase down and passes the call on.
func (recorder *ContinuedPhasesRecorder) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	recorder.Continued = append(recorder.Continued, phase)
	return recorder.PhaseService.ContinuePhase(phase)
}
