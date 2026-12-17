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
