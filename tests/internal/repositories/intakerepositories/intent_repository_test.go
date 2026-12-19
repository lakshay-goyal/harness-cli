package intakerepositories_test

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	intakerepositories "harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// intentTestFileName is where the intent repository keeps the contract.
const intentTestFileName = "intent.yaml"

// writeIntentFileForTest puts raw intent.yaml bytes into the store, the way a user would hand-write the file.
func writeIntentFileForTest(t *testing.T, fileStore types.FileStore, content string) {
	t.Helper()

	if err := fileStore.WriteFile(intentTestFileName, []byte(content)); err != nil {
		t.Fatalf("could not write intent.yaml for the test: %v", err)
	}
}

// readIntentFileForTest returns the bytes of intent.yaml in the store.
func readIntentFileForTest(t *testing.T, fileStore types.FileStore) []byte {
	t.Helper()

	data, err := fileStore.ReadFile(intentTestFileName)
	if err != nil {
		t.Fatalf("could not read intent.yaml back: %v", err)
	}
	return data
}

// newSignedJobSearchIntentForTest is the fixture plus the optional blocks S25 and S29 add.
func newSignedJobSearchIntentForTest() *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "submit an application", Financial: false}}
	intent.Assumptions = []intakemodels.Assumption{{Slot: intakemodels.IrreversibleActionsSlot, Value: "submitting an application", Assumed: false}}
	intent.Signature = &intakemodels.IntentSignature{
		SignedBy:    "user",
		SignedAt:    testutil.FixedTime,
		ContentHash: strings.Repeat("5d", 32),
	}
	return intent
}

// T01 (R01): the PRD §7.1 example loads into exactly the fixture struct, with the judge shorthand split.
func TestFindIntentReadsThePRDJobSearchExample(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForTest(t, fileStore, testutil.JobSearchIntentYAML)
	intentRepository := intakerepositories.NewIntentRepository(fileStore)

	intent, err := intentRepository.FindIntent()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedIntent := testutil.NewJobSearchIntent()
	if !reflect.DeepEqual(intent, expectedIntent) {
		t.Errorf("expected the loaded contract to equal the fixture\nwant %#v\ngot  %#v", expectedIntent, intent)
	}
	if len(intent.SuccessCriteria) != 4 {
		t.Fatalf("expected 4 success criteria, got %d", len(intent.SuccessCriteria))
	}
	judgeCriterion := intent.SuccessCriteria[2]
	if judgeCriterion.Check != intakemodels.CriterionCheckJudge || judgeCriterion.Rubric != "rubric/cover-letter.md" {
		t.Errorf("expected SC3 to be judge with rubric rubric/cover-letter.md, got %+v", judgeCriterion)
	}
	if len(intent.Inputs) != 2 {
		t.Fatalf("expected 2 inputs, got %d", len(intent.Inputs))
	}
	roles := intent.Inputs[1].Settings["roles"]
	if !reflect.DeepEqual(roles, []any{"backend", "platform"}) {
		t.Errorf("expected preferences roles [backend platform], got %#v", roles)
	}
}

// T02 (R02): saving writes the §4.2 written form, and loading it gives back an equal contract.
func TestSaveIntentThenFindIntentReturnsTheSameContract(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intentRepository := intakerepositories.NewIntentRepository(fileStore)
	savedIntent := newSignedJobSearchIntentForTest()

	saveError := intentRepository.SaveIntent(savedIntent)
	loadedIntent, findError := intentRepository.FindIntent()

	if saveError != nil || findError != nil {
		t.Fatalf("expected no errors, got save %v and find %v", saveError, findError)
	}
	if !reflect.DeepEqual(loadedIntent, savedIntent) {
		t.Errorf("expected the loaded contract to equal the saved one\nwant %#v\ngot  %#v", savedIntent, loadedIntent)
	}
	writtenText := string(readIntentFileForTest(t, fileStore))
	expectedParts := []string{
		"  - id: SC3\n    text: cover letters cite 2+ specifics from the posting\n    check: judge\n    rubric: rubric/cover-letter.md\n",
		"  - resume: file://resume.pdf\n",
		"  - action: submit an application\n    financial: false\n",
		"  - slot: irreversible_actions\n",
		"signature:\n  signed_by: user\n",
	}
	for _, expectedPart := range expectedParts {
		if !strings.Contains(writtenText, expectedPart) {
			t.Errorf("expected the written file to contain %q, got:\n%s", expectedPart, writtenText)
		}
	}
	if strings.Contains(writtenText, "judge(") {
		t.Errorf("expected checks in long form only, got:\n%s", writtenText)
	}
}

// T03 (R05, E02–E09 plus finder E05, E07, E08): malformed files give an IntentDecodeError with the reason.
func TestFindIntentRejectsMalformedFiles(t *testing.T) {
	testCases := []struct {
		name                string
		content             string
		expectedCause       error
		expectedReasonParts []string
	}{
		{name: "empty file", content: "", expectedCause: sharedrepositories.ErrEmptyYAMLDocument, expectedReasonParts: []string{"empty"}},
		{name: "only a comment", content: "# nothing here yet\n", expectedCause: sharedrepositories.ErrEmptyYAMLDocument, expectedReasonParts: []string{"empty"}},
		{
			name:                "typo key",
			content:             strings.Replace(testutil.JobSearchIntentYAML, "autonomy: L1", "autonmy: L1", 1),
			expectedReasonParts: []string{"line 11", "field autonmy not found"},
		},
		{
			name:                "goal given twice",
			content:             testutil.JobSearchIntentYAML + "goal: again\n",
			expectedReasonParts: []string{"already defined at line 2"},
		},
		{
			name:                "a second document",
			content:             testutil.JobSearchIntentYAML + "---\nschema_version: 1\n",
			expectedCause:       sharedrepositories.ErrMultipleYAMLDocuments,
			expectedReasonParts: []string{"document"},
		},
		{
			name:                "a trailing document marker",
			content:             testutil.JobSearchIntentYAML + "---\n",
			expectedCause:       sharedrepositories.ErrMultipleYAMLDocuments,
			expectedReasonParts: []string{"document"},
		},
		{name: "tab indentation", content: "schema_version: 1\ntrigger:\n\ttype: manual\n", expectedReasonParts: []string{"line 3"}},
		{name: "wrong value type", content: "schema_version: one\n", expectedReasonParts: []string{"line 1", "cannot unmarshal"}},
		{name: "a bare scalar instead of a mapping", content: "hello\n", expectedReasonParts: []string{"cannot unmarshal"}},
		{name: "binary bytes", content: "\x00\x01\x02", expectedReasonParts: []string{"control characters"}},
		{name: "a key with an escape sequence", content: "\"\\e[2J\": 1\n", expectedReasonParts: []string{"field ?[2J not found"}},
		{name: "a key with a newline", content: "\"fake\\nError: forged\": 1\n", expectedReasonParts: []string{"field fake?Error: forged not found"}},
		{name: "two unknown keys stay on two lines", content: "goa: a\nautonmy: L1\n",
			expectedReasonParts: []string{"\n  line 1: field goa not found", "\n  line 2: field autonmy not found"}},
		{name: "invalid UTF-8", content: "goal: \"\xff\xfe\"\n", expectedReasonParts: []string{"UTF-8"}},
		{name: "alias bomb in settings", content: aliasBombInIntentSettings(), expectedReasonParts: []string{"excessive aliasing"}},
		{
			name:                "an inputs entry with two names",
			content:             "inputs:\n  - { resume: file://a, cv: file://b }\n",
			expectedReasonParts: []string{"inputs[0]: each entry needs exactly one name"},
		},
		{
			name:                "an inputs entry that is not a mapping",
			content:             "inputs:\n  - just-text\n",
			expectedReasonParts: []string{"line 2"},
		},
		{
			name:                "a null source value",
			content:             "inputs:\n  - cv: file://cv.pdf\n  - resume:\n",
			expectedReasonParts: []string{`inputs[1]: the value of "resume" must be text or a mapping`},
		},
		{
			name:                "a list source value",
			content:             "outputs:\n  - tags: [a, b]\n",
			expectedReasonParts: []string{`outputs[0]: the value of "tags" must be text or a mapping`},
		},
		{
			name:                "a list source value that holds a number-keyed mapping",
			content:             "inputs:\n  - tags: [{1: a}]\n",
			expectedReasonParts: []string{`inputs[0]: the value of "tags" must be text or a mapping`},
		},
		{
			name:                "a number source value",
			content:             "inputs:\n  - retries: 3\n",
			expectedReasonParts: []string{`inputs[0]: the value of "retries" must be text or a mapping`},
		},
		{
			name:                "a boolean source value",
			content:             "inputs:\n  - enabled: true\n",
			expectedReasonParts: []string{`inputs[0]: the value of "enabled" must be text or a mapping`},
		},
		{
			name:                "settings with a number key",
			content:             "inputs:\n  - resume: {1: a}\n",
			expectedReasonParts: []string{`inputs[0]: the settings of "resume" must use text keys`},
		},
		{
			name:                "settings with a number key one level down",
			content:             "inputs:\n  - cv: file://cv.pdf\n  - resume: {a: {1: b}}\n",
			expectedReasonParts: []string{`inputs[1]: the settings of "resume" must use text keys`},
		},
		{
			name:                "settings with a number key inside a list",
			content:             "outputs:\n  - tracker: {sheets: [{2: b}]}\n",
			expectedReasonParts: []string{`outputs[0]: the settings of "tracker" must use text keys`},
		},
		{
			name: "two different rubrics for one criterion",
			content: "success_criteria:\n" +
				"  - { id: SC1, text: a, check: deterministic }\n" +
				"  - { id: SC2, text: b, check: deterministic }\n" +
				"  - { id: SC3, text: c, check: judge(rubric/a.md), rubric: rubric/b.md }\n",
			expectedReasonParts: []string{`success_criteria[2]: check names rubric "rubric/a.md" but rubric is "rubric/b.md"`},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			writeIntentFileForTest(t, fileStore, testCase.content)

			intent, err := intakerepositories.NewIntentRepository(fileStore).FindIntent()

			var decodeError *intakerepositories.IntentDecodeError
			if !errors.As(err, &decodeError) {
				t.Fatalf("expected an IntentDecodeError, got %v (intent %+v)", err, intent)
			}
			if !strings.HasPrefix(err.Error(), "intent.yaml: ") {
				t.Errorf("expected the message to start with \"intent.yaml: \", got %q", err.Error())
			}
			if strings.ContainsRune(err.Error(), '\x1b') {
				t.Errorf("expected no ESC byte in the message, got %q", err.Error())
			}
			if testCase.expectedCause != nil && !errors.Is(err, testCase.expectedCause) {
				t.Errorf("expected the cause %v to be kept, got %v", testCase.expectedCause, err)
			}
			for _, expectedReasonPart := range testCase.expectedReasonParts {
				if !strings.Contains(err.Error(), expectedReasonPart) {
					t.Errorf("expected the reason to contain %q, got %q", expectedReasonPart, err.Error())
				}
			}
		})
	}
}

// aliasBombInIntentSettings places the codec test's alias bomb inside an input's settings,
// where every alias is decoded.
func aliasBombInIntentSettings() string {
	var builder strings.Builder
	builder.WriteString("inputs:\n  - bomb:\n")
	for _, line := range strings.Split(aliasBombYAML(), "\n") {
		if line == "" {
			continue
		}
		builder.WriteString("      " + line + "\n")
	}
	return builder.String()
}

// writeFailingMemoryFileStore keeps files in memory but every WriteFile fails.
type writeFailingMemoryFileStore struct {
	*storage.MemoryFileStore
}

// WriteFile always fails with the shared fake storage error.
func (store writeFailingMemoryFileStore) WriteFile(string, []byte) error {
	return testutil.ErrDiskFull
}

// T04 (R06, E29, E30): a failing write returns the storage error unchanged and keeps the old bytes;
// a source with both a value and settings writes nothing.
func TestSaveIntentReturnsTheStorageErrorAndKeepsTheOldFile(t *testing.T) {
	const oldFileContent = "schema_version: 1\ngoal: the old contract\n"

	t.Run("write fails", func(t *testing.T) {
		memoryFileStore := storage.NewMemoryFileStore()
		writeIntentFileForTest(t, memoryFileStore, oldFileContent)
		intentRepository := intakerepositories.NewIntentRepository(writeFailingMemoryFileStore{MemoryFileStore: memoryFileStore})

		err := intentRepository.SaveIntent(testutil.NewJobSearchIntent())

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected testutil.ErrDiskFull, got %v", err)
		}
		if string(readIntentFileForTest(t, memoryFileStore)) != oldFileContent {
			t.Error("expected the old file bytes to stay unchanged")
		}
	})

	t.Run("source with both a value and settings", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForTest(t, fileStore, oldFileContent)
		intent := testutil.NewJobSearchIntent()
		intent.Outputs[1].Settings = map[string]any{"format": "markdown"}

		err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(intent)

		if err == nil {
			t.Fatal("expected an error, got nil")
		}
		if !strings.Contains(err.Error(), `outputs[1] "drafts" has both a value and settings`) {
			t.Errorf("expected the error to name the entry, got %q", err.Error())
		}
		if string(readIntentFileForTest(t, fileStore)) != oldFileContent {
			t.Error("expected nothing to be written")
		}
	})
}

// T02 (R02): a source with a value and an empty settings map keeps its value after a save and a load.
func TestSaveIntentKeepsTheValueOfASourceWithEmptySettings(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intentRepository := intakerepositories.NewIntentRepository(fileStore)
	savedIntent := testutil.NewJobSearchIntent()
	savedIntent.Inputs[0].Settings = map[string]any{}

	saveError := intentRepository.SaveIntent(savedIntent)
	loadedIntent, findError := intentRepository.FindIntent()

	if saveError != nil || findError != nil {
		t.Fatalf("expected no errors, got save %v and find %v", saveError, findError)
	}
	if loadedIntent.Inputs[0].Value != "file://resume.pdf" {
		t.Errorf("expected the value %q to be kept, got %q", "file://resume.pdf", loadedIntent.Inputs[0].Value)
	}
}

// T31 (R01, finder E06): Windows line endings and a UTF-8 byte-order mark load the same contract.
func TestFindIntentReadsWindowsLineEndingsAndAByteOrderMark(t *testing.T) {
	testCases := []struct {
		name    string
		content string
	}{
		{name: "CRLF line endings", content: strings.ReplaceAll(testutil.JobSearchIntentYAML, "\n", "\r\n")},
		{name: "UTF-8 byte-order mark", content: "\xef\xbb\xbf" + testutil.JobSearchIntentYAML},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			writeIntentFileForTest(t, fileStore, testCase.content)

			intent, err := intakerepositories.NewIntentRepository(fileStore).FindIntent()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if !reflect.DeepEqual(intent, testutil.NewJobSearchIntent()) {
				t.Errorf("expected the fixture contract, got %#v", intent)
			}
		})
	}
}

// T32 (R01, E09, E10, finder E12): the judge shorthand splits on the outer parentheses only,
// agrees with an equal explicit rubric, and an empty one loads with a blank rubric.
func TestFindIntentSplitsTheJudgeShorthand(t *testing.T) {
	testCases := []struct {
		name           string
		criterionLine  string
		expectedCheck  string
		expectedRubric string
	}{
		{name: "shorthand only", criterionLine: "check: judge(rubric/a.md)", expectedCheck: "judge", expectedRubric: "rubric/a.md"},
		{name: "shorthand and the same rubric", criterionLine: "check: judge(rubric/a.md), rubric: rubric/a.md", expectedCheck: "judge", expectedRubric: "rubric/a.md"},
		{name: "empty shorthand", criterionLine: "check: judge()", expectedCheck: "judge", expectedRubric: ""},
		{name: "nested parentheses", criterionLine: "check: judge(rubric/a(b).md)", expectedCheck: "judge", expectedRubric: "rubric/a(b).md"},
		{name: "long form", criterionLine: "check: judge, rubric: rubric/a.md", expectedCheck: "judge", expectedRubric: "rubric/a.md"},
		{name: "not a judge", criterionLine: "check: deterministic", expectedCheck: "deterministic", expectedRubric: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			writeIntentFileForTest(t, fileStore, "success_criteria:\n  - { id: SC1, text: a, "+testCase.criterionLine+" }\n")

			intent, err := intakerepositories.NewIntentRepository(fileStore).FindIntent()

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(intent.SuccessCriteria) != 1 {
				t.Fatalf("expected one criterion, got %+v", intent.SuccessCriteria)
			}
			criterion := intent.SuccessCriteria[0]
			if criterion.Check != testCase.expectedCheck || criterion.Rubric != testCase.expectedRubric {
				t.Errorf("expected check %q rubric %q, got check %q rubric %q",
					testCase.expectedCheck, testCase.expectedRubric, criterion.Check, criterion.Rubric)
			}
		})
	}
}

// T33 (R02, finder E36): saving the same contract twice, or re-saving a loaded one, writes identical bytes.
func TestSaveIntentWritesTheSameBytesEveryTime(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intentRepository := intakerepositories.NewIntentRepository(fileStore)

	firstSaveError := intentRepository.SaveIntent(newSignedJobSearchIntentForTest())
	firstBytes := readIntentFileForTest(t, fileStore)
	secondSaveError := intentRepository.SaveIntent(newSignedJobSearchIntentForTest())
	secondBytes := readIntentFileForTest(t, fileStore)
	loadedIntent, findError := intentRepository.FindIntent()
	if findError != nil {
		t.Fatalf("expected the saved file to load, got %v", findError)
	}
	thirdSaveError := intentRepository.SaveIntent(loadedIntent)
	thirdBytes := readIntentFileForTest(t, fileStore)

	if firstSaveError != nil || secondSaveError != nil || thirdSaveError != nil {
		t.Fatalf("expected no save errors, got %v, %v, %v", firstSaveError, secondSaveError, thirdSaveError)
	}
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Errorf("expected identical bytes for the same contract\nfirst:\n%s\nsecond:\n%s", firstBytes, secondBytes)
	}
	if !bytes.Equal(firstBytes, thirdBytes) {
		t.Errorf("expected re-saving a loaded contract to give identical bytes\nfirst:\n%s\nthird:\n%s", firstBytes, thirdBytes)
	}
}

func TestKeepPreviousIntentCopiesTheFileByteForByte(t *testing.T) {
	store := storage.NewMemoryFileStore()
	signedText := "# signed by the person\ngoal: post to X\n"
	writeIntentFileForTest(t, store, signedText)
	repository := intakerepositories.NewIntentRepository(store)

	location, err := repository.KeepPreviousIntent("abc123")

	if err != nil {
		t.Fatalf("KeepPreviousIntent: %v", err)
	}
	copied, readError := store.ReadFile(intakemodels.PreviousSignedIntentFolder + "/abc123.yaml")
	if readError != nil || string(copied) != signedText {
		t.Errorf("copy = %q (err %v), want the signed bytes unchanged", copied, readError)
	}
	if !strings.HasSuffix(location, "/intent/previous/abc123.yaml") {
		t.Errorf("location = %q, want the full location of the copy", location)
	}
}

func TestKeepPreviousIntentWithoutAnIntentFileReturnsTheStorageError(t *testing.T) {
	repository := intakerepositories.NewIntentRepository(storage.NewMemoryFileStore())

	_, err := repository.KeepPreviousIntent("abc123")

	if err == nil {
		t.Fatal("err = nil, want the missing file reported")
	}
}
