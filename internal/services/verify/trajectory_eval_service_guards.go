package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"unicode/utf8"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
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
	return sharederrors.NewErrInvalidInput("node_id", "must start with a lowercase letter and use only lowercase letters, digits and underscores")
}

// guardAgentNode finds the node in the spec and checks it is an agent node (R02).
func guardAgentNode(spec *designmodels.WorkflowSpec, nodeID string) (designmodels.SpecNode, error) {
	for _, node := range spec.Nodes {
		if node.ID != nodeID {
			continue
		}
		if node.Kind != designmodels.NodeKindAgent {
			return designmodels.SpecNode{}, verifyerrors.NewErrTrajectoryNodeKindUnsupported(nodeID, node.Kind)
		}
		return node, nil
	}
	return designmodels.SpecNode{}, verifyerrors.NewErrTrajectoryNodeNotFound(nodeID)
}

// trajectoryErrorIsCancel reports whether the error, or the context, says the work was cancelled.
func trajectoryErrorIsCancel(ctx context.Context, err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	return ctx.Err() != nil
}

// trajectoryIsInfra reports whether the run could not be recorded or ended in error or abort (R06).
func trajectoryIsInfra(trajectory types.AgentTrajectory) bool {
	if trajectory.InfraReason != "" {
		return true
	}
	return trajectory.StopReason == trajectoryStopReasonError || trajectory.StopReason == trajectoryStopReasonAborted
}

// trajectoryInfraReason writes why a run counts as infra.
func trajectoryInfraReason(trajectory types.AgentTrajectory) string {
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
func trajectoryNeedsJudging(evaluation trajectoryEvaluation, subgoals []types.Subgoal) bool {
	if !trajectoryPassedDeterministicChecks(evaluation) || evaluation.ToolCalls == 0 {
		return false
	}
	return trajectoryHasSGSubgoal(subgoals)
}

// trajectoryHasSGSubgoal reports whether any subgoal comes from a success criterion (not the fixed recover_from_error one).
func trajectoryHasSGSubgoal(subgoals []types.Subgoal) bool {
	for _, subgoal := range subgoals {
		if subgoal.ID != RecoverFromErrorSubgoal {
			return true
		}
	}
	return false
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
func guardVerdictMatchesSegment(verdictJSON json.RawMessage, segment []int, subgoals []types.Subgoal) (map[int]trajectoryVerdictStep, error) {
	var verdict trajectoryVerdict
	if err := json.Unmarshal(verdictJSON, &verdict); err != nil {
		return nil, verifyerrors.NewErrTrajectoryVerdictInvalid(fmt.Sprintf("the verdict is not valid JSON: %s", err))
	}
	if len(verdict.Steps) != len(segment) {
		return nil, verifyerrors.NewErrTrajectoryVerdictInvalid(fmt.Sprintf("the verdict has %d entries for %d steps", len(verdict.Steps), len(segment)))
	}

	answersByIndex := map[int]trajectoryVerdictStep{}
	for _, answer := range verdict.Steps {
		if err := guardVerdictEntry(answer, subgoals); err != nil {
			return nil, err
		}
		if _, alreadyAnswered := answersByIndex[answer.Index]; alreadyAnswered {
			return nil, verifyerrors.NewErrTrajectoryVerdictInvalid(fmt.Sprintf("the verdict answers step %d twice", answer.Index))
		}
		answersByIndex[answer.Index] = answer
	}
	for _, stepIndex := range segment {
		if _, answered := answersByIndex[stepIndex]; !answered {
			return nil, verifyerrors.NewErrTrajectoryVerdictInvalid(fmt.Sprintf("the verdict does not answer step %d", stepIndex))
		}
	}
	return answersByIndex, nil
}

// guardVerdictEntry checks one verdict entry: a listed subgoal id (or none) and a short reason.
func guardVerdictEntry(answer trajectoryVerdictStep, subgoals []types.Subgoal) error {
	if utf8.RuneCountInString(answer.Reason) > maxTrajectoryReasonLength {
		return verifyerrors.NewErrTrajectoryVerdictInvalid(fmt.Sprintf("the reason for step %d is longer than %d characters", answer.Index, maxTrajectoryReasonLength))
	}
	if answer.SubgoalID == NoSubgoal {
		return nil
	}
	for _, subgoal := range subgoals {
		if subgoal.ID == answer.SubgoalID {
			return nil
		}
	}
	return verifyerrors.NewErrTrajectoryVerdictInvalid(fmt.Sprintf("the verdict maps step %d to the unlisted subgoal %q", answer.Index, answer.SubgoalID))
}
