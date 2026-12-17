package monitor_test

import (
	"testing"

	"harness_cli/internal/types"
)

// M6: the saved update record keeps the cost marks of the architect run.
func TestUpdateKeepsTheCostMarksOfTheArchitectRun(t *testing.T) {
	testCases := []struct {
		name             string
		costSource       string
		expectedUnknown  bool
		expectedEstimate bool
	}{
		{name: "unknown", costSource: types.CostSourceUnknown, expectedUnknown: true},
		{name: "estimate", costSource: types.CostSourceOpenRouterListPrice, expectedEstimate: true},
		{name: "exact", costSource: types.CostSourceOpenRouterCost},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			kit := newUpdateTestKit(t)
			kit.core.replies[0].costSource = testCase.costSource

			_, err := kit.runUpdate(t, types.UpdateRequest{Change: "ship it"})

			if err != nil {
				t.Fatalf("expected the update to reach the canary, got %v", err)
			}
			record := kit.record(t, updateTestCurrentPath)
			if record.HasUnknownCost != testCase.expectedUnknown || record.CostIsEstimate != testCase.expectedEstimate {
				t.Errorf("expected unknown=%v estimate=%v, got %+v", testCase.expectedUnknown, testCase.expectedEstimate, record.CostQuality)
			}
		})
	}
}
