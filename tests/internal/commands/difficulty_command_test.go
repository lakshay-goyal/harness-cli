package commands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/commands"
	"harness_cli/internal/types"
)

type difficultyTestHost struct {
	number   int
	notices  []string
	errors   []string
	setCalls []int
}

func (host *difficultyTestHost) PrintNotice(message string) {
	host.notices = append(host.notices, message)
}
func (host *difficultyTestHost) PrintError(message string) {
	host.errors = append(host.errors, message)
}
func (host *difficultyTestHost) SessionState() *types.Session       { return &types.Session{} }
func (host *difficultyTestHost) SessionUsage() types.SessionUsage   { return types.SessionUsage{} }
func (host *difficultyTestHost) IsLoggedIn() bool                   { return true }
func (host *difficultyTestHost) ToolNames() []string                { return nil }
func (host *difficultyTestHost) MemoryService() types.MemoryService { return nil }
func (host *difficultyTestHost) ReflectionIsDue() bool              { return false }
func (host *difficultyTestHost) ClearConversation()                 {}
func (host *difficultyTestHost) OpenLogin()                         {}
func (host *difficultyTestHost) RunSetupCheck()                     {}
func (host *difficultyTestHost) SetDifficulty(number int) error {
	host.number = number
	host.setCalls = append(host.setCalls, number)
	return nil
}
func (host *difficultyTestHost) CurrentDifficulty() int { return host.number }

// T8: /difficulty 4 sets the number in Go with no model call; invalid input is refused.
func TestDifficultyCommandReadsAndSetsTheNumberInGo(t *testing.T) {
	host := &difficultyTestHost{number: 2}
	command, found := commands.Lookup("/difficulty")
	if !found {
		t.Fatalf("/difficulty is not registered")
	}

	command.Run(host, "")
	if len(host.notices) == 0 || !strings.Contains(host.notices[0], "2") {
		t.Errorf("expected the current number, got %v", host.notices)
	}

	command.Run(host, "4")
	if len(host.setCalls) != 1 || host.setCalls[0] != 4 || host.number != 4 {
		t.Errorf("expected SetDifficulty(4), got calls %v number %d", host.setCalls, host.number)
	}
	command.Run(host, "9")
	if len(host.errors) == 0 {
		t.Errorf("expected an error for 9")
	}
}
