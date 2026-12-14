package benchmappers_test

import (
	"encoding/json"
	"strings"
	"testing"

	benchmappers "harness_cli/internal/mappers/benchmappers"

	"harness_cli/internal/models/benchmodels"
)

// T34 (R25, E55): every field is mapped; empty lists are [] and never null; recipe_location is left out unless set.
func TestToRecipePromotionDTOWritesEmptyListsAsArrays(t *testing.T) {
	emptyJSON, err := json.Marshal(benchmappers.ToRecipePromotionDTO(benchmodels.RecipePromotionResult{ProjectsScanned: 1}))
	if err != nil {
		t.Fatalf("marshal failed: %v", err)
	}
	for _, key := range []string{"skipped_projects", "created_proposals", "stale_proposals", "held_back_recipes", "decisions"} {
		if !strings.Contains(string(emptyJSON), `"`+key+`":[]`) {
			t.Errorf("expected %s to be [], got %s", key, emptyJSON)
		}
	}
	if strings.Contains(string(emptyJSON), "null") {
		t.Errorf("no field may be null: %s", emptyJSON)
	}

	result := benchmodels.RecipePromotionResult{
		ProjectsScanned:  3,
		SkippedProjects:  []benchmodels.SkippedProject{{Directory: "/work/old", Reason: "forge.lock pins no recipe"}},
		CreatedProposals: []benchmodels.CreatedProposal{{ProposalID: "a/b/v1.1.0", Location: "/f/a/b/v1.1.0.md", AdditionCount: 2, DeferredCount: 1}},
		StaleProposals:   []string{"c/d/v1.1.0"},
		HeldBackRecipes:  []benchmodels.HeldBackRecipe{{RecipeID: "e/f", Reason: "proposal e/f/v1.2.0 is waiting for review"}},
		Decisions: []benchmodels.ProposalDecision{
			{ProposalID: "a/b/v1.1.0", Status: "approved", RecipeLocation: "/f/a/b/v1.1.0/RECIPE.md"},
			{ProposalID: "e/f/v1.2.0", Status: "pending"},
		},
	}

	dto := benchmappers.ToRecipePromotionDTO(result)

	if dto.ProjectsScanned != 3 || dto.SkippedProjects[0].Directory != "/work/old" || dto.SkippedProjects[0].Reason != "forge.lock pins no recipe" ||
		dto.CreatedProposals[0].ProposalID != "a/b/v1.1.0" || dto.CreatedProposals[0].Location != "/f/a/b/v1.1.0.md" || dto.CreatedProposals[0].AdditionCount != 2 || dto.CreatedProposals[0].DeferredCount != 1 ||
		dto.StaleProposals[0] != "c/d/v1.1.0" || dto.HeldBackRecipes[0].RecipeID != "e/f" || dto.HeldBackRecipes[0].Reason != "proposal e/f/v1.2.0 is waiting for review" ||
		len(dto.Decisions) != 2 || dto.Decisions[0].RecipeLocation != "/f/a/b/v1.1.0/RECIPE.md" || dto.Decisions[1].Status != "pending" {
		t.Errorf("a field was not copied: %+v", dto)
	}
	fullJSON, marshalError := json.Marshal(dto)
	if marshalError != nil {
		t.Fatalf("could not encode: %v", marshalError)
	}
	if strings.Count(string(fullJSON), "recipe_location") != 1 {
		t.Errorf("recipe_location must appear only for the approved decision: %s", fullJSON)
	}
}
