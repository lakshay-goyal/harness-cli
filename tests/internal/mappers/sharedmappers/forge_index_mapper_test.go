package sharedmappers_test

import (
	"strings"
	"testing"

	sharedmappers "harness_cli/internal/mappers/sharedmappers"

	"harness_cli/internal/models/sharedmodels"
)

// goalLineNumber is the zero-based line of the init text that holds the goal (line 7 of FORGE.md).
const goalLineNumber = 6

// emptyGoalPlaceholderLine is the line D04 writes when the goal is empty.
const emptyGoalPlaceholderLine = "No goal yet. Write it here, or set it with `forge intake \"<goal>\"`."

// expectedInitPointDescription is the description of the one point that init writes.
const expectedInitPointDescription = "phases and gates of this project."

// textLinesOf splits text that ends in a line break into its lines, without the empty piece after the last break.
func textLinesOf(text string) []string {
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// T01 (R05.1): the goal text is the line after the "## Goal" heading.
func TestToNewForgeIndexPutsTheGoalOnTheLineUnderGoal(t *testing.T) {
	index := sharedmappers.ToNewForgeIndex("demo", "post to X", ".forge")

	lines := textLinesOf(index.TextBeforeBlock)
	if lines[goalLineNumber-1] != "## Goal" {
		t.Fatalf("expected the heading %q above the goal, got %q", "## Goal", lines[goalLineNumber-1])
	}
	if lines[goalLineNumber] != "post to X" {
		t.Errorf("expected the goal line %q, got %q", "post to X", lines[goalLineNumber])
	}
	if lines[0] != "# FORGE.md · demo" {
		t.Errorf("expected the title to hold the project name, got %q", lines[0])
	}
}

// T02 (R05.2, E02, E03): edges are trimmed, each line break is one space, nothing is collapsed or cut.
func TestToNewForgeIndexWritesLineBreaksInTheGoalAsSpaces(t *testing.T) {
	longGoal := strings.Repeat("abcde", 100)
	testCases := []struct {
		name         string
		goal         string
		expectedLine string
	}{
		{name: "windows line break", goal: "post\r\nto X", expectedLine: "post to X"},
		{name: "unix line break", goal: "post\nto X", expectedLine: "post to X"},
		{name: "old mac line break", goal: "post\rto X", expectedLine: "post to X"},
		{name: "two breaks in a row give two spaces", goal: "a\n\nb", expectedLine: "a  b"},
		{name: "two windows breaks in a row give two spaces", goal: "a\r\n\r\nb", expectedLine: "a  b"},
		{name: "leading and trailing breaks are trimmed", goal: "\n\r\n  post to X \r\n\n", expectedLine: "post to X"},
		{name: "spaces inside stay as they are", goal: "a   b", expectedLine: "a   b"},
		{name: "a 500 character goal is not cut", goal: longGoal, expectedLine: longGoal},
		{name: "a goal that looks like a heading stays on the goal line", goal: "## Where changes go", expectedLine: "## Where changes go"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			index := sharedmappers.ToNewForgeIndex("demo", testCase.goal, ".forge")

			lines := textLinesOf(index.TextBeforeBlock)
			if lines[goalLineNumber] != testCase.expectedLine {
				t.Errorf("expected the goal line %q, got %q", testCase.expectedLine, lines[goalLineNumber])
			}
			if len(lines) != 11 {
				t.Errorf("expected 11 lines, got %d", len(lines))
			}
		})
	}
}

// T03 (R05.3, E01): an empty goal, spaces, only line breaks or only a no-break space give the placeholder line.
func TestToNewForgeIndexUsesThePlaceholderForAnEmptyGoal(t *testing.T) {
	testCases := []struct {
		name string
		goal string
	}{
		{name: "empty", goal: ""},
		{name: "spaces", goal: "   \t "},
		{name: "only line breaks", goal: "\r\n\n\r"},
		{name: "only a no-break space", goal: " "},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			index := sharedmappers.ToNewForgeIndex("demo", testCase.goal, ".forge")

			lines := textLinesOf(index.TextBeforeBlock)
			if lines[goalLineNumber] != emptyGoalPlaceholderLine {
				t.Errorf("expected the placeholder %q, got %q", emptyGoalPlaceholderLine, lines[goalLineNumber])
			}
			if len(lines) != 11 {
				t.Errorf("expected 11 lines, got %d", len(lines))
			}
		})
	}
}

// T04 (R06.1, E18, E20, E25): the forge folder is cleaned, then used in the header line and in the init point.
func TestToNewForgeIndexFillsTheForgeFolderAndTheInitPoint(t *testing.T) {
	testCases := []struct {
		name                string
		forgeFolderPath     string
		expectedHeaderLine  string
		expectedPointedPath string
	}{
		{name: "default folder", forgeFolderPath: ".forge", expectedHeaderLine: "Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.", expectedPointedPath: ".forge/state.json"},
		{name: "trailing slash", forgeFolderPath: ".forge/", expectedHeaderLine: "Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.", expectedPointedPath: ".forge/state.json"},
		{name: "blank", forgeFolderPath: "", expectedHeaderLine: "Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.", expectedPointedPath: ".forge/state.json"},
		{name: "only spaces", forgeFolderPath: "   ", expectedHeaderLine: "Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.", expectedPointedPath: ".forge/state.json"},
		{name: "the project root itself", forgeFolderPath: ".", expectedHeaderLine: "Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.", expectedPointedPath: "state.json"},
		{name: "an absolute path", forgeFolderPath: "/data/other/.forge", expectedHeaderLine: "Ask for changes in the chat. Edit by hand only `framework` in `.forge/config.json` and your keys in `.env`.", expectedPointedPath: "/data/other/.forge/state.json"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			index := sharedmappers.ToNewForgeIndex("demo", "post to X", testCase.forgeFolderPath)

			if !strings.Contains(index.TextBeforeBlock, testCase.expectedHeaderLine) {
				t.Errorf("expected the header to contain %q, got %q", testCase.expectedHeaderLine, index.TextBeforeBlock)
			}
			if strings.Contains(index.TextBeforeBlock, "//") {
				t.Errorf("expected no double slash in the header, got %q", index.TextBeforeBlock)
			}
			expectedPoints := []sharedmodels.ForgeIndexPoint{{Path: testCase.expectedPointedPath, Description: expectedInitPointDescription}}
			if len(index.Points) != 1 || index.Points[0] != expectedPoints[0] {
				t.Errorf("expected points %+v, got %+v", expectedPoints, index.Points)
			}
			if !index.HasForgeBlock {
				t.Error("expected HasForgeBlock to be true")
			}
			if index.TextAfterBlock != "" {
				t.Errorf("expected an empty text after the block, got %q", index.TextAfterBlock)
			}
		})
	}
}

// T05 (E04): tokens typed inside the goal or the project name are written literally, never expanded.
func TestToNewForgeIndexDoesNotExpandTokensTypedInTheGoal(t *testing.T) {
	testCases := []struct {
		name         string
		projectName  string
		goal         string
		expectedGoal string
	}{
		{name: "forge folder token in the goal", projectName: "demo", goal: "use {{forge_folder}} here", expectedGoal: "use {{forge_folder}} here"},
		{name: "goal token in the goal", projectName: "demo", goal: "{{goal}}", expectedGoal: "{{goal}}"},
		{name: "project name token in the goal", projectName: "demo", goal: "{{project_name}}", expectedGoal: "{{project_name}}"},
		{name: "a token in the project name", projectName: "{{goal}}", goal: "post to X", expectedGoal: "post to X"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			index := sharedmappers.ToNewForgeIndex(testCase.projectName, testCase.goal, ".forge")

			lines := textLinesOf(index.TextBeforeBlock)
			if lines[goalLineNumber] != testCase.expectedGoal {
				t.Errorf("expected the goal line %q, got %q", testCase.expectedGoal, lines[goalLineNumber])
			}
			if lines[0] != "# FORGE.md · "+testCase.projectName {
				t.Errorf("expected the title to hold the project name literally, got %q", lines[0])
			}
			if !strings.Contains(lines[9], "`.forge/config.json`") || !strings.Contains(lines[9], "`.env`") {
				t.Errorf("expected the one instruction line in the header, got %q", lines[9])
			}
		})
	}
}

// T06 (R11.1): the header always has 11 lines, so with the 3-line block and its one point the file has 15.
func TestToNewForgeIndexTextBeforeBlockHasElevenLines(t *testing.T) {
	testCases := []struct {
		name string
		goal string
	}{
		{name: "empty goal", goal: ""},
		{name: "short goal", goal: "post to X"},
		{name: "500 character goal", goal: strings.Repeat("x", 500)},
		{name: "goal made of line breaks and words", goal: "a\nb\r\nc\rd\n\n\ne"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			index := sharedmappers.ToNewForgeIndex("demo", testCase.goal, ".forge")

			lineBreakCount := strings.Count(index.TextBeforeBlock, "\n")
			if lineBreakCount != 11 {
				t.Errorf("expected 11 line breaks in the header, got %d", lineBreakCount)
			}
			if !strings.HasSuffix(index.TextBeforeBlock, "\n") {
				t.Error("expected the header to end in a line break")
			}
		})
	}
}
