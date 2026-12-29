package commands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/types"
)

// modelTestHost is a session screen with a model, the job models and a model list that knows one notice.
type modelTestHost struct {
	difficultyTestHost
	session types.Session
	jobs    map[string]string
	notice  string
}

func (host *modelTestHost) SessionState() *types.Session { return &host.session }
func (host *modelTestHost) ModelNotice(string) string    { return host.notice }
func (host *modelTestHost) ModelJobs() map[string]string { return host.jobs }
func (host *modelTestHost) SetModelJob(job, model string) error {
	host.jobs[job] = model
	return nil
}

// CF-3: /model says that it changes only the chat and where the other models are set.
func TestModelCommandSaysThatItChangesOnlyTheChat(t *testing.T) {
	host := &modelTestHost{}

	runCommandLine(t, host, "/model", "deepseek/deepseek-v4.1-flash")

	printed := strings.Join(host.notices, "\n")
	if host.session.Model != "deepseek/deepseek-v4.1-flash" || !strings.Contains(printed, "Model set to deepseek/deepseek-v4.1-flash") {
		t.Fatalf("expected the model set, got %q and %q", host.session.Model, printed)
	}
	if !strings.Contains(printed, "only the chat") || !strings.Contains(printed, "/models") {
		t.Errorf("expected the scope of the change, got %q", printed)
	}
	if len(host.notices) != 1 {
		t.Errorf("expected no second notice for a known model, got %v", host.notices)
	}
}

// CF-4: a misspelled model is still set, with a notice.
func TestModelCommandPrintsTheNoticeAndStillSetsTheModel(t *testing.T) {
	host := &modelTestHost{notice: "Check the spelling."}

	runCommandLine(t, host, "/model", "antropic/claude-opus")

	if host.session.Model != "antropic/claude-opus" || len(host.errors) != 0 {
		t.Errorf("expected the model set without an error, got %q and %v", host.session.Model, host.errors)
	}
	if len(host.notices) != 2 || host.notices[1] != "Check the spelling." {
		t.Errorf("expected the notice after the answer, got %v", host.notices)
	}
}

// CF-4: /model without an id shows the notice too, because --model and FORGE_AGENT_MODEL are not checked anywhere else.
func TestModelCommandShowsTheNoticeOfTheCurrentModel(t *testing.T) {
	host := &modelTestHost{session: types.Session{Model: "antropic/claude-opus"}, notice: "Check the spelling."}

	runCommandLine(t, host, "/model", "")

	if len(host.notices) != 2 || !strings.Contains(host.notices[0], "antropic/claude-opus") || host.notices[1] != "Check the spelling." {
		t.Errorf("expected the model and the notice, got %v", host.notices)
	}
}
