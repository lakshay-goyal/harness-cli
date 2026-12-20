package simulate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// httpReadChainSpec reads a JSON list, picks two ids in custom code that returns Forge's {items: [...]}, formats one
// line per id and writes the text: the chain whose n8n export left forge-demo's weather.md empty.
func httpReadChainSpec() *designmodels.WorkflowSpec {
	source := "const ids = JSON.parse(input.body);\n" +
		"if (items[0].body !== input.body) throw new Error(\"items must hold the incoming fields\");\n" +
		"return { items: ids.slice(0, 2).map((id) => ({ id })) };"
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "read-chain", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 8 * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 8 * * *", "tz": "UTC"}},
			{ID: "fetch", Kind: designmodels.NodeKindAction, Block: "http.read", Effects: designmodels.NodeEffectRead,
				Settings: map[string]any{"url": "https://example.com/ids.json"}},
			{ID: "pick", Kind: designmodels.NodeKindTransform, Block: "code.custom", Effects: designmodels.NodeEffectNone,
				Settings: map[string]any{"language": "javascript", "source": source}},
			{ID: "report", Kind: designmodels.NodeKindTransform, Block: "text.format", Effects: designmodels.NodeEffectNone,
				In: map[string]string{"items": "pick.out.items"}, Settings: map[string]any{"item": "- story {id}"}},
			{ID: "save", Kind: designmodels.NodeKindAction, Block: "file.write", Effects: designmodels.NodeEffectWrite,
				In: map[string]string{"text": "report.out.text"}, Settings: map[string]any{"path": "/data/out.md"}},
		},
		Edges: [][2]string{{"start", "fetch"}, {"fetch", "pick"}, {"pick", "report"}, {"report", "save"}},
	}
}

// compileHTTPReadChainMock compiles the chain for n8n and returns its mock workflow.
func compileHTTPReadChainMock(t *testing.T) buildmodels.N8nWorkflow {
	t.Helper()
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) { return n8nSlice19TestHash, nil })
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewMemoryFileStore()
	intent := &intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: "n8n"}}
	if _, err := target.Compile(httpReadChainSpec(), intent, store); err != nil {
		t.Fatalf("compile: %v", err)
	}
	content, err := store.ReadFile(n8ntarget.N8nMockWorkflowPath)
	if err != nil {
		t.Fatal(err)
	}
	var mock buildmodels.N8nWorkflow
	if err := json.Unmarshal(content, &mock); err != nil {
		t.Fatal(err)
	}
	return mock
}

// The sample stand-in hid forge-demo's bug by answering in Forge's shape; it now answers like n8n's HTTP Request
// node (full text response), so the http.read result node and the code after it run on what n8n really gives.
func TestSampleHTTPStandInAnswersLikeTheN8nHTTPRequestNode(t *testing.T) {
	mock := compileHTTPReadChainMock(t)

	testCopy, err := n8ntarget.BuildTestCopy(mock, n8ntarget.N8nTestCopyOptions{SampleHTTP: true})

	if err != nil {
		t.Fatal(err)
	}
	for _, node := range testCopy.Nodes {
		if node.Name != "fetch" {
			continue
		}
		code, _ := node.Parameters["jsCode"].(string)
		if !strings.Contains(code, "statusCode: 200") || !strings.Contains(code, "data: ") || strings.Contains(code, "body: ") {
			t.Errorf("the stand-in must answer with n8n's {statusCode, data}, got:\n%s", code)
		}
		return
	}
	t.Fatal("the test copy has no fetch node")
}

// Real pinned n8n: the stand-in's response goes through the result node, custom code reads input.body and items,
// and text.format opens the {items: [...]} list, so the text holds one line per id. Skips when docker or the
// pinned image is unavailable.
func TestN8nPinnedContainerRunsTheHTTPReadChainWithTheRealCodeNodes(t *testing.T) {
	t.Parallel()
	testCopy, err := n8ntarget.BuildTestCopy(compileHTTPReadChainMock(t), n8ntarget.N8nTestCopyOptions{SampleHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	workflowJSON, err := json.Marshal(testCopy)
	if err != nil {
		t.Fatal(err)
	}
	runner := processadapters.NewN8nContainerRunner(processadapters.NewProcessRunner(), processadapters.DescribeN8nImage("2.50.14"))

	run, err := runner.ExecuteWorkflow(context.Background(), workflowJSON, 1)

	if err != nil {
		t.Fatalf("container run: %v", err)
	}
	if !run.Available {
		t.Skip("not checked: " + run.UnavailableReason)
	}
	if text := n8nNodeOutputText(t, run.Stdout, "report"); text != "- story 1\n- story 2" {
		t.Errorf("report text = %q, want one line per picked id\nstdout tail: %s", text, tailText(run.Stdout))
	}
}

// n8nNodeOutputText reads the text field of a node's first output item from `n8n execute --rawOutput`.
func n8nNodeOutputText(t *testing.T, stdout []byte, nodeName string) string {
	t.Helper()
	start := bytes.IndexByte(stdout, '{')
	if start < 0 {
		t.Fatalf("no execution JSON in the output: %s", tailText(stdout))
	}
	var execution struct {
		Data struct {
			ResultData struct {
				RunData map[string][]struct {
					Data struct {
						Main [][]struct {
							JSON map[string]any `json:"json"`
						} `json:"main"`
					} `json:"data"`
				} `json:"runData"`
			} `json:"resultData"`
		} `json:"data"`
	}
	if err := json.NewDecoder(bytes.NewReader(stdout[start:])).Decode(&execution); err != nil {
		t.Fatalf("execution JSON: %v", err)
	}
	runs := execution.Data.ResultData.RunData[nodeName]
	if len(runs) == 0 || len(runs[0].Data.Main) == 0 || len(runs[0].Data.Main[0]) == 0 {
		t.Fatalf("node %s did not run: %s", nodeName, tailText(stdout))
	}
	text, _ := runs[0].Data.Main[0][0].JSON["text"].(string)
	return text
}

// tailText is the last part of a long output, for failure messages.
func tailText(output []byte) string {
	const keep = 1500
	if len(output) <= keep {
		return string(output)
	}
	return string(output[len(output)-keep:])
}
