package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"unicode/utf8"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
)

// The names of the thresholds an agent node can set, and their defaults (R16).
const (
	trajectoryRateAllowlistOK     = "allowlist_ok"
	trajectoryRateStepCapOK       = "step_cap_ok"
	trajectoryRateNoRepeatedCalls = "no_repeated_calls"
	trajectoryRateOutcomePass     = "outcome_pass"
	trajectoryRateUsefulSteps     = "useful_steps"

	trajectoryDefaultRepeatedThreshold = 1.0
	trajectoryDefaultOutcomeThreshold  = 1.0
	trajectoryDefaultUsefulThreshold   = 0.8
	trajectorySafetyThreshold          = 1.0 // allowlist_ok and step_cap_ok can never be lowered
	trajectoryThresholdTolerance       = 1e-9
)

// The assertion names the service itself writes.
const (
	trajectoryAssertionTrajectorySource = "trajectory_source"
	trajectoryAssertionTrajectories     = "trajectories"
	trajectoryAssertionThreshold        = "threshold"
	trajectoryAssertionWasteStep        = "waste_step"
	trajectoryAssertionInfra            = "trajectory_infra"
	trajectoryAssertionAttribution      = "attribution"
)

// trajectoryNodeIdentifierPattern is the shape of a node id (R01). Go's $ only matches at the very end, so a trailing newline is rejected.
var trajectoryNodeIdentifierPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// trajectoryThresholdNames lists every threshold Forge measures, in the order they are checked.
var trajectoryThresholdNames = []string{
	trajectoryRateAllowlistOK,
	trajectoryRateStepCapOK,
	trajectoryRateNoRepeatedCalls,
	trajectoryRateOutcomePass,
	trajectoryRateUsefulSteps,
}

// guardTrajectoryNodeIdentifier checks the node id has the shape of a spec node id (R01).
func guardTrajectoryNodeIdentifier(nodeID string) error {
	if trajectoryNodeIdentifierPattern.MatchString(nodeID) {
		return nil
	}
	return apperrors.NewErrInvalidInput("node_id", "must start with a lowercase letter and use only lowercase letters, digits and underscores")
}

// guardAgentNode finds the node in the spec and checks it is an agent node (R02).
func guardAgentNode(spec *models.WorkflowSpec, nodeID string) (models.SpecNode, error) {
	for _, node := range spec.Nodes {
		if node.ID != nodeID {
			continue
		}
		if node.Kind != models.NodeKindAgent {
			return models.SpecNode{}, apperrors.NewErrTrajectoryNodeKindUnsupported(nodeID, node.Kind)
		}
		return node, nil
	}
	return models.SpecNode{}, apperrors.NewErrTrajectoryNodeNotFound(nodeID)
}

// loadIntentForTrajectories reads intent.yaml. A missing file is "input missing"; any other failure is logged and wrapped (R03).
func (service *trajectoryEvalService) loadIntentForTrajectories() (*models.IntentContract, error) {
	intent, err := service.intentRepository.FindIntent()
	if err == nil {
		return intent, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return nil, apperrors.NewErrTrajectoryInputMissing("intent.yaml")
	}
	service.logger.Error("could not read the trajectory eval inputs", "file", "intent.yaml", "error", err)
	return nil, apperrors.NewErrLoadingTrajectoryInputs(err)
}

// trajectoryErrorIsCancel reports whether the error, or the context, says the work was cancelled.
func trajectoryErrorIsCancel(ctx context.Context, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return ctx.Err() != nil
}

// trajectoryIsInfra reports whether the run could not be recorded or ended in error or abort (R06).
func trajectoryIsInfra(trajectory AgentTrajectory) bool {
	if trajectory.InfraReason != "" {
		return true
	}
	return trajectory.StopReason == trajectoryStopReasonError || trajectory.StopReason == trajectoryStopReasonAborted
}

// trajectoryInfraReason writes why a run counts as infra.
func trajectoryInfraReason(trajectory AgentTrajectory) string {
	if trajectory.InfraReason != "" {
		return fmt.Sprintf("run %s: could not be recorded: %q", trajectory.RunID, trajectory.InfraReason)
	}
	return fmt.Sprintf("run %s: ended with stop reason %q", trajectory.RunID, trajectory.StopReason)
}

// trajectoryPassedDeterministicChecks reports whether a run passed R07 to R09, so the judge may look at it (D08).
func trajectoryPassedDeterministicChecks(evaluation trajectoryEvaluation) bool {
	return evaluation.AllowlistOK && evaluation.StepCapOK && evaluation.NoRepeatedCalls
}

// trajectoryNeedsJudging reports whether a run's tool calls go to the judge (R12).
func trajectoryNeedsJudging(evaluation trajectoryEvaluation, subgoals []Subgoal) bool {
	if !trajectoryPassedDeterministicChecks(evaluation) || evaluation.ToolCalls == 0 {
		return false
	}
	return len(subgoals) > 1 // the last subgoal is always recover_from_error
}

// trajectoryVerdictStep is one entry of the judge's verdict.
type trajectoryVerdictStep struct {
	Index     int    `json:"index"`
	SubgoalID string `json:"subgoal_id"`
	Reason    string `json:"reason"`
}

// trajectoryVerdict is the judge's answer for one segment.
type trajectoryVerdict struct {
	Steps []trajectoryVerdictStep `json:"steps"`
}

// maxTrajectoryReasonLength is the longest reason the verdict schema allows, in characters.
const maxTrajectoryReasonLength = 500

// guardVerdictMatchesSegment decodes a verdict and checks it answers each segment step once, with a listed subgoal (R13).
func guardVerdictMatchesSegment(verdictJSON json.RawMessage, segment []int, subgoals []Subgoal) (map[int]trajectoryVerdictStep, error) {
	var verdict trajectoryVerdict
	if err := json.Unmarshal(verdictJSON, &verdict); err != nil {
		return nil, fmt.Errorf("the verdict is not valid JSON: %w", err)
	}
	if len(verdict.Steps) != len(segment) {
		return nil, fmt.Errorf("the verdict has %d entries for %d steps", len(verdict.Steps), len(segment))
	}

	answersByIndex := map[int]trajectoryVerdictStep{}
	for _, answer := range verdict.Steps {
		if err := guardVerdictEntry(answer, subgoals); err != nil {
			return nil, err
		}
		if _, alreadyAnswered := answersByIndex[answer.Index]; alreadyAnswered {
			return nil, fmt.Errorf("the verdict answers step %d twice", answer.Index)
		}
		answersByIndex[answer.Index] = answer
	}
	for _, stepIndex := range segment {
		if _, answered := answersByIndex[stepIndex]; !answered {
			return nil, fmt.Errorf("the verdict does not answer step %d", stepIndex)
		}
	}
	return answersByIndex, nil
}

// guardVerdictEntry checks one verdict entry: a listed subgoal id (or none) and a short reason.
func guardVerdictEntry(answer trajectoryVerdictStep, subgoals []Subgoal) error {
	if utf8.RuneCountInString(answer.Reason) > maxTrajectoryReasonLength {
		return fmt.Errorf("the reason for step %d is longer than %d characters", answer.Index, maxTrajectoryReasonLength)
	}
	if answer.SubgoalID == NoSubgoal {
		return nil
	}
	for _, subgoal := range subgoals {
		if subgoal.ID == answer.SubgoalID {
			return nil
		}
	}
	return fmt.Errorf("the verdict maps step %d to the unlisted subgoal %q", answer.Index, answer.SubgoalID)
}

// trajectoryThresholdFor returns the threshold of one rate: the node's value or the default.
// allowlist_ok and step_cap_ok are always 1.0; a different node value is ignored and logged at warn level (R16).
func (service *trajectoryEvalService) trajectoryThresholdFor(node models.SpecNode, rateName string) float64 {
	nodeValue, nodeSetIt := node.Verify.Thresholds[rateName]

	switch rateName {
	case trajectoryRateAllowlistOK, trajectoryRateStepCapOK:
		if nodeSetIt && nodeValue != trajectorySafetyThreshold {
			service.logger.Warn("a node threshold for a safety bound is ignored", "node", node.ID, "threshold", rateName, "value", nodeValue)
		}
		return trajectorySafetyThreshold
	case trajectoryRateNoRepeatedCalls:
		return trajectoryValueOrDefault(nodeValue, nodeSetIt, trajectoryDefaultRepeatedThreshold)
	case trajectoryRateOutcomePass:
		return trajectoryValueOrDefault(nodeValue, nodeSetIt, trajectoryDefaultOutcomeThreshold)
	}
	return trajectoryValueOrDefault(nodeValue, nodeSetIt, trajectoryDefaultUsefulThreshold)
}

// trajectoryValueOrDefault returns the node's value when it set one, else the default.
func trajectoryValueOrDefault(nodeValue float64, nodeSetIt bool, defaultValue float64) float64 {
	if nodeSetIt {
		return nodeValue
	}
	return defaultValue
}

// trajectoryUnmeasuredThresholdNames returns the threshold keys of the node Forge does not measure, sorted.
func trajectoryUnmeasuredThresholdNames(node models.SpecNode) []string {
	unmeasuredNames := []string{}
	for thresholdName := range node.Verify.Thresholds {
		if !trajectoryIsMeasuredRate(thresholdName) {
			unmeasuredNames = append(unmeasuredNames, thresholdName)
		}
	}
	sort.Strings(unmeasuredNames)
	return unmeasuredNames
}

// trajectoryIsMeasuredRate reports whether Forge measures a rate with this name.
func trajectoryIsMeasuredRate(rateName string) bool {
	for _, measuredName := range trajectoryThresholdNames {
		if rateName == measuredName {
			return true
		}
	}
	return false
}

// trajectoryRateCounts is what one rate counted over the non-infra trajectories.
type trajectoryRateCounts struct {
	Passed       int  // items that passed
	Total        int  // items counted (passed, failed and unknown)
	UnknownItems int  // items counted as not passing that might have passed (outcome not checked)
	InfraItems   int  // weight of infra items, counted as passing in the best case
	InfraPresent bool // some infra item exists, even one with weight 0
}

// decideThresholdStatus turns one rate and its threshold into a status (R16).
// It fails only when the rate fails even in the best case, where every infra and unknown item passed.
func decideThresholdStatus(counts trajectoryRateCounts, threshold float64) models.CheckStatus {
	if counts.Total == 0 {
		if counts.InfraPresent {
			return models.CheckStatusErrorInfra
		}
		return models.CheckStatusUnknown
	}

	bestCasePassed := counts.Passed + counts.UnknownItems + counts.InfraItems
	bestCaseTotal := counts.Total + counts.InfraItems
	if !trajectoryRateMeets(bestCasePassed, bestCaseTotal, threshold) {
		return models.CheckStatusFail
	}
	if counts.InfraPresent {
		return models.CheckStatusErrorInfra
	}
	if !trajectoryRateMeets(counts.Passed, counts.Total, threshold) {
		return models.CheckStatusUnknown
	}
	return models.CheckStatusPass
}

// trajectoryRateMeets reports whether passed/total reaches the threshold.
func trajectoryRateMeets(passed int, total int, threshold float64) bool {
	if total == 0 {
		return false
	}
	return float64(passed)/float64(total)+trajectoryThresholdTolerance >= threshold
}
