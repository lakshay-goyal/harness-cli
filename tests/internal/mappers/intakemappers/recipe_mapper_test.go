package intakemappers_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	intakemappers "harness_cli/internal/mappers/intakemappers"

	"harness_cli/internal/models/intakemodels"
)

// T24 (R06, R07, E14): list and detail DTOs equal the model values, and nil slices become empty lists in JSON.
func TestRecipeMappersCopyEveryField(t *testing.T) {
	summaries := []intakemodels.RecipeSummary{{ID: "social/demo", Version: "v1.0.0", Title: "Demo", Description: "D", Keywords: []string{"demo"}}}
	recipe := &intakemodels.Recipe{
		SchemaVersion: 1, ID: "social/demo", Version: "v1.0.0", Title: "Demo", Description: "D",
		Keywords:    []string{"demo"},
		Slots:       []intakemodels.RecipeSlot{{ID: "first", Question: "Q?", Options: []string{"a"}, Default: "a", Leverage: 50, Required: true, IntentField: "autonomy"}},
		Checklist:   []string{"check"},
		KnownLimits: []string{"limit"},
		Body:        "# Demo\n",
		ContentHash: strings.Repeat("a", 64),
	}

	listDTO := intakemappers.ToRecipeListDTO(summaries)
	detailDTO := intakemappers.ToRecipeDetailDTO(recipe)

	if len(listDTO.Recipes) != 1 || listDTO.Recipes[0].ID != "social/demo" || listDTO.Recipes[0].Title != "Demo" || !reflect.DeepEqual(listDTO.Recipes[0].Keywords, []string{"demo"}) {
		t.Errorf("list DTO differs: %+v", listDTO)
	}
	if detailDTO.ID != recipe.ID || detailDTO.Version != recipe.Version || detailDTO.Body != recipe.Body || detailDTO.ContentHash != recipe.ContentHash {
		t.Errorf("detail DTO differs: %+v", detailDTO)
	}
	if len(detailDTO.Slots) != 1 || detailDTO.Slots[0].IntentField != "autonomy" || detailDTO.Slots[0].Leverage != 50 || !detailDTO.Slots[0].Required || detailDTO.Slots[0].Default != "a" {
		t.Errorf("slot DTO differs: %+v", detailDTO.Slots)
	}
	if !reflect.DeepEqual(detailDTO.Checklist, recipe.Checklist) || !reflect.DeepEqual(detailDTO.KnownLimits, recipe.KnownLimits) {
		t.Errorf("lists differ: %+v", detailDTO)
	}

	emptyListText, listError := json.Marshal(intakemappers.ToRecipeListDTO(nil))
	if listError != nil {
		t.Fatalf("could not encode the list: %v", listError)
	}
	emptyDetailText, detailError := json.Marshal(intakemappers.ToRecipeDetailDTO(&intakemodels.Recipe{Slots: []intakemodels.RecipeSlot{{ID: "s"}}}))
	if detailError != nil {
		t.Fatalf("could not encode the detail: %v", detailError)
	}
	if string(emptyListText) != `{"recipes":[]}` {
		t.Errorf("nil list must print as an empty list, got %s", emptyListText)
	}
	for _, field := range []string{`"keywords":[]`, `"checklist":[]`, `"known_limits":[]`, `"options":[]`} {
		if !strings.Contains(string(emptyDetailText), field) {
			t.Errorf("expected %s in %s", field, emptyDetailText)
		}
	}
}
