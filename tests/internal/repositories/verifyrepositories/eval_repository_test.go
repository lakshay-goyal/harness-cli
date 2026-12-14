package verifyrepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"unicode/utf8"

	verifyrepositories "harness_cli/internal/repositories/verifyrepositories"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Paths of the S40 repository tests.
const (
	evalRepositoryVisiblePath = "tests/evals/draft.jsonl"
	evalRepositoryHeldOutPath = "judge/draft/held_out.jsonl"
	evalRepositoryResultsPath = "evals/draft/results.json"
	evalRepositoryCasePath    = "judge/draft/run/golden-01.json"
)

// evalRepositoryCase returns a golden case of draft with a small input.
func evalRepositoryCase(caseID string) verifymodels.EvalCase {
	return verifymodels.EvalCase{
		SchemaVersion: verifymodels.CurrentEvalCaseSchemaVersion,
		ID:            caseID,
		NodeID:        "draft",
		Category:      verifymodels.EvalCategoryGolden,
		Source:        verifymodels.EvalSourceIntent,
		Input:         json.RawMessage(`{"row":{"row_id":"r7","text":"Launch day"}}`),
		Expectation:   "A short post.",
		AllowedLinks:  []string{"https://example.com/launch"},
	}
}

// evalRepositoryStoreWithText returns a memory store holding one file with the text.
func evalRepositoryStoreWithText(t *testing.T, path string, text string) *storage.MemoryFileStore {
	t.Helper()

	store := storage.NewMemoryFileStore()
	if err := store.WriteFile(path, []byte(text)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
	return store
}

// evalRepositoryLine returns one case as one compact JSON line with a newline.
func evalRepositoryLine(t *testing.T, evalCase verifymodels.EvalCase) string {
	t.Helper()

	data, err := json.Marshal(evalCase)
	if err != nil {
		t.Fatalf("could not encode case %s: %v", evalCase.ID, err)
	}
	return string(data) + "\n"
}

// evalRepositoryRequireDecodeError fails unless err is an *EvalDecodeError for the path and line.
func evalRepositoryRequireDecodeError(t *testing.T, err error, path string, line int) {
	t.Helper()

	var decodeError *verifyrepositories.EvalDecodeError
	if !errors.As(err, &decodeError) {
		t.Fatalf("expected *EvalDecodeError, got %v", err)
	}
	if decodeError.Path != path || decodeError.Line != line {
		t.Errorf("expected %s line %d, got %s line %d", path, line, decodeError.Path, decodeError.Line)
	}
}

// evalRepositoryCaseIDs lists the case ids in order.
func evalRepositoryCaseIDs(cases []verifymodels.EvalCase) string {
	identifiers := []string{}
	for _, evalCase := range cases {
		identifiers = append(identifiers, evalCase.ID)
	}
	return strings.Join(identifiers, ",")
}

// T05 (R07; edge case E05): a bad line is an *EvalDecodeError naming the path and the 1-based line, an unknown
// field is rejected, and a missing file is fs.ErrNotExist.
func TestFindEvalCasesReportsTheBadLine(t *testing.T) {
	goodLines := evalRepositoryLine(t, evalRepositoryCase("golden-01")) + evalRepositoryLine(t, evalRepositoryCase("golden-02"))
	badFiles := []struct {
		name         string
		fileText     string
		expectedLine int
	}{
		{"not JSON on line 3", goodLines + "{bad\n", 3},
		{"unknown field on line 1", `{"schema_version":1,"id":"golden-01","node_id":"draft","category":"golden","source":"intent","input":{},"extra":1}` + "\n", 1},
		{"not an object on line 2", goodLines[:strings.Index(goodLines, "\n")+1] + "[1,2]\n", 2},
	}
	for _, testCase := range badFiles {
		t.Run(testCase.name, func(t *testing.T) {
			projectStore := storage.NewMemoryFileStore()
			if err := projectStore.WriteFile(evalRepositoryVisiblePath, []byte(testCase.fileText)); err != nil {
				t.Fatalf("could not write the eval set: %v", err)
			}
			repository := verifyrepositories.NewEvalRepository(projectStore, storage.NewMemoryFileStore())

			_, err := repository.FindEvalCases(evalRepositoryVisiblePath)

			evalRepositoryRequireDecodeError(t, err, evalRepositoryVisiblePath, testCase.expectedLine)
		})
	}

	t.Run("missing file", func(t *testing.T) {
		repository := verifyrepositories.NewEvalRepository(storage.NewMemoryFileStore(), storage.NewMemoryFileStore())

		_, err := repository.FindEvalCases(evalRepositoryVisiblePath)
		exists, existsErr := repository.EvalCasesExist(evalRepositoryVisiblePath)

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
		if existsErr != nil || exists {
			t.Errorf("expected EvalCasesExist false without error, got %v, %v", exists, existsErr)
		}
	})

	t.Run("read failure", func(t *testing.T) {
		repository := verifyrepositories.NewEvalRepository(readFailingFileStore{storage.NewMemoryFileStore()}, storage.NewMemoryFileStore())

		_, err := repository.FindEvalCases(evalRepositoryVisiblePath)

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the storage error, got %v", err)
		}
	})
}

// T06 (R08, R26; edge cases E33, E38): visible and held-out cases round trip as one compact JSON object per line
// with unicode and <, >, & unescaped; results.json lands in evals/<id>/ of the Forge store and reads back; a
// missing held-out file is an empty list and a missing results file is fs.ErrNotExist.
func TestSaveEvalCasesAndResultsRoundTrip(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	forgeStore := storage.NewMemoryFileStore()
	repository := verifyrepositories.NewEvalRepository(projectStore, forgeStore)
	unicodeCase := evalRepositoryCase("golden-01")
	unicodeCase.Input = json.RawMessage(`{"row":{"row_id":"r7","text":"ローンチの日 · يوم الإطلاق 🚀 <b>a & b</b>"}}`)
	unicodeCase.Expectation = "日本語とالعربية 🚀 <keep> & keep"
	heldOutCase := evalRepositoryCase("golden-04")
	heldOutCase.HeldOut = true

	emptyHeldOut, emptyErr := repository.FindHeldOutCases("draft")
	saveErr := repository.SaveEvalCases(evalRepositoryVisiblePath, []verifymodels.EvalCase{unicodeCase, evalRepositoryCase("golden-02")})
	heldOutErr := repository.SaveHeldOutCases("draft", []verifymodels.EvalCase{heldOutCase})
	foundCases, findErr := repository.FindEvalCases(evalRepositoryVisiblePath)
	foundHeldOut, findHeldOutErr := repository.FindHeldOutCases("draft")
	exists, existsErr := repository.EvalCasesExist(evalRepositoryVisiblePath)

	if emptyErr != nil || len(emptyHeldOut) != 0 {
		t.Errorf("expected no held-out cases and no error before saving, got %v, %v", emptyHeldOut, emptyErr)
	}
	if saveErr != nil || heldOutErr != nil || findErr != nil || findHeldOutErr != nil || existsErr != nil {
		t.Fatalf("unexpected errors: %v %v %v %v %v", saveErr, heldOutErr, findErr, findHeldOutErr, existsErr)
	}
	if !exists {
		t.Error("expected EvalCasesExist true after saving")
	}
	visibleText := readStoredText(t, projectStore, evalRepositoryVisiblePath)
	visibleLines := strings.Split(visibleText, "\n")
	if len(visibleLines) != 3 || visibleLines[2] != "" || strings.Contains(visibleLines[0], "  ") {
		t.Errorf("expected two compact lines each ending in a newline, got %q", visibleText)
	}
	for _, kept := range []string{"ローンチの日", "يوم الإطلاق", "🚀", "<b>a & b</b>", "<keep> & keep"} {
		if !strings.Contains(visibleText, kept) {
			t.Errorf("expected %q unescaped in the file, got %q", kept, visibleText)
		}
	}
	if marshalForCompare(t, foundCases[0]) != marshalForCompare(t, unicodeCase) || evalRepositoryCaseIDs(foundCases) != "golden-01,golden-02" {
		t.Errorf("expected the saved cases back, got %+v", foundCases)
	}
	if !requireFileExists(t, forgeStore, evalRepositoryHeldOutPath) || requireFileExists(t, projectStore, evalRepositoryHeldOutPath) {
		t.Error("expected the held-out file in the Forge store only")
	}
	if len(foundHeldOut) != 1 || !foundHeldOut[0].HeldOut || foundHeldOut[0].ID != "golden-04" {
		t.Errorf("expected golden-04 held out, got %+v", foundHeldOut)
	}

	_, missingErr := repository.FindEvalResults("draft")
	results := &verifymodels.EvalResults{
		SchemaVersion: verifymodels.CurrentEvalResultsSchemaVersion,
		NodeID:        "draft",
		SpecHash:      strings.Repeat("a", 64),
		K:             5,
		Status:        sharedmodels.CheckStatusPass,
		Metrics:       map[string]string{"schema_valid": "1.00", "cases": "2"},
		Criteria:      []verifymodels.EvalCriterion{{ID: "SC3", Text: "Drafts match the brand voice", Scale: verifymodels.CriterionScaleThreeLevel, Definition: "pass: on voice"}},
		Cases:         []verifymodels.EvalCaseResult{{CaseID: "golden-01", Category: verifymodels.EvalCategoryGolden, Samples: []verifymodels.EvalSample{{Index: 1, Status: sharedmodels.CheckStatusPass}}}},
		CreatedAt:     testutil.FixedTime,
	}
	saveResultsErr := repository.SaveEvalResults(results)
	foundResults, findResultsErr := repository.FindEvalResults("draft")

	if !errors.Is(missingErr, fs.ErrNotExist) {
		t.Errorf("expected fs.ErrNotExist before saving results, got %v", missingErr)
	}
	if saveResultsErr != nil || findResultsErr != nil {
		t.Fatalf("unexpected results errors: %v %v", saveResultsErr, findResultsErr)
	}
	resultsText := readStoredText(t, forgeStore, evalRepositoryResultsPath)
	if !strings.Contains(resultsText, "\n  \"schema_version\": 1") {
		t.Errorf("expected indented JSON in %s, got %q", evalRepositoryResultsPath, resultsText)
	}
	if marshalForCompare(t, foundResults) != marshalForCompare(t, results) {
		t.Errorf("expected the saved results back, got %+v", foundResults)
	}

	t.Run("write failure", func(t *testing.T) {
		failingRepository := verifyrepositories.NewEvalRepository(writeFailingFileStore{storage.NewMemoryFileStore()}, writeFailingFileStore{storage.NewMemoryFileStore()})

		casesErr := failingRepository.SaveEvalCases(evalRepositoryVisiblePath, []verifymodels.EvalCase{evalRepositoryCase("golden-01")})
		resultsErr := failingRepository.SaveEvalResults(results)

		if !errors.Is(casesErr, testutil.ErrDiskFull) || !errors.Is(resultsErr, testutil.ErrDiskFull) {
			t.Errorf("expected the storage errors, got %v and %v", casesErr, resultsErr)
		}
	})

	t.Run("rubric text", func(t *testing.T) {
		rubricStore := evalRepositoryStoreWithText(t, "rubrics/voice.md", "Sound warm.\n")
		rubricRepository := verifyrepositories.NewEvalRepository(rubricStore, storage.NewMemoryFileStore())

		rubricText, rubricErr := rubricRepository.FindProjectText("rubrics/voice.md")
		_, missingRubricErr := rubricRepository.FindProjectText("rubrics/missing.md")

		if rubricErr != nil || string(rubricText) != "Sound warm.\n" {
			t.Errorf("expected the rubric text, got %q, %v", rubricText, rubricErr)
		}
		if !errors.Is(missingRubricErr, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist for a missing rubric, got %v", missingRubricErr)
		}
	})
}

// T07 (R14): the case file is judge/<id>/run/<case-id>.json in the Forge store and holds exactly node_id, case_id
// and inputs; deleting it removes it, and deleting a missing file is not an error.
func TestWriteCaseFileUsesTheJudgeFolderAndDeleteRemovesIt(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	forgeStore := storage.NewMemoryFileStore()
	repository := verifyrepositories.NewEvalRepository(projectStore, forgeStore)

	casePath, writeErr := repository.WriteCaseFile("draft", evalRepositoryCase("golden-01"))
	caseText := readStoredText(t, forgeStore, evalRepositoryCasePath)
	deleteErr := repository.DeleteCaseFile(casePath)
	deleteAgainErr := repository.DeleteCaseFile(casePath)

	if writeErr != nil || casePath != evalRepositoryCasePath {
		t.Fatalf("expected %s, got %q, %v", evalRepositoryCasePath, casePath, writeErr)
	}
	var caseFile map[string]json.RawMessage
	if err := json.Unmarshal([]byte(caseText), &caseFile); err != nil {
		t.Fatalf("case file is not JSON: %v", err)
	}
	if len(caseFile) != 3 || string(caseFile["node_id"]) != `"draft"` || string(caseFile["case_id"]) != `"golden-01"` {
		t.Errorf("expected exactly node_id, case_id and inputs, got %s", caseText)
	}
	if marshalForCompare(t, caseFile["inputs"]) != marshalForCompare(t, json.RawMessage(`{"row":{"row_id":"r7","text":"Launch day"}}`)) {
		t.Errorf("expected the case input under inputs, got %s", caseFile["inputs"])
	}
	if requireFileExists(t, projectStore, evalRepositoryCasePath) {
		t.Error("expected nothing written to the project store")
	}
	if deleteErr != nil || deleteAgainErr != nil || requireFileExists(t, forgeStore, evalRepositoryCasePath) {
		t.Errorf("expected the file gone and no delete errors, got %v and %v", deleteErr, deleteAgainErr)
	}
}

// T34 (R08, R13; edge case E11): a JSONL line far over 64 KiB (the 50 000 code point oversized case) saves and
// reads back unchanged.
func TestEvalCasesWithAVeryLongLineRoundTrip(t *testing.T) {
	repository := verifyrepositories.NewEvalRepository(storage.NewMemoryFileStore(), storage.NewMemoryFileStore())
	oversizedText := strings.Repeat("語", 50000) + strings.Repeat("🚀", 10000)
	oversizedInput, err := json.Marshal(map[string]any{"row": map[string]string{"row_id": oversizedText, "text": oversizedText}})
	if err != nil {
		t.Fatalf("could not encode the oversized input: %v", err)
	}
	oversizedCase := evalRepositoryCase("oversized-01")
	oversizedCase.Category = verifymodels.EvalCategoryOversized
	oversizedCase.Source = verifymodels.EvalSourceAdversarial
	oversizedCase.Input = oversizedInput

	saveErr := repository.SaveEvalCases(evalRepositoryVisiblePath, []verifymodels.EvalCase{evalRepositoryCase("golden-01"), oversizedCase, evalRepositoryCase("golden-02")})
	foundCases, findErr := repository.FindEvalCases(evalRepositoryVisiblePath)

	if saveErr != nil || findErr != nil {
		t.Fatalf("unexpected errors: %v %v", saveErr, findErr)
	}
	if evalRepositoryCaseIDs(foundCases) != "golden-01,oversized-01,golden-02" {
		t.Fatalf("expected all three cases back, got %s", evalRepositoryCaseIDs(foundCases))
	}
	if marshalForCompare(t, foundCases[1]) != marshalForCompare(t, oversizedCase) {
		t.Error("expected the oversized case back unchanged")
	}
	if len(oversizedInput) < 200*1024 || !utf8.Valid(foundCases[1].Input) {
		t.Errorf("expected a valid line over 200 KiB, got %d bytes", len(oversizedInput))
	}
}

// T35 (R14; edge case E17): writing a case file over a stale file with the same case id replaces it.
func TestWriteCaseFileReplacesAStaleFile(t *testing.T) {
	forgeStore := evalRepositoryStoreWithText(t, evalRepositoryCasePath, `{"node_id":"draft","case_id":"golden-01","inputs":{"stale":true}}`)
	repository := verifyrepositories.NewEvalRepository(storage.NewMemoryFileStore(), forgeStore)

	casePath, err := repository.WriteCaseFile("draft", evalRepositoryCase("golden-01"))

	if err != nil || casePath != evalRepositoryCasePath {
		t.Fatalf("expected %s, got %q, %v", evalRepositoryCasePath, casePath, err)
	}
	caseText := readStoredText(t, forgeStore, evalRepositoryCasePath)
	if strings.Contains(caseText, "stale") || !strings.Contains(caseText, "Launch day") {
		t.Errorf("expected the stale file replaced, got %s", caseText)
	}
}

// T39 (R06, R07; edge case E10): CRLF line ends, a missing final newline and blank lines are read (blank lines
// skipped, line numbers still physical); a UTF-8 byte order mark on line 1 is a decode error on line 1.
func TestFindEvalCasesReadsCRLFBlankLinesAndRejectsAByteOrderMark(t *testing.T) {
	firstLine := strings.TrimSuffix(evalRepositoryLine(t, evalRepositoryCase("golden-01")), "\n")
	secondLine := strings.TrimSuffix(evalRepositoryLine(t, evalRepositoryCase("golden-02")), "\n")
	readableFiles := []struct {
		name        string
		fileText    string
		expectedIDs string
	}{
		{"CRLF", firstLine + "\r\n" + secondLine + "\r\n", "golden-01,golden-02"},
		{"no final newline", firstLine + "\n" + secondLine, "golden-01,golden-02"},
		{"blank lines", "\n" + firstLine + "\n   \n\n" + secondLine + "\n\n", "golden-01,golden-02"},
		{"blank lines only", "\n \r\n\n", ""},
		{"empty file", "", ""},
	}
	for _, testCase := range readableFiles {
		t.Run(testCase.name, func(t *testing.T) {
			projectStore := evalRepositoryStoreWithText(t, evalRepositoryVisiblePath, testCase.fileText)
			repository := verifyrepositories.NewEvalRepository(projectStore, storage.NewMemoryFileStore())

			foundCases, err := repository.FindEvalCases(evalRepositoryVisiblePath)

			if err != nil || evalRepositoryCaseIDs(foundCases) != testCase.expectedIDs {
				t.Errorf("expected %q, got %q, %v", testCase.expectedIDs, evalRepositoryCaseIDs(foundCases), err)
			}
		})
	}

	t.Run("bad line after blank lines keeps its physical number", func(t *testing.T) {
		projectStore := evalRepositoryStoreWithText(t, evalRepositoryVisiblePath, firstLine+"\n\n{bad\n")
		repository := verifyrepositories.NewEvalRepository(projectStore, storage.NewMemoryFileStore())

		_, err := repository.FindEvalCases(evalRepositoryVisiblePath)

		evalRepositoryRequireDecodeError(t, err, evalRepositoryVisiblePath, 3)
	})

	t.Run("byte order mark", func(t *testing.T) {
		projectStore := evalRepositoryStoreWithText(t, evalRepositoryVisiblePath, "\xEF\xBB\xBF"+firstLine+"\n")
		repository := verifyrepositories.NewEvalRepository(projectStore, storage.NewMemoryFileStore())

		_, err := repository.FindEvalCases(evalRepositoryVisiblePath)

		evalRepositoryRequireDecodeError(t, err, evalRepositoryVisiblePath, 1)
	})
}

// evalLabelRepositoryLabelledCase is a user-labelled case of draft (spec S79 §4.2), visible or held out.
func evalLabelRepositoryLabelledCase(caseID string, heldOut bool) verifymodels.EvalCase {
	return verifymodels.EvalCase{
		SchemaVersion: verifymodels.CurrentEvalCaseSchemaVersion,
		ID:            caseID,
		NodeID:        "draft",
		Category:      verifymodels.EvalCategoryGolden,
		Source:        verifymodels.EvalSourceUserExample,
		Input:         json.RawMessage(`{"row":{"link":"https://example.com/r9","row_id":"r9"}}`),
		Expectation:   "User rejected this output: off-voice",
		HeldOut:       heldOut,
		Label: &verifymodels.EvalCaseLabel{
			SimulationRunID: "run-20261130T000000-a1b2c3",
			Session:         1,
			SampleID:        "S05",
			OutputID:        "ledger:9",
			FireRunID:       "run-20261204T130000-77ab01",
			ProducerNodeID:  "publish",
			Verdict:         "fail",
			Reason:          "off-voice",
			LabeledAt:       testutil.FixedTime,
		},
	}
}

// T08 (R19, R24): visible and held-out lines with a label block round-trip, and a case without a label is
// written byte for byte as before S79.
func TestEvalRepositoryRoundTripsTheLabelBlock(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	forgeStore := storage.NewMemoryFileStore()
	repository := verifyrepositories.NewEvalRepository(projectStore, forgeStore)
	plainCase := evalRepositoryCase("golden-01")
	visibleLabelled := evalLabelRepositoryLabelledCase("acceptance-e6cd6b650580", false)
	heldOutLabelled := evalLabelRepositoryLabelledCase("acceptance-b0f55b893792", true)

	saveVisibleErr := repository.SaveEvalCases(evalRepositoryVisiblePath, []verifymodels.EvalCase{plainCase, visibleLabelled})
	saveHeldOutErr := repository.SaveHeldOutCases("draft", []verifymodels.EvalCase{heldOutLabelled})
	visibleCases, findVisibleErr := repository.FindEvalCases(evalRepositoryVisiblePath)
	heldOutCases, findHeldOutErr := repository.FindHeldOutCases("draft")

	for _, err := range []error{saveVisibleErr, saveHeldOutErr, findVisibleErr, findHeldOutErr} {
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	}
	visibleText, err := projectStore.ReadFile(evalRepositoryVisiblePath)
	if err != nil {
		t.Fatalf("could not read the visible file: %v", err)
	}
	expectedPlainLine := `{"schema_version":1,"id":"golden-01","node_id":"draft","category":"golden","source":"intent",` +
		`"input":{"row":{"row_id":"r7","text":"Launch day"}},"expectation":"A short post.","allowed_links":["https://example.com/launch"]}`
	expectedLabelledLine := `{"schema_version":1,"id":"acceptance-e6cd6b650580","node_id":"draft","category":"golden","source":"user_example",` +
		`"input":{"row":{"link":"https://example.com/r9","row_id":"r9"}},"expectation":"User rejected this output: off-voice",` +
		`"label":{"simulation_run_id":"run-20261130T000000-a1b2c3","session":1,"sample_id":"S05","output_id":"ledger:9",` +
		`"fire_run_id":"run-20261204T130000-77ab01","producer_node_id":"publish","verdict":"fail","reason":"off-voice",` +
		`"labeled_at":"2026-11-28T09:00:00Z"}}`
	if string(visibleText) != expectedPlainLine+"\n"+expectedLabelledLine+"\n" {
		t.Errorf("unexpected visible file:\n%s", visibleText)
	}
	if len(visibleCases) != 2 || visibleCases[0].Label != nil || visibleCases[1].Label == nil {
		t.Fatalf("expected the label block only on the labelled case, got %+v", visibleCases)
	}
	if evalLabelRepositoryLabelJSON(t, visibleCases[1]) != evalLabelRepositoryLabelJSON(t, visibleLabelled) {
		t.Errorf("visible label did not round-trip: %s", evalLabelRepositoryLabelJSON(t, visibleCases[1]))
	}
	if len(heldOutCases) != 1 || !heldOutCases[0].HeldOut || heldOutCases[0].Label == nil {
		t.Fatalf("expected one held-out labelled case, got %+v", heldOutCases)
	}
	if evalLabelRepositoryLabelJSON(t, heldOutCases[0]) != evalLabelRepositoryLabelJSON(t, heldOutLabelled) {
		t.Errorf("held-out label did not round-trip: %s", evalLabelRepositoryLabelJSON(t, heldOutCases[0]))
	}
}

// evalLabelRepositoryLabelJSON encodes a case's label block, so two labels compare by their saved form.
func evalLabelRepositoryLabelJSON(t *testing.T, evalCase verifymodels.EvalCase) string {
	t.Helper()

	data, err := json.Marshal(evalCase.Label)
	if err != nil {
		t.Fatalf("could not encode the label of %s: %v", evalCase.ID, err)
	}
	return string(data)
}
