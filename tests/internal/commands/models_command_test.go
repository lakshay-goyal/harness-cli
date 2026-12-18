package commands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/commands"
)

// Fix 14: the chat has a /models command to set a job model or show the models block.
func TestSlice30FixModelsSlashCommandExistsAndValidates(t *testing.T) {
	slashCommand, found := commands.Lookup("/models")
	if !found || slashCommand.Name != "/models" {
		t.Fatalf("expected /models command, found %v", found)
	}
	if !strings.Contains(commands.HelpText(), "/models") {
		t.Error("/help must mention /models")
	}
}
