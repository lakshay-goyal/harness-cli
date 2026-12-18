package simulate_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// slice23DispatchRunner answers each process request through handle and records all requests.
type slice23DispatchRunner struct {
	requests []types.NodeRunRequest
	handle   func(types.NodeRunRequest) (types.NodeRunResult, error)
}

func (runner *slice23DispatchRunner) Run(_ context.Context, request types.NodeRunRequest) (types.NodeRunResult, error) {
	runner.requests = append(runner.requests, request)
	return runner.handle(request)
}

func (runner *slice23DispatchRunner) CheckVersion(context.Context) (string, error) {
	return "v22.18.0", nil
}

func slice23RequestFor(t *testing.T, framework, project, folder string) simulate.ProductCheckRequest {
	t.Helper()
	return simulate.ProductCheckRequest{
		Framework: framework, Store: storage.NewLocalFileStore(project), Folder: folder,
		Spec: slice23TemplateSpecForFix(t), SpecHash: slice23SpecHash,
		NodeRunner:       newSlice23FakeRunner(slice23NodeCheckLine(framework, boolPointer(true))),
		ProjectDirectory: project, Intent: proofDemoIntent(framework), Timeout: time.Minute,
	}
}

// slice23TemplateSpecForFix is the embedded feed template spec; each call returns a fresh pointer.
func slice23TemplateSpecForFix(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()
	return slice23TemplateSpec(t)
}

// F06: level 2 requires a complete check line: framework, nodes, spec hash and framework_available per framework
// contract; incomplete or stale lines fail and never pass.
func TestFixF06Level2RequiresCompleteCheckLine(t *testing.T) {
	goodTS := fmt.Sprintf(`{"ok":true,"nodes":8,"spec_hash":%q,"framework":"typescript","framework_available":true}`, slice23SpecHash)
	goodPython := slice23CheckLine("python", true, "")
	testCases := []struct {
		name      string
		framework string
		line      string
	}{
		{"typescript ok only", "typescript", `{"ok":true}`},
		{"typescript missing hash", "typescript", `{"ok":true,"nodes":8,"framework":"typescript","framework_available":true}`},
		{"typescript wrong nodes", "typescript", fmt.Sprintf(`{"ok":true,"nodes":7,"spec_hash":%q,"framework":"typescript","framework_available":true}`, slice23SpecHash)},
		{"typescript stale hash", "typescript", fmt.Sprintf(`{"ok":true,"nodes":8,"spec_hash":%q,"framework":"typescript","framework_available":true}`, strings.Repeat("b", 64))},
		{"typescript missing framework", "typescript", fmt.Sprintf(`{"ok":true,"nodes":8,"spec_hash":%q,"framework_available":true}`, slice23SpecHash)},
		{"typescript missing framework_available", "typescript", fmt.Sprintf(`{"ok":true,"nodes":8,"spec_hash":%q,"framework":"typescript"}`, slice23SpecHash)},
		{"agent-sdk ok only", "agent-sdk", `{"ok":true}`},
		{"python check only", "python", `{"check":"ok"}`},
		{"python missing framework", "python", fmt.Sprintf(`{"check":"ok","nodes":8,"spec_hash":%q,"framework_available":true}`, slice23SpecHash)},
		{"python wrong framework", "python", slice23CheckLine("crewai", true, "")},
		{"python missing nodes", "python", fmt.Sprintf(`{"check":"ok","framework":"python","spec_hash":%q,"framework_available":true}`, slice23SpecHash)},
		{"python wrong nodes", "python", fmt.Sprintf(`{"check":"ok","framework":"python","nodes":7,"spec_hash":%q,"framework_available":true}`, slice23SpecHash)},
		{"python missing hash", "python", `{"check":"ok","framework":"python","nodes":8,"framework_available":true}`},
		{"python stale hash", "python", fmt.Sprintf(`{"check":"ok","framework":"python","nodes":8,"spec_hash":%q,"framework_available":true}`, strings.Repeat("b", 64))},
		{"python missing framework_available", "python", fmt.Sprintf(`{"check":"ok","framework":"python","nodes":8,"spec_hash":%q}`, slice23SpecHash)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			project := t.TempDir()
			compileSlice23Product(t, project, testCase.framework)
			folder := "."
			if testCase.framework != "typescript" && testCase.framework != "agent-sdk" {
				folder = "exports/" + testCase.framework
			}
			request := slice23RequestFor(t, testCase.framework, project, folder)
			request.NodeRunner = newSlice23FakeRunner(testCase.line)
			report, err := simulate.CheckProduct(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			level := report.Level(2)
			if level.Status != simulate.ProductCheckFailed {
				t.Errorf("%s: incomplete check line must fail level 2, got %+v", testCase.name, level)
			}
			if report.Passed() {
				t.Errorf("%s: report must never pass with a bad check line", testCase.name)
			}
		})
	}
	// The valid complete facets pass.
	for _, testCase := range []struct{ framework, line, folder string }{
		{"typescript", goodTS, "."},
		{"python", goodPython, "exports/python"},
	} {
		t.Run("valid "+testCase.framework, func(t *testing.T) {
			project := t.TempDir()
			compileSlice23Product(t, project, testCase.framework)
			request := slice23RequestFor(t, testCase.framework, project, testCase.folder)
			request.NodeRunner = newSlice23FakeRunner(testCase.line)
			request.SkipProof = true
			report, err := simulate.CheckProduct(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if level := report.Level(2); level.Status != simulate.ProductCheckPassed {
				t.Errorf("valid %s check line should pass level 2, got %+v", testCase.framework, level)
			}
		})
	}
}

// F02: an omitted PythonProgram defaults to python3 in level 3 too, never an empty program that runs node on main.py.
func TestFixF02OmittedPythonProgramDefaultsToPython3InLevel3(t *testing.T) {
	project := t.TempDir()
	compileSlice23Product(t, project, "python")
	runner := &slice23DispatchRunner{}
	runner.handle = func(request types.NodeRunRequest) (types.NodeRunResult, error) {
		if len(request.Arguments) >= 2 && request.Arguments[1] == "--check" {
			return types.NodeRunResult{ExitCode: 0, Stdout: []byte(slice23CheckLine("python", true, "") + "\n")}, nil
		}
		return types.NodeRunResult{ExitCode: 0, Stdout: []byte(`{"status":"not_done","framework":"python","reason":"proof stub"}` + "\n")}, nil
	}
	request := slice23RequestFor(t, "python", project, "exports/python")
	request.NodeRunner = runner
	request.PythonProgram = ""
	if _, err := simulate.CheckProduct(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	proofRequests := 0
	for _, seen := range runner.requests {
		if len(seen.Arguments) >= 2 && seen.Arguments[1] == "--check" {
			if seen.Program != "python3" {
				t.Errorf("level 2 omitted PythonProgram Program = %q, want python3", seen.Program)
			}
			continue
		}
		if len(seen.Arguments) >= 2 && seen.Arguments[1] == "--proof" {
			proofRequests++
			if seen.Program != "python3" {
				t.Errorf("level 3 omitted PythonProgram Program = %q, want python3 (args %v)", seen.Program, seen.Arguments)
			}
		}
	}
	if proofRequests == 0 {
		t.Error("expected level 3 to run --proof")
	}
}

// F7: the n8n wrapper carries SharedBlockCases into passed and unavailable; a container that runs the test copy then
// cannot run shared cases must not report passed and must return ErrProductCheckUnavailable.
func TestFixF7N8nWrapperCarriesSharedBlockCases(t *testing.T) {
	store := compileN8nSlice19Product(t)
	container := &fakeN8nContainer{available: true, executeExitCodes: []int{0, 0}}
	container.handler = func(_ []byte, runs int) (types.N8nContainerRun, error) {
		if runs == 1 {
			return types.N8nContainerRun{Available: false, UnavailableReason: "shared cases container stopped"}, nil
		}
		readableRun := map[string]any{"Check": []any{map[string]any{"json": map[string]any{"ok": true}}}}
		return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{readableRun, readableRun}, ExitCode: 0}, nil
	}
	report, err := simulate.CheckProduct(context.Background(), simulate.ProductCheckRequest{
		Framework: "n8n", Store: store, Folder: "exports/n8n", Spec: proofDemoSpec(), SpecHash: n8nSlice19TestHash,
		N8nContainer: container,
	})
	if err != nil {
		t.Fatalf("shared block cases unavailable is not checked, not error: %v", err)
	}
	if report.Passed() {
		t.Errorf("n8n report must not pass when SharedBlockCases is not checked: %+v", report)
	}
	if report.UnavailableError() == nil {
		t.Errorf("n8n report with unchecked shared block cases must return ErrProductCheckUnavailable; report=%+v", report)
	}
	if !strings.HasPrefix(report.SharedBlockCases, "not checked: ") {
		t.Errorf("n8n wrapper must expose SharedBlockCases not checked, got %q", report.SharedBlockCases)
	}
}

// F08: a product file read error is recorded as a level 1 problem, never silently skipped.
func TestFixF08ProductFileReadErrorFailsLevel1(t *testing.T) {
	project := t.TempDir()
	compileSlice23Product(t, project, "typescript")
	store := slice23ReadErrorStore{FileStore: storage.NewLocalFileStore(project), failingSuffix: "SETUP.md"}
	request := slice23RequestFor(t, "typescript", project, ".")
	request.Store = store
	report, err := simulate.CheckProduct(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	level := report.Level(1)
	if level.Status != simulate.ProductCheckFailed || !strings.Contains(level.Detail, "SETUP.md") || !strings.Contains(strings.ToLower(level.Detail), "cannot read") {
		t.Errorf("level 1 must report the product read failure, got %+v", level)
	}
}

// N01: TypeScript's product folder is the project root, so level 1 must skip Forge's metadata folder. Dirty
// .forge state/research/log files with secrets, placeholders and raw bindings must not fail the product check.
func TestFixN01Level1IgnoresForgeMetadataFolders(t *testing.T) {
	project := t.TempDir()
	compileSlice23Product(t, project, "typescript")
	dirtyFiles := map[string]string{
		".forge/state.json":           `{"goal":"token sk-ant-` + strings.Repeat("a", 30) + `"}`,
		".forge/research/notes.md":    "TODO: research note\nWrite the prompt for draft here.\n",
		".forge/logs/run.log":         "raw binding {{ ghost.out.text }}\n",
		".forge/profiles/override.md": "Use the Forge prompt template here.\n",
		".forge/audit.jsonl":          `{"secret":"sk-ant-` + strings.Repeat("b", 30) + `"}` + "\n",
	}
	for relativePath, content := range dirtyFiles {
		fullPath := filepath.Join(project, filepath.FromSlash(relativePath))
		if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	request := slice23RequestFor(t, "typescript", project, ".")
	request.SkipProof = true
	report, err := simulate.CheckProduct(context.Background(), request)
	if err != nil {
		t.Fatalf("CheckProduct: %v", err)
	}
	if level := report.Level(1); level.Status != simulate.ProductCheckPassed {
		t.Errorf("level 1 must ignore dirty .forge metadata files, got %+v", level)
	}
}

type slice23ReadErrorStore struct {
	types.FileStore
	failingSuffix string
}

func (store slice23ReadErrorStore) ReadFile(relativePath string) ([]byte, error) {
	if strings.HasSuffix(relativePath, store.failingSuffix) {
		return nil, errors.New("disk read failed")
	}
	return store.FileStore.ReadFile(relativePath)
}

// F01: the proof service used by simulate and verify runs CheckProduct levels 1 and 2 for block products, attaches
// them to the proof sheet and fails the sheet when a product rule breaks.
func TestFixF01ProductCheckRunsThroughProofPipeline(t *testing.T) {
	project := t.TempDir()
	compileSlice23Product(t, project, "typescript")
	spec := slice23TemplateSpec(t)
	nodeCommand := proofNodeCommandOrSkip(t)
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: spec},
		IntentService: &proofIntentFake{intent: proofDemoIntent("typescript")},
		NodeRunner:    execNodeRunner{nodeCommand: nodeCommand},
	}, types.ProofSettings{ProjectDirectory: project}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("proof service: %v", err)
	}
	if sheet.ProductCheck == nil || len(sheet.ProductCheck.Levels) < 2 {
		t.Fatalf("proof sheet must carry the product check levels 1 and 2, got %+v", sheet.ProductCheck)
	}
	for _, level := range sheet.ProductCheck.Levels {
		if level.Level <= 2 && level.Status != simulate.ProductCheckPassed {
			t.Errorf("pipeline level %d should pass for a good product, got %+v", level.Level, level)
		}
	}
	if sheet.Status() != sharedmodels.CheckStatusPass {
		t.Errorf("good product proof sheet status = %s, want pass", sheet.Status())
	}
	// A secret value in the product fails level 1 through the same pipeline.
	if err := os.WriteFile(filepath.Join(project, "SETUP.md"), []byte("token sk-ant-"+strings.Repeat("a", 30)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	badSheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("proof service bad product: %v", err)
	}
	if badSheet.ProductCheck == nil || len(badSheet.ProductCheck.Levels) == 0 || badSheet.ProductCheck.Levels[0].Status != simulate.ProductCheckFailed {
		t.Fatalf("pipeline must fail level 1 on a secret value, got %+v", badSheet.ProductCheck)
	}
	if !badSheet.Failed() || badSheet.Status() != sharedmodels.CheckStatusFail || !strings.Contains(strings.ToLower(badSheet.FirstFailure()), "secret") {
		t.Errorf("proof sheet must fail on the product check, failed=%v status=%s first=%q", badSheet.Failed(), badSheet.Status(), badSheet.FirstFailure())
	}
}

// F01: the simulation service records the product check assertion and ledger through its real proof pipeline.
func TestFixF01ProductCheckRunsThroughSimulationPipeline(t *testing.T) {
	project := t.TempDir()
	compileSlice23Product(t, project, "typescript")
	spec := slice23TemplateSpec(t)
	fixture := newSimulationServiceFixture(t)
	fixture.specService.spec = spec
	fixture.intentService.intent = proofDemoIntent("typescript")
	fixture.settings.ProjectDirectory = project
	fixture.settings.StateDirectory = filepath.Join(project, ".forge")
	fixture.proofService = simulate.NewProofService(types.ProofDependencies{
		SpecService:   fixture.specService,
		IntentService: fixture.intentService,
		NodeRunner:    execNodeRunner{nodeCommand: proofNodeCommandOrSkip(t)},
	}, types.ProofSettings{ProjectDirectory: project}, testutil.DiscardLogger(), testutil.FixedClock())
	_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())
	if err != nil {
		t.Fatalf("simulation: %v", err)
	}
	run := fixture.savedRun(t, runID)
	assertion := simulationFindAssertion(t, run, "product_check")
	if assertion.Status != sharedmodels.CheckStatusPass {
		t.Errorf("good simulation product_check assertion = %+v, want pass", assertion)
	}
	if run.Layer.Simulation == nil || run.Layer.Simulation.Ledger["product_check"] != "passed" {
		t.Errorf("simulation ledger product_check = %v, want passed", run.Layer.Simulation)
	}
	// A secret in the product fails level 1 through the simulation pipeline.
	fixture.settings.RandomSource = bytes.NewReader([]byte{0x0a, 0x1b, 0x2d})
	if err := os.WriteFile(filepath.Join(project, "SETUP.md"), []byte("token sk-ant-"+strings.Repeat("a", 30)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, badRunID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())
	if err != nil {
		t.Fatalf("bad simulation: %v", err)
	}
	badRun := fixture.savedRun(t, badRunID)
	badAssertion := simulationFindAssertion(t, badRun, "product_check")
	if badAssertion.Status != sharedmodels.CheckStatusFail || !strings.Contains(strings.ToLower(badAssertion.Observed), "secret") {
		t.Errorf("bad simulation product_check assertion = %+v, want fail naming the secret", badAssertion)
	}
	if badRun.Layer.Status != sharedmodels.CheckStatusFail || !strings.Contains(strings.ToLower(strings.Join(badRun.Layer.Notes, "|")), "secret") {
		t.Errorf("bad simulation layer must fail naming the product check failure: %+v notes=%v", badRun.Layer, badRun.Layer.Notes)
	}
}
