package verify

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/types"
)

// lintBuildStateReader gives S84's lint the project state, and treats "no project yet" as "not built yet".
// Before wave 12, `forge lint` worked in a folder with a spec and no project; this keeps that (S85 E10).
// Any other failure to read the state is still an error.
type lintBuildStateReader struct {
	phaseService types.PhaseService
}

// NewLintBuildStateReader returns the state reader `forge lint` uses: the project state, or an empty state (build
// not done) when there is no project yet.
func NewLintBuildStateReader(phaseService types.PhaseService) types.LintBuildStateReader {
	return lintBuildStateReader{phaseService: phaseService}
}

// CurrentState returns the project state, or an empty state when there is no project.
func (reader lintBuildStateReader) CurrentState() (*sharedmodels.ProjectState, error) {
	state, err := reader.phaseService.CurrentState()
	var projectNotFoundError *sharederrors.ErrProjectNotFound
	if errors.As(err, &projectNotFoundError) {
		return &sharedmodels.ProjectState{}, nil
	}
	return state, err
}

const (
	codeCustomBlock       = "code.custom"
	lintNodeTestDirectory = "tests/nodes/"
	lintNodeTestSuffix    = ".test.ts"
	lintEvalSetFieldStart = "nodes."
	lintEvalSetFieldEnd   = ".verify.eval_set"
	lintAgentArtifactText = "agent trajectories of "
)

// LintNodeTestFilePath is where the build writes the test file of one node ("tests/nodes/draft.test.ts").
func LintNodeTestFilePath(nodeID string) string {
	return lintNodeTestDirectory + nodeID + lintNodeTestSuffix
}

// LintEvalSetPath is the eval set path of an llm node. A path the spec chose must stay inside the project
// folder and end in .jsonl, or it is a bad input (exit 2).
func LintEvalSetPath(node designmodels.SpecNode) (string, error) {
	chosenPath := node.Verify.Evals
	if chosenPath == "" {
		return EvalSetPath(node), nil
	}
	if isEscapingProjectPath(chosenPath) || !strings.HasSuffix(chosenPath, evalSetFileSuffix) {
		field := lintEvalSetFieldStart + node.ID + lintEvalSetFieldEnd
		return "", sharederrors.NewErrInvalidInput(field, "must be a relative .jsonl path inside the project")
	}
	return chosenPath, nil
}

// IsBuildDone says whether the build passed and its newest build_compiled gate was approved.
func IsBuildDone(state *sharedmodels.ProjectState) bool {
	if state == nil || state.Phases[sharedmodels.PhaseBuild].Status != sharedmodels.PhaseStatusPassed {
		return false
	}
	for index := len(state.Gates) - 1; index >= 0; index-- {
		if state.Gates[index].Gate == sharedmodels.GateBuildCompiled {
			return state.Gates[index].Decision == sharedmodels.GateDecisionApproved
		}
	}
	return false
}

// IsVerifyPassed says whether the verify phase passed for the current build.
func IsVerifyPassed(state *sharedmodels.ProjectState) bool {
	if state == nil {
		return false
	}
	return state.Phases[sharedmodels.PhaseVerify].Status == sharedmodels.PhaseStatusPassed
}

// LintNodeHasVerifyBlock says whether a node has any verify content.
func LintNodeHasVerifyBlock(verify designmodels.NodeVerify) bool {
	return len(verify.Fixtures) > 0 || len(verify.Assert) > 0 || verify.Evals != "" ||
		verify.Rubric != "" || len(verify.ContractTests) > 0 || len(verify.Mutants) > 0
}

// LintTestEvidence holds the readers the index needs. It is built once by the constructor.
type LintTestEvidence struct {
	ProjectFileStore types.FileStore
	EvalRepository   types.EvalRepository
	TrajectorySource types.AgentTrajectorySource
}

// BuildLintTestIndex maps every covered success criterion to the ids of the nodes that really have tests.
// It returns the index and how many nodes were counted without reading their layer-two artifacts.
func BuildLintTestIndex(spec *designmodels.WorkflowSpec, evidence LintTestEvidence, checkLayerTwoArtifacts bool) (map[string][]string, int, error) {
	idsByCriterion := map[string]map[string]bool{}
	pendingCount := 0

	for _, node := range spec.Nodes {
		// Every covered criterion is a key, even when it gets no test id.
		addCoveredCriterionKeys(idsByCriterion, node)
		if len(node.Covers) == 0 || !LintNodeHasVerifyBlock(node.Verify) {
			continue
		}
		isTested, isPending, err := evidence.checkNodeEvidence(spec, node, checkLayerTwoArtifacts)
		if err != nil {
			return nil, 0, err
		}
		if isPending {
			pendingCount++
		}
		if !isTested {
			continue
		}
		for _, criterionID := range node.Covers {
			idsByCriterion[criterionID][design.NodeTestCoverPrefix+node.ID] = true
		}
	}
	return sortedLintTestIndex(idsByCriterion), pendingCount, nil
}

// addCoveredCriterionKeys makes every criterion the node covers a key, even when it gets no test id.
func addCoveredCriterionKeys(idsByCriterion map[string]map[string]bool, node designmodels.SpecNode) {
	for _, criterionID := range node.Covers {
		if idsByCriterion[criterionID] == nil {
			idsByCriterion[criterionID] = map[string]bool{}
		}
	}
}

// checkNodeEvidence decides whether one node counts as tested (isTested) and whether it was only counted
// without a read (isPending). Layer-two kinds count without a read until verify has passed, because
// verify's own layer two creates those artifacts.
func (evidence LintTestEvidence) checkNodeEvidence(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, checkLayerTwoArtifacts bool) (isTested bool, isPending bool, err error) {
	if isLayerTwoKind(node.Kind) && !checkLayerTwoArtifacts {
		return true, true, nil
	}
	hasEvidence, err := evidence.nodeHasTestEvidence(spec, node)
	return hasEvidence, false, err
}

// isLayerTwoKind says whether the tests of this node kind are made by verify's layer two.
func isLayerTwoKind(kind string) bool {
	return kind == designmodels.NodeKindLLM || kind == designmodels.NodeKindAgent || kind == designmodels.NodeKindBranch
}

// sortedLintTestIndex turns the id sets into sorted lists. Every list is non-nil.
func sortedLintTestIndex(idsByCriterion map[string]map[string]bool) map[string][]string {
	index := map[string][]string{}
	for criterionID, idSet := range idsByCriterion {
		ids := []string{}
		for testID := range idSet {
			ids = append(ids, testID)
		}
		sort.Strings(ids)
		index[criterionID] = ids
	}
	return index
}

// nodeHasTestEvidence picks the evidence check for the node's kind.
func (evidence LintTestEvidence) nodeHasTestEvidence(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (bool, error) {
	switch node.Kind {
	case designmodels.NodeKindLLM:
		return evidence.hasEvalCases(node)
	case designmodels.NodeKindAgent:
		return evidence.hasAgentTrajectory(spec, node)
	case designmodels.NodeKindBranch:
		return evidence.hasEdgeTests(spec, node)
	}
	for _, kind := range build.NodeKindsWithTestFiles() {
		if kind == node.Kind {
			found, err := evidence.hasNodeTestFile(node)
			if found || err != nil {
				return found, err
			}
			if HasN8nBlockCases(spec, node) {
				return true, nil
			}
			return evidence.hasPythonSharedCases(spec, node)
		}
	}
	return false, nil
}

// HasN8nBlockCases reports whether a node of an n8n product is tested by its block's shared cases: n8n builds no node
// test files (L1 is not one of its layers); its block nodes are tested by the block's positive cases.json cases, which
// run against the n8n writer in the pinned n8n container. code.custom is not: its generic cases do not test the
// node's own code.
func HasN8nBlockCases(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) bool {
	if spec.Target == nil || !strings.EqualFold(strings.TrimSpace(spec.Target.Framework), intakemodels.FrameworkN8n) {
		return false
	}
	if node.Block == "" || node.Block == codeCustomBlock {
		return false
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil || !catalogue.FrameworkSupports(intakemodels.FrameworkN8n, node.Block) {
		return false
	}
	return blockHasPositiveCase(catalogue, node.Block)
}

// blockHasPositiveCase reports whether the block's cases.json holds a case that expects no error.
func blockHasPositiveCase(catalogue definitions.BlockCatalogue, blockName string) bool {
	raw, err := catalogue.File(blockName, "cases.json")
	if err != nil {
		return false
	}
	var document struct {
		Cases []struct {
			ExpectError string `json:"expect_error"`
		} `json:"cases"`
	}
	if json.Unmarshal(raw, &document) != nil {
		return false
	}
	for _, testCase := range document.Cases {
		if testCase.ExpectError == "" {
			return true
		}
	}
	return false
}

// hasNodeTestFile checks the generated test file of a node.
func (evidence LintTestEvidence) hasNodeTestFile(node designmodels.SpecNode) (bool, error) {
	return evidence.fileExists(LintNodeTestFilePath(node.ID))
}

// hasPythonSharedCases checks the shared node cases of a directly built Python-family product. A bare fixture or
// mutant name resolves to exports/<framework>/tests/fixtures/<node>/{cases,mutants}/<name>.json.
func (evidence LintTestEvidence) hasPythonSharedCases(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (bool, error) {
	productPrefix, ok := pythonProductPrefix(spec)
	if !ok {
		return false, nil
	}
	found, err := evidence.hasFixtureCases(productPrefix, node)
	if found || err != nil {
		return found, err
	}
	return evidence.hasMutantCases(productPrefix, node)
}

// pythonProductPrefix returns the export folder prefix of a Python-family target.
func pythonProductPrefix(spec *designmodels.WorkflowSpec) (string, bool) {
	if spec.Target == nil {
		return "", false
	}
	framework := strings.ToLower(strings.TrimSpace(spec.Target.Framework))
	if framework != intakemodels.FrameworkPython && framework != intakemodels.FrameworkCrewAI && framework != intakemodels.FrameworkLangGraph {
		return "", false
	}
	return compiletarget.ExportDirectoryOf(framework) + "/", true
}

// hasFixtureCases checks that one of the node's fixture files exists under productPrefix.
func (evidence LintTestEvidence) hasFixtureCases(productPrefix string, node designmodels.SpecNode) (bool, error) {
	for _, entry := range node.Verify.Fixtures {
		path := ""
		if node.Kind == designmodels.NodeKindAction {
			path = build.PythonActionCasePath(node.ID, entry)
		} else {
			fixture := build.ResolveFixtureEntry(node.ID, "cases", entry)
			if fixture.Problem == "" {
				path = fixture.Path
			}
		}
		if path == "" {
			continue
		}
		found, err := evidence.fileExists(productPrefix + path)
		if found || err != nil {
			return found, err
		}
	}
	return false, nil
}

// hasMutantCases checks that one of the node's mutant files exists under productPrefix.
func (evidence LintTestEvidence) hasMutantCases(productPrefix string, node designmodels.SpecNode) (bool, error) {
	for _, entry := range node.Verify.Mutants {
		fixture := build.ResolveFixtureEntry(node.ID, "mutants", entry)
		if fixture.Problem != "" || fixture.Path == "" {
			continue
		}
		found, err := evidence.fileExists(productPrefix + fixture.Path)
		if found || err != nil {
			return found, err
		}
	}
	return false, nil
}

// fileExists checks one project file. A failing check is a load error naming the file.
func (evidence LintTestEvidence) fileExists(filePath string) (bool, error) {
	exists, err := evidence.ProjectFileStore.FileExists(filePath)
	if err != nil {
		return false, wrapLintEvidenceError(filePath, err)
	}
	return exists, nil
}

// hasEvalCases checks that the eval set of an llm node has at least one case.
func (evidence LintTestEvidence) hasEvalCases(node designmodels.SpecNode) (bool, error) {
	evalPath, err := LintEvalSetPath(node)
	if err != nil {
		return false, err
	}
	cases, err := evidence.EvalRepository.FindEvalCases(evalPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, wrapLintEvidenceError(evalPath, err)
	}
	return len(cases) > 0, nil
}

// hasAgentTrajectory checks for one trajectory of an agent node that was recorded without an infra failure.
func (evidence LintTestEvidence) hasAgentTrajectory(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (bool, error) {
	trajectories, err := evidence.TrajectorySource.CollectTrajectories(context.Background(), spec, node)
	if err != nil {
		return false, wrapLintEvidenceError(lintAgentArtifactText+node.ID, err)
	}
	for _, trajectory := range trajectories {
		if trajectory.InfraReason == "" {
			return true, nil
		}
	}
	return false, nil
}

// hasEdgeTests checks that a branch node has an outgoing edge and an edge test file for every one.
func (evidence LintTestEvidence) hasEdgeTests(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (bool, error) {
	foundOutgoingEdge := false
	for _, edge := range spec.Edges {
		if edge[0] != node.ID {
			continue
		}
		foundOutgoingEdge = true
		exists, err := evidence.fileExists(build.EdgeTestFilePath(edge[0], edge[1]))
		if err != nil || !exists {
			return false, err
		}
	}
	return foundOutgoingEdge, nil
}

// wrapLintEvidenceError keeps an error that already has an exit code, and wraps any other as a load error.
func wrapLintEvidenceError(artifact string, err error) error {
	var exitCoder types.ExitCoder
	if errors.As(err, &exitCoder) {
		return err
	}
	return designerrors.NewErrLoadingLintInput(artifact, err)
}
