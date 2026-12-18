package verify_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
)

// Round 2 minor + final major: the fix loop allows agent-sdk and reads/writes its export-scoped node paths.
func TestSlice30Round2FixLoopAllowsAgentSDK(t *testing.T) {
	fixture := newFixLoopFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "agent-sdk"}
	prefixedBody := "// prefixed agent-sdk body\nexport const prefixed = true;\n"
	prefixedPrompt := "prefixed agent-sdk prompt\n"
	fixLoopWriteProjectFile(t, fixture.projectStore.MemoryFileStore, "exports/agent-sdk/src/nodes/draft/body.ts", prefixedBody)
	fixLoopWriteProjectFile(t, fixture.projectStore.MemoryFileStore, "exports/agent-sdk/prompts/draft.md", prefixedPrompt)
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))

	outcome, err := fixture.run(requests.VerifyRequest{}, verify.UseConfiguredFixTries)

	if err != nil {
		t.Fatalf("expected agent-sdk fix loop to repair, got %v", err)
	}
	if outcome.Blocked != nil {
		t.Fatalf("agent-sdk must not be blocked as an unsupported framework: %+v", outcome.Blocked)
	}
	if len(fixture.coreAdapter.requests) != 1 {
		t.Fatalf("expected one builder repair call, got %d", len(fixture.coreAdapter.requests))
	}
	request := fixture.coreAdapter.requests[0]
	wantPaths := []string{"exports/agent-sdk/prompts/draft.md", "exports/agent-sdk/src/nodes/draft/body.ts"}
	for _, want := range wantPaths {
		foundWrite := false
		for _, got := range request.WriteAllowlist {
			if got == want {
				foundWrite = true
			}
		}
		if !foundWrite {
			t.Errorf("WriteAllowlist = %v, want %s", request.WriteAllowlist, want)
		}
		foundWrite = false
		for _, got := range request.ReadAllowlist {
			if got == want {
				foundWrite = true
			}
		}
		if !foundWrite {
			t.Errorf("ReadAllowlist = %v, want %s", request.ReadAllowlist, want)
		}
	}
	if !strings.Contains(request.Prompt, prefixedBody) || !strings.Contains(request.Prompt, prefixedPrompt) {
		t.Errorf("fix loop must read the prefixed agent-sdk body and prompt, got prompt %q", request.Prompt)
	}
	written := strings.Join(fixture.projectStore.writtenPaths, ",")
	if !strings.Contains(written, "exports/agent-sdk/src/nodes/draft/body.ts") || !strings.Contains(written, "exports/agent-sdk/prompts/draft.md") {
		t.Errorf("written paths = %v, want prefixed agent-sdk paths", fixture.projectStore.writtenPaths)
	}
	if strings.Contains(written, "src/nodes/draft/body.ts") && !strings.Contains(written, "exports/agent-sdk/src/nodes/draft/body.ts") {
		t.Errorf("root body must not be written for agent-sdk: %v", fixture.projectStore.writtenPaths)
	}
	if got := fixture.projectFile("exports/agent-sdk/src/nodes/draft/body.ts"); !strings.Contains(got, fixLoopDraftBody("1")) {
		t.Errorf("prefixed body was not repaired: %q", got)
	}
	if got := fixture.projectFile("src/nodes/draft/body.ts"); got != fixLoopStartBody {
		t.Errorf("root body must stay unchanged for agent-sdk, got %q", got)
	}
	if got := fixture.projectFile("prompts/draft.md"); got != fixLoopStartPrompt {
		t.Errorf("root prompt must stay unchanged for agent-sdk, got %q", got)
	}
}
