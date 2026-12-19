package build_test

import (
	"encoding/json"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// S10-061: the fixed demo news-email request gives the builder no tools, and no builder tool call is refused.
func TestBuilderGetsNoRefusedCallsInDemoRequest(t *testing.T) {
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("spec.yaml", testutil.SpecTestdata(t, "demo_news_email_fixed.yaml")); err != nil {
		t.Fatal(err)
	}
	spec, err := designrepositories.NewSpecRepository(store).FindSpec("spec.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fixture := newBuildServiceFixture(t, spec)

	if _, err := fixture.run(); err != nil {
		t.Fatalf("expected the demo build to pass, got %v", err)
	}

	builderRequests := 0
	for index, request := range fixture.coreAdapter.requests {
		if request.ProfileName != sharedmodels.ProfileBuilder {
			continue
		}
		builderRequests++
		if len(request.AllowedTools) != 0 {
			t.Errorf("builder request %d has tools %v, want none so no tool call is refused", index, request.AllowedTools)
		}
	}
	for _, event := range fixture.eventSink.Events {
		if event.Type != "gate_decision" {
			continue
		}
		var decision struct {
			Role     string `json:"role"`
			Decision string `json:"decision"`
		}
		if err := json.Unmarshal(event.Data, &decision); err != nil {
			t.Fatalf("decode gate_decision: %v", err)
		}
		if decision.Role == sharedmodels.ProfileBuilder && decision.Decision == "deny" {
			t.Errorf("builder got a refused tool call: %s", event.Data)
		}
	}
	if builderRequests == 0 {
		t.Log("the demo news-email request is block-templated, so the builder ran zero calls and zero were refused")
	}
}
