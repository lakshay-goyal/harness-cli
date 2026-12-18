package design_test

import (
	"strings"
	"testing"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
)

// 012 slice 8 review F03: every rule message that only says what is wrong gets its fix text from WithFixTexts.
func TestWithFixTextsAddsTheFixOfEveryRuleThatHasOne(t *testing.T) {
	cases := []struct {
		name        string
		change      func(spec *designmodels.WorkflowSpec)
		expectedFix string
	}{
		{"version", func(spec *designmodels.WorkflowSpec) { spec.Version = 2 }, "write version: 1"},
		{"trigger takes no cron or every", setTrigger(designmodels.SpecTrigger{Type: "manual", Every: "1h"}), "remove cron and every"},
		{"required not in properties", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "object", Required: []string{"missing"}}}), "add it to properties or remove it from required"},
		{"items on a string", setSchemas(map[string]designmodels.JSONSchemaSubset{"A": {Type: "string", Items: &designmodels.JSONSchemaSubset{Type: "string"}}}), "remove items or set type to array"},
		{"blank secret", func(spec *designmodels.WorkflowSpec) { spec.Secrets = []string{""} }, "write the name or remove it"},
		{"node id used twice", addNode(designmodels.SpecNode{ID: "store", Kind: "transform"}), "give every node its own id"},
		{"binding to an unknown node", setStoreInput("row", "ghost.out.text"), "bind a node of this design"},
		{"schema not defined", changeFetch(func(node *designmodels.SpecNode) { node.Out.Schema = "Nothing" }), "add it to schemas or name one that is there"},
		{"negative retry max", changeFetch(func(node *designmodels.SpecNode) { node.Retry = &designmodels.RetryPolicy{Max: -1} }), "use 0 to 10"},
		{"blank retry event", changeFetch(func(node *designmodels.SpecNode) { node.Retry = &designmodels.RetryPolicy{On: []string{""}} }), "use 429, 5xx, timeout or 500-599, or remove it"},
		{"route to an unknown node", changeFetch(func(node *designmodels.SpecNode) { node.OnFail = "route(ghost)" }), "route to a node of this design or use stop"},
		{"negative step cap", changeFetch(func(node *designmodels.SpecNode) { node.StepCap = -1 }), "use 0 or more"},
		{"negative verify.k", changeFetch(func(node *designmodels.SpecNode) { node.Verify.K = -1 }), "use 0 or more"},
		{"blank list entry", changeFetch(func(node *designmodels.SpecNode) { node.DataEgress = []string{""} }), "write a text or remove it"},
		{"edge to an unknown node", func(spec *designmodels.WorkflowSpec) { spec.Edges = append(spec.Edges, [2]string{"fetch", "ghost"}) }, "name a node of this design or remove the edge"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newMinimalValidSpec()
			testCase.change(spec)

			problems := definitions.WithFixTexts(newTestSpecService(storage.NewMemoryFileStore()).CheckSpec(spec))

			if len(problems) != 1 {
				t.Fatalf("expected one problem, got %+v", problems)
			}
			if !strings.HasSuffix(problems[0].Message, "; "+testCase.expectedFix) {
				t.Errorf("expected the message to end with the fix %q, got %q", testCase.expectedFix, problems[0].Message)
			}
		})
	}
}
