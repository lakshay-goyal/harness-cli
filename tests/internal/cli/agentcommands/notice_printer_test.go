package agentcommands_test

import (
	"bytes"
	"encoding/json"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"
)

// V10: a command without a session screen prints the notices of Forge, such as "still installing", one per line, and
// nothing of what the model says.
func TestNoticePrinterPrintsOnlyTheNoticesOfForge(t *testing.T) {
	var output bytes.Buffer
	printEvent := agentcommands.NewNoticePrinter(&output)

	for _, data := range []types.AssistantTextData{{Text: "Still installing after 15 s.", Notice: true}, {Text: "model text"}} {
		encoded, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		printEvent(types.Event{Type: eventadapters.EventTypeAssistantText, Data: encoded})
	}

	if output.String() != "Still installing after 15 s.\n" {
		t.Errorf("printed %q, want the one notice", output.String())
	}
}
