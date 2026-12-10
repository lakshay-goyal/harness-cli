package bencherrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrAblatedCandidateNotShippable means an A/B run's candidate arm ran with an ablation, so it is never shipped.
type ErrAblatedCandidateNotShippable struct {
	RunID            string
	ResultPath       string
	Ablation         string
	RegressedMetrics []string
}

// NewErrAblatedCandidateNotShippable creates an ErrAblatedCandidateNotShippable.
func NewErrAblatedCandidateNotShippable(runID string, resultPath string, ablation string, regressedMetrics []string) error {
	return &ErrAblatedCandidateNotShippable{RunID: runID, ResultPath: resultPath, Ablation: ablation, RegressedMetrics: regressedMetrics}
}

func (e *ErrAblatedCandidateNotShippable) Error() string {
	return fmt.Sprintf("candidate ran with ablation %q and is never shipped; %s; result: %s",
		e.Ablation, ablationRegressedMetricsText(e.RegressedMetrics), e.ResultPath)
}

func (e *ErrAblatedCandidateNotShippable) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrAblatedCandidateNotShippable) ErrorCode() string { return "ab_ablated_candidate" }

// ablationRegressedMetricsText says how many metrics regressed and which ones.
func ablationRegressedMetricsText(regressedMetrics []string) string {
	if len(regressedMetrics) == 0 {
		return "no metric regressed"
	}
	return fmt.Sprintf("%s regressed (%s)",
		abCountWithNoun(len(regressedMetrics), "metric", "metrics"), strings.Join(regressedMetrics, ", "))
}

// ErrAblationNotAvailable means an ablation was asked for, but its services are not wired into this binary.
type ErrAblationNotAvailable struct {
	Ablation string
	Missing  string
}

// NewErrAblationNotAvailable creates an ErrAblationNotAvailable. missing may be blank.
func NewErrAblationNotAvailable(ablation string, missing string) error {
	return &ErrAblationNotAvailable{Ablation: ablation, Missing: missing}
}

func (e *ErrAblationNotAvailable) Error() string {
	message := fmt.Sprintf("ablation %q is not wired into this forge binary", e.Ablation)
	if e.Missing == "" {
		return message
	}
	return fmt.Sprintf("%s (missing: %s)", message, e.Missing)
}

func (e *ErrAblationNotAvailable) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrAblationNotAvailable) ErrorCode() string { return "ablation_not_available" }

// ErrAblatedResearchHasGaps means the no-research ablation found gaps that were already analysed.
type ErrAblatedResearchHasGaps struct {
	GapCount int
}

// NewErrAblatedResearchHasGaps creates an ErrAblatedResearchHasGaps.
func NewErrAblatedResearchHasGaps(gapCount int) error {
	return &ErrAblatedResearchHasGaps{GapCount: gapCount}
}

func (e *ErrAblatedResearchHasGaps) Error() string {
	gapsText := fmt.Sprintf("%d gaps were", e.GapCount)
	if e.GapCount == 1 {
		gapsText = "1 gap was"
	}
	return fmt.Sprintf("ablation no-research cannot decide research: %s already analysed; run without the ablation", gapsText)
}

func (e *ErrAblatedResearchHasGaps) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrAblatedResearchHasGaps) ErrorCode() string { return "ablated_research_has_gaps" }

// ErrAblatedGateNotDeployable means the latest approval of a gate was made under an ablation, so deploy refuses.
type ErrAblatedGateNotDeployable struct {
	Gate string
	Note string
}

// NewErrAblatedGateNotDeployable creates an ErrAblatedGateNotDeployable.
func NewErrAblatedGateNotDeployable(gate string, note string) error {
	return &ErrAblatedGateNotDeployable{Gate: gate, Note: note}
}

func (e *ErrAblatedGateNotDeployable) Error() string {
	fixCommand := "forge verify"
	if e.Gate == "gaps_acknowledged" {
		fixCommand = "forge research"
	}
	return fmt.Sprintf("gate %s was approved under an ablation (%s) and cannot be deployed; run %s without --ablation first",
		e.Gate, e.Note, fixCommand)
}

func (e *ErrAblatedGateNotDeployable) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrAblatedGateNotDeployable) ErrorCode() string { return "ablated_gate_not_deployable" }
