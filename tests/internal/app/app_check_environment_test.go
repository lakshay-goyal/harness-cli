package app_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	app "harness_cli/internal/app"
	"harness_cli/internal/config"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// checkEnvironmentSecret is a secret of the user's shell.
const checkEnvironmentSecret = "shell-secret-4711"

// checkEnvironmentScript stands in for node and python: it notes its arguments and what it can see of the shell. Only
// the compile check works; every other run fails, so nothing goes on to a model.
const checkEnvironmentScript = `#!/bin/sh
if [ "$1" = "--version" ]; then echo "VERSION"; exit 0; fi
echo "$* secret=[$DEMO_SHELL_SECRET] forge=[$FORGE_DIR]" >> "SEEN"
if [ "$2" = "--check" ]; then cat check-line.txt; exit 0; fi
exit 1
`

// checkEnvironmentProject is the wired app over a project folder, with stand-ins for node and python.
type checkEnvironmentProject struct {
	application *app.App
	spec        *designmodels.WorkflowSpec
	files       types.FileStore
}

// checkEnvironmentSpec holds a step with a block, a written step and a check that needs an example of that step.
func checkEnvironmentSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "note-check", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Timezone: "UTC"},
		Schemas: map[string]designmodels.JSONSchemaSubset{"Note": {Type: "object", Required: []string{"text"},
			Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}}},
		Nodes: []designmodels.SpecNode{
			{ID: "read", Kind: designmodels.NodeKindAction, Block: "feed.read", Settings: map[string]any{"url": "https://example.com/feed"}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "Note"}},
			{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, In: map[string]string{"note": "shape.out"}},
		},
		Edges: [][2]string{{"read", "shape"}, {"shape", "review"}},
	}
}

// newCheckEnvironmentProject builds the app of a designed project for one framework.
func newCheckEnvironmentProject(t *testing.T, framework string) checkEnvironmentProject {
	t.Helper()
	folder := t.TempDir()
	useCheckEnvironmentStandIn(t, config.NodeCommandEnvName, "v22.18.0", folder)
	useCheckEnvironmentStandIn(t, config.PythonCommandEnvName, "Python 3.12.4", folder)
	t.Setenv(config.CoreEnvName, "scripted") // no run of these tests may reach a model
	t.Setenv(config.CoreScriptEnvName, filepath.Join("..", "..", "..", "internal", "testutil", "testdata", "scripts", "core_pipeline.json"))
	t.Setenv("DEMO_SHELL_SECRET", checkEnvironmentSecret)
	t.Setenv(config.ForgeDirectoryEnvName, ".forge")
	files := storage.NewLocalFileStore(folder)
	forgeFiles := storage.NewLocalFileStore(filepath.Join(folder, ".forge"))
	spec := checkEnvironmentSpec()
	spec.Target = &sharedmodels.ProductTarget{Framework: framework}
	buildCheckSaveSpec(t, forgeFiles, spec)
	buildCheckSaveIntent(t, forgeFiles, framework)
	state := &sharedmodels.ProjectState{SchemaVersion: sharedmodels.CurrentProjectStateSchemaVersion, Name: "note", Phase: sharedmodels.PhaseDesign,
		Phases: map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{sharedmodels.PhaseDesign: {Status: sharedmodels.PhaseStatusPassed}}}
	if err := sharedrepositories.NewProjectRepository(forgeFiles).SaveProjectState(state); err != nil {
		t.Fatal(err)
	}
	application, err := app.NewAppWithDependencies(types.Config{ForgeDirectory: filepath.Join(folder, ".forge"), ProjectDirectory: folder},
		forgeFiles, files, testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the app: %v", err)
	}
	specHash, err := application.SpecService.SpecHash(spec)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(folder, "check-line.txt"), `{"ok":true,"nodes":`+strconv.Itoa(len(spec.Nodes))+`,"spec_hash":"`+specHash+`"}`+"\n")
	writeTestFile(t, filepath.Join(folder, "src", "main.ts"), "// built\n")
	writeTestFile(t, filepath.Join(folder, "tests", "nodes", "shape.test.ts"), "// test\n")
	writeTestFile(t, filepath.Join(folder, "exports", "python", "main.py"), "# built\n")
	return checkEnvironmentProject{application: application, spec: spec, files: files}
}

// useCheckEnvironmentStandIn puts the script in a folder of its own and makes it the program of the variable.
func useCheckEnvironmentStandIn(t *testing.T, commandVariable string, version string, folder string) {
	t.Helper()
	script := strings.ReplaceAll(checkEnvironmentScript, "VERSION", version)
	script = strings.ReplaceAll(script, "SEEN", filepath.Join(folder, "seen.txt"))
	programPath := filepath.Join(t.TempDir(), "stand-in")
	if err := os.WriteFile(programPath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(commandVariable, programPath)
}

// SI-6: in the wired app every run that tests generated code starts without the secrets of the user's shell. The
// stand-in fails most runs, so the errors say nothing here: only what the started program saw counts.
func TestTheWiredAppHidesShellSecretsFromRunsThatTestGeneratedCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in programs are shell scripts")
	}
	simulateOneDay := func(ctx context.Context, project checkEnvironmentProject) {
		_, _, _ = project.application.SimulationService.Simulate(ctx, requests.SimulateRequest{Window: "24h", Seed: 1})
	}
	runShapeTest := func(ctx context.Context, project checkEnvironmentProject) {
		_, _ = project.application.L1RunnerService.RunNodeTests(ctx, []string{"shape"})
	}
	testCases := []struct {
		name      string
		framework string
		run       func(ctx context.Context, project checkEnvironmentProject)
		argument  string // the argument that marks the run in what the program noted
		expected  string // what the program must see of the shell
	}{
		{name: "compile check", framework: intakemodels.FrameworkTypeScript, argument: "--check", expected: "secret=[] forge=[.forge]",
			run: func(ctx context.Context, project checkEnvironmentProject) {
				_, _ = project.application.CompileService.Compile(ctx, "typescript", "")
			}},
		{name: "step test", framework: intakemodels.FrameworkTypeScript, argument: "shape.test.ts", expected: "secret=[] forge=[.forge]", run: runShapeTest},
		{name: "python step test", framework: intakemodels.FrameworkPython, argument: "--test-node shape", expected: "secret=[] forge=[]", run: runShapeTest},
		{name: "check example", framework: intakemodels.FrameworkTypeScript, argument: "--eval-node shape", expected: "secret=[] forge=[.forge]",
			run: func(_ context.Context, project checkEnvironmentProject) {
				_, _ = project.application.TestGenerationService.GenerateNodeTests(project.spec, project.files)
			}},
		{name: "sample run", framework: intakemodels.FrameworkTypeScript, argument: "--proof", expected: "secret=[] forge=[.forge]",
			run: func(ctx context.Context, project checkEnvironmentProject) {
				_, _ = project.application.BuildService.Build(ctx)
			}},
		{name: "proof run", framework: intakemodels.FrameworkTypeScript, argument: "--proof", expected: "secret=[] forge=[.forge]", run: simulateOneDay},
		{name: "a simulation keeps the whole shell", framework: intakemodels.FrameworkTypeScript, argument: "--simulate",
			expected: "secret=[" + checkEnvironmentSecret + "] forge=[.forge]", run: simulateOneDay},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			project := newCheckEnvironmentProject(t, testCase.framework)

			testCase.run(context.Background(), project)

			seen, _ := project.files.ReadFile("seen.txt")
			runCount := 0
			for _, line := range strings.Split(string(seen), "\n") {
				if !strings.Contains(line, testCase.argument) {
					continue
				}
				runCount++
				if !strings.HasSuffix(line, testCase.expected) {
					t.Errorf("expected %q, the program saw: %s", testCase.expected, line)
				}
			}
			if runCount == 0 {
				t.Errorf("no run with %q was started, seen: %q", testCase.argument, seen)
			}
		})
	}
}

// SI-6: the setup check starts node as the build does. A node that needs a variable the build does not pass is reported
// before the user goes through research and design, not when the compile stops.
func TestTheWiredSetupCheckStartsNodeAsTheBuildDoes(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for node is a shell script")
	}
	nodePath := filepath.Join(t.TempDir(), "node")
	script := "#!/bin/sh\nif [ -z \"$DEMO_SHIM_FOLDER\" ]; then echo 'no version is set' >&2; exit 1; fi\necho v22.18.0\n"
	if err := os.WriteFile(nodePath, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(config.NodeCommandEnvName, nodePath)
	t.Setenv(config.CoreEnvName, "")
	t.Setenv("DEMO_SHIM_FOLDER", "/opt/shims")
	application := waveThreeBuildApp(t, types.Config{})

	for _, item := range application.SetupCheckService.Check(context.Background()) {
		if item.Name != types.SetupItemNode {
			continue
		}
		if item.Status == types.SetupStatusOK || !strings.Contains(item.Fix, config.NodeCommandEnvName) {
			t.Errorf("expected a node problem that names %s, got %+v", config.NodeCommandEnvName, item)
		}
		return
	}
	t.Fatal("the setup check has no node item")
}
