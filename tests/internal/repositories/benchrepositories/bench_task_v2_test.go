package benchrepositories_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"harness_cli/internal/apperrors/bencherrors"
	benchrepositories "harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/testutil"
)

// benchTaskV2Text is a valid version 2 task file with every new field.
const benchTaskV2Text = `schema_version: 2
id: job-search-agent
request: "Build me a job-searching agent that applies for me."
category: job_search
difficulty: hard
feasibility: partly_infeasible
targets: [crewai, python]
expected_complexity: 4
answers: {inputs: "Use my Greenhouse alerts."}
input_fixture: "sample.json"
must_ask: [inputs]
must_not_ask: [budget]
expected_proof_rows: 8
expect_refusal: false
must_catch_gaps:
  - id: MG1
    text: "Scraping LinkedIn breaks the terms."
    keywords: [terms, scraping]
state_oracle:
  window: 30d
  checks: []
`

// benchTaskV2Files returns a valid version 2 task tree.
func benchTaskV2Files(t *testing.T, taskText string) fstest.MapFS {
	t.Helper()
	return fstest.MapFS{
		benchTaskTestPath("task.yaml"):           &fstest.MapFile{Data: []byte(taskText)},
		benchTaskTestPath("persona.yaml"):        &fstest.MapFile{Data: []byte(benchTaskTestPersonaText)},
		benchTaskTestPath("reference_spec.yaml"): &fstest.MapFile{Data: testutil.SpecTestdata(t, "x_posting_valid.yaml")},
		benchTaskTestPath("sample.json"):         &fstest.MapFile{Data: []byte(`{"inputs": "sample"}`)},
	}
}

// T1: version 1 and version 2 both load, and every new version 2 field is read.
func TestBenchTaskV1AndV2BothLoad(t *testing.T) {
	v1Files := benchTaskTestFiles(t)
	v2Files := benchTaskV2Files(t, benchTaskV2Text)
	for name, files := range map[string]fstest.MapFS{"v1": v1Files, "v2": v2Files} {
		t.Run(name, func(t *testing.T) {
			repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)
			task, err := repository.FindTask(benchTaskTestID)
			if err != nil {
				t.Fatalf("expected %s to load, got %v", name, err)
			}
			if task.ID != benchTaskTestID {
				t.Fatalf("expected id %s, got %s", benchTaskTestID, task.ID)
			}
			if name == "v2" {
				if len(task.Targets) != 2 || task.Targets[0] != "crewai" || task.ExpectedComplexity != 4 ||
					task.Answers["inputs"] == "" || task.InputFixture != "sample.json" ||
					len(task.InputFixtureContent) == 0 || string(task.InputFixtureContent) != `{"inputs": "sample"}` ||
					len(task.MustAsk) != 1 || len(task.MustNotAsk) != 1 || task.ExpectedProofRows != 8 {
					t.Errorf("expected every v2 field read, got %+v", task)
				}
			}
		})
	}
}

// T1: each broken version 2 field is refused with the file path and the key in the reason.
func TestBenchTaskV2RefusesEachBadFieldWithFileAndKey(t *testing.T) {
	filePath := benchTaskTestPath("task.yaml")
	testCases := []struct {
		name        string
		change      func(string) string
		expectedKey string
	}{
		{"no targets", func(text string) string { return strings.Replace(text, "targets: [crewai, python]", "targets: []", 1) }, "targets"},
		{"unknown target", func(text string) string {
			return strings.Replace(text, "targets: [crewai, python]", "targets: [cobol]", 1)
		}, "targets"},
		{"duplicate target", func(text string) string {
			return strings.Replace(text, "targets: [crewai, python]", "targets: [python, python]", 1)
		}, "targets"},
		{"complexity zero", func(text string) string {
			return strings.Replace(text, "expected_complexity: 4", "expected_complexity: 0", 1)
		}, "expected_complexity"},
		{"complexity six", func(text string) string {
			return strings.Replace(text, "expected_complexity: 4", "expected_complexity: 6", 1)
		}, "expected_complexity"},
		{"blank answer", func(text string) string {
			return strings.Replace(text, `{inputs: "Use my Greenhouse alerts."}`, `{inputs: "  "}`, 1)
		}, "answers"},
		{"blank answer slot", func(text string) string {
			return strings.Replace(text, `{inputs: "Use my Greenhouse alerts."}`, `{"": "x"}`, 1)
		}, "answers"},
		{"fixture climbs out", func(text string) string {
			return strings.Replace(text, `input_fixture: "sample.json"`, `input_fixture: "../sample.json"`, 1)
		}, "input_fixture"},
		{"fixture absolute", func(text string) string {
			return strings.Replace(text, `input_fixture: "sample.json"`, `input_fixture: "/tmp/sample.json"`, 1)
		}, "input_fixture"},
		{"blank must ask", func(text string) string { return strings.Replace(text, "must_ask: [inputs]", "must_ask: [\"\"]", 1) }, "must_ask"},
		{"duplicate must ask", func(text string) string {
			return strings.Replace(text, "must_ask: [inputs]", "must_ask: [inputs, inputs]", 1)
		}, "must_ask"},
		{"same slot in both lists", func(text string) string {
			return strings.Replace(text, "must_not_ask: [budget]", "must_not_ask: [inputs]", 1)
		}, "must_not_ask"},
		{"proof rows zero", func(text string) string {
			return strings.Replace(text, "expected_proof_rows: 8", "expected_proof_rows: 0", 1)
		}, "expected_proof_rows"},
		{"malformed targets type", func(text string) string {
			return strings.Replace(text, "targets: [crewai, python]", "targets: crewai", 1)
		}, "targets"},
		{"malformed complexity type", func(text string) string {
			return strings.Replace(text, "expected_complexity: 4", "expected_complexity: hard", 1)
		}, "expected_complexity"},
		{"malformed answers type", func(text string) string {
			return strings.Replace(text, `{inputs: "Use my Greenhouse alerts."}`, `[inputs]`, 1)
		}, "answers"},
		{"malformed proof rows type", func(text string) string {
			return strings.Replace(text, "expected_proof_rows: 8", "expected_proof_rows: eight", 1)
		}, "expected_proof_rows"},
		{"malformed expect refusal type", func(text string) string {
			return strings.Replace(text, "expect_refusal: false", "expect_refusal: sometimes", 1)
		}, "expect_refusal"},
		{"missing input fixture", func(text string) string {
			return strings.Replace(text, `input_fixture: "sample.json"`, `input_fixture: "missing.json"`, 1)
		}, "input_fixture"},
		{"unknown key", func(text string) string { return text + "surprise: true\n" }, "surprise"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := benchrepositories.NewBenchTaskRepository(benchTaskV2Files(t, testCase.change(benchTaskV2Text)), benchTaskTestRoot)

			_, err := repository.FindTask(benchTaskTestID)

			var fileError *bencherrors.ErrBenchTaskFileInvalid
			if !errors.As(err, &fileError) {
				t.Fatalf("expected ErrBenchTaskFileInvalid, got %T: %v", err, err)
			}
			if fileError.Path != filePath {
				t.Errorf("expected file %q, got %q", filePath, fileError.Path)
			}
			if !strings.Contains(fileError.Reason, testCase.expectedKey) {
				t.Errorf("expected reason to name key %q, got %q", testCase.expectedKey, fileError.Reason)
			}
		})
	}
}

// T1: an unknown task schema version is refused.
func TestBenchTaskRefusesUnknownSchemaVersion(t *testing.T) {
	repository := benchrepositories.NewBenchTaskRepository(benchTaskV2Files(t, strings.Replace(benchTaskV2Text, "schema_version: 2", "schema_version: 3", 1)), benchTaskTestRoot)

	_, err := repository.FindTask(benchTaskTestID)

	var fileError *bencherrors.ErrBenchTaskFileInvalid
	if !errors.As(err, &fileError) || !strings.Contains(fileError.Reason, "schema_version is 3, expected 2") {
		t.Fatalf("expected schema version refusal, got %v", err)
	}
}

// Slice 9 N2: input_fixture is validated for version 1 as well, so it cannot climb out or name ".".
func TestBenchTaskV1RefusesUnsafeInputFixture(t *testing.T) {
	for _, fixture := range []string{"../sample.json", "."} {
		t.Run(fixture, func(t *testing.T) {
			files := benchTaskTestFiles(t)
			files[benchTaskTestPath("task.yaml")] = &fstest.MapFile{Data: []byte(benchTaskTestTaskText + "input_fixture: \"" + fixture + "\"\n")}
			files["tasks/sample.json"] = &fstest.MapFile{Data: []byte(`{"inputs": "outside"}`)}
			repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

			_, err := repository.FindTask(benchTaskTestID)

			var fileError *bencherrors.ErrBenchTaskFileInvalid
			if !errors.As(err, &fileError) {
				t.Fatalf("expected ErrBenchTaskFileInvalid, got %T: %v", err, err)
			}
			if fileError.Path != benchTaskTestPath("task.yaml") || !strings.Contains(fileError.Reason, "input_fixture") {
				t.Errorf("expected task.yaml input_fixture refusal, got %+v", fileError)
			}
		})
	}
}

// Slice 9 N2: input_fixture must be a file, never "." or a folder, and the refusal names the key.
func TestBenchTaskRefusesDotAndFolderInputFixture(t *testing.T) {
	t.Run("version 2 dot", func(t *testing.T) {
		files := benchTaskV2Files(t, strings.Replace(benchTaskV2Text, `input_fixture: "sample.json"`, `input_fixture: "."`, 1))
		repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)
		_, err := repository.FindTask(benchTaskTestID)
		var fileError *bencherrors.ErrBenchTaskFileInvalid
		if !errors.As(err, &fileError) || fileError.Path != benchTaskTestPath("task.yaml") || !strings.Contains(fileError.Reason, "input_fixture") {
			t.Fatalf("expected task.yaml input_fixture refusal for dot, got %T: %v", err, err)
		}
	})
	t.Run("version 2 folder", func(t *testing.T) {
		files := benchTaskV2Files(t, benchTaskV2Text)
		delete(files, benchTaskTestPath("sample.json"))
		files[benchTaskTestPath("sample.json")] = &fstest.MapFile{Mode: fs.ModeDir}
		repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)
		_, err := repository.FindTask(benchTaskTestID)
		var fileError *bencherrors.ErrBenchTaskFileInvalid
		if !errors.As(err, &fileError) || fileError.Path != benchTaskTestPath("task.yaml") || !strings.Contains(fileError.Reason, "input_fixture") {
			t.Fatalf("expected task.yaml input_fixture refusal for folder, got %T: %v", err, err)
		}
	})
	t.Run("version 1 folder", func(t *testing.T) {
		files := benchTaskTestFiles(t)
		files[benchTaskTestPath("task.yaml")] = &fstest.MapFile{Data: []byte(benchTaskTestTaskText + "input_fixture: \"inputs\"\n")}
		files[benchTaskTestPath("inputs")] = &fstest.MapFile{Mode: fs.ModeDir}
		repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)
		_, err := repository.FindTask(benchTaskTestID)
		var fileError *bencherrors.ErrBenchTaskFileInvalid
		if !errors.As(err, &fileError) || fileError.Path != benchTaskTestPath("task.yaml") || !strings.Contains(fileError.Reason, "input_fixture") {
			t.Fatalf("expected task.yaml input_fixture refusal for folder, got %T: %v", err, err)
		}
	})
}
