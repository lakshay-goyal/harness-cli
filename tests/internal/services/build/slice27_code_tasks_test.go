package build_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T1: the code task is one function with a sample input and output; closed names and unknown escape are in the prompt.
func TestSlice27CodeTaskWritesOneFunctionWithSampleInputOutput(t *testing.T) {
	spec := buildPromptTestSpec()
	intent := testutil.NewXPostingIntent()
	prompt := build.BuildNodePrompt(types.NodePromptInput{
		Node: spec.Nodes[0], Spec: spec, Intent: intent, CurrentBody: "// body\n",
	})
	if !strings.HasPrefix(prompt, "TASK: small_function: write one function with a sample input and output for node draft\n") {
		t.Errorf("expected the one-function task card, got %q", prompt[:min(len(prompt), 200)])
	}
	for _, want := range []string{
		"Write one function with a sample input and output",
		`<forge-data name="sample_io">`,
		`"input":{"item":"sample"}`,
		`"unknown": "reason"`,
		"Use only block and model names from the spec",
		"Plan the one function first: at most 15 words per step",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("expected %q in the code prompt, got %q", want, prompt[:min(len(prompt), 500)])
		}
	}
	node := designmodels.SpecNode{ID: "guard", Kind: designmodels.NodeKindCheck}
	if out := build.BuildNodePrompt(types.NodePromptInput{Node: node, Spec: spec, Intent: intent, CurrentBody: "// body\n"}); !strings.Contains(out, `<forge-data name="sample_io">`) {
		t.Errorf("expected sample input/output for a check node too")
	}
}
