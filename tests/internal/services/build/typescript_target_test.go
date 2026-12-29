package build_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"

	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// typeScriptTargetTestHash is the spec hash every target test uses, so outputs never depend on S05's hash code.
const typeScriptTargetTestHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// typeScriptTargetFixedHash is the hashSpec function of the target tests.
func typeScriptTargetFixedHash(spec *designmodels.WorkflowSpec) (string, error) {
	return typeScriptTargetTestHash, nil
}

// typeScriptTargetAllKinds lists the 11 node kinds of S05.
var typeScriptTargetAllKinds = []string{
	designmodels.NodeKindTrigger, designmodels.NodeKindAction, designmodels.NodeKindLLM, designmodels.NodeKindAgent, designmodels.NodeKindTransform,
	designmodels.NodeKindCheck, designmodels.NodeKindBranch, designmodels.NodeKindMap, designmodels.NodeKindWait, designmodels.NodeKindHuman, designmodels.NodeKindStore,
}

// typeScriptTargetKindsWithBody lists the kinds whose body.ts the LLM writes.
var typeScriptTargetKindsWithBody = []string{designmodels.NodeKindLLM, designmodels.NodeKindAgent, designmodels.NodeKindTransform, designmodels.NodeKindCheck, designmodels.NodeKindBranch}

// newXPostingCompileSpec returns the five nodes of S34 §4.5: next_post, draft, guard, approve, publish.
func newXPostingCompileSpec() *designmodels.WorkflowSpec {
	maxTextLength := 280
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "x-scheduled-posts",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"PostRow": {Type: "object", Required: []string{"row_id", "text", "status", "scheduled_for"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"row_id":        {Type: "string"},
				"text":          {Type: "string", MaxLength: &maxTextLength},
				"link":          {Type: "string", Format: "uri"},
				"status":        {Type: "string", Enum: []string{"queued", "posted", "skipped"}},
				"scheduled_for": {Type: "string", Format: "date-time"},
			}},
			"DraftPost": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"text": {Type: "string", MaxLength: &maxTextLength},
				"link": {Type: "string", Format: "uri"},
			}},
			"PostResult": {Type: "object", Required: []string{"post_id"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"post_id": {Type: "string"},
			}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "next_post", Kind: designmodels.NodeKindAction, Uses: "mcp:google-sheets/read_rows", Effects: designmodels.NodeEffectRead, Out: designmodels.NodeOutput{Schema: "PostRow"}, Covers: []string{"SC1"}},
			{ID: "draft", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "Write one post in the brand voice.\nKeep it under 280 characters.", In: map[string]string{"row": "next_post.out"}, Out: designmodels.NodeOutput{Schema: "DraftPost"}, Covers: []string{"SC3"}},
			{ID: "guard", Kind: designmodels.NodeKindCheck, In: map[string]string{"draft": "draft.out", "row": "next_post.out"}, Rules: []string{"no_duplicate_last_30d", `no "quoted" </script> terms`, "line one\nline two", "café ✓ \u2028"}, OnFail: "route(approve)", Covers: []string{"SC2"}},
			{ID: "approve", Kind: designmodels.NodeKindHuman, In: map[string]string{"draft": "draft.out"}, Human: &designmodels.HumanGate{When: "intent.autonomy in [L1]", Channel: "email", Timeout: "4h"}},
			newPublishCompileNode(),
		},
		Edges: [][2]string{{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"}},
	}
}

// newPublishCompileNode returns the publish node of S34 §4.6, without out and covers (the §4.6 example has neither).
func newPublishCompileNode() designmodels.SpecNode {
	return designmodels.SpecNode{
		ID:             "publish",
		Kind:           designmodels.NodeKindAction,
		Uses:           "mcp:x/create_post",
		Effects:        designmodels.NodeEffectExternalWrite,
		In:             map[string]string{"text": "draft.out.text", "link": "draft.out.link"},
		IdempotencyKey: "sha256(next_post.out.row_id)",
		Replay:         designmodels.NodeReplayUnsafe,
		Retry:          &designmodels.RetryPolicy{On: []string{"429", "5xx"}, Max: 3, Backoff: designmodels.RetryBackoffExponential, RespectRetryAfter: true},
		Timeout:        "30s",
	}
}

// newAllKindsCompileSpec returns a spec with one node of each of the 11 kinds, in a chain.
func newAllKindsCompileSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "all-kinds",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 8 * * 1-5"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Summary": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch", Kind: designmodels.NodeKindAction, Uses: "mcp:sheets/read_rows", Effects: designmodels.NodeEffectRead, In: map[string]string{"fired": "start.out"}},
			{ID: "write_text", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "Summarise the rows.", In: map[string]string{"rows": "fetch.out"}, Out: designmodels.NodeOutput{Schema: "Summary"}},
			{ID: "research", Kind: designmodels.NodeKindAgent, Tools: []string{"web_search"}, StepCap: 5, In: map[string]string{"summary": "write_text.out"}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, In: map[string]string{"research": "research.out"}},
			{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, OnFail: "stop", In: map[string]string{"shape": "shape.out"}},
			{ID: "route", Kind: designmodels.NodeKindBranch, In: map[string]string{"shape": "shape.out"}},
			{ID: "each", Kind: designmodels.NodeKindMap, In: map[string]string{"items": "shape.out.items"}},
			{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: "10m", In: map[string]string{"items": "each.out"}},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", Timeout: "1h"}, In: map[string]string{"items": "pause.out"}},
			{ID: "remember", Kind: designmodels.NodeKindStore, IdempotencyKey: "sha256(run_id, shape.out)", In: map[string]string{"shape": "shape.out"}},
		},
		Edges: [][2]string{
			{"start", "fetch"}, {"fetch", "write_text"}, {"write_text", "research"}, {"research", "shape"}, {"shape", "review"},
			{"review", "route"}, {"route", "each"}, {"each", "pause"}, {"pause", "approve"}, {"approve", "remember"},
		},
	}
}

// typeScriptTargetSpecWithNodes returns a scheduled spec (with a time zone) holding only these nodes and edges.
func typeScriptTargetSpecWithNodes(nodes []designmodels.SpecNode, edges [][2]string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "small",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5", Timezone: "Europe/London"},
		Nodes:   nodes,
		Edges:   edges,
	}
}

// typeScriptTargetTestTemplates returns a small template tree: package.json, one node.ts per kind that holds only
// the definition JSON, a body stub for the five body kinds and the llm prompt stub.
func typeScriptTargetTestTemplates() fstest.MapFS {
	templateFiles := fstest.MapFS{
		"typescript/project/package.json.tmpl":              {Data: []byte("{\"name\": <% .SpecIDJSON %>}\n")},
		"typescript/nodes/llm/prompts/NODE_ID.md.stub.tmpl": {Data: []byte("prompt for <% .ID %>\n")},
	}
	for _, kind := range typeScriptTargetAllKinds {
		templateFiles["typescript/nodes/"+kind+"/src/nodes/NODE_ID/node.ts.tmpl"] = &fstest.MapFile{Data: []byte("export const definition = <% .DefinitionJSON %>;\n")}
	}
	for _, kind := range typeScriptTargetKindsWithBody {
		templateFiles["typescript/nodes/"+kind+"/src/nodes/NODE_ID/body.ts.stub.tmpl"] = &fstest.MapFile{Data: []byte("// body of <% .ID %>\n")}
	}
	return templateFiles
}

// typeScriptTargetTestTemplatesWith returns the small template tree plus one extra file.
func typeScriptTargetTestTemplatesWith(path string, content string) fstest.MapFS {
	templateFiles := typeScriptTargetTestTemplates()
	templateFiles[path] = &fstest.MapFile{Data: []byte(content)}
	return templateFiles
}

// typeScriptTargetTestRuntime returns a runtime folder with one module and one test file.
func typeScriptTargetTestRuntime() fstest.MapFS {
	return fstest.MapFS{
		"typescript/runtime/retry.ts":      {Data: []byte("export const retry = 1;\n")},
		"typescript/runtime/retry.test.ts": {Data: []byte("// a runtime test\n")},
	}
}

// newTypeScriptTargetForTest builds the target on the given templates, the small runtime and the fixed hash.
func newTypeScriptTargetForTest(t *testing.T, templateFiles fs.FS) types.CompileTarget {
	t.Helper()

	target, err := typescript.NewTarget(templateFiles, typeScriptTargetTestRuntime(), typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the TypeScript target: %v", err)
	}
	return target
}

// newRealTypeScriptTargetForTest builds the target on the embedded templates and runtime.
func newRealTypeScriptTargetForTest(t *testing.T) types.CompileTarget {
	t.Helper()

	target, err := typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the TypeScript target on the embedded templates: %v", err)
	}
	return target
}

// typeScriptTargetRecordingStore records every path written, in order, and passes every call on.
type typeScriptTargetRecordingStore struct {
	types.FileStore
	writtenPaths []string
}

// WriteFile records the path and writes the file.
func (store *typeScriptTargetRecordingStore) WriteFile(relativePath string, data []byte) error {
	store.writtenPaths = append(store.writtenPaths, relativePath)
	return store.FileStore.WriteFile(relativePath, data)
}

// newTypeScriptTargetRecordingStore returns a recording store on an empty memory store.
func newTypeScriptTargetRecordingStore() *typeScriptTargetRecordingStore {
	return &typeScriptTargetRecordingStore{FileStore: storage.NewMemoryFileStore()}
}

// compileCountingFailingStore fails the write number failOnWrite (1-based; 0 never fails) with ErrDiskFull,
// and fails every FileExists with fileExistsError when it is set.
type compileCountingFailingStore struct {
	types.FileStore
	failOnWrite     int
	writeCount      int
	writtenPaths    []string
	fileExistsError error
}

// WriteFile counts the write and fails the chosen one.
func (store *compileCountingFailingStore) WriteFile(relativePath string, data []byte) error {
	store.writeCount++
	if store.writeCount == store.failOnWrite {
		return testutil.ErrDiskFull
	}
	store.writtenPaths = append(store.writtenPaths, relativePath)
	return store.FileStore.WriteFile(relativePath, data)
}

// FileExists fails when fileExistsError is set.
func (store *compileCountingFailingStore) FileExists(relativePath string) (bool, error) {
	if store.fileExistsError != nil {
		return false, store.fileExistsError
	}
	return store.FileStore.FileExists(relativePath)
}

// typeScriptTargetReadFile reads one output or fails the test.
func typeScriptTargetReadFile(t *testing.T, fileStore types.FileStore, path string) string {
	t.Helper()

	data, err := fileStore.ReadFile(path)
	if err != nil {
		t.Fatalf("expected output %q, got %v", path, err)
	}
	return string(data)
}

// typeScriptTargetDefinitionOf returns the definition JSON the small node.ts template wrote for a node.
func typeScriptTargetDefinitionOf(t *testing.T, fileStore types.FileStore, nodeIdentifier string) string {
	t.Helper()

	content := typeScriptTargetReadFile(t, fileStore, "src/nodes/"+nodeIdentifier+"/node.ts")
	content = strings.TrimPrefix(content, "export const definition = ")
	return strings.TrimSuffix(content, ";\n")
}

// typeScriptTargetExpectUnsupported fails the test unless err is ErrCompileSpecUnsupported (exit 2) with these
// values; an empty expected value is not checked.
func typeScriptTargetExpectUnsupported(t *testing.T, err error, nodeIdentifier string, field string, reason string) {
	t.Helper()

	var unsupportedError *builderrors.ErrCompileSpecUnsupported
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrCompileSpecUnsupported, got %v", err)
	}
	if nodeIdentifier != "" && unsupportedError.NodeID != nodeIdentifier {
		t.Errorf("expected node %q, got %q", nodeIdentifier, unsupportedError.NodeID)
	}
	if field != "" && unsupportedError.Field != field {
		t.Errorf("expected field %q, got %q", field, unsupportedError.Field)
	}
	if reason != "" && unsupportedError.Reason != reason {
		t.Errorf("expected reason %q, got %q", reason, unsupportedError.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
	}
}

// typeScriptTargetExpectNothingWritten fails the test when the recording store saw any write.
func typeScriptTargetExpectNothingWritten(t *testing.T, store *typeScriptTargetRecordingStore) {
	t.Helper()

	if len(store.writtenPaths) != 0 {
		t.Errorf("expected nothing written, got %v", store.writtenPaths)
	}
}

// errTypeScriptTargetHashError is the error the failing hash function returns.
var errTypeScriptTargetHashError = errors.New("cannot hash the spec")

// typeScriptTargetFailingHash is a hashSpec that always fails.
func typeScriptTargetFailingHash(spec *designmodels.WorkflowSpec) (string, error) {
	return "", errTypeScriptTargetHashError
}

// F03 (R12, R13): when the spec cannot be hashed, the target returns that error unchanged and writes nothing.
func TestTypeScriptTargetReturnsTheHashErrorAndWritesNothing(t *testing.T) {
	target, err := typescript.NewTarget(typeScriptTargetTestTemplates(), typeScriptTargetTestRuntime(), typeScriptTargetFailingHash)
	if err != nil {
		t.Fatalf("could not build the TypeScript target: %v", err)
	}
	outputStore := newTypeScriptTargetRecordingStore()

	_, compileError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if !errors.Is(compileError, errTypeScriptTargetHashError) {
		t.Errorf("expected the hash error unchanged, got %v", compileError)
	}
	typeScriptTargetExpectNothingWritten(t, outputStore)
}

// typeScriptTargetQuotedHash is a hash with a quote and a backslash, which a raw paste would break.
const typeScriptTargetQuotedHash = `ab"c\d`

// typeScriptTargetQuotingHash is a hashSpec that returns typeScriptTargetQuotedHash.
func typeScriptTargetQuotingHash(spec *designmodels.WorkflowSpec) (string, error) {
	return typeScriptTargetQuotedHash, nil
}

// F06 (R25, D19): the spec hash and version reach package.json and workflow.ts only as JSON strings, so a hash
// holding a quote still gives valid JSON and TypeScript.
func TestTypeScriptTargetEscapesTheSpecHashAndVersion(t *testing.T) {
	target, err := typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, typeScriptTargetQuotingHash)
	if err != nil {
		t.Fatalf("could not build the TypeScript target: %v", err)
	}
	outputStore := storage.NewMemoryFileStore()

	_, compileError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if compileError != nil {
		t.Fatalf("expected no error, got %v", compileError)
	}
	var packageFile struct {
		Forge struct {
			SpecHash string `json:"spec_hash"`
		} `json:"forge"`
	}
	if err := json.Unmarshal([]byte(typeScriptTargetReadFile(t, outputStore, "package.json")), &packageFile); err != nil {
		t.Fatalf("expected package.json to be valid JSON, got %v", err)
	}
	if packageFile.Forge.SpecHash != typeScriptTargetQuotedHash {
		t.Errorf("expected forge.spec_hash %q, got %q", typeScriptTargetQuotedHash, packageFile.Forge.SpecHash)
	}
	workflowFile := typeScriptTargetReadFile(t, outputStore, "src/workflow.ts")
	for _, expectedLine := range []string{`export const specHash = "ab\"c\\d";`, `export const version = "spec-ab\"c\\d";`} {
		if !strings.Contains(workflowFile, expectedLine) {
			t.Errorf("expected workflow.ts to hold %s", expectedLine)
		}
	}
}

// T10 (R11, E29, E34): two sources for one output path are ErrRenderingTemplate (exit 1) and nothing is written.
func TestTypeScriptTargetRejectsTwoTemplatesForOnePath(t *testing.T) {
	testCases := []struct {
		name          string
		extraTemplate string
		allowedPaths  []string
	}{
		{name: "a project template and a node template", extraTemplate: "typescript/project/src/nodes/draft/node.ts", allowedPaths: []string{"typescript/project/src/nodes/draft/node.ts", "typescript/nodes/llm/src/nodes/NODE_ID/node.ts.tmpl"}},
		{name: "a project template and a runtime file", extraTemplate: "typescript/project/src/runtime/retry.ts", allowedPaths: []string{"typescript/project/src/runtime/retry.ts", "typescript/runtime/retry.ts"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplatesWith(testCase.extraTemplate, "// clash\n"))
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

			var renderingError *builderrors.ErrRenderingTemplate
			if !errors.As(err, &renderingError) {
				t.Fatalf("expected ErrRenderingTemplate, got %v", err)
			}
			if renderingError.TemplatePath != testCase.allowedPaths[0] && renderingError.TemplatePath != testCase.allowedPaths[1] {
				t.Errorf("expected the error to name one of %v, got %q", testCase.allowedPaths, renderingError.TemplatePath)
			}
			typeScriptTargetExpectNothingWritten(t, outputStore)
		})
	}
}

// T11 (R16, R17, R18, E11–E15, E38): a uses, binding or key the target cannot map stops the compile with the
// exact §4.8 reason, the node id and the field, and nothing is written.
func TestTypeScriptTargetRejectsUnsupportedNodeFields(t *testing.T) {
	testCases := []struct {
		name           string
		changeSpec     func(spec *designmodels.WorkflowSpec)
		expectedNode   string
		expectedField  string
		expectedReason string
	}{
		{name: "uses is a URL", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].Uses = "http://x" }, expectedNode: "next_post", expectedField: "uses", expectedReason: "uses must look like mcp:<connector>/<operation>"},
		{name: "uses has an uppercase connector", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].Uses = "mcp:Sheets/read_rows" }, expectedNode: "next_post", expectedField: "uses", expectedReason: "uses must look like mcp:<connector>/<operation>"},
		{name: "uses has no operation", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[0].Uses = "mcp:sheets/" }, expectedNode: "next_post", expectedField: "uses", expectedReason: "uses must look like mcp:<connector>/<operation>"},
		{name: "binding without out", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[4].In = map[string]string{"text": "draft.text"} }, expectedNode: "publish", expectedField: "in", expectedReason: "input binding must look like <node>.out or <node>.out.<field>"},
		{name: "binding to a later node", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].In = map[string]string{"row": "publish.out"} }, expectedNode: "draft", expectedField: "in", expectedReason: `input binding names node "publish", which does not run before this node`},
		{name: "binding to itself", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].In = map[string]string{"row": "draft.out"} }, expectedNode: "draft", expectedField: "in", expectedReason: `input binding names node "draft", which does not run before this node`},
		{name: "key with md5", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[4].IdempotencyKey = "md5(x)" }, expectedNode: "publish", expectedField: "idempotency_key", expectedReason: "idempotency key must be sha256(<part>, …) with parts run_id, <node>.out or <node>.out.<field>"},
		{name: "external write without a key", changeSpec: func(spec *designmodels.WorkflowSpec) { spec.Nodes[4].IdempotencyKey = "" }, expectedNode: "publish", expectedField: "idempotency_key", expectedReason: "a node that writes needs an idempotency key"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newXPostingCompileSpec()
			testCase.changeSpec(spec)
			target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

			typeScriptTargetExpectUnsupported(t, err, testCase.expectedNode, testCase.expectedField, testCase.expectedReason)
			typeScriptTargetExpectNothingWritten(t, outputStore)
		})
	}
}

// T11 (§4.2): the unsupported message names the node, the field and the reason.
func TestCompileSpecUnsupportedMessageNamesNodeFieldAndReason(t *testing.T) {
	spec := newXPostingCompileSpec()
	spec.Nodes[4].Uses = "mcp:x"
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())

	_, err := target.Compile(spec, testutil.NewJobSearchIntent(), storage.NewMemoryFileStore())

	expectedMessage := `cannot compile node "publish" field uses: uses must look like mcp:<connector>/<operation>; suggested value: mcp:<connector>/<operation>; say "fix it" in the chat`
	if err == nil || err.Error() != expectedMessage {
		t.Errorf("expected %q, got %v", expectedMessage, err)
	}
}

// typeScriptTargetFetchNode returns a read action node with the given retry policy.
func typeScriptTargetFetchNode(retry *designmodels.RetryPolicy) designmodels.SpecNode {
	return designmodels.SpecNode{ID: "fetch", Kind: designmodels.NodeKindAction, Uses: "mcp:sheets/read_rows", Effects: designmodels.NodeEffectRead, Retry: retry}
}

// T12 (R19, E16): retry maps to S26's RetryPolicy with the fixed delays and seed 0; a max above 10 or an
// unknown retry.on entry is unsupported.
func TestTypeScriptTargetMapsRetryPolicies(t *testing.T) {
	testCases := []struct {
		name           string
		retry          *designmodels.RetryPolicy
		expectedRetry  string
		expectedReason string
	}{
		{name: "no retry", retry: nil, expectedRetry: `"retry":{"retryOn":["429","5xx","timeout"],"maxRetries":0,"backoff":"exponential","respectRetryAfter":false,"baseDelayMilliseconds":1000,"maxDelayMilliseconds":60000,"maxRetryAfterSeconds":300,"seed":0}`},
		{name: "defaults", retry: &designmodels.RetryPolicy{Max: 2}, expectedRetry: `"retry":{"retryOn":["429","5xx","timeout"],"maxRetries":2,"backoff":"exponential","respectRetryAfter":false,"baseDelayMilliseconds":1000,"maxDelayMilliseconds":60000,"maxRetryAfterSeconds":300,"seed":0}`},
		{name: "full", retry: &designmodels.RetryPolicy{On: []string{"429", "503", "timeout"}, Max: 10, Backoff: designmodels.RetryBackoffFixed, RespectRetryAfter: true}, expectedRetry: `"retry":{"retryOn":["429","503","timeout"],"maxRetries":10,"backoff":"fixed","respectRetryAfter":true,"baseDelayMilliseconds":1000,"maxDelayMilliseconds":60000,"maxRetryAfterSeconds":300,"seed":0}`},
		{name: "max 11", retry: &designmodels.RetryPolicy{Max: 11}, expectedReason: "retry max must be 10 or less"},
		{name: "on 4xx", retry: &designmodels.RetryPolicy{On: []string{"4xx"}, Max: 1}, expectedReason: `retry on "4xx" is not 429, 5xx, timeout or 500-599`},
		{name: "on 600", retry: &designmodels.RetryPolicy{On: []string{"600"}, Max: 1}, expectedReason: `retry on "600" is not 429, 5xx, timeout or 500-599`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{typeScriptTargetFetchNode(testCase.retry)}, nil)
			target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

			if testCase.expectedReason != "" {
				typeScriptTargetExpectUnsupported(t, err, "fetch", "retry", testCase.expectedReason)
				typeScriptTargetExpectNothingWritten(t, outputStore)
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			definition := typeScriptTargetDefinitionOf(t, outputStore, "fetch")
			if !strings.Contains(definition, testCase.expectedRetry) {
				t.Errorf("expected %s in %s", testCase.expectedRetry, definition)
			}
		})
	}
}

// typeScriptTargetOrderTemplates returns the small templates plus order.txt, which lists .Nodes in order.
func typeScriptTargetOrderTemplates() fstest.MapFS {
	return typeScriptTargetTestTemplatesWith("typescript/project/order.txt.tmpl", "<% range .Nodes %><% .ID %> <% end %>")
}

// typeScriptTargetTransformNodes returns transform nodes with these ids, in this order.
func typeScriptTargetTransformNodes(identifiers ...string) []designmodels.SpecNode {
	nodes := []designmodels.SpecNode{}
	for _, identifier := range identifiers {
		nodes = append(nodes, designmodels.SpecNode{ID: identifier, Kind: designmodels.NodeKindTransform})
	}
	return nodes
}

// T13 (R20, E17, E18, E35): nodes are sorted over the edges with Kahn's method, ties broken by spec order;
// a cycle or an unknown node is unsupported with field edges.
func TestTypeScriptTargetOrdersNodesTopologicallyByEdges(t *testing.T) {
	testCases := []struct {
		name           string
		nodes          []designmodels.SpecNode
		edges          [][2]string
		expectedOrder  string
		expectedReason string
	}{
		{name: "chain written backwards", nodes: typeScriptTargetTransformNodes("c", "b", "a"), edges: [][2]string{{"a", "b"}, {"b", "c"}}, expectedOrder: "a b c "},
		{name: "diamond tie by spec order", nodes: typeScriptTargetTransformNodes("a", "c", "b", "d"), edges: [][2]string{{"a", "b"}, {"a", "c"}, {"b", "d"}, {"c", "d"}}, expectedOrder: "a c b d "},
		{name: "one node and no edges", nodes: typeScriptTargetTransformNodes("only"), expectedOrder: "only "},
		{name: "cycle", nodes: typeScriptTargetTransformNodes("start", "a", "b"), edges: [][2]string{{"start", "a"}, {"a", "b"}, {"b", "a"}}, expectedReason: "the edges form a cycle through a, b"},
		{name: "ghost", nodes: typeScriptTargetTransformNodes("a"), edges: [][2]string{{"a", "ghost"}}, expectedReason: `edge names unknown node "ghost"`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := typeScriptTargetSpecWithNodes(testCase.nodes, testCase.edges)
			target := newTypeScriptTargetForTest(t, typeScriptTargetOrderTemplates())
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

			if testCase.expectedReason != "" {
				typeScriptTargetExpectUnsupported(t, err, "", "edges", testCase.expectedReason)
				typeScriptTargetExpectNothingWritten(t, outputStore)
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if order := typeScriptTargetReadFile(t, outputStore, "order.txt"); order != testCase.expectedOrder {
				t.Errorf("expected order %q, got %q", testCase.expectedOrder, order)
			}
		})
	}
}

// T14 (R21, E19): a check's on_fail may be blank, stop or route(<direct successor>); anything else is unsupported.
func TestTypeScriptTargetChecksOnFailRoutes(t *testing.T) {
	testCases := []struct {
		name        string
		onFail      string
		expectError bool
	}{
		{name: "blank", onFail: ""},
		{name: "stop", onFail: "stop"},
		{name: "route to a direct successor", onFail: "route(approve)"},
		{name: "route to a later node", onFail: "route(notify)", expectError: true},
		{name: "route to nothing", onFail: "route()", expectError: true},
		{name: "unknown word", onFail: "retry", expectError: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			nodes := []designmodels.SpecNode{
				{ID: "guard", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, OnFail: testCase.onFail},
				{ID: "approve", Kind: designmodels.NodeKindTransform},
				{ID: "notify", Kind: designmodels.NodeKindTransform},
			}
			spec := typeScriptTargetSpecWithNodes(nodes, [][2]string{{"guard", "approve"}, {"approve", "notify"}})
			target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

			if testCase.expectError {
				typeScriptTargetExpectUnsupported(t, err, "guard", "on_fail", "on_fail must be stop or route(<direct successor>)")
				typeScriptTargetExpectNothingWritten(t, outputStore)
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if testCase.onFail == "route(approve)" && !strings.Contains(typeScriptTargetDefinitionOf(t, outputStore, "guard"), `"on_fail":"route(approve)"`) {
				t.Error("expected the definition to carry the on_fail route")
			}
		})
	}
}

// T15 (R22, E20, E21): a schedule or poll trigger gets trigger.tz, else the intent's owner_timezone; both blank
// is unsupported (node trigger, field tz); a webhook without tz is allowed and has no time_zone.
func TestTypeScriptTargetChoosesTriggerTimeZone(t *testing.T) {
	testCases := []struct {
		name             string
		trigger          designmodels.SpecTrigger
		ownerTimezone    string
		expectedContains string
		expectedAbsent   string
		expectError      bool
	}{
		{name: "spec tz", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5", Timezone: "Europe/London"}, ownerTimezone: "Europe/Berlin", expectedContains: `"time_zone":"Europe/London"`},
		{name: "intent tz", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5"}, ownerTimezone: "Europe/Berlin", expectedContains: `"time_zone":"Europe/Berlin"`},
		{name: "both blank on a schedule", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5"}, ownerTimezone: "", expectError: true},
		{name: "both blank on a poll", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: "15m"}, ownerTimezone: "   ", expectError: true},
		{name: "webhook", trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}, ownerTimezone: "", expectedContains: `"type":"webhook"`, expectedAbsent: "time_zone"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := typeScriptTargetSpecWithNodes(typeScriptTargetTransformNodes("only"), nil)
			spec.Trigger = testCase.trigger
			intent := testutil.NewJobSearchIntent()
			intent.OwnerTimezone = testCase.ownerTimezone
			target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplatesWith("typescript/project/trigger.json.tmpl", "<% .TriggerJSON %>"))
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(spec, intent, outputStore)

			if testCase.expectError {
				typeScriptTargetExpectUnsupported(t, err, "trigger", "tz", "a schedule or poll trigger needs tz or the intent's owner_timezone")
				typeScriptTargetExpectNothingWritten(t, outputStore)
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			triggerJSON := typeScriptTargetReadFile(t, outputStore, "trigger.json")
			if !strings.Contains(triggerJSON, testCase.expectedContains) {
				t.Errorf("expected %s in %s", testCase.expectedContains, triggerJSON)
			}
			if testCase.expectedAbsent != "" && strings.Contains(triggerJSON, testCase.expectedAbsent) {
				t.Errorf("expected no %s in %s", testCase.expectedAbsent, triggerJSON)
			}
		})
	}
}

// typeScriptTargetSchemaTemplates returns the small templates plus src/schemas.ts and schemas.json.
func typeScriptTargetSchemaTemplates() fstest.MapFS {
	templateFiles := typeScriptTargetTestTemplatesWith("typescript/project/src/schemas.ts.tmpl", "<% .SchemaTypes %>")
	templateFiles["typescript/project/schemas.json.tmpl"] = &fstest.MapFile{Data: []byte("<% .SchemasJSON %>")}
	return templateFiles
}

// T16 (R23, E22, E23): every subset type maps to its TypeScript type in byte order of schema name, every object
// gets additionalProperties false, and bad schema names or a non-object llm schema are unsupported.
func TestRenderSchemaTypesMapsEverySubsetType(t *testing.T) {
	spec := typeScriptTargetSpecWithNodes(typeScriptTargetTransformNodes("only"), nil)
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{
		"Row": {Type: "object", Required: []string{"id"}, Properties: map[string]designmodels.JSONSchemaSubset{
			"id":       {Type: "string"},
			"count":    {Type: "integer"},
			"score":    {Type: "number"},
			"tags":     {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
			"status":   {Type: "string", Enum: []string{"a", "b c"}},
			"bad-name": {Type: "boolean"},
			"nothing":  {Type: "null"},
			"inner":    {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"x": {Type: "string"}}},
		}},
		"Anything": {Type: "object"},
		"List":     {Type: "array"},
		"Num":      {Type: "number"},
	}
	target := newTypeScriptTargetForTest(t, typeScriptTargetSchemaTemplates())
	outputStore := newTypeScriptTargetRecordingStore()

	_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	schemaTypes := typeScriptTargetReadFile(t, outputStore, "src/schemas.ts")
	expectedLines := []string{
		"export type Anything = Record<string, unknown>;",
		"export type List = unknown[];",
		"export type Num = number;",
		`export type Row = { "bad-name"?: boolean; count?: number; id: string; inner?: { x?: string }; nothing?: null; score?: number; status?: "a" | "b c"; tags?: string[] };`,
	}
	lastIndex := -1
	for _, expectedLine := range expectedLines {
		index := strings.Index(schemaTypes, expectedLine)
		if index < 0 {
			t.Errorf("expected the line %q in:\n%s", expectedLine, schemaTypes)
			continue
		}
		if index < lastIndex {
			t.Errorf("expected the types in byte order of schema name, %q came too early", expectedLine)
		}
		lastIndex = index
	}
	typeScriptTargetExpectClosedObjects(t, typeScriptTargetReadFile(t, outputStore, "schemas.json"))
}

// typeScriptTargetExpectClosedObjects parses the schemas JSON and checks additionalProperties false on Row,
// Row.inner and Anything.
func typeScriptTargetExpectClosedObjects(t *testing.T, schemasJSON string) {
	t.Helper()

	var schemas map[string]map[string]any
	if err := json.Unmarshal([]byte(schemasJSON), &schemas); err != nil {
		t.Fatalf("expected the schemas to be one JSON object, got %v in %s", err, schemasJSON)
	}
	for _, name := range []string{"Row", "Anything"} {
		if !isJSONFalse(schemas[name]["additionalProperties"]) {
			t.Errorf("expected %s to have additionalProperties false, got %v", name, schemas[name])
		}
	}
	properties, _ := schemas["Row"]["properties"].(map[string]any)
	inner, _ := properties["inner"].(map[string]any)
	if !isJSONFalse(inner["additionalProperties"]) {
		t.Errorf("expected the nested object to have additionalProperties false, got %v", inner)
	}
}

// T16 (R23, E22, E23): a schema name that does not start with a capital letter, or an llm output schema that is
// missing or not an object, is unsupported.
func TestTypeScriptTargetRejectsBadSchemas(t *testing.T) {
	llmNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Prompt: "Write.", Out: designmodels.NodeOutput{Schema: "Text"}}
	testCases := []struct {
		name           string
		schemas        map[string]designmodels.JSONSchemaSubset
		outSchema      string
		expectedNode   string
		expectedReason string
	}{
		{name: "lower-case name", schemas: map[string]designmodels.JSONSchemaSubset{"postRow": {Type: "object"}, "Text": {Type: "object"}}, outSchema: "Text", expectedReason: "schema name must start with a capital letter and use only letters, digits and _"},
		{name: "name with a dash", schemas: map[string]designmodels.JSONSchemaSubset{"Post-Row": {Type: "object"}, "Text": {Type: "object"}}, outSchema: "Text", expectedReason: "schema name must start with a capital letter and use only letters, digits and _"},
		{name: "llm schema of type string", schemas: map[string]designmodels.JSONSchemaSubset{"Text": {Type: "string"}}, outSchema: "Text", expectedNode: "draft", expectedReason: `llm output schema "Text" must exist and be an object`},
		{name: "llm schema missing", schemas: map[string]designmodels.JSONSchemaSubset{"Text": {Type: "object"}}, outSchema: "Ghost", expectedNode: "draft", expectedReason: `llm output schema "Ghost" must exist and be an object`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			node := llmNode
			node.Out = designmodels.NodeOutput{Schema: testCase.outSchema}
			spec := typeScriptTargetSpecWithNodes([]designmodels.SpecNode{node}, nil)
			spec.Schemas = testCase.schemas
			target := newTypeScriptTargetForTest(t, typeScriptTargetSchemaTemplates())
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

			typeScriptTargetExpectUnsupported(t, err, testCase.expectedNode, "", testCase.expectedReason)
			typeScriptTargetExpectNothingWritten(t, outputStore)
		})
	}
}

// T17 (R15, R17, R18, R19): the publish node's definition is the §4.6 JSON byte for byte; a run_id key part and
// a whole-output binding map as §4.6 says; an llm node carries model, prompt_file and output_schema.
func TestBuildNodeDefinitionWritesCanonicalJSON(t *testing.T) {
	spec := newXPostingCompileSpec()
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())
	outputStore := newTypeScriptTargetRecordingStore()
	runIDSpec := newXPostingCompileSpec()
	runIDSpec.Nodes[4].IdempotencyKey = "sha256(run_id, next_post.out)"
	runIDStore := newTypeScriptTargetRecordingStore()

	_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)
	_, runIDError := target.Compile(runIDSpec, testutil.NewJobSearchIntent(), runIDStore)

	if err != nil || runIDError != nil {
		t.Fatalf("expected no errors, got %v and %v", err, runIDError)
	}
	expectedDefinition := `{"id":"publish","kind":"action","effects":"external_write","connector":"x","operation":"create_post","inputs":{"link":{"node":"draft","field":"link"},"text":{"node":"draft","field":"text"}},"idempotency_key":[{"node":"next_post","field":"row_id"}],"replay":"unsafe","retry":{"retryOn":["429","5xx"],"maxRetries":3,"backoff":"exponential","respectRetryAfter":true,"baseDelayMilliseconds":1000,"maxDelayMilliseconds":60000,"maxRetryAfterSeconds":300,"seed":0},"timeout_ms":30000}`
	if definition := typeScriptTargetDefinitionOf(t, outputStore, "publish"); definition != expectedDefinition {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedDefinition, definition)
	}
	if definition := typeScriptTargetDefinitionOf(t, runIDStore, "publish"); !strings.Contains(definition, `"idempotency_key":[{"run_id":true},{"node":"next_post"}]`) {
		t.Errorf("expected a run_id part and a whole-output part, got %s", definition)
	}
	draftDefinition := typeScriptTargetDefinitionOf(t, outputStore, "draft")
	for _, expectedPart := range []string{`"inputs":{"row":{"node":"next_post"}}`, `"model":"claude-haiku-5-5"`, `"prompt_file":"prompts/draft.md"`, `"output_schema":"DraftPost"`, `"effects":"none"`, `"replay":"unsafe"`} {
		if !strings.Contains(draftDefinition, expectedPart) {
			t.Errorf("expected %s in the draft definition %s", expectedPart, draftDefinition)
		}
	}
}

// T20 (R09, E26, E29): LLM-owned files that already exist (even empty ones) are kept byte for byte and listed in
// KeptFiles; node.ts is rewritten.
func TestTypeScriptTargetKeepsExistingLLMOwnedFiles(t *testing.T) {
	outputStore := newTypeScriptTargetRecordingStore()
	for path, content := range map[string]string{"src/nodes/draft/body.ts": "// written by S46\n", "prompts/draft.md": "", "src/nodes/draft/node.ts": "old\n"} {
		if err := outputStore.FileStore.WriteFile(path, []byte(content)); err != nil {
			t.Fatalf("could not prepare %s: %v", path, err)
		}
	}
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())

	result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if body := typeScriptTargetReadFile(t, outputStore, "src/nodes/draft/body.ts"); body != "// written by S46\n" {
		t.Errorf("expected the body to be kept, got %q", body)
	}
	if prompt := typeScriptTargetReadFile(t, outputStore, "prompts/draft.md"); prompt != "" {
		t.Errorf("expected the empty prompt to be kept, got %q", prompt)
	}
	if nodeFile := typeScriptTargetReadFile(t, outputStore, "src/nodes/draft/node.ts"); nodeFile == "old\n" {
		t.Error("expected node.ts to be rewritten")
	}
	if !reflect.DeepEqual(result.KeptFiles, []string{"prompts/draft.md", "src/nodes/draft/body.ts"}) {
		t.Errorf("expected the two kept files, got %v", result.KeptFiles)
	}
	expectedOwned := []string{"prompts/draft.md", "src/nodes/draft/body.ts", "src/nodes/guard/body.ts"}
	if !reflect.DeepEqual(result.LLMOwnedFiles, expectedOwned) {
		t.Errorf("expected LLM-owned %v, got %v", expectedOwned, result.LLMOwnedFiles)
	}
	for _, writtenPath := range outputStore.writtenPaths {
		if writtenPath == "src/nodes/draft/body.ts" || writtenPath == "prompts/draft.md" {
			t.Errorf("expected the kept file %s not to be written", writtenPath)
		}
	}
}

// typeScriptTargetTimestampPattern finds an RFC 3339 time in an output.
var typeScriptTargetTimestampPattern = regexp.MustCompile(`20[0-9]{2}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}`)

// T21 (R14, E26, E27): compiling twice gives byte-identical files and an identical CompileResult, and no output
// holds an absolute path, a time or the user name.
func TestTypeScriptTargetIsDeterministic(t *testing.T) {
	target := newRealTypeScriptTargetForTest(t)
	firstStore := storage.NewMemoryFileStore()
	secondStore := storage.NewMemoryFileStore()

	firstResult, firstError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), firstStore)
	secondResult, secondError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), secondStore)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if !reflect.DeepEqual(firstResult, secondResult) {
		t.Errorf("expected identical results, got %+v and %+v", firstResult, secondResult)
	}
	userName := os.Getenv("USER")
	for _, path := range firstResult.Files {
		firstContent := typeScriptTargetReadFile(t, firstStore, path)
		if firstContent != typeScriptTargetReadFile(t, secondStore, path) {
			t.Errorf("expected %s to be byte-identical on both runs", path)
		}
		if strings.HasPrefix(path, "src/runtime/") {
			continue
		}
		typeScriptTargetExpectNoMachineText(t, path, firstContent, userName)
	}
}

// typeScriptTargetExpectNoMachineText fails the test when an output holds a time, an absolute path or the user name.
func typeScriptTargetExpectNoMachineText(t *testing.T, path string, content string, userName string) {
	t.Helper()

	if typeScriptTargetTimestampPattern.MatchString(content) {
		t.Errorf("expected no time in %s", path)
	}
	for _, absolutePrefix := range []string{"/Users/", "/home/", "/tmp/", "/private/", `C:\`} {
		if strings.Contains(content, absolutePrefix) {
			t.Errorf("expected no absolute path (%s) in %s", absolutePrefix, path)
		}
	}
	if len(userName) >= 4 && strings.Contains(content, userName) {
		t.Errorf("expected no user name in %s", path)
	}
}

// T22 (R07, R24, E37): each of the 11 S05 kinds has nodes/<kind>/src/nodes/NODE_ID/node.ts.tmpl in the embed.
func TestEveryNodeKindHasANodeTemplate(t *testing.T) {
	for _, kind := range typeScriptTargetAllKinds {
		templatePath := assets.TypeScriptNodeTemplateDirectory + "/" + kind + "/src/nodes/NODE_ID/node.ts.tmpl"

		_, err := fs.Stat(assets.TypeScriptTemplateFiles, templatePath)

		if err != nil {
			t.Errorf("expected a node template for kind %s at %s, got %v", kind, templatePath, err)
		}
	}
	for _, kind := range typeScriptTargetKindsWithBody {
		templatePath := assets.TypeScriptNodeTemplateDirectory + "/" + kind + "/src/nodes/NODE_ID/body.ts.stub.tmpl"
		if _, err := fs.Stat(assets.TypeScriptTemplateFiles, templatePath); err != nil {
			t.Errorf("expected a body stub for kind %s at %s, got %v", kind, templatePath, err)
		}
	}
}

// Patterns of TypeScript syntax that Node's type stripping cannot run, or imports a project without npm cannot load.
var (
	typeScriptTargetEnumPattern          = regexp.MustCompile(`(^|[\s;])(const\s+)?enum\s+[A-Za-z_]`)
	typeScriptTargetNamespacePattern     = regexp.MustCompile(`(^|[\s;])(namespace|module)\s+[A-Za-z_][A-Za-z0-9_.]*\s*\{`)
	typeScriptTargetDecoratorPattern     = regexp.MustCompile(`(?m)^\s*@[A-Za-z_]`)
	typeScriptTargetParameterProperty    = regexp.MustCompile(`constructor\s*\([^)]*\b(private|public|protected|readonly)\s+[A-Za-z_]`)
	typeScriptTargetStaticImportFrom     = regexp.MustCompile(`(?m)^\s*(import|export)\s[^;]*?\sfrom\s+"([^"]+)"`)
	typeScriptTargetBareSideEffectImport = regexp.MustCompile(`(?m)^\s*import\s+"([^"]+)"`)
)

// T23 (R24): every generated .ts file outside src/runtime/ uses only strippable syntax, imports relative files
// with a .ts ending and imports nothing but node: modules and relative files.
func TestGeneratedTypeScriptUsesOnlyStrippableSyntax(t *testing.T) {
	target := newRealTypeScriptTargetForTest(t)
	for _, spec := range []*designmodels.WorkflowSpec{newXPostingCompileSpec(), newAllKindsCompileSpec()} {
		outputStore := storage.NewMemoryFileStore()

		result, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

		if err != nil {
			t.Fatalf("expected %s to compile, got %v", spec.ID, err)
		}
		for _, path := range result.Files {
			if !strings.HasSuffix(path, ".ts") || strings.HasPrefix(path, "src/runtime/") {
				continue
			}
			typeScriptTargetExpectStrippable(t, path, typeScriptTargetReadFile(t, outputStore, path))
		}
	}
}

// typeScriptTargetExpectStrippable checks one TypeScript file against the R24 rules.
func typeScriptTargetExpectStrippable(t *testing.T, path string, content string) {
	t.Helper()

	syntaxRules := map[string]*regexp.Regexp{"enum": typeScriptTargetEnumPattern, "namespace": typeScriptTargetNamespacePattern, "decorator": typeScriptTargetDecoratorPattern, "parameter property": typeScriptTargetParameterProperty}
	for ruleName, pattern := range syntaxRules {
		if pattern.MatchString(content) {
			t.Errorf("%s uses non-erasable syntax (%s): %q", path, ruleName, pattern.FindString(content))
		}
	}
	importedPaths := []string{}
	for _, match := range typeScriptTargetStaticImportFrom.FindAllStringSubmatch(content, -1) {
		importedPaths = append(importedPaths, match[2])
	}
	for _, match := range typeScriptTargetBareSideEffectImport.FindAllStringSubmatch(content, -1) {
		importedPaths = append(importedPaths, match[1])
	}
	for _, importedPath := range importedPaths {
		isRelative := strings.HasPrefix(importedPath, "./") || strings.HasPrefix(importedPath, "../")
		if isRelative && !strings.HasSuffix(importedPath, ".ts") {
			t.Errorf("%s imports %q without a .ts ending", path, importedPath)
		}
		if !isRelative && !strings.HasPrefix(importedPath, "node:") {
			t.Errorf("%s statically imports the package %q", path, importedPath)
		}
	}
}

// T24 (R12, E28, E30): files are written in byte order of path; when the 3rd write fails the error is
// ErrWritingCompiledProject naming that path with the cause kept, and the first two files stay.
func TestTypeScriptTargetWritesInPathOrderAndReportsTheFailingPath(t *testing.T) {
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())
	recordingStore := newTypeScriptTargetRecordingStore()
	failingStore := &compileCountingFailingStore{FileStore: storage.NewMemoryFileStore(), failOnWrite: 3}

	result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), recordingStore)
	_, failingError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), failingStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !sort.StringsAreSorted(recordingStore.writtenPaths) || !reflect.DeepEqual(recordingStore.writtenPaths, result.Files) {
		t.Errorf("expected every file written once in byte order %v, got %v", result.Files, recordingStore.writtenPaths)
	}
	var writingError *builderrors.ErrWritingCompiledProject
	if !errors.As(failingError, &writingError) {
		t.Fatalf("expected ErrWritingCompiledProject, got %v", failingError)
	}
	if writingError.Path != result.Files[2] {
		t.Errorf("expected the failing path %q, got %q", result.Files[2], writingError.Path)
	}
	if !errors.Is(failingError, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(failingError) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected the disk error kept and exit 1, got %v (exit %d)", failingError, sharederrors.ExitCodeFor(failingError))
	}
	if !reflect.DeepEqual(failingStore.writtenPaths, result.Files[:2]) {
		t.Errorf("expected the first two files to stay, got %v", failingStore.writtenPaths)
	}
}

// T25 (R13): the result lists every file in byte order, counts templated (runtime copies included) and LLM-owned
// files so they add up, never has nil lists, and carries the target, root, hash, spec id and node count.
func TestTypeScriptTargetCountsTemplatedAndLLMFiles(t *testing.T) {
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())
	outputStore := storage.NewMemoryFileStore()

	result, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedFiles := []string{
		"SETUP.md", "package.json", "prompts/draft.md",
		"src/nodes/approve/node.ts", "src/nodes/draft/body.ts", "src/nodes/draft/node.ts", "src/nodes/guard/body.ts",
		"src/nodes/guard/node.ts", "src/nodes/next_post/node.ts", "src/nodes/publish/node.ts", "src/runtime/retry.ts",
	}
	if !reflect.DeepEqual(result.Files, expectedFiles) {
		t.Errorf("expected files %v, got %v", expectedFiles, result.Files)
	}
	if result.TemplatedFiles != 8 || result.LLMFiles != 3 || result.TemplatedFiles+result.LLMFiles != len(result.Files) {
		t.Errorf("expected 8 templated and 3 LLM-owned files, got %d and %d", result.TemplatedFiles, result.LLMFiles)
	}
	if result.KeptFiles == nil || len(result.KeptFiles) != 0 || result.LLMOwnedFiles == nil {
		t.Errorf("expected empty, non-nil lists, got kept %#v and owned %#v", result.KeptFiles, result.LLMOwnedFiles)
	}
	if result.Target != buildmodels.CompileTargetTypeScript || result.OutDirectory != outputStore.RootDirectory() || result.SpecHash != typeScriptTargetTestHash {
		t.Errorf("unexpected target, root or hash: %+v", result)
	}
	if result.SpecID != "x-scheduled-posts" || result.NodeCount != 5 {
		t.Errorf("expected spec id x-scheduled-posts and 5 nodes, got %q and %d", result.SpecID, result.NodeCount)
	}
	if result.Checked || result.NodeVersion != "" {
		t.Errorf("expected the target to leave the check to the service, got checked %v and version %q", result.Checked, result.NodeVersion)
	}
}

// T49 (R12, E02, E31): an output root that is a file is ErrWritingCompiledProject (exit 1) naming a path, never a raw OS error.
func TestTypeScriptTargetReportsAWriteErrorWhenTheOutRootIsAFile(t *testing.T) {
	notAFolder := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(notAFolder, []byte("a file\n"), 0o600); err != nil {
		t.Fatalf("could not prepare the file: %v", err)
	}
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())

	_, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), storage.NewLocalFileStore(notAFolder))

	var writingError *builderrors.ErrWritingCompiledProject
	if !errors.As(err, &writingError) {
		t.Fatalf("expected ErrWritingCompiledProject, got %v", err)
	}
	// The stub check (FileExists) or the first write fails first; either way the error names the path.
	if writingError.Path == "" || !strings.Contains(err.Error(), writingError.Path) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected a named path and exit 1, got %q and %d", writingError.Path, sharederrors.ExitCodeFor(err))
	}
}

// T50 (§4.6, E05): workflow.ts builds projectDirectory from import.meta.url with fileURLToPath, so a project
// folder with a space (%20 in the URL) still works.
func TestWorkflowTemplateBuildsProjectDirectoryWithFileURLToPath(t *testing.T) {
	templatePath := assets.TypeScriptProjectTemplateDirectory + "/src/workflow.ts.tmpl"

	content, err := fs.ReadFile(assets.TypeScriptTemplateFiles, templatePath)

	if err != nil {
		t.Fatalf("expected %s, got %v", templatePath, err)
	}
	if !strings.Contains(string(content), "fileURLToPath(") || !strings.Contains(string(content), "import.meta.url") {
		t.Error("expected workflow.ts to build projectDirectory with fileURLToPath(import.meta.url)")
	}
	if strings.Contains(string(content), ".pathname") {
		t.Error("expected workflow.ts not to use URL.pathname, which keeps %20 in folder names")
	}
}

// T56 (§4.6, E24): the prompt stub holds the spec's prompt text unchanged (never parsed as a template); a value
// ending in .md, or a blank one, gives the line "Write the prompt for <id> here.".
func TestTypeScriptTargetWritesPromptStubFromPromptText(t *testing.T) {
	testCases := []struct {
		name             string
		prompt           string
		expectedContains string
	}{
		{name: "plain text", prompt: "Write one post.", expectedContains: "Write one post."},
		{name: "template-like text", prompt: "Use {{name}} and <% .Raw %> as they are.", expectedContains: "Use {{name}} and <% .Raw %> as they are."},
		{name: "unicode", prompt: "Résumé ✓ — 日本", expectedContains: "Résumé ✓ — 日本"},
		{name: "a markdown file name", prompt: "prompts/draft.md", expectedContains: "Write the prompt for draft here."},
		{name: "blank", prompt: "   ", expectedContains: "Write the prompt for draft here."},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newXPostingCompileSpec()
			spec.Nodes[1].Prompt = testCase.prompt
			target := newRealTypeScriptTargetForTest(t)
			outputStore := storage.NewMemoryFileStore()

			_, err := target.Compile(spec, testutil.NewJobSearchIntent(), outputStore)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if prompt := typeScriptTargetReadFile(t, outputStore, "prompts/draft.md"); !strings.Contains(prompt, testCase.expectedContains) {
				t.Errorf("expected %q in the prompt stub, got %q", testCase.expectedContains, prompt)
			}
		})
	}
}

// T57 (R09, E29): when the store cannot say whether a stub exists, the compile stops with
// ErrWritingCompiledProject (the cause kept) and writes nothing, so an existing stub is never overwritten.
func TestTypeScriptTargetStopsWhenStubExistenceCannotBeChecked(t *testing.T) {
	failingStore := &compileCountingFailingStore{FileStore: storage.NewMemoryFileStore(), fileExistsError: testutil.ErrDiskFull}
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates())

	_, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), failingStore)

	var writingError *builderrors.ErrWritingCompiledProject
	if !errors.As(err, &writingError) {
		t.Fatalf("expected ErrWritingCompiledProject, got %v", err)
	}
	if !errors.Is(err, testutil.ErrDiskFull) || writingError.Path == "" {
		t.Errorf("expected the cause kept and a path named, got %v", err)
	}
	if len(failingStore.writtenPaths) != 0 {
		t.Errorf("expected nothing written, got %v", failingStore.writtenPaths)
	}
}

// S53 decision F: workflow.ts carries the failure notify target the generated run_workflow notifies on a failed run:
// the spec's on_error.notify, else the intent's failure_policy.notify, else "" (trimmed, always a JSON string). A design
// that names the contract's failure_policy instead of a target means the contract's notice.
func TestTypeScriptTargetRendersTheFailureNotifyTarget(t *testing.T) {
	testCases := []struct {
		name           string
		specOnError    *designmodels.SpecErrorPolicy
		intentNotify   string
		expectedTarget string
	}{
		{name: "spec on_error wins", specOnError: &designmodels.SpecErrorPolicy{Notify: " slack:#ops "}, intentNotify: "email:me", expectedTarget: `"slack:#ops"`},
		{name: "intent failure_policy when on_error is blank", specOnError: &designmodels.SpecErrorPolicy{Notify: "  "}, intentNotify: "email:me", expectedTarget: `"email:me"`},
		{name: "intent failure_policy without on_error", specOnError: nil, intentNotify: "email", expectedTarget: `"email"`},
		{name: "the default notice is the failure log", specOnError: nil, intentNotify: shared.DefaultFailureNotify, expectedTarget: `"log:"`},
		{name: "the default notice of an older contract is the failure log", specOnError: nil, intentNotify: "forge status", expectedTarget: `"log:"`},
		{name: "spec on_error wins over the default notice", specOnError: &designmodels.SpecErrorPolicy{Notify: "slack:#ops"}, intentNotify: shared.DefaultFailureNotify, expectedTarget: `"slack:#ops"`},
		{name: "the default notice copied into the design", specOnError: &designmodels.SpecErrorPolicy{Notify: shared.DefaultFailureNotify}, intentNotify: "email", expectedTarget: `"log:"`},
		{name: "a reference to the contract is the contract's notice", specOnError: &designmodels.SpecErrorPolicy{Notify: " intent.failure_policy "}, intentNotify: "slack:#ops", expectedTarget: `"slack:#ops"`},
		{name: "a reference to the contract's notify field", specOnError: &designmodels.SpecErrorPolicy{Notify: "intent.failure_policy.notify"}, intentNotify: "slack:#ops", expectedTarget: `"slack:#ops"`},
		{name: "a reference to the default notice is the failure log", specOnError: &designmodels.SpecErrorPolicy{Notify: "intent.failure_policy"}, intentNotify: shared.DefaultFailureNotify, expectedTarget: `"log:"`},
		{name: "a reference to a contract without a notice", specOnError: &designmodels.SpecErrorPolicy{Notify: "intent.failure_policy"}, intentNotify: "", expectedTarget: `""`},
		{name: "neither", specOnError: nil, intentNotify: "", expectedTarget: `""`},
		{name: "quotes are escaped", specOnError: &designmodels.SpecErrorPolicy{Notify: `slack:"#ops"`}, intentNotify: "", expectedTarget: `"slack:\"#ops\""`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := typeScriptTargetSpecWithNodes(typeScriptTargetTransformNodes("only"), nil)
			spec.OnError = testCase.specOnError
			intent := testutil.NewJobSearchIntent()
			intent.FailurePolicy.Notify = testCase.intentNotify
			target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplatesWith("typescript/project/notify.json.tmpl", "<% .NotifyTargetJSON %>"))
			outputStore := newTypeScriptTargetRecordingStore()

			_, err := target.Compile(spec, intent, outputStore)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if rendered := typeScriptTargetReadFile(t, outputStore, "notify.json"); rendered != testCase.expectedTarget {
				t.Errorf("expected notify target %s, got %s", testCase.expectedTarget, rendered)
			}
		})
	}
}

// S53 decision F: a nil intent (no failure_policy) still renders an empty notify target.
func TestTypeScriptTargetRendersAnEmptyNotifyTargetWithoutAnIntent(t *testing.T) {
	spec := typeScriptTargetSpecWithNodes(typeScriptTargetTransformNodes("only"), nil)
	spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerWebhook}
	target := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplatesWith("typescript/project/notify.json.tmpl", "<% .NotifyTargetJSON %>"))
	outputStore := newTypeScriptTargetRecordingStore()

	_, err := target.Compile(spec, nil, outputStore)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if rendered := typeScriptTargetReadFile(t, outputStore, "notify.json"); rendered != `""` {
		t.Errorf("expected an empty notify target, got %s", rendered)
	}
}
