package verify

import (
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/services/design"
)

// guardTestIndexDependencies makes sure the four readers of the test index were given.
func (service *testIndexedSpecLintService) guardTestIndexDependencies() error {
	if service.buildStateReader == nil {
		return designerrors.NewErrLintRulesMisconfigured("the project state reader is missing")
	}
	if service.evidence.ProjectFileStore == nil {
		return designerrors.NewErrLintRulesMisconfigured("the project file store is missing")
	}
	if service.evidence.EvalRepository == nil {
		return designerrors.NewErrLintRulesMisconfigured("the eval repository is missing")
	}
	if service.evidence.TrajectorySource == nil {
		return designerrors.NewErrLintRulesMisconfigured("the agent trajectory source is missing")
	}
	return nil
}

// guardPlainChecksPass runs S12's own checks (rules, path, spec file). It returns the cleaned path and true
// only when all pass; otherwise the plain service reports the failure itself.
func (service *testIndexedSpecLintService) guardPlainChecksPass(specPath string) (string, bool) {
	if _, err := design.GuardLintRulesConfigured(service.rules); err != nil {
		return "", false
	}
	cleanSpecPath, err := design.GuardLintSpecPath(specPath)
	if err != nil {
		return "", false
	}
	exists, err := service.specRepository.SpecExists(cleanSpecPath)
	if err != nil || !exists {
		return "", false
	}
	return cleanSpecPath, true
}
