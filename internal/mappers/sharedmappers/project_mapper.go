package sharedmappers

import (
	"fmt"
	"time"

	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// displayTimeFormat is how dates are shown to the user.
const displayTimeFormat = "2006-01-02 15:04 MST"

// noGateDecision is the latest decision shown for a gate that has no record yet.
const noGateDecision = "none"

// The texts of forge init's git line and FORGE.md line (D25). The three with a value are format strings.
const (
	gitInitializedLineFormat    = "Git: initialized a new repository in %s"
	gitAlreadyRepositoryLine    = "Git: already inside a repository, left alone"
	gitSkippedLineFormat        = `Warning: git skipped (%s); run "git init" yourself`
	forgeIndexKeptLine          = "FORGE.md: kept your existing file"
	forgeIndexWrittenLineFormat = "FORGE.md: written (%d lines)"
)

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

// ToStateWithCostsOf returns the state with every cost and call count of another state. Everything else stays.
func ToStateWithCostsOf(state sharedmodels.ProjectState, costState sharedmodels.ProjectState) sharedmodels.ProjectState {
	state.BuildCostUSD = costState.BuildCostUSD
	state.LegacyBuildCostUSD = costState.LegacyBuildCostUSD
	state.UnknownCostTokens = costState.UnknownCostTokens
	state.UnknownCostRuns = costState.UnknownCostRuns
	state.CodexCalls = costState.CodexCalls
	state.CodexTokens = costState.CodexTokens
	state.CostQuality = costState.CostQuality
	return state
}

// ToProjectStatusDTO turns a saved project state into what the user sees.
func ToProjectStatusDTO(state *sharedmodels.ProjectState) shareddtos.ProjectStatusDTO {
	return shareddtos.ProjectStatusDTO{
		Name:               state.Name,
		Goal:               state.Goal,
		Phase:              string(state.Phase),
		CreatedAt:          state.CreatedAt.Format(displayTimeFormat),
		UpdatedAt:          state.UpdatedAt.Format(displayTimeFormat),
		BuildCostUSD:       state.BuildCostUSD,
		LegacyBuildCostUSD: state.LegacyBuildCostUSD,
		UnknownCostTokens:  state.UnknownCostTokens,
		HasUnknownCost:     state.HasUnknownCost,
		CostIsEstimate:     state.CostIsEstimate,
		CodexCalls:         state.CodexCalls,
		CodexTokens:        state.CodexTokens,
		Phases:             toPhaseStatusDTOs(state),
		Gates:              toGateDecisionDTOs(state.Gates),
	}
}

// ToStoppedRunDTO shows the newest run when Forge stopped it before it started. It is nil for any other newest run and
// when there is no run.
func ToStoppedRunDTO(newestRuns []deploymodels.RunIndexEntry) *shareddtos.StoppedRunDTO {
	if len(newestRuns) == 0 || newestRuns[0].Status != deploymodels.RunStatusRefused {
		return nil
	}
	newestRun := newestRuns[0]
	return &shareddtos.StoppedRunDTO{RunID: newestRun.RunID, StartedAt: newestRun.StartedAt.Format(displayTimeFormat), Reason: newestRun.Reason}
}

// ToProjectInitDTO turns the init outcome into the three printed lines' contents. A nil State gives an empty Name and Phase.
func ToProjectInitDTO(outcome sharedmodels.ProjectInitOutcome) shareddtos.ProjectInitDTO {
	initDTO := shareddtos.ProjectInitDTO{
		GitLine:        gitSetupLine(outcome.Git),
		ForgeIndexLine: forgeIndexLine(outcome.ForgeIndex),
	}
	if outcome.State != nil {
		initDTO.Name = outcome.State.Name
		initDTO.Phase = string(outcome.State.Phase)
	}
	return initDTO
}

// gitSetupLine says what init did about git. Any status other than the two known ones is a skip.
func gitSetupLine(gitResult sharedmodels.GitSetupResult) string {
	switch gitResult.Status {
	case sharedmodels.GitInitialized:
		return fmt.Sprintf(gitInitializedLineFormat, gitResult.Directory)
	case sharedmodels.GitAlreadyRepository:
		return gitAlreadyRepositoryLine
	default:
		return fmt.Sprintf(gitSkippedLineFormat, gitResult.Warning)
	}
}

// forgeIndexLine says whether init wrote FORGE.md or kept the user's file.
func forgeIndexLine(forgeIndexResult sharedmodels.ForgeIndexWriteResult) string {
	if forgeIndexResult.Status == sharedmodels.ForgeIndexKept {
		return forgeIndexKeptLine
	}
	return fmt.Sprintf(forgeIndexWrittenLineFormat, forgeIndexResult.LineCount)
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
