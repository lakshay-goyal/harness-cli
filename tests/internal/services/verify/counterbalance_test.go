package verify_test

import (
	"reflect"
	"testing"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/models/benchmodels"
)

// T03 (R04, D02): even pair indexes run the baseline first, odd ones the candidate first.
func TestArmOrderAlternatesByPairIndex(t *testing.T) {
	baselineFirst := []string{benchmodels.ABArmBaseline, benchmodels.ABArmCandidate}
	candidateFirst := []string{benchmodels.ABArmCandidate, benchmodels.ABArmBaseline}
	testCases := []struct {
		pairIndex     int
		expectedOrder []string
	}{
		{0, baselineFirst},
		{1, candidateFirst},
		{2, baselineFirst},
		{3, candidateFirst},
		{4, baselineFirst},
	}

	for _, testCase := range testCases {
		t.Run(testCase.expectedOrder[0]+" first", func(t *testing.T) {
			order := verify.ArmOrder(testCase.pairIndex)

			if !reflect.DeepEqual(order, testCase.expectedOrder) {
				t.Errorf("pair %d: expected %v, got %v", testCase.pairIndex, testCase.expectedOrder, order)
			}
		})
	}
}

// T04 (R04, E11, E12): one pair per task in the given order with its first arm; the baseline goes first in
// ceil(n/2) pairs; two calls give the same plan (no randomness).
func TestPlanPairsCountsFirstArmsForOneTwoAndFiveTasks(t *testing.T) {
	testCases := []struct {
		name                   string
		taskIDs                []string
		expectedBaselineFirst  int
		expectedCandidateFirst int
	}{
		{"one task", []string{"task-a"}, 1, 0},
		{"two tasks", []string{"task-a", "task-b"}, 1, 1},
		{"five tasks", []string{"task-a", "task-b", "task-c", "task-d", "task-e"}, 3, 2},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			pairs := verify.PlanPairs(testCase.taskIDs)
			pairsAgain := verify.PlanPairs(testCase.taskIDs)
			baselineFirst, candidateFirst := verify.CountFirstArms(pairs)

			if len(pairs) != len(testCase.taskIDs) {
				t.Fatalf("expected %d pairs, got %d", len(testCase.taskIDs), len(pairs))
			}
			for pairIndex, pair := range pairs {
				if pair.Index != pairIndex || pair.TaskID != testCase.taskIDs[pairIndex] {
					t.Errorf("pair %d: expected index %d and task %q, got %d and %q", pairIndex, pairIndex, testCase.taskIDs[pairIndex], pair.Index, pair.TaskID)
				}
				if pair.FirstArm != verify.ArmOrder(pairIndex)[0] {
					t.Errorf("pair %d: expected first arm %q, got %q", pairIndex, verify.ArmOrder(pairIndex)[0], pair.FirstArm)
				}
			}
			if baselineFirst != testCase.expectedBaselineFirst || candidateFirst != testCase.expectedCandidateFirst {
				t.Errorf("expected counts %d and %d, got %d and %d", testCase.expectedBaselineFirst, testCase.expectedCandidateFirst, baselineFirst, candidateFirst)
			}
			if !reflect.DeepEqual(pairs, pairsAgain) {
				t.Errorf("expected two calls to plan the same pairs, got %+v and %+v", pairs, pairsAgain)
			}
		})
	}
}
