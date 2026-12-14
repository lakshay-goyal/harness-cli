package build_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	build "harness_cli/internal/services/build"
	"harness_cli/internal/types"

	"harness_cli/internal/models/designmodels"
)

// testGenerationFixtureProblem is the §4.4 problem text of a fixture entry that is neither a name nor a safe path.
func testGenerationFixtureProblem(entry string) string {
	return `fixture "` + entry + `" must be a name ([a-z0-9_-], up to 64) or a path under tests/fixtures/ ending in .json`
}

// testGenerationAssertProblem is the R08 problem text of an assert that does not parse.
const testGenerationAssertProblem = "assertion is not supported: use out.<field> == <value> or !="

// T01 (R07, E04, E06, E07): a bare name maps to tests/fixtures/<node>/<folder>/<name>.json, a safe path is used as
// given (its name is the file name without .json), and every other entry becomes a plan fixture with the §4.4 problem
// and no path.
func TestResolveFixtureEntryMapsNamesAndRejectsUnsafePaths(t *testing.T) {
	sixtyFourCharacters := strings.Repeat("a", 64)
	sixtyFiveCharacters := strings.Repeat("a", 65)
	testCases := []struct {
		name     string
		folder   string
		entry    string
		expected types.PlanFixture
	}{
		{name: "case name", folder: "cases", entry: "fresh_post", expected: types.PlanFixture{Name: "fresh_post", Path: "tests/fixtures/guard/cases/fresh_post.json"}},
		{name: "mutant name", folder: "mutants", entry: "dead_link", expected: types.PlanFixture{Name: "dead_link", Path: "tests/fixtures/guard/mutants/dead_link.json"}},
		{name: "recording name", folder: "recorded", entry: "ok-200", expected: types.PlanFixture{Name: "ok-200", Path: "tests/fixtures/guard/recorded/ok-200.json"}},
		{name: "name starting with a digit", folder: "cases", entry: "1st", expected: types.PlanFixture{Name: "1st", Path: "tests/fixtures/guard/cases/1st.json"}},
		{name: "name of 64 characters", folder: "cases", entry: sixtyFourCharacters, expected: types.PlanFixture{Name: sixtyFourCharacters, Path: "tests/fixtures/guard/cases/" + sixtyFourCharacters + ".json"}},
		{name: "path kept as given", folder: "cases", entry: "tests/fixtures/guard/cases/real.json", expected: types.PlanFixture{Name: "real", Path: "tests/fixtures/guard/cases/real.json"}},
		{name: "path of another node folder", folder: "recorded", entry: "tests/fixtures/shared/x_ok.json", expected: types.PlanFixture{Name: "x_ok", Path: "tests/fixtures/shared/x_ok.json"}},
		{name: "parent folder", folder: "cases", entry: "../x", expected: types.PlanFixture{Name: "../x", Problem: testGenerationFixtureProblem("../x")}},
		{name: "absolute path", folder: "cases", entry: "/etc/x.json", expected: types.PlanFixture{Name: "/etc/x.json", Problem: testGenerationFixtureProblem("/etc/x.json")}},
		{name: "space in name", folder: "cases", entry: "a b", expected: types.PlanFixture{Name: "a b", Problem: testGenerationFixtureProblem("a b")}},
		{name: "csv path (Q02)", folder: "recorded", entry: "tests/fixtures/calendar.csv", expected: types.PlanFixture{Name: "tests/fixtures/calendar.csv", Problem: testGenerationFixtureProblem("tests/fixtures/calendar.csv")}},
		{name: "name of 65 characters", folder: "cases", entry: sixtyFiveCharacters, expected: types.PlanFixture{Name: sixtyFiveCharacters, Problem: testGenerationFixtureProblem(sixtyFiveCharacters)}},
		{name: "empty entry", folder: "cases", entry: "", expected: types.PlanFixture{Name: "", Problem: testGenerationFixtureProblem("")}},
		{name: "uppercase name", folder: "cases", entry: "Fresh", expected: types.PlanFixture{Name: "Fresh", Problem: testGenerationFixtureProblem("Fresh")}},
		{name: "unicode name", folder: "cases", entry: "café", expected: types.PlanFixture{Name: "café", Problem: testGenerationFixtureProblem("café")}},
		{name: "name starting with a dash", folder: "cases", entry: "-x", expected: types.PlanFixture{Name: "-x", Problem: testGenerationFixtureProblem("-x")}},
		{name: "backslash path", folder: "cases", entry: `tests\fixtures\x.json`, expected: types.PlanFixture{Name: `tests\fixtures\x.json`, Problem: testGenerationFixtureProblem(`tests\fixtures\x.json`)}},
		{name: "trailing slash", folder: "cases", entry: "tests/fixtures/x/", expected: types.PlanFixture{Name: "tests/fixtures/x/", Problem: testGenerationFixtureProblem("tests/fixtures/x/")}},
		{name: "dot-slash prefix", folder: "cases", entry: "./tests/fixtures/x.json", expected: types.PlanFixture{Name: "./tests/fixtures/x.json", Problem: testGenerationFixtureProblem("./tests/fixtures/x.json")}},
		{name: "dot-dot segment inside", folder: "cases", entry: "tests/fixtures/../fixtures/x.json", expected: types.PlanFixture{Name: "tests/fixtures/../fixtures/x.json", Problem: testGenerationFixtureProblem("tests/fixtures/../fixtures/x.json")}},
		{name: "double slash", folder: "cases", entry: "tests/fixtures//x.json", expected: types.PlanFixture{Name: "tests/fixtures//x.json", Problem: testGenerationFixtureProblem("tests/fixtures//x.json")}},
		{name: "path outside tests/fixtures", folder: "cases", entry: "src/x.json", expected: types.PlanFixture{Name: "src/x.json", Problem: testGenerationFixtureProblem("src/x.json")}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := build.ResolveFixtureEntry("guard", testCase.folder, testCase.entry)

			if fixture != testCase.expected {
				t.Errorf("expected %+v, got %+v", testCase.expected, fixture)
			}
		})
	}
}

// T02 (R08, E23, E26): only `out[.segment]* (==|!=) <literal>` with spaces around the operator parses; the value is
// stored as JSON; anything else keeps its text and gets the R08 problem.
func TestParsePlanAssertAcceptsTheSmallGrammarOnly(t *testing.T) {
	testCases := []struct {
		name             string
		text             string
		expectedPath     []string
		expectedOperator string
		expectedValue    any
	}{
		{name: "quoted text", text: "out.status == 'queued'", expectedPath: []string{"status"}, expectedOperator: "==", expectedValue: "queued"},
		{name: "whole output not null", text: "out != null", expectedPath: []string{}, expectedOperator: "!=", expectedValue: nil},
		{name: "nested path and number", text: "out.a.b != 3", expectedPath: []string{"a", "b"}, expectedOperator: "!=", expectedValue: float64(3)},
		{name: "true", text: "out.ok == true", expectedPath: []string{"ok"}, expectedOperator: "==", expectedValue: true},
		{name: "false", text: "out.ok != false", expectedPath: []string{"ok"}, expectedOperator: "!=", expectedValue: false},
		{name: "negative fraction", text: "out.n == -0.5", expectedPath: []string{"n"}, expectedOperator: "==", expectedValue: -0.5},
		{name: "exponent", text: "out.n == 1e3", expectedPath: []string{"n"}, expectedOperator: "==", expectedValue: float64(1000)},
		{name: "several spaces", text: "out.a  ==   1", expectedPath: []string{"a"}, expectedOperator: "==", expectedValue: float64(1)},
		{name: "underscore segment", text: "out._a.B2 == 'x'", expectedPath: []string{"_a", "B2"}, expectedOperator: "==", expectedValue: "x"},
		{name: "unicode text", text: "out.text == 'café ✓'", expectedPath: []string{"text"}, expectedOperator: "==", expectedValue: "café ✓"},
		{name: "empty text", text: "out.text != ''", expectedPath: []string{"text"}, expectedOperator: "!=", expectedValue: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			parsed := build.ParsePlanAssert(testCase.text)

			if parsed.Problem != "" {
				t.Fatalf("expected %q to parse, got problem %q", testCase.text, parsed.Problem)
			}
			if parsed.Text != testCase.text || parsed.Operator != testCase.expectedOperator {
				t.Errorf("expected text %q and operator %q, got %q and %q", testCase.text, testCase.expectedOperator, parsed.Text, parsed.Operator)
			}
			if parsed.Path == nil || !reflect.DeepEqual(parsed.Path, testCase.expectedPath) {
				t.Errorf("expected path %#v, got %#v", testCase.expectedPath, parsed.Path)
			}
			var decodedValue any
			if err := json.Unmarshal(parsed.Value, &decodedValue); err != nil {
				t.Fatalf("expected the value stored as JSON, got %q: %v", parsed.Value, err)
			}
			if !reflect.DeepEqual(decodedValue, testCase.expectedValue) {
				t.Errorf("expected value %#v, got %#v", testCase.expectedValue, decodedValue)
			}
		})
	}
}

// T02 (R08, E23, E26): every text outside the grammar keeps its text and carries the R08 problem.
func TestParsePlanAssertRejectsEverythingElse(t *testing.T) {
	unsupportedTexts := []string{
		"out.count > 3",
		"out.scheduled_for <= now()",
		"",
		"   ",
		"out.a==1",
		"out.text == 'it's'",
		"out.status == queued",
		"result.status == 'x'",
		"out.1a == 1",
		"out.a == 01",
		"out.a == 'x' && out.b == 'y'",
		"out..a == 1",
		"out.a ==",
		"out contains 'x'",
	}
	for _, text := range unsupportedTexts {
		t.Run(text, func(t *testing.T) {
			parsed := build.ParsePlanAssert(text)

			if parsed.Text != text {
				t.Errorf("expected the text %q kept, got %q", text, parsed.Text)
			}
			if parsed.Problem != testGenerationAssertProblem {
				t.Errorf("expected problem %q, got %q", testGenerationAssertProblem, parsed.Problem)
			}
		})
	}
}

// T02 (R08, R22): a parsed whole-output assert marshals its path as [], never null, in the §4.2 field order.
func TestParsePlanAssertMarshalsInFixedFieldOrder(t *testing.T) {
	parsed := build.ParsePlanAssert("out != null")

	encoded, err := json.Marshal(parsed)

	if err != nil {
		t.Fatalf("expected the assert to marshal, got %v", err)
	}
	expected := `{"text":"out != null","path":[],"operator":"!=","value":null,"problem":""}`
	if string(encoded) != expected {
		t.Errorf("expected %s, got %s", expected, encoded)
	}
}

// testGenerationSchemaJSON returns json.Marshal of a schema, decoded again for comparison.
func testGenerationSchemaJSON(t *testing.T, schema designmodels.JSONSchemaSubset) any {
	t.Helper()

	encoded, err := json.Marshal(schema)
	if err != nil {
		t.Fatalf("could not marshal the schema: %v", err)
	}
	var decoded any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("could not decode the schema: %v", err)
	}
	return decoded
}

// testGenerationDecodeRaw decodes one raw JSON value or fails the test.
func testGenerationDecodeRaw(t *testing.T, raw json.RawMessage) any {
	t.Helper()

	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("expected valid JSON, got %q: %v", raw, err)
	}
	return decoded
}

// T03 (R15): node.out binds the upstream out.schema, node.out.field binds that property, and a missing upstream node,
// a node without out.schema, an unknown schema name or a missing property bind JSON null.
func TestBoundInputSchemasFollowsBindingsToUpstreamSchemas(t *testing.T) {
	spec := newXPostingCompileSpec()
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "broken", Kind: designmodels.NodeKindAction, Uses: "mcp:x/read", Effects: designmodels.NodeEffectRead, Out: designmodels.NodeOutput{Schema: "Missing"}})
	transformNode := designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform, In: map[string]string{
		"row":            "next_post.out",
		"text":           "next_post.out.text",
		"nothing":        "draft_without_schema.out",
		"ghost":          "ghost_node.out",
		"absent_field":   "next_post.out.nope",
		"unknown_schema": "broken.out",
	}}
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "draft_without_schema", Kind: designmodels.NodeKindLLM, Model: "tier:fast", Prompt: "x"})

	inputSchemas := build.BoundInputSchemas(transformNode, spec)

	if len(inputSchemas) != 6 {
		t.Fatalf("expected one entry per input, got %v", inputSchemas)
	}
	if !reflect.DeepEqual(testGenerationDecodeRaw(t, inputSchemas["row"]), testGenerationSchemaJSON(t, spec.Schemas["PostRow"])) {
		t.Errorf("expected row to bind PostRow, got %s", inputSchemas["row"])
	}
	if !reflect.DeepEqual(testGenerationDecodeRaw(t, inputSchemas["text"]), testGenerationSchemaJSON(t, spec.Schemas["PostRow"].Properties["text"])) {
		t.Errorf("expected text to bind PostRow.text, got %s", inputSchemas["text"])
	}
	for _, unknownInput := range []string{"nothing", "ghost", "absent_field", "unknown_schema"} {
		value, present := inputSchemas[unknownInput]
		if !present || string(value) != "null" {
			t.Errorf("expected %s to bind JSON null, got %q (present %v)", unknownInput, value, present)
		}
	}
}

// T03 (R15, R22): a node without inputs binds an empty map that marshals as {}.
func TestBoundInputSchemasOfANodeWithoutInputsIsAnEmptyObject(t *testing.T) {
	transformNode := designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform}

	inputSchemas := build.BoundInputSchemas(transformNode, newXPostingCompileSpec())

	encoded, err := json.Marshal(inputSchemas)
	if err != nil || string(encoded) != "{}" {
		t.Errorf("expected {}, got %s (%v)", encoded, err)
	}
}

// A stub that cannot be encoded becomes "null", which the generated case and mutant tests reject as not a JSON
// object, so the failure stays visible instead of writing a stub that passes.
func TestTestGenerationStubJSONFallsBackToNullWhenEncodingFails(t *testing.T) {
	unencodableStub := map[string]any{"inputs": make(chan int)}

	content := build.IndentedStubJSON(unencodableStub)

	if string(content) != "null\n" {
		t.Errorf("expected the null fallback, got %q", content)
	}
}
