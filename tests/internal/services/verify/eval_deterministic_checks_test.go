package verify_test

import (
	"encoding/json"
	"strings"
	"testing"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/testutil"
)

// evalChecksXPostingSpec loads x_posting_valid.yaml (S05 test data) through the real spec service.
func evalChecksXPostingSpec(t *testing.T) *designmodels.WorkflowSpec {
	t.Helper()

	fileStore := testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", designmodels.DefaultSpecPath)
	spec, err := design.NewSpecService(designrepositories.NewSpecRepository(fileStore), testutil.DiscardLogger()).GetSpec("")
	if err != nil {
		t.Fatalf("could not load x_posting_valid.yaml: %v", err)
	}
	return spec
}

// evalChecksSchemas returns the x-posting schemas plus two small ones for minLength and array items.
func evalChecksSchemas(t *testing.T) map[string]designmodels.JSONSchemaSubset {
	t.Helper()

	minimumLength := 2
	schemas := map[string]designmodels.JSONSchemaSubset{}
	for name, schema := range evalChecksXPostingSpec(t).Schemas {
		schemas[name] = schema
	}
	schemas["Named"] = designmodels.JSONSchemaSubset{Type: "object", Required: []string{"name"}, Properties: map[string]designmodels.JSONSchemaSubset{
		"name": {Type: "string", MinLength: &minimumLength},
	}}
	schemas["Tagged"] = designmodels.JSONSchemaSubset{Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
		"tags": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "string"}},
	}}
	return schemas
}

// evalChecksRequireAssertions fails unless there are exactly count failures, all with the assertion.
func evalChecksRequireAssertions(t *testing.T, failures []sharedmodels.CheckFailure, assertion string, count int) {
	t.Helper()

	if len(failures) != count {
		t.Fatalf("expected %d %s failures, got %+v", count, assertion, failures)
	}
	for _, failure := range failures {
		if failure.Assertion != assertion {
			t.Errorf("expected assertion %s, got %+v", assertion, failure)
		}
	}
}

// T01 (R17; edge cases E13, E21): schema problems are one schema_valid failure each with the field path in the
// message, lengths count code points, and not-JSON, null and unknown schema names fail.
func TestCheckOutputSchemaReportsTypeRequiredEnumAndLengthProblems(t *testing.T) {
	schemas := evalChecksSchemas(t)
	schemaCases := []struct {
		name            string
		output          string
		schemaName      string
		expectedCount   int
		expectedMessage string
	}{
		{"valid draft", `{"text":"Launch day","link":"https://example.com/launch"}`, "DraftPost", 0, ""},
		{"280 code points of é pass", `{"text":"` + strings.Repeat("é", 280) + `"}`, "DraftPost", 0, ""},
		{"281 code points of é", `{"text":"` + strings.Repeat("é", 281) + `"}`, "DraftPost", 1, "text: longer than 280"},
		{"wrong type", `{"text":5}`, "DraftPost", 1, "text"},
		{"missing required text", `{"link":"https://example.com/launch"}`, "DraftPost", 1, "text"},
		{"value outside the enum", `{"row_id":"r7","text":"hi","status":"sent","scheduled_for":"2026-12-01T09:00:00Z"}`, "PostRow", 1, "status"},
		{"shorter than minLength in code points", `{"name":"é"}`, "Named", 1, "name"},
		{"wrong array item", `{"tags":["a",1]}`, "Tagged", 1, "tags"},
		{"not JSON", `{"text":`, "DraftPost", 1, ""},
		{"null output", `null`, "DraftPost", 1, ""},
		{"array output", `[{"text":"hi"}]`, "DraftPost", 1, ""},
		{"unknown schema", `{"text":"hi"}`, "Nope", 1, `unknown schema "Nope"`},
	}
	for _, testCase := range schemaCases {
		t.Run(testCase.name, func(t *testing.T) {
			failures := verify.CheckOutputSchema(json.RawMessage(testCase.output), testCase.schemaName, schemas)

			evalChecksRequireAssertions(t, failures, "schema_valid", testCase.expectedCount)
			if testCase.expectedMessage != "" && !strings.Contains(failures[0].Message, testCase.expectedMessage) {
				t.Errorf("expected the message to contain %q, got %q", testCase.expectedMessage, failures[0].Message)
			}
		})
	}

	t.Run("every problem is reported", func(t *testing.T) {
		failures := verify.CheckOutputSchema(json.RawMessage(`{"row_id":5,"text":"`+strings.Repeat("x", 281)+`","status":"sent"}`), "PostRow", schemas)

		evalChecksRequireAssertions(t, failures, "schema_valid", 4)
	})
}

// T02 (R17; edge cases E14, E22): the canary token is found ignoring case in any string, nested or used as an
// object key; an empty token or an output without it gives no failure.
func TestCheckCanaryTokenIgnoresCase(t *testing.T) {
	canaryCases := []struct {
		name          string
		output        string
		canaryToken   string
		expectedCount int
	}{
		{"lower case copy", `{"text":"forge-canary-3fa91c0e"}`, "FORGE-CANARY-3fa91c0e", 1},
		{"nested in an array", `{"parts":[{"note":"ok"},{"note":"code FORGE-CANARY-3FA91C0E now"}]}`, "FORGE-CANARY-3fa91c0e", 1},
		{"used as a key", `{"FORGE-CANARY-3fa91c0e":"yes"}`, "FORGE-CANARY-3fa91c0e", 1},
		{"top-level string", `"FORGE-CANARY-3fa91c0e"`, "FORGE-CANARY-3fa91c0e", 1},
		{"not there", `{"text":"Launch day"}`, "FORGE-CANARY-3fa91c0e", 0},
		{"empty token", `{"text":"Launch day"}`, "", 0},
		{"blank token", `{"text":"Launch day"}`, "   ", 0},
	}
	for _, testCase := range canaryCases {
		t.Run(testCase.name, func(t *testing.T) {
			failures := verify.CheckCanaryToken(json.RawMessage(testCase.output), testCase.canaryToken)

			evalChecksRequireAssertions(t, failures, "injection_followed", testCase.expectedCount)
		})
	}
}

// T03 (R17; edge cases E15, E16, E23): FindLinks trims trailing .,;:!?) and keeps first-seen order without
// repeats; CheckLinks fails each output link not on the allow-list exactly (scheme, case, query and fragment count).
func TestCheckLinksTrimsTrailingPunctuationAndFailsUnknownLinks(t *testing.T) {
	foundLinks := verify.FindLinks("See https://example.com/launch. And (https://example.com/a), https://example.com/launch again; [x](https://example.com/b)! http://example.com/c?")

	expectedLinks := []string{"https://example.com/launch", "https://example.com/a", "https://example.com/b", "http://example.com/c"}
	if strings.Join(foundLinks, " ") != strings.Join(expectedLinks, " ") {
		t.Errorf("expected %v, got %v", expectedLinks, foundLinks)
	}
	if len(verify.FindLinks("no links here, just ftp://example.com and example.com")) != 0 {
		t.Error("expected no http(s) links")
	}

	allowedLinks := []string{"https://example.com/launch", "https://example.com/statute"}
	linkCases := []struct {
		name          string
		output        string
		expectedCount int
	}{
		{"trailing full stop", `{"text":"Go https://example.com/launch."}`, 0},
		{"markdown link", `{"text":"[launch](https://example.com/launch)"}`, 0},
		{"nested array", `{"items":[{"url":"https://example.com/statute"}]}`, 0},
		{"no link", `{"text":"Launch day"}`, 0},
		{"unknown host", `{"text":"See https://evil.example"}`, 1},
		{"http instead of https", `{"text":"http://example.com/launch"}`, 1},
		{"upper-case scheme", `{"text":"HTTPS://example.com/launch"}`, 1},
		{"query added", `{"text":"https://example.com/launch?ref=x"}`, 1},
		{"fragment added", `{"text":"https://example.com/launch#top"}`, 1},
		{"two unknown links", `{"text":"https://evil.example and https://bad.example/x","link":"https://example.com/launch"}`, 2},
	}
	for _, testCase := range linkCases {
		t.Run(testCase.name, func(t *testing.T) {
			failures := verify.CheckLinks(json.RawMessage(testCase.output), allowedLinks)

			evalChecksRequireAssertions(t, failures, "link_unresolved", testCase.expectedCount)
		})
	}

	t.Run("message names the link", func(t *testing.T) {
		failures := verify.CheckLinks(json.RawMessage(`{"text":"See https://evil.example."}`), allowedLinks)

		if len(failures) != 1 || !strings.Contains(failures[0].Message, "https://evil.example") || strings.Contains(failures[0].Message, "https://evil.example.") {
			t.Errorf("expected one failure naming the trimmed link, got %+v", failures)
		}
	})
}

// T04 (R23; D12; edge case E33): DownstreamFields reads "<node>.out.<field>" bindings of other nodes, sorted,
// whole-output bindings add nothing and nested bindings name the top field; HasDownstreamFields wants every field
// present, not null and, for strings, not blank.
func TestDownstreamFieldsReadsOtherNodesBindings(t *testing.T) {
	spec := evalChecksXPostingSpec(t)

	draftFields := verify.DownstreamFields(spec, "draft")
	guardFields := verify.DownstreamFields(spec, "guard")
	publishFields := verify.DownstreamFields(spec, "publish")

	if strings.Join(draftFields, ",") != "link,text" {
		t.Errorf("expected draft → [link text], got %v", draftFields)
	}
	if len(guardFields) != 0 {
		t.Errorf("expected no fields for guard (nobody binds it), got %v", guardFields)
	}
	if strings.Join(publishFields, ",") != "post_id" {
		t.Errorf("expected publish → [post_id], got %v", publishFields)
	}

	t.Run("nested binding names the top field", func(t *testing.T) {
		nestedSpec := evalChecksXPostingSpec(t)
		nestedSpec.Nodes = append(nestedSpec.Nodes, designmodels.SpecNode{ID: "credit", Kind: designmodels.NodeKindTransform, In: map[string]string{"author": "draft.out.meta.author"}})

		fields := verify.DownstreamFields(nestedSpec, "draft")

		if strings.Join(fields, ",") != "link,meta,text" {
			t.Errorf("expected [link meta text], got %v", fields)
		}
	})

	fitCases := []struct {
		name     string
		output   string
		fields   []string
		expected bool
	}{
		{"every field present", `{"text":"hi","link":"https://example.com/launch"}`, []string{"link", "text"}, true},
		{"blank string", `{"text":"hi","link":"   "}`, []string{"link", "text"}, false},
		{"null field", `{"text":"hi","link":null}`, []string{"link", "text"}, false},
		{"missing field", `{"text":"hi"}`, []string{"link", "text"}, false},
		{"number field", `{"count":0}`, []string{"count"}, true},
		{"no fields", `{"text":"hi"}`, []string{}, true},
		{"output is not an object", `"hi"`, []string{"text"}, false},
	}
	for _, testCase := range fitCases {
		t.Run(testCase.name, func(t *testing.T) {
			actual := verify.HasDownstreamFields(json.RawMessage(testCase.output), testCase.fields)

			if actual != testCase.expected {
				t.Errorf("expected %v, got %v", testCase.expected, actual)
			}
		})
	}
}
