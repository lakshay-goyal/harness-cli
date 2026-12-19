package buildcommands_test

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"testing"

	buildcommands "harness_cli/internal/cli/buildcommands"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/builddtos"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// buildCommandSpecHash is the 64-hex spec hash of the command fixture; the text shows its first 12 characters.
var buildCommandSpecHash = "3fa9c1d2e4b5" + strings.Repeat("0", 52)

// buildCommandFakeService is a BuildService that returns a fixed result and error and counts its calls.
type buildCommandFakeService struct {
	result buildmodels.BuildResult
	err    error
	calls  int
}

// Build counts the call and returns the fixed answer.
func (service *buildCommandFakeService) Build(ctx context.Context) (buildmodels.BuildResult, error) {
	service.calls++
	return service.result, service.err
}

// buildCommandSuccessResult is the §4.6 example: six nodes, draft and guard built, gate approved.
func buildCommandSuccessResult() buildmodels.BuildResult {
	return buildmodels.BuildResult{
		Workflow: "x-scheduled-posts",
		SpecHash: buildCommandSpecHash,
		Status:   buildmodels.BuildStatusBuilt,
		Nodes: []buildmodels.NodeBuildRecord{
			{NodeID: "next_post", Kind: designmodels.NodeKindAction, Action: buildmodels.NodeBuildTemplated, L1Status: sharedmodels.CheckStatusPass},
			{NodeID: "draft", Kind: designmodels.NodeKindLLM, Action: buildmodels.NodeBuildBuilt, BuilderRuns: 1, CostUSD: 0.42, Files: []string{"prompts/draft.md", "src/nodes/draft/body.ts"}},
			{NodeID: "guard", Kind: designmodels.NodeKindCheck, Action: buildmodels.NodeBuildBuilt, BuilderRuns: 1, CostUSD: 0.31, L1Status: sharedmodels.CheckStatusPass, Files: []string{"src/nodes/guard/body.ts"}},
			{NodeID: "approve", Kind: designmodels.NodeKindHuman, Action: buildmodels.NodeBuildTemplated, L1Status: sharedmodels.CheckStatusPass},
			{NodeID: "publish", Kind: designmodels.NodeKindAction, Action: buildmodels.NodeBuildTemplated, L1Status: sharedmodels.CheckStatusPass},
			{NodeID: "record", Kind: designmodels.NodeKindStore, Action: buildmodels.NodeBuildTemplated, L1Status: sharedmodels.CheckStatusPass},
		},
		TemplatedFiles: 48,
		LLMFiles:       3,
		TestFiles: []string{
			"tests/nodes/approve.test.ts", "tests/nodes/guard.test.ts", "tests/nodes/next_post.test.ts",
			"tests/nodes/publish.test.ts", "tests/nodes/record.test.ts", "tests/nodes/support/harness.ts",
		},
		BuilderRuns:  2,
		CostUSD:      0.73,
		GateApproved: true,
	}
}

// buildCommandFailedResult is the success result stopped at guard, which failed L1; later nodes not started.
func buildCommandFailedResult() buildmodels.BuildResult {
	result := buildCommandSuccessResult()
	result.Status = buildmodels.BuildStatusFailed
	result.FailedNodeID = "guard"
	result.GateApproved = false
	result.Nodes[2].L1Status = sharedmodels.CheckStatusFail
	result.Nodes[2].Failures = []sharedmodels.CheckFailure{{Assertion: "mutant duplicate_post is rejected", Message: "guard returned ok", NodeID: "guard"}}
	for index := 3; index < len(result.Nodes); index++ {
		result.Nodes[index].Action = buildmodels.NodeBuildNotStarted
		result.Nodes[index].L1Status = ""
	}
	return result
}

// buildCommandLines splits printed text into lines without trailing spaces.
func buildCommandLines(text string) []string {
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	for index, line := range lines {
		lines[index] = strings.TrimRight(line, " ")
	}
	return lines
}

// buildCommandDecodeOneDTO decodes stdout as exactly one BuildDTO and fails when anything else is there.
func buildCommandDecodeOneDTO(t *testing.T, stdout string) builddtos.BuildDTO {
	t.Helper()

	decoder := json.NewDecoder(strings.NewReader(stdout))
	var buildDTO builddtos.BuildDTO
	if err := decoder.Decode(&buildDTO); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, stdout)
	}
	var extra json.RawMessage
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Errorf("expected nothing after the JSON object, got %v", err)
	}
	return buildDTO
}

// T23 (R25): a passing build prints the §4.6 table and exits 0.
func TestBuildCommandPrintsTheNodeTable(t *testing.T) {
	buildService := &buildCommandFakeService{result: buildCommandSuccessResult()}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	expectedLines := []string{
		"Build of x-scheduled-posts (spec 3fa9c1d2e4b5)",
		"  next_post  action     templated  L1 pass",
		"  draft      llm        built      no L1    1 run  $0.42",
		"  guard      check      built      L1 pass  1 run  $0.31",
		"  approve    human      templated  L1 pass",
		"  publish    action     templated  L1 pass",
		"  record     store      templated  L1 pass",
		"Files: 48 templated, 3 written by the builder · 6 test files",
		"Builder cost this run: $0.73 · gate build_compiled approved",
		"Next: forge verify",
	}
	actualLines := buildCommandLines(result.Stdout)
	if strings.Join(actualLines, "\n") != strings.Join(expectedLines, "\n") {
		t.Errorf("expected:\n%s\ngot:\n%s", strings.Join(expectedLines, "\n"), result.Stdout)
	}
	if buildService.calls != 1 {
		t.Errorf("expected one Build call, got %d", buildService.calls)
	}
}

// T24 (R26; finder E48): --json prints one indented BuildDTO and nothing else; failures are [] and never null.
func TestBuildCommandWithJSONPrintsOneDTO(t *testing.T) {
	buildService := &buildCommandFakeService{result: buildCommandSuccessResult()}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", "--json")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	buildDTO := buildCommandDecodeOneDTO(t, result.Stdout)
	if buildDTO.Workflow != "x-scheduled-posts" || buildDTO.SpecHash != buildCommandSpecHash || buildDTO.CostUSD != "0.73" || buildDTO.TestFiles != 6 || len(buildDTO.Nodes) != 6 {
		t.Errorf("unexpected DTO %+v", buildDTO)
	}
	if !strings.Contains(result.Stdout, "\n  \"workflow\"") {
		t.Errorf("expected indented JSON, got %q", result.Stdout)
	}
	if strings.Contains(result.Stdout, `"failures": null`) || !strings.Contains(result.Stdout, `"failures": []`) {
		t.Errorf("expected failures as [] and never null, got %s", result.Stdout)
	}
	if strings.Contains(result.Stdout, "Next:") {
		t.Errorf("expected no text table with --json, got %q", result.Stdout)
	}
}

// T25 (R27): a result with ErrBuildNodeFailed prints the table with the failure under its node, "not started" for
// later nodes and no Next line, then one Error line and exit 6.
func TestBuildCommandPrintsResultThenReturnsNodeFailure(t *testing.T) {
	buildService := &buildCommandFakeService{
		result: buildCommandFailedResult(),
		err:    builderrors.NewErrBuildNodeFailed("guard", "mutant duplicate_post is rejected", "guard returned ok"),
	}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

	if result.ExitCode != sharederrors.ExitCodeCheckFailed {
		t.Fatalf("expected exit 6, got %d (stderr %q)", result.ExitCode, result.Stderr)
	}
	if !strings.HasPrefix(result.Stderr, "Error: ") || strings.Count(result.Stderr, "\n") != 1 || !strings.Contains(result.Stderr, `node "guard" failed its L1 tests`) {
		t.Errorf("expected one Error line naming guard, got %q", result.Stderr)
	}
	lines := buildCommandLines(result.Stdout)
	guardIndex, failureIndex, approveIndex := -1, -1, -1
	for index, line := range lines {
		switch {
		case strings.HasPrefix(line, "  guard "):
			guardIndex = index
		case strings.HasPrefix(line, "    fail  ") && strings.Contains(line, "mutant duplicate_post is rejected: guard returned ok"):
			failureIndex = index
		case strings.HasPrefix(line, "  approve "):
			approveIndex = index
		}
	}
	if guardIndex < 0 || failureIndex != guardIndex+1 || approveIndex != failureIndex+1 {
		t.Errorf("expected the failure indented right under guard, got:\n%s", result.Stdout)
	}
	if guardIndex >= 0 && !strings.Contains(lines[guardIndex], "L1 fail") {
		t.Errorf("expected guard to show L1 fail, got %q", lines[guardIndex])
	}
	if approveIndex >= 0 && !strings.Contains(lines[approveIndex], "not started") {
		t.Errorf("expected approve to show not started, got %q", lines[approveIndex])
	}
	if strings.Contains(result.Stdout, "Next:") {
		t.Errorf("expected no Next line on a stop, got %q", result.Stdout)
	}
}

// T41 (§4.6; finder E45): a spec hash shorter than 12 characters is printed whole, and control characters in
// printed text become "?".
func TestBuildCommandPrintsAShortSpecHashWhole(t *testing.T) {
	shortHashResult := buildCommandSuccessResult()
	shortHashResult.SpecHash = "abc"
	shortHashResult.Workflow = "x-posts\x1b[2J"
	buildService := &buildCommandFakeService{result: shortHashResult}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if firstLine := buildCommandLines(result.Stdout)[0]; firstLine != "Build of x-posts?[2J (spec abc)" {
		t.Errorf("unexpected first line %q", firstLine)
	}
}

// T42 (R26, R27; finder E46): with --json and an error, stdout holds only the DTO, then one Error line and the
// error's exit code.
func TestBuildCommandWithJSONPrintsTheDTOThenReturnsTheError(t *testing.T) {
	buildService := &buildCommandFakeService{
		result: buildCommandFailedResult(),
		err:    builderrors.NewErrBuildNodeFailed("guard", "mutant duplicate_post is rejected", "guard returned ok"),
	}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", "--json")

	if result.ExitCode != sharederrors.ExitCodeCheckFailed {
		t.Fatalf("expected exit 6, got %d (stderr %q)", result.ExitCode, result.Stderr)
	}
	buildDTO := buildCommandDecodeOneDTO(t, result.Stdout)
	if buildDTO.Status != "failed" || buildDTO.FailedNodeID != "guard" || len(buildDTO.Nodes) != 6 || len(buildDTO.Nodes[2].Failures) != 1 {
		t.Errorf("unexpected DTO %+v", buildDTO)
	}
	if !strings.HasPrefix(result.Stderr, "Error: ") || strings.Count(result.Stderr, "\n") != 1 {
		t.Errorf("expected one Error line, got %q", result.Stderr)
	}
}

// §4.6 (review F03): an error before the compile step comes back with an empty result; the command prints nothing
// to stdout, with or without --json, and returns the error unchanged with its own exit code.
func TestBuildCommandPrintsNothingWhenTheBuildStopsBeforeCompile(t *testing.T) {
	testCases := []struct {
		name             string
		arguments        []string
		err              error
		expectedExitCode int
	}{
		{name: "phase out of order", err: sharederrors.NewErrPhaseOutOfOrder("build", "design", "passed"), expectedExitCode: sharederrors.ExitCodeGateNotPassed},
		{name: "phase out of order with json", arguments: []string{"--json"}, err: sharederrors.NewErrPhaseOutOfOrder("build", "design", "passed"), expectedExitCode: sharederrors.ExitCodeGateNotPassed},
		{name: "misconfigured", err: builderrors.NewErrBuildMisconfigured("RandomSource", "must be set"), expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "misconfigured with json", arguments: []string{"--json"}, err: builderrors.NewErrBuildMisconfigured("RandomSource", "must be set"), expectedExitCode: sharederrors.ExitCodeInvalidInput},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buildService := &buildCommandFakeService{result: buildmodels.BuildResult{}, err: testCase.err}

			result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", testCase.arguments...)

			if result.Stdout != "" {
				t.Errorf("expected nothing on stdout, got %q", result.Stdout)
			}
			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if result.Stderr != "Error: "+testCase.err.Error()+"\n" {
				t.Errorf("expected one Error line with the error unchanged, got %q", result.Stderr)
			}
		})
	}
}

// T43 (§4.6; finder E47): an extra argument is a usage error (exit 2) and an unknown flag fails; neither calls the
// service or prints to stdout.
func TestBuildCommandRejectsArgumentsAndUnknownFlags(t *testing.T) {
	testCases := []struct {
		name             string
		arguments        []string
		expectedExitCode int
	}{
		{name: "extra argument", arguments: []string{"draft"}, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "unknown flag", arguments: []string{"--node", "draft"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buildService := &buildCommandFakeService{result: buildCommandSuccessResult()}

			result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stdout != "" || buildService.calls != 0 {
				t.Errorf("expected a failure with no stdout and no Build call, got exit %d, %q, %d calls", result.ExitCode, result.Stdout, buildService.calls)
			}
			if testCase.expectedExitCode != 0 && result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
			}
		})
	}
}

// D1671: a build that exported the picked framework names the export folder above the cost line, and --json
// carries the export with ported_nodes never null.
func TestBuildCommandPrintsTheFrameworkExport(t *testing.T) {
	successResult := buildCommandSuccessResult()
	successResult.Export = buildmodels.FrameworkExport{
		Framework: "crewai", Exported: true, Directory: "exports/crewai", Files: 31, Checked: true, PortedNodes: []string{"draft", "guard"},
	}
	n8nResult := buildCommandSuccessResult()
	n8nResult.Export = buildmodels.FrameworkExport{Framework: "n8n", Exported: true, Directory: "exports/n8n", Files: 1, TestStatus: "tested"}
	n8nChecked := buildCommandSuccessResult()
	n8nChecked.Export = buildmodels.FrameworkExport{Framework: "n8n", Exported: true, Directory: "exports/n8n", Files: 1, Checked: true, TestStatus: "tested"}
	testCases := []struct {
		name     string
		result   buildmodels.BuildResult
		wantLine string
	}{
		{name: "crewai", result: successResult, wantLine: "Export: crewai project in exports/crewai · 31 files · 2 bodies ported · load check passed"},
		{name: "n8n", result: n8nResult, wantLine: "Export: n8n project in exports/n8n · 1 files · 0 bodies ported · import check not run: import workflow.json in n8n or run forge simulate"},
		{name: "n8n import passed", result: n8nChecked, wantLine: "Export: n8n project in exports/n8n · 1 files · 0 bodies ported · import check passed · tested"},
		{name: "typescript prints no export line", result: buildCommandSuccessResult(), wantLine: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			buildService := &buildCommandFakeService{result: testCase.result}

			result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

			lines := buildCommandLines(result.Stdout)
			costLineIndex := len(lines) - 2
			if testCase.wantLine == "" {
				if strings.Contains(result.Stdout, "Export:") {
					t.Errorf("expected no export line, got %q", result.Stdout)
				}
				return
			}
			if lines[costLineIndex-1] != testCase.wantLine {
				t.Errorf("expected %q above the cost line, got %q", testCase.wantLine, lines[costLineIndex-1])
			}
		})
	}
}

func TestBuildCommandWithJSONCarriesTheExport(t *testing.T) {
	buildService := &buildCommandFakeService{result: buildCommandSuccessResult()}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", "--json")

	buildDTO := buildCommandDecodeOneDTO(t, result.Stdout)
	if buildDTO.Export.Exported || buildDTO.Export.PortedNodes == nil {
		t.Errorf("expected an empty export with ported_nodes [], got %+v", buildDTO.Export)
	}
	if !strings.Contains(result.Stdout, `"ported_nodes": []`) {
		t.Errorf("expected ported_nodes as [], got %s", result.Stdout)
	}
}

// Feature 006: a build that needs secrets names the empty ones and the .env file, never a value.
func TestBuildCommandNamesTheSecretsToFillIn(t *testing.T) {
	buildResult := buildCommandSuccessResult()
	buildResult.Secrets = buildmodels.SecretEnvFiles{
		SecretNames:  []string{"GMAIL_USER", "SMTP_PASSWORD"},
		MissingNames: []string{"SMTP_PASSWORD"},
		EnvFile:      "/work/.env",
		ExampleFile:  "/work/.env.example",
	}
	buildService := &buildCommandFakeService{result: buildResult}

	textResult := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")
	jsonResult := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", "--json")

	expectedLine := "Secrets: fill in SMTP_PASSWORD in /work/.env (names listed in /work/.env.example); Forge never asks for them"
	if !strings.Contains(textResult.Stdout, expectedLine+"\n") {
		t.Errorf("expected the line %q, got:\n%s", expectedLine, textResult.Stdout)
	}
	buildDTO := buildCommandDecodeOneDTO(t, jsonResult.Stdout)
	if strings.Join(buildDTO.Secrets.MissingNames, ",") != "SMTP_PASSWORD" || strings.Join(buildDTO.Secrets.SecretNames, ",") != "GMAIL_USER,SMTP_PASSWORD" {
		t.Errorf("expected the secret names in the JSON, got %+v", buildDTO.Secrets)
	}
}

// Feature 006: a complete .env prints no secret line.
func TestBuildCommandPrintsNoSecretLineWhenEnvIsComplete(t *testing.T) {
	buildResult := buildCommandSuccessResult()
	buildResult.Secrets = buildmodels.SecretEnvFiles{SecretNames: []string{"GMAIL_USER"}, MissingNames: []string{}, EnvFile: "/work/.env"}
	buildService := &buildCommandFakeService{result: buildResult}

	result := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")

	if strings.Contains(result.Stdout, "Secrets:") {
		t.Errorf("expected no secret line, got:\n%s", result.Stdout)
	}
}

// 012 slice 8 review 2, R02: a build with warnings prints each one on its own line, and the JSON carries them.
func TestBuildCommandPrintsTheWarnings(t *testing.T) {
	buildResult := buildCommandSuccessResult()
	buildResult.Warnings = []string{"nodes[1].on_fail: on_fail is ignored"}
	buildService := &buildCommandFakeService{result: buildResult}

	textResult := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")
	jsonResult := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", "--json")

	if !strings.Contains(textResult.Stdout, "Warning: nodes[1].on_fail: on_fail is ignored\n") {
		t.Errorf("expected the warning line, got:\n%s", textResult.Stdout)
	}
	if buildDTO := buildCommandDecodeOneDTO(t, jsonResult.Stdout); len(buildDTO.Warnings) != 1 {
		t.Errorf("expected the warning in the JSON, got %+v", buildDTO.Warnings)
	}
}

// R7 (slice 19 review): an n8n build whose import check has not run omits tested status in --json and text.
func TestBuildCommandOmitsUnrunN8nTestStatus(t *testing.T) {
	result := buildCommandSuccessResult()
	result.Export = buildmodels.FrameworkExport{Framework: "n8n", Exported: true, Directory: "exports/n8n", Files: 4}
	buildService := &buildCommandFakeService{result: result}

	textResult := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "")
	jsonResult := clitest.RunCommand(t, buildcommands.NewBuildCommand(buildService), "", "--json")

	if strings.Contains(textResult.Stdout, "· tested") || !strings.Contains(textResult.Stdout, "import check not run") {
		t.Errorf("n8n text output must say import check not run and never tested, got:\n%s", textResult.Stdout)
	}
	if strings.Contains(jsonResult.Stdout, `"test_status"`) || strings.Contains(jsonResult.Stdout, `"tested_folder"`) || strings.Contains(jsonResult.Stdout, `"tested"`) {
		t.Errorf("n8n --json must omit tested status and folder, got %s", jsonResult.Stdout)
	}
}
