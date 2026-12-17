package lintrules_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// bindingsTestCase is one spec and the exact L0-02 findings it must give.
type bindingsTestCase struct {
	name     string
	spec     *designmodels.WorkflowSpec
	expected []designmodels.LintFinding
}

// bindingsFinding builds one expected L0-02 finding.
func bindingsFinding(severity string, nodeIdentifier string, path string, message string) designmodels.LintFinding {
	return designmodels.LintFinding{
		RuleID:   lintrules.BindingsRuleID,
		Severity: severity,
		NodeID:   nodeIdentifier,
		Path:     path,
		Message:  message,
	}
}

// bindingsDraftError builds the expected error on input "row" of draft (nodes[1] of the linear spec).
func bindingsDraftError(message string) designmodels.LintFinding {
	return bindingsFinding(designmodels.LintSeverityError, "draft", "nodes[1].in.row", message)
}

// bindingsSpecWithDraftRow returns the linear spec with draft's input "row" bound to binding.
func bindingsSpecWithDraftRow(binding string) *designmodels.WorkflowSpec {
	spec := testutil.LintLinearSpec()
	spec.Nodes[1].In = map[string]string{"row": binding}
	return spec
}

// bindingsRunCases checks every case with a freshly built L0-02 rule.
func bindingsRunCases(t *testing.T, testCases []bindingsTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := lintrules.NewBindingsRule()

			findings := lintCheckWithoutPanic(t, rule, types.LintInput{Spec: testCase.spec})

			lintAssertFindings(t, testCase.expected, findings)
		})
	}
}

// T07 (R14, R15, R16, E28): bound, typed and required fields give no findings, also for a whole output and a nested field.
func TestBindingsRuleAcceptsBoundTypedRequiredFields(t *testing.T) {
	specWithWholeOutput := testutil.LintLinearSpec()
	specWithWholeOutput.Nodes[2].In = map[string]string{"text": "draft.out.text", "row": "read_rows.out"}
	specWithNestedField := testutil.LintLinearSpec()
	specWithNestedField.Schemas["Row"] = designmodels.JSONSchemaSubset{
		Type:     "object",
		Required: []string{"title", "author"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"title": {Type: "string"},
			"author": {
				Type:       "object",
				Required:   []string{"name"},
				Properties: map[string]designmodels.JSONSchemaSubset{"name": {Type: "string"}},
			},
		},
	}
	specWithNestedField.Nodes[2].In = map[string]string{"text": "draft.out.text", "name": "read_rows.out.author.name"}
	rule := lintrules.NewBindingsRule()

	if rule.ID() != "L0-02" || lintrules.BindingsRuleID != "L0-02" {
		t.Errorf("expected rule id L0-02, got %q (constant %q)", rule.ID(), lintrules.BindingsRuleID)
	}
	if rule.Title() != "inputs-bound-and-types-match" {
		t.Errorf("expected title inputs-bound-and-types-match, got %q", rule.Title())
	}
	bindingsRunCases(t, []bindingsTestCase{
		{name: "linear spec", spec: testutil.LintLinearSpec(), expected: nil},
		{name: "whole output of an upstream node", spec: specWithWholeOutput, expected: nil},
		{name: "nested required field", spec: specWithNestedField, expected: nil},
	})
}

// T08 (R14, E11, E13): blank, malformed, unknown and self bindings give one error each.
func TestBindingsRuleRejectsBlankMalformedUnknownAndSelfBindings(t *testing.T) {
	notOutputShape := ", which is not <node>.out or <node>.out.<field>"
	// A second "draft" (nodes[3]) and a node with a blank id (nodes[4]) get only L0-01's structural error,
	// so only the first draft's broken binding is reported here.
	specWithDuplicateAndBlankIDs := bindingsSpecWithDraftRow("ghost.out")
	specWithDuplicateAndBlankIDs.Nodes = append(specWithDuplicateAndBlankIDs.Nodes,
		designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, In: map[string]string{"row": "ghost.out"}},
		designmodels.SpecNode{ID: "", Kind: designmodels.NodeKindLLM, In: map[string]string{"row": "ghost.out"}})

	bindingsRunCases(t, []bindingsTestCase{
		{name: "blank binding", spec: bindingsSpecWithDraftRow(""),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft is not bound")}},
		{name: "missing out", spec: bindingsSpecWithDraftRow("read_rows.text"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.text" + notOutputShape)}},
		{name: "trailing dot", spec: bindingsSpecWithDraftRow("read_rows.out."),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.out." + notOutputShape)}},
		{name: "no node", spec: bindingsSpecWithDraftRow(".out"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds .out" + notOutputShape)}},
		{name: "output instead of out", spec: bindingsSpecWithDraftRow("read_rows.output"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.output" + notOutputShape)}},
		{name: "binding with a control byte is quoted", spec: bindingsSpecWithDraftRow("read\x1b.out"),
			expected: []designmodels.LintFinding{bindingsDraftError(`input row of draft binds "read\x1b.out"` + notOutputShape)}},
		{name: "unknown node", spec: bindingsSpecWithDraftRow("ghost.out"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds unknown node ghost")}},
		{name: "own output", spec: bindingsSpecWithDraftRow("draft.out"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds its own output")}},
		{name: "duplicate and blank node ids are skipped", spec: specWithDuplicateAndBlankIDs,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds unknown node ghost")}},
	})
}

// T09 (R15, E12): a producer with no edge path to the consumer is not upstream, also when it has no edges at all.
func TestBindingsRuleRejectsProducersThatAreNotUpstream(t *testing.T) {
	specWithIsolatedProducer := bindingsSpecWithDraftRow("archive.out")
	specWithIsolatedProducer.Nodes = append(specWithIsolatedProducer.Nodes,
		designmodels.SpecNode{ID: "archive", Kind: designmodels.NodeKindAction, Out: designmodels.NodeOutput{Schema: "Row"}})

	bindingsRunCases(t, []bindingsTestCase{
		{name: "downstream producer", spec: bindingsSpecWithDraftRow("publish.out"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds publish, but publish is not upstream of draft (no edge path)")}},
		{name: "producer with no edges", spec: specWithIsolatedProducer,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds archive, but archive is not upstream of draft (no edge path)")}},
	})
}

// T10 (R16, E14, E15, E16): missing schemas, unknown fields, steps into arrays and untyped fields give one error per binding.
func TestBindingsRuleRejectsMissingSchemasFieldsAndTypes(t *testing.T) {
	specWithoutOutput := bindingsSpecWithDraftRow("read_rows.out")
	specWithoutOutput.Nodes[0].Out = designmodels.NodeOutput{}
	specWithMissingSchema := bindingsSpecWithDraftRow("read_rows.out")
	specWithMissingSchema.Nodes[0].Out = designmodels.NodeOutput{Schema: "Missing"}
	specWithNilSchemas := bindingsSpecWithDraftRow("read_rows.out")
	specWithNilSchemas.Schemas = nil
	specWithArrayOutput := bindingsSpecWithDraftRow("read_rows.out.items.title")
	specWithArrayOutput.Schemas["Row"] = designmodels.JSONSchemaSubset{Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "object"}}
	specWithUntypedField := bindingsSpecWithDraftRow("read_rows.out.title")
	specWithUntypedField.Schemas["Row"] = designmodels.JSONSchemaSubset{
		Type: "object", Required: []string{"title"}, Properties: map[string]designmodels.JSONSchemaSubset{"title": {}},
	}
	specWithUntypedSchema := bindingsSpecWithDraftRow("read_rows.out")
	specWithUntypedSchema.Schemas["Row"] = designmodels.JSONSchemaSubset{}

	bindingsRunCases(t, []bindingsTestCase{
		{name: "producer declares no output schema", spec: specWithoutOutput,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows, which declares no output schema")}},
		{name: "schema not in schemas", spec: specWithMissingSchema,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows, whose schema Missing is not in schemas")}},
		{name: "nil schemas map", spec: specWithNilSchemas, expected: []designmodels.LintFinding{
			bindingsDraftError("input row of draft binds read_rows, whose schema Row is not in schemas"),
			bindingsFinding(designmodels.LintSeverityError, "publish", "nodes[2].in.text", "input text of publish binds draft, whose schema Draft is not in schemas"),
		}},
		{name: "unknown field", spec: bindingsSpecWithDraftRow("read_rows.out.body"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.out.body: Row has no field body")}},
		{name: "only the first problem of a deep path", spec: bindingsSpecWithDraftRow("read_rows.out.body.deeper.more"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.out.body.deeper.more: Row has no field body")}},
		{name: "field inside an array", spec: specWithArrayOutput,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.out.items.title: cannot select items inside an array")}},
		{name: "field without a type", spec: specWithUntypedField,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.out.title: read_rows.out.title has no declared type")}},
		{name: "whole output without a type", spec: specWithUntypedSchema,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds read_rows.out: read_rows.out has no declared type")}},
	})
}

// T10 (R16): a step inside a non-object field gives exactly one error for that binding.
func TestBindingsRuleRejectsAFieldStepInsideANonObject(t *testing.T) {
	spec := bindingsSpecWithDraftRow("read_rows.out.title.length")

	findings := lintCheckWithoutPanic(t, lintrules.NewBindingsRule(), types.LintInput{Spec: spec})

	if len(findings) != 1 {
		t.Fatalf("expected exactly one finding, got %+v", findings)
	}
	finding := findings[0]
	if finding.RuleID != lintrules.BindingsRuleID || finding.Severity != designmodels.LintSeverityError || finding.NodeID != "draft" || finding.Path != "nodes[1].in.row" {
		t.Errorf("expected an L0-02 error on draft at nodes[1].in.row, got %+v", finding)
	}
	if !strings.HasPrefix(finding.Message, "input row of draft binds read_rows.out.title.length: ") || !strings.Contains(finding.Message, "length") {
		t.Errorf("expected the message to name the binding and the field length, got %q", finding.Message)
	}
}

// T11 (R17, E17): a bound field that the producer does not require gives one warning.
func TestBindingsRuleWarnsWhenABoundFieldIsOptional(t *testing.T) {
	spec := testutil.LintLinearSpec()
	spec.Nodes[2].In = map[string]string{"text": "draft.out.text", "link": "draft.out.link"}

	bindingsRunCases(t, []bindingsTestCase{
		{name: "optional link", spec: spec, expected: []designmodels.LintFinding{
			bindingsFinding(designmodels.LintSeverityWarning, "publish", "nodes[2].in.link",
				"input link of publish binds draft.out.link, which Draft does not require and has no default; publish may receive no value; mark the binding optional with a trailing ? (for example draft.out.link?) or add a default"),
		}},
	})
}

// T34 (E14, Q09): a binding to the top-level trigger is an unknown node; a node id the pattern cannot match is a shape error.
func TestBindingsRuleRejectsTriggerAndNonSimpleNodeBindings(t *testing.T) {
	specWithCapitalNodeID := bindingsSpecWithDraftRow("Read-Rows.out")
	specWithCapitalNodeID.Nodes[0].ID = "Read-Rows"
	specWithCapitalNodeID.Edges = [][2]string{{"Read-Rows", "draft"}, {"draft", "publish"}}

	bindingsRunCases(t, []bindingsTestCase{
		{name: "top-level trigger output", spec: bindingsSpecWithDraftRow("trigger.out.x"),
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds unknown node trigger")}},
		{name: "node id with capitals and a hyphen", spec: specWithCapitalNodeID,
			expected: []designmodels.LintFinding{bindingsDraftError("input row of draft binds Read-Rows.out, which is not <node>.out or <node>.out.<field>")}},
	})
}

// T35 (E16 of the edge-case list, spec E09): edges that L0-01 reports as invalid do not make a producer upstream.
func TestBindingsRuleIgnoresInvalidEdgesWhenCheckingUpstream(t *testing.T) {
	spec := testutil.LintLinearSpec()
	spec.Edges = [][2]string{{"read_rows", "ghost"}, {"ghost", "draft"}, {"draft", "publish"}}

	bindingsRunCases(t, []bindingsTestCase{
		{name: "path only through an unknown node", spec: spec, expected: []designmodels.LintFinding{
			bindingsDraftError("input row of draft binds read_rows, but read_rows is not upstream of draft (no edge path)"),
		}},
	})
}

// T36 (R17, E20 of the edge-case list): a nested path with several optional steps gives exactly one warning.
func TestBindingsRuleWarnsOnceForANestedOptionalPath(t *testing.T) {
	spec := bindingsSpecWithDraftRow("read_rows.out.author.name")
	spec.Schemas["Row"] = designmodels.JSONSchemaSubset{
		Type:     "object",
		Required: []string{"title"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"title": {Type: "string"},
			"author": {
				Type:       "object",
				Properties: map[string]designmodels.JSONSchemaSubset{"name": {Type: "string"}},
			},
		},
	}

	findings := lintCheckWithoutPanic(t, lintrules.NewBindingsRule(), types.LintInput{Spec: spec})

	if len(findings) != 1 {
		t.Fatalf("expected exactly one finding, got %+v", findings)
	}
	finding := findings[0]
	if finding.Severity != designmodels.LintSeverityWarning || finding.NodeID != "draft" || finding.Path != "nodes[1].in.row" {
		t.Errorf("expected one warning on draft at nodes[1].in.row, got %+v", finding)
	}
	if !strings.HasPrefix(finding.Message, "input row of draft binds read_rows.out.author.name, which ") ||
		!strings.Contains(finding.Message, " does not require and has no default; draft may receive no value") {
		t.Errorf("expected the optional-field warning text, got %q", finding.Message)
	}
}
