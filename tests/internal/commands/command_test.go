package commands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/commands"
)

func TestRegistryListsEverySlashCommandInHelp(t *testing.T) {
	allCommands := commands.All()
	wantNames := []string{"/help", "/login", "/setup", "/model", "/models", "/effort", "/difficulty", "/tools", "/cost", "/logs", "/memory", "/compact", "/clear", "/resume", "/exit"}
	if len(allCommands) != len(wantNames) {
		t.Fatalf("All() has %d commands, want %d", len(allCommands), len(wantNames))
	}
	helpText := commands.HelpText()
	for index, wantName := range wantNames {
		if allCommands[index].Name != wantName {
			t.Fatalf("command %d = %q, want %q", index, allCommands[index].Name, wantName)
		}
		if allCommands[index].Run == nil || len(allCommands[index].HelpLines) == 0 {
			t.Fatalf("command %q has no Run or no HelpLines", wantName)
		}
		if !strings.Contains(helpText, wantName) {
			t.Errorf("HelpText() does not mention %q:\n%s", wantName, helpText)
		}
	}
	if !strings.Contains(helpText, "Commands") || !strings.Contains(helpText, "Keys") {
		t.Fatalf("HelpText() = %q, want Commands and Keys sections", helpText)
	}
}

func TestLookupFindsNamesAndAliases(t *testing.T) {
	testCases := []struct {
		name     string
		wantName string
	}{
		{name: "/help", wantName: "/help"},
		{name: "/?", wantName: "/help"},
		{name: "/cost", wantName: "/cost"},
		{name: "/setup", wantName: "/setup"},
		{name: "/status", wantName: "/cost"},
		{name: "/quit", wantName: "/exit"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			slashCommand, found := commands.Lookup(testCase.name)
			if !found || slashCommand.Name != testCase.wantName {
				t.Fatalf("Lookup(%q) = %q, %v; want %q", testCase.name, slashCommand.Name, found, testCase.wantName)
			}
		})
	}
	if _, found := commands.Lookup("/deploy"); found {
		t.Fatal("Lookup(/deploy) found a command, want false")
	}
}

func TestEchoedLineHidesTheNameAndDescriptionOfRemember(t *testing.T) {
	echoed := commands.EchoedLine(strings.Fields("/memory remember global fact key: sk-or-v1-secret"))

	if echoed != "/memory remember global fact …" {
		t.Fatalf("EchoedLine() = %q, want the address only", echoed)
	}
	if got := commands.EchoedLine(strings.Fields("/memory forget global fact name")); got != "/memory forget global fact name" {
		t.Fatalf("EchoedLine() = %q, want the line as typed", got)
	}
}
