package design

import (
	"context"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
)

// guardVariantCount accepts only 1 to 3 variants (S05-021).
func guardVariantCount(count int) error {
	if count < minimumVariantCount || count > maximumVariantCount {
		return sharederrors.NewErrInvalidInput("variants", "must be 1 to 3")
	}
	return nil
}

// guardVariantLetter accepts only the letters a, b and c, exactly as written (R20).
func guardVariantLetter(letter string) error {
	for _, knownLetter := range allVariantLetters() {
		if letter == knownLetter {
			return nil
		}
	}
	return sharederrors.NewErrInvalidInput("variant", "must be a, b or c")
}

// guardDifferentLetters refuses comparing a variant with itself (R22).
func guardDifferentLetters(leftLetter string, rightLetter string) error {
	if leftLetter == rightLetter {
		return sharederrors.NewErrInvalidInput("variants", "must be two different variants")
	}
	return nil
}

// guardVariantPickable refuses a variant that failed lint or still has an unoverridden reviewer block.
func guardVariantPickable(variant designmodels.DesignVariant) error {
	if !variant.Lint.Passed {
		return designerrors.NewErrVariantNotPickable(variant.Record.Letter, variant.Lint.ErrorCount)
	}
	if variantBlocked(variant) {
		return designerrors.NewErrVariantBlockedByReview(variant.Record.Letter, len(blockFindings(variant.Review)))
	}
	return nil
}

// guardSomeVariantPassesLint refuses when no variant passed lint, before asking about a reviewer block.
func guardSomeVariantPassesLint(variants []designmodels.DesignVariant) error {
	letters := []string{}
	for _, variant := range variants {
		if variant.Lint.Passed {
			return nil
		}
		letters = append(letters, variant.Record.Letter)
	}
	return designerrors.NewErrNoPickableVariant(letters, firstLintProblems(variants))
}

// firstLintProblems lists the first lint errors of the variants, at most maxReportedLintProblems, each once.
func firstLintProblems(variants []designmodels.DesignVariant) []string {
	problems := []string{}
	for _, variant := range variants {
		for _, problem := range lintErrorProblems(variant.Lint) {
			if len(problems) == maxReportedLintProblems {
				return problems
			}
			if !containsProblem(problems, problem) {
				problems = append(problems, problem)
			}
		}
	}
	return problems
}

// containsProblem reports whether the problem is already listed.
func containsProblem(problems []string, problem string) bool {
	for _, listed := range problems {
		if listed == problem {
			return true
		}
	}
	return false
}

// guardSomeVariantPickable refuses to ask the pick question when no variant can be picked (R19).
func guardSomeVariantPickable(variants []designmodels.DesignVariant) error {
	letters := []string{}
	for _, variant := range variants {
		if variantPickable(variant) {
			return nil
		}
		letters = append(letters, variant.Record.Letter)
	}
	return designerrors.NewErrNoPickableVariant(letters, firstLintProblems(variants))
}

// guardVariantUnchanged checks that the saved spec still has the hash that the record and the review were made for (D03).
func (service *DesignServiceImpl) guardVariantUnchanged(variant designmodels.DesignVariant) error {
	currentHash, err := service.specService.SpecHash(variant.Spec)
	if err != nil {
		return err
	}
	if currentHash != variant.Record.SpecHash || currentHash != variant.Review.SpecHash {
		return designerrors.NewErrVariantChanged(variant.Record.Letter, service.variantRepository.VariantSpecPath(variant.Record.Letter))
	}
	return nil
}

// guardVariantCanBePicked refuses a variant that changed after its check, failed lint or does not fit the contract.
func (service *DesignServiceImpl) guardVariantCanBePicked(variant designmodels.DesignVariant) error {
	if err := service.guardVariantUnchanged(variant); err != nil {
		return err
	}
	if err := guardVariantPickable(variant); err != nil {
		return err
	}
	return service.guardVariantFitsContract(variant.Spec)
}

// pickedVariantSource names the variant in the error of a variant for another framework.
const pickedVariantSource = "the picked variant"

// guardVariantFitsContract refuses a variant for another framework than the signed one, before it becomes spec.yaml. A
// variant that names no framework is refused by the check at the end of design.
func (service *DesignServiceImpl) guardVariantFitsContract(spec *designmodels.WorkflowSpec) error {
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return err
	}
	if spec.Target != nil && !shared.IsMadeForTarget(spec.Target, intent.Target) {
		return sharederrors.NewErrFrameworkEvidenceMismatch([]sharederrors.FrameworkProblem{{
			Stage: intake.FrameworkStageDesign, Expected: intent.Target.Framework, Found: spec.Target.Framework, Source: pickedVariantSource,
		}})
	}
	return guardDesignUsesFramework(spec, intent)
}

// guardDesignUsesFramework refuses a design without an AI step for a framework that only runs AI steps: the product would
// name the framework and never use it.
func guardDesignUsesFramework(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	framework, err := intake.FrameworkOf(intent)
	if err != nil {
		return err
	}
	if framework != intakemodels.FrameworkCrewAI && framework != intakemodels.FrameworkAgentSDK {
		return nil
	}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent {
			return nil
		}
	}
	return designerrors.NewErrDesignWithoutAIStep(framework)
}

// guardPickStart checks the framework before a pick: a fresh pick saves its start check, a pick of a phase that is
// already running is a continuation and saves no second start event.
func (service *DesignServiceImpl) guardPickStart(ctx context.Context, guardStart bool) error {
	if guardStart {
		return service.guardDesignFramework(ctx, intake.FrameworkCheckStart)
	}
	return service.frameworkChangeService.ContinueFrameworkStage(ctx, nil, intake.FrameworkStageDesign)
}

// startDesignPhase checks the framework and then starts or resumes the design phase.
func (service *DesignServiceImpl) startDesignPhase(ctx context.Context) error {
	if err := service.guardDesignFramework(ctx, intake.FrameworkCheckStart); err != nil {
		return err
	}
	return service.phaseService.StartPhase(sharedmodels.PhaseDesign)
}

// guardDesignFramework checks the framework at the start or the end of design and saves the result. Nobody can be
// asked here: another framework in config.json stops the stage.
func (service *DesignServiceImpl) guardDesignFramework(ctx context.Context, moment string) error {
	return intake.GuardStage(ctx, service.frameworkChangeService, nil, intake.FrameworkStageDesign, moment)
}

// guardResearchIsForTarget refuses research that was done for another framework than the signed intent names. Without
// a gaps.json there is no research to check.
func guardResearchIsForTarget(gaps *researchmodels.GapList, intent *intakemodels.IntentContract) error {
	if gaps == nil || shared.IsMadeForTarget(gaps.Target, intent.Target) {
		return nil
	}
	researchFramework := ""
	if gaps.Target != nil {
		researchFramework = gaps.Target.Framework
	}
	return researcherrors.NewErrResearchForOtherFramework(researchFramework, intent.Target.Framework)
}
