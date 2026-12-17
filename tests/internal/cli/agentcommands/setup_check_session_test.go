package agentcommands_test

import (
	"context"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// sessionSetupService returns scripted setup items and counts checks.
type sessionSetupService struct {
	items       []types.SetupCheckItem
	checks      int
	canRepair   bool
	repairCalls int
	repairItems []types.SetupCheckItem
}

func (service *sessionSetupService) Check(context.Context) []types.SetupCheckItem {
	service.checks++
	return service.items
}

func (service *sessionSetupService) CanRepairHelper() bool { return service.canRepair }

func (service *sessionSetupService) RepairHelper(context.Context) error {
	service.repairCalls++
	if service.repairItems != nil {
		service.items = service.repairItems
	}
	return nil
}

func sessionReadyItems() []types.SetupCheckItem {
	return []types.SetupCheckItem{
		{Name: types.SetupItemOpenRouterKey, Status: types.SetupStatusOK, Found: "saved"},
		{Name: types.SetupItemNode, Status: types.SetupStatusOK, Found: "v26.8.1"},
		{Name: types.SetupItemHelperSDK, Status: types.SetupStatusOK, Found: "0.3.332"},
	}
}

func sessionMissingHelperItems() []types.SetupCheckItem {
	return []types.SetupCheckItem{
		{Name: types.SetupItemOpenRouterKey, Status: types.SetupStatusOK, Found: "saved"},
		{Name: types.SetupItemNode, Status: types.SetupStatusOK, Found: "v26.8.1"},
		{Name: types.SetupItemHelperSDK, Status: types.SetupStatusMissing, Found: "its package is not installed", Needed: "0.3.332", Fix: "cd /repo/sidecars/typescript && npm ci"},
	}
}

func newScreenWithSetup(agentService *fakeAgentService, loginService types.LoginService, setupCheckService types.SetupCheckService) *agentcommands.SessionModel {
	dependencies := types.SessionDependencies{
		AgentService:      agentService,
		LoginService:      loginService,
		SetupCheckService: setupCheckService,
		Version:           "test",
		Folder:            "~/project",
		Model:             "claude-opus-5-5",
		NewTurnContext:    newTurnContextForTest(),
	}
	model := agentcommands.NewSessionModel(dependencies, &agentcommands.MessageSender{})
	return model
}

func newTurnContextForTest() func() (context.Context, context.CancelFunc) {
	return func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }
}

// T3: while something is missing the chat opens and /login, /setup and /help work; a request gets the list again.
func TestSetupMissingShowsTheListAndKeepsSlashCommandsWorking(t *testing.T) {
	agentService := &fakeAgentService{}
	setup := &sessionSetupService{items: sessionMissingHelperItems()}
	loginService := &fakeLoginService{savedKey: "k"}
	model := newScreenWithSetup(agentService, loginService, setup)

	welcome := printed(model)
	model.PendingOutput = nil
	typeText(model, "build me a digest")
	requestOutput := printed(model)
	model.PendingOutput = nil
	typeText(model, "/help")
	helpOutput := printed(model)
	model.PendingOutput = nil
	typeText(model, "/login")
	loginOpened := model.LoginInput != nil
	model.LoginInput = nil
	model.PendingOutput = nil
	typeText(model, "/setup")
	setupOutput := printed(model)

	if !strings.Contains(welcome, "npm ci") || !strings.Contains(requestOutput, "npm ci") {
		t.Errorf("welcome = %q, request output = %q; want the setup list with npm ci", welcome, requestOutput)
	}
	if model.Busy || len(agentService.prompts) != 0 {
		t.Errorf("busy = %v, prompts = %v; want no model call while setup is incomplete", model.Busy, agentService.prompts)
	}
	if !strings.Contains(helpOutput, "Commands") || !loginOpened {
		t.Errorf("help = %q, login opened = %v; want both to work", helpOutput, loginOpened)
	}
	if setup.checks < 2 || !strings.Contains(setupOutput, "npm ci") {
		t.Errorf("checks = %d, setup output = %q; want /setup to rerun the check", setup.checks, setupOutput)
	}
}

// T3: after a repair /setup says ready and the next request starts without a restart.
func TestSetupAfterRepairIsReadyWithoutRestart(t *testing.T) {
	agentService := &fakeAgentService{}
	setup := &sessionSetupService{items: sessionMissingHelperItems()}
	model := newScreenWithSetup(agentService, &fakeLoginService{savedKey: "k"}, setup)
	setup.items = sessionReadyItems()
	model.PendingOutput = nil

	typeText(model, "/setup")
	afterRepair := printed(model)
	model.PendingOutput = nil
	typeText(model, "build me a digest")

	if !strings.Contains(afterRepair, "ready") {
		t.Errorf("/setup output = %q, want ready", afterRepair)
	}
	if strings.Contains(printed(model), "npm ci") {
		t.Errorf("request output = %q, want no missing list after the repair", printed(model))
	}
	if model.SetupReady != true {
		t.Errorf("SetupReady = %v, want true after /setup", model.SetupReady)
	}
}

// T3: forge -p prints the list, exits 9 and reaches no model.
func TestPrintModeWithMissingSetupExitsNineAndCallsNoModel(t *testing.T) {
	agentService := &printModeAgent{}
	setup := &sessionSetupService{items: sessionMissingHelperItems()}
	rootCommand := &cobra.Command{Use: "forge"}
	agentcommands.AttachSession(rootCommand, types.SessionServices{
		AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"}, EventObserver: discardEventLogForSetup(),
		Model: "claude-opus-5-5", ProjectDirectory: "/project", SetupCheckService: setup,
	})

	result := clitest.RunCommand(t, rootCommand, "", "-p", "build a digest")

	if result.ExitCode != 9 {
		t.Fatalf("exit = %d, want 9; stdout = %q stderr = %q", result.ExitCode, result.Stdout, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "npm ci") || !strings.Contains(result.Stderr, "npm ci") {
		t.Errorf("stdout = %q, stderr = %q; want the list and fix in both", result.Stdout, result.Stderr)
	}
	if len(agentService.gotPrompts) != 0 {
		t.Errorf("prompts = %v, want no model call", agentService.gotPrompts)
	}
}

func discardEventLogForSetup() types.ObservedEventLogService {
	return shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
}

// Validator m2: opening forge offers the helper repair after a yes, and the screen becomes ready.
func TestSetupRepairIsOfferedAtStartAfterYes(t *testing.T) {
	agentService := &fakeAgentService{}
	setup := &sessionSetupService{items: sessionMissingHelperItems(), canRepair: true, repairItems: sessionReadyItems()}
	model := newScreenWithSetup(agentService, &fakeLoginService{savedKey: "k"}, setup)

	if model.Question == nil || !strings.Contains(printed(model), "Or shall I do this now?") {
		t.Fatalf("question = %v, printed = %q; want the repair offer", model.Question != nil, printed(model))
	}
	model.PendingOutput = nil
	// The confirm question starts on the default "no"; go up to "yes" and press Enter.
	model.Route(tea.KeyMsg{Type: tea.KeyUp})
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	if command == nil {
		t.Fatal("choosing yes did not start the repair command")
	}
	model.Route(command())

	if setup.repairCalls != 1 || !model.SetupReady || !strings.Contains(printed(model), "Setup is ready") {
		t.Errorf("repair calls = %d, ready = %v, printed = %q", setup.repairCalls, model.SetupReady, printed(model))
	}
}

// Validator m2: /setup also offers the repair after a yes without a restart.
func TestSetupCommandOffersRepairAndBecomesReady(t *testing.T) {
	agentService := &fakeAgentService{}
	setup := &sessionSetupService{items: sessionMissingHelperItems(), canRepair: false, repairItems: sessionReadyItems()}
	model := newScreenWithSetup(agentService, &fakeLoginService{savedKey: "k"}, setup)
	model.PendingOutput = nil
	setup.canRepair = true

	typeText(model, "/setup")

	if model.Question == nil || !strings.Contains(printed(model), "Or shall I do this now?") {
		t.Fatalf("question = %v, printed = %q; want the repair offer", model.Question != nil, printed(model))
	}
	model.Route(tea.KeyMsg{Type: tea.KeyUp})
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	model.Route(command())

	if setup.repairCalls != 1 || !model.SetupReady {
		t.Errorf("repair calls = %d, ready = %v; want ready after /setup repair", setup.repairCalls, model.SetupReady)
	}
}
