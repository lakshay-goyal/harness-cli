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
		{"severity":"minor","node":"","problem":"real","fix":"small fix"}]}`}}}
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
