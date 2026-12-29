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
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// tooDeepNote ends a listing of the search toolbox's project, whose folder deep/ goes below the default depth.
const tooDeepNote = "\n… folders deeper than 3 levels were not listed; raise max_depth (at most 8) or pass a deeper folder as path"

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

	if shallowErr != nil || shallow != "deep/a/\ndeep/a/b/\ndeep/a/b/c/"+tooDeepNote {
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

	if goErr != nil || goFiles != "src/main.go"+tooDeepNote {
		t.Fatalf("*.go output = %q, error = %v", goFiles, goErr)
	}
	if rustErr != nil || rustFiles != "no files match"+tooDeepNote {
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

// bigTextFile is text of about the given size, in lines of 100 characters, with lastLine at its end.
func bigTextFile(size int, lastLine string) string {
	line := strings.Repeat("x", 99) + "\n"
	return strings.Repeat(line, size/len(line)) + lastLine + "\n"
}

// newPlainToolbox builds a toolbox over a temporary project with exactly these files.
func newPlainToolbox(t *testing.T, files map[string]string, secretValues ...string) *agent.Toolbox {
	t.Helper()
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, files)
	return agent.NewToolbox(types.ToolboxDependencies{SecretEnvFileService: &fileToolsFakeSecretService{secretValues: secretValues}, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: projectDirectory})
}

// FT-1: a search never says "no matches" about a file it did not open.
func TestGrepProjectSearchesABigFileNamedInPath(t *testing.T) {
	toolbox := newPlainToolbox(t, map[string]string{"run.log": bigTextFile(1_200_000, "ERROR here")})

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"ERROR","path":"run.log"}`)

	if err != nil || output != "run.log:12001: ERROR here" {
		t.Fatalf("output = %q, error = %v, want the match on the last line", output, err)
	}
}

// runFileTool runs a tool the way the session does, with the cap on one result.
func runFileTool(t *testing.T, toolbox *agent.Toolbox, toolName string, arguments string) string {
	t.Helper()
	result := toolbox.Run(context.Background(), types.ToolCall{Name: toolName, Arguments: arguments}, nil)
	if result.IsError || len(result.Text) > agent.MaxToolResultLength {
		t.Fatalf("result has %d bytes, is error = %v: %.200q", len(result.Text), result.IsError, result.Text)
	}
	return result.Text
}

// The notes stand at the end of the result, where the cap on one tool result would cut them off.
func TestGrepProjectKeepsItsNotesWhenTheMatchesFillTheResult(t *testing.T) {
	longFolder := strings.Repeat("long-folder-name/", 12)
	bigText := bigTextFile(1_200_000, "needle")
	toolbox := newPlainToolbox(t, map[string]string{
		"src/services/generated/client_bindings.js": strings.Repeat("needle "+strings.Repeat("ä", 400)+"\n", 80),
		longFolder + "a.log":                        bigText,
		longFolder + "b.log":                        bigText,
		longFolder + "c.log":                        bigText,
		"run.log":                                   bigText,
	})

	output := runFileTool(t, toolbox, "grep_project", `{"pattern":"needle"}`)

	shownMatches := strings.Count(output, "client_bindings.js:")
	if shownMatches == 0 || shownMatches >= 50 {
		t.Fatalf("%d matches are shown, want fewer than the 50 that were asked for", shownMatches)
	}
	wantEnd := fmt.Sprintf("…\n… results were cut at %d matches; narrow the search with path, glob or a more specific pattern"+
		"\n… 4 files over 1 MiB were not searched: %[2]sa.log, %[2]sb.log, %[2]sc.log and 1 more; pass one as path to search it", shownMatches, longFolder)
	if !strings.HasSuffix(output, wantEnd) {
		t.Errorf("output ends %q, want %q", output[max(0, len(output)-len(wantEnd)):], wantEnd)
	}
}

func TestListProjectFilesKeepsItsNotesWhenThePathsFillTheResult(t *testing.T) {
	folder := strings.Repeat("long-folder-name/", 2) + strings.Repeat("f", 80) + "/"
	files := map[string]string{folder + "deeper/file.txt": "x"}
	for index := range 150 {
		files[fmt.Sprintf("%sfile-%03d.txt", folder, index)] = "x"
	}
	toolbox := newPlainToolbox(t, files)

	output := runFileTool(t, toolbox, "list_project_files", `{"path":"long-folder-name/long-folder-name","max_depth":2}`)

	shownEntries := strings.Count(output, folder)
	allEntries := 152 // the folder, deeper/ and the 150 files
	wantEnd := fmt.Sprintf(".txt\n… %d more entries were left out; narrow path or pattern, or lower max_depth"+
		"\n… folders deeper than 2 levels were not listed; raise max_depth (at most 8) or pass a deeper folder as path", allEntries-shownEntries)
	if shownEntries == 0 || shownEntries >= allEntries || !strings.HasSuffix(output, wantEnd) {
		t.Errorf("%d entries are shown and the output ends %q, want %q", shownEntries, output[max(0, len(output)-len(wantEnd)):], wantEnd)
	}
}

func TestGrepProjectNamesFilesTooBigToSearch(t *testing.T) {
	bigText := bigTextFile(1_200_000, "ERROR here")
	toolbox := newPlainToolbox(t, map[string]string{"a.jsonl": bigText, "b.jsonl": bigText, "c.jsonl": bigText, "d.jsonl": bigText,
		"picture.bin": "\x00" + bigText, "small.txt": "fine\n"})

	all, allErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"ERROR"}`)
	one, oneErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"ERROR","glob":"a.*"}`)

	wantAll := "no matches\n… 4 files over 1 MiB were not searched: a.jsonl, b.jsonl, c.jsonl and 1 more; pass one as path to search it"
	if allErr != nil || all != wantAll {
		t.Errorf("output = %q, error = %v, want %q", all, allErr, wantAll)
	}
	wantOne := "no matches\n… 1 file over 1 MiB was not searched: a.jsonl; pass it as path to search it"
	if oneErr != nil || one != wantOne {
		t.Errorf("output = %q, error = %v, want %q", one, oneErr, wantOne)
	}
}

func TestGrepProjectHidesEnvValuesInABigForgeRecord(t *testing.T) {
	toolbox := newPlainToolbox(t, map[string]string{".forge/sim/ledger.jsonl": bigTextFile(1_200_000, `{"payload":"posted hunter22"}`)}, "hunter22")

	found, foundErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"posted","path":".forge/sim/ledger.jsonl"}`)
	guessed, guessedErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"hunter","path":".forge/sim/ledger.jsonl"}`)

	if foundErr != nil || found != `.forge/sim/ledger.jsonl:12001: {"payload":"posted [REDACTED]"}` {
		t.Errorf("output = %q, error = %v, want the value hidden", found, foundErr)
	}
	if guessedErr != nil || guessed != "no matches" {
		t.Errorf("search for the value = %q, error = %v, want no matches", guessed, guessedErr)
	}
}

func TestFileToolsSayWhenAFileIsLongerThanTheyRead(t *testing.T) {
	toolbox := newPlainToolbox(t, map[string]string{"huge.log": strings.Repeat(strings.Repeat("x", 1023)+"\n", 32<<10) + "ERROR here\n"})

	searched, searchErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"ERROR","path":"huge.log"}`)
	window, windowErr := callFileTool(t, toolbox.ReadProjectFile, `{"path":"huge.log","offset":32768,"limit":5}`)
	_, pastErr := callFileTool(t, toolbox.ReadProjectFile, `{"path":"huge.log","offset":32769}`)

	if searchErr != nil || searched != "no matches\n… only the first 32 MiB of huge.log were searched" {
		t.Errorf("grep output = %q, error = %v, want the cut announced", searched, searchErr)
	}
	wantHeader := "lines 32768-32768 of 32768 (the file goes on: only its first 32 MiB can be read, and those have 32768 lines)\n"
	if windowErr != nil || !strings.HasPrefix(window, wantHeader) {
		t.Errorf("read output starts %.150q, error = %v, want %q", window, windowErr, wantHeader)
	}
	if pastErr == nil || !strings.Contains(pastErr.Error(), "the first 32 MiB have 32768 lines") {
		t.Errorf("error = %v, want the lines of the first 32 MiB", pastErr)
	}
}

func TestReadProjectFileReadsTheEndOfABigFile(t *testing.T) {
	toolbox := newPlainToolbox(t, map[string]string{"big.log": bigTextFile(5_000_000, "the end")})

	output, err := callFileTool(t, toolbox.ReadProjectFile, `{"path":"big.log","offset":50001}`)

	if err != nil || output != "lines 50001-50001 of 50001\nthe end" {
		t.Fatalf("output = %q, error = %v, want the last line and the true total", output, err)
	}
}

// contextFiles is a number of moved tool results that all hold the word needle.
func contextFiles(count int) map[string]string {
	files := map[string]string{}
	for index := 0; index < count; index++ {
		files[fmt.Sprintf(".forge/context/result-%03d.txt", index)] = "needle in an old copy\n"
	}
	return files
}

// FT-2: Forge's own records never push the person's files out of the results.
func TestGrepProjectShowsProjectFilesBeforeForgeRecords(t *testing.T) {
	files := contextFiles(60)
	files["src/nodes/fetch.ts"] = "needle in the code\n"
	files[".forge/events.jsonl"] = strings.Repeat("needle in an event\n", 60)
	toolbox := newPlainToolbox(t, files)

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle"}`)

	if err != nil || !strings.HasPrefix(output, "src/nodes/fetch.ts:1: needle in the code\n.forge/events.jsonl:1:") {
		t.Fatalf("output starts %.200q, error = %v, want the code first", output, err)
	}
	if strings.Contains(output, ".forge/context/") {
		t.Errorf("output shows moved results, want them left out:\n%s", output)
	}
}

func TestFileToolsLookIntoTheContextFolderOnlyWhenAsked(t *testing.T) {
	toolbox := newPlainToolbox(t, contextFiles(2))

	folderSearch, folderErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle","path":".forge/context"}`)
	fileSearch, fileErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle","path":".forge/context/result-001.txt"}`)
	forgeSearch, forgeErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle","path":".forge"}`)
	folderList, folderListErr := callFileTool(t, toolbox.ListProjectFiles, `{"path":".forge/context"}`)
	forgeList, forgeListErr := callFileTool(t, toolbox.ListProjectFiles, `{}`)

	if folderErr != nil || strings.Count(folderSearch, "needle") != 2 {
		t.Errorf("search of the folder = %q, error = %v, want both files", folderSearch, folderErr)
	}
	if fileErr != nil || fileSearch != ".forge/context/result-001.txt:1: needle in an old copy" {
		t.Errorf("search of the file = %q, error = %v", fileSearch, fileErr)
	}
	if forgeErr != nil || forgeSearch != "no matches" {
		t.Errorf("search of .forge = %q, error = %v, want the moved results left out", forgeSearch, forgeErr)
	}
	if folderListErr != nil || folderList != ".forge/context/result-000.txt\n.forge/context/result-001.txt" {
		t.Errorf("list of the folder = %q, error = %v", folderList, folderListErr)
	}
	if forgeListErr != nil || forgeList != ".forge/\n.forge/context/" {
		t.Errorf("list of the project = %q, error = %v, want the folder without its files", forgeList, forgeListErr)
	}
}

func TestListProjectFilesShowsTopFoldersFirst(t *testing.T) {
	files := map[string]string{"src/main.go": "x", "readme.md": "x", ".forge/spec.yaml": "x"}
	for index := 0; index < 250; index++ {
		files[fmt.Sprintf("data/file-%03d.csv", index)] = "x"
	}
	toolbox := newPlainToolbox(t, files)

	output, err := callFileTool(t, toolbox.ListProjectFiles, `{}`)
	small, smallErr := callFileTool(t, toolbox.ListProjectFiles, `{"pattern":"*[!v]"}`)

	if err != nil || !strings.HasPrefix(output, "data/\nreadme.md\nsrc/\ndata/file-000.csv\n") {
		t.Errorf("listing starts %.100q, error = %v, want the top folders first", output, err)
	}
	if !strings.HasSuffix(output, "\n… 56 more entries were left out; narrow path or pattern, or lower max_depth") {
		t.Errorf("listing ends %q, want how many were left out", output[len(output)-100:])
	}
	if smallErr != nil || small != "data/\nreadme.md\nsrc/\nsrc/main.go\n.forge/\n.forge/spec.yaml" {
		t.Errorf("listing = %q, error = %v, want .forge last", small, smallErr)
	}
}

// One walk looks at ten files and folders for every file a search may read, so a huge folder ends too.
func TestFileToolsStopWalkingAHugeFolderAndSaySo(t *testing.T) {
	projectDirectory := t.TempDir()
	files := map[string]string{}
	for index := 0; index < 40; index++ {
		files[fmt.Sprintf("many/file-%02d.txt", index)] = "x"
	}
	writeProjectFiles(t, projectDirectory, files)
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: projectDirectory, MaxGrepFilesSearched: 3})

	listed, listErr := callFileTool(t, toolbox.ListProjectFiles, `{"pattern":"*.go"}`)
	searched, searchErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle","glob":"*.go"}`)

	note := "\n… only the first 30 files and folders were looked at; pass a smaller folder as path"
	if listErr != nil || listed != "no files match"+note {
		t.Errorf("list output = %q, error = %v, want the walk limit announced", listed, listErr)
	}
	if searchErr != nil || searched != "no matches"+note {
		t.Errorf("grep output = %q, error = %v, want the walk limit announced", searched, searchErr)
	}
}

// FT-6: a file that turns out to be binary was opened too, so it counts.
func TestGrepProjectCountsBinaryFilesTowardTheFileCap(t *testing.T) {
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, map[string]string{"a.bin": "\x00", "b.bin": "\x00", "c.txt": "needle"})
	toolbox := agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: projectDirectory, MaxGrepFilesSearched: 2})

	output, err := callFileTool(t, toolbox.GrepProject, `{"pattern":"needle"}`)

	if err != nil || !strings.Contains(output, "only the first 2 files were searched") {
		t.Fatalf("output = %q, error = %v, want the file cap reached", output, err)
	}
}

// TO-4: the match is what the model asked for, wherever it is in the line.
func TestGrepProjectShowsTheMatchInsideALongLine(t *testing.T) {
	filler := strings.Repeat("ä", 5000)
	toolbox := newPlainToolbox(t, map[string]string{
		"middle.json": filler + "needle" + filler,
		"start.json":  "needle" + filler,
		"end.json":    filler + "needle",
		"wide.json":   strings.Repeat("w", 5000),
	})
	testCases := []struct {
		name      string
		arguments string
		wantStart string
		wantEnd   string
	}{
		{name: "in the middle", arguments: `{"pattern":"needle","path":"middle.json"}`, wantStart: "middle.json:1: …ä", wantEnd: "ä…"},
		{name: "at the start", arguments: `{"pattern":"needle","path":"start.json"}`, wantStart: "start.json:1: needleä", wantEnd: "ä…"},
		{name: "at the end", arguments: `{"pattern":"needle","path":"end.json"}`, wantStart: "end.json:1: …ä", wantEnd: "äneedle"},
		{name: "a match longer than the limit", arguments: `{"pattern":"w+","path":"wide.json"}`, wantStart: "wide.json:1: www", wantEnd: "w…"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output, err := callFileTool(t, toolbox.GrepProject, testCase.arguments)

			if err != nil || !strings.HasPrefix(output, testCase.wantStart) || !strings.HasSuffix(output, testCase.wantEnd) {
				t.Fatalf("output = %q, error = %v, want %q … %q", output, err, testCase.wantStart, testCase.wantEnd)
			}
			if strings.Contains(testCase.arguments, "needle") && !strings.Contains(output, "needle") {
				t.Errorf("output = %q, want the match in it", output)
			}
			_, shownLine, _ := strings.Cut(output, ":1: ")
			if characters := len([]rune(strings.Trim(shownLine, "…"))); characters != agent.MaxGrepLineCharacters {
				t.Errorf("the shown part has %d characters, want %d", characters, agent.MaxGrepLineCharacters)
			}
		})
	}
}

func TestReadProjectFileSaysWhenOneLineIsTooLong(t *testing.T) {
	longLine := strings.Repeat("ä", 38000)
	toolbox := newPlainToolbox(t, map[string]string{"two.jsonl": longLine + "\nsecond\n", "one.json": longLine})

	two, twoErr := callFileTool(t, toolbox.ReadProjectFile, `{"path":"two.jsonl"}`)
	one, oneErr := callFileTool(t, toolbox.ReadProjectFile, `{"path":"one.json","offset":1,"limit":1}`)

	note := "\n… line 1 has 38000 characters and only its first 5500 are shown; search it with grep_project"
	shown := strings.Repeat("ä", 5500)
	if want := "lines 1-1 of 2 (use offset and limit to read more)\n" + shown + note + ", or use offset=2 to read on"; twoErr != nil || two != want {
		t.Errorf("two lines: output starts %.80q and ends %q, error = %v", two, two[max(0, len(two)-150):], twoErr)
	}
	if want := "lines 1-1 of 1\n" + shown + note; oneErr != nil || one != want {
		t.Errorf("one line: output starts %.80q and ends %q, error = %v", one, one[max(0, len(one)-150):], oneErr)
	}
	exact, exactErr := callFileTool(t, newPlainToolbox(t, map[string]string{"exact.txt": strings.Repeat("x", 11000) + "\n"}).ReadProjectFile, `{"path":"exact.txt"}`)
	if want := "lines 1-1 of 1\n" + strings.Repeat("x", 11000); exactErr != nil || exact != want {
		t.Errorf("a line that just fits ends %q, error = %v, want it whole", exact[max(0, len(exact)-120):], exactErr)
	}
	if len(two) > agent.MaxToolResultLength {
		t.Errorf("the result has %d bytes, so the toolbox would cut it again", len(two))
	}
}

// The value is hidden in the whole line before the line is cut, so no piece of it stays at the edge.
func TestFileToolsHideAnEnvValueAcrossTheCutOfALongLine(t *testing.T) {
	secretValue := "Zq7hunter22secret"
	readToolbox := newPlainToolbox(t, map[string]string{".forge/sim/ledger.jsonl": strings.Repeat("a", 10995) + secretValue + strings.Repeat("b", 5000) + "\n"}, secretValue)
	grepToolbox := newPlainToolbox(t, map[string]string{".forge/sim/ledger.jsonl": strings.Repeat("a", 500) + "needle" + strings.Repeat("b", 92) + secretValue + strings.Repeat("c", 500) + "\n"}, secretValue)

	read, readErr := callFileTool(t, readToolbox.ReadProjectFile, `{"path":".forge/sim/ledger.jsonl"}`)
	searched, searchErr := callFileTool(t, grepToolbox.GrepProject, `{"pattern":"needle"}`)

	for toolName, output := range map[string]string{"read": read, "grep": searched} {
		if strings.Contains(output, "Zq") || !strings.Contains(output, "[RED") {
			t.Errorf("%s output = …%q, want the value hidden across the cut", toolName, output[max(0, len(output)-250):])
		}
	}
	if readErr != nil || searchErr != nil {
		t.Errorf("errors = %v and %v", readErr, searchErr)
	}
}

// TO-5: a picture or a database is refused, not returned as garbage.
func TestFileToolsRefuseABinaryFile(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)
	testCases := []struct {
		name      string
		handler   types.ToolHandler
		arguments string
	}{
		{name: "read the file", handler: toolbox.ReadProjectFile, arguments: `{"path":"image.bin"}`},
		{name: "read a window", handler: toolbox.ReadProjectFile, arguments: `{"path":"image.bin","offset":1}`},
		{name: "search the named file", handler: toolbox.GrepProject, arguments: `{"pattern":"digest","path":"image.bin"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := callFileTool(t, testCase.handler, testCase.arguments)

			var refused *agenterrors.ErrProjectFileRefused
			if !errors.As(err, &refused) || refused.Reason != "it is a binary file" {
				t.Fatalf("error = %v, want the refusal of a binary file", err)
			}
		})
	}
}

func TestFileToolsStopWhenTheTurnIsCancelled(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, grepErr := toolbox.GrepProject(ctx, json.RawMessage(`{"pattern":"digest"}`), nil)
	_, namedErr := toolbox.GrepProject(ctx, json.RawMessage(`{"pattern":"digest","path":"src/util.ts"}`), nil)
	_, listErr := toolbox.ListProjectFiles(ctx, json.RawMessage(`{}`), nil)

	for name, err := range map[string]error{"grep": grepErr, "grep of one file": namedErr, "list": listErr} {
		var cancelled *agenterrors.ErrAgentTurnCancelled
		if !errors.As(err, &cancelled) {
			t.Errorf("%s error = %v, want ErrAgentTurnCancelled", name, err)
		}
	}
}

// The model reads the rules in the descriptions, so they must name them.
func TestFileToolDescriptionsNameTheContextFolderAndThePatternRules(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)
	for _, definition := range toolbox.Definitions() {
		toolName := definition.Function.Name
		if toolName != "grep_project" && toolName != "list_project_files" {
			continue
		}
		for _, wanted := range []string{".forge/context", "**/*.ts", "relative to the searched folder"} {
			if !strings.Contains(definition.Function.Description, wanted) {
				t.Errorf("the description of %s lacks %q", toolName, wanted)
			}
		}
	}
}

// A search leaves .forge/context out by itself, so a moved result must tell the model to pass its path.
func TestAMovedResultSaysThatASearchNeedsItsPath(t *testing.T) {
	service := newCompactionAgent(t, &testutil.FakeChatClient{}, storage.NewMemoryFileStore())
	session := sessionWithToolResults(bigResult("alpha"))

	moved := service.OffloadOldToolResults(session)

	pointer := session.Messages[3].Content
	if moved != 1 || !strings.Contains(pointer, ".txt. grep_project searches this file only when you pass this path. ") {
		t.Fatalf("moved = %d, pointer = %q, want it to ask for the path", moved, pointer)
	}
}
