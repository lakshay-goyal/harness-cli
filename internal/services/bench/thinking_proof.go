package bench

import (
	"fmt"
	"strings"
	"time"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/services/shared"
)

// Outcomes of the S09 thinking proof (step 5 of slice 27).
const (
	ThinkingProofPassed = "passed"
	ThinkingProofFailed = "failed"
	ThinkingProofNotRun = "not_run"
)

// LiveBenchAction is the one action named when the live bench has not been run.
const LiveBenchAction = "Run forge bench run and forge bench ab on the ten requests with a model that reports thinking_tokens, then compare the saved scorecards; no live money is spent by this check."

// ThinkingProofInput is the measured evidence before and after the thinking changes.
type ThinkingProofInput struct {
	Measured                bool
	BaselineThinkingTokens  int
	CandidateThinkingTokens int
	BaselinePassRate        float64
	CandidatePassRate       float64
	BaselinePhases          []ThinkingPhaseMeasurement
	CandidatePhases         []ThinkingPhaseMeasurement
}

// ThinkingPhaseMeasurement is one thinking phase and its limit from the difficulty number.
type ThinkingPhaseMeasurement struct {
	Task     string
	Number   int
	Level    shared.ThinkingLevel
	Duration time.Duration
}

// ThinkingProof is the result of the S09 bench proof: tokens halved, pass rate not lower, no phase over its limit.
type ThinkingProof struct {
	Status           string
	Reason           string
	Action           string
	TokensHalved     bool
	PassRateNotLower bool
	PhasesWithinTime bool
}

// EvaluateThinkingProof checks the S09 bench proof: thinking tokens fall by at least half, pass rate does not
// fall, and no single thinking phase is longer than the limit of its number. Without live measurements it is
// honestly not_run with the action to take.
func EvaluateThinkingProof(input ThinkingProofInput) ThinkingProof {
	if !input.Measured || input.BaselineThinkingTokens <= 0 {
		return ThinkingProof{
			Status: ThinkingProofNotRun,
			Reason: "no live thinking token measurements are saved; the live bench was not run",
			Action: LiveBenchAction,
		}
	}
	proof := ThinkingProof{
		TokensHalved:     input.CandidateThinkingTokens*2 <= input.BaselineThinkingTokens,
		PassRateNotLower: input.CandidatePassRate+1e-9 >= input.BaselinePassRate,
		PhasesWithinTime: true,
	}
	baselineReasons, baselineWithinTime := thinkingPhaseReasons("baseline", input.BaselinePhases)
	candidateReasons, candidateWithinTime := thinkingPhaseReasons("candidate", input.CandidatePhases)
	proof.PhasesWithinTime = baselineWithinTime && candidateWithinTime
	baselineReasons = append(baselineReasons, candidateReasons...)
	reasons := baselineReasons
	if !proof.TokensHalved {
		reasons = append(reasons, fmt.Sprintf("thinking tokens fell from %d to %d; at least half (%d) is required",
			input.BaselineThinkingTokens, input.CandidateThinkingTokens, (input.BaselineThinkingTokens+1)/2))
	}
	if !proof.PassRateNotLower {
		reasons = append(reasons, fmt.Sprintf("pass rate fell from %.2f to %.2f", input.BaselinePassRate, input.CandidatePassRate))
	}
	if proof.TokensHalved && proof.PassRateNotLower && proof.PhasesWithinTime {
		proof.Status = ThinkingProofPassed
		return proof
	}
	proof.Reason = strings.Join(reasons, "; ")
	proof.Status = ThinkingProofFailed
	return proof
}

// thinkingPhaseReasons returns the first over-limit phase reason of one side, and whether every phase is within limit.
func thinkingPhaseReasons(label string, phases []ThinkingPhaseMeasurement) ([]string, bool) {
	for _, phase := range phases {
		if !ThinkingPhaseWithinLimit(phase) {
			return []string{fmt.Sprintf("%s phase %s took %s, over the %d s limit of number %d", label, phase.Task, phase.Duration,
				int(shared.ThinkingTimeLimitForDuration(phase.Number, phase.Level)/time.Second), phase.Number)}, false
		}
	}
	return nil, true
}

// ThinkingPhaseWithinLimit reports whether one thinking phase is within the time limit of its number.
// Level off always uses the limits of number 1.
func ThinkingPhaseWithinLimit(phase ThinkingPhaseMeasurement) bool {
	limit := shared.ThinkingTimeLimitForDuration(phase.Number, phase.Level)
	return phase.Duration <= limit
}

// ThinkingProofMeasure surfaces the proof as a scorecard measure, including NOT_RUN with its action.
func ThinkingProofMeasure(proof ThinkingProof) benchmodels.BenchMeasure {
	measure := benchmodels.BenchMeasure{Name: MeasureThinkingProof, Reason: proof.Reason}
	switch proof.Status {
	case ThinkingProofPassed:
		measure.Outcome = benchmodels.MeasureOutcomePassed
	case ThinkingProofFailed:
		measure.Outcome = benchmodels.MeasureOutcomeFailed
	default:
		measure.Outcome = benchmodels.MeasureOutcomeNotMeasured
		if proof.Action != "" {
			measure.Reason += " action: " + proof.Action
		}
	}
	return measure
}

// MeasureThinkingProof is the bench measure of the S09 thinking proof.
const MeasureThinkingProof = "thinking_proof"
