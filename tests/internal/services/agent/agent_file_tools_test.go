package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/testutil"
)

// newSearchToolbox builds a toolbox rooted in a temporary project with code, secrets, ignored folders and a
// binary file in it. Every file mentions "digest", so a search shows which files were looked at.
func newSearchToolbox(t *testing.T) (*agent.Toolbox, string) {
	t.Helper()
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, map[string]string{
		"src/main.go":               "package main\n\nfunc main() {\n\tprintln(\"Hello Digest\")\n}\n",
		"src/util.ts":               "export const digest = 1;\n",
		".env":                      "DIGEST=secret-value",
		".env.local":                "DIGEST=secret-value",
		".env.example":              "DIGEST=",
		".forge/credentials.json":   `{"digest":"secret-value"}`,
		"node_modules/pkg/index.js": "digest secret-value",
		".git/config":               "digest secret-value",
		"image.bin":                 "digest\x00secret-value",
		"deep/a/b/c/d/file.txt":     "digest deep down",
	})
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: projectDirectory})
	return toolbox, projectDirectory
}

// writeProjectFiles writes files, with their folders, under the project folder.
func writeProjectFiles(t *testing.T, projectDirectory string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(projectDirectory, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// callFileTool runs a tool handler with JSON arguments and returns its text output.
func callFileTool(t *testing.T, handler types.ToolHandler, arguments string) (string, error) {
	t.Helper()
	output, err := handler(context.Background(), json.RawMessage(arguments), nil)
	if err != nil {
		return "", err
	}
	text, isText := output.(string)
	if !isText {
		t.Fatalf("output is %T, want text", output)
	}
	return text, nil
}

func TestGrepProjectFindsMatchesWithLineNumbers(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"Hello"}`)

	if err != nil {
		t.Fatalf("grepProject() error = %v", err)
	}
	if output != `src/main.go:4: println("Hello Digest")` {
		t.Fatalf("output = %q, want the one match with its line number", output)
	}
}

func TestGrepProjectSkipsSecretsIgnoredFoldersAndBinaryFiles(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"digest","ignore_case":true,"max_results":200}`)

	if err != nil {
		t.Fatalf("grepProject() error = %v", err)
	}
	for _, hidden := range []string{"secret-value", ".env:", ".env.local", "credentials.json", "node_modules", ".git/", "image.bin"} {
		if strings.Contains(output, hidden) {
			t.Errorf("output contains %q, want it skipped:\n%s", hidden, output)
		}
	}
	for _, wanted := range []string{"src/main.go:4:", "src/util.ts:1:", ".env.example:1:", "deep/a/b/c/d/file.txt:1:"} {
		if !strings.Contains(output, wanted) {
			t.Errorf("output lacks %q:\n%s", wanted, output)
		}
	}
}

func TestGrepProjectNeverSearchesThroughALinkToASecret(t *testing.T) {
	toolbox, projectDirectory := newSearchToolbox(t)
	if err := os.Symlink(filepath.Join(projectDirectory, ".env"), filepath.Join(projectDirectory, "innocent.txt")); err != nil {
		t.Fatal(err)
	}

	walked, walkErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"secret"}`)
	_, directErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"secret","path":"innocent.txt"}`)

	if walkErr != nil || walked != "no matches" {
		t.Fatalf("walk output = %q, error = %v, want no matches", walked, walkErr)
	}
	var refused *agenterrors.ErrProjectFileRefused
	if !errors.As(directErr, &refused) {
		t.Fatalf("direct search error = %v, want ErrProjectFileRefused", directErr)
	}
}

func TestGrepProjectFiltersByGlobAndPath(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	byGlob, globErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"digest","ignore_case":true,"glob":"*.ts"}`)
	byPath, pathErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"digest","ignore_case":true,"path":"src/main.go"}`)

	if globErr != nil || byGlob != "src/util.ts:1: export const digest = 1;" {
		t.Fatalf("glob output = %q, error = %v", byGlob, globErr)
	}
	if pathErr != nil || byPath != `src/main.go:4: println("Hello Digest")` {
		t.Fatalf("path output = %q, error = %v", byPath, pathErr)
	}
}

func TestGrepProjectMatchesCaseOnlyWhenAsked(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	exact, exactErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"hello digest"}`)
	ignoringCase, ignoringErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"hello digest","ignore_case":true}`)

	if exactErr != nil || exact != "no matches" {
		t.Fatalf("exact output = %q, error = %v, want no matches", exact, exactErr)
	}
	if ignoringErr != nil || !strings.HasPrefix(ignoringCase, "src/main.go:4:") {
		t.Fatalf("ignore_case output = %q, error = %v", ignoringCase, ignoringErr)
	}
}

func TestGrepProjectCutsAtMaxResultsAndSaysSo(t *testing.T) {
	toolbox, projectDirectory := newSearchToolbox(t)
	writeProjectFiles(t, projectDirectory, map[string]string{"many.txt": strings.Repeat("needle "+strings.Repeat("x", 300)+"\n", 10)})

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle","max_results":3}`)

	if err != nil {
		t.Fatalf("grepProject() error = %v", err)
	}
	lines := strings.Split(output, "\n")
	if len(lines) != 4 || !strings.HasPrefix(lines[2], "many.txt:3: needle") {
		t.Fatalf("output = %q, want 3 matches and a cut notice", output)
	}
	if !strings.Contains(lines[3], "cut at 3 matches") || !strings.Contains(lines[3], "narrow") {
		t.Fatalf("last line = %q, want the cut notice", lines[3])
	}
	if got := len([]rune(strings.TrimPrefix(lines[0], "many.txt:1: "))); got > agent.MaxGrepLineCharacters+1 {
		t.Fatalf("match line has %d characters, want at most %d", got, agent.MaxGrepLineCharacters+1)
	}
}

func TestGrepProjectRefusesAnInvalidPatternOrGlob(t *testing.T) {
	testCases := []struct {
		name      string
		arguments string
	}{
		{name: "regular expression that does not compile", arguments: `{"pattern":"func ("}`},
		{name: "blank pattern", arguments: `{"pattern":"  "}`},
		{name: "malformed glob", arguments: `{"pattern":"digest","glob":"[a-"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, _ := newSearchToolbox(t)

			_, err := callFileTool(t, toolbox.GrepProject, testCase.arguments)

			var invalidPattern *agenterrors.ErrInvalidSearchPattern
			if !errors.As(err, &invalidPattern) {
				t.Fatalf("error = %v, want ErrInvalidSearchPattern", err)
			}
		})
	}
}

func TestFileSearchToolsRefuseNegativeNumbers(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	_, grepErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"digest","max_results":-1}`)
	_, listErr := callFileTool(t, toolbox.ListProjectFiles, `{"max_depth":-2}`)

	for name, err := range map[string]error{"grep": grepErr, "list": listErr} {
		var invalidArguments *agenterrors.ErrInvalidToolArguments
		if !errors.As(err, &invalidArguments) {
			t.Errorf("%s error = %v, want ErrInvalidToolArguments", name, err)
		}
	}
}

func TestFileSearchToolsRefusePathsOutsideTheProjectAndSecretFiles(t *testing.T) {
	testCases := []struct {
		name string
		path string
	}{
		{name: "parent folder", path: ".."},
		{name: "sneaky parent folder", path: "src/../../elsewhere"},
		{name: "absolute path", path: "/etc"},
		{name: "env file", path: ".env"},
		{name: "saved OpenRouter key", path: ".forge/credentials.json"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, _ := newSearchToolbox(t)
			pathJSON, err := json.Marshal(testCase.path)
			if err != nil {
				t.Fatal(err)
			}

			_, grepErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"secret","path":`+string(pathJSON)+`}`)
			_, listErr := callFileTool(t, toolbox.ListProjectFiles, `{"path":`+string(pathJSON)+`}`)

			for name, err := range map[string]error{"grep": grepErr, "list": listErr} {
				var refused *agenterrors.ErrProjectFileRefused
				if !errors.As(err, &refused) || strings.Contains(err.Error(), "secret-value") {
					t.Errorf("%s error = %v, want ErrProjectFileRefused without the secret", name, err)
				}
			}
		})
	}
}

func TestListProjectFilesSkipsSecretFilesAndIgnoredFolders(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	output, err := callFileTool(t, toolbox.ListProjectFiles, `{}`)

	if err != nil {
		t.Fatalf("listProjectFiles() error = %v", err)
	}
	lines := strings.Split(output, "\n")
	for _, line := range lines {
		isHidden := line == ".env" || line == ".env.local" || strings.Contains(line, "credentials.json") ||
			strings.HasPrefix(line, "node_modules") || strings.HasPrefix(line, ".git/")
		if isHidden {
			t.Errorf("listing shows %q, want it skipped:\n%s", line, output)
		}
	}
	for _, wanted := range []string{"src/", "src/main.go", "src/util.ts", ".env.example", ".forge/", "image.bin"} {
		if !strings.Contains("\n"+output+"\n", "\n"+wanted+"\n") {
			t.Errorf("listing lacks %q:\n%s", wanted, output)
		}
	}
}

func TestListProjectFilesStopsAtMaxDepth(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	shallow, shallowErr := callFileTool(t, toolbox.ListProjectFiles, `{"path":"deep"}`)
	deep, deepErr := callFileTool(t, toolbox.ListProjectFiles, `{"path":"deep","max_depth":8}`)

	if shallowErr != nil || shallow != "deep/a/\ndeep/a/b/\ndeep/a/b/c/" {
		t.Fatalf("default depth output = %q, error = %v", shallow, shallowErr)
	}
	if deepErr != nil || !strings.Contains(deep, "deep/a/b/c/d/file.txt") {
		t.Fatalf("max_depth 8 output = %q, error = %v", deep, deepErr)
	}
}

func TestListProjectFilesFiltersByPattern(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	goFiles, goErr := callFileTool(t, toolbox.ListProjectFiles, `{"pattern":"*.go"}`)
	rustFiles, rustErr := callFileTool(t, toolbox.ListProjectFiles, `{"pattern":"*.rs"}`)

	if goErr != nil || goFiles != "src/main.go" {
		t.Fatalf("*.go output = %q, error = %v", goFiles, goErr)
	}
	if rustErr != nil || rustFiles != "no files match" {
		t.Fatalf("*.rs output = %q, error = %v", rustFiles, rustErr)
	}
}

func TestListProjectFilesCapsTheListingAndSaysHowManyWereLeftOut(t *testing.T) {
	toolbox, projectDirectory := newSearchToolbox(t)
	files := map[string]string{}
	for index := 0; index < agent.MaxListedEntries+5; index++ {
		files[fmt.Sprintf("many/file-%03d.txt", index)] = "x"
	}
	writeProjectFiles(t, projectDirectory, files)

	output, err := callFileTool(t, toolbox.ListProjectFiles, `{"path":"many"}`)

	if err != nil {
		t.Fatalf("listProjectFiles() error = %v", err)
	}
	lines := strings.Split(output, "\n")
	if len(lines) != agent.MaxListedEntries+1 || lines[0] != "many/file-000.txt" {
		t.Fatalf("listing has %d lines starting %q, want %d paths and a notice", len(lines), lines[0], agent.MaxListedEntries)
	}
	if !strings.Contains(lines[agent.MaxListedEntries], "5 more entries were left out") {
		t.Fatalf("last line = %q, want the left-out notice", lines[agent.MaxListedEntries])
	}
}

func TestGrepProjectNeverShowsCredentialStoresKeysOrCacheFolders(t *testing.T) {
	toolbox, projectDirectory := newSearchToolbox(t)
	writeProjectFiles(t, projectDirectory, map[string]string{
		".aws/credentials":       "aws_secret_access_key = digest-secret",
		"deploy/id_rsa":          "digest private key",
		"certs/server.pem":       "digest certificate",
		".npmrc":                 "//registry/:_authToken=digest-secret",
		".next/cache/page.js":    "digest cached",
		"coverage/lcov.info":     "digest coverage",
		"src/digest_settings.ts": "export const digestSetting = true;",
	})

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"digest","ignore_case":true}`)

	if err != nil {
		t.Fatalf("grep_project error = %v", err)
	}
	for _, hidden := range []string{"credentials", "id_rsa", "server.pem", ".npmrc", ".next", "coverage"} {
		if strings.Contains(output, hidden) {
			t.Errorf("grep_project showed %s:\n%s", hidden, output)
		}
	}
	if !strings.Contains(output, "src/digest_settings.ts:1:") {
		t.Errorf("grep_project missed the source file:\n%s", output)
	}
}

func TestGrepProjectStopsAfterTheFileCapAndSaysSo(t *testing.T) {
	projectDirectory := t.TempDir()
	files := map[string]string{}
	for index := 0; index < 5; index++ {
		files[fmt.Sprintf("notes/file-%d.txt", index)] = "nothing here"
	}
	writeProjectFiles(t, projectDirectory, files)
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: projectDirectory, MaxGrepFilesSearched: 3})

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle"}`)

	if err != nil {
		t.Fatalf("grep_project error = %v", err)
	}
	if !strings.Contains(output, "no matches") || !strings.Contains(output, "only the first 3 files were searched") {
		t.Errorf("grep_project output = %q, want no matches plus the file cap note", output)
	}
}

// fileToolsFakeSecretService returns fixed .env values or an error.
type fileToolsFakeSecretService struct {
	types.SecretEnvFileService
	secretValues []string
	err          error
}

// SecretEnvironment returns the fixed values or error.
func (service *fileToolsFakeSecretService) SecretEnvironment() (buildmodels.SecretEnvironment, error) {
	return buildmodels.SecretEnvironment{SecretValues: service.secretValues}, service.err
}

// newForgeRecordToolbox is a toolbox over a project whose simulation ledger holds .env values.
func newForgeRecordToolbox(t *testing.T, secretService types.SecretEnvFileService) *agent.Toolbox {
	t.Helper()
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, map[string]string{
		".forge/sim/run-1/ledger.jsonl": `{"payload":"hunter22 posted quote\"d"}` + "\n",
		"src/mode.ts":                   "export const mode = 'hunter22';\n",
	})
	return agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), SecretEnvFileService: secretService, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: projectDirectory})
}

// Feature 012 slice 3: Forge's own records can hold .env values a workflow wrote in a simulation, and whatever these
// tools return goes into the model's prompt.
func TestFileToolsHideEnvValuesInForgeRecords(t *testing.T) {
	toolbox := newForgeRecordToolbox(t, &fileToolsFakeSecretService{secretValues: []string{"hunter22", `quote"d`}})
	testCases := []struct {
		name      string
		handler   types.ToolHandler
		arguments string
	}{
		{name: "read the file", handler: toolbox.ReadProjectFile, arguments: `{"path":".forge/sim/run-1/ledger.jsonl"}`},
		{name: "read a window", handler: toolbox.ReadProjectFile, arguments: `{"path":".forge/sim/run-1/ledger.jsonl","offset":1,"limit":1}`},
		{name: "search the project", handler: toolbox.GrepProject, arguments: `{"pattern":"posted"}`},
		{name: "search the folder", handler: toolbox.GrepProject, arguments: `{"pattern":"posted","path":".forge/sim"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output, err := callFileTool(t, testCase.handler, testCase.arguments)

			if err != nil || !strings.Contains(output, "[REDACTED] posted [REDACTED]") {
				t.Errorf("expected the .env values hidden, got %q (%v)", output, err)
			}
		})
	}
}

// A search for the value itself finds nothing in the records, so it cannot be guessed piece by piece.
func TestGrepProjectDoesNotMatchAHiddenEnvValue(t *testing.T) {
	toolbox := newForgeRecordToolbox(t, &fileToolsFakeSecretService{secretValues: []string{"hunter22"}})

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"hunter","path":".forge"}`)

	if err != nil || output != "no matches" {
		t.Errorf("expected no match, got %q (%v)", output, err)
	}
}

// The user's own code is shown as it is: a .env value can be an ordinary word there. Records are refused when .env
// cannot be read, because then nothing could be hidden.
func TestFileToolsShowCodeAsItIsAndRefuseRecordsWithoutTheEnvValues(t *testing.T) {
	toolbox := newForgeRecordToolbox(t, &fileToolsFakeSecretService{secretValues: []string{"hunter22"}})
	code, codeErr := callFileTool(t, toolbox.ReadProjectFile, `{"path":"src/mode.ts"}`)
	if codeErr != nil || !strings.Contains(code, "hunter22") {
		t.Errorf("expected the code unchanged, got %q (%v)", code, codeErr)
	}

	envError := errors.New("cannot read .env")
	brokenToolbox := newForgeRecordToolbox(t, &fileToolsFakeSecretService{err: envError})
	_, readErr := callFileTool(t, brokenToolbox.ReadProjectFile, `{"path":".forge/sim/run-1/ledger.jsonl"}`)
	_, grepErr := callFileTool(t, brokenToolbox.GrepProject, `{"pattern":"posted"}`)
	if !errors.Is(readErr, envError) || !errors.Is(grepErr, envError) {
		t.Errorf("expected both tools to return the .env error, got %v and %v", readErr, grepErr)
	}
}

// Review R01: a record that holds only the start of a value (a text the harness cut) is hidden too, by both tools.
func TestFileToolsHideTheStartOfAnEnvValueInForgeRecords(t *testing.T) {
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, map[string]string{
		".forge/sim/run-1/ledger.jsonl": `{"payload":"posted sk-live-51Habcdef"}` + "\n",
	})
	secretService := &fileToolsFakeSecretService{secretValues: []string{"live", "sk-live-51Habcdefghijkl"}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), SecretEnvFileService: secretService, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: projectDirectory})
	testCases := []struct {
		name      string
		handler   types.ToolHandler
		arguments string
	}{
		{name: "read the file", handler: toolbox.ReadProjectFile, arguments: `{"path":".forge/sim/run-1/ledger.jsonl"}`},
		{name: "search the project", handler: toolbox.GrepProject, arguments: `{"pattern":"posted"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			text, err := callFileTool(t, testCase.handler, testCase.arguments)

			if err != nil || strings.Contains(text, "sk-") || strings.Contains(text, "51H") || !strings.Contains(text, "posted [REDACTED]") {
				t.Errorf("expected the start of the value hidden, got %q (%v)", text, err)
			}
		})
	}
}

// Review N01 (D72): a record shows a connector named like the start of a value, as it is.
func TestFileToolsKeepAConnectorNameThatLooksLikeTheStartOfAnEnvValue(t *testing.T) {
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, map[string]string{".forge/sim/run-1/ledger.jsonl": `{"connector":"github","operation":"create_issue"}` + "\n"})
	secretService := &fileToolsFakeSecretService{secretValues: []string{"github_pat_abc123XYZ789"}}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: newTestSavedAnswerService(), SecretEnvFileService: secretService, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: projectDirectory})

	text, err := callFileTool(t, toolbox.ReadProjectFile, `{"path":".forge/sim/run-1/ledger.jsonl"}`)

	if err != nil || !strings.Contains(text, `"connector":"github"`) {
		t.Errorf("expected the connector github to stay, got %q (%v)", text, err)
	}
}
