package designcommands_test

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	designcommands "harness_cli/internal/cli/designcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newTestSpecService builds a real spec service on top of the given store.
func newTestSpecService(fileStore types.FileStore) types.SpecService {
	specRepository := designrepositories.NewSpecRepository(fileStore)
	return design.NewSpecService(specRepository, testutil.DiscardLogger())
}

// expectedSpecHashForTest returns the content hash of the spec stored at path.
func expectedSpecHashForTest(t *testing.T, specService types.SpecService, path string) string {
	t.Helper()

	spec, err := specService.GetSpec(path)
	if err != nil {
		t.Fatalf("could not load the spec: %v", err)
	}
	hash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	return hash
}

// newMemoryStoreWithSpecText returns a memory store holding the YAML text at path.
func newMemoryStoreWithSpecText(t *testing.T, path string, yamlText string) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(path, []byte(yamlText)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
	return fileStore
}

// T24 (R20, E40): show prints the §4.7 block twice the same way; --json prints only the SpecDTO.
func TestSpecShowPrintsTheSpec(t *testing.T) {
	specService := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))
	expectedText := "Spec:     memory:///spec.yaml\n" +
		"ID:       x-scheduled-posts (version 1)\n" +
		"Intent:   .forge/intent.yaml\n" +
		"Trigger:  schedule 0 9,13,18 * * 1-5 (Europe/London)\n" +
		"Nodes:    6\n" +
		"  next_post action read mcp:google-sheets/read_rows\n" +
		"  draft llm none\n" +
		"  guard check none\n" +
		"  approve human none\n" +
		"  publish action external_write mcp:x/create_post\n" +
		"  record action write mcp:google-sheets/update_row\n" +
		"Edges:    5\n" +
		"Hash:     " + expectedSpecHashForTest(t, specService, "spec.yaml") + "\n"

	firstResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "show")
	secondResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "show")
	jsonResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "show", "--json")

	if firstResult.ExitCode != sharederrors.ExitCodeSuccess || firstResult.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", firstResult.ExitCode, firstResult.Stderr)
	}
	if firstResult.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, firstResult.Stdout)
	}
	if secondResult.Stdout != firstResult.Stdout {
		t.Error("expected show to print the same text every time")
	}
	assertSpecShowJSON(t, jsonResult)
}

// assertSpecShowJSON checks that show --json printed only an indented SpecDTO of the x-posting spec.
func assertSpecShowJSON(t *testing.T, jsonResult types.CommandResult) {
	t.Helper()

	if jsonResult.ExitCode != sharederrors.ExitCodeSuccess || jsonResult.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", jsonResult.ExitCode, jsonResult.Stderr)
	}
	var specDTO designdtos.SpecDTO
	if err := json.Unmarshal([]byte(jsonResult.Stdout), &specDTO); err != nil {
		t.Fatalf("expected only JSON on stdout, got %v:\n%s", err, jsonResult.Stdout)
	}
	if !strings.Contains(jsonResult.Stdout, "\n  \"") {
		t.Errorf("expected indented JSON, got %s", jsonResult.Stdout)
	}
	if len(specDTO.Nodes) != 6 || specDTO.ID != "x-scheduled-posts" || specDTO.Location != "memory:///spec.yaml" {
		t.Errorf("unexpected DTO %+v", specDTO)
	}
	if len(specDTO.ContentHash) != 64 || len(specDTO.Edges) != 5 || len(specDTO.Secrets) != 2 {
		t.Errorf("unexpected hash, edges or secrets in %+v", specDTO)
	}
}

// T25 (R21, E18): validate prints the OK line, or one line per problem with exit 2; it never writes the file.
func TestSpecValidatePrintsOKOrProblems(t *testing.T) {
	fileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")
	brokenBytes := testutil.SpecTestdata(t, "broken_bindings.yaml")
	if err := fileStore.WriteFile("broken.yaml", brokenBytes); err != nil {
		t.Fatalf("could not write broken.yaml: %v", err)
	}
	specService := newTestSpecService(fileStore)
	expectedValidLine := "Spec is valid: spec.yaml (content hash " + expectedSpecHashForTest(t, specService, "spec.yaml") + ").\n"
	expectedProblemLines := "nodes[1].in.row: binding names unknown node \"ghost\"\n" +
		"nodes[4].in.text: binding must look like <node>.out or <node>.out.<field>\n"

	validResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "validate")
	firstBrokenResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "validate", "--file", "broken.yaml")
	secondBrokenResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "validate", "--file", "broken.yaml")

	if validResult.ExitCode != sharederrors.ExitCodeSuccess || validResult.Stdout != expectedValidLine {
		t.Errorf("expected exit 0 and %q, got exit %d, stdout %q, stderr %q", expectedValidLine, validResult.ExitCode, validResult.Stdout, validResult.Stderr)
	}
	for _, brokenResult := range []types.CommandResult{firstBrokenResult, secondBrokenResult} {
		if brokenResult.ExitCode != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeInvalidInput, brokenResult.ExitCode)
		}
		if brokenResult.Stdout != expectedProblemLines {
			t.Errorf("expected:\n%s\ngot:\n%s", expectedProblemLines, brokenResult.Stdout)
		}
		if !strings.HasPrefix(brokenResult.Stderr, "Error: ") || !strings.Contains(brokenResult.Stderr, "has 2 problem(s)") {
			t.Errorf("expected one Error line with the problem count, got %q", brokenResult.Stderr)
		}
		if strings.Count(brokenResult.Stderr, "Error: ") != 1 {
			t.Errorf("expected the error printed once, got %q", brokenResult.Stderr)
		}
	}
	bytesAfter, err := fileStore.ReadFile("broken.yaml")
	if err != nil {
		t.Fatalf("could not read broken.yaml back: %v", err)
	}
	if !bytes.Equal(bytesAfter, brokenBytes) {
		t.Error("expected validate to leave the file unchanged")
	}
}

// T26 (R19, E17): schema prints the embedded schema byte for byte, even with no project.
func TestSpecSchemaPrintsTheEmbeddedSchema(t *testing.T) {
	specService := newTestSpecService(storage.NewMemoryFileStore())

	result := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "schema")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if len(assets.WorkflowSpecSchemaJSON) == 0 || result.Stdout != string(assets.WorkflowSpecSchemaJSON) {
		t.Errorf("expected the embedded schema unchanged, got %d bytes", len(result.Stdout))
	}
}

// T27 (R22, R23, R03, R05, E01, E14, E16, E19): each failure exits with its own code and prints one error line.
func TestSpecCommandsExitCodesOnErrors(t *testing.T) {
	testCases := []struct {
		name             string
		fileStore        func(t *testing.T) types.FileStore
		arguments        []string
		expectedExitCode int
		expectedError    string
	}{
		{"show with no file", emptySpecStore, []string{"show"}, sharederrors.ExitCodeNotFound, "no workflow spec at memory:///spec.yaml yet; run the design first (run_design)"},
		{"validate with no file", emptySpecStore, []string{"validate"}, sharederrors.ExitCodeNotFound, "no workflow spec at memory:///spec.yaml"},
		{"show malformed", specStoreWith("broken_unknown_field.yaml"), []string{"show"}, sharederrors.ExitCodeInvalidInput, "is not valid YAML for this Forge"},
		{"validate malformed", specStoreWith("broken_empty.yaml"), []string{"validate"}, sharederrors.ExitCodeInvalidInput, "the file is empty"},
		{"show outside path", emptySpecStore, []string{"show", "--file", "../x.yaml"}, sharederrors.ExitCodeInvalidInput, "invalid file: "},
		{"validate absolute path", emptySpecStore, []string{"validate", "--file", "/tmp/spec.yaml"}, sharederrors.ExitCodeInvalidInput, "invalid file: "},
		{"validate json path", emptySpecStore, []string{"validate", "--file", "spec.json"}, sharederrors.ExitCodeInvalidInput, "invalid file: "},
		{"show extra argument", emptySpecStore, []string{"show", "extra"}, sharederrors.ExitCodeInvalidInput, "invalid arguments: forge spec show takes no arguments"},
		{"validate extra argument", emptySpecStore, []string{"validate", "extra"}, sharederrors.ExitCodeInvalidInput, "invalid arguments: forge spec validate takes no arguments"},
		{"schema extra argument", emptySpecStore, []string{"schema", "extra"}, sharederrors.ExitCodeInvalidInput, "invalid arguments: forge spec schema takes no arguments"},
		{"show unreadable", unreadableSpecStore, []string{"show"}, sharederrors.ExitCodeInternalError, "could not load the workflow spec: disk full"},
		{"validate unreadable", unreadableSpecStore, []string{"validate"}, sharederrors.ExitCodeInternalError, "could not load the workflow spec: disk full"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			specService := newTestSpecService(testCase.fileStore(t))

			result := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", testCase.arguments...)

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if !strings.HasPrefix(result.Stderr, "Error: ") || !strings.Contains(result.Stderr, testCase.expectedError) {
				t.Errorf("expected an Error line with %q, got %q", testCase.expectedError, result.Stderr)
			}
			if strings.Count(result.Stderr, "Error: ") != 1 || result.Stdout != "" {
				t.Errorf("expected one error line and no stdout, got stdout %q and stderr %q", result.Stdout, result.Stderr)
			}
		})
	}
}

// emptySpecStore returns an empty memory store.
func emptySpecStore(t *testing.T) types.FileStore {
	t.Helper()

	return storage.NewMemoryFileStore()
}

// unreadableSpecStore returns a store whose spec exists but cannot be read.
func unreadableSpecStore(t *testing.T) types.FileStore {
	t.Helper()

	return testutil.UnreadableSpecFileStore{FileStore: storage.NewMemoryFileStore()}
}

// specStoreWith returns a store function that holds one test-data file at spec.yaml.
func specStoreWith(fileName string) func(t *testing.T) types.FileStore {
	return func(t *testing.T) types.FileStore {
		t.Helper()

		return testutil.NewMemoryStoreWithSpec(t, fileName, "spec.yaml")
	}
}

// controlCharacterSpecText is a spec whose schema name and edge endpoint hold an escape character.
const controlCharacterSpecText = `version: 1
id: demo
intent: .forge/intent.yaml
trigger: { type: manual }
schemas:
  "Bad\eName": { type: string }
nodes:
  - { id: fetch, kind: action, uses: "mcp:demo/fetch", effects: read }
  - { id: store, kind: transform, in: { row: fetch.out } }
edges:
  - [fetch, store]
  - [fetch, "gh\eost"]
`

// Review F01 (R24): a malformed spec whose decoder message quotes an escape character prints it as "?".
func TestSpecCommandsReplaceControlCharactersInMalformedErrors(t *testing.T) {
	malformedTexts := []struct {
		name           string
		yamlText       string
		expectedReason string
	}{
		{"unknown key", "\"\\e[31mkey\": 1\n", "line 1: field ?[31mkey not found"},
		{"wrong value type", "version: \"\\e[31mred\"\n", "line 1: cannot unmarshal !!str `?[31mred`"},
	}
	for _, testCase := range malformedTexts {
		for _, subcommand := range []string{"show", "validate"} {
			t.Run(testCase.name+" "+subcommand, func(t *testing.T) {
				specService := newTestSpecService(newMemoryStoreWithSpecText(t, "spec.yaml", testCase.yamlText))

				result := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", subcommand)

				if result.ExitCode != sharederrors.ExitCodeInvalidInput {
					t.Errorf("expected exit %d, got %d (stderr %q)", sharederrors.ExitCodeInvalidInput, result.ExitCode, result.Stderr)
				}
				if !strings.Contains(result.Stderr, testCase.expectedReason) {
					t.Errorf("expected stderr to hold %q, got %q", testCase.expectedReason, result.Stderr)
				}
				for _, character := range strings.TrimSuffix(result.Stderr, "\n") {
					if character < 0x20 || (character >= 0x7f && character <= 0x9f) {
						t.Errorf("expected no control character on stderr, found %U in %q", character, result.Stderr)
					}
				}
			})
		}
	}
}

// T39 (R24, E33): validate replaces control characters in the paths and messages it prints.
func TestSpecValidateReplacesControlCharactersInProblemLines(t *testing.T) {
	specService := newTestSpecService(newMemoryStoreWithSpecText(t, "spec.yaml", controlCharacterSpecText))

	result := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "validate")

	if result.ExitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit %d, got %d (stderr %q)", sharederrors.ExitCodeInvalidInput, result.ExitCode, result.Stderr)
	}
	problemLines := strings.Split(strings.TrimSuffix(result.Stdout, "\n"), "\n")
	if len(problemLines) != 2 {
		t.Fatalf("expected 2 problem lines, got %q", result.Stdout)
	}
	if problemLines[0] != "schemas.Bad?Name: schema and property names must be ASCII identifiers" {
		t.Errorf("expected the schema path with ? for the escape character, got %q", problemLines[0])
	}
	if !strings.HasPrefix(problemLines[1], "edges[1][1]: edge names unknown node \"gh") {
		t.Errorf("unexpected edge problem line %q", problemLines[1])
	}
	for _, character := range result.Stdout {
		if character != '\n' && (character < 0x20 || (character >= 0x7f && character <= 0x9f)) {
			t.Errorf("expected no control character on stdout, found %U in %q", character, result.Stdout)
		}
	}
}

// T40 (R20, E34): show prints triggers without cron, without tz, and a spec with no nodes, without validating.
func TestSpecShowPrintsTriggersWithoutCronAndSpecsWithoutNodes(t *testing.T) {
	testCases := []struct {
		name         string
		yamlText     string
		expectedPart string
	}{
		{"manual trigger and no nodes",
			"version: 1\nid: demo\nintent: .forge/intent.yaml\ntrigger: { type: manual }\nnodes: []\n",
			"\nTrigger:  manual\nNodes:    0\nEdges:    0\n"},
		{"poll trigger without tz",
			"version: 1\nid: demo\nintent: .forge/intent.yaml\ntrigger: { type: poll, every: 15m }\nnodes:\n  - { id: fetch, kind: transform }\n",
			"\nTrigger:  poll 15m\nNodes:    1\n  fetch transform none\nEdges:    0\n"},
		{"schedule every with tz",
			"version: 1\nid: demo\nintent: .forge/intent.yaml\ntrigger: { type: schedule, every: 1h, tz: UTC }\nnodes:\n  - { id: fetch, kind: transform }\n",
			"\nTrigger:  schedule 1h (UTC)\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			specService := newTestSpecService(newMemoryStoreWithSpecText(t, "spec.yaml", testCase.yamlText))

			result := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "show")

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if !strings.Contains(result.Stdout, testCase.expectedPart) {
				t.Errorf("expected %q in:\n%s", testCase.expectedPart, result.Stdout)
			}
		})
	}
}

// T43 (§4.7): `forge spec` on its own prints help that lists show, validate and schema, and exits 0.
func TestSpecParentCommandListsItsSubcommands(t *testing.T) {
	specService := newTestSpecService(storage.NewMemoryFileStore())

	result := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	for _, subcommandName := range []string{"show", "validate", "schema"} {
		if !strings.Contains(result.Stdout, subcommandName) {
			t.Errorf("expected help to list %q, got:\n%s", subcommandName, result.Stdout)
		}
	}
}

// Review F02 (R21, D11; orchestrator decision 2026-12-09): validate reads the spec once and prints
// the hash of the content it checked, even when the file changes after that read.
func TestSpecValidatePrintsTheHashOfTheContentItChecked(t *testing.T) {
	fileStore := &testutil.ChangingSpecFileStore{
		FileStore:    testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"),
		LaterContent: testutil.SpecTestdata(t, "x_posting_v2_linkedin.yaml"),
	}
	checkedHash := expectedSpecHashForTest(t, newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml")), "spec.yaml")
	expectedValidLine := "Spec is valid: spec.yaml (content hash " + checkedHash + ").\n"

	result := clitest.RunCommand(t, designcommands.NewSpecCommand(newTestSpecService(fileStore)), "", "validate")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != expectedValidLine {
		t.Errorf("expected %q, got %q", expectedValidLine, result.Stdout)
	}
	if fileStore.ReadCount != 1 {
		t.Errorf("expected exactly one read of the spec file, got %d", fileStore.ReadCount)
	}
}

// Review F04 (R20, R21; orchestrator decision 2026-12-09): an explicit empty --file means spec.yaml.
func TestSpecCommandsTreatAnEmptyFileFlagAsTheDefaultPath(t *testing.T) {
	specService := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))
	expectedValidLine := "Spec is valid: spec.yaml (content hash " + expectedSpecHashForTest(t, specService, "spec.yaml") + ").\n"

	validateResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "validate", "--file", "")
	showResult := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", "show", "--file", "")

	if validateResult.ExitCode != sharederrors.ExitCodeSuccess || validateResult.Stdout != expectedValidLine {
		t.Errorf("expected exit 0 and %q, got exit %d, stdout %q, stderr %q", expectedValidLine, validateResult.ExitCode, validateResult.Stdout, validateResult.Stderr)
	}
	if showResult.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasPrefix(showResult.Stdout, "Spec:     memory:///spec.yaml\n") {
		t.Errorf("expected show to print spec.yaml, got exit %d, stdout %q, stderr %q", showResult.ExitCode, showResult.Stdout, showResult.Stderr)
	}
}

// Review R2-F05 (R22, R24; orchestrator decision 2026-12-09): a --file with a control character exits 2
// with one clean error line that does not repeat the raw characters.
func TestSpecCommandsRejectControlCharactersInTheFileFlag(t *testing.T) {
	for _, subcommand := range []string{"show", "validate"} {
		t.Run(subcommand, func(t *testing.T) {
			specService := newTestSpecService(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))

			result := clitest.RunCommand(t, designcommands.NewSpecCommand(specService), "", subcommand, "--file", "spec\x1b[31m.yaml")

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeInvalidInput, result.ExitCode)
			}
			if result.Stderr != "Error: invalid file: the path must not contain control characters\n" || result.Stdout != "" {
				t.Errorf("expected one clean error line and no stdout, got stdout %q and stderr %q", result.Stdout, result.Stderr)
			}
		})
	}
}
