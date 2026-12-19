package shared_test

import (
	"reflect"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// T3: the research task tools are the Forge product tools for all six frameworks, and fall back to the SDK
// WebSearch/WebFetch pair when the SDK lacks custom tools.
func TestSlice28ResearchToolsUseForgeToolsOrRecordedFallback(t *testing.T) {
	allTools := []string{"Read", "Glob", "Grep", "WebSearch", "WebFetch", "read_page", "search_web", "Write", "Edit"}
	for _, framework := range intakemodels.FrameworkOptions() {
		if got := shared.ToolsForTaskForFramework(framework, shared.TaskResearchWithOfficialLink, allTools); !reflect.DeepEqual(got, []string{"read_page", "search_web"}) {
			t.Errorf("framework %s with official link: expected [read_page search_web], got %v", framework, got)
		}
		if got := shared.ToolsForTaskForFramework(framework, shared.TaskResearchWithoutOfficialLink, allTools); !reflect.DeepEqual(got, []string{"search_web", "read_page"}) {
			t.Errorf("framework %s without official link: expected [search_web read_page], got %v", framework, got)
		}
		if got := shared.ToolsForTaskForMode(framework, shared.TaskResearchWithoutOfficialLink, allTools, false, true); !reflect.DeepEqual(got, []string{"WebSearch", "WebFetch"}) {
			t.Errorf("framework %s fallback: expected [WebSearch WebFetch], got %v", framework, got)
		}
		if got := shared.ToolsForTaskForMode(framework, shared.TaskResearchWithoutOfficialLink, allTools, true, false); !reflect.DeepEqual(got, []string{"WebSearch", "read_page"}) {
			t.Errorf("framework %s search fallback: expected [WebSearch read_page], got %v", framework, got)
		}
	}
	if shared.ResearchToolMode(true) != "custom_tools" || shared.ResearchToolMode(false) != "sdk_web_fallback" {
		t.Errorf("expected custom_tools and sdk_web_fallback names")
	}
	profile, err := newTestProfileService(storage.NewMemoryFileStore()).GetProfile(sharedmodels.ProfileResearcher)
	if err != nil {
		t.Fatalf("researcher profile: %v", err)
	}
	hasForgeTools := false
	for _, toolName := range profile.AllowedTools {
		if toolName == "read_page" || toolName == "search_web" {
			hasForgeTools = true
		}
	}
	if !hasForgeTools {
		t.Errorf("researcher profile must allow read_page and search_web, got %v", profile.AllowedTools)
	}
}
