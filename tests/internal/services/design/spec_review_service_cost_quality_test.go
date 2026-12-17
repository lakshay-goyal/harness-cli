package design_test

import (
	"context"
	"encoding/json"
	"testing"

	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// M6: the saved spec review keeps the cost marks of the judge call.
func TestReviewSpecKeepsTheCostMarksOfTheJudgeCall(t *testing.T) {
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
			result := types.JudgeResult{VerdictJSON: json.RawMessage(`{"findings":[]}`), ModelFamily: "claude",
				Usage: types.Usage{InputTokens: 10, OutputTokens: 5, CostSource: testCase.costSource}}
			judge := &specReviewRecordingJudge{answers: []specReviewJudgeAnswer{{result: &result}}}
			service := newSpecReviewServiceWith(&specReviewFakeSpecService{spec: specReviewTestSpec()},
				&specReviewFakeProfileService{profile: specReviewTestProfile()}, judge, nil, testutil.FixedClock())

			review, err := service.ReviewSpec(context.Background(), "spec.yaml")

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if review.HasUnknownCost != testCase.expectedUnknown || review.CostIsEstimate != testCase.expectedEstimate {
				t.Errorf("expected unknown=%v estimate=%v, got %+v", testCase.expectedUnknown, testCase.expectedEstimate, review.CostQuality)
			}
		})
	}
}
