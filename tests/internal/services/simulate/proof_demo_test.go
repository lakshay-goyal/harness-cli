package simulate_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/compile-target/python"
	"harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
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
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "cli", "message": "Send the news email?"}, In: map[string]string{"text": "write_summary.out.text"}},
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

// execNodeRunner runs the product process with the request's program and arguments.
type execNodeRunner struct{}

func (execNodeRunner) CheckVersion(context.Context) (string, error) { return "v22.18.0", nil }
func (execNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	command := request.Program
	if command == "" {
		command = "node"
	}
	runCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	commandContext := exec.CommandContext(runCtx, command, request.Arguments...)
	commandContext.Dir = request.Directory
	output, err := commandContext.Output()
	if exitErr, ok := err.(*exec.ExitError); ok {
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

type proofIntentFake struct {
	types.IntentService
	intent *intakemodels.IntentContract
}

func (fake *proofIntentFake) GetIntent() (*intakemodels.IntentContract, error) {
	return fake.intent, nil
}

func compileProofProduct(t *testing.T, framework string) string {
	t.Helper()
	project := t.TempDir()
	spec := proofDemoSpec()
	intent := proofDemoIntent(framework)
	hash := func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("a", 64), nil }
	var target types.CompileTarget
	var err error
	outputFolder := project
	if framework == "typescript" {
		target, err = typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, hash)
	} else {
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
	if framework == "python" {
		pythonProgram = os.Getenv("FORGE_TEST_PYTHON")
		if pythonProgram == "" {
			pythonProgram = "python3"
		}
	}
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: proofDemoSpec()},
		IntentService: &proofIntentFake{intent: proofDemoIntent(framework)},
		NodeRunner:    execNodeRunner{},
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
			data, _ := json.MarshalIndent(sheet, "", "  ")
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
