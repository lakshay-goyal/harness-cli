package shared_test

import (
	"testing"

	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
)

// Fix major 9: five questions get 3 web calls each and the shared run total stays 12.
func TestSlice28FixFiveQuestionsKeepThreeWebCallsEach(t *testing.T) {
	limiter := shared.NewResearchWebLimiter(5, false)
	if limiter.Total() != 12 || limiter.PerQuestion() != 3 {
		t.Fatalf("expected total 12 and per-question 3 for five questions, got %d and %d", limiter.Total(), limiter.PerQuestion())
	}
	profile := sharedmodels.AgentProfile{Name: sharedmodels.ProfileResearcher, MaxTurns: 5, MaxToolCalls: 3, MaxWebCalls: 3}
	budget := shared.NewTaskToolBudget(shared.TaskBudgetOptions{Task: shared.TaskResearchWithoutOfficialLink,
		Role: sharedmodels.ProfileResearcher, Profile: profile, SharedWeb: limiter})
	if budget.MaxWebCalls != 3 {
		t.Errorf("expected one question budget 3 web calls, got %d", budget.MaxWebCalls)
	}
}
