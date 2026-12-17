package sharedrepositories_test

import (
	"testing"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
)

// B3: a migrated old research/claims.jsonl must not win over a newer runs/<earlier>/work copy.
func TestReadRunWorkFileReadsNewerRunWorkBeforeOldPath(t *testing.T) {
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("research/claims.jsonl", []byte(`{"id":"OLD"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	earlier := "run-20261128T090000-aaaaaa"
	preferred := "run-20261128T100000-bbbbbb"
	if err := store.WriteFile(sharedrepositories.RunWorkPath(earlier, "research/claims.jsonl"), []byte(`{"id":"NEWER"}`+"\n")); err != nil {
		t.Fatal(err)
	}

	claims, err := researchrepositories.NewResearchRepository(store, preferred).FindClaims()
	if err != nil || len(claims) != 1 || claims[0].ID != "NEWER" {
		t.Fatalf("claims = %+v (%v), want the newer new-layout run claim", claims, err)
	}
	data, readPath, err := sharedrepositories.ReadRunWorkFile(store, preferred, "research/claims.jsonl", "research/claims.jsonl")
	if err != nil || string(data) != `{"id":"NEWER"}`+"\n" || readPath != sharedrepositories.RunWorkPath(earlier, "research/claims.jsonl") {
		t.Fatalf("ReadRunWorkFile = %q from %q (%v), want the newer run work", data, readPath, err)
	}
	if exists, err := sharedrepositories.RunWorkFileExists(store, preferred, "research/claims.jsonl", "research/claims.jsonl"); err != nil || !exists {
		t.Fatalf("RunWorkFileExists = %v (%v), want true", exists, err)
	}
}

// B3: after an old project is migrated to a new run, design reads the new run's claims, not the old top-level file.
func TestMigrationThenNewRunReadsNewRunClaimsNotOldFile(t *testing.T) {
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("research/claims.jsonl", []byte(`{"id":"C-OLD"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	oldRun := researchrepositories.NewResearchRepository(store, "run-20261128T090000-aaaaaa")
	if err := oldRun.AppendClaims([]researchmodels.Claim{{ID: "C-NEW"}}); err != nil {
		t.Fatal(err)
	}
	newRun := researchrepositories.NewResearchRepository(store, "run-20261128T100000-bbbbbb")
	claims, err := newRun.FindClaims()
	if err != nil || len(claims) != 2 || claims[0].ID != "C-OLD" || claims[1].ID != "C-NEW" {
		t.Fatalf("new run claims = %+v (%v), want the migrated old and new claims", claims, err)
	}
	specRepository := designrepositories.NewSpecRepository(store, "run-20261128T100000-bbbbbb")
	if _, err := specRepository.FindSpec("variants/a/spec.yaml"); err == nil {
		t.Error("expected missing variant spec error, not old fallback")
	}
}

// N-1: ListRunIDs merges the index with unindexed run folders, so readers and cleanup still see them.
func TestListRunIDsIncludesUnindexedRunFolders(t *testing.T) {
	store := storage.NewMemoryFileStore()
	indexed := "run-20261128T090000-aaaaaa"
	unindexed := "run-20261128T100000-bbbbbb"
	if err := sharedrepositories.RegisterRunID(store, indexed); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(sharedrepositories.RunFilePath(unindexed, "events.jsonl"), []byte{}); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile(sharedrepositories.RunWorkPath(unindexed, "research/claims.jsonl"), []byte(`{"id":"C-NEW"}`+"\n")); err != nil {
		t.Fatal(err)
	}
	runIDs, err := sharedrepositories.ListRunIDs(store)
	if err != nil || len(runIDs) != 2 || runIDs[0] != indexed || runIDs[1] != unindexed {
		t.Fatalf("ListRunIDs = %v (%v), want [%s %s]", runIDs, err, indexed, unindexed)
	}
	events, err := sharedrepositories.NewEventRepository(store).ListEvents()
	if err != nil || len(events) != 0 {
		t.Fatalf("ListEvents = %v (%v), want no error for the unindexed run log", events, err)
	}
	data, readPath, err := sharedrepositories.ReadRunWorkFile(store, "run-20261128T110000-cccccc", "research/claims.jsonl", "research/claims.jsonl")
	if err != nil || string(data) != `{"id":"C-NEW"}`+"\n" || readPath != sharedrepositories.RunWorkPath(unindexed, "research/claims.jsonl") {
		t.Fatalf("ReadRunWorkFile = %q from %q (%v), want the unindexed run work", data, readPath, err)
	}
}
