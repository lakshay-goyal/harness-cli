package shared_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// TestOfficialLinkResearchMayReadAndSearch checks that an official link is where research starts, not the only
// place it may look: in every tool mode the task gets a page reader and a search tool, and the tool line names
// both and says to follow a deeper link.
func TestOfficialLinkResearchMayReadAndSearch(t *testing.T) {
	profile, err := newTestProfileService(storage.NewMemoryFileStore()).GetProfile(sharedmodels.ProfileResearcher)
	if err != nil {
		t.Fatalf("researcher profile: %v", err)
	}
	testCases := []struct {
		name           string
		noCustomTools  bool
		noSearch       bool
		wantTools      string
		wantToolPhrase string
	}{
		{name: "custom tools with a search provider", wantTools: "read_page,search_web",
			wantToolPhrase: "use read_page to read the best one, then read a deeper link it lists (Related headings) or use search_web to find a better page."},
		{name: "custom tools without a search provider", noSearch: true, wantTools: "read_page,WebSearch",
			wantToolPhrase: "use read_page to read the best one, then read a deeper link it lists (Related headings) or use WebSearch to find a better page."},
		{name: "SDK web fallback", noCustomTools: true, wantTools: "WebFetch,WebSearch",
			wantToolPhrase: "use WebFetch to read the best one, then read a deeper link it lists (Related headings) or use WebSearch to find a better page."},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := types.AgentRunRequest{}

			shared.ApplyTaskPolicy(&request, shared.TaskPolicyOptions{Task: shared.TaskResearchWithOfficialLink,
				Role: sharedmodels.ProfileResearcher, Profile: *profile,
				FallbackToSDKTools: testCase.noCustomTools, NoSearchProvider: testCase.noSearch})
			toolLine := shared.ResearchToolInstruction(true, !testCase.noCustomTools, !testCase.noSearch)

			if strings.Join(request.AllowedTools, ",") != testCase.wantTools {
				t.Errorf("expected tools %s, got %v", testCase.wantTools, request.AllowedTools)
			}
			if !strings.HasPrefix(toolLine, "Start with the official links: ") || !strings.HasSuffix(toolLine, testCase.wantToolPhrase) {
				t.Errorf("expected the start-then-follow tool line, got %q", toolLine)
			}
		})
	}
}
