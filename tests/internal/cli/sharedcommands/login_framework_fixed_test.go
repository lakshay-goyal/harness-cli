package sharedcommands_test

import (
	"encoding/json"
	"strings"
	"testing"

	sharedcommands "harness_cli/internal/cli/sharedcommands"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// fixedFrameworkMessage is the three-line message a later login prints (S01 Part A "What you will see").
const fixedFrameworkMessage = "Framework for this project: crewai. It cannot be changed here.\n" +
	"To change it, edit \"framework\" in .forge/config.json yourself.\n" +
	"Names you can use: typescript, python, n8n, crewai, langgraph, agent-sdk"

// runLoginWithConfig runs a fresh `forge login` whose service also saves in .forge/config.json, on one store.
func runLoginWithConfig(t *testing.T, fileStore *storage.MemoryFileStore, standardInput string) commandTestResult {
	t.Helper()

	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
	loginService := shared.NewLoginServiceWithConfig(sharedrepositories.NewCredentialsRepository(fileStore), testutil.AcceptingKeyChecker(), configService, testutil.DiscardLogger())
	return runCommandForTest(t, sharedcommands.NewLoginCommand(loginService), standardInput)
}

// savedConfigOf reads config.json back.
func savedConfigOf(t *testing.T, fileStore *storage.MemoryFileStore) sharedmodels.ProjectConfig {
	t.Helper()

	data, err := fileStore.ReadFile(sharedrepositories.ConfigFileName)
	if err != nil {
		t.Fatalf("read config.json: %v", err)
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatalf("config.json is not JSON: %v", err)
	}
	return config
}

// T2 (S01-027): the first login says the choice is fixed before it asks, then saves it.
func TestFirstLoginTellsThatTheFrameworkIsFixedBeforeAskingIt(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	result := runLoginWithConfig(t, fileStore, testutil.TestOpenRouterAPIKey+"\n\ncrewai\n")

	fixedLine := "This is fixed for this project after you press Enter."
	if result.ExitCode != 0 || !strings.Contains(result.Stdout, fixedLine) {
		t.Fatalf("exit = %d (%s), stdout = %q; want the fixed line", result.ExitCode, result.Stderr, result.Stdout)
	}
	if strings.Index(result.Stdout, fixedLine) > strings.Index(result.Stdout, "Framework Forge builds your workflows with") {
		t.Errorf("the fixed line must come before the question: %q", result.Stdout)
	}
	if savedConfigOf(t, fileStore).Framework != "crewai" {
		t.Error("the first login did not save crewai")
	}
}

// T2 (S01-028): a second login does not ask, keeps the framework, and prints the message.
func TestSecondLoginWithEnterDoesNotAskAndKeepsTheFramework(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	runLoginWithConfig(t, fileStore, testutil.TestOpenRouterAPIKey+"\n\ncrewai\n")

	result := runLoginWithConfig(t, fileStore, testutil.TestOpenRouterAPIKey+"\n\n\n")

	if result.ExitCode != 0 {
		t.Fatalf("exit = %d: %s", result.ExitCode, result.Stderr)
	}
	if strings.Contains(result.Stdout, "Framework Forge builds your workflows with") {
		t.Errorf("a later login asked the framework again: %q", result.Stdout)
	}
	if !strings.Contains(result.Stdout, fixedFrameworkMessage) {
		t.Errorf("stdout = %q, want the three-line message", result.Stdout)
	}
	if savedConfigOf(t, fileStore).Framework != "crewai" {
		t.Error("the framework changed")
	}
}

// T2 (S01-029): three piped lines with another framework save key and model, keep the framework, exit 0.
func TestSecondLoginWithAnotherFrameworkKeepsItSavesModelAndExitsZero(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	runLoginWithConfig(t, fileStore, testutil.TestOpenRouterAPIKey+"\n\ncrewai\n")

	result := runLoginWithConfig(t, fileStore, testutil.TestOpenRouterAPIKey+"\ndeepseek/deepseek-r1\npython\n")

	if result.ExitCode != 0 {
		t.Fatalf("exit = %d: %s", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, fixedFrameworkMessage) {
		t.Errorf("stdout = %q, want the three-line message", result.Stdout)
	}
	config := savedConfigOf(t, fileStore)
	if config.Framework != "crewai" || config.Model != "deepseek/deepseek-r1" {
		t.Errorf("config = %+v, want crewai kept and the new model saved", config)
	}
	if !strings.Contains(result.Stdout, "built with crewai") {
		t.Errorf("stdout = %q, want the confirmation to say crewai", result.Stdout)
	}
}

// T8 (S01-136): the help no longer says the framework can be changed with start_project.
func TestLoginHelpDoesNotOfferChangingTheFrameworkWithStartProject(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
	loginService := shared.NewLoginServiceWithConfig(sharedrepositories.NewCredentialsRepository(fileStore), testutil.AcceptingKeyChecker(), configService, testutil.DiscardLogger())

	command := sharedcommands.NewLoginCommand(loginService)

	if strings.Contains(command.Long, "start_project") || !strings.Contains(command.Long, "fixed") {
		t.Errorf("help = %q, want no start_project and a word about the fixed framework", command.Long)
	}
}
