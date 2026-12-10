package benchmappers

import (
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/models/benchmodels"
)

// ToRecipePromotionDTO maps the promotion result to its DTO. Empty lists become [], never null.
func ToRecipePromotionDTO(result benchmodels.RecipePromotionResult) benchdtos.RecipePromotionDTO {
	promotionDTO := benchdtos.RecipePromotionDTO{
		ProjectsScanned:  result.ProjectsScanned,
		SkippedProjects:  []benchdtos.SkippedProjectDTO{},
		CreatedProposals: []benchdtos.CreatedProposalDTO{},
		StaleProposals:   append([]string{}, result.StaleProposals...),
		HeldBackRecipes:  []benchdtos.HeldBackRecipeDTO{},
		Decisions:        []benchdtos.ProposalDecisionDTO{},
	}
	for _, skipped := range result.SkippedProjects {
		promotionDTO.SkippedProjects = append(promotionDTO.SkippedProjects, benchdtos.SkippedProjectDTO{Directory: skipped.Directory, Reason: skipped.Reason})
	}
	for _, created := range result.CreatedProposals {
		promotionDTO.CreatedProposals = append(promotionDTO.CreatedProposals, benchdtos.CreatedProposalDTO{
			ProposalID:    created.ProposalID,
			Location:      created.Location,
			AdditionCount: created.AdditionCount,
			DeferredCount: created.DeferredCount,
		})
	}
	for _, heldBack := range result.HeldBackRecipes {
		promotionDTO.HeldBackRecipes = append(promotionDTO.HeldBackRecipes, benchdtos.HeldBackRecipeDTO{RecipeID: heldBack.RecipeID, Reason: heldBack.Reason})
	}
	for _, decision := range result.Decisions {
		promotionDTO.Decisions = append(promotionDTO.Decisions, benchdtos.ProposalDecisionDTO{
			ProposalID:     decision.ProposalID,
			Status:         decision.Status,
			RecipeLocation: decision.RecipeLocation,
		})
	}
	return promotionDTO
}
