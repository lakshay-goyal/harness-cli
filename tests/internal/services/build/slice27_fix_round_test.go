package build_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/build"
)

// Fix 8/minor: node body schema allows unknown with a reason and the builder plan; Go checks both.
func TestSlice27FixNodeBodyAcceptsUnknownAndChecksPlan(t *testing.T) {
	schemaText := string(assets.NodeBodySchemaJSON)
	if !strings.Contains(schemaText, `"unknown"`) || !strings.Contains(schemaText, `"plan"`) {
		t.Errorf("expected unknown escape and plan in node_body schema, got %s", schemaText)
	}
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindTransform}
	raw := json.RawMessage(`{"node_id":"draft","body_ts":"export function run(input) { return input; }\n","prompt_md":"","notes":"ok","unknown":"the page was not available"}`)
	output, err := build.ParseNodeBodyOutput(raw, node)
	if err != nil {
		t.Fatalf("expected legal unknown with a reason accepted, got %v", err)
	}
	if output.Unknown != "the page was not available" {
		t.Errorf("unknown reason = %q", output.Unknown)
	}
	badUnknown := json.RawMessage(`{"node_id":"draft","body_ts":"body","prompt_md":"","notes":"ok","unknown":""}`)
	if _, err := build.ParseNodeBodyOutput(badUnknown, node); err == nil {
		t.Errorf("expected blank unknown reason refused")
	}
	badPlan := json.RawMessage(`{"node_id":"draft","body_ts":"body","prompt_md":"","notes":"ok","plan":{"plan":[{"step":"x","serves":["R1"],"because":"one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen"}],"conflicts":[],"missing":[]}}`)
	if _, err := build.ParseNodeBodyOutput(badPlan, node); err == nil || !strings.Contains(err.Error(), "limit is 15") {
		t.Errorf("expected invalid plan refused by Go, got %v", err)
	}
}
