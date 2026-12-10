package design

import (
	"errors"
	"io/fs"
	"log/slog"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/lintrules"
)

// lintIntentArtifact names intent.yaml in lint load errors.
const lintIntentArtifact = "intent.yaml"

// SpecLintService runs the L0 lint rules on a workflow spec (`forge lint`).
type SpecLintService interface {
	// LintSpec lints the spec at specPath (relative to the .forge folder). When some finding is an error,
	// it returns the full report together with ErrLintFailed.
	LintSpec(specPath string) (designmodels.LintReport, error)
}

type specLintService struct {
	specRepository     designrepositories.SpecRepository
	intentRepository   intakerepositories.IntentRepository
	researchRepository researchrepositories.ResearchRepository
	rules              []lintrules.Rule
	clock              func() time.Time
	logger             *slog.Logger
}

// NewSpecLintService is the factory for SpecLintService. The rules are given here, so the wiring decides
// which rules run; all three repositories work on the .forge store.
func NewSpecLintService(
	specRepository designrepositories.SpecRepository,
	intentRepository intakerepositories.IntentRepository,
	researchRepository researchrepositories.ResearchRepository,
	rules []lintrules.Rule,
	clock func() time.Time,
	logger *slog.Logger,
) SpecLintService {
	return &specLintService{
		specRepository:     specRepository,
		intentRepository:   intentRepository,
		researchRepository: researchRepository,
		rules:              rules,
		clock:              clock,
		logger:             logger,
	}
}

// LintSpec checks the spec at specPath with every rule and returns one sorted report.
func (service *specLintService) LintSpec(specPath string) (designmodels.LintReport, error) {
	// 1. Check the rule list: no rules, or one id twice, is a setup mistake and never a pass.
	sortedRules, err := GuardLintRulesConfigured(service.rules)
	if err != nil {
		service.logger.Error("lint rules are misconfigured", "error", err)
		return designmodels.LintReport{}, err
	}

	// 2. Check that the path stays inside the .forge folder.
	cleanSpecPath, err := GuardLintSpecPath(specPath)
	if err != nil {
		return designmodels.LintReport{}, err
	}

	// 3. Make sure there is a spec file to lint.
	if err := service.guardLintSpecExists(cleanSpecPath); err != nil {
		return designmodels.LintReport{}, err
	}

	// 4. Load the spec, the intent and the claims into one rule input.
	input, err := service.loadLintInput(cleanSpecPath)
	if err != nil {
		return designmodels.LintReport{}, err
	}

	// 5. Run every rule in id order, then sort what they found.
	findings := runLintRules(sortedRules, input)
	sortLintFindings(findings)

	// 6. Build the report: it passes only when no finding is an error.
	errorCount := countLintErrors(findings)
	report := designmodels.LintReport{
		SpecPath: cleanSpecPath,
		Findings: findings,
		RulesRun: len(sortedRules),
		Passed:   errorCount == 0,
	}
	service.logger.Info("spec linted", "spec", cleanSpecPath, "rules", report.RulesRun,
		"errors", errorCount, "warnings", len(findings)-errorCount)

	// 7. Error findings fail the run, but the caller still gets the full report to print.
	if errorCount > 0 {
		return report, designerrors.NewErrLintFailed(cleanSpecPath, errorCount)
	}
	return report, nil
}

// loadLintInput loads everything the rules may read. Cost and test index are filled by later specs.
func (service *specLintService) loadLintInput(specPath string) (lintrules.LintInput, error) {
	spec, err := service.loadSpecForLint(specPath)
	if err != nil {
		return lintrules.LintInput{}, err
	}
	intent, err := service.loadIntentForLint()
	if err != nil {
		return lintrules.LintInput{}, err
	}
	claims, err := service.loadClaimsForLint()
	if err != nil {
		return lintrules.LintInput{}, err
	}

	return lintrules.LintInput{
		Spec:      spec,
		Intent:    intent,
		Claims:    claims,
		Now:       service.clock(),
		CostKnown: false,
		TestIndex: map[string][]string{},
	}, nil
}

// loadSpecForLint reads the spec. A nil spec without an error is a load failure too.
func (service *specLintService) loadSpecForLint(specPath string) (*designmodels.WorkflowSpec, error) {
	spec, err := service.specRepository.FindSpec(specPath)
	if err != nil {
		service.logger.Error("loading the spec for lint failed", "spec", specPath, "error", err)
		return nil, ClassifyLintLoadError(specPath, err)
	}
	if spec == nil {
		service.logger.Error("loading the spec for lint returned no data", "spec", specPath)
		return nil, designerrors.NewErrLoadingLintInput(specPath, nil)
	}
	return spec, nil
}

// loadIntentForLint reads intent.yaml. A missing file is not an error: the rules get a nil intent.
func (service *specLintService) loadIntentForLint() (*intakemodels.IntentContract, error) {
	intent, err := service.intentRepository.FindIntent()
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		service.logger.Error("loading the intent for lint failed", "error", err)
		return nil, ClassifyLintLoadError(lintIntentArtifact, err)
	}
	return intent, nil
}

// loadClaimsForLint reads the research claims. A missing file gives an empty list, not an error.
func (service *specLintService) loadClaimsForLint() ([]researchmodels.Claim, error) {
	claims, err := service.researchRepository.FindClaims()
	if err != nil {
		service.logger.Error("loading the claims for lint failed", "error", err)
		return nil, ClassifyLintLoadError(researchrepositories.ResearchClaimsFile, err)
	}
	// FindClaims never returns nil today; the guard stays so rules always see a non-nil list,
	// even if a later repository (or a test fake) returns nil.
	if claims == nil {
		return []researchmodels.Claim{}, nil
	}
	return claims, nil
}

// ClassifyLintLoadError sorts a load failure into one of three groups (R06). An error that already knows
// its exit code is returned unchanged; a decode error means the file is malformed (exit 2);
// anything else is a load failure (exit 1). It does not log.
func ClassifyLintLoadError(artifact string, err error) error {
	var exitCoder sharederrors.ExitCoder
	if errors.As(err, &exitCoder) {
		return err
	}
	var intentDecodeError *intakerepositories.IntentDecodeError
	var specDecodeError *designrepositories.SpecDecodeError
	if errors.As(err, &intentDecodeError) || errors.As(err, &specDecodeError) {
		return designerrors.NewErrLintInputMalformed(artifact, err)
	}
	return designerrors.NewErrLoadingLintInput(artifact, err)
}

// runLintRules runs the rules in the given order and collects every finding, normalised (R09).
// The list is never nil, so a clean report prints "findings": [].
func runLintRules(rules []lintrules.Rule, input lintrules.LintInput) []designmodels.LintFinding {
	findings := []designmodels.LintFinding{}
	for _, rule := range rules {
		for _, finding := range rule.Check(input) {
			findings = append(findings, normaliseLintFinding(rule.ID(), finding))
		}
	}
	return findings
}

// normaliseLintFinding fails closed on an unknown severity (it becomes an error)
// and fills a blank rule id with the id of the rule that found it.
func normaliseLintFinding(ruleID string, finding designmodels.LintFinding) designmodels.LintFinding {
	if finding.Severity != designmodels.LintSeverityError && finding.Severity != designmodels.LintSeverityWarning {
		finding.Severity = designmodels.LintSeverityError
	}
	if strings.TrimSpace(finding.RuleID) == "" {
		finding.RuleID = ruleID
	}
	return finding
}

// sortLintFindings sorts by rule id, node id, path and message, in byte order.
func sortLintFindings(findings []designmodels.LintFinding) {
	sort.SliceStable(findings, func(first, second int) bool {
		left, right := findings[first], findings[second]
		if left.RuleID != right.RuleID {
			return left.RuleID < right.RuleID
		}
		if left.NodeID != right.NodeID {
			return left.NodeID < right.NodeID
		}
		if left.Path != right.Path {
			return left.Path < right.Path
		}
		return left.Message < right.Message
	})
}

// countLintErrors counts the findings whose severity is error.
func countLintErrors(findings []designmodels.LintFinding) int {
	errorCount := 0
	for _, finding := range findings {
		if finding.Severity == designmodels.LintSeverityError {
			errorCount++
		}
	}
	return errorCount
}
