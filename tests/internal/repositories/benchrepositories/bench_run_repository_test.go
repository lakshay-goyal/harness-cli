package benchrepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	benchrepositories "harness_cli/internal/repositories/benchrepositories"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// benchRunTestOutputDirectory is the output folder of the bench run repository fixtures.
const benchRunTestOutputDirectory = ".forge-bench"

// benchRunTestRunID is the run id of the bench run repository fixtures.
const benchRunTestRunID = "run-20261128T090000-0a1b2c"

// benchRunTestTaskID is the task id of the bench run repository fixtures.
const benchRunTestTaskID = "job-search-agent"

// benchRunTestRunPath is where run.json of the fixture run is saved.
const benchRunTestRunPath = ".forge-bench/runs/" + benchRunTestRunID + "/run.json"

// benchRunTestTaskFolder is the fixture task's folder.
const benchRunTestTaskFolder = ".forge-bench/runs/" + benchRunTestRunID + "/" + benchRunTestTaskID

// benchRunTestRun returns a finished run with one completed task, every time in UTC.
func benchRunTestRun() benchmodels.BenchRun {
	finishedAt := testutil.FixedTime.Add(250 * time.Second)
	startedAt := testutil.FixedTime
	return benchmodels.BenchRun{
		SchemaVersion:      benchmodels.CurrentBenchRunSchemaVersion,
		RunID:              benchRunTestRunID,
		Label:              "baseline",
		Status:             benchmodels.BenchRunStatusCompleted,
		BinaryPath:         "/usr/local/bin/forge",
		TasksDirectory:     "",
		Filter:             "job-search-agent",
		OutputDirectory:    benchRunTestOutputDirectory,
		Parallelism:        2,
		TaskTimeoutSeconds: 1800,
		StartedAt:          testutil.FixedTime,
		FinishedAt:         &finishedAt,
		Tasks: []benchmodels.BenchTaskRun{{
			SchemaVersion: benchmodels.CurrentBenchRunSchemaVersion, RunID: benchRunTestRunID, TaskID: benchRunTestTaskID,
			Category: "job_search", Difficulty: "hard", Status: benchmodels.BenchTaskStatusCompleted, ExitCode: 8,
			StartedAt: &startedAt, FinishedAt: &finishedAt, WallSeconds: 250, EventLines: 42, TaskFolder: benchRunTestTaskFolder,
		}},
		Counts: benchmodels.BenchRunCounts{Completed: 1},
	}
}

// benchRunTestPersona returns a persona that S59's strict reader accepts.
func benchRunTestPersona() *sharedmodels.Persona {
	return &sharedmodels.Persona{
		SchemaVersion:         sharedmodels.CurrentPersonaSchemaVersion,
		ID:                    "career-switcher",
		Name:                  "Sam, a designer moving into product management",
		DefaultFreeTextAnswer: "No preference; use your best judgement.",
		Gates:                 map[string]string{sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove},
		HiddenRequirements: []sharedmodels.HiddenRequirement{{
			ID: "H1", Text: "Only remote roles.", Slots: []string{"preferences"}, Keywords: []string{"remote"},
			Answer: "Remote only.", Recall: sharedmodels.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"remote"}},
		}},
	}
}

// T07 (R11, R12, R23): run.json is saved as indented JSON under <out>/runs/<run-id>/, read back equal, reported as
// existing only after the save, and a missing run matches fs.ErrNotExist; task.json lands in the task folder.
func TestBenchRunRepositorySavesAndFindsRunFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewBenchRunRepository(fileStore)
	run := benchRunTestRun()

	existsBefore, existsBeforeError := repository.BenchRunExists(benchRunTestOutputDirectory, benchRunTestRunID)
	saveError := repository.SaveBenchRun(benchRunTestOutputDirectory, run)
	existsAfter, existsAfterError := repository.BenchRunExists(benchRunTestOutputDirectory, benchRunTestRunID)
	foundRun, findError := repository.FindBenchRun(benchRunTestOutputDirectory, benchRunTestRunID)
	_, missingError := repository.FindBenchRun(benchRunTestOutputDirectory, "run-20261128T090000-ffffff")
	taskSaveError := repository.SaveBenchTaskRun(benchRunTestOutputDirectory, run.Tasks[0])

	if existsBeforeError != nil || existsBefore {
		t.Errorf("expected no run before the save, got %v (%v)", existsBefore, existsBeforeError)
	}
	if saveError != nil || existsAfterError != nil || !existsAfter {
		t.Fatalf("expected the run saved and found, got save %v, exists %v (%v)", saveError, existsAfter, existsAfterError)
	}
	if findError != nil || !reflect.DeepEqual(*foundRun, run) {
		t.Errorf("expected the run back equal, got %+v (%v)", foundRun, findError)
	}
	if !errors.Is(missingError, fs.ErrNotExist) {
		t.Errorf("expected a missing run to match fs.ErrNotExist, got %v", missingError)
	}
	storedRun, err := fileStore.ReadFile(benchRunTestRunPath)
	if err != nil || !strings.Contains(string(storedRun), "\n  \"run_id\": \""+benchRunTestRunID+"\"") {
		t.Errorf("expected indented run.json at %s, got %q (%v)", benchRunTestRunPath, storedRun, err)
	}
	storedTask, err := fileStore.ReadFile(benchRunTestTaskFolder + "/task.json")
	var decodedTask benchmodels.BenchTaskRun
	if taskSaveError != nil || err != nil || json.Unmarshal(storedTask, &decodedTask) != nil || !reflect.DeepEqual(decodedTask, run.Tasks[0]) {
		t.Errorf("expected task.json in the task folder, got %q (%v, %v)", storedTask, taskSaveError, err)
	}
	if benchrepositories.BenchRunFolder(benchRunTestOutputDirectory, benchRunTestRunID) != ".forge-bench/runs/"+benchRunTestRunID {
		t.Errorf("unexpected run folder %q", benchrepositories.BenchRunFolder(benchRunTestOutputDirectory, benchRunTestRunID))
	}
	if benchrepositories.BenchTaskFolder(benchRunTestOutputDirectory, benchRunTestRunID, benchRunTestTaskID) != benchRunTestTaskFolder {
		t.Errorf("unexpected task folder %q", benchrepositories.BenchTaskFolder(benchRunTestOutputDirectory, benchRunTestRunID, benchRunTestTaskID))
	}
}

// T08 (R23; D16): a run.json whose schema version this binary does not know is ErrUnsupportedBenchRunVersion, exit 1.
func TestFindBenchRunWithUnknownSchemaVersionReturnsUnsupported(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(benchRunTestRunPath, []byte(`{"schema_version": 2, "run_id": "`+benchRunTestRunID+`"}`)); err != nil {
		t.Fatalf("could not write run.json: %v", err)
	}
	repository := benchrepositories.NewBenchRunRepository(fileStore)

	_, err := repository.FindBenchRun(benchRunTestOutputDirectory, benchRunTestRunID)

	var unsupportedError *bencherrors.ErrUnsupportedBenchRunVersion
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrUnsupportedBenchRunVersion, got %v", err)
	}
	if unsupportedError.Version != 2 || !strings.Contains(unsupportedError.Path, "run.json") {
		t.Errorf("expected version 2 and the run.json path, got %+v", unsupportedError)
	}
	if unsupportedError.Supported != benchmodels.CurrentBenchRunSchemaVersion || unsupportedError.ErrorCode() != "bench_run_version_unsupported" {
		t.Errorf("expected the supported version %d and code bench_run_version_unsupported, got %+v", benchmodels.CurrentBenchRunSchemaVersion, unsupportedError)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T33 (R23; finder E28): a corrupt, empty or version-less run.json is an error, never a zero run and never
// fs.ErrNotExist; a missing schema_version reads as 0, which is an unsupported version.
func TestFindBenchRunWithCorruptFileReturnsAnError(t *testing.T) {
	testCases := []struct {
		name                string
		fileContent         string
		expectedUnsupported bool
	}{
		{name: "truncated JSON", fileContent: `{"schema_version": 1, "run_id": "run-`},
		{name: "empty file", fileContent: ``},
		{name: "not an object", fileContent: `[1, 2]`},
		{name: "schema_version missing", fileContent: `{"run_id": "` + benchRunTestRunID + `"}`, expectedUnsupported: true},
		{name: "schema_version 0", fileContent: `{"schema_version": 0}`, expectedUnsupported: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(benchRunTestRunPath, []byte(testCase.fileContent)); err != nil {
				t.Fatalf("could not write run.json: %v", err)
			}
			repository := benchrepositories.NewBenchRunRepository(fileStore)

			foundRun, err := repository.FindBenchRun(benchRunTestOutputDirectory, benchRunTestRunID)

			if err == nil || foundRun != nil {
				t.Fatalf("expected an error and no run, got %+v (%v)", foundRun, err)
			}
			if errors.Is(err, fs.ErrNotExist) {
				t.Errorf("a file that exists must not read as missing, got %v", err)
			}
			var unsupportedError *bencherrors.ErrUnsupportedBenchRunVersion
			if errors.As(err, &unsupportedError) != testCase.expectedUnsupported {
				t.Errorf("expected unsupported=%v, got %v", testCase.expectedUnsupported, err)
			}
		})
	}
}

// T38 (R11; finder E26, E29): a run.json that exists but cannot be read keeps the raw read error (no typed error in
// a repository) and never matches fs.ErrNotExist, so S66 and S70 do not mistake it for a missing run; an exists
// check that fails returns its error too.
func TestFindBenchRunWithUnreadableFileKeepsTheReadError(t *testing.T) {
	repository := benchrepositories.NewBenchRunRepository(testutil.UnreadableSpecFileStore{})

	foundRun, findError := repository.FindBenchRun(benchRunTestOutputDirectory, benchRunTestRunID)
	_, existsError := benchrepositories.NewBenchRunRepository(benchRunTestExistsFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}).
		BenchRunExists(benchRunTestOutputDirectory, benchRunTestRunID)

	if foundRun != nil || !errors.Is(findError, testutil.ErrDiskFull) {
		t.Errorf("expected the read error and no run, got %+v (%v)", foundRun, findError)
	}
	if errors.Is(findError, fs.ErrNotExist) {
		t.Errorf("an unreadable run.json must not read as missing, got %v", findError)
	}
	if !errors.Is(existsError, testutil.ErrDiskFull) {
		t.Errorf("expected the exists check error returned, got %v", existsError)
	}
}

// benchRunTestExistsFailingStore is a memory store whose FileExists always fails with testutil.ErrDiskFull.
type benchRunTestExistsFailingStore struct {
	*storage.MemoryFileStore
}

// FileExists always fails.
func (benchRunTestExistsFailingStore) FileExists(string) (bool, error) {
	return false, testutil.ErrDiskFull
}

// Slice 9 F6: FindBenchRunInDirectory validates run.json exactly like FindBenchRun.
func TestFindBenchRunInDirectoryReadsAndValidates(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewBenchRunRepository(fileStore)
	run := benchRunTestRun()
	if err := repository.SaveBenchRun(benchRunTestOutputDirectory, run); err != nil {
		t.Fatalf("could not save run: %v", err)
	}
	runDirectory := benchrepositories.BenchRunFolder(benchRunTestOutputDirectory, benchRunTestRunID)
	found, err := repository.FindBenchRunInDirectory(runDirectory)
	if err != nil || !reflect.DeepEqual(*found, run) {
		t.Fatalf("expected the run back from its directory, got %+v (%v)", found, err)
	}
	_, missingErr := repository.FindBenchRunInDirectory(benchrepositories.BenchRunFolder(benchRunTestOutputDirectory, "run-missing"))
	if !errors.Is(missingErr, fs.ErrNotExist) {
		t.Errorf("expected a missing run directory to match fs.ErrNotExist, got %v", missingErr)
	}
	if err := fileStore.WriteFile(runDirectory+"/run.json", []byte(`{"schema_version": 9, "run_id": "x"}`)); err != nil {
		t.Fatalf("could not write unsupported run: %v", err)
	}
	_, unsupportedErr := repository.FindBenchRunInDirectory(runDirectory)
	var unsupported *bencherrors.ErrUnsupportedBenchRunVersion
	if !errors.As(unsupportedErr, &unsupported) || unsupported.Version != 9 {
		t.Errorf("expected ErrUnsupportedBenchRunVersion 9, got %v", unsupportedErr)
	}
}

// Slice 9 N1: FindBenchRunInDirectory wraps a corrupt run.json in a typed bencherrors error, not raw json.SyntaxError.
func TestFindBenchRunInDirectoryWrapsCorruptJSONInTypedError(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	runDirectory := benchrepositories.BenchRunFolder(benchRunTestOutputDirectory, benchRunTestRunID)
	runPath := runDirectory + "/run.json"
	if err := fileStore.WriteFile(runPath, []byte(`{"schema_version": 1, "run_id": "run-`)); err != nil {
		t.Fatalf("could not write corrupt run.json: %v", err)
	}
	repository := benchrepositories.NewBenchRunRepository(fileStore)

	found, err := repository.FindBenchRunInDirectory(runDirectory)

	if err == nil || found != nil {
		t.Fatalf("expected an error and no run, got %+v (%v)", found, err)
	}
	var invalidError *bencherrors.ErrBenchRunFileInvalid
	if !errors.As(err, &invalidError) {
		t.Fatalf("expected ErrBenchRunFileInvalid, got %T: %v", err, err)
	}
	if invalidError.Path != runPath || !strings.Contains(invalidError.Reason, "invalid") {
		t.Errorf("expected %q invalid JSON reason, got %+v", runPath, invalidError)
	}
	if invalidError.ErrorCode() != "bench_run_file_invalid" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected bench_run_file_invalid exit 1, got %q exit %d", invalidError.ErrorCode(), sharederrors.ExitCodeFor(err))
	}
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a file that exists must not read as missing, got %v", err)
	}
}

// T09 (R13): persona.yaml is written as YAML that S59's strict reader loads back equal.
func TestSaveBenchPersonaWritesYAMLThatS59CanRead(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewBenchRunRepository(fileStore)
	persona := benchRunTestPersona()

	saveError := repository.SaveBenchPersona(benchRunTestOutputDirectory, benchRunTestRunID, benchRunTestTaskID, persona)

	if saveError != nil {
		t.Fatalf("expected the persona saved, got %v", saveError)
	}
	personaPath := benchRunTestTaskFolder + "/persona.yaml"
	personaBytes, err := fileStore.ReadFile(personaPath)
	if err != nil {
		t.Fatalf("expected %s, got %v", personaPath, err)
	}
	taskFiles := fstest.MapFS{personaPath: &fstest.MapFile{Data: personaBytes}}
	readBack, err := benchrepositories.NewBenchTaskRepository(taskFiles, ".").FindPersona(personaPath)
	if err != nil {
		t.Fatalf("expected S59 to read the persona, got %v\n%s", err, personaBytes)
	}
	if !reflect.DeepEqual(readBack, persona) {
		t.Errorf("expected the persona back equal\nwant %+v\ngot  %+v", persona, readBack)
	}
}

// T10 (R13): after markers, persona, output and task.json are saved, the workspace holds only the marker (task id
// and a newline), tmp holds only .keep, and stdout.jsonl and stderr.log land beside the workspace.
func TestSaveBenchTaskMarkersWritesOnlyMarkerAndKeep(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewBenchRunRepository(fileStore)
	taskRun := benchRunTestRun().Tasks[0]

	markersError := repository.SaveBenchTaskMarkers(benchRunTestOutputDirectory, benchRunTestRunID, benchRunTestTaskID)
	personaError := repository.SaveBenchPersona(benchRunTestOutputDirectory, benchRunTestRunID, benchRunTestTaskID, benchRunTestPersona())
	outputError := repository.SaveBenchTaskOutput(benchRunTestOutputDirectory, benchRunTestRunID, benchRunTestTaskID, []byte("{\"a\":1}\n"), []byte("warning\n"))
	taskError := repository.SaveBenchTaskRun(benchRunTestOutputDirectory, taskRun)

	if markersError != nil || personaError != nil || outputError != nil || taskError != nil {
		t.Fatalf("expected every save to work, got %v, %v, %v, %v", markersError, personaError, outputError, taskError)
	}
	workspaceFiles, err := fileStore.ListFiles(benchRunTestTaskFolder + "/workspace")
	if err != nil || !reflect.DeepEqual(workspaceFiles, []string{benchRunTestTaskFolder + "/workspace/.forge-bench-workspace"}) {
		t.Errorf("expected only the marker in the workspace, got %v (%v)", workspaceFiles, err)
	}
	markerBytes, err := fileStore.ReadFile(benchRunTestTaskFolder + "/workspace/.forge-bench-workspace")
	if err != nil || string(markerBytes) != benchRunTestTaskID+"\n" {
		t.Errorf("expected the marker to hold the task id and a newline, got %q (%v)", markerBytes, err)
	}
	temporaryFiles, err := fileStore.ListFiles(benchRunTestTaskFolder + "/tmp")
	if err != nil || !reflect.DeepEqual(temporaryFiles, []string{benchRunTestTaskFolder + "/tmp/.keep"}) {
		t.Errorf("expected only tmp/.keep, got %v (%v)", temporaryFiles, err)
	}
	taskFiles, err := fileStore.ListFiles(benchRunTestTaskFolder)
	expectedTaskFiles := []string{
		benchRunTestTaskFolder + "/persona.yaml",
		benchRunTestTaskFolder + "/stderr.log",
		benchRunTestTaskFolder + "/stdout.jsonl",
		benchRunTestTaskFolder + "/task.json",
	}
	if err != nil || !reflect.DeepEqual(taskFiles, expectedTaskFiles) {
		t.Errorf("expected %v beside the workspace, got %v (%v)", expectedTaskFiles, taskFiles, err)
	}
	stdoutBytes, stdoutError := fileStore.ReadFile(benchRunTestTaskFolder + "/stdout.jsonl")
	stderrBytes, stderrError := fileStore.ReadFile(benchRunTestTaskFolder + "/stderr.log")
	if stdoutError != nil || stderrError != nil || string(stdoutBytes) != "{\"a\":1}\n" || string(stderrBytes) != "warning\n" {
		t.Errorf("expected stdout and stderr saved as given, got %q and %q (%v, %v)", stdoutBytes, stderrBytes, stdoutError, stderrError)
	}
}
