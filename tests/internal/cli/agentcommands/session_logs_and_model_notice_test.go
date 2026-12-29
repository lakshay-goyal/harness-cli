package agentcommands_test

import (
	"path/filepath"
	"strings"
	"testing"
)

// noticeLoginService is a login service whose model list has something to say about one model.
type noticeLoginService struct {
	fakeLoginService
	misspelledModel string
}

// ModelNotice answers for the misspelled model only.
func (service *noticeLoginService) ModelNotice(model string) string {
	if model == service.misspelledModel {
		return "Check the spelling."
	}
	return ""
}

// CF-4: /model on the real screen sets a misspelled model and prints the notice of the login service.
func TestTheScreenPrintsTheNoticeOfAMisspelledModel(t *testing.T) {
	model, _ := newTestScreenForFixedLogin(&noticeLoginService{misspelledModel: "antropic/claude-opus"})

	typeText(model, "/model antropic/claude-opus")

	if model.Session.Model != "antropic/claude-opus" || !strings.Contains(printed(model), "Check the spelling.") {
		t.Errorf("expected the model set and the notice, got %q and %q", model.Session.Model, printed(model))
	}
}

// OB-5: /logs on the real screen prints the session log and the run folders of this project.
func TestTheScreenPrintsWhereTheLogsAre(t *testing.T) {
	forgeDirectory := filepath.Join(t.TempDir(), "state")
	t.Setenv("FORGE_DIR", forgeDirectory)
	t.Setenv("HOME", t.TempDir())
	model, _ := newTestScreenForFixedLogin(&noticeLoginService{})

	typeText(model, "/logs")

	for _, expectedPath := range []string{"session.log", filepath.Join(forgeDirectory, "runs")} {
		if !strings.Contains(printed(model), expectedPath) {
			t.Errorf("expected %q in %q", expectedPath, printed(model))
		}
	}
}
