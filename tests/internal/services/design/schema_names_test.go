package design_test

import (
	"reflect"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// These tests are slice 8 of feature 012 (schema names). They are red until design.NormalizeSchemaNames and
// design.DescribeSchemaRenames exist. The function is pure Go, so no test here can make a model call.

// schemaNamesSpec has the schema `digest` used by three steps and `news_item` used by one.
func schemaNamesSpec(digestName string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "news-digest",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			digestName:  {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
			"news_item": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{"title": {Type: "string"}}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "collect", Kind: designmodels.NodeKindTransform, Out: designmodels.NodeOutput{Schema: "news_item"}},
			{ID: "first_draft", Kind: designmodels.NodeKindLLM, Out: designmodels.NodeOutput{Schema: digestName}},
			{ID: "second_draft", Kind: designmodels.NodeKindLLM, Out: designmodels.NodeOutput{Schema: digestName}},
			{ID: "final_draft", Kind: designmodels.NodeKindLLM, Out: designmodels.NodeOutput{Schema: digestName}},
		},
	}
}

// schemaNamesHash is the real content hash of the spec.
func schemaNamesHash(t *testing.T, spec *designmodels.WorkflowSpec) string {
	t.Helper()

	specService := design.NewSpecService(designrepositories.NewSpecRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger())
	hash, err := specService.SpecHash(spec)
	if err != nil {
		t.Fatalf("cannot hash the spec: %v", err)
	}
	return hash
}

// T5: `digest` used by three steps becomes `Digest` in the map key and every Out.Schema, in one step.
func TestNormalizeSchemaNamesRenamesTheKeyAndEveryUse(t *testing.T) {
	spec := schemaNamesSpec("digest")

	corrected, renames, problems := design.NormalizeSchemaNames(spec)

	if len(problems) != 0 {
		t.Fatalf("expected no problems, got %+v", problems)
	}
	if !reflect.DeepEqual(renames, map[string]string{"digest": "Digest", "news_item": "NewsItem"}) {
		t.Errorf("unexpected renames: %v", renames)
	}
	if _, found := corrected.Schemas["Digest"]; !found {
		t.Errorf("expected the key Digest, got %v", corrected.Schemas)
	}
	if _, found := corrected.Schemas["digest"]; found {
		t.Errorf("the old key digest must be gone")
	}
	if _, found := corrected.Schemas["NewsItem"]; !found || len(corrected.Schemas) != 2 {
		t.Errorf("expected the keys Digest and NewsItem, got %v", corrected.Schemas)
	}
	wanted := []string{"NewsItem", "Digest", "Digest", "Digest"}
	for index, node := range corrected.Nodes {
		if node.Out.Schema != wanted[index] {
			t.Errorf("node %s: expected schema %s, got %s", node.ID, wanted[index], node.Out.Schema)
		}
	}
}

// T5: the input spec is never changed; the function returns a corrected copy.
func TestNormalizeSchemaNamesDoesNotChangeItsInput(t *testing.T) {
	spec := schemaNamesSpec("digest")

	design.NormalizeSchemaNames(spec)

	if !reflect.DeepEqual(spec, schemaNamesSpec("digest")) {
		t.Errorf("the input spec was changed")
	}
}

// T5: `digest` together with `Digest` is reported, and nothing changes.
func TestNormalizeSchemaNamesReportsTwoNamesThatWouldBecomeEqual(t *testing.T) {
	spec := schemaNamesSpec("digest")
	spec.Schemas["Digest"] = designmodels.JSONSchemaSubset{Type: "object"}
	before := schemaNamesHash(t, spec)

	corrected, renames, problems := design.NormalizeSchemaNames(spec)

	if len(problems) != 1 || problems[0].Path == "" || problems[0].Message == "" {
		t.Fatalf("expected one problem with a path and a message, got %+v", problems)
	}
	if len(renames) != 0 {
		t.Errorf("expected no renames, got %v", renames)
	}
	if schemaNamesHash(t, corrected) != before || !reflect.DeepEqual(corrected, spec) {
		t.Errorf("nothing may change when two names would become equal")
	}
}

// T5: names that are already correct give the same spec, the same bytes and the same hash.
func TestNormalizeSchemaNamesLeavesCorrectNamesUntouched(t *testing.T) {
	spec := schemaNamesSpec("Digest")
	spec.Schemas["NewsItem"] = spec.Schemas["news_item"]
	delete(spec.Schemas, "news_item")
	spec.Nodes[0].Out.Schema = "NewsItem"
	before := schemaNamesHash(t, spec)

	corrected, renames, problems := design.NormalizeSchemaNames(spec)

	if len(problems) != 0 || len(renames) != 0 {
		t.Fatalf("expected nothing to report, got %v and %+v", renames, problems)
	}
	if !reflect.DeepEqual(corrected, spec) || schemaNamesHash(t, corrected) != before {
		t.Errorf("a spec with correct names must keep its bytes and its hash")
	}
}

// T5: a spec with no schemas is returned as it is.
func TestNormalizeSchemaNamesAcceptsASpecWithoutSchemas(t *testing.T) {
	spec := &designmodels.WorkflowSpec{Version: 1, ID: "empty"}

	corrected, renames, problems := design.NormalizeSchemaNames(spec)

	if len(renames) != 0 || len(problems) != 0 || !reflect.DeepEqual(corrected, spec) {
		t.Errorf("expected the spec back unchanged, got %+v %v %+v", corrected, renames, problems)
	}
}

// T5: the one shown line says which names changed, in name order.
func TestDescribeSchemaRenamesGivesOneLine(t *testing.T) {
	single := design.DescribeSchemaRenames(map[string]string{"digest": "Digest"})
	two := design.DescribeSchemaRenames(map[string]string{"news_item": "NewsItem", "digest": "Digest"})
	none := design.DescribeSchemaRenames(map[string]string{})

	if single != "Schema names corrected: digest is now Digest." {
		t.Errorf("unexpected line %q", single)
	}
	if two != "Schema names corrected: digest is now Digest, news_item is now NewsItem." {
		t.Errorf("unexpected line %q", two)
	}
	if none != "" {
		t.Errorf("expected no line when nothing changed, got %q", none)
	}
}

// 012 slice 8, round 2: the generated TypeScript uses the type Record itself, so the correction picks another name.
func TestNormalizeSchemaNamesAvoidsNamesOfTheGeneratedCode(t *testing.T) {
	for _, reservedName := range []string{"record", "Record"} {
		corrected, renames, problems := design.NormalizeSchemaNames(schemaNamesSpec(reservedName))

		if len(problems) != 0 || renames[reservedName] != "RecordData" {
			t.Errorf("%s: expected the new name RecordData, got %v and %+v", reservedName, renames, problems)
		}
		if _, found := corrected.Schemas["RecordData"]; !found || corrected.Nodes[1].Out.Schema != "RecordData" {
			t.Errorf("%s: expected RecordData in the list and in the node, got %+v", reservedName, corrected.Schemas)
		}
	}
}
