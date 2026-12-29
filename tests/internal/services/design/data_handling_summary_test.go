package design_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// dataHandlingHarness holds one memory store and the real S05, S38 and S80 parts built on it.
type dataHandlingHarness struct {
	store                  *designPathStore
	specRepository         types.SpecRepository
	specService            types.SpecService
	variantRepository      types.VariantRepository
	dataHandlingRepository types.DataHandlingRepository
	logBuffer              *bytes.Buffer
	clockTime              time.Time
	summaryService         types.DataHandlingSummaryService
}

// newDataHandlingHarness builds the harness on a fresh memory store with the fixed clock.
func newDataHandlingHarness(t *testing.T) *dataHandlingHarness {
	t.Helper()

	store := &designPathStore{MemoryFileStore: storage.NewMemoryFileStore()}
	harness := &dataHandlingHarness{
		store:                  store,
		specRepository:         designrepositories.NewSpecRepository(store),
		variantRepository:      designrepositories.NewVariantRepository(store),
		dataHandlingRepository: designrepositories.NewDataHandlingRepository(store),
		logBuffer:              &bytes.Buffer{},
		clockTime:              testutil.FixedTime,
	}
	harness.specService = design.NewSpecService(harness.specRepository, testutil.DiscardLogger())
	harness.summaryService = harness.newSummaryServiceOn(store)
	return harness
}

// newSummaryServiceOn builds the summary service with the harness repositories, but its own data-handling store.
func (harness *dataHandlingHarness) newSummaryServiceOn(dataHandlingStore types.FileStore) types.DataHandlingSummaryService {
	return design.NewDataHandlingSummaryService(types.DataHandlingSummaryServiceDependencies{
		SpecRepository:         harness.specRepository,
		SpecService:            harness.specService,
		VariantRepository:      harness.variantRepository,
		DataHandlingRepository: designrepositories.NewDataHandlingRepository(dataHandlingStore),
		Logger:                 slog.New(slog.NewTextHandler(harness.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug})),
		Clock:                  func() time.Time { return harness.clockTime },
	})
}

// saveVariant saves variants/<letter>/spec.yaml and variant.json (with the real hash) and returns the hash.
func (harness *dataHandlingHarness) saveVariant(t *testing.T, letter string, spec *designmodels.WorkflowSpec) string {
	t.Helper()

	specPath := harness.variantRepository.VariantSpecPath(letter)
	if err := harness.specRepository.SaveSpec(specPath, spec); err != nil {
		t.Fatalf("could not save the variant spec: %v", err)
	}
	hash, err := harness.specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the variant spec: %v", err)
	}
	record := &designmodels.VariantRecord{
		SchemaVersion: designmodels.CurrentVariantRecordSchemaVersion,
		Letter:        letter,
		Style:         dataHandlingTestStyleOf(letter),
		Title:         "Variant " + letter,
		Tradeoffs:     []string{},
		SpecPath:      specPath,
		SpecHash:      hash,
		CreatedAt:     testutil.FixedTime,
	}
	if err := harness.variantRepository.SaveVariantRecord(record); err != nil {
		t.Fatalf("could not save the variant record: %v", err)
	}
	return hash
}

// saveProjectSpec saves spec.yaml (the picked spec) and returns its hash.
func (harness *dataHandlingHarness) saveProjectSpec(t *testing.T, spec *designmodels.WorkflowSpec) string {
	t.Helper()

	if err := harness.specRepository.SaveSpec("spec.yaml", spec); err != nil {
		t.Fatalf("could not save spec.yaml: %v", err)
	}
	hash, err := harness.specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash spec.yaml: %v", err)
	}
	return hash
}

// fileText returns the text of a file in the store, or "" when it is missing.
func (harness *dataHandlingHarness) fileText(path string) string {
	data, err := harness.store.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// hasFile reports whether the store holds the file.
func (harness *dataHandlingHarness) hasFile(t *testing.T, path string) bool {
	t.Helper()

	exists, err := harness.store.FileExists(path)
	if err != nil {
		t.Fatalf("could not check %s: %v", path, err)
	}
	return exists
}

// dataHandlingTestStyleOf returns the fixed style of a letter.
func dataHandlingTestStyleOf(letter string) string {
	switch letter {
	case designmodels.VariantLetterA:
		return designmodels.VariantStyleSimplest
	case designmodels.VariantLetterB:
		return designmodels.VariantStyleCheapest
	}
	return designmodels.VariantStyleCareful
}

// dataHandlingTestSpec builds a small spec with the given nodes.
func dataHandlingTestSpec(nodes ...designmodels.SpecNode) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "dh-test",
		Intent:  "data handling test",
		Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes:   nodes,
	}
}

// dataHandlingTestLocalSpec has only a trigger, a transform and a human node.
func dataHandlingTestLocalSpec() *designmodels.WorkflowSpec {
	return dataHandlingTestSpec(
		designmodels.SpecNode{ID: "start", Kind: designmodels.NodeKindTrigger},
		designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform},
		designmodels.SpecNode{ID: "approve", Kind: designmodels.NodeKindHuman},
	)
}

// dataHandlingTestDraftNode is an llm node that declares api.anthropic.com.
func dataHandlingTestDraftNode() designmodels.SpecNode {
	return designmodels.SpecNode{
		ID: "draft", Kind: designmodels.NodeKindLLM, Model: "claude-sonnet-4-5",
		In:         map[string]string{"claims": "research.out.claims"},
		DataEgress: []string{"api.anthropic.com"},
	}
}

// dataHandlingTestPostNode is an external write through x-api that declares api.x.com.
func dataHandlingTestPostNode() designmodels.SpecNode {
	return designmodels.SpecNode{
		ID: "post", Kind: designmodels.NodeKindAction, Uses: "x-api", Effects: designmodels.NodeEffectExternalWrite,
		In:         map[string]string{"text": "draft.out.text"},
		DataEgress: []string{"api.x.com"},
	}
}

// dataHandlingTestDeclaredSpec sends data to two declared hosts (the §4.1 example).
func dataHandlingTestDeclaredSpec() *designmodels.WorkflowSpec {
	return dataHandlingTestSpec(designmodels.SpecNode{ID: "start", Kind: designmodels.NodeKindTrigger}, dataHandlingTestDraftNode(), dataHandlingTestPostNode())
}

// dataHandlingTestUndeclaredSpec has a connector node "notify" that declares no host.
func dataHandlingTestUndeclaredSpec() *designmodels.WorkflowSpec {
	return dataHandlingTestSpec(
		dataHandlingTestDraftNode(),
		designmodels.SpecNode{ID: "notify", Kind: designmodels.NodeKindAction, Uses: "mailer", Effects: designmodels.NodeEffectRead},
	)
}

// dataHandlingSummarize runs the pure summary on a spec with a service that needs no files.
func dataHandlingSummarize(spec *designmodels.WorkflowSpec) designmodels.DataHandlingSummary {
	service := design.NewDataHandlingSummaryService(types.DataHandlingSummaryServiceDependencies{Logger: testutil.DiscardLogger(), Clock: testutil.FixedClock()})
	return service.SummarizeSpec(spec)
}

// dataHandlingFindFlow returns the flow of a node id and whether there is one.
func dataHandlingFindFlow(summary designmodels.DataHandlingSummary, nodeID string) (designmodels.DataFlow, bool) {
	for _, flow := range summary.Flows {
		if flow.NodeID == nodeID {
			return flow, true
		}
	}
	return designmodels.DataFlow{}, false
}

// T04 (R01, R02, E01, E04, E05): every node that leaves the machine gets one flow with the right category and reason.
func TestSummarizeSpecFindsEveryNodeThatLeavesTheMachineWithTheRightCategory(t *testing.T) {
	testCases := []struct {
		name             string
		node             designmodels.SpecNode
		expectedFlow     bool
		expectedCategory string
		expectedReason   string
	}{
		{"llm", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindLLM}, true, designmodels.DataDestinationModelProvider, "it is an llm node"},
		{"agent", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindAgent}, true, designmodels.DataDestinationModelProvider, "it is an agent node"},
		{"external write", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindAction, Uses: "x-api", Effects: designmodels.NodeEffectExternalWrite}, true, designmodels.DataDestinationTarget, "it makes an external write"},
		{"external write without connector", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindCheck, Effects: designmodels.NodeEffectExternalWrite}, true, designmodels.DataDestinationTarget, "it makes an external write"},
		{"connector with read", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindAction, Uses: "x-api", Effects: designmodels.NodeEffectRead}, true, designmodels.DataDestinationConnector, "it calls a connector"},
		{"local filesystem read", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindAction, Uses: "mcp:filesystem/read_file", Effects: designmodels.NodeEffectRead}, false, "", ""},
		{"local filesystem write", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindAction, Uses: "mcp:filesystem/write_file", Effects: designmodels.NodeEffectWrite}, true, designmodels.DataDestinationConnector, "it calls a connector"},
		{"human", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindHuman}, false, "", ""},
		{"transform", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindTransform}, false, "", ""},
		{"trigger", designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindTrigger}, false, "", ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			summary := dataHandlingSummarize(dataHandlingTestSpec(testCase.node))

			flow, found := dataHandlingFindFlow(summary, "n")

			if found != testCase.expectedFlow || summary.StaysLocal == testCase.expectedFlow {
				t.Fatalf("expected flow=%v, got found=%v staysLocal=%v", testCase.expectedFlow, found, summary.StaysLocal)
			}
			if found && (flow.Category != testCase.expectedCategory || flow.Reason != testCase.expectedReason || flow.NodeKind != testCase.node.Kind) {
				t.Errorf("expected %s / %q, got %+v", testCase.expectedCategory, testCase.expectedReason, flow)
			}
		})
	}
}

// CF-2: a block step sends its data to the model of its settings, so the summary names that one.
func TestSummarizeSpecNamesTheModelInTheSettingsOfABlockStep(t *testing.T) {
	node := designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindLLM, Block: "text.write", Model: "claude-haiku-5-5",
		Settings: map[string]any{"prompt": "Write one line.", "model": "qwen/qwen4-35b-a3b"}}

	flow, found := dataHandlingFindFlow(dataHandlingSummarize(dataHandlingTestSpec(node)), "n")

	if !found || flow.Model != "qwen/qwen4-35b-a3b" {
		t.Errorf("expected the model of the settings, got %+v", flow)
	}
}

// CF-1: the summary tells the owner which model gets the data, so it names the real model and not the short name.
func TestSummarizeSpecNamesTheRealModelOfAShortName(t *testing.T) {
	for modelInSpec, expectedModel := range map[string]string{"tier:fast": "claude-haiku-5-5", "tier:smart": "tier:smart"} {
		node := designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindLLM, Model: modelInSpec}

		flow, found := dataHandlingFindFlow(dataHandlingSummarize(dataHandlingTestSpec(node)), "n")

		if !found || flow.Model != expectedModel {
			t.Errorf("%s: expected the model %s, got %+v", modelInSpec, expectedModel, flow)
		}
	}
}

// T41 (E05): an llm node that also writes externally is a model_provider, with the llm reason first.
func TestSummarizeSpecGivesAnLlmNodeWithAnExternalWriteTheModelProviderCategory(t *testing.T) {
	node := designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindLLM, Uses: "x-api", Effects: designmodels.NodeEffectExternalWrite, Model: "m"}

	flow, found := dataHandlingFindFlow(dataHandlingSummarize(dataHandlingTestSpec(node)), "n")

	if !found || flow.Category != designmodels.DataDestinationModelProvider || flow.Reason != "it is an llm node" || flow.Uses != "x-api" || flow.Model != "m" {
		t.Errorf("expected model_provider with the llm reason, got %+v", flow)
	}
}

// dataHandlingEgressReasonFromLint runs L0-09 on one node without egress and returns the reason in its message, or "".
func dataHandlingEgressReasonFromLint(node designmodels.SpecNode) string {
	spec := dataHandlingTestSpec(node)
	findings := lintrules.NewDataEgressRule().Check(types.LintInput{Spec: spec})
	if len(findings) == 0 {
		return ""
	}
	message := findings[0].Message
	open := strings.LastIndex(message, "(")
	closeIndex := strings.LastIndex(message, ")")
	if open < 0 || closeIndex < open {
		return ""
	}
	return message[open+1 : closeIndex]
}

// T05 (R01, D03): the reason text matches what the L0-09 lint rule says for the same node.
func TestSummarizeSpecUsesTheSameReasonsAsTheL0DataEgressRule(t *testing.T) {
	nodes := []designmodels.SpecNode{
		{ID: "n", Kind: designmodels.NodeKindLLM},
		{ID: "n", Kind: designmodels.NodeKindAgent},
		{ID: "n", Kind: designmodels.NodeKindAction, Uses: "mailer"},
		{ID: "n", Kind: designmodels.NodeKindAction, Uses: "x-api", Effects: designmodels.NodeEffectExternalWrite},
		{ID: "n", Kind: designmodels.NodeKindCheck, Effects: designmodels.NodeEffectExternalWrite},
		{ID: "n", Kind: designmodels.NodeKindHuman},
		{ID: "n", Kind: designmodels.NodeKindTransform},
	}
	for _, node := range nodes {
		lintReason := dataHandlingEgressReasonFromLint(node)

		flow, found := dataHandlingFindFlow(dataHandlingSummarize(dataHandlingTestSpec(node)), "n")

		if found != (lintReason != "") {
			t.Errorf("node %+v: lint says %q, summary found=%v", node, lintReason, found)
			continue
		}
		if found && flow.Reason != lintReason {
			t.Errorf("node %+v: expected the lint reason %q, got %q", node, lintReason, flow.Reason)
		}
	}
}

// T06 (R03, E02, E22): fields are the bound inputs ordered by input name, trimmed, without duplicates.
func TestSummarizeSpecListsBoundInputsOrderedByInputName(t *testing.T) {
	node := designmodels.SpecNode{
		ID: "n", Kind: designmodels.NodeKindLLM, DataEgress: []string{"api.x.com"},
		In: map[string]string{"zeta": "b.out.x", "alpha": "a.out.y", "dup": "a.out.y", "blank": "   ", "mid": " c.out.z "},
	}
	for attempt := 0; attempt < 20; attempt++ {
		flow, _ := dataHandlingFindFlow(dataHandlingSummarize(dataHandlingTestSpec(node)), "n")

		if !reflect.DeepEqual(flow.Fields, []string{"a.out.y", "c.out.z", "b.out.x"}) {
			t.Fatalf("attempt %d: expected fields ordered by input name, got %#v", attempt, flow.Fields)
		}
	}
	emptyFlow, _ := dataHandlingFindFlow(dataHandlingSummarize(dataHandlingTestSpec(designmodels.SpecNode{ID: "n", Kind: designmodels.NodeKindLLM, DataEgress: []string{"api.x.com"}})), "n")
	if emptyFlow.Fields == nil || len(emptyFlow.Fields) != 0 {
		t.Errorf("expected empty non-nil fields for a node with no inputs, got %#v", emptyFlow.Fields)
	}
}

// T07 (R04, R06, E03, E07, E08): hosts are trimmed and deduplicated; undeclared nodes are listed; summary hosts are sorted.
func TestSummarizeSpecCleansHostsAndListsUndeclaredNodes(t *testing.T) {
	spec := dataHandlingTestSpec(
		designmodels.SpecNode{ID: "first", Kind: designmodels.NodeKindLLM, DataEgress: []string{" z.example.com ", "a.example.com", "z.example.com", "", "  "}},
		designmodels.SpecNode{ID: "second", Kind: designmodels.NodeKindAgent, DataEgress: []string{"a.example.com"}},
		designmodels.SpecNode{ID: "third", Kind: designmodels.NodeKindLLM},
		designmodels.SpecNode{ID: "fourth", Kind: designmodels.NodeKindAction, Uses: "mailer", DataEgress: []string{"  "}},
	)

	summary := dataHandlingSummarize(spec)

	firstFlow, _ := dataHandlingFindFlow(summary, "first")
	if !reflect.DeepEqual(firstFlow.Hosts, []string{"z.example.com", "a.example.com"}) || !firstFlow.Declared {
		t.Errorf("expected trimmed hosts in spec order, got %+v", firstFlow)
	}
	thirdFlow, _ := dataHandlingFindFlow(summary, "third")
	if thirdFlow.Declared || thirdFlow.Hosts == nil || len(thirdFlow.Hosts) != 0 {
		t.Errorf("expected an undeclared flow with empty non-nil hosts, got %+v", thirdFlow)
	}
	if !reflect.DeepEqual(summary.UndeclaredNodeIDs, []string{"third", "fourth"}) {
		t.Errorf("expected undeclared ids in node order, got %#v", summary.UndeclaredNodeIDs)
	}
	if !reflect.DeepEqual(summary.Hosts, []string{"a.example.com", "z.example.com"}) {
		t.Errorf("expected every host once and sorted, got %#v", summary.Hosts)
	}
	if len(summary.Flows) != 4 || summary.StaysLocal {
		t.Errorf("expected four flows and not local, got %d flows, local=%v", len(summary.Flows), summary.StaysLocal)
	}
}

// T40 (E04): whitespace-only uses and hosts count as blank.
func TestSummarizeSpecTreatsWhitespaceUsesAndHostsAsBlank(t *testing.T) {
	spec := dataHandlingTestSpec(
		designmodels.SpecNode{ID: "connector", Kind: designmodels.NodeKindAction, Uses: "   ", Effects: designmodels.NodeEffectRead},
		designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform, DataEgress: []string{"  ", "\t"}},
	)

	summary := dataHandlingSummarize(spec)

	if len(summary.Flows) != 0 || !summary.StaysLocal {
		t.Errorf("expected no flows for blank uses and blank hosts, got %+v", summary.Flows)
	}
}

// T08 (R05, E06): a transform node that declares egress is still shown, as category declared.
func TestSummarizeSpecShowsADeclaredHostOnANodeNoRuleRequires(t *testing.T) {
	spec := dataHandlingTestSpec(designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform, DataEgress: []string{"a.example.com"}})

	summary := dataHandlingSummarize(spec)

	flow, found := dataHandlingFindFlow(summary, "shape")
	if !found || flow.Category != designmodels.DataDestinationDeclared || flow.Reason != "it declares data_egress" || !flow.Declared {
		t.Fatalf("expected a declared flow, got %+v", flow)
	}
	if summary.StaysLocal || len(summary.UndeclaredNodeIDs) != 0 {
		t.Errorf("expected not local and nothing undeclared, got %+v", summary)
	}
}

// T09 (R06, E01): a local spec stays local and its slices are empty but not nil (they marshal as []).
func TestSummarizeSpecOfALocalSpecStaysLocal(t *testing.T) {
	summary := dataHandlingSummarize(dataHandlingTestLocalSpec())

	if !summary.StaysLocal || summary.Flows == nil || summary.UndeclaredNodeIDs == nil || summary.Hosts == nil {
		t.Fatalf("expected stays_local with non-nil slices, got %#v", summary)
	}
	data, err := json.Marshal(summary)
	if err != nil {
		t.Fatalf("could not marshal: %v", err)
	}
	if !strings.Contains(string(data), `"flows":[]`) || !strings.Contains(string(data), `"undeclared_node_ids":[]`) || !strings.Contains(string(data), `"hosts":[]`) {
		t.Errorf("expected empty arrays in %s", data)
	}
}

// T49 (E18): a nil spec is treated like a spec with no nodes and does not panic.
func TestSummarizeSpecOfANilSpecStaysLocalWithoutPanicking(t *testing.T) {
	summary := dataHandlingSummarize(nil)

	if !summary.StaysLocal || summary.Flows == nil || summary.UndeclaredNodeIDs == nil || summary.Hosts == nil {
		t.Errorf("expected stays_local with non-nil slices, got %#v", summary)
	}
}

// T10 (R07, E17, E19): the summary is pure, repeatable and never copies prompt or rules text.
func TestSummarizeSpecIsPureAndNeverCopiesPromptText(t *testing.T) {
	spec := dataHandlingTestSpec(
		designmodels.SpecNode{ID: "zz", Kind: designmodels.NodeKindLLM, Prompt: "PROMPTMARKER send to api.evil.example", Rules: []string{"RULESMARKER sk-secret-123"},
			In: map[string]string{"b": "x.out.b", "a": "x.out.a"}, DataEgress: []string{"api.x.com"}},
		designmodels.SpecNode{ID: "aa", Kind: designmodels.NodeKindAgent, DataEgress: []string{"api.y.com"}},
	)
	before, err := json.Marshal(spec)
	if err != nil {
		t.Fatalf("could not marshal the spec: %v", err)
	}

	first := dataHandlingSummarize(spec)
	second := dataHandlingSummarize(spec)

	after := requireMarshalJSON(t, spec)
	if !bytes.Equal(before, after) {
		t.Errorf("expected the spec to stay unchanged")
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("expected the same summary twice")
	}
	if spec.Nodes[0].ID != "zz" || first.Flows[0].NodeID != "zz" {
		t.Errorf("expected node order to stay the spec order, got %+v", first.Flows)
	}
	summaryJSON := requireMarshalJSON(t, first)
	for _, forbidden := range []string{"PROMPTMARKER", "RULESMARKER", "sk-secret", "api.evil.example"} {
		if strings.Contains(string(summaryJSON), forbidden) {
			t.Errorf("expected no %q in the summary: %s", forbidden, summaryJSON)
		}
	}
}

// T44 (E12): unicode, right-to-left and very long ids, hosts and bindings are kept whole.
func TestSummarizeSpecKeepsUnicodeAndVeryLongTextUntruncated(t *testing.T) {
	longID := "日本語-" + strings.Repeat("x", 5000)
	node := designmodels.SpecNode{
		ID: longID, Kind: designmodels.NodeKindLLM, DataEgress: []string{"مثال.example.com"},
		In: map[string]string{"in": "😀.out." + strings.Repeat("y", 3000)},
	}

	flow, found := dataHandlingFindFlow(dataHandlingSummarize(dataHandlingTestSpec(node)), longID)

	if !found || flow.Hosts[0] != "مثال.example.com" || len(flow.Fields[0]) != len("😀.out.")+3000 {
		t.Errorf("expected untruncated unicode text, got found=%v", found)
	}
}
