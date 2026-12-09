package mappers

import (
	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// ToRecipePromotionDTO maps the promotion result to its DTO. Empty lists become [], never null.
func ToRecipePromotionDTO(result models.RecipePromotionResult) dtos.RecipePromotionDTO {
	promotionDTO := dtos.RecipePromotionDTO{
		ProjectsScanned:  result.ProjectsScanned,
		SkippedProjects:  []dtos.SkippedProjectDTO{},
		CreatedProposals: []dtos.CreatedProposalDTO{},
		StaleProposals:   append([]string{}, result.StaleProposals...),
		HeldBackRecipes:  []dtos.HeldBackRecipeDTO{},
		Decisions:        []dtos.ProposalDecisionDTO{},
	}
	for _, skipped := range result.SkippedProjects {
		promotionDTO.SkippedProjects = append(promotionDTO.SkippedProjects, dtos.SkippedProjectDTO{Directory: skipped.Directory, Reason: skipped.Reason})
	}
	for _, created := range result.CreatedProposals {
		promotionDTO.CreatedProposals = append(promotionDTO.CreatedProposals, dtos.CreatedProposalDTO{
			ProposalID:    created.ProposalID,
			Location:      created.Location,
			AdditionCount: created.AdditionCount,
			DeferredCount: created.DeferredCount,
		})
	}
	for _, heldBack := range result.HeldBackRecipes {
		promotionDTO.HeldBackRecipes = append(promotionDTO.HeldBackRecipes, dtos.HeldBackRecipeDTO{RecipeID: heldBack.RecipeID, Reason: heldBack.Reason})
	}
	for _, decision := range result.Decisions {
		promotionDTO.Decisions = append(promotionDTO.Decisions, dtos.ProposalDecisionDTO{
			ProposalID:     decision.ProposalID,
			Status:         decision.Status,
			RecipeLocation: decision.RecipeLocation,
		})
	}
	return promotionDTO
}
