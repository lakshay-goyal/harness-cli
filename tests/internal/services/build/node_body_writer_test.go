package build_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// nodeBodyTestSpecHash is the spec hash every writer test marks bodies with (64 lowercase hex).
var nodeBodyTestSpecHash = "3fa9c1d2e4b5" + strings.Repeat("0", 52)

// nodeBodyTestOtherSpecHash is a different spec hash, as after the spec changed.
var nodeBodyTestOtherSpecHash = strings.Repeat("f", 64)

// nodeBodyDefaultAllowlist is the builder profile's default write allowlist (S08).
var nodeBodyDefaultAllowlist = []string{"src/nodes/*/body.ts", "prompts/**"}

// nodeBodyDraftNode is the x-posting llm node.
func nodeBodyDraftNode() designmodels.SpecNode {
	return designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Prompt: "prompts/draft.md@3", Covers: []string{"SC3"}}
}

// nodeBodyGuardNode is the x-posting check node.
func nodeBodyGuardNode() designmodels.SpecNode {
	return designmodels.SpecNode{ID: "guard", Kind: designmodels.NodeKindCheck, Covers: []string{"SC2"}}
}

// nodeBodyShapeNode is a transform node.
func nodeBodyShapeNode() designmodels.SpecNode {
	return designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform}
}

// nodeBodyAnswer returns a builder answer with exactly the four fields.
func nodeBodyAnswer(t *testing.T, nodeID string, bodyText string, promptText string, notes string) json.RawMessage {
	t.Helper()

	answer, err := json.Marshal(map[string]any{
		"node_id": nodeID, "body_ts": bodyText, "prompt_md": promptText, "notes": notes,
		"plan": map[string]any{
			"plan":      []any{map[string]any{"step": "implement", "serves": []string{"R1", "R2", "R3"}, "because": "writes the one function"}},
			"conflicts": []any{}, "missing": []any{},
		},
	})
	if err != nil {
		t.Fatalf("could not build the answer: %v", err)
	}
	return answer
}

// nodeBodyRecordingFileStore is a memory store that keeps every path written, in order.
type nodeBodyRecordingFileStore struct {
	*storage.MemoryFileStore
	writtenPaths []string
}

// WriteFile records the path and writes into memory.
func (store *nodeBodyRecordingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// nodeBodyPathFailingFileStore is a memory store whose writes fail for one path only.
type nodeBodyPathFailingFileStore struct {
	*storage.MemoryFileStore
	failingPath string
}

// WriteFile fails for failingPath and writes every other path into memory.
func (store *nodeBodyPathFailingFileStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == store.failingPath {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// nodeBodyReadFile reads a file that must exist.
func nodeBodyReadFile(t *testing.T, fileStore types.FileStore, path string) string {
	t.Helper()

	content, err := fileStore.ReadFile(path)
	if err != nil {
		t.Fatalf("could not read %s: %v", path, err)
	}
	return string(content)
}

// nodeBodyRequireNoFile fails the test when the path exists.
func nodeBodyRequireNoFile(t *testing.T, fileStore types.FileStore, path string) {
	t.Helper()

	exists, err := fileStore.FileExists(path)
	if err != nil {
		t.Fatalf("could not check %s: %v", path, err)
	}
	if exists {
		t.Errorf("expected no file at %s", path)
	}
}

// nodeBodyCollectKeys adds every object key found anywhere in a decoded JSON value.
func nodeBodyCollectKeys(value any, keys map[string]bool) {
	switch typedValue := value.(type) {
	case map[string]any:
		for key, child := range typedValue {
			keys[key] = true
			nodeBodyCollectKeys(child, keys)
		}
	case []any:
		for _, child := range typedValue {
			nodeBodyCollectKeys(child, keys)
		}
	}
}

// T01 (R11, D04): the embedded schema is strict and uses only keywords strict structured outputs accept.
func TestNodeBodySchemaIsStrictAndUsesOnlySupportedKeywords(t *testing.T) {
	var schema map[string]any

	err := json.Unmarshal(assets.NodeBodySchemaJSON, &schema)

	if err != nil {
		t.Fatalf("the schema is not valid JSON: %v", err)
	}
	if schema["type"] != "object" || !isJSONFalse(schema["additionalProperties"]) {
		t.Errorf("expected an object with additionalProperties false, got type %v and additionalProperties %v", schema["type"], schema["additionalProperties"])
	}
	expectedFields := []any{"node_id", "body_ts", "prompt_md", "notes"}
	anyOf, hasAnyOf := schema["anyOf"].([]any)
	if !hasAnyOf || len(anyOf) != 2 {
		t.Fatalf("expected anyOf with the unknown escape and the full required answer, got %v", schema["anyOf"])
	}
	fullBranch, _ := anyOf[1].(map[string]any)
	if !reflect.DeepEqual(fullBranch["required"], []any{"node_id", "body_ts", "prompt_md", "notes", "plan"}) {
		t.Errorf("expected the full answer branch to require the plan, got %v", fullBranch["required"])
	}
	unknownBranch, _ := anyOf[0].(map[string]any)
	if !reflect.DeepEqual(unknownBranch["required"], []any{"unknown"}) {
		t.Errorf("expected the unknown branch to accept only unknown, got %v", unknownBranch["required"])
	}
	properties, isObject := schema["properties"].(map[string]any)
	if !isObject || len(properties) != len(expectedFields)+3 {
		t.Fatalf("expected four fields plus unknown, plan and problems properties, got %v", schema["properties"])
	}
	if _, found := properties["unknown"]; !found {
		t.Errorf("expected the unknown escape property")
	}
	if _, found := properties["plan"]; !found {
		t.Errorf("expected the plan property")
	}
	if _, found := properties["problems"]; !found {
		t.Errorf("expected the optional problems property")
	}
	for _, field := range expectedFields {
		property, isProperty := properties[field.(string)].(map[string]any)
		if !isProperty || property["type"] != "string" {
			t.Errorf("expected %v to be a string property, got %v", field, properties[field.(string)])
		}
	}
	keys := map[string]bool{}
	nodeBodyCollectKeys(schema, keys)
	for _, forbiddenKeyword := range []string{"minLength", "maxLength", "pattern", "$ref", "format", "enum"} {
		if keys[forbiddenKeyword] {
			t.Errorf("the schema must not use %q", forbiddenKeyword)
		}
	}
}

// T02 (R11, R12; finder E19–E24): each §4.3 rule gives its exact problem text; boundaries count bytes;
// blank means whitespace only; when several rules break, the first rule in §4.3 order is reported.
func TestParseNodeBodyOutputChecksEveryRule(t *testing.T) {
	const decoderProblemPrefix = "the answer is not the node_body JSON object: "
	validBody := "export async function run(input) { return input; }\n"
	validPrompt := "Write one post in the brand voice.\n"
	testCases := []struct {
		name            string
		raw             json.RawMessage
		node            designmodels.SpecNode
		expectedProblem string // "" means the answer is valid
		problemIsPrefix bool
	}{
		{name: "valid llm answer", raw: nodeBodyAnswer(t, "draft", validBody, validPrompt, "ok"), node: nodeBodyDraftNode()},
		{name: "valid transform answer", raw: nodeBodyAnswer(t, "shape", validBody, "", ""), node: nodeBodyShapeNode()},
		{name: "not json", raw: json.RawMessage(`not json`), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "empty answer", raw: json.RawMessage(``), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "null answer", raw: json.RawMessage(`null`), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "array answer", raw: json.RawMessage(`[]`), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "extra field", raw: json.RawMessage(`{"node_id":"draft","body_ts":"x","prompt_md":"p","notes":"","path":"src/workflow.ts"}`), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "missing field", raw: json.RawMessage(`{"node_id":"draft","body_ts":"x","prompt_md":"p"}`), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "trailing data", raw: json.RawMessage(`{"node_id":"draft","body_ts":"x","prompt_md":"p","notes":""} {}`), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "wrong json type", raw: json.RawMessage(`{"node_id":"draft","body_ts":5,"prompt_md":"p","notes":""}`), node: nodeBodyDraftNode(), expectedProblem: decoderProblemPrefix, problemIsPrefix: true},
		{name: "other node id", raw: nodeBodyAnswer(t, "guard", validBody, validPrompt, ""), node: nodeBodyDraftNode(), expectedProblem: `node_id must be "draft", got "guard"`},
		{name: "blank body", raw: nodeBodyAnswer(t, "draft", "", validPrompt, ""), node: nodeBodyDraftNode(), expectedProblem: "body_ts is empty"},
		{name: "whitespace body", raw: nodeBodyAnswer(t, "draft", "  \n\t", validPrompt, ""), node: nodeBodyDraftNode(), expectedProblem: "body_ts is empty"},
		{name: "body at the limit", raw: nodeBodyAnswer(t, "shape", strings.Repeat("a", 65536), "", ""), node: nodeBodyShapeNode()},
		{name: "body over the limit", raw: nodeBodyAnswer(t, "shape", strings.Repeat("a", 65537), "", ""), node: nodeBodyShapeNode(), expectedProblem: "body_ts is 65537 bytes; the limit is 65536"},
		{name: "nul in body", raw: nodeBodyAnswer(t, "draft", "x\x00y", validPrompt, ""), node: nodeBodyDraftNode(), expectedProblem: "body_ts is not valid text"},
		{name: "nul in prompt", raw: nodeBodyAnswer(t, "draft", validBody, "p\x00q", ""), node: nodeBodyDraftNode(), expectedProblem: "prompt_md is not valid text"},
		{name: "nul in notes", raw: nodeBodyAnswer(t, "draft", validBody, validPrompt, "n\x00"), node: nodeBodyDraftNode(), expectedProblem: "notes is not valid text"},
		{name: "llm without prompt", raw: nodeBodyAnswer(t, "draft", validBody, "", ""), node: nodeBodyDraftNode(), expectedProblem: "prompt_md is empty; llm nodes need a prompt"},
		{name: "llm with whitespace prompt", raw: nodeBodyAnswer(t, "draft", validBody, " \n ", ""), node: nodeBodyDraftNode(), expectedProblem: "prompt_md is empty; llm nodes need a prompt"},
		{name: "prompt at the limit", raw: nodeBodyAnswer(t, "draft", validBody, strings.Repeat("p", 32768), ""), node: nodeBodyDraftNode()},
		{name: "prompt over the limit", raw: nodeBodyAnswer(t, "draft", validBody, strings.Repeat("p", 32769), ""), node: nodeBodyDraftNode(), expectedProblem: "prompt_md is 32769 bytes; the limit is 32768"},
		{name: "prompt for a transform", raw: nodeBodyAnswer(t, "shape", validBody, "x", ""), node: nodeBodyShapeNode(), expectedProblem: "prompt_md must be empty for a transform node"},
		{name: "prompt for a check", raw: nodeBodyAnswer(t, "guard", validBody, "x", ""), node: nodeBodyGuardNode(), expectedProblem: "prompt_md must be empty for a check node"},
		{name: "notes at the limit", raw: nodeBodyAnswer(t, "shape", validBody, "", strings.Repeat("n", 2000)), node: nodeBodyShapeNode()},
		{name: "notes over the limit", raw: nodeBodyAnswer(t, "shape", validBody, "", strings.Repeat("n", 2001)), node: nodeBodyShapeNode(), expectedProblem: "notes is 2001 bytes; the limit is 2000"},
		{name: "notes counted in bytes", raw: nodeBodyAnswer(t, "shape", validBody, "", strings.Repeat("é", 1001)), node: nodeBodyShapeNode(), expectedProblem: "notes is 2002 bytes; the limit is 2000"},
		{name: "first broken rule wins", raw: nodeBodyAnswer(t, "guard", "", "", strings.Repeat("n", 2001)), node: nodeBodyDraftNode(), expectedProblem: `node_id must be "draft", got "guard"`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output, err := build.ParseNodeBodyOutput(testCase.raw, testCase.node)

			if testCase.expectedProblem == "" {
				if err != nil {
					t.Fatalf("expected a valid answer, got %v", err)
				}
				if output.NodeID != testCase.node.ID {
					t.Errorf("expected node id %q, got %q", testCase.node.ID, output.NodeID)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected problem %q, got a valid answer", testCase.expectedProblem)
			}
			if testCase.problemIsPrefix && !strings.HasPrefix(err.Error(), testCase.expectedProblem) {
				t.Errorf("expected a problem starting with %q, got %q", testCase.expectedProblem, err.Error())
			}
			if !testCase.problemIsPrefix && err.Error() != testCase.expectedProblem {
				t.Errorf("expected problem %q, got %q", testCase.expectedProblem, err.Error())
			}
		})
	}
}

// T03 (R14; finder E10): bodies and prompts match, nothing else does; "<dir>/**" is a prefix rule; a path with a
// ".." part, an absolute path or a bad pattern never matches.
func TestMatchesWriteAllowlistMatchesBodiesAndPromptsOnly(t *testing.T) {
	testCases := []struct {
		name          string
		relativePath  string
		patterns      []string
		expectedMatch bool
	}{
		{name: "body", relativePath: "src/nodes/draft/body.ts", patterns: nodeBodyDefaultAllowlist, expectedMatch: true},
		{name: "prompt", relativePath: "prompts/draft.md", patterns: nodeBodyDefaultAllowlist, expectedMatch: true},
		{name: "deep prompt under the prefix", relativePath: "prompts/sub/deep.md", patterns: nodeBodyDefaultAllowlist, expectedMatch: true},
		{name: "templated node file", relativePath: "src/nodes/draft/node.ts", patterns: nodeBodyDefaultAllowlist},
		{name: "workflow file", relativePath: "src/workflow.ts", patterns: nodeBodyDefaultAllowlist},
		{name: "generated test", relativePath: "tests/nodes/draft.test.ts", patterns: nodeBodyDefaultAllowlist},
		{name: "fixture", relativePath: "tests/fixtures/guard/mutants/duplicate_post.json", patterns: nodeBodyDefaultAllowlist},
		{name: "parent folder", relativePath: "../x", patterns: nodeBodyDefaultAllowlist},
		{name: "forge state", relativePath: ".forge/state.json", patterns: nodeBodyDefaultAllowlist},
		{name: "the prefix folder itself", relativePath: "prompts", patterns: nodeBodyDefaultAllowlist},
		{name: "a folder that only starts like the prefix", relativePath: "promptsX/a.md", patterns: nodeBodyDefaultAllowlist},
		{name: "dot-dot after the prefix", relativePath: "prompts/../src/workflow.ts", patterns: nodeBodyDefaultAllowlist},
		{name: "dot-dot as the star part", relativePath: "src/nodes/../body.ts", patterns: nodeBodyDefaultAllowlist},
		{name: "absolute path", relativePath: "/prompts/a.md", patterns: nodeBodyDefaultAllowlist},
		{name: "windows separators", relativePath: `src\nodes\draft\body.ts`, patterns: nodeBodyDefaultAllowlist},
		{name: "bad pattern", relativePath: "[", patterns: []string{"["}},
		{name: "no patterns", relativePath: "src/nodes/draft/body.ts", patterns: nil},
		{name: "narrowed list", relativePath: "prompts/draft.md", patterns: []string{"src/nodes/*/body.ts"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualMatch := build.MatchesWriteAllowlist(testCase.relativePath, testCase.patterns)

			if actualMatch != testCase.expectedMatch {
				t.Errorf("expected %v for %q with %v, got %v", testCase.expectedMatch, testCase.relativePath, testCase.patterns, actualMatch)
			}
		})
	}
}

// T04 (R04, R14, E03; finder E08): a narrowed or empty allowlist, or a node id that leaves the folder, is refused
// with ErrBuildWriteNotAllowed (exit 2) and nothing is written.
func TestNodeBodyWriterRefusesPathsOutsideTheAllowlist(t *testing.T) {
	testCases := []struct {
		name         string
		allowlist    []string
		node         designmodels.SpecNode
		output       buildmodels.NodeBodyOutput
		expectedPath string
	}{
		{
			name: "narrowed list and an llm node", allowlist: []string{"src/nodes/*/body.ts"}, node: nodeBodyDraftNode(),
			output: buildmodels.NodeBodyOutput{NodeID: "draft", BodyTS: "body", PromptMD: "prompt"}, expectedPath: "prompts/draft.md",
		},
		{
			name: "empty list", allowlist: []string{}, node: nodeBodyShapeNode(),
			output: buildmodels.NodeBodyOutput{NodeID: "shape", BodyTS: "body"}, expectedPath: "src/nodes/shape/body.ts",
		},
		{
			name: "node id leaving the folder", allowlist: nodeBodyDefaultAllowlist, node: designmodels.SpecNode{ID: "../escape", Kind: designmodels.NodeKindTransform},
			output: buildmodels.NodeBodyOutput{NodeID: "../escape", BodyTS: "body"}, expectedPath: "src/nodes/../escape/body.ts",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectStore := &nodeBodyRecordingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
			writer := build.NewNodeBodyWriter(projectStore, testCase.allowlist)

			_, pathsError := writer.PathsFor(testCase.node)
			_, writeError := writer.WriteNodeBody(testCase.node, testCase.output, nodeBodyTestSpecHash)

			for _, err := range []error{pathsError, writeError} {
				var notAllowedError *builderrors.ErrBuildWriteNotAllowed
				if !errors.As(err, &notAllowedError) {
					t.Fatalf("expected ErrBuildWriteNotAllowed, got %v", err)
				}
				if notAllowedError.Path != testCase.expectedPath {
					t.Errorf("expected path %q, got %q", testCase.expectedPath, notAllowedError.Path)
				}
				if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
					t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
				}
			}
			if len(projectStore.writtenPaths) != 0 {
				t.Errorf("expected nothing written, got %v", projectStore.writtenPaths)
			}
		})
	}
}

// T05 (R13): an llm node gets its prompt and then its marked body; a transform node gets only the body.
func TestNodeBodyWriterWritesPromptThenMarkedBody(t *testing.T) {
	projectStore := &nodeBodyRecordingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	writer := build.NewNodeBodyWriter(projectStore, nodeBodyDefaultAllowlist)
	draftOutput := buildmodels.NodeBodyOutput{NodeID: "draft", BodyTS: "export const draft = 1;\n", PromptMD: "Write one post.\n"}
	shapeOutput := buildmodels.NodeBodyOutput{NodeID: "shape", BodyTS: "export const shape = 1;\n"}

	draftPaths, draftError := writer.WriteNodeBody(nodeBodyDraftNode(), draftOutput, nodeBodyTestSpecHash)
	shapePaths, shapeError := writer.WriteNodeBody(nodeBodyShapeNode(), shapeOutput, nodeBodyTestSpecHash)

	if draftError != nil || shapeError != nil {
		t.Fatalf("expected no errors, got %v and %v", draftError, shapeError)
	}
	if !reflect.DeepEqual(draftPaths, []string{"prompts/draft.md", "src/nodes/draft/body.ts"}) {
		t.Errorf("unexpected draft paths %v", draftPaths)
	}
	if !reflect.DeepEqual(shapePaths, []string{"src/nodes/shape/body.ts"}) {
		t.Errorf("unexpected shape paths %v", shapePaths)
	}
	expectedOrder := []string{"prompts/draft.md", "src/nodes/draft/body.ts", "src/nodes/shape/body.ts"}
	if !reflect.DeepEqual(projectStore.writtenPaths, expectedOrder) {
		t.Errorf("expected writes in order %v, got %v", expectedOrder, projectStore.writtenPaths)
	}
	if prompt := nodeBodyReadFile(t, projectStore, "prompts/draft.md"); prompt != draftOutput.PromptMD {
		t.Errorf("expected the prompt as answered, got %q", prompt)
	}
	expectedMarker := "// forge:builder node=draft spec=" + nodeBodyTestSpecHash
	if build.BuilderMarkerLine("draft", nodeBodyTestSpecHash) != expectedMarker {
		t.Errorf("expected marker %q, got %q", expectedMarker, build.BuilderMarkerLine("draft", nodeBodyTestSpecHash))
	}
	if body := nodeBodyReadFile(t, projectStore, "src/nodes/draft/body.ts"); body != expectedMarker+"\n"+draftOutput.BodyTS {
		t.Errorf("expected the marker line then the body, got %q", body)
	}
	nodeBodyRequireNoFile(t, projectStore, "prompts/shape.md")
	if build.NodeBodyPath("guard") != "src/nodes/guard/body.ts" || build.NodePromptPath("guard") != "prompts/guard.md" {
		t.Errorf("unexpected paths %q and %q", build.NodeBodyPath("guard"), build.NodePromptPath("guard"))
	}
}

// T06 (R15, E20): write and read failures become typed errors (exit 1) that keep the path and the cause; a missing
// body or prompt is not an error.
func TestNodeBodyWriterReturnsSavingAndLoadingErrors(t *testing.T) {
	draftOutput := buildmodels.NodeBodyOutput{NodeID: "draft", BodyTS: "body", PromptMD: "prompt"}

	t.Run("every write fails", func(t *testing.T) {
		writer := build.NewNodeBodyWriter(testutil.FailingFileStore{}, nodeBodyDefaultAllowlist)

		_, err := writer.WriteNodeBody(nodeBodyDraftNode(), draftOutput, nodeBodyTestSpecHash)

		var savingError *builderrors.ErrSavingNodeBody
		if !errors.As(err, &savingError) || savingError.Path != "prompts/draft.md" {
			t.Fatalf("expected ErrSavingNodeBody for prompts/draft.md, got %v", err)
		}
		if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected the cause kept and exit 1, got %v (exit %d)", err, sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("body write fails after the prompt was written", func(t *testing.T) {
		projectStore := &nodeBodyPathFailingFileStore{MemoryFileStore: storage.NewMemoryFileStore(), failingPath: "src/nodes/draft/body.ts"}
		writer := build.NewNodeBodyWriter(projectStore, nodeBodyDefaultAllowlist)

		_, err := writer.WriteNodeBody(nodeBodyDraftNode(), draftOutput, nodeBodyTestSpecHash)

		var savingError *builderrors.ErrSavingNodeBody
		if !errors.As(err, &savingError) || savingError.Path != "src/nodes/draft/body.ts" {
			t.Fatalf("expected ErrSavingNodeBody for the body, got %v", err)
		}
		if prompt := nodeBodyReadFile(t, projectStore, "prompts/draft.md"); prompt != "prompt" {
			t.Errorf("expected the prompt to stay written, got %q", prompt)
		}
		_, marked, readError := writer.CurrentBody("draft", nodeBodyTestSpecHash)
		if readError != nil || marked {
			t.Errorf("expected an unmarked body so a re-run rebuilds, got marked %v and %v", marked, readError)
		}
	})

	t.Run("missing body and prompt", func(t *testing.T) {
		writer := build.NewNodeBodyWriter(storage.NewMemoryFileStore(), nodeBodyDefaultAllowlist)

		bodyText, marked, bodyError := writer.CurrentBody("draft", nodeBodyTestSpecHash)
		promptText, promptError := writer.CurrentPrompt("draft")

		if bodyText != "" || marked || bodyError != nil {
			t.Errorf(`expected "", false, nil for a missing body, got %q, %v, %v`, bodyText, marked, bodyError)
		}
		if promptText != "" || promptError != nil {
			t.Errorf(`expected "", nil for a missing prompt, got %q, %v`, promptText, promptError)
		}
	})

	t.Run("unreadable body and prompt", func(t *testing.T) {
		writer := build.NewNodeBodyWriter(testutil.UnreadableSpecFileStore{FileStore: storage.NewMemoryFileStore()}, nodeBodyDefaultAllowlist)

		_, _, bodyError := writer.CurrentBody("draft", nodeBodyTestSpecHash)
		_, promptError := writer.CurrentPrompt("draft")

		expectedPaths := []string{"src/nodes/draft/body.ts", "prompts/draft.md"}
		for index, err := range []error{bodyError, promptError} {
			var loadingError *builderrors.ErrLoadingNodeBody
			if !errors.As(err, &loadingError) || loadingError.Path != expectedPaths[index] {
				t.Fatalf("expected ErrLoadingNodeBody for %s, got %v", expectedPaths[index], err)
			}
			if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected the cause kept and exit 1, got %v", err)
			}
		}
	})
}

// T07 (R08; finder E36): only a first line that is exactly the marker for this node and this spec hash counts.
func TestNodeBodyWriterCurrentBodyRecognisesTheMarker(t *testing.T) {
	marker := "// forge:builder node=draft spec=" + nodeBodyTestSpecHash
	testCases := []struct {
		name           string
		content        string
		expectedMarked bool
	}{
		{name: "same hash", content: marker + "\nexport const draft = 1;\n", expectedMarked: true},
		{name: "other hash", content: "// forge:builder node=draft spec=" + nodeBodyTestOtherSpecHash + "\nexport const draft = 1;\n"},
		{name: "s34 stub", content: "// body of draft\nexport const draft = 1;\n"},
		{name: "other node id", content: "// forge:builder node=guard spec=" + nodeBodyTestSpecHash + "\nbody\n"},
		{name: "short hash", content: "// forge:builder node=draft spec=" + nodeBodyTestSpecHash[:12] + "\nbody\n"},
		{name: "marker on the second line", content: "// header\n" + marker + "\nbody\n"},
		{name: "byte order mark first", content: "\xef\xbb\xbf" + marker + "\nbody\n"},
		{name: "windows line ending", content: marker + "\r\nbody\r\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectStore := storage.NewMemoryFileStore()
			if err := projectStore.WriteFile("src/nodes/draft/body.ts", []byte(testCase.content)); err != nil {
				t.Fatalf("could not write the body: %v", err)
			}
			writer := build.NewNodeBodyWriter(projectStore, nodeBodyDefaultAllowlist)

			bodyText, marked, err := writer.CurrentBody("draft", nodeBodyTestSpecHash)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if marked != testCase.expectedMarked {
				t.Errorf("expected marked %v, got %v", testCase.expectedMarked, marked)
			}
			if !strings.Contains(bodyText, "body") && !strings.Contains(bodyText, "draft") {
				t.Errorf("expected the body text back, got %q", bodyText)
			}
		})
	}
}

// T29 (R07, R18, D05, D14; finder E16): over the 11 S05 kinds and one unknown kind, L1 tests exist exactly for the
// kinds S39 generates test files for, bodies for the five body kinds, prompts for llm only.
func TestNodeKindHasL1TestsMatchesTheGeneratedKinds(t *testing.T) {
	testCases := []struct {
		kind               string
		expectedL1Tests    bool
		expectedBody       bool
		expectedPromptFile bool
	}{
		{kind: designmodels.NodeKindTrigger, expectedL1Tests: true},
		{kind: designmodels.NodeKindAction, expectedL1Tests: true},
		{kind: designmodels.NodeKindLLM, expectedBody: true, expectedPromptFile: true},
		{kind: designmodels.NodeKindAgent, expectedBody: true},
		{kind: designmodels.NodeKindTransform, expectedL1Tests: true, expectedBody: true},
		{kind: designmodels.NodeKindCheck, expectedL1Tests: true, expectedBody: true},
		{kind: designmodels.NodeKindBranch, expectedBody: true},
		{kind: designmodels.NodeKindMap, expectedL1Tests: true},
		{kind: designmodels.NodeKindWait, expectedL1Tests: true},
		{kind: designmodels.NodeKindHuman, expectedL1Tests: true},
		{kind: designmodels.NodeKindStore, expectedL1Tests: true},
		{kind: "webhook_reply"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.kind, func(t *testing.T) {
			generatedKind := false
			for _, kind := range build.NodeKindsWithTestFiles() {
				if kind == testCase.kind {
					generatedKind = true
				}
			}

			if build.NodeKindHasL1Tests(testCase.kind) != testCase.expectedL1Tests || generatedKind != testCase.expectedL1Tests {
				t.Errorf("expected L1 tests %v (S39 generates: %v), got %v", testCase.expectedL1Tests, generatedKind, build.NodeKindHasL1Tests(testCase.kind))
			}
			if build.NodeKindHasBody(testCase.kind) != testCase.expectedBody {
				t.Errorf("expected body %v, got %v", testCase.expectedBody, build.NodeKindHasBody(testCase.kind))
			}
			if build.NodeKindHasPrompt(testCase.kind) != testCase.expectedPromptFile {
				t.Errorf("expected prompt %v, got %v", testCase.expectedPromptFile, build.NodeKindHasPrompt(testCase.kind))
			}
		})
	}
}
