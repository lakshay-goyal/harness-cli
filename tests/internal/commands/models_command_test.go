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

// CF-4: /models refuses the ids /model refuses, and saves nothing.
func TestModelsCommandRefusesABatchVariantAndSavesNothing(t *testing.T) {
	host := &modelTestHost{jobs: map[string]string{"build": "claude-opus-5-5"}}

	runCommandLine(t, host, "/models", "build z-ai/glm-5.3-flash:batch")

	if len(host.errors) != 1 || !strings.Contains(host.errors[0], "batch") || len(host.notices) != 0 {
		t.Errorf("expected one error about the batch variant, got errors %v and notices %v", host.errors, host.notices)
	}
	if host.jobs["build"] != "claude-opus-5-5" {
		t.Errorf("expected the old model kept, got %q", host.jobs["build"])
	}
}

// CF-4: a misspelled job model is saved, with a notice. A reset names no model, so it has no notice.
func TestModelsCommandPrintsTheNoticeAndStillSavesTheModel(t *testing.T) {
	host := &modelTestHost{jobs: map[string]string{}, notice: "Check the spelling."}

	runCommandLine(t, host, "/models", "build antropic/claude-opus")
	runCommandLine(t, host, "/models", "design")

	expectedNotices := []string{"Model job build set to antropic/claude-opus", "Check the spelling.", "Model job design reset to default"}
	if host.jobs["build"] != "antropic/claude-opus" || strings.Join(host.notices, "|") != strings.Join(expectedNotices, "|") {
		t.Errorf("expected %v and the model saved, got %v and %v", expectedNotices, host.notices, host.jobs)
	}
}
