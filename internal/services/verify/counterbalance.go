package verify

import "harness_cli/internal/models/benchmodels"

// The run order numbers of the two arms inside one pair.
const (
	abArmRunsFirst  = 1
	abArmRunsSecond = 2
)

// PlanPairs returns one pair per task id in the given (already sorted) order with its first arm set,
// and each arm's Order (1 = runs first). The order never uses randomness: pair i runs the baseline
// first when i is even (PRD §11.3).
func PlanPairs(taskIDs []string) []benchmodels.ABPair {
	pairs := []benchmodels.ABPair{}
	for pairIndex, taskID := range taskIDs {
		firstArm := ArmOrder(pairIndex)[0]
		pair := benchmodels.ABPair{Index: pairIndex, TaskID: taskID, FirstArm: firstArm}
		pair.Baseline.Order = abArmRunsSecond
		pair.Candidate.Order = abArmRunsSecond
		if firstArm == benchmodels.ABArmBaseline {
			pair.Baseline.Order = abArmRunsFirst
		} else {
			pair.Candidate.Order = abArmRunsFirst
		}
		pairs = append(pairs, pair)
	}
	return pairs
}

// ArmOrder returns the two arms in run order for pair index: even → baseline, candidate; odd → candidate, baseline.
func ArmOrder(pairIndex int) []string {
	if pairIndex%2 == 0 {
		return []string{benchmodels.ABArmBaseline, benchmodels.ABArmCandidate}
	}
	return []string{benchmodels.ABArmCandidate, benchmodels.ABArmBaseline}
}

// CountFirstArms returns how many pairs run the baseline first and how many run the candidate first.
func CountFirstArms(pairs []benchmodels.ABPair) (baselineFirst int, candidateFirst int) {
	for _, pair := range pairs {
		if pair.FirstArm == benchmodels.ABArmBaseline {
			baselineFirst++
		} else {
			candidateFirst++
		}
	}
	return baselineFirst, candidateFirst
}
