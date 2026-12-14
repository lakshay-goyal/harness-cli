package designmappers_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	designmappers "harness_cli/internal/mappers/designmappers"

	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// T23 (R20, R24, E13): the DTO replaces control characters, shows blank effects as "none" and never has null lists.
func TestToSpecDTOReplacesControlCharacters(t *testing.T) {
	description := designmodels.SpecDescription{
		Spec: &designmodels.WorkflowSpec{
			Version: 1,
			ID:      "demo\x1b[31m",
			Intent:  "line one\nline two",
			Trigger: designmodels.SpecTrigger{Type: "schedule", Cron: "0 9 * * *", Timezone: "Europe/London"},
			Nodes: []designmodels.SpecNode{
				{ID: "fetch", Kind: "action", Effects: "read", Uses: "mcp:\x1bx/read\x7f"},
				{ID: "shape", Kind: "transform"},
			},
		},
		Path:        "spec.yaml",
		Location:    "memory:///spec.yaml",
		ContentHash: strings.Repeat("a", 64),
	}

	specDTO := designmappers.ToSpecDTO(description)

	if specDTO.ID != "demo?[31m" || specDTO.Intent != "line one?line two" {
		t.Errorf("expected control characters replaced with ?, got id %q and intent %q", specDTO.ID, specDTO.Intent)
	}
	expectedNodes := []designdtos.SpecNodeDTO{
		{ID: "fetch", Kind: "action", Effects: "read", Uses: "mcp:?x/read?"},
		{ID: "shape", Kind: "transform", Effects: "none", Uses: ""},
	}
	if !reflect.DeepEqual(specDTO.Nodes, expectedNodes) {
		t.Errorf("expected nodes %+v, got %+v", expectedNodes, specDTO.Nodes)
	}
	if specDTO.Location != "memory:///spec.yaml" || specDTO.Path != "spec.yaml" || specDTO.ContentHash != description.ContentHash {
		t.Errorf("unexpected location, path or hash: %+v", specDTO)
	}
	if specDTO.Version != 1 || specDTO.TriggerType != "schedule" || specDTO.TriggerCron != "0 9 * * *" || specDTO.TriggerTimezone != "Europe/London" {
		t.Errorf("unexpected version or trigger: %+v", specDTO)
	}
	assertSpecDTOJSONHasNoNullLists(t, specDTO)
}

// assertSpecDTOJSONHasNoNullLists checks that nil lists print as [] and that the JSON keys are the §4.7 ones.
func assertSpecDTOJSONHasNoNullLists(t *testing.T, specDTO designdtos.SpecDTO) {
	t.Helper()

	encoded, err := json.Marshal(specDTO)
	if err != nil {
		t.Fatalf("could not encode the DTO: %v", err)
	}
	encodedText := string(encoded)
	for _, expectedPart := range []string{`"edges":[]`, `"secrets":[]`, `"trigger_tz":"Europe/London"`, `"content_hash":"`, `"effects":"none"`} {
		if !strings.Contains(encodedText, expectedPart) {
			t.Errorf("expected %s in %s", expectedPart, encodedText)
		}
	}
	if strings.Contains(encodedText, "null") {
		t.Errorf("expected no null in %s", encodedText)
	}
}

// T23 (R20): a spec with no nodes still prints an empty node list.
func TestToSpecDTOWithNoNodesHasAnEmptyNodeList(t *testing.T) {
	description := designmodels.SpecDescription{Spec: &designmodels.WorkflowSpec{Trigger: designmodels.SpecTrigger{Type: "manual"}}}

	specDTO := designmappers.ToSpecDTO(description)

	if specDTO.Nodes == nil || len(specDTO.Nodes) != 0 {
		t.Errorf("expected an empty, non-nil node list, got %#v", specDTO.Nodes)
	}
}

// T23 (R24, E33): problem DTOs replace control characters and an empty list is never nil.
func TestToSpecValidationProblemDTOsReplacesControlCharacters(t *testing.T) {
	problems := []designmodels.SpecValidationProblem{
		{Path: "schemas.Bad\x1bName", Message: "schema and property names must be ASCII identifiers"},
		{Path: "edges[0][1]", Message: "edge names unknown node \"gh\x1bost\""},
	}

	problemDTOs := designmappers.ToSpecValidationProblemDTOs(problems)
	emptyDTOs := designmappers.ToSpecValidationProblemDTOs(nil)

	expectedDTOs := []designdtos.SpecValidationProblemDTO{
		{Path: "schemas.Bad?Name", Message: "schema and property names must be ASCII identifiers"},
		{Path: "edges[0][1]", Message: "edge names unknown node \"gh?ost\""},
	}
	if !reflect.DeepEqual(problemDTOs, expectedDTOs) {
		t.Errorf("expected %+v, got %+v", expectedDTOs, problemDTOs)
	}
	if emptyDTOs == nil || len(emptyDTOs) != 0 {
		t.Errorf("expected an empty, non-nil list, got %#v", emptyDTOs)
	}
}

// Review F02 (R21, R24): the check DTO keeps the path and hash and cleans every problem line; the list is never nil.
func TestToSpecCheckDTOCopiesThePathHashAndProblems(t *testing.T) {
	specCheck := designmodels.SpecCheck{
		Path:        "variants/a/spec.yaml",
		Problems:    []designmodels.SpecValidationProblem{{Path: "schemas.Bad\x1bName", Message: "schema and property names must be ASCII identifiers"}},
		ContentHash: strings.Repeat("b", 64),
	}

	checkDTO := designmappers.ToSpecCheckDTO(specCheck)
	emptyCheckDTO := designmappers.ToSpecCheckDTO(designmodels.SpecCheck{})

	expectedProblems := []designdtos.SpecValidationProblemDTO{{Path: "schemas.Bad?Name", Message: "schema and property names must be ASCII identifiers"}}
	if checkDTO.Path != "variants/a/spec.yaml" || checkDTO.ContentHash != strings.Repeat("b", 64) {
		t.Errorf("expected the path and hash copied, got %+v", checkDTO)
	}
	if !reflect.DeepEqual(checkDTO.Problems, expectedProblems) {
		t.Errorf("expected %+v, got %+v", expectedProblems, checkDTO.Problems)
	}
	if emptyCheckDTO.Problems == nil {
		t.Error("expected an empty, non-nil problem list")
	}
}
