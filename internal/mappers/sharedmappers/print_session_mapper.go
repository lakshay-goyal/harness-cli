package sharedmappers

import (
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// The statuses of a `forge -p --json` run.
const (
	printStatusDone        = "done"
	printStatusNeedsPerson = "needs_person"
	printStatusFailed      = "failed"
)

// PrintSessionParts is everything the JSON of one `forge -p` run says.
type PrintSessionParts struct {
	ExitCode   int
	Answer     string
	Question   string
	ReportPath string
	Usage      types.SessionUsage
	State      *sharedmodels.ProjectState // nil when the folder has no project
}

// ToPrintSessionDTO turns what one `forge -p` run did into the JSON object a script reads.
func ToPrintSessionDTO(parts PrintSessionParts) shareddtos.PrintSessionDTO {
	sessionDTO := shareddtos.PrintSessionDTO{
		Status:     printStatusOf(parts.ExitCode),
		ExitCode:   parts.ExitCode,
		Answer:     parts.Answer,
		Question:   parts.Question,
		Phases:     []shareddtos.PrintPhaseDTO{},
		ReportPath: parts.ReportPath,
	}
	sessionDTO.Cost.Chat = shareddtos.PrintCostPartDTO{
		KnownUSD:          parts.Usage.CostUSD,
		UnknownCostTokens: parts.Usage.UnknownCostTokens,
		HasUnknownCost:    parts.Usage.HasUnknownCost,
	}
	if parts.State == nil {
		return sessionDTO
	}
	for _, phaseStatus := range toPhaseStatusDTOs(parts.State) {
		sessionDTO.Phases = append(sessionDTO.Phases, shareddtos.PrintPhaseDTO{
			Phase: phaseStatus.Phase, Status: phaseStatus.Status, BlockedReason: phaseStatus.BlockedReason,
		})
	}
	sessionDTO.Cost.Project = shareddtos.PrintCostPartDTO{
		KnownUSD:          parts.State.BuildCostUSD,
		UnknownCostTokens: parts.State.UnknownCostTokens,
		HasUnknownCost:    parts.State.HasUnknownCost,
		IsEstimate:        parts.State.CostIsEstimate,
	}
	return sessionDTO
}

// printStatusOf puts the exit code in one word.
func printStatusOf(exitCode int) string {
	switch exitCode {
	case sharederrors.ExitCodeSuccess:
		return printStatusDone
	case sharederrors.ExitCodeBlocked:
		return printStatusNeedsPerson
	}
	return printStatusFailed
}
