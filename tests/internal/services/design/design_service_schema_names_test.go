package design_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
)

// designDigestRenameLine is the line the user reads when the design arrived with the schema name "digest".
const designDigestRenameLine = "Schema names corrected: digest is now Digest."

// designProposalWithSchemaName is the valid proposal of a letter with its schema called by another name everywhere.
func designProposalWithSchemaName(t *testing.T, letter string, schemaName string) string {
	t.Helper()

	return strings.ReplaceAll(designTestValidProposalJSON(t, letter), `"DraftPost"`, `"`+schemaName+`"`)
}

// designRequireDigestEverywhere fails unless the saved spec of variant b uses Digest, and no longer digest, in the
// schema list and in the node.
func designRequireDigestEverywhere(t *testing.T, harness *designTestHarness, variant designmodels.DesignVariant) {
	t.Helper()

	savedSpec, err := designrepositories.NewSpecRepository(harness.memoryStore).FindSpec(variant.Record.SpecPath)
	requireNoError(t, err, "FindSpec")
	for _, spec := range []*designmodels.WorkflowSpec{savedSpec, variant.Spec} {
		_, hasDigest := spec.Schemas["Digest"]
		_, hasOldName := spec.Schemas["digest"]
		if !hasDigest || hasOldName {
			t.Errorf("expected the schema Digest and no digest, got Digest %v, digest %v", hasDigest, hasOldName)
		}
		if spec.Nodes[1].Out.Schema != "Digest" {
			t.Errorf("expected the node to use Digest, got %q", spec.Nodes[1].Out.Schema)
		}
	}
	if savedHash := harness.specHashAt(t, variant.Record.SpecPath); savedHash != variant.Record.SpecHash {
		t.Errorf("expected the variant record to hold the hash of the corrected spec, got %q and %q", variant.Record.SpecHash, savedHash)
	}
}

// 012 slice 8: a design that arrives with the schema name "digest" is corrected before lint and before it is saved,
// without another model call, and the user is told in the variant and in the pick question.
func TestRunDesignCorrectsSchemaNamesWithoutAnotherModelCall(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies[designmodels.VariantLetterB] = []designCoreReply{
		{structuredOutput: designProposalWithSchemaName(t, designmodels.VariantLetterB, "digest")},
	}
	prompter := &designScriptedPrompter{answer: designmodels.VariantLetterB}

	outcome, err := harness.newService().RunDesign(context.Background(), 2, prompter)

	requireNoError(t, err, "RunDesign")
	if len(harness.coreAdapter.requestsWithKey("b")) != 1 || len(harness.coreAdapter.requestsWithKey("b-repair")) != 0 {
		t.Errorf("expected one model call for b and no repair, got %d requests in all", len(harness.coreAdapter.requests))
	}
	designRequireDigestEverywhere(t, harness, outcome.Variants[1])
	if outcome.Variants[0].SchemaNote != "" || outcome.Variants[1].SchemaNote != designDigestRenameLine {
		t.Errorf("expected only variant b to carry the line, got %q and %q", outcome.Variants[0].SchemaNote, outcome.Variants[1].SchemaNote)
	}
	if description := prompter.questions[0].Options[1].Description; strings.Contains(description, designDigestRenameLine) {
		t.Errorf("expected the pick question not to repeat the line, which the table shows once, got %q", description)
	}
}

// 012 slice 8: two names that would become equal are a problem the repair prompt lists; nothing is renamed by guess.
func TestProposalWithClashingSchemaNamesGoesToTheRepair(t *testing.T) {
	clashingProposal := designMutatedProposalJSON(t, designmodels.VariantLetterB, func(proposal *designmodels.VariantProposal) {
		proposal.Spec.Schemas["draft_post"] = proposal.Spec.Schemas["DraftPost"]
	})

	problems := designRepairProblemsFor(t, designCoreReply{structuredOutput: clashingProposal})

	if len(problems) != 1 || !strings.HasPrefix(problems[0], "spec: schemas.draft_post: ") || !strings.Contains(problems[0], "DraftPost") {
		t.Errorf("expected one problem about the two schema names, got %q", problems)
	}
}

// 012 slice 8: the answer of the lint repair is corrected like a first proposal.
func TestLintRepairAnswerGetsItsSchemaNamesCorrected(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies["b-repair"] = []designCoreReply{
		{structuredOutput: designProposalWithSchemaName(t, designmodels.VariantLetterB, "digest")},
	}
	harness.lintService.errorCountByPath["variants/b/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true

	variants, err := harness.newService().ProposeVariants(context.Background(), 2)

	requireNoError(t, err, "ProposeVariants")
	designRequireDigestEverywhere(t, harness, variants[1])
	if variants[1].SchemaNote != designDigestRenameLine {
		t.Errorf("expected the line for the corrected names, got %q", variants[1].SchemaNote)
	}
}
