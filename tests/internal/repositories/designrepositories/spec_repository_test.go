package designrepositories_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	designrepositories "harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/types"

	"gopkg.in/yaml.v3"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testSpecPath is where the spec tests keep the spec inside the store.
const testSpecPath = "spec.yaml"

// specCountingFileStore is a memory store that counts WriteFile calls.
type specCountingFileStore struct {
	*storage.MemoryFileStore
	writeCount int
}

// WriteFile counts the call and saves the data.
func (store *specCountingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writeCount++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// specWriteFailingFileStore is a memory store whose writes always fail, so earlier bytes stay.
type specWriteFailingFileStore struct {
	*storage.MemoryFileStore
}

// WriteFile always fails.
func (specWriteFailingFileStore) WriteFile(string, []byte) error { return testutil.ErrDiskFull }

// newSpecRepositoryWithContent returns a repository whose store holds content at testSpecPath.
func newSpecRepositoryWithContent(t *testing.T, content []byte) types.SpecRepository {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(testSpecPath, content); err != nil {
		t.Fatalf("could not write the test spec: %v", err)
	}
	return designrepositories.NewSpecRepository(fileStore)
}

// findTestdataSpec loads one test-data file through the repository.
func findTestdataSpec(t *testing.T, fileName string) *designmodels.WorkflowSpec {
	t.Helper()

	repository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, fileName, testSpecPath))
	spec, err := repository.FindSpec(testSpecPath)
	if err != nil {
		t.Fatalf("could not load %s: %v", fileName, err)
	}
	return spec
}

// T02 (R01): the x-posting example loads with every value of the file, in file order.
func TestFindSpecReadsTheXPostingExample(t *testing.T) {
	repository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", testSpecPath))

	spec, err := repository.FindSpec(testSpecPath)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	assertXPostingHeader(t, spec)
	assertXPostingSchemas(t, spec)
	assertXPostingNodes(t, spec)
}

// assertXPostingHeader checks the top-level values of x_posting_valid.yaml.
func assertXPostingHeader(t *testing.T, spec *designmodels.WorkflowSpec) {
	t.Helper()

	if spec.Version != 1 || spec.ID != "x-scheduled-posts" || spec.Intent != ".forge/intent.yaml" {
		t.Errorf("unexpected header: version %d, id %q, intent %q", spec.Version, spec.ID, spec.Intent)
	}
	expectedTrigger := designmodels.SpecTrigger{Type: "schedule", Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"}
	if spec.Trigger != expectedTrigger {
		t.Errorf("expected trigger %+v, got %+v", expectedTrigger, spec.Trigger)
	}
	if !reflect.DeepEqual(spec.Secrets, []string{"X_API_TOKEN", "GOOGLE_SHEETS_TOKEN"}) {
		t.Errorf("unexpected secrets %v", spec.Secrets)
	}
	expectedEdges := [][2]string{{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"}, {"publish", "record"}}
	if !reflect.DeepEqual(spec.Edges, expectedEdges) {
		t.Errorf("expected edges %v, got %v", expectedEdges, spec.Edges)
	}
	if spec.OnError == nil || spec.OnError.Notify != "intent.failure_policy" {
		t.Errorf("expected on_error notify intent.failure_policy, got %+v", spec.OnError)
	}
}

// assertXPostingSchemas checks the three schemas of x_posting_valid.yaml.
func assertXPostingSchemas(t *testing.T, spec *designmodels.WorkflowSpec) {
	t.Helper()

	if len(spec.Schemas) != 3 {
		t.Fatalf("expected 3 schemas, got %d", len(spec.Schemas))
	}
	postRow := spec.Schemas["PostRow"]
	if postRow.Type != "object" || !reflect.DeepEqual(postRow.Required, []string{"row_id", "text", "status", "scheduled_for"}) {
		t.Errorf("unexpected PostRow: %+v", postRow)
	}
	textProperty := postRow.Properties["text"]
	if textProperty.MaxLength == nil || *textProperty.MaxLength != 280 {
		t.Errorf("expected PostRow.text maxLength 280, got %v", textProperty.MaxLength)
	}
	if !reflect.DeepEqual(postRow.Properties["status"].Enum, []string{"queued", "posted", "skipped"}) {
		t.Errorf("unexpected PostRow.status enum %v", postRow.Properties["status"].Enum)
	}
	if postRow.Properties["scheduled_for"].Format != "date-time" {
		t.Errorf("unexpected PostRow.scheduled_for format %q", postRow.Properties["scheduled_for"].Format)
	}
	if !reflect.DeepEqual(spec.Schemas["PostResult"].Required, []string{"post_id"}) {
		t.Errorf("unexpected PostResult: %+v", spec.Schemas["PostResult"])
	}
}

// assertXPostingNodes checks the six nodes of x_posting_valid.yaml, field by field.
func assertXPostingNodes(t *testing.T, spec *designmodels.WorkflowSpec) {
	t.Helper()

	expectedIDs := []string{"next_post", "draft", "guard", "approve", "publish", "record"}
	expectedKinds := []string{"action", "llm", "check", "human", "action", "action"}
	if len(spec.Nodes) != len(expectedIDs) {
		t.Fatalf("expected %d nodes, got %d", len(expectedIDs), len(spec.Nodes))
	}
	for index, node := range spec.Nodes {
		if node.ID != expectedIDs[index] || node.Kind != expectedKinds[index] {
			t.Errorf("node %d: expected %s/%s, got %s/%s", index, expectedIDs[index], expectedKinds[index], node.ID, node.Kind)
		}
	}

	expectedNextPostVerify := designmodels.NodeVerify{
		Fixtures: []string{"tests/fixtures/calendar.csv"},
		Assert:   []string{"out.status == 'queued'", "out.scheduled_for <= now()"},
	}
	if !reflect.DeepEqual(spec.Nodes[0].Verify, expectedNextPostVerify) {
		t.Errorf("unexpected next_post verify %+v", spec.Nodes[0].Verify)
	}
	expectedDraft := designmodels.SpecNode{
		ID: "draft", Kind: "llm", Model: "tier:fast", Prompt: "prompts/draft.md@3",
		In:         map[string]string{"row": "next_post.out"},
		Out:        designmodels.NodeOutput{Schema: "DraftPost"},
		DataEgress: []string{"api.anthropic.com"},
		Covers:     []string{"SC3"},
		Verify: designmodels.NodeVerify{
			Evals:      "tests/evals/draft.jsonl",
			Rubric:     "rubrics/voice.md",
			Thresholds: map[string]float64{"schema_valid": 1.0, "rubric_pass": 0.9, "consistency_k5": 0.8},
			K:          5,
		},
	}
	if !reflect.DeepEqual(spec.Nodes[1], expectedDraft) {
		t.Errorf("expected draft %+v, got %+v", expectedDraft, spec.Nodes[1])
	}
	if spec.Nodes[2].OnFail != "route(approve)" || len(spec.Nodes[2].Rules) != 3 || len(spec.Nodes[2].Verify.Mutants) != 3 {
		t.Errorf("unexpected guard %+v", spec.Nodes[2])
	}
	expectedHuman := &designmodels.HumanGate{
		When:    "intent.autonomy in [L1] || (intent.autonomy == L2 && run_index < 10)",
		Channel: "email",
		Timeout: "4h",
		Policy:  "every_run",
		Shows:   []string{"draft.out.text", "draft.out.link"},
	}
	if !reflect.DeepEqual(spec.Nodes[3].Human, expectedHuman) {
		t.Errorf("expected approve human %+v, got %+v", expectedHuman, spec.Nodes[3].Human)
	}
	assertXPostingPublishNode(t, spec.Nodes[4])
}

// assertXPostingPublishNode checks every field of the publish node.
func assertXPostingPublishNode(t *testing.T, publishNode designmodels.SpecNode) {
	t.Helper()

	expectedPublish := designmodels.SpecNode{
		ID: "publish", Kind: "action", Uses: "mcp:x/create_post", Effects: "external_write",
		In:             map[string]string{"text": "draft.out.text", "link": "draft.out.link"},
		Out:            designmodels.NodeOutput{Schema: "PostResult"},
		IdempotencyKey: "sha256(next_post.out.row_id)",
		Replay:         "unsafe",
		Retry:          &designmodels.RetryPolicy{On: []string{"429", "5xx"}, Max: 3, Backoff: "exponential", RespectRetryAfter: true},
		RateLimit:      "research://claims/C7",
		Timeout:        "30s",
		DataEgress:     []string{"api.x.com"},
		Covers:         []string{"SC1", "SC2"},
		Verify:         designmodels.NodeVerify{ContractTests: []string{"success", "401_reauth", "429_backoff", "timeout_no_double_post"}},
	}
	if !reflect.DeepEqual(publishNode, expectedPublish) {
		t.Errorf("expected publish %+v, got %+v", expectedPublish, publishNode)
	}
}

// T03 (R02): saving and loading again gives the same spec; one atomic write; edges are two-item lists.
func TestSaveSpecThenFindSpecReturnsTheSameSpec(t *testing.T) {
	testCases := []string{"x_posting_valid.yaml", "x_posting_v2_linkedin.yaml"}
	for _, fileName := range testCases {
		t.Run(fileName, func(t *testing.T) {
			loadedSpec := findTestdataSpec(t, fileName)
			fileStore := &specCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
			repository := designrepositories.NewSpecRepository(fileStore)

			saveError := repository.SaveSpec("copy/spec.yaml", loadedSpec)
			reloadedSpec, findError := repository.FindSpec("copy/spec.yaml")

			if saveError != nil || findError != nil {
				t.Fatalf("expected no errors, got save %v and find %v", saveError, findError)
			}
			if fileStore.writeCount != 1 {
				t.Errorf("expected exactly one WriteFile call, got %d", fileStore.writeCount)
			}
			if !reflect.DeepEqual(reloadedSpec, loadedSpec) {
				t.Errorf("round trip changed the spec:\nsaved  %+v\nloaded %+v", loadedSpec, reloadedSpec)
			}
			writtenBytes, err := fileStore.ReadFile("copy/spec.yaml")
			if err != nil {
				t.Fatalf("could not read the saved spec back: %v", err)
			}
			assertWrittenSpecLayout(t, writtenBytes)
		})
	}
}

// assertWrittenSpecLayout checks the §4.1 field order, the 2-space indent and the two-item edges.
func assertWrittenSpecLayout(t *testing.T, writtenBytes []byte) {
	t.Helper()

	writtenText := string(writtenBytes)
	if !strings.HasPrefix(writtenText, "version: 1\nid: x-scheduled-posts\nintent: .forge/intent.yaml\ntrigger:\n  type: schedule\n") {
		t.Errorf("expected §4.1 field order with a 2-space indent, got:\n%s", writtenText)
	}
	orderedKeys := []string{"\ntrigger:", "\nschemas:", "\nsecrets:", "\nnodes:", "\nedges:", "\non_error:"}
	previousIndex := -1
	for _, key := range orderedKeys {
		keyIndex := strings.Index(writtenText, key)
		if keyIndex <= previousIndex {
			t.Errorf("expected %q after the previous top-level key (index %d, previous %d)", key, keyIndex, previousIndex)
		}
		previousIndex = keyIndex
	}

	var document map[string]any
	if err := yaml.Unmarshal(writtenBytes, &document); err != nil {
		t.Fatalf("written spec is not YAML: %v", err)
	}
	edges, isList := document["edges"].([]any)
	if !isList || len(edges) == 0 {
		t.Fatalf("expected edges to be a list, got %#v", document["edges"])
	}
	for index, edge := range edges {
		endpoints, isPair := edge.([]any)
		if !isPair || len(endpoints) != 2 {
			t.Errorf("edge %d is not a two-item list: %#v", index, edge)
		}
	}
}

// T03 (R02, E20): an empty list comes back empty after a round trip.
func TestSaveSpecThenFindSpecKeepsAnEmptyListEmpty(t *testing.T) {
	repository := designrepositories.NewSpecRepository(storage.NewMemoryFileStore())
	savedSpec := &designmodels.WorkflowSpec{
		Version: 1, ID: "demo", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: "manual"},
		Secrets: []string{},
		Nodes:   []designmodels.SpecNode{{ID: "fetch", Kind: "transform"}},
	}

	saveError := repository.SaveSpec(testSpecPath, savedSpec)
	reloadedSpec, findError := repository.FindSpec(testSpecPath)

	if saveError != nil || findError != nil {
		t.Fatalf("expected no errors, got save %v and find %v", saveError, findError)
	}
	if len(reloadedSpec.Secrets) != 0 {
		t.Errorf("expected no secrets, got %v", reloadedSpec.Secrets)
	}
	if reloadedSpec.ID != "demo" || len(reloadedSpec.Nodes) != 1 {
		t.Errorf("unexpected reloaded spec %+v", reloadedSpec)
	}
}

// T04 (R05, E02–E06): malformed files give a *SpecDecodeError that names the path and the reason.
func TestFindSpecRejectsMalformedFiles(t *testing.T) {
	testCases := []struct {
		name           string
		content        func(t *testing.T) []byte
		expectedReason string
		expectedCause  error
	}{
		{"comment only", testdataContent("broken_empty.yaml"), "the file is empty", sharedrepositories.ErrEmptyYAMLDocument},
		{"not yaml", testdataContent("broken_not_yaml.yaml"), "line", nil},
		{"two documents", testdataContent("broken_two_documents.yaml"), "must hold exactly one YAML document", sharedrepositories.ErrMultipleYAMLDocuments},
		{"unknown field", testdataContent("broken_unknown_field.yaml"), "field effect not found", nil},
		{"duplicate key", textContent("version: 1\nversion: 1\nid: demo\n"), "already defined at line", nil},
		{"edge with three items", textContent("version: 1\nedges:\n  - [a, b, c]\n"), "want 2 elements", nil},
		{"edge with one item", textContent("version: 1\nedges:\n  - [a]\n"), "want 2 elements", nil},
		{"version 2 with a new field", textContent("version: 2\nnewthing: 1\n"), "field newthing not found", nil},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := newSpecRepositoryWithContent(t, testCase.content(t))

			spec, err := repository.FindSpec(testSpecPath)

			assertSpecDecodeError(t, spec, err, testCase.expectedReason)
			if testCase.expectedCause != nil && !errors.Is(err, testCase.expectedCause) {
				t.Errorf("expected the codec error %v to stay the cause, got %v", testCase.expectedCause, err)
			}
		})
	}
}

// testdataContent returns a content function that reads one test-data file.
func testdataContent(fileName string) func(t *testing.T) []byte {
	return func(t *testing.T) []byte {
		t.Helper()
		return testutil.SpecTestdata(t, fileName)
	}
}

// textContent returns a content function that gives the text as bytes.
func textContent(text string) func(t *testing.T) []byte {
	return func(t *testing.T) []byte {
		t.Helper()
		return []byte(text)
	}
}

// assertSpecDecodeError checks that err is a *SpecDecodeError for testSpecPath whose message has the reason.
func assertSpecDecodeError(t *testing.T, spec *designmodels.WorkflowSpec, err error, expectedReason string) {
	t.Helper()

	if spec != nil {
		t.Errorf("expected no spec, got %+v", spec)
	}
	var decodeError *designrepositories.SpecDecodeError
	if !errors.As(err, &decodeError) {
		t.Fatalf("expected *SpecDecodeError, got %T: %v", err, err)
	}
	if decodeError.Path != testSpecPath {
		t.Errorf("expected path %q, got %q", testSpecPath, decodeError.Path)
	}
	if decodeError.Unwrap() == nil {
		t.Error("expected the decoder error to be kept as the cause")
	}
	if !strings.HasPrefix(decodeError.Error(), testSpecPath+": ") {
		t.Errorf("expected the message to start with %q, got %q", testSpecPath+": ", decodeError.Error())
	}
	if !strings.Contains(decodeError.Error(), expectedReason) {
		t.Errorf("expected the message to contain %q, got %q", expectedReason, decodeError.Error())
	}
}

// T05 (R06, E20, E23): a failed write returns the storage error unchanged and keeps the old bytes.
func TestSaveSpecReturnsTheStorageErrorAndKeepsTheOldFile(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	oldBytes := []byte("version: 1\nid: old\n")
	if err := memoryStore.WriteFile(testSpecPath, oldBytes); err != nil {
		t.Fatalf("could not write the old file: %v", err)
	}
	repository := designrepositories.NewSpecRepository(specWriteFailingFileStore{MemoryFileStore: memoryStore})

	err := repository.SaveSpec(testSpecPath, findTestdataSpec(t, "x_posting_valid.yaml"))

	if !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected testutil.ErrDiskFull unchanged, got %v", err)
	}
	currentBytes, readError := memoryStore.ReadFile(testSpecPath)
	if readError != nil {
		t.Fatalf("could not read the old spec back: %v", readError)
	}
	if !bytes.Equal(currentBytes, oldBytes) {
		t.Errorf("expected the old bytes to stay, got %q", currentBytes)
	}
}

// T31 (R05, E03, E08): a value of the wrong type is malformed, never a panic or a problem list.
func TestFindSpecRejectsValuesOfTheWrongType(t *testing.T) {
	testCases := []struct {
		name    string
		content string
	}{
		{"top-level list", "- a\n- b\n"},
		{"top-level scalar", "hello\n"},
		{"trigger is text", "version: 1\ntrigger: x\n"},
		{"nodes is a number", "version: 1\nnodes: 5\n"},
		{"version is a string", "version: \"1\"\n"},
		{"version overflows", "version: 99999999999999999999999\n"},
		{"edge is text", "version: 1\nedges:\n  - a\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := newSpecRepositoryWithContent(t, []byte(testCase.content))

			spec, err := repository.FindSpec(testSpecPath)

			assertSpecDecodeError(t, spec, err, "cannot unmarshal")
		})
	}
}

// T32 (R05, D02, E04): an alias bomb and very deep nesting are malformed and fail fast.
func TestFindSpecRejectsAliasBombsAndDeepNesting(t *testing.T) {
	testCases := []struct {
		name           string
		content        string
		expectedReason string
	}{
		{"alias bomb", aliasBombSpecText(), "excessive aliasing"},
		{"deep nesting", deeplyNestedSpecText(), "exceeded max depth"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := newSpecRepositoryWithContent(t, []byte(testCase.content))

			spec, err := repository.FindSpec(testSpecPath)

			assertSpecDecodeError(t, spec, err, testCase.expectedReason)
		})
	}
}

// aliasBombSpecText builds schemas where each level repeats the level below ten times (10^9 nodes when expanded).
func aliasBombSpecText() string {
	var builder strings.Builder
	builder.WriteString("version: 1\nschemas:\n  A0: &a0 {type: string}\n")
	for level := 1; level <= 9; level++ {
		fmt.Fprintf(&builder, "  A%d: &a%d {type: object, properties: {", level, level)
		for propertyIndex := 0; propertyIndex < 10; propertyIndex++ {
			if propertyIndex > 0 {
				builder.WriteString(", ")
			}
			fmt.Fprintf(&builder, "p%d: *a%d", propertyIndex, level-1)
		}
		builder.WriteString("}}\n")
	}
	return builder.String()
}

// deeplyNestedSpecText builds one schema whose items are nested 20000 levels deep.
func deeplyNestedSpecText() string {
	const nestingDepth = 20000
	opening := strings.Repeat("{type: array, items: ", nestingDepth)
	closing := strings.Repeat("}", nestingDepth)
	return "version: 1\nschemas:\n  A: " + opening + "{type: string}" + closing + "\n"
}

// T33 (R05, E09): a byte order mark and CRLF line endings load the same spec; tabs and bad bytes are malformed.
func TestFindSpecHandlesByteOrderMarksLineEndingsAndBadBytes(t *testing.T) {
	plainBytes := testutil.SpecTestdata(t, "x_posting_valid.yaml")
	plainSpec := findTestdataSpec(t, "x_posting_valid.yaml")
	byteOrderMark := []byte("\xef\xbb\xbf")
	windowsBytes := append(append([]byte{}, byteOrderMark...), bytes.ReplaceAll(plainBytes, []byte("\n"), []byte("\r\n"))...)

	windowsSpec, err := newSpecRepositoryWithContent(t, windowsBytes).FindSpec(testSpecPath)

	if err != nil {
		t.Fatalf("expected a BOM and CRLF file to load, got %v", err)
	}
	if !reflect.DeepEqual(windowsSpec, plainSpec) {
		t.Errorf("expected the same spec as the plain file, got %+v", windowsSpec)
	}

	malformedCases := []struct {
		name           string
		content        string
		expectedReason string
	}{
		{"tab indentation", "version: 1\nnodes:\n\t- id: fetch\n", "line 3"},
		{"invalid utf-8", "version: 1\nid: a\xffb\n", "UTF-8"},
		{"nul byte", "version: 1\nid: a\x00b\n", "control characters"},
	}
	for _, testCase := range malformedCases {
		t.Run(testCase.name, func(t *testing.T) {
			repository := newSpecRepositoryWithContent(t, []byte(testCase.content))

			spec, err := repository.FindSpec(testSpecPath)

			assertSpecDecodeError(t, spec, err, testCase.expectedReason)
		})
	}
}

// T36 (R02, E21): saving twice gives the same bytes, a zero minLength survives, and a new folder is created.
func TestSaveSpecWritesStableBytesAndKeepsZeroLengths(t *testing.T) {
	rootDirectory := t.TempDir()
	repository := designrepositories.NewSpecRepository(storage.NewLocalFileStore(rootDirectory))
	zeroLength := 0
	savedSpec := findTestdataSpec(t, "x_posting_valid.yaml")
	draftPost := savedSpec.Schemas["DraftPost"]
	draftPost.MinLength = &zeroLength
	savedSpec.Schemas["DraftPost"] = draftPost
	variantPath := "variants/a/spec.yaml"

	firstError := repository.SaveSpec(variantPath, savedSpec)
	firstBytes, firstReadError := os.ReadFile(filepath.Join(rootDirectory, "runs", "current", "work", "variants", "a", "spec.yaml"))
	secondError := repository.SaveSpec(variantPath, savedSpec)
	secondBytes, secondReadError := os.ReadFile(filepath.Join(rootDirectory, "runs", "current", "work", "variants", "a", "spec.yaml"))
	reloadedSpec, findError := repository.FindSpec(variantPath)

	if firstError != nil || secondError != nil || findError != nil {
		t.Fatalf("expected no errors, got %v, %v, %v", firstError, secondError, findError)
	}
	if firstReadError != nil || secondReadError != nil {
		t.Fatalf("could not read the saved spec back: %v, %v", firstReadError, secondReadError)
	}
	if len(firstBytes) == 0 || !bytes.Equal(firstBytes, secondBytes) {
		t.Errorf("expected two saves to write the same non-empty bytes")
	}
	reloadedMinLength := reloadedSpec.Schemas["DraftPost"].MinLength
	if reloadedMinLength == nil || *reloadedMinLength != 0 {
		t.Errorf("expected minLength 0 to survive the round trip, got %v", reloadedMinLength)
	}
}

// T38 (R02, E22): saving a nil spec returns an error and writes nothing.
func TestSaveSpecWithANilSpecReturnsAnErrorAndWritesNothing(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := designrepositories.NewSpecRepository(fileStore)

	err := repository.SaveSpec(testSpecPath, nil)

	if err == nil {
		t.Fatal("expected an error for a nil spec")
	}
	exists, existsError := fileStore.FileExists(testSpecPath)
	if existsError != nil {
		t.Fatalf("could not check for the spec file: %v", existsError)
	}
	if exists {
		t.Error("expected no file to be written")
	}
}
