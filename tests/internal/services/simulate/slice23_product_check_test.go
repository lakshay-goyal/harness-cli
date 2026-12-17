package simulate_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/definitions"
	python "harness_cli/compile-target/python"
	typeScript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

const slice23SpecHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

func slice23TemplateSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()
	catalogue, err := definitions.DefaultTemplateCatalogue()
	if err != nil {
		t.Fatalf("template catalogue: %v", err)
	}
	template, found := catalogue.Template("feed-digest-email")
	if !found {
		t.Fatal("feed-digest-email template is missing")
	}
	return template.Spec
}

// compileSlice23Product compiles the feed-digest-email template for one framework into project.
func compileSlice23Product(t *testing.T, project string, framework string) {
	t.Helper()
	spec := slice23TemplateSpec(t)
	intent := proofDemoIntent(framework)
	hash := func(*designmodels.WorkflowSpec) (string, error) { return slice23SpecHash, nil }
	var compileErr error
	switch framework {
	case "typescript":
		realTarget, err := typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, hash)
		if err != nil {
			t.Fatal(err)
		}
		_, compileErr = realTarget.Compile(spec, intent, storage.NewLocalFileStore(project))
	case "agent-sdk":
		realTarget, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, hash)
		if err != nil {
			t.Fatal(err)
		}
		_, compileErr = realTarget.Compile(spec, intent, storage.NewLocalFileStore(filepath.Join(project, "exports", "agent-sdk")))
	default:
		realTarget, err := python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, hash)
		if err != nil {
			t.Fatal(err)
		}
		_, compileErr = realTarget.Compile(spec, intent, storage.NewLocalFileStore(filepath.Join(project, "exports", framework)))
	}
	if compileErr != nil {
		t.Fatalf("compile %s template product: %v", framework, compileErr)
	}
}

// slice23FakeNodeRunner answers process runs with a fixed result/error and records requests.
type slice23FakeNodeRunner struct {
	result   types.NodeRunResult
	err      error
	requests []types.NodeRunRequest
}

func newSlice23FakeRunner(stdout string) *slice23FakeNodeRunner {
	return &slice23FakeNodeRunner{result: types.NodeRunResult{ExitCode: 0, Stdout: []byte(stdout + "\n")}}
}

func (runner *slice23FakeNodeRunner) Run(ctx context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	return runner.result, runner.err
}

func (runner *slice23FakeNodeRunner) CheckVersion(context.Context) (string, error) {
	return "v22.18.0", nil
}

func slice23CheckLine(framework string, available bool, version string) string {
	availableText := "false"
	if available {
		availableText = "true"
	}
	return fmt.Sprintf(`{"check":"ok","framework":%q,"nodes":8,"spec_hash":%q,"framework_available":%s,"framework_version":%q}`, framework, slice23SpecHash, availableText, version)
}

func slice23NodeCheckLine(framework string, available *bool) string {
	if framework == "" {
		framework = "typescript"
	}
	availableText := "true"
	if available != nil {
		availableText = fmt.Sprintf("%t", *available)
	}
	return fmt.Sprintf(`{"ok":true,"nodes":8,"spec_hash":%q,"framework":%q,"framework_available":%s}`, slice23SpecHash, framework, availableText)
}

// T3: three check levels run for TypeScript and Python with the real products and stand-in proof runner.
func TestProductCheckThreeLevelsPassForTypeScriptAndPython(t *testing.T) {
	spec := slice23TemplateSpec(t)
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			project := t.TempDir()
			compileSlice23Product(t, project, framework)
			programFolder := "."
			pythonProgram := ""
			nodeCommand := proofNodeCommandOrSkip(t)
			if framework == "python" {
				programFolder = "exports/python"
				pythonProgram = proofPythonCommandOrSkip(t)
			}
			request := simulate.ProductCheckRequest{
				Framework: framework, Store: storage.NewLocalFileStore(project), Folder: programFolder,
				Spec: spec, SpecHash: slice23SpecHash,
				NodeRunner: execNodeRunner{nodeCommand: nodeCommand}, ProjectDirectory: project,
				PythonProgram: pythonProgram, Intent: proofDemoIntent(framework), Timeout: 2 * time.Minute,
			}
			report, err := simulate.CheckProduct(context.Background(), request)
			if err != nil {
				t.Fatalf("CheckProduct: %v", err)
			}
			if len(report.Levels) != 3 || !report.Passed() {
				t.Fatalf("expected three passed levels, got %+v (passed=%v)", report.Levels, report.Passed())
			}
			for _, level := range report.Levels {
				if level.Status != simulate.ProductCheckPassed || strings.HasPrefix(level.Detail, "not checked") {
					t.Errorf("level %d must be passed, got %+v", level.Level, level)
				}
			}
			if report.Proof == nil || report.Proof.Framework != framework {
				t.Fatalf("expected a proof sheet for %s, got %+v", framework, report.Proof)
			}
			for _, row := range report.Proof.Rows {
				if row.ID == verifymodels.ProofRowRealEmail {
					if row.Status != verifymodels.ProofStatusNotDone {
						t.Errorf("real email row must stay not done: %+v", row)
					}
					continue
				}
				if row.Status != verifymodels.ProofStatusPassed {
					t.Errorf("proof row %s should pass: %+v", row.ID, row)
				}
			}
			// The repeat run is how the fake connector records sends: the first run sends, the second sends nothing.
			if report.Proof.FrameworkSteps < 0 {
				t.Errorf("framework steps must not be negative")
			}
		})
	}
}

// T3: framework_available:false is not checked, never passed; CrewAI/LangGraph without their package become
// not checked and the unavailable error is not a failure.
func TestProductCheckUnavailableIsNotCheckedNeverPassed(t *testing.T) {
	spec := slice23TemplateSpec(t)
	cases := []struct {
		framework string
		line      string
		detail    string
	}{
		{"python", slice23CheckLine("python", false, ""), "not checked:"},
		{"crewai", slice23CheckLine("crewai", false, ""), "not checked:"},
		{"langgraph", slice23CheckLine("langgraph", false, ""), "not checked:"},
		{"crewai", slice23CheckLine("crewai", true, "1.15.51"), "pinned"},
		{"typescript", slice23NodeCheckLine("typescript", boolPointer(false)), "not checked:"},
	}
	for _, testCase := range cases {
		t.Run(testCase.framework+"/"+testCase.line, func(t *testing.T) {
			project := t.TempDir()
			compileSlice23Product(t, project, testCase.framework)
			folder := "."
			if testCase.framework != "typescript" {
				folder = "exports/" + testCase.framework
			}
			runner := newSlice23FakeRunner(testCase.line)
			report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
				Framework: testCase.framework, Store: storage.NewLocalFileStore(project), Folder: folder,
				Spec: spec, SpecHash: slice23SpecHash, NodeRunner: runner, ProjectDirectory: project,
				PythonProgram: "python3", Intent: proofDemoIntent(testCase.framework), Timeout: time.Minute,
			})
			if err != nil {
				t.Fatalf("CheckProduct: %v", err)
			}
			level := report.Level(report.Levels[1].Level)
			if level.Level != 2 || level.Status != simulate.ProductCheckNotChecked || !strings.HasPrefix(level.Detail, "not checked:") {
				t.Errorf("level 2 must be not checked with a reason, got %+v", level)
			}
			if !strings.Contains(level.Detail, testCase.detail) {
				t.Errorf("level 2 detail = %q, want it to contain %q", level.Detail, testCase.detail)
			}
			if report.Passed() || level.Status == simulate.ProductCheckPassed {
				t.Errorf("an unavailable check level must never pass: %+v", report)
			}
			if len(runner.requests) != 1 {
				t.Errorf("expected one --check request, got %d", len(runner.requests))
			}
		})
	}
	// Agent SDK with its package absent is not checked.
	project := t.TempDir()
	compileSlice23Product(t, project, "agent-sdk")
	runner := newSlice23FakeRunner(slice23NodeCheckLine("agent-sdk", boolPointer(true)))
	report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: "agent-sdk", Store: storage.NewLocalFileStore(project), Folder: "exports/agent-sdk",
		Spec: spec, SpecHash: slice23SpecHash, NodeRunner: runner, ProjectDirectory: project,
		Intent: proofDemoIntent("agent-sdk"), Timeout: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if level := report.Levels[1]; level.Status != simulate.ProductCheckNotChecked || !strings.HasPrefix(level.Detail, "not checked:") {
		t.Errorf("Agent SDK without its package must be not checked, got %+v", level)
	}
	if report.Passed() {
		t.Error("Agent SDK report without its package must not pass")
	}
	// The typed unavailable error says not checked and is not a failure exit.
	unavailable := builderrors.NewErrProductCheckUnavailable("CrewAI is not installed")
	var typed *builderrors.ErrProductCheckUnavailable
	if !errors.As(unavailable, &typed) || typed.ErrorCode() != "product_check_unavailable" {
		t.Errorf("expected ErrProductCheckUnavailable, got %v", unavailable)
	}
	if !strings.HasPrefix(unavailable.Error(), "not checked: ") {
		t.Errorf("unavailable error text = %q, want not checked prefix", unavailable.Error())
	}
	if sharederrors.ExitCodeFor(unavailable) == sharederrors.ExitCodeCheckFailed || sharederrors.ExitCodeFor(unavailable) != sharederrors.ExitCodeSuccess {
		t.Errorf("unavailable check must not be a failure, exit=%d", sharederrors.ExitCodeFor(unavailable))
	}
	if err := report.UnavailableError(); err == nil || !errors.As(err, &typed) {
		t.Errorf("expected report.UnavailableError to return ErrProductCheckUnavailable, got %v", err)
	}
}

func boolPointer(value bool) *bool { return &value }

// T3: level 1 catches wrong framework detection, secrets and bad settings/bindings.
func TestProductCheckLevel1RulesSecretsAndFrameworkDetector(t *testing.T) {
	spec := slice23TemplateSpec(t)
	t.Run("wrong framework", func(t *testing.T) {
		project := t.TempDir()
		compileSlice23Product(t, project, "typescript")
		runner := newSlice23FakeRunner(slice23NodeCheckLine("typescript", nil))
		report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
			Framework: "python", Store: storage.NewLocalFileStore(project), Folder: "exports/python",
			Spec: spec, SpecHash: slice23SpecHash, NodeRunner: runner, ProjectDirectory: project,
			PythonProgram: "python3", Intent: proofDemoIntent("python"), Timeout: time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		if report.Levels[0].Status != simulate.ProductCheckFailed || !strings.Contains(strings.ToLower(report.Levels[0].Detail), "framework detector") {
			t.Errorf("level 1 must fail on the framework detector, got %+v", report.Levels[0])
		}
	})
	t.Run("secret in product", func(t *testing.T) {
		project := t.TempDir()
		compileSlice23Product(t, project, "typescript")
		secret := "sk-ant-" + strings.Repeat("a", 30)
		if err := os.WriteFile(filepath.Join(project, "SETUP.md"), []byte("token "+secret+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
			Framework: "typescript", Store: storage.NewLocalFileStore(project), Folder: ".",
			Spec: spec, SpecHash: slice23SpecHash, NodeRunner: newSlice23FakeRunner(slice23NodeCheckLine("typescript", nil)),
			ProjectDirectory: project, Intent: proofDemoIntent("typescript"), Timeout: time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		if report.Levels[0].Status != simulate.ProductCheckFailed || !strings.Contains(strings.ToLower(report.Levels[0].Detail), "secret") {
			t.Errorf("level 1 must fail on a secret value, got %+v", report.Levels[0])
		}
	})
	t.Run("bad settings and binding", func(t *testing.T) {
		project := t.TempDir()
		compileSlice23Product(t, project, "typescript")
		broken := *spec
		broken.Nodes = append([]designmodels.SpecNode{}, spec.Nodes...)
		for index := range broken.Nodes {
			if broken.Nodes[index].ID == "send_email" {
				broken.Nodes[index].Settings = map[string]any{"to": "owner@example.com", "subject": "News", "body": "{{ ghost.out.text }}"}
			}
		}
		report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
			Framework: "typescript", Store: storage.NewLocalFileStore(project), Folder: ".",
			Spec: &broken, SpecHash: slice23SpecHash, NodeRunner: newSlice23FakeRunner(slice23NodeCheckLine("typescript", nil)),
			ProjectDirectory: project, Intent: proofDemoIntent("typescript"), Timeout: time.Minute,
		})
		if err != nil {
			t.Fatal(err)
		}
		if report.Levels[0].Status != simulate.ProductCheckFailed || !strings.Contains(strings.ToLower(report.Levels[0].Detail), "binding") {
			t.Errorf("level 1 must fail on a bad binding, got %+v", report.Levels[0])
		}
	})
}

// T3: n8n checks the temporary import and the test copy through CheckN8nProduct and says not checked when the
// pinned container is unavailable.
func TestProductCheckN8nImportTestCopyAndUnavailable(t *testing.T) {
	store := compileN8nSlice19Product(t)
	unavailable := &fakeN8nContainer{available: false, unavailableReason: "the pinned n8n image n8nio/n8n:2.50.14 is not available locally"}
	report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: "n8n", Store: store, Folder: "exports/n8n", Spec: proofDemoSpec(), SpecHash: n8nSlice19TestHash,
		N8nContainer: unavailable,
	})
	if err != nil {
		t.Fatalf("unavailable n8n container is not checked, not an error: %v", err)
	}
	if report.Levels[0].Status != simulate.ProductCheckPassed {
		t.Errorf("level 1 rules should pass, got %+v", report.Levels[0])
	}
	for _, level := range report.Levels[1:] {
		if level.Status != simulate.ProductCheckNotChecked || !strings.HasPrefix(level.Detail, "not checked:") {
			t.Errorf("level %d should be not checked, got %+v", level.Level, level)
		}
	}
	if report.Passed() {
		t.Error("an n8n report with unavailable container must not pass")
	}
	good := &fakeN8nContainer{available: true, executeExitCodes: []int{0, 0}}
	report, err = simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: "n8n", Store: store, Folder: "exports/n8n", Spec: proofDemoSpec(), SpecHash: n8nSlice19TestHash,
		N8nContainer: good,
	})
	if err != nil || !report.Passed() || len(good.imported) != 1 || len(good.executed) < 2 {
		t.Errorf("expected n8n import and test copy to pass, got report %+v err %v imports %d", report, err, len(good.imported))
	}
	bad := &fakeN8nContainer{available: true, importExitCode: 1, importStderr: "bad workflow"}
	report, err = simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: "n8n", Store: store, Folder: "exports/n8n", Spec: proofDemoSpec(), SpecHash: n8nSlice19TestHash,
		N8nContainer: bad,
	})
	var importFailure *builderrors.ErrN8nImportFailed
	if !errors.As(err, &importFailure) {
		t.Fatalf("expected ErrN8nImportFailed, got %v", err)
	}
	if report.Levels[1].Status != simulate.ProductCheckFailed || report.Levels[2].Status != simulate.ProductCheckNotChecked {
		t.Errorf("expected import failed and test copy not checked, got %+v", report.Levels)
	}
}

// standInHitCounts records how many requests the local stand-in server answered per endpoint.
type standInHitCounts struct {
	feed      atomic.Int32
	model     atomic.Int32
	connector atomic.Int32
}

type standInHitsSnapshot struct {
	feed      int32
	model     int32
	connector int32
}

func (counts *standInHitCounts) snapshot() standInHitsSnapshot {
	return standInHitsSnapshot{feed: counts.feed.Load(), model: counts.model.Load(), connector: counts.connector.Load()}
}

func newStandInServer(t *testing.T, counts *standInHitCounts) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/feed":
			counts.feed.Add(1)
			writer.Header().Set("content-type", "application/json")
			fmt.Fprint(writer, `{"status":200,"headers":{"content-type":"application/rss+xml"},"body":"<rss version=\"2.0\"><channel><item><title>Stand-in news</title><link>https://example.com/news/1</link></item></channel></rss>"}`)
		case request.URL.Path == "/model":
			counts.model.Add(1)
			writer.Header().Set("content-type", "application/json")
			fmt.Fprint(writer, `{"text":"Stand-in summary","json":{"text":"Stand-in summary"}}`)
		case strings.HasPrefix(request.URL.Path, "/connector/"):
			counts.connector.Add(1)
			writer.Header().Set("content-type", "application/json")
			fmt.Fprint(writer, `{"returns":{"message_id":"m-1","sent":true}}`)
		default:
			http.NotFound(writer, request)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

// assertStandInProofHits checks the first-run send, second-run silence and per-endpoint stand-in hits of one repeat
// proof. The template's only connector use is email.send, which proof mode records in sends through the effect gate
// without calling the connector endpoint; model answers come from /model except for the Agent SDK, whose real SDK
// talks to its own local Messages stand-in.
func assertStandInProofHits(t *testing.T, framework string, line map[string]any, before, after standInHitsSnapshot, expectModel bool) {
	t.Helper()
	runs, _ := line["runs"].([]any)
	if len(runs) != 2 {
		t.Fatalf("%s: expected two proof runs, got %d in %v", framework, len(runs), line)
	}
	firstSends, _ := runs[0].(map[string]any)["sends"].([]any)
	secondSends, _ := runs[1].(map[string]any)["sends"].([]any)
	if len(firstSends) == 0 {
		t.Errorf("%s: first run should record the email send through the stand-in recording; got %v", framework, runs[0])
	}
	if len(secondSends) != 0 {
		t.Errorf("%s: second run with the same news must send nothing, got %v", framework, secondSends)
	}
	if after.feed-before.feed < 2 {
		t.Errorf("%s: expected both proof runs to read /feed from the stand-in server, got %d hits", framework, after.feed-before.feed)
	}
	if expectModel && after.model-before.model < 1 {
		t.Errorf("%s: expected the first proof run to call the stand-in /model endpoint, got %d hits", framework, after.model-before.model)
	}
	if after.connector-before.connector != 0 {
		t.Errorf("%s: proof email.send must be captured by the effect gate, not sent to /connector, got %d hits", framework, after.connector-before.connector)
	}
}

// T3/F04R: the real product proof runs against a local stand-in feed/model server and records sends; hits and sends
// are asserted and the second run with the same news sends nothing. CrewAI/LangGraph/Agent SDK run when their real
// package is installed and skip only when it is absent; n8n has no product --proof runner and says so.
func TestLocalStandInServerAndFakeConnectorRecordSends(t *testing.T) {
	counts := &standInHitCounts{}
	server := newStandInServer(t, counts)
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			before := counts.snapshot()
			project := t.TempDir()
			compileSlice23Product(t, project, framework)
			caseDocument := map[string]any{
				"schema_version": 1, "id": "proof-repeat-run", "nodes_total": len(slice23TemplateSpec(t).Nodes),
				"stand_in_server": server.URL,
				"runs": []any{
					map[string]any{"run_id": "run-20270104T090000-000001", "now": "2027-01-04T09:00:00Z"},
					map[string]any{"run_id": "run-20270104T100000-000002", "now": "2027-01-04T10:00:00Z"},
				},
				"answers": map[string]any{"approval": "approved"},
			}
			line, exitCode, output := runProductProofCase(t, framework, project, caseDocument)
			if exitCode != 0 {
				t.Fatalf("stand-in proof exit = %d\n%s", exitCode, output)
			}
			assertStandInProofHits(t, framework, line, before, counts.snapshot(), true)
		})
	}
	for _, testCase := range []struct {
		framework string
		module    string
	}{
		{"crewai", "crewai"}, {"langgraph", "langgraph"},
	} {
		t.Run(testCase.framework, func(t *testing.T) {
			pythonProgram := proofPythonCommandOrSkip(t)
			findOutput, err := exec.CommandContext(t.Context(), pythonProgram, "-c", "import importlib.util; print(importlib.util.find_spec('"+testCase.module+"') is not None)").Output()
			if err != nil || strings.TrimSpace(string(findOutput)) != "True" {
				t.Skip("not checked: " + testCase.framework + " is not installed")
			}
			before := counts.snapshot()
			project := t.TempDir()
			compileSlice23Product(t, project, testCase.framework)
			caseDocument := map[string]any{
				"schema_version": 1, "id": "proof-repeat-run", "nodes_total": len(slice23TemplateSpec(t).Nodes),
				"stand_in_server": server.URL,
				"runs": []any{
					map[string]any{"run_id": "run-20270104T090000-000001", "now": "2027-01-04T09:00:00Z"},
					map[string]any{"run_id": "run-20270104T100000-000002", "now": "2027-01-04T10:00:00Z"},
				},
				"answers": map[string]any{"approval": "approved"},
			}
			line, exitCode, output := runProductProofCase(t, testCase.framework, project, caseDocument)
			if exitCode != 0 {
				t.Fatalf("stand-in proof exit = %d\n%s", exitCode, output)
			}
			assertStandInProofHits(t, testCase.framework, line, before, counts.snapshot(), true)
		})
	}
	t.Run("agent-sdk", func(t *testing.T) {
		realModules := realAgentSDKNodeModulesOrSkip(t)
		before := counts.snapshot()
		project := t.TempDir()
		compileSlice23Product(t, project, "agent-sdk")
		if err := os.Symlink(realModules, filepath.Join(project, "exports", "agent-sdk", "node_modules")); err != nil {
			t.Fatal(err)
		}
		caseDocument := map[string]any{
			"schema_version": 1, "id": "proof-repeat-run", "nodes_total": len(slice23TemplateSpec(t).Nodes),
			"stand_in_server": server.URL,
			"runs": []any{
				map[string]any{"run_id": "run-20270104T090000-000001", "now": "2027-01-04T09:00:00Z"},
				map[string]any{"run_id": "run-20270104T100000-000002", "now": "2027-01-04T10:00:00Z"},
			},
			"answers": map[string]any{
				"approval": "approved",
				"models":   map[string]any{"*": []any{map[string]any{"returns": map[string]any{"text": "Stand-in summary", "json": map[string]any{"text": "Stand-in summary"}}}}},
			},
		}
		line, exitCode, output := runProductProofCase(t, "agent-sdk", project, caseDocument)
		if exitCode != 0 {
			t.Fatalf("stand-in proof exit = %d\n%s", exitCode, output)
		}
		assertStandInProofHits(t, "agent-sdk", line, before, counts.snapshot(), false)
	})
	t.Run("n8n", func(t *testing.T) {
		t.Skip("not checked: n8n has no product --proof runner; its import, test copy and repeat run are checked in the pinned container by n8n_proof_check_test")
	})
}

// T3: real package checks run when the package is installed; otherwise they are not checked (skip), never passed.
func TestProductCheckRealFrameworkPackagesOrNotChecked(t *testing.T) {
	spec := slice23TemplateSpec(t)
	for _, testCase := range []struct {
		framework string
		module    string
	}{
		{"crewai", "crewai"},
		{"langgraph", "langgraph"},
	} {
		t.Run(testCase.framework, func(t *testing.T) {
			pythonProgram := proofPythonCommandOrSkip(t)
			findOutput, err := exec.CommandContext(t.Context(), pythonProgram, "-c", "import importlib.util; print(importlib.util.find_spec('"+testCase.module+"') is not None)").Output()
			if err != nil || strings.TrimSpace(string(findOutput)) != "True" {
				t.Skip("not checked: " + testCase.framework + " is not installed")
			}
			project := t.TempDir()
			compileSlice23Product(t, project, testCase.framework)
			report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
				Framework: testCase.framework, Store: storage.NewLocalFileStore(project),
				Folder: "exports/" + testCase.framework, Spec: spec, SpecHash: slice23SpecHash,
				NodeRunner: execNodeRunner{nodeCommand: proofNodeCommandOrSkip(t)}, ProjectDirectory: project,
				PythonProgram: pythonProgram, Intent: proofDemoIntent(testCase.framework), Timeout: 2 * time.Minute,
			})
			if err != nil {
				t.Fatalf("CheckProduct: %v", err)
			}
			if !report.Passed() {
				t.Fatalf("expected all levels passed with the real %s package, got %+v", testCase.framework, report.Levels)
			}
			if report.Proof == nil || report.Proof.FrameworkSteps <= 0 {
				t.Errorf("real package must run framework steps, got %+v", report.Proof)
			}
		})
	}
	t.Run("agent-sdk", func(t *testing.T) {
		nodeCommand := proofNodeCommandOrSkip(t)
		realModules := realAgentSDKNodeModulesOrSkip(t)
		project := t.TempDir()
		compileSlice23Product(t, project, "agent-sdk")
		if err := os.Symlink(realModules, filepath.Join(project, "exports", "agent-sdk", "node_modules")); err != nil {
			t.Fatal(err)
		}
		report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
			Framework: "agent-sdk", Store: storage.NewLocalFileStore(project), Folder: "exports/agent-sdk",
			Spec: spec, SpecHash: slice23SpecHash, NodeRunner: execNodeRunner{nodeCommand: nodeCommand},
			ProjectDirectory: project, Intent: proofDemoIntent("agent-sdk"), Timeout: 2 * time.Minute,
		})
		if err != nil {
			t.Fatalf("CheckProduct: %v", err)
		}
		if !report.Passed() || report.Proof == nil || report.Proof.FrameworkSteps <= 0 {
			t.Fatalf("expected real Agent SDK package to pass and run steps, got %+v", report)
		}
	})
}
