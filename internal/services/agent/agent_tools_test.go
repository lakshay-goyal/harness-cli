package agent

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/testutil"
)

// newFileToolbox builds a toolbox rooted in a temporary project with a few files in it.
func newFileToolbox(t *testing.T) (*Toolbox, string) {
	t.Helper()
	projectDirectory := t.TempDir()
	files := map[string]string{
		"notes.md":                "plain notes",
		".env":                    "SMTP_PASSWORD=secret-value",
		".env.local":              "TOKEN=secret-value",
		".env.example":            "SMTP_PASSWORD=",
		".forge/credentials.json": `{"openrouter_api_key":"secret-value"}`,
	}
	for name, content := range files {
		path := filepath.Join(projectDirectory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	toolbox := NewToolbox(ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), Logger: testutil.DiscardLogger()}, ToolboxSettings{ProjectDirectory: projectDirectory})
	return toolbox, projectDirectory
}

// readFile calls read_project_file the way the model does.
func readFile(toolbox *Toolbox, path string) ToolResult {
	call := ToolCall{ID: "call", Name: "read_project_file", Arguments: `{"path":"` + path + `"}`}
	return toolbox.Run(context.Background(), call, &testutil.FakeQuestionPrompter{})
}

func TestReadProjectFileReadsAPlainFileAndTheEnvExample(t *testing.T) {
	toolbox, _ := newFileToolbox(t)

	notes := readFile(toolbox, "notes.md")
	example := readFile(toolbox, ".env.example")

	if notes.IsError || notes.Text != "plain notes" || example.IsError || example.Text != "SMTP_PASSWORD=" {
		t.Fatalf("notes = %+v, example = %+v", notes, example)
	}
}

func TestReadProjectFileNeverReadsSecretsOrLeavesTheProject(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{name: "env file", path: ".env"},
		{name: "env file in capitals (case-insensitive disks)", path: ".ENV"},
		{name: "local env file", path: ".env.local"},
		{name: "saved OpenRouter key", path: ".forge/credentials.json"},
		{name: "parent folder", path: "../outside.txt"},
		{name: "sneaky parent folder", path: "notes/../../outside.txt"},
		{name: "absolute path", path: "/etc/hosts"},
		{name: "the project folder itself", path: "."},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, _ := newFileToolbox(t)

			result := readFile(toolbox, testCase.path)

			if !result.IsError || strings.Contains(result.Text, "secret-value") {
				t.Fatalf("result = %+v, want a refusal without the secret", result)
			}
		})
	}
}

func TestReadProjectFileRefusesALinkToASecretOrOutsideTheProject(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	outsideFile := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("outside secret-value"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(projectDirectory, ".env"), filepath.Join(projectDirectory, "innocent.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(projectDirectory, "elsewhere.txt")); err != nil {
		t.Fatal(err)
	}

	linkToSecret := readFile(toolbox, "innocent.txt")
	linkOutside := readFile(toolbox, "elsewhere.txt")

	if !linkToSecret.IsError || strings.Contains(linkToSecret.Text, "secret-value") {
		t.Fatalf("link to .env = %+v, want a refusal", linkToSecret)
	}
	if !linkOutside.IsError || strings.Contains(linkOutside.Text, "secret-value") {
		t.Fatalf("link outside = %+v, want a refusal", linkOutside)
	}
}

func TestToolboxRunReportsUnknownToolsAndBadArgumentsAsToolErrors(t *testing.T) {
	toolbox, _ := newFileToolbox(t)
	prompter := &testutil.FakeQuestionPrompter{}

	unknown := toolbox.Run(context.Background(), ToolCall{Name: "deploy_everything"}, prompter)
	badArguments := toolbox.Run(context.Background(), ToolCall{Name: "read_project_file", Arguments: `{"path":`}, prompter)
	blankQuestion := toolbox.Run(context.Background(), ToolCall{Name: "ask_user", Arguments: `{"question":"  "}`}, prompter)

	for name, result := range map[string]ToolResult{"unknown": unknown, "bad arguments": badArguments, "blank question": blankQuestion} {
		if !result.IsError || !strings.HasPrefix(result.Text, "error: ") {
			t.Fatalf("%s = %+v, want an error result the model can read", name, result)
		}
	}
	if len(prompter.Questions) != 0 {
		t.Fatalf("questions = %d, want none for a blank question", len(prompter.Questions))
	}
}

func TestProjectNameOfFolderKeepsOnlySimpleCharacters(t *testing.T) {
	name := projectNameOfFolder("/home/someone/My HN Digest!")

	if strings.ContainsAny(name, " !") || name == "" || strings.ToLower(name) != name {
		t.Fatalf("projectNameOfFolder() = %q, want a lowercase simple name", name)
	}
}

func TestReadProjectFileCutsALargeFileAndNeverNamesHostPaths(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	if err := os.WriteFile(filepath.Join(projectDirectory, "big.txt"), []byte(strings.Repeat("a", maxProjectFileBytes+500)), 0o600); err != nil {
		t.Fatal(err)
	}

	big := readFile(toolbox, "big.txt")
	missing := readFile(toolbox, "missing.txt")

	if big.IsError || !strings.HasSuffix(big.Text, toolResultCutNotice) {
		t.Fatalf("big file result ends %q, want the cut notice", big.Text[len(big.Text)-40:])
	}
	if !missing.IsError || strings.Contains(missing.Text, projectDirectory) {
		t.Fatalf("missing file result = %q, want a refusal without the host path", missing.Text)
	}
}
