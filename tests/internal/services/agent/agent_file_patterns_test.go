package agent_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/agenterrors"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// newPatternToolbox builds a toolbox over a small project with files whose names need care in a pattern.
func newPatternToolbox(t *testing.T) *agent.Toolbox {
	t.Helper()
	projectDirectory := t.TempDir()
	writeProjectFiles(t, projectDirectory, map[string]string{
		"src/util.ts":        "needle\n",
		"src/nodes/fetch.ts": "needle\n",
		"docs/a+b (1).txt":   "needle\n",
		"docs/star*.txt":     "needle\n",
		"docs/starry.txt":    "needle\n",
	})
	return agent.NewToolbox(types.ToolboxDependencies{Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: projectDirectory})
}

// filesMatching asks both tools for the files a pattern matches and returns the two results.
func filesMatching(t *testing.T, toolbox *agent.Toolbox, path string, pattern string) (string, string) {
	t.Helper()
	listArguments, err := json.Marshal(map[string]string{"path": path, "pattern": pattern})
	if err != nil {
		t.Fatal(err)
	}
	grepArguments, err := json.Marshal(map[string]string{"path": path, "pattern": "needle", "glob": pattern})
	if err != nil {
		t.Fatal(err)
	}
	listed, listErr := callFileTool(t, toolbox.ListProjectFiles, string(listArguments))
	searched, grepErr := callFileTool(t, toolbox.GrepProject, string(grepArguments))
	if listErr != nil || grepErr != nil {
		t.Fatalf("pattern %q: list error = %v, grep error = %v", pattern, listErr, grepErr)
	}
	return listed, searched
}

func TestFileToolsMatchTheGlobsPeopleUsuallyWrite(t *testing.T) {
	testCases := []struct {
		pattern   string
		wantFile  string
		otherFile string // a file the pattern must not match, or "" when it matches every file it could
	}{
		{pattern: "*.ts", wantFile: "src/util.ts", otherFile: "docs/starry.txt"},
		{pattern: "**/*.ts", wantFile: "src/util.ts", otherFile: "docs/starry.txt"},
		{pattern: "**/*.ts", wantFile: "src/nodes/fetch.ts"},
		{pattern: "src/*.ts", wantFile: "src/util.ts", otherFile: "src/nodes/fetch.ts"},
		{pattern: "./src/*.ts", wantFile: "src/util.ts", otherFile: "src/nodes/fetch.ts"},
		{pattern: "/src/*.ts", wantFile: "src/util.ts", otherFile: "src/nodes/fetch.ts"},
		{pattern: "src/**/*.ts", wantFile: "src/util.ts", otherFile: "docs/starry.txt"},
		{pattern: "src/**/*.ts", wantFile: "src/nodes/fetch.ts"},
		{pattern: "src/**", wantFile: "src/nodes/fetch.ts", otherFile: "docs/starry.txt"},
		{pattern: "src/", wantFile: "src/nodes/fetch.ts", otherFile: "docs/starry.txt"},
		{pattern: "**/nodes/*", wantFile: "src/nodes/fetch.ts", otherFile: "src/util.ts"},
		{pattern: "*.{ts,go}", wantFile: "src/util.ts", otherFile: "docs/starry.txt"},
		{pattern: "{lib,src}/*.{go,ts}", wantFile: "src/util.ts", otherFile: "src/nodes/fetch.ts"},
		{pattern: "uti?.[jt]s", wantFile: "src/util.ts", otherFile: "src/nodes/fetch.ts"},
		{pattern: "[!f-z]*.txt", wantFile: "docs/a+b (1).txt", otherFile: "docs/starry.txt"},
		{pattern: "[^f-z]*.txt", wantFile: "docs/a+b (1).txt", otherFile: "docs/starry.txt"},
		{pattern: "a+b (1).txt", wantFile: "docs/a+b (1).txt", otherFile: "docs/starry.txt"},
		{pattern: `star\*.txt`, wantFile: "docs/star*.txt", otherFile: "docs/starry.txt"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.pattern+" "+testCase.wantFile, func(t *testing.T) {
			listed, searched := filesMatching(t, newPatternToolbox(t), "", testCase.pattern)

			for toolName, output := range map[string]string{"list": listed, "grep": searched} {
				if !strings.Contains(output, testCase.wantFile) {
					t.Errorf("%s output lacks %s:\n%s", toolName, testCase.wantFile, output)
				}
				if testCase.otherFile != "" && strings.Contains(output, testCase.otherFile) {
					t.Errorf("%s output shows %s, which does not match:\n%s", toolName, testCase.otherFile, output)
				}
			}
		})
	}
}

// A pattern with a slash is about the path below the searched folder, not about the whole project.
func TestFileToolsMatchAPatternWithASlashBelowTheSearchedFolder(t *testing.T) {
	toolbox := newPatternToolbox(t)

	listed, searched := filesMatching(t, toolbox, "src", "nodes/*.ts")
	wrongList, wrongSearch := filesMatching(t, toolbox, "src", "src/nodes/*.ts")

	if listed != "src/nodes/fetch.ts" || searched != "src/nodes/fetch.ts:1: needle" {
		t.Errorf("nodes/*.ts below src: list = %q, grep = %q", listed, searched)
	}
	if wrongList != "no files match" || wrongSearch != "no matches" {
		t.Errorf("src/nodes/*.ts below src: list = %q, grep = %q, want nothing", wrongList, wrongSearch)
	}
}

// A file named in path is what the model wants to see, whatever pattern comes with it.
func TestFileToolsDoNotFilterAFileNamedInPath(t *testing.T) {
	listed, searched := filesMatching(t, newPatternToolbox(t), "src/util.ts", "src/*.go")

	if listed != "src/util.ts" || searched != "src/util.ts:1: needle" {
		t.Errorf("list = %q, grep = %q, want the named file", listed, searched)
	}
}

func TestFileToolsRefuseAPatternThatIsNeverClosed(t *testing.T) {
	toolbox := newPatternToolbox(t)
	for _, pattern := range []string{"[a-", "src/[", "[]", "*.{ts", "[z-a].ts", `src\`} {
		t.Run(pattern, func(t *testing.T) {
			arguments, err := json.Marshal(map[string]string{"pattern": pattern})
			if err != nil {
				t.Fatal(err)
			}
			grepArguments, err := json.Marshal(map[string]string{"pattern": "needle", "glob": pattern})
			if err != nil {
				t.Fatal(err)
			}

			_, listErr := callFileTool(t, toolbox.ListProjectFiles, string(arguments))
			_, grepErr := callFileTool(t, toolbox.GrepProject, string(grepArguments))

			for toolName, err := range map[string]error{"list": listErr, "grep": grepErr} {
				var invalidPattern *agenterrors.ErrInvalidSearchPattern
				if !errors.As(err, &invalidPattern) || invalidPattern.Pattern != pattern {
					t.Errorf("%s error = %v, want ErrInvalidSearchPattern for %q", toolName, err, pattern)
				}
			}
		})
	}
}

// A file below max_depth must not look like a file that does not exist.
func TestListProjectFilesSaysWhenFoldersWereTooDeep(t *testing.T) {
	toolbox, _ := newSearchToolbox(t)

	output, err := callFileTool(t, toolbox.ListProjectFiles, `{"pattern":"file.txt"}`)

	want := "no files match\n… folders deeper than 3 levels were not listed; raise max_depth (at most 8) or pass a deeper folder as path"
	if err != nil || output != want {
		t.Fatalf("output = %q, error = %v, want %q", output, err, want)
	}
}
