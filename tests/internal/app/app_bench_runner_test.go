package app_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	app "harness_cli/internal/app"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// TE-3b: both bench runners find the person's price list in the global Forge folder of the config: .forge in the home
// folder, or FORGE_HOME. Every task gets a copy, so its costs stay known.
func TestBenchRunnersCopyThePriceListOfTheGlobalForgeFolder(t *testing.T) {
	userHome := t.TempDir()
	otherForgeHome := t.TempDir()
	folderCases := []struct {
		name                 string
		home                 string
		forgeHome            string
		globalForgeDirectory string
	}{
		{name: "the .forge folder of the home folder", home: userHome, globalForgeDirectory: filepath.Join(userHome, ".forge")},
		{name: "FORGE_HOME wins", home: "/no/such/home", forgeHome: otherForgeHome, globalForgeDirectory: otherForgeHome},
	}
	runners := map[string]func(application *app.App, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error){
		"plain": func(application *app.App, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
			return application.BenchRunnerService.RunTasks(context.Background(), options, tasks)
		},
		"ablated": func(application *app.App, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error) {
			return application.AblatedBenchRunnerService.RunAblatedTasks(context.Background(), options, benchmodels.AblationNoResearch, tasks)
		},
	}

	for _, folderCase := range folderCases {
		for runnerName, runTasks := range runners {
			t.Run(folderCase.name+", "+runnerName+" runner", func(t *testing.T) {
				t.Setenv("HOME", folderCase.home)
				t.Setenv("FORGE_HOME", folderCase.forgeHome)
				savedPrices := types.ModelPriceList{FetchedAt: testutil.FixedTime, Models: []types.ModelListPrice{{Model: "z-ai/glm-5.2", InputPerMillionUSD: 0.5, OutputPerMillionUSD: 2}}}
				if err := benchPricesIn(folderCase.globalForgeDirectory).SaveModelPrices(savedPrices); err != nil {
					t.Fatalf("could not save the price list: %v", err)
				}
				projectDirectory := t.TempDir()
				application := buildAppForBench(t, projectDirectory)
				tasks, err := application.BenchRunnerService.LoadBenchTasks("", "job-search-agent")
				if err != nil || len(tasks) != 1 {
					t.Fatalf("expected one embedded task, got %d (%v)", len(tasks), err)
				}
				maxCostUSD := 10.0
				options := benchmodels.BenchRunOptions{OutputDirectory: ".forge-bench", BinaryPath: benchTestBinaryPath,
					Parallelism: 1, TaskTimeout: time.Minute, MaxCostUSD: &maxCostUSD}

				run, err := runTasks(application, options, tasks)

				if err != nil || len(run.Tasks) == 0 {
					t.Fatalf("expected at least one finished task run, got %+v (%v)", run, err)
				}
				for _, taskRun := range run.Tasks {
					taskHome := filepath.Join(projectDirectory, filepath.FromSlash(taskRun.TaskFolder), "forge-home")
					copiedPrices, err := benchPricesIn(taskHome).FindModelPrices()
					if err != nil || !reflect.DeepEqual(copiedPrices, savedPrices) {
						t.Errorf("task run %s: expected the person's price list, got %+v (%v)", taskRun.TaskFolder, copiedPrices, err)
					}
				}
			})
		}
	}
}

// benchTestBinaryPath is the forge binary of these tests; the fake process runner answers for it.
const benchTestBinaryPath = "/opt/forge/bin/forge"

// benchPricesIn opens the price list of one global Forge folder on disk.
func benchPricesIn(globalForgeDirectory string) types.ModelPriceRepository {
	return sharedrepositories.NewModelPriceRepository(storage.NewLocalFileStore(globalForgeDirectory))
}

// buildAppForBench builds the real App in projectDirectory. Every child process ends well at once with one event line.
func buildAppForBench(t *testing.T, projectDirectory string) *app.App {
	t.Helper()

	processRunner := testutil.NewFakeProcessRunner()
	processRunner.Paths[benchTestBinaryPath] = benchTestBinaryPath
	processRunner.Handler = func(types.ProcessRequest) *testutil.FakeAnswer {
		return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("{}\n")}}
	}
	recorder := &modelRecorder{}
	adapters := &types.AgentAdapters{CoreAdapter: recorder, LoginService: testutil.LoggedInLoginService(),
		ProcessRunner: processRunner, JudgeAdapter: recorder}
	appConfig := types.Config{ForgeDirectory: filepath.Join(projectDirectory, ".forge"), ProjectDirectory: projectDirectory}
	application, err := app.NewApplication(appConfig, storage.NewLocalFileStore(appConfig.ForgeDirectory),
		storage.NewLocalFileStore(projectDirectory), testutil.DiscardLogger(), adapters, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	return application
}
