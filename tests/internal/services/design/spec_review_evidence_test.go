package design_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/designmodels"
)

// T5: a reviewer finding whose evidence is not in the spec is dropped.
func TestSpecReviewDropsInventedEvidence(t *testing.T) {
	judge := &specReviewRecordingJudge{answers: []specReviewJudgeAnswer{{verdict: `{"findings":[
		{"severity":"major","category":"correctness","node":"","problem":"invented","fix":"do something","evidence":"this line is not in the spec"},
		{"severity":"minor","category":"correctness","node":"","problem":"real","fix":"small fix","evidence":"id: job-search"}]}`}}}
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
		{"missing evidence", `{"findings":[{"severity":"minor","category":"correctness","node":"","problem":"missing","fix":"f"}]}`},
		{"blank evidence", `{"findings":[{"severity":"minor","category":"correctness","node":"","problem":"blank","fix":"f","evidence":"  \t "}]}`},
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

// M05: evidence must be a complete spec line or value, never a fragment of the JSON text.
func TestSpecReviewEvidenceMustMatchCompleteLineOrValue(t *testing.T) {
	judge := &specReviewRecordingJudge{answers: []specReviewJudgeAnswer{{verdict: `{"findings":[
		{"severity":"major","category":"correctness","node":"","problem":"one-letter fragment","fix":"f","evidence":"a"},
		{"severity":"major","category":"correctness","node":"","problem":"key fragment","fix":"f","evidence":"id"},
		{"severity":"minor","category":"correctness","node":"","problem":"complete line","fix":"f","evidence":"id: job-search"},
		{"severity":"minor","category":"correctness","node":"","problem":"complete value","fix":"f","evidence":"job-search"},
		{"severity":"minor","category":"correctness","node":"","problem":"list line","fix":"f","evidence":"- id: job-search"}]}`}}}
	service := newSpecReviewTestService(specReviewTestSpec(), judge, nil)

	review, err := service.ReviewSpec(context.Background(), specReviewTestSpecPath)

	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]bool{}
	for _, finding := range review.Findings {
		kept[finding.Problem] = true
	}
	if kept["one-letter fragment"] || kept["key fragment"] {
		t.Errorf("fragments must be dropped, got %+v", review.Findings)
	}
	for _, problem := range []string{"complete line", "complete value", "list line"} {
		if !kept[problem] {
			t.Errorf("expected the %s finding to stay, got %+v", problem, review.Findings)
		}
	}
}
