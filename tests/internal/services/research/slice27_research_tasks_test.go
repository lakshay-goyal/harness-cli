package research_test

import (
	"strings"
	"testing"
)

// T1: each research facet is one fresh task answering one question from one page, passed no conversation.
func TestSlice27ResearchTaskAnswersOneQuestionFromOnePageFresh(t *testing.T) {
	fixture := newResearchFacetTestFixture()

	_, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for index, facet := range researchFacetTestOrder() {
		request := fixture.core.requests[index]
		if request.ResumeSessionID != "" {
			t.Errorf("%s: expected a fresh session, got resume %q", facet, request.ResumeSessionID)
		}
		if !strings.HasPrefix(request.Prompt, "TASK: research_question: answer one question from one page about "+facet+"\n") {
			t.Errorf("%s: expected one-question-from-one-page task card, got %q", facet, request.Prompt[:min(len(request.Prompt), 200)])
		}
		if !strings.Contains(request.Prompt, "Answer one question from one page: read one page, and answer only the question this facet asks from that page.") {
			t.Errorf("%s: expected the one-page research task line", facet)
		}
	}
}
