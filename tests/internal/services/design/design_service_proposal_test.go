package design_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// designProblemsBlockStart opens the data block of the repair prompt (spec §4.6).
const designProblemsBlockStart = "<data name=\"problems\">\n"

// designMutatedProposalJSON returns the JSON of a valid proposal for a letter after change edits it.
func designMutatedProposalJSON(t *testing.T, letter string, change func(proposal *designmodels.VariantProposal)) string {
	t.Helper()

	proposal := designTestProposal(t, letter)
	change(&proposal)
	return designTestProposalJSON(t, proposal)
}

// designProblemsInPrompt reads the JSON array of problem texts from a repair prompt.
func designProblemsInPrompt(t *testing.T, prompt string) []string {
	t.Helper()

	_, afterStart, found := strings.Cut(prompt, designProblemsBlockStart)
	if !found {
		t.Fatalf("expected a problems data block in the repair prompt:\n%s", prompt)
	}
	blockText, _, found := strings.Cut(afterStart, "\n</data>")
	if !found {
		t.Fatalf("expected the problems data block to be closed:\n%s", prompt)
	}
	problems := []string{}
	if err := json.Unmarshal([]byte(blockText), &problems); err != nil {
		t.Fatalf("expected the problems block to be a JSON array of strings, got %q: %v", blockText, err)
	}
	return problems
}

// designRepairProblemsFor runs a 2-variant design where b's first answer is scripted and its repair is valid,
// and returns the problems the repair prompt lists for b.
func designRepairProblemsFor(t *testing.T, firstReply designCoreReply) []string {
	t.Helper()

	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{firstReply}

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	repairRequests := harness.coreAdapter.requestsWithKey("b-repair")
	if len(repairRequests) != 1 {
		t.Fatalf("expected exactly one repair run for b, got %d", len(repairRequests))
	}
	return designProblemsInPrompt(t, repairRequests[0].Prompt)
}

// designCheckSpecProblemTexts runs the real S05 CheckSpec on a spec and formats its problems as "spec: <path>: <message>".
func designCheckSpecProblemTexts(spec *designmodels.WorkflowSpec) []string {
	specService := newTestSpecService(storage.NewMemoryFileStore())
	texts := []string{}
	for _, problem := range specService.CheckSpec(spec) {
		texts = append(texts, "spec: "+problem.Path+": "+problem.Message)
	}
	return texts
}

// T15 (R09, E11–E15, edge cases E-19 to E-26): each bad proposal gives exactly the §4.5 problems, in §4.5 order.
func TestCheckProposalReportsEveryProblemInOrder(t *testing.T) {
	validB := designTestValidProposalJSON(t, designmodels.VariantLetterB)
	badEffectsSpec := designTestSpec(t, designmodels.VariantLetterB)
	badEffectsSpec.Nodes[1].Effects = "teleport"
	checkSpecTexts := designCheckSpecProblemTexts(badEffectsSpec)
	if len(checkSpecTexts) == 0 || !strings.HasPrefix(checkSpecTexts[0], "spec: nodes[1].effects: ") {
		t.Fatalf("arrange: expected CheckSpec to report nodes[1].effects, got %q", checkSpecTexts)
	}
	testCases := []struct {
		name             string
		reply            designCoreReply
		expectedProblems []string
	}{
		{name: "structured output absent", reply: designCoreReply{},
			expectedProblems: []string{"structured output is missing"}},
		{name: "structured output null", reply: designCoreReply{structuredOutput: "null"},
			expectedProblems: []string{"structured output is missing"}},
		{name: "one byte over 1 MiB", reply: designCoreReply{structuredOutput: validB + strings.Repeat(" ", (1<<20)+1-len(validB))},
			expectedProblems: []string{"structured output is larger than 1 MiB"}},
		{name: "trailing object", reply: designCoreReply{structuredOutput: validB + "{}"},
			expectedProblems: []string{"structured output has data after the proposal"}},
		{name: "wrong letter", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Variant = designmodels.VariantLetterC
		})}, expectedProblems: []string{`variant must be "b"`}},
		{name: "wrong style", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Style = designmodels.VariantStyleSimplest
		})}, expectedProblems: []string{`style must be "cheapest"`}},
		{name: "schema version 2", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.SchemaVersion = 2
		})}, expectedProblems: []string{"schema_version must be 1"}},
		{name: "blank title", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Title = "  "
		})}, expectedProblems: []string{"title must be 1 to 80 characters"}},
		{name: "title with an escape sequence", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Title = "Red \x1b[31malert"
		})}, expectedProblems: []string{"title contains a control character"}},
		{name: "title with a tab", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Title = "Auto\tpost"
		})}, expectedProblems: []string{"title contains a control character"}},
		{name: "summary with a newline", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Summary = "First line\nsecond line"
		})}, expectedProblems: []string{"summary contains a control character"}},
		{name: "six trade-offs", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Tradeoffs = []string{"one", "two", "three", "four", "five", "six"}
		})}, expectedProblems: []string{"tradeoffs must have 1 to 5 entries"}},
		{name: "no trade-offs", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Tradeoffs = []string{}
		})}, expectedProblems: []string{"tradeoffs must have 1 to 5 entries"}},
		{name: "blank second trade-off", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Tradeoffs = []string{"fine", " "}
		})}, expectedProblems: []string{"tradeoffs[1] must be 1 to 200 characters"}},
		{name: "trade-off with a control character", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Tradeoffs = []string{"bell \a here"}
		})}, expectedProblems: []string{"tradeoffs[0] contains a control character"}},
		{name: "spec missing", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Spec = nil
		})}, expectedProblems: []string{"spec is missing"}},
		{name: "spec with a CheckSpec problem", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.Spec = badEffectsSpec
		})}, expectedProblems: checkSpecTexts},
		{name: "many problems in section 4.5 order", reply: designCoreReply{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
			proposal.SchemaVersion = 2
			proposal.Style = designmodels.VariantStyleSimplest
			proposal.Title = ""
			proposal.Summary = "bad \x1b summary"
			proposal.Tradeoffs = []string{"1", "2", "3", "4", "5", "6"}
			proposal.Spec = nil
		})}, expectedProblems: []string{
			"schema_version must be 1", `style must be "cheapest"`, "title must be 1 to 80 characters",
			"summary contains a control character", "tradeoffs must have 1 to 5 entries", "spec is missing",
		}},
		{name: "edge with three entries", reply: designCoreReply{structuredOutput: strings.Replace(validB, `["draft","guard"]`, `["draft","guard","publish"]`, 1)},
			expectedProblems: []string{"spec: edges[1]: must have exactly 2 entries"}},
		{name: "run stopped with a valid proposal", reply: designCoreReply{structuredOutput: validB, stopReason: "max_turns"},
			expectedProblems: []string{"the run stopped: max_turns"}},
		{name: "run stopped without output", reply: designCoreReply{stopReason: "error_max_budget_usd"},
			expectedProblems: []string{"structured output is missing", "the run stopped: error_max_budget_usd"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			problems := designRepairProblemsFor(t, testCase.reply)

			if strings.Join(problems, "\n") != strings.Join(testCase.expectedProblems, "\n") {
				t.Errorf("expected problems\n%q\ngot\n%q", testCase.expectedProblems, problems)
			}
		})
	}
}

// T15 (R09, E11, E12, edge case E-20): output that cannot be decoded strictly gives one decode problem.
func TestCheckProposalReportsDecodeProblems(t *testing.T) {
	validB := designTestValidProposalJSON(t, designmodels.VariantLetterB)
	testCases := []struct {
		name             string
		structuredOutput string
		expectedDetail   string
	}{
		{name: "unknown top-level field", structuredOutput: strings.Replace(validB, "{", `{"notes":"x",`, 1), expectedDetail: `unknown field "notes"`},
		{name: "unknown field inside a node", structuredOutput: strings.Replace(validB, `"id":"draft"`, `"id":"draft","notes":"x"`, 1), expectedDetail: `unknown field "notes"`},
		{name: "not JSON", structuredOutput: "here is my proposal", expectedDetail: ""},
		{name: "a JSON array", structuredOutput: "[1,2]", expectedDetail: ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.name == "unknown field inside a node" && !strings.Contains(validB, `"id":"draft"`) {
				t.Fatalf("arrange: expected the draft node in the proposal JSON")
			}

			problems := designRepairProblemsFor(t, designCoreReply{structuredOutput: testCase.structuredOutput})

			if len(problems) != 1 {
				t.Fatalf("expected exactly one decode problem, got %q", problems)
			}
			if !strings.HasPrefix(problems[0], "structured output does not match the proposal format: ") {
				t.Errorf("expected the decode problem text, got %q", problems[0])
			}
			if !strings.Contains(problems[0], testCase.expectedDetail) {
				t.Errorf("expected the decoder detail %q in %q", testCase.expectedDetail, problems[0])
			}
		})
	}
}

// T16 (R10, E16, edge case E-27, S09 step 5): a bad first answer is repaired once in a fresh session.
func TestProposeVariantsRepairsABadProposalOnceInTheSameSession(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies["context"] = []designCoreReply{{costUSD: 1}}
	harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{{
		structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) { proposal.Title = "" }),
		sessionID:        "sess-b-attempt-1",
		costUSD:          0.25,
	}}
	harness.coreAdapter.replies["b-repair"] = []designCoreReply{{structuredOutput: designTestValidProposalJSON(t, designmodels.VariantLetterB), costUSD: 0.5}}

	variants, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	repairRequests := harness.coreAdapter.requestsWithKey("b-repair")
	if len(repairRequests) != 1 || len(harness.coreAdapter.requestsWithKey("a-repair")) != 0 {
		t.Fatalf("expected one repair for b and none for a, got %d", len(repairRequests))
	}
	repairRequest := repairRequests[0]
	if repairRequest.ResumeSessionID != "" || repairRequest.RunID != designTestRunID+"-b-repair" {
		t.Errorf("expected the repair to start fresh as %s-b-repair, got %q %q", designTestRunID, repairRequest.ResumeSessionID, repairRequest.RunID)
	}
	if !bytes.Equal(repairRequest.OutputSchemaJSON, assets.VariantProposalSchemaJSON) {
		t.Errorf("expected the repair to use the proposal schema")
	}
	expectedStart := shared.ProductLine("typescript") + "\nvariant: b · repair\nYour proposal for variant b was rejected. The problems are listed as data below, each with how to fix it, and block_settings lists the settings each block takes. Return a corrected proposal through the output schema.\n"
	_, repairAfterCard, hasRepairCard := strings.Cut(repairRequest.Prompt, "\n\n")
	if !hasRepairCard || !strings.HasPrefix(repairRequest.Prompt, "TASK: plan_design:") || !strings.HasPrefix(repairAfterCard, expectedStart) {
		t.Errorf("expected the task card then repair prompt starting with %q, got %q", expectedStart, repairRequest.Prompt)
	}
	record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterB)
	requireNoError(t, err, "FindVariantRecord")
	if record.Attempts != 2 || record.ProposalCostUSD != 0.75 {
		t.Errorf("expected attempts 2 and the cost of both forked runs (0.75), got %d and %v", record.Attempts, record.ProposalCostUSD)
	}
	if len(variants) != 2 || variants[1].Record.Attempts != 2 {
		t.Errorf("expected b with 2 attempts in the returned variants")
	}
}

// T17 (R10, R17, E17, edge cases E-28, E-31): a bad repair fails the run with exit 9 and the problems of attempt 2.
func TestProposeVariantsFailsWhenTheRepairIsAlsoBad(t *testing.T) {
	testCases := []struct {
		name             string
		repairProposal   func(proposal *designmodels.VariantProposal)
		expectedProblems []string
		expectedMessage  string
	}{
		{
			name: "two problems",
			repairProposal: func(proposal *designmodels.VariantProposal) {
				proposal.Style = designmodels.VariantStyleSimplest
				proposal.Tradeoffs = []string{"1", "2", "3", "4", "5", "6"}
			},
			expectedProblems: []string{`style must be "cheapest"`, "tradeoffs must have 1 to 5 entries"},
			expectedMessage:  `the architect gave no usable proposal for variant "b" (cheapest) after its repairs: style must be "cheapest" (and 1 more)`,
		},
		{
			name:             "one problem",
			repairProposal:   func(proposal *designmodels.VariantProposal) { proposal.Title = "" },
			expectedProblems: []string{"title must be 1 to 80 characters"},
			expectedMessage:  `the architect gave no usable proposal for variant "b" (cheapest) after its repairs: title must be 1 to 80 characters`,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{{structuredOutput: "null"}}
			harness.coreAdapter.replies["b-repair"] = []designCoreReply{{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, testCase.repairProposal)}}

			_, err := harness.newService().ProposeVariants(context.Background(), 3)

			var invalidError *designerrors.ErrVariantProposalInvalid
			if !errors.As(err, &invalidError) {
				t.Fatalf("expected ErrVariantProposalInvalid, got %v", err)
			}
			if invalidError.Letter != designmodels.VariantLetterB || invalidError.Style != designmodels.VariantStyleCheapest {
				t.Errorf("expected letter b and style cheapest, got %+v", invalidError)
			}
			if strings.Join(invalidError.Problems, "\n") != strings.Join(testCase.expectedProblems, "\n") {
				t.Errorf("expected the problems of attempt 2 %q, got %q", testCase.expectedProblems, invalidError.Problems)
			}
			if err.Error() != testCase.expectedMessage {
				t.Errorf("expected message\n%s\ngot\n%s", testCase.expectedMessage, err.Error())
			}
			assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeDependencyUnavailable, "variant_proposal_invalid")
			if !harness.fileExists(t, "variants/a/variant.json") {
				t.Errorf("expected variant a to stay saved")
			}
			if harness.fileExists(t, "variants/b/spec.yaml") || len(harness.coreAdapter.requestsWithKey("c")) != 0 {
				t.Errorf("expected nothing saved for b and no proposal for c")
			}
			if len(harness.phaseService.auditEntries) != 0 {
				t.Errorf("expected no audit entry for a failed run")
			}
			designRequireBlockedWithCode(t, harness.phaseService, "variant_proposal_invalid")
		})
	}
}

// T18 (R08, E18): a core error on the proposal run is returned unchanged, without a repair.
func TestProposeVariantsReturnsCoreErrorsWithoutRepair(t *testing.T) {
	harness := newDesignTestHarness(t)
	coreError := sharederrors.NewErrCoreUpstream("overloaded")
	harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{err: coreError}}

	_, err := harness.newService().ProposeVariants(context.Background(), 3)

	if !errors.Is(err, coreError) {
		t.Fatalf("expected the core error unchanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
	if len(harness.coreAdapter.requestsWithKey("a")) != 1 || len(harness.coreAdapter.requestsWithKey("a-repair")) != 0 {
		t.Errorf("expected one proposal request for a and no repair, got %q", harness.coreAdapter.callOrder)
	}
	designRequireBlockedWithCode(t, harness.phaseService, "core_upstream_error")
}

// T46 (R08, D04): the embedded proposal schema is draft-07, requires every VariantProposal field, and lists S05's node kinds.
func TestVariantProposalSchemaIsDraft07AndMatchesTheModel(t *testing.T) {
	var schema struct {
		Schema               string   `json:"$schema"`
		ID                   string   `json:"$id"`
		AdditionalProperties *bool    `json:"additionalProperties"`
		Required             []string `json:"required"`
		Defs                 struct {
			Node struct {
				Properties struct {
					Kind struct {
						Enum []string `json:"enum"`
					} `json:"kind"`
				} `json:"properties"`
			} `json:"node"`
		} `json:"$defs"`
	}
	if err := json.Unmarshal(assets.VariantProposalSchemaJSON, &schema); err != nil {
		t.Fatalf("expected the proposal schema to be JSON: %v", err)
	}
	proposalFields := map[string]json.RawMessage{}
	encodedProposal, err := json.Marshal(designmodels.VariantProposal{})
	requireNoError(t, err, "marshal proposal")
	requireNoError(t, json.Unmarshal(encodedProposal, &proposalFields), "unmarshal proposal")
	expectedRequired := []string{}
	for fieldName := range proposalFields {
		expectedRequired = append(expectedRequired, fieldName)
	}
	sort.Strings(expectedRequired)
	actualRequired := append([]string{}, schema.Required...)
	sort.Strings(actualRequired)

	if schema.Schema != "http://json-schema.org/draft-07/schema#" || schema.ID != "urn:forge:schema:variant-proposal:1" {
		t.Errorf("expected the draft-07 schema with id urn:forge:schema:variant-proposal:1, got %q %q", schema.Schema, schema.ID)
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Errorf("expected additionalProperties false")
	}
	if strings.Join(actualRequired, ",") != strings.Join(expectedRequired, ",") {
		t.Errorf("expected required keys %v, got %v", expectedRequired, actualRequired)
	}
	kindEnum := schema.Defs.Node.Properties.Kind.Enum
	if strings.Join(kindEnum, ",") != strings.Join(design.KnownNodeKinds, ",") {
		t.Errorf("expected the node kinds %v, got %v", design.KnownNodeKinds, kindEnum)
	}
}

// The proposal schema checks the whole spec the way spec.yaml's own schema does, so the SDK sends a wrong spec
// back to the model with the exact path of each problem while the run is still going. Only the edge pairs are
// written in draft-07 form ("items" as a list), because Claude Code's validator has no "prefixItems".
func TestVariantProposalSchemaChecksTheWholeSpecLikeTheSpecSchema(t *testing.T) {
	var proposalSchema struct {
		Defs       map[string]json.RawMessage `json:"$defs"`
		Properties struct {
			Spec struct {
				AdditionalProperties *bool                      `json:"additionalProperties"`
				Required             []string                   `json:"required"`
				Properties           map[string]json.RawMessage `json:"properties"`
			} `json:"spec"`
		} `json:"properties"`
	}
	var specSchema struct {
		Defs       map[string]json.RawMessage `json:"$defs"`
		Required   []string                   `json:"required"`
		Properties map[string]json.RawMessage `json:"properties"`
	}

	requireNoError(t, json.Unmarshal(assets.VariantProposalSchemaJSON, &proposalSchema), "unmarshal proposal schema")
	requireNoError(t, json.Unmarshal(assets.WorkflowSpecSchemaJSON, &specSchema), "unmarshal spec schema")

	// The target is the one part the architect may not write: Forge copies it from the signed intent.
	if _, found := specSchema.Properties["target"]; !found {
		t.Error("expected the spec schema to have a target")
	}
	delete(specSchema.Properties, "target")
	delete(specSchema.Defs, "productTarget")
	if len(proposalSchema.Defs) != len(specSchema.Defs) {
		t.Errorf("expected the %d definitions of the spec schema, got %d", len(specSchema.Defs), len(proposalSchema.Defs))
	}
	for definitionName, specDefinition := range specSchema.Defs {
		if compactSchemaJSON(t, proposalSchema.Defs[definitionName]) != compactSchemaJSON(t, specDefinition) {
			t.Errorf("expected $defs.%s to equal the spec schema's", definitionName)
		}
	}
	spec := proposalSchema.Properties.Spec
	if spec.AdditionalProperties == nil || *spec.AdditionalProperties {
		t.Errorf("expected spec to have additionalProperties false")
	}
	for _, requiredName := range append(append([]string{}, specSchema.Required...), "edges") {
		if !slices.Contains(spec.Required, requiredName) {
			t.Errorf("expected spec to require %q, got %v", requiredName, spec.Required)
		}
	}
	if len(spec.Properties) != len(specSchema.Properties) {
		t.Errorf("expected the %d spec properties, got %d", len(specSchema.Properties), len(spec.Properties))
	}
	for propertyName, specProperty := range specSchema.Properties {
		if propertyName == "edges" {
			continue
		}
		if compactSchemaJSON(t, spec.Properties[propertyName]) != compactSchemaJSON(t, specProperty) {
			t.Errorf("expected spec.%s to equal the spec schema's", propertyName)
		}
	}
	expectedEdges := `{"type":"array","items":{"type":"array","items":[{"$ref":"#/$defs/nodeId"},{"$ref":"#/$defs/nodeId"}],"additionalItems":false,"minItems":2,"maxItems":2}}`
	if edges := compactSchemaJSON(t, spec.Properties["edges"]); edges != expectedEdges {
		t.Errorf("expected spec.edges to be %s, got %s", expectedEdges, edges)
	}
}

// compactSchemaJSON returns a schema fragment as compact JSON, or "" when it is missing.
func compactSchemaJSON(t *testing.T, fragment json.RawMessage) string {
	t.Helper()
	if len(fragment) == 0 {
		return ""
	}
	var compacted bytes.Buffer
	requireNoError(t, json.Compact(&compacted, fragment), "compact schema fragment")
	return compacted.String()
}

// T57 (§4.5, edge case E-21): text exactly at the rune limits, multi-byte or padded with spaces, is accepted without a repair.
func TestProposeVariantsAcceptsTextAtTheRuneLimits(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{{structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
		proposal.Title = "  " + strings.Repeat("界", 80) + "  "
		proposal.Summary = strings.Repeat("🙂", 600)
		proposal.Tradeoffs = []string{
			strings.Repeat("é", 200), strings.Repeat("ü", 200), strings.Repeat("ß", 200), strings.Repeat("ø", 200), strings.Repeat("å", 200),
		}
	})}}

	_, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	if len(harness.coreAdapter.requestsWithKey("b-repair")) != 0 {
		t.Errorf("expected no repair for text at the limits")
	}
	record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterB)
	requireNoError(t, err, "FindVariantRecord")
	if record.Attempts != 1 || len(record.Tradeoffs) != 5 {
		t.Errorf("expected one attempt and five trade-offs, got %d and %d", record.Attempts, len(record.Tradeoffs))
	}
}

// S05-060: a title or trade-off over its limit is cut at a sentence end in Go, the full text stays in the variant
// file and no second model call is made.
func TestLongTitleAndTradeoffsAreShortenedWithoutASecondModelCall(t *testing.T) {
	harness := newDesignTestHarness(t)
	longTitle := strings.Repeat("A short title sentence here. ", 5)
	longTradeoff := strings.Repeat("This trade-off is explained in a sentence. ", 8)
	harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{
		structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterA, func(proposal *designmodels.VariantProposal) {
			proposal.Title = longTitle
			proposal.Tradeoffs = []string{longTradeoff, "short trade-off"}
		}),
	}}

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.coreAdapter.requestsWithKey("a-repair")) != 0 {
		t.Errorf("long title or trade-offs must not cause another model call, got %d", len(harness.coreAdapter.requestsWithKey("a-repair")))
	}
	record, err := harness.variantRepository().FindVariantRecord(designmodels.VariantLetterA)
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(record.Title)) > 80 || !strings.HasSuffix(record.Title, ".") || record.Title == longTitle {
		t.Errorf("expected title cut at a sentence end within 80 runes, got %q (%d runes)", record.Title, len([]rune(record.Title)))
	}
	if record.TitleFull != longTitle {
		t.Errorf("expected the full title kept in the variant file, got %q", record.TitleFull)
	}
	if len(record.Tradeoffs) != 2 || len([]rune(record.Tradeoffs[0])) > 200 || !strings.HasSuffix(record.Tradeoffs[0], ".") || record.Tradeoffs[0] == longTradeoff {
		t.Errorf("expected the first trade-off cut at a sentence end within 200 runes, got %q", record.Tradeoffs)
	}
	if record.Tradeoffs[1] != "short trade-off" {
		t.Errorf("expected a short trade-off unchanged, got %q", record.Tradeoffs[1])
	}
	if len(record.TradeoffsFull) != 2 || record.TradeoffsFull[0] != longTradeoff {
		t.Errorf("expected the full trade-offs kept in the variant file, got %q", record.TradeoffsFull)
	}
	rawFile, err := harness.memoryStore.ReadFile("variants/a/variant.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawFile), longTitle) || !strings.Contains(string(rawFile), longTradeoff) {
		t.Errorf("expected the variant file to keep the full title and trade-off text")
	}
}
