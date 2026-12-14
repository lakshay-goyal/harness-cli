package build_test

import (
	"reflect"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// schemaCompatAssertion is the assertion text of every compatibility failure (R09).
const schemaCompatAssertion = "schema compatibility"

// schemaCompatDraftSchema is the producer schema most tests use: text is required, link is optional,
// tags is an array of strings, and meta is an optional object with a required "author".
func schemaCompatDraftSchema() designmodels.JSONSchemaSubset {
	minimumLength := 1
	return designmodels.JSONSchemaSubset{
		Type:     "object",
		Required: []string{"text", "meta"},
		Properties: map[string]designmodels.JSONSchemaSubset{
			"text": {Type: "string", MinLength: &minimumLength},
			"link": {Type: "string", Format: "uri"},
			"tags": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
			"meta": {
				Type:     "object",
				Required: []string{"author"},
				Properties: map[string]designmodels.JSONSchemaSubset{
					"author": {Type: "string"},
					"note":   {Type: "string"},
				},
			},
			"untyped": {},
		},
	}
}

// schemaCompatSpec builds a spec with a producer "draft" (schema Draft) and a consumer "publish"
// whose inputs are the given bindings.
func schemaCompatSpec(consumerInputs map[string]string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "demo",
		Schemas: map[string]designmodels.JSONSchemaSubset{"Draft": schemaCompatDraftSchema()},
		Nodes: []designmodels.SpecNode{
			{ID: "draft", Kind: "llm", Out: designmodels.NodeOutput{Schema: "Draft"}},
			{ID: "publish", Kind: "action", In: consumerInputs},
		},
		Edges: [][2]string{{"draft", "publish"}},
	}
}

// schemaCompatFailure builds the failure the compatibility check must produce.
func schemaCompatFailure(consumer string, message string) sharedmodels.CheckFailure {
	return sharedmodels.CheckFailure{Assertion: schemaCompatAssertion, Message: message, NodeID: consumer}
}

// T01 (R04, E11): ParseOutputBinding splits a producer and a field path; every other shape is not a binding.
func TestParseOutputBindingSplitsProducerAndPath(t *testing.T) {
	testCases := []struct {
		name             string
		binding          string
		expectedProducer string
		expectedPath     []string
		expectedOK       bool
	}{
		{"whole output", "draft.out", "draft", []string{}, true},
		{"one field", "draft.out.text", "draft", []string{"text"}, true},
		{"nested path", "a.out.b.c", "a", []string{"b", "c"}, true},
		{"digits and underscore in the id", "next_post2.out.row_id", "next_post2", []string{"row_id"}, true},
		{"dash in the id", "next-post2.out.row_id", "", nil, false},
		{"field that starts with a digit", "draft.out.1st", "", nil, false},
		{"empty text", "", "", nil, false},
		{"trailing dot", "draft.out.", "", nil, false},
		{"empty segment in the path", "draft.out..x", "", nil, false},
		{"upper-case id", "Draft.out.text", "", nil, false},
		{"out glued to a word", "draft.outx", "", nil, false},
		{"no out part", "draft", "", nil, false},
		{"trigger binding", "trigger.payload", "", nil, false},
		{"literal text", "hello world", "", nil, false},
		{"leading dot", ".out.text", "", nil, false},
		{"spaces around", " draft.out ", "", nil, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			producer, path, ok := build.ParseOutputBinding(testCase.binding)

			if ok != testCase.expectedOK {
				t.Fatalf("expected ok %v for %q, got %v", testCase.expectedOK, testCase.binding, ok)
			}
			if !ok {
				return
			}
			if producer != testCase.expectedProducer || len(path) != len(testCase.expectedPath) {
				t.Fatalf("expected %q and %v, got %q and %v", testCase.expectedProducer, testCase.expectedPath, producer, path)
			}
			for index := range path {
				if path[index] != testCase.expectedPath[index] {
					t.Errorf("expected path %v, got %v", testCase.expectedPath, path)
				}
			}
		})
	}
}

// T01 (R04): NodeInputBindings returns every parseable binding in input-name order and drops the others.
func TestNodeInputBindingsAreSortedByInputNameAndSkipLiterals(t *testing.T) {
	node := designmodels.SpecNode{ID: "publish", In: map[string]string{
		"zeta":    "draft.out.text",
		"alpha":   "next_post.out",
		"literal": "just text",
		"trigger": "trigger.payload",
	}}

	bindings := build.NodeInputBindings(node)

	expected := []types.EdgeBinding{
		{Input: "alpha", Producer: "next_post", Path: []string{}},
		{Input: "zeta", Producer: "draft", Path: []string{"text"}},
	}
	if len(bindings) != len(expected) {
		t.Fatalf("expected %v, got %v", expected, bindings)
	}
	for index := range expected {
		if bindings[index].Input != expected[index].Input || bindings[index].Producer != expected[index].Producer || len(bindings[index].Path) != len(expected[index].Path) {
			t.Errorf("binding %d: expected %v, got %v", index, expected[index], bindings[index])
		}
	}
}

// T02 (R04, R10, E05): an edge with no binding from the producer is a control edge: skipped, no failures.
func TestCheckEdgeCompatibilityMarksAnEdgeWithoutBindingsAsControl(t *testing.T) {
	spec := schemaCompatSpec(map[string]string{"other": "trigger.payload", "literal": "hello"})

	result := build.CheckEdgeCompatibility(spec, "draft", "publish")

	if result.DataEdge {
		t.Error("expected DataEdge to be false")
	}
	if result.Status != sharedmodels.CheckStatusSkipped {
		t.Errorf("expected skipped, got %q", result.Status)
	}
	if len(result.Failures) != 0 || len(result.Bindings) != 0 {
		t.Errorf("expected no failures and no bindings, got %v and %v", result.Failures, result.Bindings)
	}
	if result.From != "draft" || result.To != "publish" {
		t.Errorf("expected the endpoints to be copied, got %q and %q", result.From, result.To)
	}
}

// T02 (R04): the reverse pair of a data edge is a different edge, here a control edge (E05 of the edge-case list).
func TestCheckEdgeCompatibilityTreatsTheReversedPairAsADifferentEdge(t *testing.T) {
	spec := schemaCompatSpec(map[string]string{"text": "draft.out.text"})

	forward := build.CheckEdgeCompatibility(spec, "draft", "publish")
	reversed := build.CheckEdgeCompatibility(spec, "publish", "draft")

	if !forward.DataEdge || forward.Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected the forward edge to be a passing data edge, got %+v", forward)
	}
	if reversed.DataEdge || reversed.Status != sharedmodels.CheckStatusSkipped {
		t.Errorf("expected the reversed edge to be a control edge, got %+v", reversed)
	}
}

// T03 (R05, E03, E04): an unknown node or a self edge fails with one named failure.
func TestCheckEdgeCompatibilityFailsForUnknownOrSelfEdges(t *testing.T) {
	spec := schemaCompatSpec(map[string]string{"text": "draft.out.text"})
	testCases := []struct {
		name            string
		from            string
		to              string
		expectedMessage string
	}{
		{"unknown consumer", "draft", "ghost", `edge names unknown node "ghost"`},
		{"unknown producer", "ghost", "publish", `edge names unknown node "ghost"`},
		{"self edge", "draft", "draft", `edge connects "draft" to itself`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := build.CheckEdgeCompatibility(spec, testCase.from, testCase.to)

			if result.Status != sharedmodels.CheckStatusFail {
				t.Fatalf("expected fail, got %q", result.Status)
			}
			if len(result.Failures) != 1 || result.Failures[0].Message != testCase.expectedMessage || result.Failures[0].Assertion != schemaCompatAssertion {
				t.Errorf("expected one failure %q, got %v", testCase.expectedMessage, result.Failures)
			}
		})
	}
}

// T04 (R06, E07, E08): a producer without a usable output schema fails the edge.
func TestCheckEdgeCompatibilityFailsWithoutAProducerSchema(t *testing.T) {
	withoutSchema := schemaCompatSpec(map[string]string{"text": "draft.out.text"})
	withoutSchema.Nodes[0].Out = designmodels.NodeOutput{}
	undeclaredSchema := schemaCompatSpec(map[string]string{"text": "draft.out.text"})
	undeclaredSchema.Schemas = map[string]designmodels.JSONSchemaSubset{}

	withoutSchemaResult := build.CheckEdgeCompatibility(withoutSchema, "draft", "publish")
	undeclaredResult := build.CheckEdgeCompatibility(undeclaredSchema, "draft", "publish")

	expectedWithout := []sharedmodels.CheckFailure{schemaCompatFailure("publish", "draft declares no output schema")}
	expectedUndeclared := []sharedmodels.CheckFailure{schemaCompatFailure("publish", `schema "Draft" of draft is not declared`)}
	if withoutSchemaResult.Status != sharedmodels.CheckStatusFail || !reflect.DeepEqual(withoutSchemaResult.Failures, expectedWithout) {
		t.Errorf("expected fail with %v, got %q and %v", expectedWithout, withoutSchemaResult.Status, withoutSchemaResult.Failures)
	}
	if undeclaredResult.Status != sharedmodels.CheckStatusFail || !reflect.DeepEqual(undeclaredResult.Failures, expectedUndeclared) {
		t.Errorf("expected fail with %v, got %q and %v", expectedUndeclared, undeclaredResult.Status, undeclaredResult.Failures)
	}
}

// T05 (R07, R09, E09, E10, E11): an unresolvable binding gives one exact fail failure, the first problem only.
func TestCheckEdgeCompatibilityFailsForUnresolvableFields(t *testing.T) {
	testCases := []struct {
		name            string
		binding         string
		expectedMessage string
	}{
		{"unknown field", "draft.out.title", `publish.text binds draft.out.title: field "title" is not in schema "Draft"`},
		{"path through an array", "draft.out.tags.name", `publish.text binds draft.out.tags.name: "name" is inside a value of type array, not an object`},
		{"empty type", "draft.out.untyped", `publish.text binds draft.out.untyped: the bound value has no type`},
		{"first problem only", "draft.out.title.deeper.still", `publish.text binds draft.out.title.deeper.still: field "title" is not in schema "Draft"`},
		{"path through a string", "draft.out.text.length", `publish.text binds draft.out.text.length: "length" is inside a value of type string, not an object`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := schemaCompatSpec(map[string]string{"text": testCase.binding})

			result := build.CheckEdgeCompatibility(spec, "draft", "publish")

			if result.Status != sharedmodels.CheckStatusFail {
				t.Fatalf("expected fail, got %q", result.Status)
			}
			expectedFailures := []sharedmodels.CheckFailure{schemaCompatFailure("publish", testCase.expectedMessage)}
			if !reflect.DeepEqual(result.Failures, expectedFailures) {
				t.Errorf("expected %v, got %v", expectedFailures, result.Failures)
			}
			if !result.DataEdge {
				t.Error("expected DataEdge to be true")
			}
		})
	}
}

// T06 (R08, R09, E12, E13): an optional field warns; a whole-output binding and a required path pass.
func TestCheckEdgeCompatibilityWarnsForOptionalFields(t *testing.T) {
	optionalSpec := schemaCompatSpec(map[string]string{"link": "draft.out.link"})
	wholeOutputSpec := schemaCompatSpec(map[string]string{"everything": "draft.out"})
	requiredPathSpec := schemaCompatSpec(map[string]string{"author": "draft.out.meta.author", "text": "draft.out.text"})

	optionalResult := build.CheckEdgeCompatibility(optionalSpec, "draft", "publish")
	wholeOutputResult := build.CheckEdgeCompatibility(wholeOutputSpec, "draft", "publish")
	requiredPathResult := build.CheckEdgeCompatibility(requiredPathSpec, "draft", "publish")

	expectedWarning := []sharedmodels.CheckFailure{schemaCompatFailure("publish", `publish.link binds draft.out.link: field "link" is optional, so publish may receive no value`)}
	if optionalResult.Status != sharedmodels.CheckStatusWarn || !reflect.DeepEqual(optionalResult.Failures, expectedWarning) {
		t.Errorf("expected warn with %v, got %q and %v", expectedWarning, optionalResult.Status, optionalResult.Failures)
	}
	if wholeOutputResult.Status != sharedmodels.CheckStatusPass || len(wholeOutputResult.Failures) != 0 {
		t.Errorf("expected pass for the whole output, got %q and %v", wholeOutputResult.Status, wholeOutputResult.Failures)
	}
	if requiredPathResult.Status != sharedmodels.CheckStatusPass || len(requiredPathResult.Failures) != 0 {
		t.Errorf("expected pass for required fields, got %q and %v", requiredPathResult.Status, requiredPathResult.Failures)
	}
}

// T26 (R08, E10): every optional field on one path gets its own warning, in path order; here "meta" is required
// and "note" is optional, and a path with two optional steps warns twice.
func TestCheckEdgeCompatibilityWarnsOncePerOptionalFieldOnAPath(t *testing.T) {
	spec := schemaCompatSpec(map[string]string{"note": "draft.out.meta.note"})
	draftSchema := spec.Schemas["Draft"]
	draftSchema.Required = []string{"text"} // meta is now optional too
	spec.Schemas["Draft"] = draftSchema

	result := build.CheckEdgeCompatibility(spec, "draft", "publish")

	expectedWarnings := []sharedmodels.CheckFailure{
		schemaCompatFailure("publish", `publish.note binds draft.out.meta.note: field "meta" is optional, so publish may receive no value`),
		schemaCompatFailure("publish", `publish.note binds draft.out.meta.note: field "note" is optional, so publish may receive no value`),
	}
	if result.Status != sharedmodels.CheckStatusWarn || !reflect.DeepEqual(result.Failures, expectedWarnings) {
		t.Errorf("expected warn with %v, got %q and %v", expectedWarnings, result.Status, result.Failures)
	}
}

// T27 (R07, E12 of the edge-case list): a whole-output binding passes even when the producer schema is not an object.
func TestCheckEdgeCompatibilityPassesAWholeOutputBindingOfANonObjectSchema(t *testing.T) {
	spec := schemaCompatSpec(map[string]string{"everything": "draft.out"})
	spec.Schemas["Draft"] = designmodels.JSONSchemaSubset{Type: "string"}

	result := build.CheckEdgeCompatibility(spec, "draft", "publish")

	if result.Status != sharedmodels.CheckStatusPass || len(result.Failures) != 0 {
		t.Errorf("expected pass, got %q and %v", result.Status, result.Failures)
	}
}

// T28 (R07, R08, E13 of the edge-case list): a schema without properties, or one whose required list names
// a missing property, never panics and fails with the missing-field reason.
func TestCheckEdgeCompatibilityHandlesSchemasWithoutPropertiesAndStrayRequiredNames(t *testing.T) {
	noPropertiesSpec := schemaCompatSpec(map[string]string{"text": "draft.out.text"})
	noPropertiesSpec.Schemas["Draft"] = designmodels.JSONSchemaSubset{Type: "object"}
	strayRequiredSpec := schemaCompatSpec(map[string]string{"text": "draft.out.ghost"})
	strayRequiredSpec.Schemas["Draft"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"ghost"}}

	noPropertiesResult := build.CheckEdgeCompatibility(noPropertiesSpec, "draft", "publish")
	strayRequiredResult := build.CheckEdgeCompatibility(strayRequiredSpec, "draft", "publish")

	expectedNoProperties := []sharedmodels.CheckFailure{schemaCompatFailure("publish", `publish.text binds draft.out.text: field "text" is not in schema "Draft"`)}
	expectedStrayRequired := []sharedmodels.CheckFailure{schemaCompatFailure("publish", `publish.text binds draft.out.ghost: field "ghost" is not in schema "Draft"`)}
	if noPropertiesResult.Status != sharedmodels.CheckStatusFail || !reflect.DeepEqual(noPropertiesResult.Failures, expectedNoProperties) {
		t.Errorf("expected fail with %v, got %q and %v", expectedNoProperties, noPropertiesResult.Status, noPropertiesResult.Failures)
	}
	if strayRequiredResult.Status != sharedmodels.CheckStatusFail || !reflect.DeepEqual(strayRequiredResult.Failures, expectedStrayRequired) {
		t.Errorf("expected fail with %v, got %q and %v", expectedStrayRequired, strayRequiredResult.Status, strayRequiredResult.Failures)
	}
}

// T05 (R04, R09): bindings come back in input-name order, and one failing binding does not hide a passing one.
func TestCheckEdgeCompatibilityListsBindingsInInputNameOrder(t *testing.T) {
	spec := schemaCompatSpec(map[string]string{"zeta": "draft.out.text", "alpha": "draft.out.title", "mid": "trigger.x"})

	result := build.CheckEdgeCompatibility(spec, "draft", "publish")

	if len(result.Bindings) != 2 || result.Bindings[0].Input != "alpha" || result.Bindings[1].Input != "zeta" {
		t.Fatalf("expected the bindings alpha then zeta, got %v", result.Bindings)
	}
	if result.Status != sharedmodels.CheckStatusFail || len(result.Failures) != 1 {
		t.Errorf("expected one failure and fail, got %q and %v", result.Status, result.Failures)
	}
}
