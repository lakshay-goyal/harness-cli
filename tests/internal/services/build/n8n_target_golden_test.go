package build_test

import (
	"os"
	"path/filepath"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// n8nGoldenFolder is where the n8n golden cases live.
const n8nGoldenFolder = "testdata/golden/n8n"

// n8nGoldenCompare compiles a spec and checks the three files against the golden folder of the case.
// With the S34 -update flag (typeScriptGoldenUpdate) it rewrites the folder instead.
func n8nGoldenCompare(t *testing.T, caseName string, spec *designmodels.WorkflowSpec) {
	t.Helper()

	outputStore := storage.NewMemoryFileStore()
	result, err := n8nTestNewTarget(t).Compile(spec, testutil.NewJobSearchIntent(), outputStore)
	if err != nil {
		t.Fatalf("expected %s to compile to n8n, got %v", spec.ID, err)
	}
	goldenFolder := filepath.Join(n8nGoldenFolder, caseName)
	for _, path := range result.Files {
		actual := n8nTestRead(t, outputStore, path)
		goldenPath := filepath.Join(goldenFolder, filepath.FromSlash(path))
		if *typeScriptGoldenUpdate {
			n8nGoldenWrite(t, goldenPath, actual)
			continue
		}
		expected, readError := os.ReadFile(goldenPath)
		if readError != nil {
			t.Errorf("golden copy of %s is missing: %v", path, readError)
			continue
		}
		if string(expected) != actual {
			t.Errorf("%s differs from its golden copy:\nwant:\n%s\ngot:\n%s", path, expected, actual)
		}
	}
}

// n8nGoldenWrite writes one golden file and its folder.
func n8nGoldenWrite(t *testing.T, goldenPath string, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
		t.Fatalf("could not create the golden folder: %v", err)
	}
	if err := os.WriteFile(goldenPath, []byte(content), 0o644); err != nil {
		t.Fatalf("could not write %s: %v", goldenPath, err)
	}
}

// newN8nSupportedKindsSpec returns a webhook spec with every node kind n8n supports, in a chain.
func newN8nSupportedKindsSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "supported-kinds",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Lead": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"email": {Type: "string", Format: "email"}, "score": {Type: "integer"}}},
		},
		Secrets: []string{"CRM_API_TOKEN"},
		Nodes: []designmodels.SpecNode{
			{ID: "fetch", Kind: designmodels.NodeKindAction, Uses: "mcp:x/read_timeline", Effects: designmodels.NodeEffectRead, Out: designmodels.NodeOutput{Schema: "Lead"}},
			{ID: "crm", Kind: designmodels.NodeKindAction, Uses: "mcp:hubspot/create_contact", Effects: designmodels.NodeEffectExternalWrite, DataEgress: []string{"api.hubapi.com"}},
			{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "claude-sonnet-5-5", Prompt: "prompts/draft.md@2"},
			{ID: "guard", Kind: designmodels.NodeKindCheck, Rules: []string{"a \"quote\"\n*/ </script>", "no_duplicates"}, OnFail: "stop"},
			{ID: "shape", Kind: designmodels.NodeKindTransform},
			{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: "90m"},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "slack", Timeout: "4h"}},
			{ID: "remember", Kind: designmodels.NodeKindStore, IdempotencyKey: "sha256(email)", Retry: &designmodels.RetryPolicy{Max: 2}, RateLimit: "research://claims/C1"},
		},
		Edges: [][2]string{{"fetch", "crm"}, {"crm", "draft"}, {"draft", "guard"}, {"guard", "shape"}, {"shape", "pause"}, {"pause", "approve"}, {"approve", "remember"}},
	}
}

// T16 (R20, R06): the S05 x_posting fixture compiles to the golden files of golden/n8n/x_posting.
func TestN8nTargetMatchesGoldenXPosting(t *testing.T) {
	fileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")
	spec, err := designrepositories.NewSpecRepository(fileStore).FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the x_posting fixture: %v", err)
	}

	n8nGoldenCompare(t, "x_posting", spec)
}

// T17 (R20, R06): a spec with every supported kind compiles to the golden files of golden/n8n/supported_kinds.
func TestN8nTargetMatchesGoldenSupportedKinds(t *testing.T) {
	n8nGoldenCompare(t, "supported_kinds", newN8nSupportedKindsSpec())
}
