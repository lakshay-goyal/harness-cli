package simulate_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/definitions"
	"harness_cli/compile-target/python"
	"harness_cli/compile-target/typescript"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/config"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// proofDemoSpec is the S02 news email workflow built from blocks.
func proofDemoSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "news-email",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 * * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch_news", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": "https://example.com/feed.xml"}},
			{ID: "new_items", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}, In: map[string]string{"items": "fetch_news.out.items"}},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition", Settings: map[string]any{"field": "items", "not_equals": []any{}, "true_node": "write_summary", "false_node": "nothing_new"}, In: map[string]string{"items": "new_items.out.items"}},
			{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Summarise the news items."}, In: map[string]string{"items": "new_items.out.items"}},
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "email:owner@example.com", "message": "Send the news email?"}, In: map[string]string{"text": "write_summary.out.text"}},
			{ID: "send_email", Kind: designmodels.NodeKindAction, Block: "email.send", Settings: map[string]any{"to": "owner@example.com", "subject": "Daily news", "body": "{{ write_summary.out.text }}"}},
			{ID: "nothing_new", Kind: designmodels.NodeKindAction, Block: "log.write", Settings: map[string]any{"message": "nothing new", "level": "info"}},
		},
		Edges: [][2]string{
			{"start", "fetch_news"}, {"fetch_news", "new_items"}, {"new_items", "has_news"},
			{"has_news", "write_summary"}, {"has_news", "nothing_new"}, {"write_summary", "ask"}, {"ask", "send_email"},
		},
		OnError: &designmodels.SpecErrorPolicy{Notify: "log:"},
	}
}

func proofDemoIntent(framework string) *intakemodels.IntentContract {
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	return intent
}

// proofNodeCommandOrSkip returns the Node program (>= 22.18), or skips when it is missing.
func proofNodeCommandOrSkip(t *testing.T) string {
	t.Helper()
	command := strings.TrimSpace(os.Getenv("FORGE_NODE_COMMAND"))
	if command == "" {
		command = "node"
	}
	output, err := exec.CommandContext(t.Context(), command, "--version").Output()
	if err != nil {
		t.Skip("node >= 22.18 not available")
	}
	match := regexp.MustCompile(`^v?(\d+)\.(\d+)`).FindStringSubmatch(strings.TrimSpace(string(output)))
	if match == nil {
		t.Skip("node >= 22.18 not available")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 22 || (major == 22 && minor < 18) {
		t.Skip("node >= 22.18 not available")
	}
	return command
}

// proofPythonCommandOrSkip returns a Python 3.11+ program, or skips when it is missing.
func proofPythonCommandOrSkip(t *testing.T) string {
	t.Helper()
	command := strings.TrimSpace(os.Getenv("FORGE_PYTHON_COMMAND"))
	if command == "" {
		command = strings.TrimSpace(os.Getenv("FORGE_TEST_PYTHON"))
	}
	if command == "" {
		command = "python3"
	}
	output, err := exec.CommandContext(t.Context(), command, "--version").Output()
	if err != nil {
		t.Skip("python >= 3.11 not available")
	}
	match := regexp.MustCompile(`Python (\d+)\.(\d+)`).FindStringSubmatch(string(output))
	if match == nil {
		t.Skip("python >= 3.11 not available")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 3 || (major == 3 && minor < 11) {
		t.Skip("python >= 3.11 not available")
	}
	return command
}

// newProofNodeRunner runs a proof the way the app does: with a few harmless variables and none of the user's shell.
func newProofNodeRunner(t *testing.T, nodeCommand string) types.NodeRunner {
	t.Helper()

	nodeConfig, err := config.LoadNodeConfig()
	if err != nil {
		t.Fatalf("could not load the node settings: %v", err)
	}
	return processadapters.NewCheckNodeRunner(nodeCommand, processadapters.NewProcessRunner(), time.Now, nodeConfig.CheckEnvironment)
}

// execNodeRunner runs the product process with the request's program and arguments.
type execNodeRunner struct{ nodeCommand string }

func (execNodeRunner) CheckVersion(context.Context) (string, error) { return "v22.18.0", nil }
func (runner execNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	command := request.Program
	if command == "" {
		command = runner.nodeCommand
		if command == "" {
			command = "node"
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	commandContext := exec.CommandContext(runCtx, command, request.Arguments...)
	commandContext.Dir = request.Directory
	output, err := commandContext.Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return types.NodeRunResult{ExitCode: exitErr.ExitCode(), Stdout: output, Stderr: exitErr.Stderr}, nil
	}
	if err != nil {
		return types.NodeRunResult{}, err
	}
	return types.NodeRunResult{ExitCode: 0, Stdout: output}, nil
}

type proofSpecFake struct {
	types.SpecService
	spec *designmodels.WorkflowSpec
}

func (fake *proofSpecFake) GetSpec(string) (*designmodels.WorkflowSpec, error) { return fake.spec, nil }

func (fake *proofSpecFake) SpecHash(*designmodels.WorkflowSpec) (string, error) {
	return strings.Repeat("a", 64), nil
}

type proofIntentFake struct {
	types.IntentService
	intent *intakemodels.IntentContract
}

func (fake *proofIntentFake) GetIntent() (*intakemodels.IntentContract, error) {
	return fake.intent, nil
}

func compileProofProduct(t *testing.T, framework string) string {
	t.Helper()
	return compileProofSpec(t, framework, proofDemoSpec())
}

func compileProofSpec(t *testing.T, framework string, spec *designmodels.WorkflowSpec) string {
	t.Helper()
	return compileProofSpecWithIntent(t, framework, spec, proofDemoIntent(framework))
}

func compileProofSpecWithIntent(t *testing.T, framework string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) string {
	t.Helper()
	project := t.TempDir()
	hash := func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("a", 64), nil }
	var target types.CompileTarget
	var err error
	outputFolder := project
	switch framework {
	case "typescript":
		target, err = typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, hash)
	case "agent-sdk":
		target, err = agentsdk.NewTarget(assets.AgentSDKTemplateFiles, hash)
		outputFolder = filepath.Join(project, "exports", framework)
	default:
		target, err = python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, hash)
		outputFolder = filepath.Join(project, "exports", framework)
	}
	if err != nil {
		t.Fatalf("target: %v", err)
	}
	if _, err := target.Compile(spec, intent, storage.NewLocalFileStore(outputFolder)); err != nil {
		t.Fatalf("compile %s demo: %v", framework, err)
	}
	return project
}

func runDemoProof(t *testing.T, framework string) *verifymodels.ProofSheet {
	t.Helper()
	project := compileProofProduct(t, framework)
	pythonProgram := ""
	nodeCommand := "node"
	if framework == "python" || framework == "crewai" || framework == "langgraph" {
		pythonProgram = proofPythonCommandOrSkip(t)
	} else {
		nodeCommand = proofNodeCommandOrSkip(t)
	}
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: proofDemoSpec()},
		IntentService: &proofIntentFake{intent: proofDemoIntent(framework)},
		NodeRunner:    newProofNodeRunner(t, nodeCommand),
	}, types.ProofSettings{ProjectDirectory: project, PythonProgram: pythonProgram}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("%s proof service: %v", framework, err)
	}
	return sheet
}

func TestDemoProofSheetsPassEveryRowExceptRealEmail(t *testing.T) {
	sheets := map[string]*verifymodels.ProofSheet{}
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			sheet := runDemoProof(t, framework)
			sheets[framework] = sheet
			data, err := json.MarshalIndent(sheet, "", "  ")
			if err != nil {
				t.Fatalf("marshal sheet: %v", err)
			}
			t.Logf("sheet:\n%s", data)
			if sheet.Framework != framework || sheet.FrameworkSteps != 0 {
				t.Errorf("expected framework %s and framework_steps 0, got %+v", framework, sheet)
			}
			if !strings.Contains(sheet.Header(), "framework_steps: 0") || !strings.Contains(sheet.Header(), "Product tested:") {
				t.Errorf("unexpected header %q", sheet.Header())
			}
			for _, row := range sheet.Rows {
				if row.ID == verifymodels.ProofRowRealEmail {
					if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "send one test") {
						t.Errorf("real email row must be not done and say send one test: %+v", row)
					}
					continue
				}
				if row.Status != verifymodels.ProofStatusPassed {
					t.Errorf("row %s (%s) should pass: %+v", row.ID, row.Label, row)
				}
			}
		})
	}
	nodeSheet, pythonSheet := sheets["typescript"], sheets["python"]
	if nodeSheet == nil || pythonSheet == nil {
		t.Fatal("expected both demo proof sheets")
	}
	if len(nodeSheet.Rows) != len(pythonSheet.Rows) {
		t.Fatalf("Node and Python sheets have different rows: %d and %d", len(nodeSheet.Rows), len(pythonSheet.Rows))
	}
	for index := range nodeSheet.Rows {
		nodeRow, pythonRow := nodeSheet.Rows[index], pythonSheet.Rows[index]
		if nodeRow.ID != pythonRow.ID || nodeRow.Status != pythonRow.Status || nodeRow.Detail != pythonRow.Detail {
			t.Errorf("row %d differs between Node %+v and Python %+v", index, nodeRow, pythonRow)
		}
	}
	if nodeSheet.FrameworkSteps != pythonSheet.FrameworkSteps {
		t.Errorf("framework_steps differs between Node %d and Python %d", nodeSheet.FrameworkSteps, pythonSheet.FrameworkSteps)
	}
}

// proofCrewAIInstalledOrSkip skips with the S06 wording when the real CrewAI package is missing.
func proofCrewAIInstalledOrSkip(t *testing.T, command string) {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), command, "-c", "import importlib.util; print(importlib.util.find_spec('crewai') is not None)").Output()
	if err != nil || strings.TrimSpace(string(output)) != "True" {
		t.Skip("not done: CrewAI is not installed")
	}
}

// T5 (S06-071, S06-101): the demo workflow passes every proof sheet row except the real email in CrewAI, and the
// proof proves the expected agent ran with tokens above 0. Without CrewAI installed the test is "not done", never
// passed.
func TestCrewAIDemoProofSheetPassesEveryRowExceptRealEmail(t *testing.T) {
	command := proofPythonCommandOrSkip(t)
	proofCrewAIInstalledOrSkip(t, command)
	t.Setenv("FORGE_PYTHON_COMMAND", command)

	sheet := runDemoProof(t, "crewai")

	if sheet.Framework != "crewai" || sheet.FrameworkSteps <= 0 {
		t.Errorf("expected CrewAI framework steps above 0, got %+v", sheet)
	}
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "send one test") {
				t.Errorf("real email row must be not done: %+v", row)
			}
			continue
		}
		if row.Status != verifymodels.ProofStatusPassed {
			t.Errorf("row %s (%s) should pass for CrewAI: %+v", row.ID, row.Label, row)
		}
	}
}

// proofLangGraphInstalledOrSkip skips with the S06 wording when the real LangGraph package is missing.
func proofLangGraphInstalledOrSkip(t *testing.T, command string) {
	t.Helper()
	output, err := exec.CommandContext(t.Context(), command, "-c", "import importlib.util; print(importlib.util.find_spec('langgraph') is not None)").Output()
	if err != nil || strings.TrimSpace(string(output)) != "True" {
		t.Skip("not done: LangGraph is not installed")
	}
}

// T4 (S06-071, S06-101): the demo workflow passes every proof sheet row except the real email in LangGraph, and the
// proof uses the real package to take the expected branch and continue after approval without rerunning steps.
func TestLangGraphDemoProofSheetPassesEveryRowExceptRealEmail(t *testing.T) {
	command := proofPythonCommandOrSkip(t)
	proofLangGraphInstalledOrSkip(t, command)
	t.Setenv("FORGE_PYTHON_COMMAND", command)

	sheet := runDemoProof(t, "langgraph")

	if sheet.Framework != "langgraph" || sheet.FrameworkSteps <= 0 {
		t.Errorf("expected LangGraph framework steps above 0, got %+v", sheet)
	}
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "send one test") {
				t.Errorf("real email row must be not done: %+v", row)
			}
			continue
		}
		if row.Status != verifymodels.ProofStatusPassed {
			t.Errorf("row %s (%s) should pass for LangGraph: %+v", row.ID, row.Label, row)
		}
	}
}

// preflightStubCase builds a real preflight/after-step proof case carrying top-level stub_outputs and stub_nodes.
func preflightStubCase(t *testing.T, spec *designmodels.WorkflowSpec, stubNodeIDs []string) map[string]any {
	t.Helper()
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	stubOutputs := map[string]any{}
	for _, node := range spec.Nodes {
		if node.Block != "" {
			if definition, found := catalogue.Definition(node.Block); found && len(definition.ExampleOut) > 0 {
				stubOutputs[node.ID] = definition.ExampleOut
				continue
			}
		}
		if node.Kind == designmodels.NodeKindCheck {
			stubOutputs[node.ID] = map[string]any{"passed": true, "failures": []any{}}
		}
		if node.Kind == designmodels.NodeKindBranch {
			successors := []string{}
			for _, edge := range spec.Edges {
				if edge[0] == node.ID {
					successors = append(successors, edge[1])
				}
			}
			stubOutputs[node.ID] = map[string]any{"passed": true, "take": successors}
		}
	}
	return map[string]any{
		"schema_version": 1, "id": "preflight-case", "sample_stubs": len(stubNodeIDs) == len(spec.Nodes),
		"stub_nodes": stubNodeIDs, "stub_outputs": stubOutputs,
		"now": "2027-01-04T09:00:00Z",
		"answers": map[string]any{
			"models": map[string]any{"*": []any{map[string]any{"returns": map[string]any{"text": "Summary of " + simulate.ProofSampleNewsTitle}}}},
			"feeds":  map[string]any{"*": map[string]any{"status": 200, "headers": map[string]any{}, "body": `<rss><channel><item><title>` + simulate.ProofSampleNewsTitle + `</title><link>https://example.com/news/1</link></item></channel></rss>`}},
		},
		"expect": map[string]any{"status": "succeeded"},
	}
}

// runProductProofCase writes the case and runs the real Node or Python product --proof mode.
func runProductProofCase(t *testing.T, framework, project string, caseDocument map[string]any) (map[string]any, int, string) {
	t.Helper()
	casePath := filepath.Join(t.TempDir(), "case.json")
	encoded, err := json.Marshal(caseDocument)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(casePath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	var command string
	var arguments []string
	var directory string
	switch framework {
	case "typescript":
		command = proofNodeCommandOrSkip(t)
		arguments = []string{"src/main.ts", "--proof", casePath}
		directory = project
	case "agent-sdk":
		command = proofNodeCommandOrSkip(t)
		arguments = []string{"src/main.ts", "--proof", casePath}
		directory = filepath.Join(project, "exports", "agent-sdk")
	default:
		command = proofPythonCommandOrSkip(t)
		arguments = []string{"main.py", "--proof", casePath}
		directory = filepath.Join(project, "exports", framework)
	}
	run := exec.CommandContext(t.Context(), command, arguments...)
	run.Dir = directory
	output, runError := run.CombinedOutput()
	exitCode := 0
	var exitErr *exec.ExitError
	if errors.As(runError, &exitErr) {
		exitCode = exitErr.ExitCode()
	} else if runError != nil {
		t.Fatalf("could not run %s proof: %v\n%s", framework, runError, output)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	var parsed map[string]any
	for index := len(lines) - 1; index >= 0; index-- {
		if strings.HasPrefix(strings.TrimSpace(lines[index]), "{") {
			_ = json.Unmarshal([]byte(lines[index]), &parsed)
			break
		}
	}
	if parsed == nil {
		t.Fatalf("%s proof printed no JSON line:\n%s", framework, output)
	}
	return parsed, exitCode, string(output)
}

// Blocker: Node and Python products read the top-level stub_outputs and pass a real demo preflight and after-step run.
func TestRealDemoPreflightAndAfterStepUseTopLevelStubOutputs(t *testing.T) {
	spec := proofDemoSpec()
	allIDs := []string{}
	for _, node := range spec.Nodes {
		allIDs = append(allIDs, node.ID)
	}
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework+"/preflight", func(t *testing.T) {
			project := compileProofSpec(t, framework, spec)
			line, exitCode, output := runProductProofCase(t, framework, project, preflightStubCase(t, spec, allIDs))
			if exitCode != 0 || line["status"] != "succeeded" {
				t.Fatalf("expected real preflight to pass, got exit %d line %v\n%s", exitCode, line, output)
			}
		})
		t.Run(framework+"/after-step", func(t *testing.T) {
			project := compileProofSpec(t, framework, spec)
			remaining := []string{}
			for _, node := range spec.Nodes {
				if node.ID != "fetch_news" && node.ID != "start" {
					remaining = append(remaining, node.ID)
				}
			}
			line, exitCode, output := runProductProofCase(t, framework, project, preflightStubCase(t, spec, remaining))
			if exitCode != 0 || line["status"] != "succeeded" {
				t.Fatalf("expected real after-step run with fetch_news real to pass, got exit %d line %v\n%s", exitCode, line, output)
			}
		})
	}
}

// S06-088: a real demo whose fetch_news binding is broken fails the preflight with fetch_news named.
func TestRealDemoPreflightFailureNamesFetchNews(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			spec := proofDemoSpec()
			for index := range spec.Nodes {
				if spec.Nodes[index].ID == "fetch_news" {
					spec.Nodes[index].In = map[string]string{"url": "start.out.missing"}
				}
			}
			project := compileProofSpec(t, framework, spec)
			allIDs := []string{}
			for _, node := range spec.Nodes {
				allIDs = append(allIDs, node.ID)
			}
			line, exitCode, output := runProductProofCase(t, framework, project, preflightStubCase(t, spec, allIDs))
			if exitCode == 0 || line["status"] != "failed" || line["failed_node"] != "fetch_news" {
				t.Fatalf("expected real preflight to fail at fetch_news, got exit %d line %v\n%s", exitCode, line, output)
			}
		})
	}
}

// F10: the generated TypeScript product typechecks with strict tsc --noEmit (when the tsc binary is installed).
func TestTypeScriptDemoProductTypechecks(t *testing.T) {
	tsc := filepath.Join("..", "..", "..", "..", "sidecars", "typescript", "node_modules", ".bin", "tsc")
	if _, err := os.Stat(tsc); err != nil {
		t.Skip("tsc not installed in sidecars/typescript")
	}
	project := compileProofSpec(t, "typescript", proofDemoSpec())
	typeRoots, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "sidecars", "typescript", "node_modules", "@types"))
	if err != nil {
		t.Fatal(err)
	}
	run := exec.CommandContext(t.Context(), tsc, "--noEmit", "--target", "esnext", "--module", "nodenext", "--strict",
		"--rewriteRelativeImportExtensions", "--erasableSyntaxOnly", "--verbatimModuleSyntax",
		"--typeRoots", typeRoots, "--types", "node", filepath.Join(project, "src", "main.ts"))
	output, runError := run.CombinedOutput()
	if runError != nil {
		t.Fatalf("the TypeScript demo product did not typecheck: %v\n%s", runError, output)
	}
}
