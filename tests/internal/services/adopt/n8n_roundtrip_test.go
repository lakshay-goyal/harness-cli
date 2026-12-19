package adopt_test

import (
	"encoding/json"
	"strings"
	"testing"

	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/adopt"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T3/T5 (S02-100): reading our own n8n file back with the existing ImportN8nWorkflow gives the same steps in the
// same order, with no unknown node type findings.
func TestImportN8nWorkflowRoundtripKeepsTheSameSteps(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "Europe/London"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 7 * * *", "tz": "Europe/London"}},
			{ID: "read", Kind: designmodels.NodeKindAction, Block: "feed.read", Effects: designmodels.NodeEffectRead, Settings: map[string]any{"url": "https://news.example.com/rss"}},
			{ID: "fresh", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}},
			{ID: "limit", Kind: designmodels.NodeKindTransform, Block: "list.limit", Settings: map[string]any{"max": 5}},
			{ID: "combine", Kind: designmodels.NodeKindTransform, Block: "list.combine", Settings: map[string]any{"unique": false}},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition", Settings: map[string]any{"field": "items", "not_equals": []any{}, "true_node": "summarize", "false_node": "nothing"}},
			{ID: "summarize", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Summarise the news items.", "model": "tier:fast"}},
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite,
				Settings: map[string]any{"to": "news@example.com", "subject": "Daily news", "body": "Digest"}},
			{ID: "nothing", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectWrite,
				Settings: map[string]any{"message": "nothing new", "level": "info"}},
		},
		Edges: [][2]string{{"start", "read"}, {"read", "fresh"}, {"fresh", "limit"}, {"limit", "combine"}, {"combine", "has_news"}, {"has_news", "summarize"}, {"has_news", "nothing"}, {"summarize", "send"}},
	}
	intent := testutil.NewJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	store := storage.NewMemoryFileStore()
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("b", 64), nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Compile(spec, intent, store); err != nil {
		t.Fatalf("n8n compile: %v", err)
	}
	workflowJSON, err := store.ReadFile("n8n/workflow.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog buildmodels.N8nNodeTypeCatalog
	if err := json.Unmarshal(assets.N8nNodeTypesJSON, &catalog); err != nil {
		t.Fatal(err)
	}
	imported, err := adopt.ImportN8nWorkflow(workflowJSON, "news-email", catalog, func(text string) string { return text })
	if err != nil {
		t.Fatalf("ImportN8nWorkflow: %v", err)
	}
	if imported.Spec.Trigger.Type != designmodels.SpecTriggerSchedule || imported.Spec.Trigger.Cron != "0 7 * * *" {
		t.Errorf("trigger not preserved: %+v", imported.Spec.Trigger)
	}
	originalIDs := []string{}
	for _, node := range spec.Nodes {
		originalIDs = append(originalIDs, node.ID)
	}
	importedIDs := []string{}
	for _, node := range imported.Spec.Nodes {
		importedIDs = append(importedIDs, node.ID)
	}
	if strings.Join(originalIDs, ",") != strings.Join(importedIDs, ",") {
		t.Errorf("step order changed: want %v, got %v", originalIDs, importedIDs)
	}
	for _, finding := range imported.NotImported {
		if strings.Contains(finding.Reason, "not known to Forge") {
			t.Errorf("our own n8n node type was unknown to the importer: %+v", finding)
		}
	}
	for _, node := range imported.Spec.Nodes {
		if node.ID == "read" && (node.Block != "feed.read" || node.Settings["url"] != "https://news.example.com/rss") {
			t.Errorf("feed step not mapped back: %+v", node)
		}
		if node.ID == "fresh" && (node.Block != "list.new_only" || node.Settings["key"] != "link") {
			t.Errorf("dedupe step not mapped back: %+v", node)
		}
		if node.ID == "limit" && (node.Block != "list.limit" || node.Settings["max"] != 5) {
			t.Errorf("limit step not mapped back: %+v", node)
		}
	}
}

// T2: older gmail 2.1 files still import.
func TestAdoptAcceptsOlderGmailVersion(t *testing.T) {
	node := map[string]any{"name": "Send", "type": "n8n-nodes-base.gmail", "typeVersion": 2.1, "position": []int{0, 0}, "parameters": map[string]any{"operation": "send"}}
	data, err := json.Marshal(map[string]any{"name": "old gmail", "nodes": []any{node}, "connections": map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := adopt.ImportN8nWorkflow(data, "old-gmail", adoptTestCatalog(t), adoptTestRedact)
	if err != nil {
		t.Fatalf("gmail 2.1 must still import: %v", err)
	}
	foundSend := false
	for _, node := range workflow.Spec.Nodes {
		if node.ID == "send" && node.Uses == "mcp:gmail/send" {
			foundSend = true
		}
	}
	if !foundSend {
		t.Errorf("expected the gmail 2.1 send step to import, got %+v", workflow.Spec.Nodes)
	}
}

var _ = intakemodels.IntentContract{}

// F5 (slice 19 review): a flow.condition (if) node with on_fail route(x) writes its error target on the third main
// output; ImportN8nWorkflow reads output index 2 of a branch node as the error route and keeps on_fail.
func TestImportN8nWorkflowRoundtripKeepsBranchErrorRoute(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "Europe/London"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 7 * * *", "tz": "Europe/London"}},
			{ID: "read", Kind: designmodels.NodeKindAction, Block: "feed.read", Effects: designmodels.NodeEffectRead, Settings: map[string]any{"url": "https://news.example.com/rss"}},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition", OnFail: "route(nothing)",
				Settings: map[string]any{"field": "title", "exists": true, "true_node": "summarize", "false_node": "nothing"}},
			{ID: "summarize", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Summarise the news items.", "model": "tier:fast"}},
			{ID: "nothing", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectWrite,
				Settings: map[string]any{"message": "nothing new", "level": "info"}},
		},
		Edges: [][2]string{{"start", "read"}, {"read", "has_news"}, {"has_news", "summarize"}, {"has_news", "nothing"}},
	}
	intent := testutil.NewJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	store := storage.NewMemoryFileStore()
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("c", 64), nil })
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Compile(spec, intent, store); err != nil {
		t.Fatalf("n8n compile: %v", err)
	}
	workflowJSON, err := store.ReadFile("n8n/workflow.json")
	if err != nil {
		t.Fatal(err)
	}
	var catalog buildmodels.N8nNodeTypeCatalog
	if err := json.Unmarshal(assets.N8nNodeTypesJSON, &catalog); err != nil {
		t.Fatal(err)
	}
	imported, err := adopt.ImportN8nWorkflow(workflowJSON, "news-email", catalog, func(text string) string { return text })
	if err != nil {
		t.Fatalf("ImportN8nWorkflow: %v", err)
	}
	found := false
	for _, node := range imported.Spec.Nodes {
		if node.ID == "has_news" {
			found = true
			if node.OnFail != "route(nothing)" {
				t.Errorf("branch error route was not imported as on_fail: %+v", node)
			}
		}
	}
	if !found {
		t.Fatalf("branch node missing from imported spec: %+v", imported.Spec.Nodes)
	}
	for _, finding := range imported.NotImported {
		if strings.Contains(finding.Reason, "only one error route") {
			t.Errorf("branch error route was treated as a second error route: %+v", finding)
		}
	}
}
