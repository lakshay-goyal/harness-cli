package agentcommands_test

import (
	"context"
	"strings"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"

	tea "github.com/charmbracelet/bubbletea"
)

// FixedFramework lets the older fake satisfy types.LoginService once it has this method: a plain fake has no
// framework saved yet. It lives here so the older test file stays untouched.
func (service *fakeLoginService) FixedFramework() (string, bool) {
	return "", false
}

// newTestScreenForFixedLogin builds the session screen like newTestScreen, on any login service.
func newTestScreenForFixedLogin(loginService types.LoginService) (*agentcommands.SessionModel, *int) {
	cancelled := 0
	dependencies := types.SessionDependencies{
		AgentService: &fakeAgentService{},
		LoginService: loginService,
		Version:      "test",
		Folder:       "~/project",
		Model:        "claude-opus-5-5",
		NewTurnContext: func() (context.Context, context.CancelFunc) {
			turnContext, cancel := context.WithCancel(context.Background())
			return turnContext, func() { cancelled++; cancel() }
		},
	}
	model := agentcommands.NewSessionModel(dependencies, &agentcommands.MessageSender{})
	model.PendingOutput = nil
	return model, &cancelled
}

// fixedFrameworkLoginService is a login service whose project already fixed its framework.
type fixedFrameworkLoginService struct {
	fakeLoginService
	fixedName string
}

func (service *fixedFrameworkLoginService) FixedFramework() (string, bool) {
	return service.fixedName, service.fixedName != ""
}

// T2 (S01-027): the first /login says the framework is fixed before it asks.
func TestFirstLoginBoxSaysTheFrameworkIsFixedBeforeAskingIt(t *testing.T) {
	loginService := &fixedFrameworkLoginService{}
	model, _ := newTestScreenForFixedLogin(loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	frameworkView := model.View() + printed(model)

	if !strings.Contains(frameworkView, "This is fixed for this project after you press Enter.") {
		t.Errorf("view = %q, want the fixed line next to the framework question", frameworkView)
	}
}

// T2 (S01-028): a later /login does not open the framework box, keeps the framework and prints the message.
func TestLaterLoginBoxDoesNotAskTheFrameworkAndPrintsTheMessage(t *testing.T) {
	loginService := &fixedFrameworkLoginService{fixedName: "crewai"}
	model, _ := newTestScreenForFixedLogin(loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	if command == nil {
		t.Fatal("Enter on the model step did not save the login: the framework box was opened")
	}
	model.Route(command())

	if len(loginService.loginCalls) != 1 {
		t.Fatalf("login calls = %d, want 1", len(loginService.loginCalls))
	}
	if framework := loginService.loginFrameworks[0]; framework != "" && framework != "crewai" {
		t.Errorf("login framework = %q, want the fixed one (or blank)", framework)
	}
	for _, line := range []string{
		"Framework for this project: crewai. It cannot be changed here.",
		"To change it, edit \"framework\" in .forge/config.json yourself.",
		"Names you can use: typescript, python, n8n, crewai, langgraph, agent-sdk",
	} {
		if !strings.Contains(printed(model), line) {
			t.Errorf("printed = %q, missing %q", printed(model), line)
		}
	}
}

// FrameworkSettledAtSigning is false: this fake has no contract.
func (service *fakeLoginService) FrameworkSettledAtSigning() bool { return false }

// ModelNotice is blank: this fake knows no model list.
func (service *fakeLoginService) ModelNotice(string) string { return "" }

// FrameworkSettledAtSigning is false: this fake has no contract.
func (service *fixedFrameworkLoginService) FrameworkSettledAtSigning() bool { return false }

// settledAtSigningLoginService is a login service whose contract settles the framework at signing.
type settledAtSigningLoginService struct{ fakeLoginService }

func (service *settledAtSigningLoginService) FrameworkSettledAtSigning() bool { return true }

// F2, D89: when the contract settles the framework, /login asks no framework and saves none.
func TestLoginBoxDoesNotAskTheFrameworkWhenTheContractSettlesIt(t *testing.T) {
	loginService := &settledAtSigningLoginService{}
	model, _ := newTestScreenForFixedLogin(loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	if command == nil {
		t.Fatal("Enter on the model step did not save the login: the framework box was opened")
	}
	model.Route(command())

	if len(loginService.loginFrameworks) != 1 || loginService.loginFrameworks[0] != "" {
		t.Errorf("login frameworks = %v, want one login with no framework", loginService.loginFrameworks)
	}
}
