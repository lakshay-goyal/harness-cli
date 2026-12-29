package app_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	app "harness_cli/internal/app"
	"harness_cli/internal/types"
)

// SE-2: a chat is saved after every step, so a .env that cannot be read gives one line in the log and not one per step.
func TestAChatThatCannotBeSavedWithoutEnvValuesIsLoggedOnce(t *testing.T) {
	projectDirectory := t.TempDir()
	if err := os.Mkdir(filepath.Join(projectDirectory, ".env"), 0o700); err != nil { // Docker makes such a folder for a missing file
		t.Fatal(err)
	}
	logOutput := &bytes.Buffer{}
	application, err := app.NewAppWithLogWriter(types.Config{ForgeDirectory: filepath.Join(projectDirectory, ".forge"),
		ProjectDirectory: projectDirectory, LogLevel: "warn"}, logOutput)
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	session := application.AgentService.NewSession("claude-opus-5-5")
	session.Title = "make a digest"
	session.Messages = append(session.Messages, types.ChatMessage{Role: "user", Content: "make a digest"})
	logOutput.Reset()

	for range 3 {
		application.AgentChatService.SaveChat(session)
	}

	if strings.Count(logOutput.String(), "\n") != 1 || !strings.Contains(logOutput.String(), "the chat could not be saved") {
		t.Errorf("log = %q, want one line about the chat", logOutput.String())
	}
	if _, err := os.Stat(filepath.Join(projectDirectory, ".forge", "chats", session.ID+".json")); !os.IsNotExist(err) {
		t.Errorf("the chat was saved without hiding the values of .env (%v)", err)
	}
	application.AgentChatService.CloseChat()
}
