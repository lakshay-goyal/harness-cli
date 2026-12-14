package benchrepositories_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	benchrepositories "harness_cli/internal/repositories/benchrepositories"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// abResultTestRunID is the run id of the A/B result repository fixtures.
const abResultTestRunID = "run-20261128T090000-a1b2c3"

// abResultTestPath is where the fixture result is saved.
const abResultTestPath = ".forge-bench/ab/" + abResultTestRunID + "/ab_result.json"

// abResultTestBlockedResult returns a no-headline result: one pair, the candidate blocked, headline nil.
func abResultTestBlockedResult() *benchmodels.ABResult {
	return &benchmodels.ABResult{
		SchemaVersion:       benchmodels.CurrentABResultSchemaVersion,
		RunID:               abResultTestRunID,
		ResultPath:          abResultTestPath,
		StartedAt:           testutil.FixedTime,
		FinishedAt:          testutil.FixedTime,
		Baseline:            benchmodels.ABArm{BinaryPath: "/opt/forge-0.9.0/forge", Version: "forge 0.9.0"},
		Candidate:           benchmodels.ABArm{BinaryPath: "/work/bin/forge", Version: "forge 0.10.0-dev"},
		OutputDirectory:     ".forge-bench",
		TaskTimeoutSeconds:  1800,
		Workers:             1,
		BaselineFirstCount:  1,
		CandidateFirstCount: 0,
		Pairs: []benchmodels.ABPair{{
			Index: 0, TaskID: "job-search", FirstArm: benchmodels.ABArmBaseline,
			Baseline:  benchmodels.ABArmRun{Order: 1, Status: "completed", BenchRunID: "run-b", TaskFolder: ".forge-bench/runs/run-b/job-search"},
			Candidate: benchmodels.ABArmRun{Order: 2, Status: "error_infra", InfraReason: "timeout", BenchRunID: "run-c", TaskFolder: ".forge-bench/runs/run-c/job-search"},
		}},
		Verdict: benchmodels.ABVerdictNoHeadline,
		Reasons: []string{"pair 0 (job-search) blocked: candidate error_infra: timeout"},
	}
}

// T09 (R14): the result is saved as indented JSON with a final newline at <out>/ab/<run-id>/ab_result.json,
// with schema_version 1 and a null headline, and reads back equal.
func TestSaveABResultWritesIndentedJSONAtABRunPath(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := benchrepositories.NewABResultRepository(fileStore)
	result := abResultTestBlockedResult()

	err := repository.SaveABResult(".forge-bench", result)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	data, readError := fileStore.ReadFile(abResultTestPath)
	if readError != nil {
		t.Fatalf("expected %s to be saved, got %v", abResultTestPath, readError)
	}
	text := string(data)
	if !strings.HasSuffix(text, "}\n") {
		t.Errorf("expected the file to end with a newline, got %q", text[len(text)-3:])
	}
	if !strings.Contains(text, "\n  \"schema_version\": 1,\n") {
		t.Errorf("expected indented JSON with schema_version 1, got:\n%s", text)
	}
	if !strings.Contains(text, "\"headline\": null") {
		t.Errorf("expected a null headline, got:\n%s", text)
	}
	var readBack benchmodels.ABResult
	if err := json.Unmarshal(data, &readBack); err != nil {
		t.Fatalf("expected valid JSON, got %v", err)
	}
	if !reflect.DeepEqual(&readBack, result) {
		t.Errorf("expected the result to read back equal:\nwant %+v\ngot  %+v", result, &readBack)
	}
}

// T10 (R15): a failing store gives back the storage error; the repository has no logger to log it with.
func TestSaveABResultOnFailingStoreReturnsError(t *testing.T) {
	repository := benchrepositories.NewABResultRepository(testutil.FailingFileStore{})

	err := repository.SaveABResult(".forge-bench", abResultTestBlockedResult())

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the storage error to be returned, got %v", err)
	}
}

// T33 (R14, N20): ABResultPath is a slash path joined with path.Join under the output folder, also when the
// folder has spaces or a ./ prefix.
func TestABResultPathJoinsSlashPathUnderOutputDirectory(t *testing.T) {
	testCases := []struct {
		name            string
		outputDirectory string
		expectedPath    string
	}{
		{"default folder", ".forge-bench", abResultTestPath},
		{"folder with spaces", "my bench out", "my bench out/ab/" + abResultTestRunID + "/ab_result.json"},
		{"folder with a ./ prefix and a trailing slash", "./out/", "out/ab/" + abResultTestRunID + "/ab_result.json"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			resultPath := benchrepositories.ABResultPath(testCase.outputDirectory, abResultTestRunID)

			if resultPath != testCase.expectedPath {
				t.Errorf("expected %q, got %q", testCase.expectedPath, resultPath)
			}
		})
	}
}
