package commands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/commands"
	"harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// memoryTestHost is a host with a real memory service and one running session.
type memoryTestHost struct {
	difficultyTestHost
	session       *types.Session
	memoryService types.MemoryService
}

func (host *memoryTestHost) SessionState() *types.Session       { return host.session }
func (host *memoryTestHost) MemoryService() types.MemoryService { return host.memoryService }

// newMemoryTestHost builds the host on empty in-memory stores. projectFacts is the project's facts.md as it is now.
func newMemoryTestHost(t *testing.T, projectFacts string) *memoryTestHost {
	t.Helper()
	projectStore := storage.NewMemoryFileStore()
	if err := projectStore.WriteFile("memory/facts.md", []byte(projectFacts)); err != nil {
		t.Fatal(err)
	}
	return &memoryTestHost{
		session: &types.Session{Messages: []types.ChatMessage{{Role: openrouteradapters.ChatRoleSystem, Content: "system"}}},
		memoryService: agent.NewMemoryService(types.MemoryDependencies{
			GlobalMemoryRepository:  agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore()),
			ProjectMemoryRepository: agentrepositories.NewMemoryRepository(projectStore),
			SecretScanner:           shared.NewSecretScanner(),
			Logger:                  testutil.DiscardLogger(),
		}),
	}
}

func TestMemoryChangesAreToldToTheRunningConversation(t *testing.T) {
	testCases := []struct {
		name      string
		arguments string
		wantNote  []string // empty: the conversation stays as it was
	}{
		{name: "remember", arguments: "remember global fact timezone: Asia/Kolkata", wantNote: []string{"saved", "global fact", "timezone", "Asia/Kolkata"}},
		{name: "forget", arguments: "forget project fact tone", wantNote: []string{"deleted", "project fact", "tone"}},
		{name: "forget a missing entry", arguments: "forget project fact nothing-here"},
		{name: "a refused secret", arguments: "remember global fact key: sk-or-v1-" + strings.Repeat("0123456789abcdef", 4)},
		{name: "show", arguments: "show"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			host := newMemoryTestHost(t, "- **tone**: short answers\n")
			command, _ := commands.Lookup("/memory")

			command.Run(host, testCase.arguments)

			messages := host.session.Messages
			if messages[0].Content != "system" {
				t.Fatalf("system prompt = %q, want it unchanged", messages[0].Content)
			}
			if len(testCase.wantNote) == 0 {
				if len(messages) != 1 {
					t.Fatalf("messages = %+v, want no note", messages)
				}
				return
			}
			if len(messages) != 2 || messages[1].Role != openrouteradapters.ChatRoleUser {
				t.Fatalf("messages = %+v, want one user note", messages)
			}
			for _, want := range testCase.wantNote {
				if !strings.Contains(messages[1].Content, want) {
					t.Errorf("note = %q, want %q in it", messages[1].Content, want)
				}
			}
		})
	}
}

func TestMemoryCommandShowsHandWrittenLinesButNoSecret(t *testing.T) {
	host := newMemoryTestHost(t, "- Never send email on Sundays\n- password: hunter2-hunter2\n")
	command, _ := commands.Lookup("/memory")

	command.Run(host, "")

	output := strings.Join(host.notices, "\n")
	if !strings.Contains(output, "- Never send email on Sundays") || strings.Contains(output, "hunter2") {
		t.Fatalf("/memory output = %q; want the plain bullet and not the password", output)
	}
}
