package agent_test

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/testutil"
)

// newFileToolbox builds a toolbox rooted in a temporary project with a few files in it.
func newFileToolbox(t *testing.T) (*agent.Toolbox, string) {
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
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: projectDirectory})
	return toolbox, projectDirectory
}

// readFile calls read_project_file the way the model does.
func readFile(toolbox *agent.Toolbox, path string) types.ToolResult {
	call := types.ToolCall{ID: "call", Name: "read_project_file", Arguments: `{"path":"` + path + `"}`}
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

	unknown := toolbox.Run(context.Background(), types.ToolCall{Name: "deploy_everything"}, prompter)
	badArguments := toolbox.Run(context.Background(), types.ToolCall{Name: "read_project_file", Arguments: `{"path":`}, prompter)
	blankQuestion := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"  "}`}, prompter)

	for name, result := range map[string]types.ToolResult{"unknown": unknown, "bad arguments": badArguments, "blank question": blankQuestion} {
		if !result.IsError || !strings.HasPrefix(result.Text, "error: ") {
			t.Fatalf("%s = %+v, want an error result the model can read", name, result)
		}
	}
	if len(prompter.Questions) != 0 {
		t.Fatalf("questions = %d, want none for a blank question", len(prompter.Questions))
	}
}

func TestProjectNameOfFolderKeepsOnlySimpleCharacters(t *testing.T) {
	name := agent.ProjectNameOfFolder("/home/someone/My HN Digest!")

	if strings.ContainsAny(name, " !") || name == "" || strings.ToLower(name) != name {
		t.Fatalf("projectNameOfFolder() = %q, want a lowercase simple name", name)
	}
}

func TestReadProjectFileCutsALargeFileAndNeverNamesHostPaths(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	if err := os.WriteFile(filepath.Join(projectDirectory, "big.txt"), []byte(strings.Repeat("a", agent.MaxProjectFileBytes+500)), 0o600); err != nil {
		t.Fatal(err)
	}

	big := readFile(toolbox, "big.txt")
	missing := readFile(toolbox, "missing.txt")

	// The one line is longer than a result may be, so reading on by lines would not help: the result says so itself.
	if big.IsError || len(big.Text) > agent.MaxToolResultLength || !strings.HasSuffix(big.Text, "line 1 has 66036 characters and only its first 11000 are shown; search it with grep_project") {
		t.Fatalf("big file result ends %q, want the note about the long line", big.Text[len(big.Text)-120:])
	}
	if !missing.IsError || strings.Contains(missing.Text, projectDirectory) {
		t.Fatalf("missing file result = %q, want a refusal without the host path", missing.Text)
	}
}

// numberedLines is a file of lineCount lines, "line 1" to "line N", each ending with a newline.
func numberedLines(lineCount int) string {
	var content strings.Builder
	for lineNumber := 1; lineNumber <= lineCount; lineNumber++ {
		content.WriteString("line " + strconv.Itoa(lineNumber) + "\n")
	}
	return content.String()
}

// readFileWithArguments calls read_project_file with the given JSON arguments, the way the model does.
func readFileWithArguments(toolbox *agent.Toolbox, arguments string) types.ToolResult {
	call := types.ToolCall{ID: "call", Name: "read_project_file", Arguments: arguments}
	return toolbox.Run(context.Background(), call, &testutil.FakeQuestionPrompter{})
}

func TestReadProjectFileReturnsTheRequestedLineWindowUnderAHeader(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	writeProjectFiles(t, projectDirectory, map[string]string{"long.txt": numberedLines(950)})
	testCases := []struct {
		name       string
		arguments  string
		wantHeader string
		wantFirst  string
		wantLast   string
	}{
		{name: "a window in the middle", arguments: `{"path":"long.txt","offset":120,"limit":61}`, wantHeader: "lines 120-180 of 950 (use offset and limit to read more)", wantFirst: "line 120", wantLast: "line 180"},
		{name: "a window that reaches the end", arguments: `{"path":"long.txt","offset":940,"limit":50}`, wantHeader: "lines 940-950 of 950", wantFirst: "line 940", wantLast: "line 950"},
		{name: "a limit without an offset starts at line 1", arguments: `{"path":"long.txt","limit":2}`, wantHeader: "lines 1-2 of 950 (use offset and limit to read more)", wantFirst: "line 1", wantLast: "line 2"},
		{name: "a long file without offset or limit shows the first window", arguments: `{"path":"long.txt"}`, wantHeader: "lines 1-400 of 950 (use offset and limit to read more)", wantFirst: "line 1", wantLast: "line 400"},
		{name: "a limit over the maximum is lowered to it", arguments: `{"path":"long.txt","limit":5000}`, wantHeader: "lines 1-950 of 950", wantFirst: "line 1", wantLast: "line 950"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := readFileWithArguments(toolbox, testCase.arguments)

			lines := strings.Split(result.Text, "\n")
			if result.IsError || lines[0] != testCase.wantHeader {
				t.Fatalf("result starts %q (error %v), want header %q", lines[0], result.IsError, testCase.wantHeader)
			}
			if lines[1] != testCase.wantFirst || lines[len(lines)-1] != testCase.wantLast {
				t.Fatalf("window runs %q to %q, want %q to %q", lines[1], lines[len(lines)-1], testCase.wantFirst, testCase.wantLast)
			}
		})
	}
}

func TestReadProjectFileReadsAWindowPastTheWholeFileCap(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	writeProjectFiles(t, projectDirectory, map[string]string{"huge.txt": numberedLines(20000)})

	result := readFileWithArguments(toolbox, `{"path":"huge.txt","offset":15000,"limit":3}`)

	want := "lines 15000-15002 of 20000 (use offset and limit to read more)\nline 15000\nline 15001\nline 15002"
	if result.IsError || result.Text != want {
		t.Fatalf("result = %q, want %q", result.Text, want)
	}
}

func TestReadProjectFileKeepsAWindowOfLongLinesUnderTheResultCap(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	writeProjectFiles(t, projectDirectory, map[string]string{"wide.txt": strings.Repeat(strings.Repeat("w", 100)+"\n", 300)})

	result := readFileWithArguments(toolbox, `{"path":"wide.txt"}`)

	if result.IsError || strings.HasSuffix(result.Text, agent.ToolResultCutNotice) || len(result.Text) > agent.MaxToolResultLength {
		t.Fatalf("result has %d characters (error %v), want a window under the cap", len(result.Text), result.IsError)
	}
	header := strings.Split(result.Text, "\n")[0]
	if !strings.HasPrefix(header, "lines 1-") || !strings.HasSuffix(header, "of 300 (use offset and limit to read more)") {
		t.Fatalf("header = %q, want a partial window of 300 lines", header)
	}
}

func TestReadProjectFileRefusesABadWindow(t *testing.T) {
	testCases := []struct {
		name      string
		arguments string
		wantText  string
	}{
		{name: "offset past the end", arguments: `{"path":"notes.md","offset":5}`, wantText: "offset 5 is past the end of the file, which has 1 lines"},
		{name: "negative offset", arguments: `{"path":"notes.md","offset":-1}`, wantText: "must not be negative"},
		{name: "negative limit", arguments: `{"path":"notes.md","limit":-3}`, wantText: "must not be negative"},
		{name: "a window of a secret file", arguments: `{"path":".env","offset":1,"limit":5}`, wantText: "secret files are never read"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, _ := newFileToolbox(t)

			result := readFileWithArguments(toolbox, testCase.arguments)

			if !result.IsError || !strings.Contains(result.Text, testCase.wantText) || strings.Contains(result.Text, "secret-value") {
				t.Fatalf("result = %+v, want a refusal saying %q", result, testCase.wantText)
			}
		})
	}
}

func TestIsSecretFileNameCoversCommonCredentialAndKeyFiles(t *testing.T) {
	for _, fileName := range []string{".env", ".envrc", "credentials", "Credentials.JSON", "secrets.yaml", ".netrc", ".npmrc",
		".pypirc", ".git-credentials", "id_rsa", "id_ed25519", "terraform.tfvars", "server.pem", "tls.key", "store.p12"} {
		if !agent.IsSecretFileName(fileName) {
			t.Errorf("isSecretFileName(%q) = false, want true", fileName)
		}
	}
	for _, fileName := range []string{".env.example", "notes.md", "keyboard.go", "credentials_test.go"} {
		if agent.IsSecretFileName(fileName) {
			t.Errorf("isSecretFileName(%q) = true, want false", fileName)
		}
	}
}
