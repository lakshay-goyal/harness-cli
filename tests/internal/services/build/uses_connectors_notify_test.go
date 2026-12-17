package build_test

import (
	"strings"
	"testing"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// Checkpoint C B1: the built-in log: notify target is not an MCP connector, so a plain Python workflow that only
// reports failures to log: must not install or require the mcp package.
func TestPlainPythonWithLogNotifyDoesNotRequireMCP(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email",
		Nodes:   []designmodels.SpecNode{{ID: "start", Kind: designmodels.NodeKindTrigger}},
		OnError: &designmodels.SpecErrorPolicy{Notify: "log:"},
	}
	if definitions.UsesConnectors(spec, nil) {
		t.Error("log: notify target must not count as a connector")
	}
	packages, err := compiletarget.PinnedPythonPackages(intakemodels.FrameworkPython, definitions.UsesConnectors(spec, nil))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range packages {
		if strings.HasPrefix(line, "mcp==") {
			t.Errorf("plain Python with log: notify must not require mcp, got %v", packages)
		}
	}
	withSlack := &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email",
		Nodes:   []designmodels.SpecNode{{ID: "start", Kind: designmodels.NodeKindTrigger}},
		OnError: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"},
	}
	if !definitions.UsesConnectors(withSlack, nil) {
		t.Error("slack:#ops notify target must count as a connector")
	}
	intentLog := &intakemodels.IntentContract{FailurePolicy: intakemodels.FailurePolicy{Notify: "log:"}}
	if definitions.UsesConnectors(&designmodels.WorkflowSpec{}, intentLog) {
		t.Error("intent log: notify target must not count as a connector")
	}
	if !definitions.UsesConnectors(&designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{{ID: "send", Uses: "mcp:email/send_email"}}}, nil) {
		t.Error("a node connector must count as a connector")
	}
}
