package sharedrepositories_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// T1: an old .forge folder loads through every moved repository, old and new paths both read, and the next write
// uses only the new layout (S08-032, S08-073, S08-085).
func TestOldForgeLoadsAndNextWritesUseNewLayout(t *testing.T) {
	store := storage.NewMemoryFileStore()
	const runID = "run-new"
	writeTestJSON := func(relativePath string, value any) {
		t.Helper()
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			t.Fatalf("marshal %s: %v", relativePath, err)
		}
		if err := store.WriteFile(relativePath, data); err != nil {
			t.Fatalf("seed %s: %v", relativePath, err)
		}
	}

	// Old event log, research files and brief.
	oldEventLine := `{"at":"2026-11-28T09:00:00Z","run_id":"run-old","type":"assistant_text","data":{"text":"old"},"schema_version":2,"seq":5,"phase":"intake","elapsed_ms":0}` + "\n"
	if err := store.WriteFile("events.jsonl", []byte(oldEventLine)); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("research/claims.jsonl", []byte(`{"id":"C1"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	writeTestJSON("research/reference.json", researchmodels.ReferenceWorkflow{SchemaVersion: 1, Steps: []researchmodels.ReferenceStep{}})
	writeTestJSON("research/gaps.json", researchmodels.GapList{SchemaVersion: 1, Gaps: []researchmodels.Gap{}})
	if err := store.WriteFile("research/brief.md", []byte("# old brief\n")); err != nil {
		t.Fatal(err)
	}

	// Old design variant files, data handling and traceability.
	record := designmodels.VariantRecord{
		SchemaVersion: 1, Letter: "b", Style: "cheapest", Title: "t", Summary: "s", Tradeoffs: []string{},
		DesignRunID: "run-old", SessionID: "sess-old", SpecPath: "variants/b/spec.yaml", SpecHash: "hash",
		Attempts: 1, CreatedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
	}
	writeTestJSON("variants/b/variant.json", record)
	writeTestJSON("data_handling.json", designmodels.DataHandlingRecord{
		SchemaVersion: 1, Variant: "b", Style: "cheapest", SpecHash: "hash", RecordedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
		Summary: designmodels.DataHandlingSummary{Flows: []designmodels.DataFlow{}, UndeclaredNodeIDs: []string{}, Hosts: []string{}},
	})
	writeTestJSON("traceability.json", designmodels.TraceabilityMatrix{SchemaVersion: 1, Criteria: []designmodels.TracedCriterion{}})
	oldSpec := []byte("version: 1\nid: old\nintent: old\ntrigger:\n  type: manual\nnodes: []\n")
	if err := store.WriteFile("variants/b/spec.yaml", oldSpec); err != nil {
		t.Fatal(err)
	}

	// Old page cache and facet progress.
	digest := sha256.Sum256([]byte("https://example.com/page"))
	oldPagePath := "research/pages/" + hex.EncodeToString(digest[:]) + ".txt"
	if err := store.WriteFile(oldPagePath, []byte("old page")); err != nil {
		t.Fatal(err)
	}
	progress := researchmodels.FacetProgress{SchemaVersion: 1, IntentHash: "hash", CreatedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), Facets: []researchmodels.FacetRecord{}}
	writeTestJSON("research/facets.json", progress)

	// Old state schema version 2 loads and the next save writes the current state.json.
	oldState := []byte(`{"schema_version":2,"name":"demo","goal":"g","phase":"intake","phases":{"intake":{"status":"running","attempts":1}},"gates":[],"build_cost_usd":0,"created_at":"2026-11-28T09:00:00Z","updated_at":"2026-11-28T09:00:00Z"}`)
	if err := store.WriteFile("state.json", oldState); err != nil {
		t.Fatal(err)
	}

	// Read every old file through the new repositories.
	eventRepository := sharedrepositories.NewEventRepository(store)
	events, err := eventRepository.ListEvents()
	if err != nil || len(events) != 1 || string(events[0].Data) != `{"text":"old"}` {
		t.Fatalf("old event log = %+v (%v), want the old event", events, err)
	}
	researchRepository := researchrepositories.NewResearchRepository(store, runID)
	claims, err := researchRepository.FindClaims()
	if err != nil || len(claims) != 1 || claims[0].ID != "C1" {
		t.Fatalf("old claims = %+v (%v)", claims, err)
	}
	reference, err := researchRepository.FindReference()
	if err != nil || reference == nil {
		t.Fatalf("old reference = %+v (%v)", reference, err)
	}
	gaps, err := researchRepository.FindGaps()
	if err != nil || gaps == nil {
		t.Fatalf("old gaps = %+v (%v)", gaps, err)
	}
	variantRepository := designrepositories.NewVariantRepository(store, runID)
	foundRecord, err := variantRepository.FindVariantRecord("b")
	if err != nil || foundRecord.Letter != "b" {
		t.Fatalf("old variant = %+v (%v)", foundRecord, err)
	}
	specRepository := designrepositories.NewSpecRepository(store, runID)
	oldLoadedSpec, err := specRepository.FindSpec("variants/b/spec.yaml")
	if err != nil || oldLoadedSpec.ID != "old" {
		t.Fatalf("old variant spec = %+v (%v)", oldLoadedSpec, err)
	}
	dataHandlingRepository := designrepositories.NewDataHandlingRepository(store, runID)
	if _, err := dataHandlingRepository.FindDataHandling(); err != nil {
		t.Fatalf("old data handling: %v", err)
	}
	traceabilityRepository := designrepositories.NewTraceabilityRepository(store, runID)
	if _, err := traceabilityRepository.FindMatrix(); err != nil {
		t.Fatalf("old traceability: %v", err)
	}
	pageCache := researchrepositories.NewPageCacheRepository(store)
	if text, err := pageCache.FindPageText("https://example.com/page"); err != nil || text != "old page" {
		t.Fatalf("old page cache = %q (%v)", text, err)
	}
	facetRepository := researchrepositories.NewFacetProgressRepository(store, runID)
	if _, err := facetRepository.FindFacetProgress(); err != nil {
		t.Fatalf("old facet progress: %v", err)
	}
	projectRepository := sharedrepositories.NewProjectRepository(store)
	state, err := projectRepository.FindProjectState()
	if err != nil || state.SchemaVersion != sharedmodels.CurrentProjectStateSchemaVersion || state.Phases[sharedmodels.PhaseIntake].Status != sharedmodels.PhaseStatusRunning {
		t.Fatalf("old state = %+v (%v)", state, err)
	}

	// The next write of every repository uses the new path only.
	newEvent := types.Event{At: time.Date(2026, 11, 28, 9, 1, 0, 0, time.UTC), RunID: runID, Type: eventadapters.EventTypeAssistantText, Data: []byte(`{"text":"new"}`), SchemaVersion: 2, Seq: 6}
	if err := eventRepository.AppendEvent(newEvent); err != nil {
		t.Fatal(err)
	}
	storedOldEvents, _ := store.ReadFile("events.jsonl")
	if string(storedOldEvents) != oldEventLine {
		t.Error("the old events.jsonl must not be written again")
	}
	allEvents, err := eventRepository.ListEvents()
	if err != nil || len(allEvents) != 2 {
		t.Fatalf("old and new events = %d (%v), want 2", len(allEvents), err)
	}

	if err := researchRepository.AppendClaims([]researchmodels.Claim{{ID: "C2"}}); err != nil {
		t.Fatal(err)
	}
	claimsData, err := store.ReadFile(sharedrepositories.RunWorkPath(runID, "research/claims.jsonl"))
	if err != nil || !strings.Contains(string(claimsData), `"C1"`) || !strings.Contains(string(claimsData), `"C2"`) {
		t.Fatalf("new claims = %s (%v), want old C1 moved and new C2", claimsData, err)
	}
	if oldClaims, _ := store.ReadFile("research/claims.jsonl"); string(oldClaims) != `{"id":"C1"}`+"\n" {
		t.Errorf("old claims.jsonl changed: %q", oldClaims)
	}
	if err := researchRepository.SaveBrief([]byte("# new brief\n")); err != nil {
		t.Fatal(err)
	}
	if brief, err := store.ReadFile("research.md"); err != nil || string(brief) != "# new brief\n" {
		t.Fatalf("research.md = %q (%v)", brief, err)
	}
	if err := researchRepository.SaveGaps(&researchmodels.GapList{}); err != nil {
		t.Fatal(err)
	}
	if err := researchRepository.SaveReference(&researchmodels.ReferenceWorkflow{}); err != nil {
		t.Fatal(err)
	}
	if err := facetRepository.SaveFacetProgress(&progress); err != nil {
		t.Fatal(err)
	}
	if err := pageCache.SavePageText("https://example.com/page", "new page"); err != nil {
		t.Fatal(err)
	}
	newPagePath := "cache/pages/" + hex.EncodeToString(digest[:]) + ".txt"
	if text, err := store.ReadFile(newPagePath); err != nil || string(text) != "new page" {
		t.Fatalf("new page cache = %q (%v)", text, err)
	}
	if err := variantRepository.SaveVariantLint("b", &designmodels.VariantLint{SchemaVersion: designmodels.CurrentVariantLintSchemaVersion, Report: designmodels.LintReport{Findings: []designmodels.LintFinding{}}}); err != nil {
		t.Fatal(err)
	}
	if exists, _ := store.FileExists(sharedrepositories.RunWorkPath(runID, "variants/b/lint.json")); !exists {
		t.Fatal("expected the new variant lint under runs/<id>/work/variants")
	}
	if exists, _ := store.FileExists("variants/b/lint.json"); exists {
		t.Error("expected no write at the old variants/ path")
	}
	if err := specRepository.SaveSpec("variants/b/spec.yaml", &designmodels.WorkflowSpec{Version: 1, ID: "new", Intent: "new", Trigger: designmodels.SpecTrigger{Type: "manual"}, Nodes: []designmodels.SpecNode{}}); err != nil {
		t.Fatal(err)
	}
	if exists, _ := store.FileExists(sharedrepositories.RunWorkPath(runID, "variants/b/spec.yaml")); !exists {
		t.Fatal("expected the new variant spec under runs/<id>/work/variants")
	}
	if err := dataHandlingRepository.SaveDataHandling(&designmodels.DataHandlingRecord{
		SchemaVersion: 1, Variant: "b", Style: "cheapest", SpecHash: "hash", RecordedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
		Summary: designmodels.DataHandlingSummary{Flows: []designmodels.DataFlow{}, UndeclaredNodeIDs: []string{}, Hosts: []string{}},
	}); err != nil {
		t.Fatal(err)
	}
	if exists, _ := store.FileExists(sharedrepositories.RunWorkPath(runID, "data_handling.json")); !exists {
		t.Fatal("expected the new data_handling.json under runs/<id>/work")
	}
	if err := traceabilityRepository.SaveMatrix(&designmodels.TraceabilityMatrix{SchemaVersion: 1, Criteria: []designmodels.TracedCriterion{}}); err != nil {
		t.Fatal(err)
	}
	if exists, _ := store.FileExists(sharedrepositories.RunWorkPath(runID, "traceability.json")); !exists {
		t.Fatal("expected the new traceability.json under runs/<id>/work")
	}
	state.Name = "renamed"
	if err := projectRepository.SaveProjectState(state); err != nil {
		t.Fatal(err)
	}
	if len(store.RootDirectory()) == 0 {
		t.Fatal("missing root")
	}
	savedStateData, err := store.ReadFile("state.json")
	if err != nil || !strings.Contains(string(savedStateData), `"schema_version": 3`) {
		t.Fatalf("state.json = %s (%v), want current schema version at the same root path", savedStateData, err)
	}
}

// T1: a repository reads a new path before an old one when both exist.
func TestRepositoriesReadNewPathBeforeOldPath(t *testing.T) {
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("research/claims.jsonl", []byte(`{"id":"OLD"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(sharedrepositories.RunWorkPath("run-new", "research/claims.jsonl"), []byte(`{"id":"NEW"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	claims, err := researchrepositories.NewResearchRepository(store, "run-new").FindClaims()
	if err != nil || len(claims) != 1 || claims[0].ID != "NEW" {
		t.Fatalf("claims = %+v (%v), want the new path to win", claims, err)
	}
}
