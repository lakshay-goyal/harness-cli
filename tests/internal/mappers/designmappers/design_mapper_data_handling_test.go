package designmappers_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	designmappers "harness_cli/internal/mappers/designmappers"

	"harness_cli/internal/models/designmodels"
)

// dataHandlingMapperTestHash is a 64-hex spec hash used by these tests.
const dataHandlingMapperTestHash = "3f1c0d4e9a1b5c6d7e8f90a1b2c3d4e5f60718293a4b5c6d7e8f9012a3b4c5d6"

// dataHandlingMapperSummary is the §4.1 example: a model provider flow and an external write.
func dataHandlingMapperSummary() designmodels.DataHandlingSummary {
	return designmodels.DataHandlingSummary{
		Flows: []designmodels.DataFlow{
			{NodeID: "draft", NodeKind: "llm", Category: designmodels.DataDestinationModelProvider, Reason: "it is an llm node", Model: "claude-sonnet-4-5",
				Fields: []string{"research.out.claims"}, Hosts: []string{"api.anthropic.com"}, Declared: true},
			{NodeID: "post", NodeKind: "action", Category: designmodels.DataDestinationTarget, Reason: "it makes an external write", Uses: "x-api",
				Fields: []string{"draft.out.text"}, Hosts: []string{"api.x.com"}, Declared: true},
		},
		UndeclaredNodeIDs: []string{},
		Hosts:             []string{"api.anthropic.com", "api.x.com"},
	}
}

// dataHandlingMapperRecord is a record of variant b with the example summary.
func dataHandlingMapperRecord() designmodels.DataHandlingRecord {
	return designmodels.DataHandlingRecord{
		SchemaVersion: designmodels.CurrentDataHandlingSchemaVersion, Variant: "b", Style: "balanced",
		SpecHash: dataHandlingMapperTestHash, RecordedAt: time.Date(2026, 12, 9, 9, 0, 0, 0, time.UTC),
		Summary: dataHandlingMapperSummary(),
	}
}

// T29 (R20, E06, E15): control characters become "?", category texts and headlines are exact.
func TestToDataHandlingDTOReplacesControlCharactersAndBuildsTheHeadline(t *testing.T) {
	summary := dataHandlingMapperSummary()

	dto := designmappers.ToDataHandlingDTO("b", "balanced", summary)

	if dto.Variant != "b" || dto.Style != "balanced" || dto.StaysLocal || dto.Headline != "2 nodes send data out" || dto.SpecHash != "" || dto.RecordedAt != "" {
		t.Errorf("unexpected header %+v", dto)
	}
	if dto.Flows[0].CategoryText != "model provider" || dto.Flows[1].CategoryText != "target via x-api" {
		t.Errorf("unexpected category texts %q and %q", dto.Flows[0].CategoryText, dto.Flows[1].CategoryText)
	}

	headlines := []struct {
		name     string
		summary  designmodels.DataHandlingSummary
		expected string
	}{
		{"local", designmodels.DataHandlingSummary{StaysLocal: true, Flows: []designmodels.DataFlow{}, UndeclaredNodeIDs: []string{}, Hosts: []string{}}, "no data leaves this machine"},
		{"one node", designmodels.DataHandlingSummary{Flows: summary.Flows[:1], UndeclaredNodeIDs: []string{}, Hosts: []string{}}, "1 node sends data out"},
		{"two nodes", summary, "2 nodes send data out"},
		{"undeclared", designmodels.DataHandlingSummary{Flows: []designmodels.DataFlow{{NodeID: "notify", NodeKind: "action", Category: designmodels.DataDestinationConnector, Uses: "mailer"}},
			UndeclaredNodeIDs: []string{"notify", "send"}, Hosts: []string{}}, "1 node sends data out · UNDECLARED: notify, send"},
	}
	for _, headline := range headlines {
		if actual := designmappers.ToDataHandlingDTO("b", "balanced", headline.summary).Headline; actual != headline.expected {
			t.Errorf("%s: expected headline %q, got %q", headline.name, headline.expected, actual)
		}
	}

	connectorDTO := designmappers.ToDataHandlingDTO("c", "autonomous", designmodels.DataHandlingSummary{
		Flows:             []designmodels.DataFlow{{NodeID: "n", NodeKind: "action", Category: designmodels.DataDestinationConnector, Uses: "mailer"}, {NodeID: "m", NodeKind: "transform", Category: designmodels.DataDestinationDeclared, Hosts: []string{"a.example.com"}, Declared: true}, {NodeID: "o", NodeKind: "action", Category: designmodels.DataDestinationTarget}},
		UndeclaredNodeIDs: []string{"n"},
	})
	if connectorDTO.Flows[0].CategoryText != "connector mailer" || connectorDTO.Flows[1].CategoryText != "declared" || connectorDTO.Flows[2].CategoryText != "target" {
		t.Errorf("unexpected category texts %+v", connectorDTO.Flows)
	}
	if connectorDTO.Flows[0].Hosts == nil || connectorDTO.Flows[0].Fields == nil || connectorDTO.UndeclaredNodeIDs == nil {
		t.Errorf("expected non-nil slices in the DTO")
	}

	dirtySummary := designmodels.DataHandlingSummary{
		Flows: []designmodels.DataFlow{{NodeID: "se\x1b[31mnd\n", NodeKind: "llm", Category: designmodels.DataDestinationModelProvider,
			Fields: []string{"a\nb.out.x"}, Hosts: []string{"a\x1bb.com"}, Declared: true}},
		UndeclaredNodeIDs: []string{"no\u0085tify"},
		Hosts:             []string{"a\x1bb.com"},
	}
	dirtyDTO := designmappers.ToDataHandlingDTO("b", "balanced", dirtySummary)
	encoded, err := json.Marshal(dirtyDTO)
	if err != nil {
		t.Fatalf("could not marshal: %v", err)
	}
	if dirtyDTO.Flows[0].NodeID != "se?[31mnd?" || dirtyDTO.Flows[0].Fields[0] != "a?b.out.x" || dirtyDTO.Flows[0].Hosts[0] != "a?b.com" || dirtyDTO.UndeclaredNodeIDs[0] != "no?tify" {
		t.Errorf("expected control characters replaced, got %+v", dirtyDTO)
	}
	if strings.Contains(string(encoded), `\u001b`) || strings.Contains(dirtyDTO.Headline, "\u0085") || strings.Contains(dirtyDTO.Headline, "\x1b") {
		t.Errorf("expected no escape characters in the JSON or the headline: %s / %q", encoded, dirtyDTO.Headline)
	}
	if dirtySummary.Flows[0].NodeID != "se\x1b[31mnd\n" {
		t.Errorf("expected the model to stay unchanged")
	}
}

// T30 (R21): the S38 JSON fields stay the same, data_handling is added, recorded_path only when picked.
func TestToDisclosedDesignResultDTOKeepsTheS38FieldsAndAddsDataHandling(t *testing.T) {
	outcome := designmodels.DesignOutcome{
		DesignRunID: "run-1", Recommended: "b",
		Variants: []designmodels.DesignVariant{{Record: designmodels.VariantRecord{Letter: "b", Style: "balanced"}, Spec: &designmodels.WorkflowSpec{}}},
	}
	disclosed := designmodels.DisclosedDesignOutcome{
		DesignOutcome: outcome,
		DataHandling:  []designmodels.VariantDataHandling{{Letter: "b", Style: "balanced", Summary: dataHandlingMapperSummary()}},
	}

	notPicked := designmappers.ToDisclosedDesignResultDTO(disclosed)
	disclosed.DesignOutcome.Picked = "b"
	picked := designmappers.ToDisclosedDesignResultDTO(disclosed)

	if !reflect.DeepEqual(notPicked.DesignResultDTO, designmappers.ToDesignResultDTO(outcome)) {
		t.Errorf("expected the embedded S38 DTO unchanged, got %+v", notPicked.DesignResultDTO)
	}
	if notPicked.RecordedPath != "" || picked.RecordedPath != ".forge/data_handling.json" {
		t.Errorf("expected recorded_path only when picked, got %q and %q", notPicked.RecordedPath, picked.RecordedPath)
	}
	if len(picked.DataHandling) != 1 || picked.DataHandling[0].Variant != "b" {
		t.Errorf("unexpected data handling %+v", picked.DataHandling)
	}
	encoded, marshalError := json.Marshal(picked)
	if marshalError != nil {
		t.Fatalf("could not encode: %v", marshalError)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("could not decode: %v", err)
	}
	for _, key := range []string{"design_run_id", "variants", "recommended", "picked", "spec_path", "data_handling", "recorded_path"} {
		if _, found := decoded[key]; !found {
			t.Errorf("expected top-level key %q in %s", key, encoded)
		}
	}
	emptyDTO := designmappers.ToDisclosedDesignResultDTO(designmodels.DisclosedDesignOutcome{})
	if emptyDTO.DataHandling == nil {
		t.Errorf("expected data_handling to be [] and not null")
	}
}

// T31 (R22, R23): the pick and record DTOs carry the full hash and an RFC 3339 UTC time.
func TestToDisclosedPickResultDTOAndRecordDTOCarryHashAndTime(t *testing.T) {
	record := dataHandlingMapperRecord()

	recordDTO := designmappers.ToDataHandlingRecordDTO(record)
	pickDTO := designmappers.ToDisclosedPickResultDTO(record)

	if recordDTO.SpecHash != dataHandlingMapperTestHash || recordDTO.RecordedAt != "2026-12-09T09:00:00Z" || recordDTO.Variant != "b" || recordDTO.Style != "balanced" {
		t.Errorf("unexpected record DTO %+v", recordDTO)
	}
	if pickDTO.PickResultDTO != designmappers.ToPickResultDTO("b") || pickDTO.RecordedPath != ".forge/data_handling.json" {
		t.Errorf("unexpected pick DTO %+v", pickDTO)
	}
	if !reflect.DeepEqual(pickDTO.DataHandling, recordDTO) {
		t.Errorf("expected the pick DTO to hold the record DTO, got %+v", pickDTO.DataHandling)
	}
}

// T58 (E39): a record time in another zone is printed as the same instant in UTC with a Z.
func TestToDataHandlingRecordDTOPrintsTheTimeInUTC(t *testing.T) {
	record := dataHandlingMapperRecord()
	record.RecordedAt = time.Date(2026, 12, 9, 14, 30, 0, 0, time.FixedZone("test-plus-0530", 5*60*60+30*60))

	recordDTO := designmappers.ToDataHandlingRecordDTO(record)

	if recordDTO.RecordedAt != "2026-12-09T09:00:00Z" {
		t.Errorf("expected 2026-12-09T09:00:00Z, got %q", recordDTO.RecordedAt)
	}
}
