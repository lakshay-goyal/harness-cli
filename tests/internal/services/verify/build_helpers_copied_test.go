package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Test helpers copied from the build package tests, because a test can only use helpers of its own package.

// agentSDKSmallTemplates returns a small template tree: agent.ts holding the definition, a prompt stub and verbatim files.
func agentSDKSmallTemplates() fstest.MapFS {
	return fstest.MapFS{
		"agentsdk/project/src/agent.ts.tmpl":            {Data: []byte("export const definition = <% .DefinitionJSON %>;\n")},
		"agentsdk/project/prompts/NODE_ID.md.stub.tmpl": {Data: []byte("<% .PromptStub %>")},
		"agentsdk/project/tsconfig.json":                {Data: []byte("{}\n")},
		"agentsdk/project/src/forge/tool_guard.ts":      {Data: []byte("export const guard = 1;\n")},
		"agentsdk/project/src/forge/tool_guard.test.ts": {Data: []byte("// a test\n")},
	}
}

// agentSDKSmallTemplatesWith returns the small tree plus one extra file.
func agentSDKSmallTemplatesWith(templatePath string, content string) fstest.MapFS {
	templateFiles := agentSDKSmallTemplates()
	templateFiles[templatePath] = &fstest.MapFile{Data: []byte(content)}
	return templateFiles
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

// testGenerationAllKindsSpec returns a spec with one node of each generated kind (two actions: a read and an unsafe
// write) plus an llm and a branch node, in a chain, with a London schedule. It also compiles with S34.
func testGenerationAllKindsSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "all-kinds-tests",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9,13,18 * * 1-5", Timezone: "Europe/London"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Rows": {Type: "object", Required: []string{"items"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"items": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
			}},
			"Shaped": {Type: "object", Required: []string{"items", "count"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"items": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
				"count": {Type: "integer"},
			}},
			"Summary": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch", Kind: designmodels.NodeKindAction, Uses: "mcp:sheets/read_rows", Effects: designmodels.NodeEffectRead, In: map[string]string{"fired": "start.out"},
				Out: designmodels.NodeOutput{Schema: "Rows"}, Retry: &designmodels.RetryPolicy{On: []string{"5xx"}, Max: 2, Backoff: designmodels.RetryBackoffExponential},
				Verify: designmodels.NodeVerify{Fixtures: []string{"rows_ok"}, Assert: []string{"out.items != null"}}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, In: map[string]string{"items": "fetch.out.items"}, Out: designmodels.NodeOutput{Schema: "Shaped"},
				Verify: designmodels.NodeVerify{Fixtures: []string{"two_rows"}, Assert: []string{"out.count == 2", "ledger: at most 3 per day"}}},
			{ID: "review", Kind: designmodels.NodeKindCheck, Rules: []string{"non_empty"}, OnFail: "stop", In: map[string]string{"shape": "shape.out"},
				Verify: designmodels.NodeVerify{Fixtures: []string{"good_one"}, Mutants: []string{"empty_items", "missing_items"}}},
			{ID: "write_text", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "Summarise the rows.", In: map[string]string{"shape": "shape.out"}, Out: designmodels.NodeOutput{Schema: "Summary"}},
			{ID: "route", Kind: designmodels.NodeKindBranch, In: map[string]string{"summary": "write_text.out"}},
			{ID: "each", Kind: designmodels.NodeKindMap, In: map[string]string{"items": "shape.out.items"}},
			{ID: "pause", Kind: designmodels.NodeKindWait, Timeout: "2h", In: map[string]string{"items": "each.out"}},
			{ID: "approve", Kind: designmodels.NodeKindHuman, Human: &designmodels.HumanGate{Channel: "email", Timeout: "1h"}, In: map[string]string{"summary": "write_text.out"}},
			{ID: "publish", Kind: designmodels.NodeKindAction, Uses: "mcp:x/create_post", Effects: designmodels.NodeEffectExternalWrite, In: map[string]string{"text": "write_text.out.text"},
				IdempotencyKey: "sha256(write_text.out.text)", Replay: designmodels.NodeReplayUnsafe, Timeout: "30s",
				Retry: &designmodels.RetryPolicy{On: []string{"429", "5xx"}, Max: 3, Backoff: designmodels.RetryBackoffExponential, RespectRetryAfter: true}},
			{ID: "remember", Kind: designmodels.NodeKindStore, IdempotencyKey: "sha256(run_id, shape.out)", In: map[string]string{"shape": "shape.out"}},
		},
		Edges: [][2]string{
			{"start", "fetch"}, {"fetch", "shape"}, {"shape", "review"}, {"review", "write_text"}, {"write_text", "route"},
			{"route", "each"}, {"each", "pause"}, {"pause", "approve"}, {"approve", "publish"}, {"publish", "remember"},
		},
	}
}

// testGenerationGenerate runs GenerateNodeTests with the embedded templates into a fresh memory store.
func testGenerationGenerate(t *testing.T, spec *designmodels.WorkflowSpec) ([]string, types.FileStore) {
	t.Helper()

	outputStore := storage.NewMemoryFileStore()
	paths, err := newTestGenerationServiceForTest(t).GenerateNodeTests(spec, outputStore)
	if err != nil {
		t.Fatalf("expected %s to generate, got %v", spec.ID, err)
	}
	return paths, outputStore
}

// newTestGenerationServiceWithLogger builds the service on the embedded node test templates.
func newTestGenerationServiceWithLogger(t *testing.T, logger *slog.Logger) types.TestGenerationService {
	t.Helper()

	service, err := build.NewTestGenerationService(assets.NodeTestTemplateFiles, logger)
	if err != nil {
		t.Fatalf("could not build the test generation service: %v", err)
	}
	return service
}

// newTestGenerationServiceForTest builds the service on the embedded templates with a silent logger.
func newTestGenerationServiceForTest(t *testing.T) types.TestGenerationService {
	t.Helper()

	return newTestGenerationServiceWithLogger(t, testutil.DiscardLogger())
}

// typeScriptNodeTestTimeout bounds each real node run of T42.
const typeScriptNodeTestTimeout = 3 * time.Minute

// typeScriptNodeVersionPattern reads vMAJOR.MINOR.PATCH from `node --version`.
var typeScriptNodeVersionPattern = regexp.MustCompile(`^v([0-9]+)\.([0-9]+)\.([0-9]+)`)

// typeScriptNodeCommandOrSkip returns the node program to use, or skips the test when node ≥ 22.18 is missing.
func typeScriptNodeCommandOrSkip(t *testing.T) string {
	t.Helper()

	nodeCommand := os.Getenv("FORGE_NODE_COMMAND")
	if strings.TrimSpace(nodeCommand) == "" {
		nodeCommand = "node"
	}
	output, err := exec.CommandContext(context.Background(), nodeCommand, "--version").Output()
	if err != nil {
		t.Skip("node ≥ 22.18 not available")
	}
	match := typeScriptNodeVersionPattern.FindStringSubmatch(strings.TrimSpace(string(output)))
	if match == nil {
		t.Skip("node ≥ 22.18 not available")
	}
	major, _ := strconv.Atoi(match[1])
	minor, _ := strconv.Atoi(match[2])
	if major < 22 || (major == 22 && minor < 18) {
		t.Skip("node ≥ 22.18 not available")
	}
	return nodeCommand
}

// typeScriptNodeRun runs node with arguments in the folder and returns stdout, stderr and the exit code.
func typeScriptNodeRun(t *testing.T, nodeCommand string, folder string, arguments ...string) (string, string, int) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), typeScriptNodeTestTimeout)
	defer cancel()
	command := exec.CommandContext(ctx, nodeCommand, arguments...)
	command.Dir = folder
	var standardOutput, errorOutput bytes.Buffer
	command.Stdout = &standardOutput
	command.Stderr = &errorOutput
	err := command.Run()
	if err == nil {
		return standardOutput.String(), errorOutput.String(), 0
	}
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		t.Fatalf("could not run node %v: %v", arguments, err)
	}
	return standardOutput.String(), errorOutput.String(), exitError.ExitCode()
}

// typeScriptTargetTestHash is the spec hash every target test uses, so outputs never depend on S05's hash code.
const typeScriptTargetTestHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// typeScriptTargetFixedHash is the hashSpec function of the target tests.
func typeScriptTargetFixedHash(spec *designmodels.WorkflowSpec) (string, error) {
	return typeScriptTargetTestHash, nil
}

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

// newRealTypeScriptTargetForTest builds the target on the embedded templates and runtime.
func newRealTypeScriptTargetForTest(t *testing.T) types.CompileTarget {
	t.Helper()

	target, err := typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the TypeScript target on the embedded templates: %v", err)
	}
	return target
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

// errTypeScriptTargetHashError is the error the failing hash function returns.
var errTypeScriptTargetHashError = errors.New("cannot hash the spec")

// typeScriptTargetFailingHash is a hashSpec that always fails.
func typeScriptTargetFailingHash(spec *designmodels.WorkflowSpec) (string, error) {
	return "", errTypeScriptTargetHashError
}
