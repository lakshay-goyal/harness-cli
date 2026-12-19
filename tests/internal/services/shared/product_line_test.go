package shared_test

import (
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/services/shared"
)

// T1: ProductLine puts the exact framework line at the top of every prompt.
func TestProductLineNamesTheFrameworkVersionAndPython(t *testing.T) {
	cases := map[string]string{
		"typescript": "Framework: typescript 22.18.0 (Node 22.18.0). Build only for this framework. Do not propose another one.",
		"python":     "Framework: python 3.11 (Python 3.11). Build only for this framework. Do not propose another one.",
		"crewai":     "Framework: crewai 1.15.52 (Python 3.11). Build only for this framework. Do not propose another one.",
		"langgraph":  "Framework: langgraph 1.3.4 (Python 3.11). Build only for this framework. Do not propose another one.",
		"n8n":        "Framework: n8n 2.50.14 (Node 24.0.0). Build only for this framework. Do not propose another one.",
		"agent-sdk":  "Framework: agent-sdk 0.3.332 (Node 22.18.0). Build only for this framework. Do not propose another one.",
	}
	for framework, want := range cases {
		if got := shared.ProductLine(framework); got != want {
			t.Errorf("ProductLine(%s) = %q, want %q", framework, got, want)
		}
	}
	if assets.FrameworkPage("langgraph") == "" {
		t.Error("expected the langgraph page to be embedded")
	}
}
