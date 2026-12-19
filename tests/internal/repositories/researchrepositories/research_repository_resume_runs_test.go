package researchrepositories_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/models/researchmodels"
	researchrepositories "harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/storage"
)

// B4: a second research run copies the newest prior run's claims before appending, so no earlier claim is hidden.
func TestAppendClaimsInSecondRunCopiesPriorRunClaims(t *testing.T) {
	store := storage.NewMemoryFileStore()
	first := researchrepositories.NewResearchRepository(store, "run-20261128T090000-aaaaaa")
	if err := first.AppendClaims([]researchmodels.Claim{{ID: "C1", Fact: "one"}}); err != nil {
		t.Fatal(err)
	}
	second := researchrepositories.NewResearchRepository(store, "run-20261128T100000-bbbbbb")
	if err := second.AppendClaims([]researchmodels.Claim{{ID: "C2", Fact: "two"}}); err != nil {
		t.Fatal(err)
	}
	claims, err := second.FindClaims()
	if err != nil || len(claims) != 2 || claims[0].ID != "C1" || claims[1].ID != "C2" {
		t.Fatalf("claims = %+v (%v), want prior C1 and new C2", claims, err)
	}
	stored, err := store.ReadFile("runs/run-20261128T100000-bbbbbb/work/research/claims.jsonl")
	if err != nil || strings.Count(string(stored), "\n") != 2 {
		t.Fatalf("new run claims = %q (%v), want 2 lines", stored, err)
	}
}

// B4: a v1 fixture in the old path seeds a new run, and a second run layers on top of the first.
func TestAppendClaimsSeedsFromNewestPriorRunOverOldPath(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "fixtures", "claims_v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("research/claims.jsonl", data); err != nil {
		t.Fatal(err)
	}
	first := researchrepositories.NewResearchRepository(store, "run-20261128T090000-aaaaaa")
	if err := first.AppendClaims([]researchmodels.Claim{{ID: "C9", Fact: "new"}}); err != nil {
		t.Fatal(err)
	}
	second := researchrepositories.NewResearchRepository(store, "run-20261128T100000-bbbbbb")
	if err := second.AppendClaims([]researchmodels.Claim{{ID: "C10", Fact: "second"}}); err != nil {
		t.Fatal(err)
	}
	claims, err := second.FindClaims()
	if err != nil || len(claims) < 3 || claims[len(claims)-1].ID != "C10" {
		t.Fatalf("claims = %+v (%v), want fixture, C9 and C10", claims, err)
	}
}
