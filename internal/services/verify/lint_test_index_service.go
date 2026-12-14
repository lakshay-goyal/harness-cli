package verify

import (
	"log/slog"
	"time"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
)

// lintStateArtifact names state.json in lint load errors.
const lintStateArtifact = "state.json"

type testIndexedSpecLintService struct {
	plainService       design.SpecLintService
	specRepository     designrepositories.SpecRepository
	intentRepository   intakerepositories.IntentRepository
	researchRepository researchrepositories.ResearchRepository
	rules              []lintrules.Rule
	clock              func() time.Time
	logger             *slog.Logger
	buildStateReader   LintBuildStateReader
	evidence           LintTestEvidence
}

// NewTestIndexedSpecLintService lints like NewSpecLintService, and after a passed build also gives L0-07 the real test ids.
func NewTestIndexedSpecLintService(
	specRepository designrepositories.SpecRepository,
	intentRepository intakerepositories.IntentRepository,
	researchRepository researchrepositories.ResearchRepository,
	rules []lintrules.Rule,
	clock func() time.Time,
	logger *slog.Logger,
	buildStateReader LintBuildStateReader,
	projectFileStore storage.FileStore, // root = FORGE_PROJECT_DIR (the compiled project)
	evalRepository verifyrepositories.EvalRepository, // S40, on the project and forge stores
	trajectorySource AgentTrajectorySource, // S41 port; NewNoTrajectorySource() gives agent nodes no evidence
) design.SpecLintService {
	return &testIndexedSpecLintService{
		plainService:       design.NewSpecLintService(specRepository, intentRepository, researchRepository, rules, clock, logger),
		specRepository:     specRepository,
		intentRepository:   intentRepository,
		researchRepository: researchRepository,
		rules:              rules,
		clock:              clock,
		logger:             logger,
		buildStateReader:   buildStateReader,
		evidence: LintTestEvidence{
			ProjectFileStore: projectFileStore,
			EvalRepository:   evalRepository,
			TrajectorySource: trajectorySource,
		},
	}
}

// LintSpec lints the spec. After a passed build it first builds the test index from the real test artifacts.
func (service *testIndexedSpecLintService) LintSpec(specPath string) (designmodels.LintReport, error) {
	// 1. Check that every dependency was given.
	if err := service.guardTestIndexDependencies(); err != nil {
		return designmodels.LintReport{}, err
	}

	// 2. Anything S12's checks refuse (rules, path, missing spec) gets S12's own answer.
	cleanSpecPath, canGoOn := service.guardPlainChecksPass(specPath)
	if !canGoOn {
		return service.reportPlainFailure(specPath)
	}

	// 3. Read the project state. A failed read never lints as "before build".
	state, err := service.loadBuildState()
	if err != nil {
		return emptyLintReport(cleanSpecPath), err
	}

	// 4. Before a finished build there are no generated tests: lint exactly like S12.
	if !IsBuildDone(state) {
		return service.plainService.LintSpec(cleanSpecPath)
	}

	// 5. Load the spec and build the test index from the files the build made.
	spec, err := service.loadIndexInputs(cleanSpecPath)
	if err != nil {
		return emptyLintReport(cleanSpecPath), err
	}
	index, pendingCount, err := BuildLintTestIndex(spec, service.evidence, IsVerifyPassed(state))
	if err != nil {
		service.logger.Error("building the lint test index failed", "spec", cleanSpecPath, "error", err)
		return emptyLintReport(cleanSpecPath), err
	}
	service.logIndexCounts(index, pendingCount)

	// 6. Run the rules. With an index they see it; without one they run plain.
	if len(index) == 0 {
		return service.plainService.LintSpec(cleanSpecPath)
	}
	indexedRules := WithTestIndex(service.rules, index)
	return design.NewSpecLintService(service.specRepository, service.intentRepository, service.researchRepository,
		indexedRules, service.clock, service.logger).LintSpec(cleanSpecPath)
}

// reportPlainFailure gives S12's own answer for input its checks refused. If S12 does not fail the same way
// (a check failed only for a moment), lint fails closed instead of passing without a test index.
func (service *testIndexedSpecLintService) reportPlainFailure(specPath string) (designmodels.LintReport, error) {
	report, err := service.plainService.LintSpec(specPath)
	if err == nil {
		service.logger.Error("the plain lint checks gave a different answer the second time", "spec", specPath)
		return emptyLintReport(specPath), designerrors.NewErrLoadingLintInput(specPath, nil)
	}
	return report, err
}

// loadBuildState reads the project state once. A failure or an empty answer is a typed error.
func (service *testIndexedSpecLintService) loadBuildState() (*sharedmodels.ProjectState, error) {
	state, err := service.buildStateReader.CurrentState()
	if err != nil {
		service.logger.Error("reading the project state for lint failed", "error", err)
		return nil, wrapLintEvidenceError(lintStateArtifact, err)
	}
	if state == nil {
		service.logger.Error("reading the project state for lint returned no data")
		return nil, wrapLintEvidenceError(lintStateArtifact, nil)
	}
	return state, nil
}

// loadIndexInputs loads the spec a second time, for the index. A nil spec is a load failure too.
func (service *testIndexedSpecLintService) loadIndexInputs(specPath string) (*designmodels.WorkflowSpec, error) {
	spec, err := service.specRepository.FindSpec(specPath)
	if err != nil {
		service.logger.Error("loading the spec for the lint test index failed", "spec", specPath, "error", err)
		return nil, design.ClassifyLintLoadError(specPath, err)
	}
	if spec == nil {
		service.logger.Error("loading the spec for the lint test index returned no data", "spec", specPath)
		return nil, wrapLintEvidenceError(specPath, nil)
	}
	return spec, nil
}

// logIndexCounts writes one info line with the index counts, never file contents.
func (service *testIndexedSpecLintService) logIndexCounts(index map[string][]string, pendingCount int) {
	testCount := 0
	for _, testIDs := range index {
		testCount += len(testIDs)
	}
	service.logger.Info("lint test index loaded", "criteria", len(index), "tests", testCount, "l2_pending", pendingCount)
}

// emptyLintReport is the report returned with an error: the spec path, no findings (never nil), not passed.
func emptyLintReport(specPath string) designmodels.LintReport {
	return designmodels.LintReport{SpecPath: specPath, Findings: []designmodels.LintFinding{}, Passed: false}
}

// WithTestIndex returns each rule wrapped so it sees the index. It returns the rules unchanged when index is empty.
func WithTestIndex(rules []lintrules.Rule, index map[string][]string) []lintrules.Rule {
	if len(index) == 0 {
		return rules
	}
	wrappedRules := []lintrules.Rule{}
	for _, rule := range rules {
		wrappedRules = append(wrappedRules, testIndexRule{inner: rule, index: index})
	}
	return wrappedRules
}

// testIndexRule wraps one rule and gives it the test index when the input has none.
type testIndexRule struct {
	inner lintrules.Rule
	index map[string][]string
}

// ID is the inner rule's id.
func (rule testIndexRule) ID() string {
	return rule.inner.ID()
}

// Title is the inner rule's title.
func (rule testIndexRule) Title() string {
	return rule.inner.Title()
}

// Check runs the inner rule. An input without an index gets a copy of the stored one, so no rule can edit it.
func (rule testIndexRule) Check(input lintrules.LintInput) []designmodels.LintFinding {
	if len(input.TestIndex) == 0 {
		input.TestIndex = copyLintTestIndex(rule.index)
	}
	return rule.inner.Check(input)
}

// copyLintTestIndex copies the map and every list in it.
func copyLintTestIndex(index map[string][]string) map[string][]string {
	copied := map[string][]string{}
	for criterionID, testIDs := range index {
		copied[criterionID] = append([]string{}, testIDs...)
	}
	return copied
}
