package design_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/designmodels"
)

// T5: a reviewer finding whose evidence is not in the spec is dropped.
func TestSpecReviewDropsInventedEvidence(t *testing.T) {
	judge := &specReviewRecordingJudge{answers: []specReviewJudgeAnswer{{verdict: `{"findings":[
		{"severity":"major","node":"","problem":"invented","fix":"do something","evidence":"this line is not in the spec"},
		{"severity":"minor","node":"","problem":"real","fix":"small fix","evidence":"id: job-search"}]}`}}}
	service := newSpecReviewTestService(specReviewTestSpec(), judge, nil)
	review, err := service.ReviewSpec(context.Background(), specReviewTestSpecPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range review.Findings {
		if finding.Problem == "invented" {
			t.Errorf("a finding with invented evidence must be dropped: %+v", review.Findings)
		}
	}
	if len(review.Findings) != 1 || review.Findings[0].Problem != "real" {
		t.Errorf("expected the one real finding to stay, got %+v", review.Findings)
	}
	_ = designmodels.SpecReviewFinding{}
}

// F2: a finding without evidence, or with blank evidence, is rejected at parse time instead of slipping past the
// invented-evidence check.
func TestSpecReviewRejectsFindingsWithoutNonBlankEvidence(t *testing.T) {
	testCases := []struct {
		name    string
		verdict string
	}{
		{"missing evidence", `{"findings":[{"severity":"minor","node":"","problem":"missing","fix":"f"}]}`},
		{"blank evidence", `{"findings":[{"severity":"minor","node":"","problem":"blank","fix":"f","evidence":"  \t "}]}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			judge := &specReviewRecordingJudge{answers: []specReviewJudgeAnswer{{verdict: testCase.verdict}, {verdict: `{"findings":[]}`}}}
			service := newSpecReviewTestService(specReviewTestSpec(), judge, nil)
			review, err := service.ReviewSpec(context.Background(), specReviewTestSpecPath)
			if err != nil {
				t.Fatalf("expected a retry after invalid evidence, got %v", err)
			}
			if review.Verdict != designmodels.SpecReviewVerdictPass || len(judge.requests) != 2 {
				t.Errorf("expected the second verdict to pass after 2 calls, got %q and %d calls", review.Verdict, len(judge.requests))
			}
		})
	}
}
