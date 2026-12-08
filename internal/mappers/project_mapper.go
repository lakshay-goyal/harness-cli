// Package mappers converts data between layers using small named functions.
//
// request -> model  (when we create something)
// model   -> DTO    (when we show something)
package mappers

import (
	"time"

	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
	"harness_cli/internal/requests"
)

// displayTimeFormat is how dates are shown to the user.
const displayTimeFormat = "2006-01-02 15:04 MST"

// noGateDecision is the latest decision shown for a gate that has no record yet.
const noGateDecision = "none"

// ToNewProjectState builds a brand-new project state from an init request:
// phase intake, all eight phases pending, no gate decisions and no cost.
func ToNewProjectState(request requests.InitProjectRequest, createdAt time.Time) *models.ProjectState {
	phaseRecords := map[models.ProjectPhase]models.PhaseRecord{}
	for _, phaseGate := range models.PipelinePhases() {
		phaseRecords[phaseGate.Phase] = models.PhaseRecord{Status: models.PhaseStatusPending, Attempts: 0}
	}

	return &models.ProjectState{
		SchemaVersion: models.CurrentProjectStateSchemaVersion,
		Name:          request.Name,
		Goal:          request.Goal,
		Phase:         models.PhaseIntake,
		Phases:        phaseRecords,
		Gates:         []models.GateRecord{},
		BuildCostUSD:  0,
		CreatedAt:     createdAt,
		UpdatedAt:     createdAt,
	}
}

// ToProjectStatusDTO turns a saved project state into what the user sees.
func ToProjectStatusDTO(state *models.ProjectState) dtos.ProjectStatusDTO {
	return dtos.ProjectStatusDTO{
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
func toPhaseStatusDTOs(state *models.ProjectState) []dtos.PhaseStatusDTO {
	rows := []dtos.PhaseStatusDTO{}
	for _, phaseGate := range models.PipelinePhases() {
		record, found := state.Phases[phaseGate.Phase]
		if !found {
			record = models.PhaseRecord{Status: models.PhaseStatusPending}
		}
		rows = append(rows, dtos.PhaseStatusDTO{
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
func latestDecisionText(gate models.GateName, gateRecords []models.GateRecord) string {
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
func toGateDecisionDTOs(gateRecords []models.GateRecord) []dtos.GateDecisionDTO {
	rows := []dtos.GateDecisionDTO{}
	for _, gateRecord := range gateRecords {
		rows = append(rows, dtos.GateDecisionDTO{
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
