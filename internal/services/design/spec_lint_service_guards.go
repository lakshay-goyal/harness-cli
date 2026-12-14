package design

import (
	"path"
	"path/filepath"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"
	"harness_cli/internal/validators"
)

// lintFileField is the input field name lint path errors carry (the --file flag).
const lintFileField = "file"

// lintPathOutsideForgeReason is the reason for an absolute path or a path with a ".." segment.
const lintPathOutsideForgeReason = "must stay inside the .forge folder"

// lintPathNotSpecFileReason is the reason for a path that does not name a .yaml or .yml file (".", a folder).
const lintPathNotSpecFileReason = "must name a .yaml or .yml spec file"

// GuardLintSpecPath checks a --file value and returns it cleaned ("./spec.yaml" → "spec.yaml").
// The path must not be blank, must be relative to the .forge folder, and must have no ".." segment,
// because the file store joins paths without a containment check. Control characters (NUL included)
// are refused too, so the path can be shown safely in messages. The cleaned path must end in .yaml or .yml,
// so "." or a folder such as "variants/a" is a bad --file (exit 2), not a failed read (exit 1).
func GuardLintSpecPath(specPath string) (string, error) {
	if err := validators.RequireNotBlank(lintFileField, specPath); err != nil {
		return "", err
	}
	if HasControlCharacter(specPath) {
		return "", sharederrors.NewErrInvalidInput(lintFileField, "must not contain control characters")
	}
	if strings.HasPrefix(specPath, "/") || filepath.IsAbs(specPath) {
		return "", sharederrors.NewErrInvalidInput(lintFileField, lintPathOutsideForgeReason)
	}
	if HasParentFolderSegment(specPath) {
		return "", sharederrors.NewErrInvalidInput(lintFileField, lintPathOutsideForgeReason)
	}
	cleanSpecPath := path.Clean(specPath)
	if !strings.HasSuffix(cleanSpecPath, YAMLFileSuffix) && !strings.HasSuffix(cleanSpecPath, YmlFileSuffix) {
		return "", sharederrors.NewErrInvalidInput(lintFileField, lintPathNotSpecFileReason)
	}
	return cleanSpecPath, nil
}

// GuardLintRulesConfigured returns a copy of the rules sorted by id.
// No rules, a missing (nil) rule, or two rules with the same id is a misconfiguration, never a pass.
func GuardLintRulesConfigured(rules []types.Rule) ([]types.Rule, error) {
	if len(rules) == 0 {
		return nil, designerrors.NewErrLintRulesMisconfigured("no rules were given")
	}
	for _, rule := range rules {
		if rule == nil {
			return nil, designerrors.NewErrLintRulesMisconfigured("a rule in the list is missing")
		}
	}

	sortedRules := append([]types.Rule{}, rules...)
	sort.SliceStable(sortedRules, func(first, second int) bool {
		return sortedRules[first].ID() < sortedRules[second].ID()
	})
	for index := 1; index < len(sortedRules); index++ {
		if sortedRules[index].ID() == sortedRules[index-1].ID() {
			reason := "rule " + lintrules.DisplayName(sortedRules[index].ID()) + " is registered twice"
			return nil, designerrors.NewErrLintRulesMisconfigured(reason)
		}
	}
	return sortedRules, nil
}

// guardLintSpecExists makes sure there is a spec file at specPath. A failing existence check is a
// load failure (exit 1), never "not found" and never a pass.
func (service *specLintService) guardLintSpecExists(specPath string) error {
	exists, err := service.specRepository.SpecExists(specPath)
	if err != nil {
		service.logger.Error("checking for the spec to lint failed", "spec", specPath, "error", err)
		return ClassifyLintLoadError(specPath, err)
	}
	if !exists {
		return designerrors.NewErrLintSpecNotFound(specPath)
	}
	return nil
}
