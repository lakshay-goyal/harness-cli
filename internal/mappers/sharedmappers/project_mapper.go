package sharedmappers

import (
	"time"

	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// displayTimeFormat is how dates are shown to the user.
const displayTimeFormat = "2006-01-02 15:04 MST"

// noGateDecision is the latest decision shown for a gate that has no record yet.
const noGateDecision = "none"

// ToNewProjectState builds a brand-new project state from an init request:
// phase intake, all eight phases pending, no gate decisions and no cost.
func ToNewProjectState(request requests.InitProjectRequest, createdAt time.Time) *sharedmodels.ProjectState {
	phaseRecords := map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{}
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		phaseRecords[phaseGate.Phase] = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPending, Attempts: 0}
	}

	return &sharedmodels.ProjectState{
		SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion,
		Name:          request.Name,
		Goal:          request.Goal,
		Phase:         sharedmodels.PhaseIntake,
		Phases:        phaseRecords,
		Gates:         []sharedmodels.GateRecord{},
		BuildCostUSD:  0,
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}
}

// ToProjectStatusDTO turns a saved project state into what the user sees.
func ToProjectStatusDTO(state *sharedmodels.ProjectState) shareddtos.ProjectStatusDTO {
	return shareddtos.ProjectStatusDTO{
		Name:         state.Name,
		Goal:         state.Goal,
		Phase:        string(state.Phase),
		CreatedAt:    state.CreatedAt.Format(displayTimeFormat),
		UpdatedAt:    state.UpdatedAt.Format(displayTimeFormat),
		BuildCostUSD: state.BuildCostUSD,
		Phases:       toPhaseStatusDTOs(state),
		Gates:        toGateDecisionDTOs(state.Gates),
	}
}

// toPhaseStatusDTOs builds one row per phase in pipeline order. A phase missing from the
// file shows as pending with 0 attempts; any other stored status is shown as it is.
func toPhaseStatusDTOs(state *sharedmodels.ProjectState) []shareddtos.PhaseStatusDTO {
	rows := []shareddtos.PhaseStatusDTO{}
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		record, found := state.Phases[phaseGate.Phase]
		if !found {
			record = sharedmodels.PhaseRecord{Status: sharedmodels.PhaseStatusPending}
		}
		rows = append(rows, shareddtos.PhaseStatusDTO{
			Phase:          string(phaseGate.Phase),
			Status:         string(record.Status),
			Attempts:       record.Attempts,
			Gate:           string(phaseGate.Gate),
			LatestDecision: latestDecisionText(phaseGate.Gate, state.Gates),
			StartedAt:      formatOptionalTime(record.StartedAt),
			ResumedAt:      formatOptionalTime(record.ResumedAt),
			FinishedAt:     formatOptionalTime(record.FinishedAt),
			BlockedReason:  record.BlockedReason,
		})
	}
	return rows
}

// latestDecisionText describes the newest record of a gate, for example "approved by user".
// It is "none" without a record and "" for a phase that has no gate.
func latestDecisionText(gate sharedmodels.GateName, gateRecords []sharedmodels.GateRecord) string {
	if gate == "" {
		return ""
	}
	latestText := noGateDecision
	for _, gateRecord := range gateRecords {
		if gateRecord.Gate == gate {
			latestText = gateRecord.Decision + " by " + gateRecord.DecidedBy
		}
	}
	return latestText
}

// toGateDecisionDTOs copies every gate record, oldest first. It is never nil, so JSON shows [].
func toGateDecisionDTOs(gateRecords []sharedmodels.GateRecord) []shareddtos.GateDecisionDTO {
	rows := []shareddtos.GateDecisionDTO{}
	for _, gateRecord := range gateRecords {
		rows = append(rows, shareddtos.GateDecisionDTO{
			Gate:      string(gateRecord.Gate),
			Decision:  gateRecord.Decision,
			DecidedBy: gateRecord.DecidedBy,
			DecidedAt: gateRecord.DecidedAt.Format(displayTimeFormat),
			Note:      gateRecord.Note,
		})
	}
	return rows
}

// formatOptionalTime shows a time in the display format, or "" when it is not set.
func formatOptionalTime(moment *time.Time) string {
	if moment == nil {
		return ""
	}
	return moment.Format(displayTimeFormat)
}
