package build_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	n8n "harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// n8nTestHash is the spec hash every n8n target test uses.
const n8nTestHash = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"

// n8nTestHashSpec is the hashSpec function of the n8n target tests.
func n8nTestHashSpec(spec *designmodels.WorkflowSpec) (string, error) {
	return n8nTestHash, nil
}

// errN8nTestHashError is the error the failing hash function returns.
var errN8nTestHashError = errors.New("cannot hash the spec")

// n8nTestFailingHashSpec is a hashSpec that always fails.
func n8nTestFailingHashSpec(spec *designmodels.WorkflowSpec) (string, error) {
	return "", errN8nTestHashError
}

// n8nTestNewTarget builds the n8n target on the embedded catalog.
func n8nTestNewTarget(t *testing.T) types.CompileTarget {
	t.Helper()

	target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, n8nTestHashSpec)
	if err != nil {
		t.Fatalf("could not build the n8n target on the embedded catalog: %v", err)
	}
	return target
}

// n8nTestCatalog decodes the embedded catalog.
func n8nTestCatalog(t *testing.T) buildmodels.N8nNodeTypeCatalog {
	t.Helper()

	var catalog buildmodels.N8nNodeTypeCatalog
	if err := json.Unmarshal(assets.N8nNodeTypesJSON, &catalog); err != nil {
		t.Fatalf("the embedded n8n catalog does not decode: %v", err)
	}
	return catalog
}

// n8nTestOutput is everything one successful n8n compile wrote.
type n8nTestOutput struct {
	Result       buildmodels.CompileResult
	Store        *storage.MemoryFileStore
	Workflow     buildmodels.N8nWorkflow
	Mock         buildmodels.N8nWorkflow
	Report       buildmodels.N8nCompileReport
	WorkflowText string
}

// n8nTestCompile compiles a spec into a fresh memory store and decodes the three files; any error fails the test.
func n8nTestCompile(t *testing.T, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) n8nTestOutput {
	t.Helper()

	store := storage.NewMemoryFileStore()
	result, err := n8nTestNewTarget(t).Compile(spec, intent, store)
	if err != nil {
		t.Fatalf("expected %s to compile to n8n, got %v", spec.ID, err)
	}
	output := n8nTestOutput{Result: result, Store: store}
	output.WorkflowText = n8nTestRead(t, store, n8n.N8nWorkflowPath)
	n8nTestDecode(t, output.WorkflowText, &output.Workflow)
	n8nTestDecode(t, n8nTestRead(t, store, n8n.N8nMockWorkflowPath), &output.Mock)
	n8nTestDecode(t, n8nTestRead(t, store, n8n.N8nReportPath), &output.Report)
	return output
}

// n8nTestRead reads one output file or fails the test.
func n8nTestRead(t *testing.T, store types.FileStore, path string) string {
	t.Helper()

	data, err := store.ReadFile(path)
	if err != nil {
		t.Fatalf("expected output %q, got %v", path, err)
	}
	return string(data)
}

// n8nTestDecode decodes JSON text into target or fails the test.
func n8nTestDecode(t *testing.T, text string, target any) {
	t.Helper()

	if err := json.Unmarshal([]byte(text), target); err != nil {
		t.Fatalf("output is not valid JSON: %v\n%s", err, text)
	}
}

// n8nTestJSONObject decodes a JSON object literal, so expected parameters compare with decoded ones.
func n8nTestJSONObject(t *testing.T, text string) map[string]any {
	t.Helper()

	object := map[string]any{}
	n8nTestDecode(t, text, &object)
	return object
}

// n8nTestNode returns the n8n node with that name or fails the test.
func n8nTestNode(t *testing.T, workflow buildmodels.N8nWorkflow, name string) buildmodels.N8nNode {
	t.Helper()

	for _, node := range workflow.Nodes {
		if node.Name == name {
			return node
		}
	}
	t.Fatalf("expected an n8n node named %q, got %v", name, n8nTestNodeNames(workflow))
	return buildmodels.N8nNode{}
}

// n8nTestNodeNames lists the node names of a workflow in file order.
func n8nTestNodeNames(workflow buildmodels.N8nWorkflow) []string {
	names := []string{}
	for _, node := range workflow.Nodes {
		names = append(names, node.Name)
	}
	return names
}

// n8nTestReportNode returns the report entry of a spec node (or "Trigger") or fails the test.
func n8nTestReportNode(t *testing.T, report buildmodels.N8nCompileReport, nodeID string) buildmodels.N8nNodeReport {
	t.Helper()

	for _, entry := range report.Nodes {
		if entry.NodeID == nodeID {
			return entry
		}
	}
	t.Fatalf("expected a report entry for %q, got %+v", nodeID, report.Nodes)
	return buildmodels.N8nNodeReport{}
}

// n8nTestSpec returns a scheduled spec with a time zone and these nodes and edges.
func n8nTestSpec(nodes []designmodels.SpecNode, edges [][2]string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "n8n-small",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5", Timezone: "Europe/London"},
		Nodes:   nodes,
		Edges:   edges,
	}
}

// n8nTestAction returns a read action node on a connector.
func n8nTestAction(identifier string, uses string) designmodels.SpecNode {
	return designmodels.SpecNode{ID: identifier, Kind: designmodels.NodeKindAction, Uses: uses, Effects: designmodels.NodeEffectRead}
}

// n8nTestProblems fails the test unless err is ErrN8nConstructsUnsupported with exit 2; it returns the problems.
func n8nTestProblems(t *testing.T, err error) []string {
	t.Helper()

	var unsupportedError *builderrors.ErrN8nConstructsUnsupported
	if !errors.As(err, &unsupportedError) {
		t.Fatalf("expected ErrN8nConstructsUnsupported, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
	}
	return unsupportedError.Problems
}

// n8nTestRootedStore is a memory store that reports another root folder.
type n8nTestRootedStore struct {
	types.FileStore
	root string
}

// RootDirectory returns the chosen root.
func (store n8nTestRootedStore) RootDirectory() string { return store.root }

// n8nTestChangeCatalog decodes the embedded catalog, lets change edit it and encodes it again.
func n8nTestChangeCatalog(t *testing.T, change func(catalog map[string]any)) []byte {
	t.Helper()

	catalog := map[string]any{}
	if err := json.Unmarshal(assets.N8nNodeTypesJSON, &catalog); err != nil {
		t.Fatalf("the embedded n8n catalog does not decode: %v", err)
	}
	change(catalog)
	data, err := json.Marshal(catalog)
	if err != nil {
		t.Fatalf("could not encode the changed catalog: %v", err)
	}
	return data
}

// n8nTestCatalogEntry returns one entry of the "nodes" or "connectors" group of a decoded catalog.
func n8nTestCatalogEntry(catalog map[string]any, group string, key string) map[string]any {
	return catalog[group].(map[string]any)[key].(map[string]any)
}

// T01 (R01): the embedded catalog decodes, the target is named n8n and every docs link is on docs.n8n.io.
func TestNewN8nTargetLoadsTheEmbeddedCatalog(t *testing.T) {
	target := n8nTestNewTarget(t)

	if target.Name() != buildmodels.CompileTargetN8n || target.Name() != "n8n" {
		t.Errorf("expected the name n8n, got %q", target.Name())
	}
	catalog := n8nTestCatalog(t)
	if catalog.SchemaVersion != buildmodels.CurrentN8nNodeTypeCatalogVersion {
		t.Errorf("expected schema version %d, got %d", buildmodels.CurrentN8nNodeTypeCatalogVersion, catalog.SchemaVersion)
	}
	for key, entry := range catalog.Nodes {
		if !strings.HasPrefix(entry.Docs, "https://docs.n8n.io/") {
			t.Errorf("nodes.%s docs %q is not on docs.n8n.io", key, entry.Docs)
		}
	}
	for key, entry := range catalog.Connectors {
		if !strings.HasPrefix(entry.Docs, "https://docs.n8n.io/") {
			t.Errorf("connectors.%s docs %q is not on docs.n8n.io", key, entry.Docs)
		}
	}
}

// T02 (R01, E19, E20, E15, E16, E17): a broken catalog is ErrN8nNodeTypesInvalid (exit 1) naming the problem.
func TestNewN8nTargetRejectsBrokenCatalog(t *testing.T) {
	testCases := []struct {
		name           string
		catalog        []byte
		expectedReason string
	}{
		{name: "not json", catalog: []byte("{not json")},
		{name: "nil bytes", catalog: nil},
		{name: "empty bytes", catalog: []byte("")},
		{name: "json null", catalog: []byte("null")},
		{name: "schema 2", catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) { catalog["schema_version"] = 2 })},
		{name: "E19 data_table missing", expectedReason: "nodes.data_table is missing",
			catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) { delete(catalog["nodes"].(map[string]any), "data_table") })},
		{name: "E20 type_version zero", expectedReason: "nodes.code type_version must be above 0",
			catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) { n8nTestCatalogEntry(catalog, "nodes", "code")["type_version"] = 0 })},
		{name: "negative type_version",
			catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) { n8nTestCatalogEntry(catalog, "nodes", "wait")["type_version"] = -1 })},
		{name: "blank type",
			catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) { n8nTestCatalogEntry(catalog, "nodes", "webhook")["type"] = "  " })},
		{name: "connector with a blank type",
			catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) { n8nTestCatalogEntry(catalog, "connectors", "slack")["type"] = "" })},
		{name: "connector with a blank credential type",
			catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) { n8nTestCatalogEntry(catalog, "connectors", "x")["credential_type"] = "" })},
		{name: "anthropic chat model with a blank credential type",
			catalog: n8nTestChangeCatalog(t, func(catalog map[string]any) {
				n8nTestCatalogEntry(catalog, "nodes", "anthropic_chat_model")["credential_type"] = ""
			})},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			target, err := n8n.NewTarget(testCase.catalog, n8nTestHashSpec)

			var invalidError *builderrors.ErrN8nNodeTypesInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrN8nNodeTypesInvalid, got %v (target %v)", err, target)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
			}
			if strings.TrimSpace(invalidError.Reason) == "" {
				t.Error("expected the error to name the problem")
			}
			if testCase.expectedReason != "" && invalidError.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidError.Reason)
			}
			if expectedText := "the embedded n8n node-type catalog is broken: " + invalidError.Reason; err.Error() != expectedText {
				t.Errorf("expected message %q, got %q", expectedText, err.Error())
			}
			var errorCoder types.ErrorCoder
			if !errors.As(err, &errorCoder) || errorCoder.ErrorCode() != "n8n_node_types_invalid" {
				t.Errorf("expected error code n8n_node_types_invalid, got %v", err)
			}
		})
	}
}

// T03 (R02, E01, E02, E23): every unsupported construct is listed in order, exit 2, and nothing is written.
func TestN8nCompileRefusesUnsupportedConstructsAndWritesNothing(t *testing.T) {
	cycleNodes := []designmodels.SpecNode{n8nTestAction("a", "mcp:x/p"), n8nTestAction("b", "mcp:x/p")}
	testCases := []struct {
		name             string
		spec             *designmodels.WorkflowSpec
		expectedProblems []string
	}{
		{name: "poll trigger", spec: n8nTestWithTrigger(designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: "5m"}, nil), expectedProblems: []string{"trigger: poll triggers have no n8n form; use a schedule trigger and a read action"}},
		{name: "every schedule", spec: n8nTestWithTrigger(designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Every: "weekday 08:00"}, nil), expectedProblems: []string{"trigger: n8n needs a cron schedule; write the trigger with cron instead of every"}},
		{name: "agent branch map", spec: n8nTestSpec([]designmodels.SpecNode{
			{ID: "r", Kind: designmodels.NodeKindAgent}, {ID: "b", Kind: designmodels.NodeKindBranch}, {ID: "m", Kind: designmodels.NodeKindMap},
		}, nil), expectedProblems: []string{
			`node "r" (agent): agent nodes compile with --target agent-sdk`,
			`node "b" (branch): branch conditions have no n8n form yet; use --target typescript`,
			`node "m" (map): map nodes have no n8n form yet; use --target typescript`,
		}},
		{name: "action with a bad uses", spec: n8nTestSpec([]designmodels.SpecNode{{ID: "p", Kind: designmodels.NodeKindAction, Uses: "http://x"}}, nil),
			expectedProblems: []string{`node "p" (action): uses must look like mcp:<connector>/<operation>`}},
		{name: "cron starting with equals", spec: func() *designmodels.WorkflowSpec {
			spec := n8nTestSpec(nil, nil)
			spec.Trigger.Cron = "={{$env.X}} * * * *"
			return spec
		}(), expectedProblems: []string{`trigger: cron must not start with "="; n8n would run it as an expression`}},
		{name: "cron starting with space then equals", spec: func() *designmodels.WorkflowSpec {
			spec := n8nTestSpec(nil, nil)
			spec.Trigger.Cron = " =1 * * * *"
			return spec
		}(), expectedProblems: []string{`trigger: cron must not start with "="; n8n would run it as an expression`}},
		{name: "llm model starting with equals", spec: n8nTestSpec([]designmodels.SpecNode{{ID: "w", Kind: designmodels.NodeKindLLM, Model: "={{ $json.x }}", Prompt: "p"}}, nil),
			expectedProblems: []string{`node "w" (llm): model must not start with "="; n8n would run it as an expression`}},
		{name: "E03 cycle", spec: n8nTestSpec(cycleNodes, [][2]string{{"a", "b"}, {"b", "a"}}),
			expectedProblems: []string{"edges: the edges form a cycle through a, b"}},
		{name: "E01 order", spec: func() *designmodels.WorkflowSpec {
			spec := n8nTestSpec([]designmodels.SpecNode{{ID: "r", Kind: designmodels.NodeKindAgent}, {ID: "m", Kind: designmodels.NodeKindMap}}, nil)
			spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerPoll, Every: "5m"}
			return spec
		}(), expectedProblems: []string{
			"trigger: poll triggers have no n8n form; use a schedule trigger and a read action",
			`node "r" (agent): agent nodes compile with --target agent-sdk`,
			`node "m" (map): map nodes have no n8n form yet; use --target typescript`,
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := newTypeScriptTargetRecordingStore()

			_, err := n8nTestNewTarget(t).Compile(testCase.spec, nil, store)

			problems := n8nTestProblems(t, err)
			if !reflect.DeepEqual(problems, testCase.expectedProblems) {
				t.Errorf("expected problems %q, got %q", testCase.expectedProblems, problems)
			}
			typeScriptTargetExpectNothingWritten(t, store)
		})
	}
}

// T03 (E02): twelve problems list ten and say how many more there are.
func TestN8nCompileTruncatesTheProblemMessageAfterTen(t *testing.T) {
	nodes := []designmodels.SpecNode{}
	expectedProblems := []string{}
	for _, identifier := range []string{"a1", "a2", "a3", "a4", "a5", "a6", "a7", "a8", "a9", "a10", "a11", "a12"} {
		nodes = append(nodes, designmodels.SpecNode{ID: identifier, Kind: designmodels.NodeKindAgent})
		expectedProblems = append(expectedProblems, `node "`+identifier+`" (agent): agent nodes compile with --target agent-sdk`)
	}

	_, err := n8nTestNewTarget(t).Compile(n8nTestSpec(nodes, nil), nil, storage.NewMemoryFileStore())

	problems := n8nTestProblems(t, err)
	if len(problems) != 12 {
		t.Fatalf("expected 12 problems, got %d", len(problems))
	}
	expectedMessage := "cannot compile to n8n: " + strings.Join(expectedProblems[:10], "; ") + "; and 2 more"
	if err.Error() != expectedMessage {
		t.Errorf("expected message:\n%s\ngot:\n%s", expectedMessage, err.Error())
	}
}

// T19 (E03, E04, E05, E07, E09): cycle ids, problem order inside the trigger line, and no hang on a cycle.
func TestN8nCompileReportsCyclesAndTriggerProblemsInOrder(t *testing.T) {
	nodes := []designmodels.SpecNode{n8nTestAction("a", "mcp:x/p"), n8nTestAction("b", "mcp:x/p"), n8nTestAction("c", "mcp:x/p"),
		n8nTestAction("d", "mcp:x/p"), n8nTestAction("e", "mcp:x/p")}
	testCases := []struct {
		name            string
		edges           [][2]string
		expectedProblem string
	}{
		{name: "self edge", edges: [][2]string{{"a", "a"}}, expectedProblem: "edges: the edges form a cycle through a"},
		{name: "downstream nodes are not listed", edges: [][2]string{{"a", "b"}, {"b", "a"}, {"b", "c"}}, expectedProblem: "edges: the edges form a cycle through a, b"},
		{name: "two cycles list every cycle member in spec order", edges: [][2]string{{"a", "b"}, {"b", "a"}, {"d", "e"}, {"e", "d"}}, expectedProblem: "edges: the edges form a cycle through a, b, d, e"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := n8nTestNewTarget(t).Compile(n8nTestSpec(nodes, testCase.edges), nil, storage.NewMemoryFileStore())

			problems := n8nTestProblems(t, err)
			if !reflect.DeepEqual(problems, []string{testCase.expectedProblem}) {
				t.Errorf("expected %q, got %q", testCase.expectedProblem, problems)
			}
		})
	}
	t.Run("every and an equals cron on one trigger", func(t *testing.T) {
		spec := n8nTestSpec(nil, nil)
		spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "=1 * * * *", Every: "5m"}

		_, err := n8nTestNewTarget(t).Compile(spec, nil, storage.NewMemoryFileStore())

		problems := n8nTestProblems(t, err)
		if len(problems) != 2 || !strings.Contains(problems[0], "write the trigger with cron instead of every") || !strings.Contains(problems[1], `must not start with "="`) {
			t.Errorf("expected the every problem, then the equals problem, got %q", problems)
		}
	})
	t.Run("cron and every both set reports every", func(t *testing.T) {
		spec := n8nTestSpec(nil, nil)
		spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * *", Every: "5m"}

		_, err := n8nTestNewTarget(t).Compile(spec, nil, storage.NewMemoryFileStore())

		problems := n8nTestProblems(t, err)
		if len(problems) != 1 || !strings.Contains(problems[0], "write the trigger with cron instead of every") {
			t.Errorf("expected the every problem, got %q", problems)
		}
	})
	t.Run("neither cron nor every does not panic", func(t *testing.T) {
		spec := n8nTestSpec(nil, nil)
		spec.Trigger = designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule}

		defer func() {
			if recovered := recover(); recovered != nil {
				t.Fatalf("the target panicked: %v", recovered)
			}
		}()
		_, _ = n8nTestNewTarget(t).Compile(spec, nil, storage.NewMemoryFileStore())
	})
}

// T20 (E08, E10): a leading space before "=" is still refused, and uses must be exactly mcp:<connector>/<operation>.
func TestN8nCompileRefusesMalformedUsesAndPaddedEqualsText(t *testing.T) {
	badUses := []string{"mcp:x/", "mcp:/op", "mcp:a/b/c", "mcp:", "mcp:x", "mcp: x/op", "mcp:x /op", "", "MCP:x/op", "x/op"}
	for _, uses := range badUses {
		t.Run("uses "+uses, func(t *testing.T) {
			spec := n8nTestSpec([]designmodels.SpecNode{{ID: "p", Kind: designmodels.NodeKindAction, Uses: uses}}, nil)

			_, err := n8nTestNewTarget(t).Compile(spec, nil, storage.NewMemoryFileStore())

			problems := n8nTestProblems(t, err)
			if !reflect.DeepEqual(problems, []string{`node "p" (action): uses must look like mcp:<connector>/<operation>`}) {
				t.Errorf("unexpected problems %q", problems)
			}
		})
	}
	t.Run("llm model with a leading space", func(t *testing.T) {
		spec := n8nTestSpec([]designmodels.SpecNode{{ID: "w", Kind: designmodels.NodeKindLLM, Model: "  =x", Prompt: "p"}}, nil)

		_, err := n8nTestNewTarget(t).Compile(spec, nil, storage.NewMemoryFileStore())

		if problems := n8nTestProblems(t, err); len(problems) != 1 {
			t.Errorf("expected one problem, got %q", problems)
		}
	})
}

// T21 (E17, E18): a nil hashSpec or a nil spec returns an error and never panics.
func TestN8nTargetRefusesNilHashFunctionAndNilSpec(t *testing.T) {
	defer func() {
		if recovered := recover(); recovered != nil {
			t.Fatalf("the target panicked: %v", recovered)
		}
	}()

	if _, err := n8n.NewTarget(assets.N8nNodeTypesJSON, nil); err == nil {
		t.Error("expected an error for a nil hashSpec")
	}
	_, err := n8nTestNewTarget(t).Compile(nil, nil, storage.NewMemoryFileStore())
	if err == nil {
		t.Error("expected an error for a nil spec")
	}
}

// T13 (R03, R04, 012 D109): four files, two-space indented with one final newline, and the R04 result. The side file
// forge_workflow.json is written last, after the three files that n8n itself reads.
func TestN8nCompileWritesFourFilesAndReturnsResult(t *testing.T) {
	store := newTypeScriptTargetRecordingStore()

	result, err := n8nTestNewTarget(t).Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), store)

	if err != nil {
		t.Fatalf("expected the compile to work, got %v", err)
	}
	expectedPaths := []string{"n8n/compile-report.json", "n8n/workflow.json", "n8n/workflow.mock.json", "SETUP.md", "n8n/forge_workflow.json"}
	if !reflect.DeepEqual(store.writtenPaths, expectedPaths) {
		t.Errorf("expected writes %v, got %v", expectedPaths, store.writtenPaths)
	}
	expectedFiles := []string{"SETUP.md", "n8n/compile-report.json", "n8n/forge_workflow.json", "n8n/workflow.json", "n8n/workflow.mock.json"}
	for _, path := range []string{"n8n/compile-report.json", "n8n/workflow.json", "n8n/workflow.mock.json", "n8n/forge_workflow.json"} {
		content := typeScriptTargetReadFile(t, store, path)
		if !strings.HasSuffix(content, "}\n") || strings.HasSuffix(content, "\n\n") || !strings.HasPrefix(content, "{\n  \"") {
			t.Errorf("%s is not two-space indented JSON with one final newline:\n%s", path, content)
		}
	}
	if result.Target != "n8n" || result.OutDirectory != store.RootDirectory() || !reflect.DeepEqual(result.Files, expectedFiles) {
		t.Errorf("unexpected result %+v", result)
	}
	if result.TemplatedFiles != 5 || result.LLMFiles != 0 || result.SpecHash != n8nTestHash || result.Checked {
		t.Errorf("unexpected result counts %+v", result)
	}
	if result.LLMOwnedFiles == nil || len(result.LLMOwnedFiles) != 0 || result.KeptFiles == nil || len(result.KeptFiles) != 0 {
		t.Errorf("expected empty non-nil LLMOwnedFiles and KeptFiles, got %+v", result)
	}
}

// T14 (R05, E18, E20, E21): a hash error comes back unchanged with no write; a failed write names its path and
// the files written before it stay.
func TestN8nCompileReturnsHashAndWriteErrors(t *testing.T) {
	t.Run("hash error", func(t *testing.T) {
		target, err := n8n.NewTarget(assets.N8nNodeTypesJSON, n8nTestFailingHashSpec)
		if err != nil {
			t.Fatalf("could not build the target: %v", err)
		}
		store := newTypeScriptTargetRecordingStore()

		_, compileError := target.Compile(newXPostingCompileSpec(), nil, store)

		if !errors.Is(compileError, errN8nTestHashError) {
			t.Errorf("expected the hash error unchanged, got %v", compileError)
		}
		typeScriptTargetExpectNothingWritten(t, store)
	})
	testCases := []struct {
		failOnWrite     int
		expectedPath    string
		expectedWritten []string
	}{
		{failOnWrite: 1, expectedPath: "n8n/compile-report.json", expectedWritten: []string{}},
		{failOnWrite: 2, expectedPath: "n8n/workflow.json", expectedWritten: []string{"n8n/compile-report.json"}},
		{failOnWrite: 3, expectedPath: "n8n/workflow.mock.json", expectedWritten: []string{"n8n/compile-report.json", "n8n/workflow.json"}},
	}
	for _, testCase := range testCases {
		t.Run("write "+testCase.expectedPath, func(t *testing.T) {
			store := &compileCountingFailingStore{FileStore: storage.NewMemoryFileStore(), failOnWrite: testCase.failOnWrite}

			result, err := n8nTestNewTarget(t).Compile(newXPostingCompileSpec(), nil, store)

			var writeError *builderrors.ErrWritingCompiledProject
			if !errors.As(err, &writeError) || writeError.Path != testCase.expectedPath {
				t.Fatalf("expected ErrWritingCompiledProject for %s, got %v", testCase.expectedPath, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
			}
			if !reflect.DeepEqual(result, buildmodels.CompileResult{}) {
				t.Errorf("expected an empty result, got %+v", result)
			}
			if !reflect.DeepEqual(append([]string{}, store.writtenPaths...), testCase.expectedWritten) {
				t.Errorf("expected files %v to stay, got %v", testCase.expectedWritten, store.writtenPaths)
			}
		})
	}
}

// T15 (R19, E21, E22, E24): same input gives byte-identical files and an equal result; no file holds the store's
// root; a second compile into the same store overwrites and leaves other files alone.
func TestN8nCompileIsDeterministic(t *testing.T) {
	rootDirectory := "/Users/some one/forge out"
	firstStore := n8nTestRootedStore{FileStore: storage.NewMemoryFileStore(), root: rootDirectory}
	secondStore := n8nTestRootedStore{FileStore: storage.NewMemoryFileStore(), root: rootDirectory}
	target := n8nTestNewTarget(t)

	firstResult, firstError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), firstStore)
	secondResult, secondError := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), secondStore)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected both compiles to work, got %v and %v", firstError, secondError)
	}
	if !reflect.DeepEqual(firstResult, secondResult) || firstResult.OutDirectory != rootDirectory {
		t.Errorf("expected equal results with the store root, got %+v and %+v", firstResult, secondResult)
	}
	for _, path := range firstResult.Files {
		first := typeScriptTargetReadFile(t, firstStore, path)
		if first != typeScriptTargetReadFile(t, secondStore, path) {
			t.Errorf("%s differs between two compiles", path)
		}
		if strings.Contains(first, "some one") || strings.Contains(first, "memory://") {
			t.Errorf("%s holds a machine path", path)
		}
	}
	if err := firstStore.WriteFile("n8n/stale.json", []byte("{}\n")); err != nil {
		t.Fatalf("could not write the stale file: %v", err)
	}
	if _, err := target.Compile(newXPostingCompileSpec(), testutil.NewJobSearchIntent(), firstStore); err != nil {
		t.Fatalf("expected the second compile into the same store to work, got %v", err)
	}
	if typeScriptTargetReadFile(t, firstStore, "n8n/workflow.json") != typeScriptTargetReadFile(t, secondStore, "n8n/workflow.json") {
		t.Error("expected the same bytes after compiling twice into one store")
	}
	if typeScriptTargetReadFile(t, firstStore, "n8n/stale.json") != "{}\n" {
		t.Error("expected the compile to leave other files alone")
	}
}

// T22 (E40, E41): CompileService runs no Node for n8n, leaves Checked false and passes the typed error through.
func TestCompileServiceSkipsNodeForTheN8nTarget(t *testing.T) {
	fixture := newCompileServiceFixture()
	fixture.targets = append(fixture.targets, n8nTestNewTarget(t)) // like the app: the warnings come from all targets of the framework
	fixture.nodeRunner.versionError = errors.New("node must not be called for n8n")
	compileService := fixture.build(t)

	result, err := compileService.Compile(context.Background(), "n8n", "")

	if err != nil {
		t.Fatalf("expected the n8n compile to work, got %v", err)
	}
	if result.Target != "n8n" || result.Checked || result.NodeVersion != "" {
		t.Errorf("expected an unchecked n8n result, got %+v", result)
	}
	if fixture.nodeRunner.versionCalls != 0 || len(fixture.nodeRunner.runRequests) != 0 {
		t.Errorf("expected node never to run, got %d version calls and %d runs", fixture.nodeRunner.versionCalls, len(fixture.nodeRunner.runRequests))
	}
	for _, path := range []string{"n8n/compile-report.json", "n8n/workflow.json", "n8n/workflow.mock.json"} {
		typeScriptTargetReadFile(t, fixture.projectStore, path)
	}
}

// T22 (E41): the unsupported-constructs error reaches the caller through CompileService with its code and exit 2.
func TestCompileServicePassesTheN8nUnsupportedErrorThrough(t *testing.T) {
	fixture := newCompileServiceFixture()
	fixture.targets = []types.CompileTarget{n8nTestNewTarget(t)}
	fixture.specService.spec = n8nTestSpec([]designmodels.SpecNode{{ID: "r", Kind: designmodels.NodeKindAgent}}, nil)
	compileService := fixture.build(t)

	_, err := compileService.Compile(context.Background(), "n8n", "")

	n8nTestProblems(t, err)
	var errorCoder types.ErrorCoder
	if !errors.As(err, &errorCoder) || errorCoder.ErrorCode() != "n8n_constructs_unsupported" {
		t.Errorf("expected the code n8n_constructs_unsupported, got %v", err)
	}
}
