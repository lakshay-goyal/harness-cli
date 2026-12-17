package shared_test

import (
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/services/shared"
)

// T1: ProductLine puts the exact framework line at the top of every prompt.
func TestProductLineNamesTheFrameworkVersionAndPython(t *testing.T) {
	line := shared.ProductLine("langgraph")
	want := "Framework: langgraph 1.3.4 (Python 3.11). Build only for this framework. Do not propose another one."
	if line != want {
		t.Errorf("ProductLine(langgraph) = %q, want %q", line, want)
	}
	for _, framework := range []string{"typescript", "python", "crewai", "langgraph", "n8n", "agent-sdk"} {
		got := shared.ProductLine(framework)
		if !strings.HasPrefix(got, "Framework: "+framework+" ") || !strings.HasSuffix(got, "Build only for this framework. Do not propose another one.") {
			t.Errorf("ProductLine(%s) = %q", framework, got)
		}
	}
	if assets.FrameworkPage("langgraph") == "" {
		t.Error("expected the langgraph page to be embedded")
	}
}
