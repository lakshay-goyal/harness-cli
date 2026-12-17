package builderrors_test

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
)

// T3: compile_spec_unsupported says what is wrong, the suggested value and to say fix it in the chat.
func TestSlice26CompileSpecUnsupportedSaysWhatAndSuggestedValueAndFixItInChat(t *testing.T) {
	err := builderrors.NewErrCompileSpecUnsupported("publish", "uses", "uses must look like mcp:<connector>/<operation>")
	message := err.Error()
	for _, want := range []string{"uses must look like", "suggested value: mcp:<connector>/<operation>", `say "fix it" in the chat`} {
		if !strings.Contains(message, want) {
			t.Errorf("message %q does not contain %q", message, want)
		}
	}
	schemaErr := builderrors.NewErrCompileSpecUnsupported("", "schema name digest", "schema name must start with a capital letter and use only letters, digits and _")
	if !strings.Contains(schemaErr.Error(), "suggested value: Digest") {
		t.Errorf("expected the schema suggestion Digest, got %q", schemaErr.Error())
	}
}

// Slice 26 validator: every unsupported field has a concrete suggested value, never the generic fallback.
func TestSlice26CompileSpecUnsupportedHasConcreteSuggestionForEveryField(t *testing.T) {
	testCases := []struct {
		field  string
		reason string
		want   string
	}{
		{"kind", "the agent-sdk target needs exactly one agent node; found 0", "suggested value: agent"},
		{"kind", `the agent-sdk target compiles one agent node and at most one trigger node; node kind is "action"`, "suggested value: trigger"},
		{"kind", "the agent-sdk target allows at most one trigger node", "suggested value: trigger"},
		{"edges", "the agent-sdk target allows no edges", "suggested value: no edges"},
		{"edges", "the only edge allowed is [trigger, agent]", "suggested value: [trigger, agent]"},
		{"edges", `the edges form a cycle through draft, publish`, "suggested value: edges with no cycles and only known node ids"},
		{"tools", `tool "Bash" is not allowed`, "suggested value: Edit, Glob, Grep, NotebookEdit, Read, WebFetch, WebSearch, Write or mcp:<connector>/<operation>"},
		{"effects", `tool "Write" changes files, so effects must be write or external_write`, "suggested value: write or external_write"},
		{"replay", "field replay cannot be compiled by the agent-sdk target", "suggested value: remove replay"},
		{"human", "field human cannot be compiled by the agent-sdk target", "suggested value: remove human"},
		{"rules", "field rules cannot be compiled by the agent-sdk target", "suggested value: remove rules"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.field+" "+testCase.reason, func(t *testing.T) {
			message := builderrors.NewErrCompileSpecUnsupported("step", testCase.field, testCase.reason).Error()
			if !strings.Contains(message, testCase.want) {
				t.Errorf("message %q does not contain %q", message, testCase.want)
			}
			if strings.Contains(message, "a value that follows the rule in this message") {
				t.Errorf("message %q still uses the generic fallback suggestion", message)
			}
		})
	}
}
