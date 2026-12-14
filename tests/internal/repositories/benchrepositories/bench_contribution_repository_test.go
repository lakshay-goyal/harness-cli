package benchrepositories_test

import (
	"encoding/json"
	"errors"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	benchrepositories "harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// benchContributionRepositoryTestTaskID is the task id of run run-20261128T130000-a1b2c3 (S76 §4.2).
const benchContributionRepositoryTestTaskID = "prod-157f0f67e47d"

// benchContributionRepositoryTestReviewNotes are the four fixed review notes of S76 §4.2.
var benchContributionRepositoryTestReviewNotes = []string{
	"Names and other personal details inside free text are not found automatically: read every text field of every file.",
	"reference_spec.yaml is the workflow that failed in production, not an expert reference: correct it before use.",
	"persona.yaml answers come from your intent: rewrite any answer that still identifies you or your accounts.",
	"Nothing was sent anywhere. To use this task, copy the folder into a task directory and run forge bench run --tasks <dir>.",
}

// benchContributionRepositoryTestTask is the S76 §4.5 example task.yaml.
func benchContributionRepositoryTestTask() *benchmodels.BenchTask {
	return &benchmodels.BenchTask{
		SchemaVersion: 1,
		ID:            benchContributionRepositoryTestTaskID,
		Request:       "Post my content calendar to X 3x a day for [EMAIL]",
		Category:      benchmodels.BenchCategorySocialPosting,
		Difficulty:    benchmodels.BenchDifficultyMedium,
		Feasibility:   benchmodels.BenchFeasibilityFeasible,
		MustCatchGaps: []benchmodels.BenchGap{{
			ID:       "MG1",
			Text:     "The workflow failed in production at node publish with error unauthorized: x/create_post answered 401.",
			Keywords: []string{"unauthorized", "publish"},
		}},
		StateOracle: benchmodels.BenchStateOracle{Window: "7d", Checks: []benchmodels.BenchOracleCheck{{
			ID: "O1", Description: "from node publish verify.assert", Connector: "x", Operation: "create_post", Rule: "at most 3 posts per day",
		}}},
	}
}

// benchContributionRepositoryTestPersona is the S76 §4.5 example persona.yaml.
func benchContributionRepositoryTestPersona() *sharedmodels.Persona {
	return &sharedmodels.Persona{
		SchemaVersion:         1,
		ID:                    benchContributionRepositoryTestTaskID + "-user",
		Name:                  "Production user (anonymized)",
		Background:            "Built from a failed production run. A reviewer must check every answer before use.",
		DefaultFreeTextAnswer: "No preference; use your best judgement.",
		HiddenRequirements: []sharedmodels.HiddenRequirement{
			{ID: "H1", Text: "never post on weekends", Slots: []string{"constraints"}, Answer: "never post on weekends",
				Recall: sharedmodels.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"never post on weekends"}}},
			{ID: "H2", Text: "Call [PHONE] if it breaks", Slots: []string{"constraints"}, Answer: "Call [PHONE] if it breaks",
				Recall: sharedmodels.PersonaRecall{Fields: []string{"constraints"}, ContainsAny: []string{"call [phone] if it breaks"}}},
		},
		Gates: map[string]string{sharedmodels.PersonaGateDesignPick: sharedmodels.PersonaGatePickRecommended, sharedmodels.PersonaGateSignIntent: sharedmodels.PersonaGateApprove},
	}
}

// benchContributionRepositoryTestRecord is the S76 §4.2 example contribution.json.
func benchContributionRepositoryTestRecord() *benchmodels.BenchContribution {
	return &benchmodels.BenchContribution{
		SchemaVersion: 1,
		TaskID:        benchContributionRepositoryTestTaskID,
		Status:        "draft",
		Source:        "production_failure",
		Consent:       benchmodels.BenchContributionConsent{Given: true, Method: "--consent flag", GivenAt: testutil.FixedTime},
		CreatedAt:     testutil.FixedTime,
		Files:         []string{"task.yaml", "persona.yaml", "reference_spec.yaml"},
		Anonymization: []benchmodels.AnonymizationCount{
			{Rule: "secret", Count: 1}, {Rule: "known_term", Count: 2}, {Rule: "url", Count: 1}, {Rule: "email", Count: 1}, {Rule: "phone", Count: 1},
		},
		ReviewRequired: true,
		ReviewNotes:    append([]string(nil), benchContributionRepositoryTestReviewNotes...),
	}
}

// benchContributionRepositoryTestReferenceSpec loads the S05 x-posting spec with the task id as its id.
func benchContributionRepositoryTestReferenceSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()
	specRepository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))
	spec, err := specRepository.FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the x-posting spec: %v", err)
	}
	spec.ID = benchContributionRepositoryTestTaskID
	return spec
}

// benchContributionRepositoryTestSaveDraft saves task, persona and reference spec of one draft on the store.
func benchContributionRepositoryTestSaveDraft(t *testing.T, fileStore types.FileStore, task *benchmodels.BenchTask, persona *sharedmodels.Persona) {
	t.Helper()
	contributionRepository := benchrepositories.NewBenchContributionRepository(fileStore)
	if err := contributionRepository.SaveTaskFile(task); err != nil {
		t.Fatalf("SaveTaskFile failed: %v", err)
	}
	if err := contributionRepository.SavePersonaFile(task.ID, persona); err != nil {
		t.Fatalf("SavePersonaFile failed: %v", err)
	}
	referenceSpecPath := benchrepositories.BenchContributionFilePath(task.ID, benchmodels.DefaultReferenceSpecFileName)
	if err := designrepositories.NewSpecRepository(fileStore).SaveSpec(referenceSpecPath, benchContributionRepositoryTestReferenceSpec(t)); err != nil {
		t.Fatalf("SaveSpec failed: %v", err)
	}
}

// benchContributionRepositoryTestTaskFS copies the files of one draft folder into a MapFS rooted at contributions/bench.
func benchContributionRepositoryTestTaskFS(t *testing.T, fileStore types.FileStore, taskID string) fstest.MapFS {
	t.Helper()
	folder := path.Join(benchrepositories.BenchContributionsDirectory, taskID)
	filePaths, err := fileStore.ListFiles(folder)
	if err != nil {
		t.Fatalf("could not list %s: %v", folder, err)
	}
	taskFiles := fstest.MapFS{}
	for _, filePath := range filePaths {
		data, err := fileStore.ReadFile(filePath)
		if err != nil {
			t.Fatalf("could not read %s: %v", filePath, err)
		}
		taskFiles[strings.TrimPrefix(filePath, benchrepositories.BenchContributionsDirectory+"/")] = &fstest.MapFile{Data: data}
	}
	return taskFiles
}

// T03 (R17, R19): the §4.5 example task and persona saved on a memory store load back through S59's FindTask equal
// to what was saved, and contribution.json decodes to the §4.2 example values and ends with a newline.
func TestBenchContributionRepositoryWritesFilesThatS59Loads(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	task := benchContributionRepositoryTestTask()
	persona := benchContributionRepositoryTestPersona()
	record := benchContributionRepositoryTestRecord()
	benchContributionRepositoryTestSaveDraft(t, fileStore, task, persona)
	if err := benchrepositories.NewBenchContributionRepository(fileStore).SaveContributionRecord(record); err != nil {
		t.Fatalf("SaveContributionRecord failed: %v", err)
	}

	loadedTask, err := benchrepositories.NewBenchTaskRepository(benchContributionRepositoryTestTaskFS(t, fileStore, task.ID), ".").FindTask(task.ID)
	recordBytes, readError := fileStore.ReadFile(benchrepositories.BenchContributionFilePath(task.ID, benchrepositories.BenchContributionRecordFileName))

	if err != nil {
		t.Fatalf("expected S59 FindTask to load the draft, got %v", err)
	}
	if !reflect.DeepEqual(loadedTask.Persona, persona) {
		t.Errorf("persona changed on the round trip:\nsaved  %#v\nloaded %#v", persona, loadedTask.Persona)
	}
	if loadedTask.ReferenceSpec == nil || loadedTask.ReferenceSpec.ID != task.ID || len(loadedTask.ReferenceSpec.Nodes) != 6 {
		t.Errorf("expected the reference spec with id %s and 6 nodes, got %#v", task.ID, loadedTask.ReferenceSpec)
	}
	loadedTask.Persona, loadedTask.ReferenceSpec = nil, nil
	if !reflect.DeepEqual(loadedTask, task) {
		t.Errorf("task changed on the round trip:\nsaved  %#v\nloaded %#v", task, loadedTask)
	}
	if readError != nil || !strings.HasSuffix(string(recordBytes), "}\n") || !strings.Contains(string(recordBytes), "\n  \"task_id\"") {
		t.Fatalf("expected indented JSON with a trailing newline, got %q (%v)", recordBytes, readError)
	}
	var decodedRecord benchmodels.BenchContribution
	if err := json.Unmarshal(recordBytes, &decodedRecord); err != nil || !reflect.DeepEqual(&decodedRecord, record) {
		t.Errorf("record changed on the round trip (%v):\nsaved  %#v\nloaded %#v", err, record, decodedRecord)
	}
	if strings.Contains(string(recordBytes), "persona_file") || strings.Contains(string(recordBytes), "run-20261128") {
		t.Errorf("contribution.json must not hold the run id or task-only fields:\n%s", recordBytes)
	}
}

// T03 (R17, §4.2): task.yaml leaves persona_file and reference_spec_file out (defaults) and uses 2-space indent.
func TestBenchContributionRepositoryTaskFileOmitsDefaultFileNames(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	err := benchrepositories.NewBenchContributionRepository(fileStore).SaveTaskFile(benchContributionRepositoryTestTask())
	taskBytes, readError := fileStore.ReadFile(benchrepositories.BenchContributionFilePath(benchContributionRepositoryTestTaskID, benchmodels.BenchTaskFileName))

	if err != nil || readError != nil {
		t.Fatalf("expected task.yaml to be saved, got %v / %v", err, readError)
	}
	taskText := string(taskBytes)
	if strings.Contains(taskText, "persona_file") || strings.Contains(taskText, "reference_spec_file") {
		t.Errorf("expected the default file names to be left out:\n%s", taskText)
	}
	if !strings.Contains(taskText, "\n  window: 7d\n") {
		t.Errorf("expected 2-space indent under state_oracle:\n%s", taskText)
	}
}

// T04 (R08, R18, finder E26, E36): the record exists only once contribution.json is saved; DeleteDraftFiles removes
// all four files and is fine when some are missing; the folder for messages joins the store root.
func TestBenchContributionRepositoryRecordExistsAndDeletesDraftFiles(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	contributionRepository := benchrepositories.NewBenchContributionRepository(fileStore)
	taskID := benchContributionRepositoryTestTaskID

	existsBefore, errorBefore := contributionRepository.ContributionRecordExists(taskID)
	benchContributionRepositoryTestSaveDraft(t, fileStore, benchContributionRepositoryTestTask(), benchContributionRepositoryTestPersona())
	existsWithoutRecord, errorWithoutRecord := contributionRepository.ContributionRecordExists(taskID)
	if err := contributionRepository.SaveContributionRecord(benchContributionRepositoryTestRecord()); err != nil {
		t.Fatalf("SaveContributionRecord failed: %v", err)
	}
	existsWithRecord, errorWithRecord := contributionRepository.ContributionRecordExists(taskID)
	deleteError := contributionRepository.DeleteDraftFiles(taskID)
	secondDeleteError := contributionRepository.DeleteDraftFiles(taskID)
	remainingFiles, listError := fileStore.ListFiles(path.Join(benchrepositories.BenchContributionsDirectory, taskID))

	if existsBefore || errorBefore != nil || existsWithoutRecord || errorWithoutRecord != nil {
		t.Errorf("expected no record before contribution.json, got %v/%v and %v/%v", existsBefore, errorBefore, existsWithoutRecord, errorWithoutRecord)
	}
	if !existsWithRecord || errorWithRecord != nil {
		t.Errorf("expected the record to exist, got %v/%v", existsWithRecord, errorWithRecord)
	}
	if deleteError != nil || secondDeleteError != nil {
		t.Errorf("expected both deletes to succeed, got %v and %v", deleteError, secondDeleteError)
	}
	if listError != nil || len(remainingFiles) != 0 {
		t.Errorf("expected no file left in the draft folder, got %v (%v)", remainingFiles, listError)
	}
	if benchrepositories.BenchContributionFilePath("prod-0a1b2c3d4e5f", "task.yaml") != "contributions/bench/prod-0a1b2c3d4e5f/task.yaml" {
		t.Errorf("unexpected file path %q", benchrepositories.BenchContributionFilePath("prod-0a1b2c3d4e5f", "task.yaml"))
	}
	if benchrepositories.BenchContributionsDirectory != "contributions/bench" || benchrepositories.BenchContributionRecordFileName != "contribution.json" {
		t.Errorf("unexpected constants %q / %q", benchrepositories.BenchContributionsDirectory, benchrepositories.BenchContributionRecordFileName)
	}
}

// T04 (R08, R18): DeleteDraftFiles removes a partial draft (task.yaml only) and leaves other folders alone.
func TestBenchContributionRepositoryDeletesOnlyItsOwnDraft(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	contributionRepository := benchrepositories.NewBenchContributionRepository(fileStore)
	otherTask := benchContributionRepositoryTestTask()
	otherTask.ID = "prod-0a1b2c3d4e5f"
	if err := contributionRepository.SaveTaskFile(benchContributionRepositoryTestTask()); err != nil {
		t.Fatalf("SaveTaskFile failed: %v", err)
	}
	if err := contributionRepository.SaveTaskFile(otherTask); err != nil {
		t.Fatalf("SaveTaskFile failed: %v", err)
	}

	err := contributionRepository.DeleteDraftFiles(benchContributionRepositoryTestTaskID)

	ownExists, _ := fileStore.FileExists(benchrepositories.BenchContributionFilePath(benchContributionRepositoryTestTaskID, benchmodels.BenchTaskFileName))
	otherExists, _ := fileStore.FileExists(benchrepositories.BenchContributionFilePath(otherTask.ID, benchmodels.BenchTaskFileName))
	if err != nil || ownExists || !otherExists {
		t.Errorf("expected only the own task.yaml removed, got err=%v own=%v other=%v", err, ownExists, otherExists)
	}
}

// T04 (R08, finder E36): the folder shown in messages is the store root joined with the draft folder, also when the
// root holds a space.
func TestBenchContributionRepositoryFolderJoinsTheStoreRoot(t *testing.T) {
	rootDirectory := filepath.Join(t.TempDir(), "my project", ".forge")
	contributionRepository := benchrepositories.NewBenchContributionRepository(storage.NewLocalFileStore(rootDirectory))

	folder := contributionRepository.ContributionFolder(benchContributionRepositoryTestTaskID)

	expectedFolder := filepath.Join(rootDirectory, "contributions", "bench", benchContributionRepositoryTestTaskID)
	if strings.TrimSuffix(folder, string(filepath.Separator)) != expectedFolder {
		t.Errorf("expected folder %q, got %q", expectedFolder, folder)
	}
}

// T05 (R18): every save and the delete return the store's write error unchanged.
func TestBenchContributionRepositoryReturnsWriteErrorsUnchanged(t *testing.T) {
	contributionRepository := benchrepositories.NewBenchContributionRepository(testutil.FailingFileStore{})
	testCases := []struct {
		name string
		call func() error
	}{
		{"task file", func() error { return contributionRepository.SaveTaskFile(benchContributionRepositoryTestTask()) }},
		{"persona file", func() error {
			return contributionRepository.SavePersonaFile(benchContributionRepositoryTestTaskID, benchContributionRepositoryTestPersona())
		}},
		{"contribution record", func() error {
			return contributionRepository.SaveContributionRecord(benchContributionRepositoryTestRecord())
		}},
		{"delete draft files", func() error { return contributionRepository.DeleteDraftFiles(benchContributionRepositoryTestTaskID) }},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.call()

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected testutil.ErrDiskFull, got %v", err)
			}
		})
	}
}

// T36 (R17, finder E08, E09): YAML-hostile and multi-line texts (yes, null, a leading * or &, ": ", tabs, emoji,
// line breaks) come back unchanged through S59's strict FindTask.
func TestBenchContributionRepositoryKeepsYAMLHostileTextsOnTheRoundTrip(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	task := benchContributionRepositoryTestTask()
	task.Request = "yes"
	task.MustCatchGaps[0].Text = "null"
	task.MustCatchGaps[0].Keywords = []string{"*star", "&anchor", "key: value"}
	task.StateOracle.Checks[0].Description = "- dash\twith a tab 🚀"
	persona := benchContributionRepositoryTestPersona()
	persona.HiddenRequirements[0].Text = "line one\nline two\n"
	persona.HiddenRequirements[0].Answer = "  leading spaces and a trailing colon:"
	persona.HiddenRequirements[0].Recall.ContainsAny = []string{"'quoted'", "\"double\"", "~"}
	benchContributionRepositoryTestSaveDraft(t, fileStore, task, persona)

	loadedTask, err := benchrepositories.NewBenchTaskRepository(benchContributionRepositoryTestTaskFS(t, fileStore, task.ID), ".").FindTask(task.ID)

	if err != nil {
		t.Fatalf("expected S59 FindTask to load the draft, got %v", err)
	}
	if !reflect.DeepEqual(loadedTask.Persona, persona) {
		t.Errorf("persona changed on the round trip:\nsaved  %#v\nloaded %#v", persona, loadedTask.Persona)
	}
	loadedTask.Persona, loadedTask.ReferenceSpec = nil, nil
	if !reflect.DeepEqual(loadedTask, task) {
		t.Errorf("task changed on the round trip:\nsaved  %#v\nloaded %#v", task, loadedTask)
	}
}
