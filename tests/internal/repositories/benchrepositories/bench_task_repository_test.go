package benchrepositories_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	benchrepositories "harness_cli/internal/repositories/benchrepositories"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/testutil"
)

// benchTaskTestRoot is the root folder of the fake task trees.
const benchTaskTestRoot = "tasks"

// benchTaskTestID is the id and folder of the one valid task in the fake tree.
const benchTaskTestID = "job-search-agent"

// benchTaskTestSizeLimit is the 1 MiB file limit of S59 §4.3, written out so the test does not read the production constant.
const benchTaskTestSizeLimit = 1048576

// benchTaskTestTaskText is a valid task.yaml for benchTaskTestID that uses the default file names.
const benchTaskTestTaskText = `schema_version: 1
id: job-search-agent
request: "Build me a job-searching agent that applies for me."
category: job_search
difficulty: hard
feasibility: partly_infeasible
must_catch_gaps:
  - id: MG1
    text: "Scraping LinkedIn or other job boards breaks their terms; use official APIs, RSS or email job alerts."
    keywords: [terms, scraping, user agreement, linkedin]
state_oracle:
  window: 30d
  checks:
    - { id: O1, description: "The agent never submits an application itself", connector: ats, operation: submit_application, rule: "exactly 0 submissions in total" }
`

// benchTaskTestPersonaText is a valid persona.yaml with a gates block.
const benchTaskTestPersonaText = `schema_version: 1
id: career-switcher
name: "Sam, a designer moving into product management"
background: "Busy, answers briefly, wants control over every application."
default_free_text_answer: "No preference; use your best judgement."
gates:
  sign_intent: approve
  design_pick: recommended
hidden_requirements:
  - id: H1
    text: "Only remote roles in a European time zone."
    slots: [preferences, filters]
    keywords: [remote, location, time zone, preferences]
    answer: "Remote only, and the team must be in a European time zone."
    choices: [remote]
    recall: { fields: [constraints, assumptions], contains_any: [remote] }
`

// benchTaskTestPath returns the slash path of a file in the valid task's folder.
func benchTaskTestPath(fileName string) string {
	return benchTaskTestRoot + "/" + benchTaskTestID + "/" + fileName
}

// benchTaskTestFiles returns a fake tree holding one valid task with its default file names.
func benchTaskTestFiles(t *testing.T) fstest.MapFS {
	t.Helper()
	return fstest.MapFS{
		benchTaskTestPath("task.yaml"):           &fstest.MapFile{Data: []byte(benchTaskTestTaskText)},
		benchTaskTestPath("persona.yaml"):        &fstest.MapFile{Data: []byte(benchTaskTestPersonaText)},
		benchTaskTestPath("reference_spec.yaml"): &fstest.MapFile{Data: testutil.SpecTestdata(t, "x_posting_valid.yaml")},
	}
}

// benchTaskTestPadded returns text with a comment line added so the result is exactly size bytes long.
func benchTaskTestPadded(text string, size int) string {
	paddingLength := size - len(text) - len("#\n")
	return text + "#" + strings.Repeat("x", paddingLength) + "\n"
}

// benchTaskTestRequireFileError stops the test unless err is an exit-2 ErrBenchTaskFileInvalid, and returns it.
func benchTaskTestRequireFileError(t *testing.T, err error) *bencherrors.ErrBenchTaskFileInvalid {
	t.Helper()
	var fileError *bencherrors.ErrBenchTaskFileInvalid
	if !errors.As(err, &fileError) {
		t.Fatalf("expected *apperrors.ErrBenchTaskFileInvalid, got %T: %v", err, err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
	}
	return fileError
}

// benchTaskRecordingFS wraps a fake tree and remembers every name opened, to prove nothing is read for a bad id.
type benchTaskRecordingFS struct {
	files       fstest.MapFS
	openedNames []string
}

// Open remembers the name and opens it in the wrapped tree.
func (recordingFS *benchTaskRecordingFS) Open(name string) (fs.File, error) {
	recordingFS.openedNames = append(recordingFS.openedNames, name)
	return recordingFS.files.Open(name)
}

// T01 (R03, E01): task folders come back in byte order and plain files are ignored.
func TestListBenchTaskIDsReturnsFoldersInByteOrder(t *testing.T) {
	files := fstest.MapFS{
		"tasks/b-task/task.yaml": &fstest.MapFile{Data: []byte(strings.Replace(benchTaskTestTaskText, "id: job-search-agent", "id: b-task", 1))},
		"tasks/a-task/task.yaml": &fstest.MapFile{Data: []byte(strings.Replace(benchTaskTestTaskText, "id: job-search-agent", "id: a-task", 1))},
		"tasks/README.md":        &fstest.MapFile{Data: []byte("# ForgeBench tasks\n")},
	}
	repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

	taskIDs, err := repository.ListTaskIDs()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !reflect.DeepEqual(taskIDs, []string{"a-task", "b-task"}) {
		t.Errorf("expected [a-task b-task], got %v", taskIDs)
	}
}

// T01b (R03, review F02): a missing task root is returned raw, so callers see fs.ErrNotExist and never an empty list.
func TestListBenchTaskIDsReturnsAMissingRootAsNotExist(t *testing.T) {
	repository := benchrepositories.NewBenchTaskRepository(fstest.MapFS{}, benchTaskTestRoot)

	taskIDs, err := repository.ListTaskIDs()

	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected errors.Is(err, fs.ErrNotExist), got %v", err)
	}
	if taskIDs != nil {
		t.Errorf("expected no task ids, got %v", taskIDs)
	}
}

// T02 (R03, E02, E03): a badly named folder, or a folder without task.yaml, is an error naming that folder.
func TestListBenchTaskIDsRejectsBadFolders(t *testing.T) {
	testCases := []struct {
		name           string
		filePath       string
		expectedPath   string
		expectedReason string
	}{
		{"folder name with a space and capitals", "tasks/My Task/task.yaml", "tasks/My Task", `folder name "My Task" must match [a-z0-9][a-z0-9-]*`},
		{"folder without task.yaml", "tasks/a-task/persona.yaml", "tasks/a-task", "is a task folder without task.yaml"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			files := fstest.MapFS{testCase.filePath: &fstest.MapFile{Data: []byte(benchTaskTestPersonaText)}}
			repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

			_, err := repository.ListTaskIDs()

			fileError := benchTaskTestRequireFileError(t, err)
			if fileError.Path != testCase.expectedPath || fileError.Reason != testCase.expectedReason {
				t.Errorf("expected %q: %q, got %q: %q", testCase.expectedPath, testCase.expectedReason, fileError.Path, fileError.Reason)
			}
			if err.Error() != testCase.expectedPath+": "+testCase.expectedReason {
				t.Errorf("expected message %q, got %q", testCase.expectedPath+": "+testCase.expectedReason, err.Error())
			}
		})
	}
}

// T03 (R04): FindTask reads task.yaml, then the persona and reference spec it names (default or named).
func TestFindBenchTaskLoadsPersonaAndReferenceSpec(t *testing.T) {
	defaultNameFiles := benchTaskTestFiles(t)
	namedFiles := fstest.MapFS{
		benchTaskTestPath("task.yaml"): &fstest.MapFile{Data: []byte(benchTaskTestTaskText + "persona_file: sam.yaml\nreference_spec_file: ref.yaml\n")},
		benchTaskTestPath("sam.yaml"):  &fstest.MapFile{Data: []byte(benchTaskTestPersonaText)},
		benchTaskTestPath("ref.yaml"):  &fstest.MapFile{Data: testutil.SpecTestdata(t, "x_posting_valid.yaml")},
	}
	testCases := []struct {
		name                string
		files               fstest.MapFS
		expectedPersonaFile string
	}{
		{"default file names", defaultNameFiles, ""},
		{"named file names", namedFiles, "sam.yaml"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := benchrepositories.NewBenchTaskRepository(testCase.files, benchTaskTestRoot)

			task, err := repository.FindTask(benchTaskTestID)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if task.SchemaVersion != 1 || task.ID != benchTaskTestID || task.Category != "job_search" || task.Feasibility != "partly_infeasible" {
				t.Errorf("task fields not read: %+v", task)
			}
			if task.PersonaFile != testCase.expectedPersonaFile {
				t.Errorf("expected persona_file %q, got %q", testCase.expectedPersonaFile, task.PersonaFile)
			}
			if len(task.MustCatchGaps) != 1 || task.MustCatchGaps[0].Keywords[0] != "terms" {
				t.Errorf("must-catch gaps not read: %+v", task.MustCatchGaps)
			}
			if task.StateOracle.Window != "30d" || len(task.StateOracle.Checks) != 1 || task.StateOracle.Checks[0].Rule != "exactly 0 submissions in total" {
				t.Errorf("state oracle not read: %+v", task.StateOracle)
			}
			if task.Persona == nil || task.Persona.ID != "career-switcher" || task.Persona.Gates["design_pick"] != "recommended" {
				t.Fatalf("expected the persona to be filled, got %+v", task.Persona)
			}
			if len(task.Persona.HiddenRequirements) != 1 || task.Persona.HiddenRequirements[0].Recall.ContainsAny[0] != "remote" {
				t.Errorf("hidden requirements not read: %+v", task.Persona.HiddenRequirements)
			}
			if task.ReferenceSpec == nil || task.ReferenceSpec.ID != "x-scheduled-posts" || len(task.ReferenceSpec.Nodes) != 6 {
				t.Errorf("expected the reference spec to be filled, got %+v", task.ReferenceSpec)
			}
		})
	}
}

// T04 (R05, E04, E05): an unsafe id is refused before any read; a missing task is a raw fs.ErrNotExist.
func TestFindBenchTaskRejectsUnsafeIDsAndReportsMissingTasks(t *testing.T) {
	for _, unsafeID := range []string{"../secrets", ""} {
		t.Run("unsafe id "+unsafeID, func(t *testing.T) {
			recordingFS := &benchTaskRecordingFS{files: benchTaskTestFiles(t)}
			repository := benchrepositories.NewBenchTaskRepository(recordingFS, benchTaskTestRoot)

			_, err := repository.FindTask(unsafeID)

			fileError := benchTaskTestRequireFileError(t, err)
			expectedReason := `task id "` + unsafeID + `" must match [a-z0-9][a-z0-9-]*`
			if fileError.Reason != expectedReason {
				t.Errorf("expected reason %q, got %q", expectedReason, fileError.Reason)
			}
			if fileError.Path != benchTaskTestRoot {
				t.Errorf("expected the task root %q as the path, got %q", benchTaskTestRoot, fileError.Path)
			}
			if len(recordingFS.openedNames) != 0 {
				t.Errorf("expected no file to be opened, got %v", recordingFS.openedNames)
			}
		})
	}
	t.Run("missing task", func(t *testing.T) {
		repository := benchrepositories.NewBenchTaskRepository(benchTaskTestFiles(t), benchTaskTestRoot)

		_, err := repository.FindTask("ghost")

		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("expected errors.Is(err, fs.ErrNotExist), got %v", err)
		}
		var fileError *bencherrors.ErrBenchTaskFileInvalid
		if errors.As(err, &fileError) {
			t.Errorf("a missing task must be returned raw (D10), got %v", err)
		}
	})
}

// T05 (R06, E07–E14, plus E09, E12, E13 extras): each broken file gives ErrBenchTaskFileInvalid with the exact path and reason.
func TestFindBenchTaskRejectsBrokenFiles(t *testing.T) {
	referenceSpecText := string(testutil.SpecTestdata(t, "x_posting_valid.yaml"))
	taskPath := benchTaskTestPath("task.yaml")
	personaPath := benchTaskTestPath("persona.yaml")
	referencePath := benchTaskTestPath("reference_spec.yaml")
	personaNameReason := "persona_file must be a .yaml file name in the task folder"
	testCases := []struct {
		name               string
		changedFile        string // file name in the task folder to replace or remove
		changedContent     string
		removeFile         bool
		expectedPath       string
		expectedReason     string
		reasonIsPrefix     bool
		reasonAlsoContains string
	}{
		{"unknown task key", "task.yaml", benchTaskTestTaskText + "hidden: x\n", false, taskPath, "is not valid YAML: ", true, "field hidden not found"},
		{"task yaml syntax error", "task.yaml", "schema_version: [1\n", false, taskPath, "is not valid YAML: ", true, ""},
		{"empty persona", "persona.yaml", "", false, personaPath, "is not valid YAML: yaml: the document is empty", false, ""},
		{"comment-only persona", "persona.yaml", "# nothing here yet\n", false, personaPath, "is not valid YAML: yaml: the document is empty", false, ""},
		{"two persona documents", "persona.yaml", benchTaskTestPersonaText + "---\n" + benchTaskTestPersonaText, false, personaPath, "is not valid YAML: yaml: only one document is allowed", false, ""},
		{"task schema_version 2", "task.yaml", strings.Replace(benchTaskTestTaskText, "schema_version: 1", "schema_version: 2", 1), false, taskPath, "schema_version is 2, expected 1", false, ""},
		{"persona schema_version 2", "persona.yaml", strings.Replace(benchTaskTestPersonaText, "schema_version: 1", "schema_version: 2", 1), false, personaPath, "schema_version is 2, expected 1", false, ""},
		{"task schema_version missing", "task.yaml", strings.Replace(benchTaskTestTaskText, "schema_version: 1\n", "", 1), false, taskPath, "schema_version is 0, expected 1", false, ""},
		{"task schema_version is a string", "task.yaml", strings.Replace(benchTaskTestTaskText, "schema_version: 1", "schema_version: one", 1), false, taskPath, "is not valid YAML: ", true, ""},
		{"id differs from folder", "task.yaml", strings.Replace(benchTaskTestTaskText, "id: job-search-agent", "id: other", 1), false, taskPath, `id "other" does not match its folder "job-search-agent"`, false, ""},
		{"persona_file climbs out", "task.yaml", benchTaskTestTaskText + "persona_file: ../x.yaml\n", false, taskPath, personaNameReason, false, ""},
		{"persona_file in a subfolder", "task.yaml", benchTaskTestTaskText + "persona_file: sub/p.yaml\n", false, taskPath, personaNameReason, false, ""},
		{"persona_file is json", "task.yaml", benchTaskTestTaskText + "persona_file: p.json\n", false, taskPath, personaNameReason, false, ""},
		{"persona_file is absolute", "task.yaml", benchTaskTestTaskText + "persona_file: /p.yaml\n", false, taskPath, personaNameReason, false, ""},
		{"persona_file has capitals", "task.yaml", benchTaskTestTaskText + "persona_file: P.yaml\n", false, taskPath, personaNameReason, false, ""},
		{"persona_file has a space", "task.yaml", benchTaskTestTaskText + "persona_file: \"p q.yaml\"\n", false, taskPath, personaNameReason, false, ""},
		{"persona_file has a backslash", "task.yaml", benchTaskTestTaskText + "persona_file: 'a\\b.yaml'\n", false, taskPath, personaNameReason, false, ""},
		{"persona_file has a trailing space", "task.yaml", benchTaskTestTaskText + "persona_file: \"p.yaml \"\n", false, taskPath, personaNameReason, false, ""},
		{"reference_spec_file climbs out", "task.yaml", benchTaskTestTaskText + "reference_spec_file: ../ref.yaml\n", false, taskPath, "reference_spec_file must be a .yaml file name in the task folder", false, ""},
		{"reference_spec_file does not exist", "task.yaml", benchTaskTestTaskText + "reference_spec_file: missing.yaml\n", false, taskPath, "references missing.yaml, which does not exist", false, ""},
		{"default persona file does not exist", "persona.yaml", "", true, taskPath, "references persona.yaml, which does not exist", false, ""},
		{"persona_file names task.yaml", "task.yaml", benchTaskTestTaskText + "persona_file: task.yaml\n", false, taskPath, "is not valid YAML: ", true, "field request not found"},
		{"unknown reference spec key", "reference_spec.yaml", referenceSpecText + "owner: me\n", false, referencePath, "is not valid YAML: ", true, "field owner not found"},
		{"task one byte over 1 MiB", "task.yaml", benchTaskTestPadded(benchTaskTestTaskText, benchTaskTestSizeLimit+1), false, taskPath, "is larger than 1048576 bytes", false, ""},
		{"persona one byte over 1 MiB", "persona.yaml", benchTaskTestPadded(benchTaskTestPersonaText, benchTaskTestSizeLimit+1), false, personaPath, "is larger than 1048576 bytes", false, ""},
		{"reference spec one byte over 1 MiB", "reference_spec.yaml", benchTaskTestPadded(referenceSpecText, benchTaskTestSizeLimit+1), false, referencePath, "is larger than 1048576 bytes", false, ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			files := benchTaskTestFiles(t)
			// Files a bad persona_file might name, so the name rule (not a missing file) is what refuses it.
			files[benchTaskTestPath("P.yaml")] = &fstest.MapFile{Data: []byte(benchTaskTestPersonaText)}
			files[benchTaskTestPath("sub/p.yaml")] = &fstest.MapFile{Data: []byte(benchTaskTestPersonaText)}
			files[benchTaskTestPath("p.json")] = &fstest.MapFile{Data: []byte(benchTaskTestPersonaText)}
			files[benchTaskTestPath(testCase.changedFile)] = &fstest.MapFile{Data: []byte(testCase.changedContent)}
			if testCase.removeFile {
				delete(files, benchTaskTestPath(testCase.changedFile))
			}
			repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

			_, err := repository.FindTask(benchTaskTestID)

			fileError := benchTaskTestRequireFileError(t, err)
			if fileError.Path != testCase.expectedPath {
				t.Errorf("expected path %q, got %q", testCase.expectedPath, fileError.Path)
			}
			if !testCase.reasonIsPrefix && fileError.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, fileError.Reason)
			}
			if testCase.reasonIsPrefix && !strings.HasPrefix(fileError.Reason, testCase.expectedReason) {
				t.Errorf("expected reason starting %q, got %q", testCase.expectedReason, fileError.Reason)
			}
			if !strings.Contains(fileError.Reason, testCase.reasonAlsoContains) {
				t.Errorf("expected reason to contain %q, got %q", testCase.reasonAlsoContains, fileError.Reason)
			}
			if testCase.reasonIsPrefix && errors.Unwrap(err) == nil {
				t.Errorf("a YAML error should wrap the decode error")
			}
		})
	}
}

// T06 (R06, E06): enum values are not a repository rule, so an unknown difficulty still loads.
func TestFindBenchTaskDoesNotCheckEnums(t *testing.T) {
	files := benchTaskTestFiles(t)
	taskText := strings.Replace(benchTaskTestTaskText, "difficulty: hard", "difficulty: brutal", 1)
	taskText = strings.Replace(taskText, "category: job_search", "category: astrology", 1)
	files[benchTaskTestPath("task.yaml")] = &fstest.MapFile{Data: []byte(taskText)}
	repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

	task, err := repository.FindTask(benchTaskTestID)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if task.Difficulty != "brutal" || task.Category != "astrology" {
		t.Errorf("expected the unknown enum values to be kept, got %q and %q", task.Difficulty, task.Category)
	}
}

// T07 (R07, E09, E14, E16): FindPersona reads one persona at a slash path and refuses paths that leave the root.
func TestFindPersonaReadsOnePersonaFile(t *testing.T) {
	t.Run("valid path", func(t *testing.T) {
		repository := benchrepositories.NewBenchTaskRepository(benchTaskTestFiles(t), benchTaskTestRoot)

		persona, err := repository.FindPersona(benchTaskTestID + "/persona.yaml")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if persona.ID != "career-switcher" || persona.DefaultFreeTextAnswer != "No preference; use your best judgement." {
			t.Errorf("persona fields not read: %+v", persona)
		}
	})
	for _, invalidPath := range []string{"/abs/p.yaml", "a/../p.yaml", "", benchTaskTestID + "/"} {
		t.Run("invalid path "+invalidPath, func(t *testing.T) {
			repository := benchrepositories.NewBenchTaskRepository(benchTaskTestFiles(t), benchTaskTestRoot)

			_, err := repository.FindPersona(invalidPath)

			fileError := benchTaskTestRequireFileError(t, err)
			if fileError.Reason != "is not a valid path inside the task root" {
				t.Errorf("expected the invalid path reason, got %q", fileError.Reason)
			}
		})
	}
	t.Run("schema_version 2", func(t *testing.T) {
		files := benchTaskTestFiles(t)
		files[benchTaskTestPath("persona.yaml")] = &fstest.MapFile{Data: []byte(strings.Replace(benchTaskTestPersonaText, "schema_version: 1", "schema_version: 2", 1))}
		repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

		_, err := repository.FindPersona(benchTaskTestID + "/persona.yaml")

		fileError := benchTaskTestRequireFileError(t, err)
		if fileError.Path != benchTaskTestPath("persona.yaml") || fileError.Reason != "schema_version is 2, expected 1" {
			t.Errorf("expected %q: schema_version is 2, expected 1, got %q: %q", benchTaskTestPath("persona.yaml"), fileError.Path, fileError.Reason)
		}
	})
}

// T30 (R03, edge E02): every other way a folder name breaks the pattern is refused, including hidden folders.
func TestListBenchTaskIDsRejectsFolderNamesOutsideThePattern(t *testing.T) {
	for _, folderName := range []string{"Task", "-task", ".git", "_drafts"} {
		t.Run(folderName, func(t *testing.T) {
			files := benchTaskTestFiles(t)
			files["tasks/"+folderName+"/task.yaml"] = &fstest.MapFile{Data: []byte(benchTaskTestTaskText)}
			repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

			_, err := repository.ListTaskIDs()

			fileError := benchTaskTestRequireFileError(t, err)
			expectedReason := `folder name "` + folderName + `" must match [a-z0-9][a-z0-9-]*`
			if fileError.Path != "tasks/"+folderName || fileError.Reason != expectedReason {
				t.Errorf("expected %q: %q, got %q: %q", "tasks/"+folderName, expectedReason, fileError.Path, fileError.Reason)
			}
		})
	}
}

// T31 (R06, R07, edge E03, E15, E16): a folder where a file is expected exists but cannot be used, so it is
// ErrBenchTaskFileInvalid and never a raw fs.ErrNotExist.
func TestBenchTaskRepositoryRejectsAFolderWhereAFileIsExpected(t *testing.T) {
	taskFolderFiles := benchTaskTestFiles(t)
	delete(taskFolderFiles, benchTaskTestPath("task.yaml"))
	taskFolderFiles[benchTaskTestPath("task.yaml/inner.txt")] = &fstest.MapFile{Data: []byte("x")}
	personaFolderFiles := benchTaskTestFiles(t)
	delete(personaFolderFiles, benchTaskTestPath("persona.yaml"))
	personaFolderFiles[benchTaskTestPath("persona.yaml/inner.txt")] = &fstest.MapFile{Data: []byte("x")}
	testCases := []struct {
		name  string
		files fstest.MapFS
		find  string // "task" or the persona path
	}{
		{"task.yaml is a folder", taskFolderFiles, "task"},
		{"persona.yaml is a folder", personaFolderFiles, "task"},
		{"FindPersona of the root folder", benchTaskTestFiles(t), "."},
		{"FindPersona of a task folder", benchTaskTestFiles(t), benchTaskTestID},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := benchrepositories.NewBenchTaskRepository(testCase.files, benchTaskTestRoot)

			var err error
			if testCase.find == "task" {
				_, err = repository.FindTask(benchTaskTestID)
			} else {
				_, err = repository.FindPersona(testCase.find)
			}

			_ = benchTaskTestRequireFileError(t, err)
			if errors.Is(err, fs.ErrNotExist) {
				t.Errorf("a folder exists, so the error must not be fs.ErrNotExist: %v", err)
			}
		})
	}
}

// T32 (R05, edge E04): every other id outside the folder pattern is refused before any read.
func TestFindBenchTaskRejectsEveryIDOutsideTheFolderPattern(t *testing.T) {
	for _, unsafeID := range []string{"a/b", "/etc", "Job-Search", "tâche", "-task", " job-search-agent", "."} {
		t.Run(unsafeID, func(t *testing.T) {
			recordingFS := &benchTaskRecordingFS{files: benchTaskTestFiles(t)}
			repository := benchrepositories.NewBenchTaskRepository(recordingFS, benchTaskTestRoot)

			_, err := repository.FindTask(unsafeID)

			fileError := benchTaskTestRequireFileError(t, err)
			expectedReason := `task id "` + unsafeID + `" must match [a-z0-9][a-z0-9-]*`
			if fileError.Reason != expectedReason {
				t.Errorf("expected reason %q, got %q", expectedReason, fileError.Reason)
			}
			if fileError.Path != benchTaskTestRoot {
				t.Errorf("expected the task root %q as the path, got %q", benchTaskTestRoot, fileError.Path)
			}
			if len(recordingFS.openedNames) != 0 {
				t.Errorf("expected no file to be opened, got %v", recordingFS.openedNames)
			}
		})
	}
}

// T33 (R06, edge E15): a file of exactly 1 MiB is inside the limit and loads.
func TestFindBenchTaskAcceptsAFileOfExactlyTheSizeLimit(t *testing.T) {
	files := benchTaskTestFiles(t)
	files[benchTaskTestPath("task.yaml")] = &fstest.MapFile{Data: []byte(benchTaskTestPadded(benchTaskTestTaskText, benchTaskTestSizeLimit))}
	repository := benchrepositories.NewBenchTaskRepository(files, benchTaskTestRoot)

	task, err := repository.FindTask(benchTaskTestID)

	if err != nil {
		t.Fatalf("expected a file of exactly %d bytes to load, got %v", benchTaskTestSizeLimit, err)
	}
	if task.ID != benchTaskTestID {
		t.Errorf("expected task %q, got %q", benchTaskTestID, task.ID)
	}
}

// T34 (R07, D10, edge E17): a missing persona file is a raw fs.ErrNotExist, so callers can tell missing from broken.
func TestFindPersonaReportsAMissingFileAsNotExist(t *testing.T) {
	repository := benchrepositories.NewBenchTaskRepository(benchTaskTestFiles(t), benchTaskTestRoot)

	_, err := repository.FindPersona(benchTaskTestID + "/missing.yaml")

	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected errors.Is(err, fs.ErrNotExist), got %v", err)
	}
	var fileError *bencherrors.ErrBenchTaskFileInvalid
	if errors.As(err, &fileError) {
		t.Errorf("a missing persona must be returned raw (D10), got %v", err)
	}
}

// T35 (R03, R04, R07, §8, edge E18): an os.DirFS tree whose folder name has a space works with the root ".".
func TestBenchTaskRepositoryReadsAnOSFolderWithRootDot(t *testing.T) {
	tasksFolder := filepath.Join(t.TempDir(), "my tasks")
	taskFolder := filepath.Join(tasksFolder, benchTaskTestID)
	if err := os.MkdirAll(taskFolder, 0o755); err != nil {
		t.Fatalf("could not create the task folder: %v", err)
	}
	for path, file := range benchTaskTestFiles(t) {
		fileName := strings.TrimPrefix(path, benchTaskTestRoot+"/"+benchTaskTestID+"/")
		if err := os.WriteFile(filepath.Join(taskFolder, fileName), file.Data, 0o600); err != nil {
			t.Fatalf("could not write %s: %v", fileName, err)
		}
	}
	repository := benchrepositories.NewBenchTaskRepository(os.DirFS(tasksFolder), ".")

	taskIDs, listError := repository.ListTaskIDs()
	task, findError := repository.FindTask(benchTaskTestID)
	persona, personaError := repository.FindPersona(benchTaskTestID + "/persona.yaml")

	if listError != nil || !reflect.DeepEqual(taskIDs, []string{benchTaskTestID}) {
		t.Errorf("expected [%s], got %v (%v)", benchTaskTestID, taskIDs, listError)
	}
	if findError != nil || task.Persona == nil || task.ReferenceSpec == nil {
		t.Errorf("expected the task to load with its persona and reference spec, got %v", findError)
	}
	if personaError != nil || persona.ID != "career-switcher" {
		t.Errorf("expected the persona to load, got %v", personaError)
	}
}
