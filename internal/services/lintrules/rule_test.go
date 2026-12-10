package lintrules_test

import (
	"reflect"
	"sort"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
)

// lintGraphRuleRepeatCount is how many times T13 runs each rule on the same input.
const lintGraphRuleRepeatCount = 50

// lintGraphRules returns both graph rules, freshly built.
func lintGraphRules() []lintrules.Rule {
	return []lintrules.Rule{lintrules.NewDAGRule(), lintrules.NewBindingsRule()}
}

// lintSortedFindings returns a copy of the findings sorted by path, node id, severity and message,
// so a test can compare them without depending on the order a rule produced them in.
func lintSortedFindings(findings []designmodels.LintFinding) []designmodels.LintFinding {
	sortedFindings := append([]designmodels.LintFinding{}, findings...)
	sort.SliceStable(sortedFindings, func(first, second int) bool {
		left, right := sortedFindings[first], sortedFindings[second]
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		if left.NodeID != right.NodeID {
			return left.NodeID < right.NodeID
		}
		if left.Severity != right.Severity {
			return left.Severity < right.Severity
		}
		return left.Message < right.Message
	})
	return sortedFindings
}

// lintAssertFindings fails the test when the rule's findings are not exactly the expected ones (in any order).
func lintAssertFindings(t *testing.T, expected []designmodels.LintFinding, actual []designmodels.LintFinding) {
	t.Helper()

	if len(expected) == 0 && len(actual) == 0 {
		return
	}
	if !reflect.DeepEqual(lintSortedFindings(expected), lintSortedFindings(actual)) {
		t.Errorf("expected findings:\n%+v\ngot:\n%+v", lintSortedFindings(expected), lintSortedFindings(actual))
	}
}

// lintCheckWithoutPanic runs the rule and turns a panic into a test failure instead of a crash.
func lintCheckWithoutPanic(t *testing.T, rule lintrules.Rule, input lintrules.LintInput) (findings []designmodels.LintFinding) {
	t.Helper()

	defer func() {
		if recovered := recover(); recovered != nil {
			t.Errorf("rule %s panicked: %v", rule.ID(), recovered)
		}
	}()
	return rule.Check(input)
}

// T01 (R19, E23, E26): simple names stay plain; anything else is Go-quoted so it cannot inject control bytes.
func TestDisplayNameQuotesAnythingThatIsNotASimpleName(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{name: "node id", text: "draft", expected: "draft"},
		{name: "binding with dots", text: "draft.out.link", expected: "draft.out.link"},
		{name: "schema name with capitals", text: "DraftPost", expected: "DraftPost"},
		{name: "rule id with a hyphen", text: "L0-01", expected: "L0-01"},
		{name: "space", text: "a b", expected: `"a b"`},
		{name: "escape byte", text: "a\x1bb", expected: `"a\x1bb"`},
		{name: "newline", text: "a\nb", expected: `"a\nb"`},
		{name: "non-ASCII letter", text: "é", expected: `"é"`},
		{name: "empty text", text: "", expected: `""`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			displayed := lintrules.DisplayName(testCase.text)

			if displayed != testCase.expected {
				t.Errorf("expected %s, got %s", testCase.expected, displayed)
			}
		})
	}
}

// T12 (R18): nil and partial specs give findings or nothing, never a panic, for both graph rules.
func TestGraphRulesNeverPanicOnPartialSpecs(t *testing.T) {
	specWithNilInputs := testutil.LintLinearSpec()
	for index := range specWithNilInputs.Nodes {
		specWithNilInputs.Nodes[index].In = nil
	}
	specWithNilSchemas := testutil.LintLinearSpec()
	specWithNilSchemas.Schemas = nil
	specWithNilProperties := testutil.LintLinearSpec()
	specWithNilProperties.Schemas["Row"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"title"}}
	specWithNilProperties.Nodes[1].In = map[string]string{"row": "read_rows.out.title"}
	specWithNilItems := testutil.LintLinearSpec()
	specWithNilItems.Schemas["Row"] = designmodels.JSONSchemaSubset{Type: "array"}
	specWithNilItems.Nodes[1].In = map[string]string{"row": "read_rows.out.items.title"}
	specWithNilEdges := testutil.LintLinearSpec()
	specWithNilEdges.Edges = nil
	specWithBlankEdges := testutil.LintLinearSpec()
	specWithBlankEdges.Edges = [][2]string{{"", ""}, {"read_rows", ""}}
	testCases := []struct {
		name  string
		input lintrules.LintInput
	}{
		{name: "nil spec", input: lintrules.LintInput{}},
		{name: "empty spec", input: lintrules.LintInput{Spec: &designmodels.WorkflowSpec{}}},
		{name: "nil inputs", input: lintrules.LintInput{Spec: specWithNilInputs}},
		{name: "nil schemas", input: lintrules.LintInput{Spec: specWithNilSchemas}},
		{name: "nil properties", input: lintrules.LintInput{Spec: specWithNilProperties}},
		{name: "nil items", input: lintrules.LintInput{Spec: specWithNilItems}},
		{name: "nil edges", input: lintrules.LintInput{Spec: specWithNilEdges}},
		{name: "blank edges", input: lintrules.LintInput{Spec: specWithBlankEdges}},
	}

	for _, testCase := range testCases {
		for _, rule := range lintGraphRules() {
			t.Run(testCase.name+" "+rule.ID(), func(t *testing.T) {
				findings := lintCheckWithoutPanic(t, rule, testCase.input)

				for _, finding := range findings {
					if finding.RuleID != rule.ID() {
						t.Errorf("expected rule id %s on every finding, got %+v", rule.ID(), finding)
					}
				}
			})
		}
	}
}

// lintDeterminismSpec returns a spec with many problems, so map order and graph order would show up in the findings.
func lintDeterminismSpec() *designmodels.WorkflowSpec {
	spec := testutil.LintLinearSpec()
	spec.Nodes[2].In = map[string]string{
		"alpha":   "ghost.out",
		"bravo":   "draft.text",
		"charlie": "",
		"delta":   "draft.out.body",
		"echo":    "draft.out.link",
		"foxtrot": "publish.out",
		"golf":    "read_rows.out.title",
		"hotel":   "other_ghost.out.x",
	}
	spec.Nodes = append(spec.Nodes,
		designmodels.SpecNode{ID: "loop_a", Kind: designmodels.NodeKindAction},
		designmodels.SpecNode{ID: "loop_b", Kind: designmodels.NodeKindAction},
		designmodels.SpecNode{ID: "archive", Kind: designmodels.NodeKindAction},
	)
	spec.Edges = append(spec.Edges, [2]string{"loop_a", "loop_b"}, [2]string{"loop_b", "loop_a"}, [2]string{"draft", "ghost"})
	return spec
}

// T13 (R18, E27): the same input gives the same findings in the same order on every run.
func TestGraphRulesReturnTheSameFindingsEveryRun(t *testing.T) {
	inputs := []lintrules.LintInput{
		{Spec: testutil.LintLinearSpec()},
		{Spec: testutil.LintMapLoopSpec()},
		{Spec: lintDeterminismSpec()},
	}

	for inputIndex, input := range inputs {
		for _, rule := range lintGraphRules() {
			firstFindings := rule.Check(input)

			for run := 1; run < lintGraphRuleRepeatCount; run++ {
				findings := rule.Check(input)
				if !reflect.DeepEqual(findings, firstFindings) {
					t.Fatalf("input %d, rule %s: run %d gave\n%+v\nbut the first run gave\n%+v", inputIndex, rule.ID(), run, findings, firstFindings)
				}
			}
		}
	}
	if len(lintGraphRules()[1].Check(lintrules.LintInput{Spec: lintDeterminismSpec()})) < 5 {
		t.Error("expected the determinism spec to give several L0-02 findings, so the order is really tested")
	}
}

// T33 (E11): an edge listed twice counts as one edge, so it never looks like a cycle or a missing entry.
func TestGraphRulesTreatADuplicateEdgeAsOneEdge(t *testing.T) {
	linearSpec := testutil.LintLinearSpec()
	linearSpec.Edges = append(linearSpec.Edges, [2]string{"read_rows", "draft"}, [2]string{"draft", "publish"})
	mapLoopSpec := testutil.LintMapLoopSpec()
	mapLoopSpec.Edges = append(mapLoopSpec.Edges, [2]string{"read_rows", "each_row"}, [2]string{"draft", "each_row"})

	for _, spec := range []*designmodels.WorkflowSpec{linearSpec, mapLoopSpec} {
		for _, rule := range lintGraphRules() {
			findings := rule.Check(lintrules.LintInput{Spec: spec})

			if len(findings) != 0 {
				t.Errorf("spec %s, rule %s: expected no findings, got %+v", spec.ID, rule.ID(), findings)
			}
		}
	}
}
