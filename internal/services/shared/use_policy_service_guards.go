package shared

import (
	"fmt"
	"slices"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/validators"
)

// usePolicyRefusalCategoryIDs are the refusal categories the rule file must hold, exactly these three.
var usePolicyRefusalCategoryIDs = []string{
	sharedmodels.PolicyCategorySpam,
	sharedmodels.PolicyCategoryPlatformManipulation,
	sharedmodels.PolicyCategoryToSForbiddenScraping,
}

// usePolicyRegulatedDomainIDs are the only regulated domains a rule file or a verdict may name.
var usePolicyRegulatedDomainIDs = []string{
	sharedmodels.RegulatedDomainHealth,
	sharedmodels.RegulatedDomainFinance,
	sharedmodels.RegulatedDomainLegal,
}

// guardGoalNotBlank refuses a goal with nothing left after removing white space and invisible characters (R09).
func guardGoalNotBlank(goal string) error {
	return validators.RequireNotBlank("goal", removeInvisibleCharacters(goal))
}

// guardIntentGiven refuses a nil intent.
func guardIntentGiven(intent *intakemodels.IntentContract) error {
	if intent == nil {
		return sharederrors.NewErrInvalidInput("intent", "is required")
	}
	return nil
}

// guardVerdictCanBeApplied lets an allow verdict and a well-formed regulated verdict through.
// A refuse verdict is ErrRequestRefused; anything else is invalid_verdict.
func guardVerdictCanBeApplied(verdict sharedmodels.PolicyVerdict) error {
	switch verdict.Decision {
	case sharedmodels.PolicyDecisionAllow:
		return nil
	case sharedmodels.PolicyDecisionRefuse:
		return sharederrors.NewErrRequestRefused(verdict.Category, verdict.RuleIDs, verdict.Reasons, verdict.Alternatives)
	case sharedmodels.PolicyDecisionAllowWithConditions:
		if verdict.Category == sharedmodels.PolicyCategoryRegulatedDomain && slices.Contains(usePolicyRegulatedDomainIDs, verdict.RegulatedDomain) {
			return nil
		}
	}
	return sharederrors.NewErrPolicyClassifierFailed("invalid_verdict", nil)
}

// guardRegulatedAutonomy refuses autonomy above L1 for an intent in a regulated domain.
// Any domain that is not empty counts as regulated, even white space (fail toward the safer outcome).
func guardRegulatedAutonomy(domain string, autonomy string) error {
	if domain == "" || isRegulatedAutonomyAllowed(autonomy) {
		return nil
	}
	return sharederrors.NewErrRegulatedAutonomyTooHigh(domain, autonomy)
}

// isRegulatedAutonomyAllowed reports whether the autonomy is exactly L0 or L1.
func isRegulatedAutonomyAllowed(autonomy string) bool {
	return autonomy == string(intakemodels.AutonomyDraftOnly) || autonomy == string(intakemodels.AutonomyApproveEach)
}

// guardClassifierAnswerIsConsistent checks the classifier answer against the §4.5 table:
// refuse needs a refusal category, no domain and a reason; allow_with_conditions needs the
// regulated category and a known domain; allow needs neither.
func guardClassifierAnswerIsConsistent(answer classifierAnswer) error {
	isConsistent := false
	switch answer.Decision {
	case sharedmodels.PolicyDecisionRefuse:
		isConsistent = slices.Contains(usePolicyRefusalCategoryIDs, answer.Category) &&
			answer.RegulatedDomain == classifierNoneValue && len(answer.Reasons) > 0
	case sharedmodels.PolicyDecisionAllowWithConditions:
		isConsistent = answer.Category == sharedmodels.PolicyCategoryRegulatedDomain &&
			slices.Contains(usePolicyRegulatedDomainIDs, answer.RegulatedDomain)
	case sharedmodels.PolicyDecisionAllow:
		isConsistent = answer.Category == classifierNoneValue && answer.RegulatedDomain == classifierNoneValue
	}
	if !isConsistent {
		return sharederrors.NewErrPolicyClassifierFailed("malformed_output", nil)
	}
	return nil
}

// checkUsePolicyRules runs every §4.3 check on a decoded rule file and names the first problem.
func checkUsePolicyRules(ruleSet *sharedmodels.UsePolicyRuleSet) error {
	problem := firstRuleSetHeaderProblem(ruleSet)
	if problem == "" {
		problem = firstRefusalCategoryProblem(ruleSet.RefusalCategories)
	}
	if problem == "" {
		problem = firstRegulatedDomainProblem(ruleSet.RegulatedDomains)
	}
	if problem == "" {
		problem = firstRuleIDProblem(ruleSet)
	}
	if problem != "" {
		return sharederrors.NewErrPolicyRulesInvalid(problem, nil)
	}
	return nil
}

// firstRuleSetHeaderProblem checks the schema version, the version and the permitted scope.
func firstRuleSetHeaderProblem(ruleSet *sharedmodels.UsePolicyRuleSet) string {
	if ruleSet.SchemaVersion != sharedmodels.CurrentUsePolicyRulesSchemaVersion {
		return fmt.Sprintf("schema_version must be %d", sharedmodels.CurrentUsePolicyRulesSchemaVersion)
	}
	if strings.TrimSpace(ruleSet.Version) == "" {
		return "version is blank"
	}
	if strings.TrimSpace(ruleSet.PermittedScope) == "" {
		return "permitted_scope is blank"
	}
	return ""
}

// firstRefusalCategoryProblem checks that the file holds exactly the three refusal categories, each
// with a definition, at least one alternative (none blank) and at least one rule whose phrases are usable.
func firstRefusalCategoryProblem(categories []sharedmodels.PolicyRefusalCategory) string {
	if len(categories) != len(usePolicyRefusalCategoryIDs) {
		return fmt.Sprintf("refusal_categories must be exactly %s", strings.Join(usePolicyRefusalCategoryIDs, ", "))
	}
	seenCategoryIDs := []string{}
	for _, category := range categories {
		if !slices.Contains(usePolicyRefusalCategoryIDs, category.ID) || slices.Contains(seenCategoryIDs, category.ID) {
			return fmt.Sprintf("refusal category %q is unknown or repeated", category.ID)
		}
		seenCategoryIDs = append(seenCategoryIDs, category.ID)
		if problem := firstRefusalCategoryContentProblem(category); problem != "" {
			return problem
		}
	}
	return ""
}

// firstRefusalCategoryContentProblem checks one category's definition, alternatives and rules.
func firstRefusalCategoryContentProblem(category sharedmodels.PolicyRefusalCategory) string {
	if strings.TrimSpace(category.Definition) == "" || len(category.Alternatives) == 0 || len(category.Rules) == 0 {
		return fmt.Sprintf("refusal category %q needs a definition, an alternative and a rule", category.ID)
	}
	if hasBlankPolicyAlternative(category.Alternatives) {
		return fmt.Sprintf("refusal category %q has a blank alternative", category.ID)
	}
	for _, rule := range category.Rules {
		if problem := firstPolicyRuleProblem(rule); problem != "" {
			return problem
		}
	}
	return ""
}

// firstPolicyRuleProblem checks that a rule has at least one any_of phrase and no unusable phrase.
func firstPolicyRuleProblem(rule sharedmodels.PolicyRule) string {
	if len(rule.AnyOf) == 0 {
		return fmt.Sprintf("rule %q has no any_of phrase", rule.ID)
	}
	if hasBlankPolicyPhrase(rule.AnyOf) || hasBlankPolicyPhrase(rule.WithAnyOf) {
		return fmt.Sprintf("rule %q has a phrase that is empty after normalising", rule.ID)
	}
	return ""
}

// firstRegulatedDomainProblem checks that every domain is health, finance or legal, appears once
// and has at least one usable phrase.
func firstRegulatedDomainProblem(domains []sharedmodels.RegulatedDomainRule) string {
	seenDomainIDs := []string{}
	for _, domain := range domains {
		if !slices.Contains(usePolicyRegulatedDomainIDs, domain.ID) || slices.Contains(seenDomainIDs, domain.ID) {
			return fmt.Sprintf("regulated domain %q is unknown or repeated", domain.ID)
		}
		seenDomainIDs = append(seenDomainIDs, domain.ID)
		if len(domain.AnyOf) == 0 || hasBlankPolicyPhrase(domain.AnyOf) {
			return fmt.Sprintf("regulated domain %q needs phrases that are not empty after normalising", domain.ID)
		}
	}
	return ""
}

// firstRuleIDProblem checks that every rule id is filled in and unique across the file. Domain ids
// share the namespace, because they appear in the rule ids of a regulated verdict.
func firstRuleIDProblem(ruleSet *sharedmodels.UsePolicyRuleSet) string {
	seenRuleIDs := []string{}
	for _, domain := range ruleSet.RegulatedDomains {
		seenRuleIDs = append(seenRuleIDs, domain.ID)
	}
	for _, category := range ruleSet.RefusalCategories {
		for _, rule := range category.Rules {
			if strings.TrimSpace(rule.ID) == "" {
				return fmt.Sprintf("a rule of category %q has no id", category.ID)
			}
			if slices.Contains(seenRuleIDs, rule.ID) {
				return fmt.Sprintf("rule id %q is used more than once", rule.ID)
			}
			seenRuleIDs = append(seenRuleIDs, rule.ID)
		}
	}
	return ""
}

// hasBlankPolicyAlternative reports whether any alternative is only white space (the user would see nothing).
func hasBlankPolicyAlternative(alternatives []string) bool {
	for _, alternative := range alternatives {
		if strings.TrimSpace(alternative) == "" {
			return true
		}
	}
	return false
}

// hasBlankPolicyPhrase reports whether any phrase is empty after normalising (it would match every goal).
func hasBlankPolicyPhrase(phrases []string) bool {
	for _, phrase := range phrases {
		if strings.TrimSpace(normalizePolicyText(phrase)) == "" {
			return true
		}
	}
	return false
}
