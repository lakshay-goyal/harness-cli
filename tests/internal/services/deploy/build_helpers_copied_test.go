package deploy_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	compiletarget "harness_cli/compile-target"
	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
)

// Test helpers copied from the build package tests, because a test can only use helpers of its own package.

// typeScriptGoldenContains reports whether a list holds a value.
func typeScriptGoldenContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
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

// newRealTypeScriptTargetForTest builds the target on the embedded templates and runtime.
func newRealTypeScriptTargetForTest(t *testing.T) compiletarget.CompileTarget {
	t.Helper()

	target, err := typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the TypeScript target on the embedded templates: %v", err)
	}
	return target
}
