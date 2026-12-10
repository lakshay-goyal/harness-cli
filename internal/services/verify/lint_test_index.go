package verify

import (
	"context"
	"errors"
	"io/fs"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// LintBuildStateReader reads the project state. PhaseService satisfies it.
type LintBuildStateReader interface {
	CurrentState() (*sharedmodels.ProjectState, error)
}

// lintBuildStateReader gives S84's lint the project state, and treats "no project yet" as "not built yet".
// Before wave 12, `forge lint` worked in a folder with a spec and no project; this keeps that (S85 E10).
// Any other failure to read the state is still an error.
type lintBuildStateReader struct {
	phaseService shared.PhaseService
}

// NewLintBuildStateReader returns the state reader `forge lint` uses: the project state, or an empty state (build
// not done) when there is no project yet.
func NewLintBuildStateReader(phaseService shared.PhaseService) LintBuildStateReader {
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
	lintNodeTestDirectory = "tests/nodes/"
	lintNodeTestSuffix    = ".test.ts"
	lintEvalSetFieldStart = "nodes."
	lintEvalSetFieldEnd   = ".verify.eval_set"
	lintAgentArtifactText = "agent trajectories of "
)

// lintNodeTestFilePath is where the build writes the test file of one node ("tests/nodes/draft.test.ts").
func lintNodeTestFilePath(nodeID string) string {
	return lintNodeTestDirectory + nodeID + lintNodeTestSuffix
}

// lintEvalSetPath is the eval set path of an llm node. A path the spec chose must stay inside the project
// folder and end in .jsonl, or it is a bad input (exit 2).
func lintEvalSetPath(node designmodels.SpecNode) (string, error) {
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

// isBuildDone says whether the build passed and its newest build_compiled gate was approved.
func isBuildDone(state *sharedmodels.ProjectState) bool {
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

// isVerifyPassed says whether the verify phase passed for the current build.
func isVerifyPassed(state *sharedmodels.ProjectState) bool {
	if state == nil {
		return false
	}
	return state.Phases[sharedmodels.PhaseVerify].Status == sharedmodels.PhaseStatusPassed
}

// lintNodeHasVerifyBlock says whether a node has any verify content.
func lintNodeHasVerifyBlock(verify designmodels.NodeVerify) bool {
	return len(verify.Fixtures) > 0 || len(verify.Assert) > 0 || verify.Evals != "" ||
		verify.Rubric != "" || len(verify.ContractTests) > 0 || len(verify.Mutants) > 0
}

// lintTestEvidence holds the readers the index needs. It is built once by the constructor.
type lintTestEvidence struct {
	projectFileStore storage.FileStore
	evalRepository   verifyrepositories.EvalRepository
	trajectorySource AgentTrajectorySource
}

// buildLintTestIndex maps every covered success criterion to the ids of the nodes that really have tests.
// It returns the index and how many nodes were counted without reading their layer-two artifacts.
func buildLintTestIndex(spec *designmodels.WorkflowSpec, evidence lintTestEvidence, checkLayerTwoArtifacts bool) (map[string][]string, int, error) {
	idsByCriterion := map[string]map[string]bool{}
	pendingCount := 0

	for _, node := range spec.Nodes {
		// Every covered criterion is a key, even when it gets no test id.
		addCoveredCriterionKeys(idsByCriterion, node)
		if len(node.Covers) == 0 || !lintNodeHasVerifyBlock(node.Verify) {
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
func (evidence lintTestEvidence) checkNodeEvidence(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, checkLayerTwoArtifacts bool) (isTested bool, isPending bool, err error) {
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
func (evidence lintTestEvidence) nodeHasTestEvidence(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (bool, error) {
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
			return evidence.hasNodeTestFile(node)
		}
	}
	return false, nil
}

// hasNodeTestFile checks the generated test file of a node.
func (evidence lintTestEvidence) hasNodeTestFile(node designmodels.SpecNode) (bool, error) {
	return evidence.fileExists(lintNodeTestFilePath(node.ID))
}

// fileExists checks one project file. A failing check is a load error naming the file.
func (evidence lintTestEvidence) fileExists(filePath string) (bool, error) {
	exists, err := evidence.projectFileStore.FileExists(filePath)
	if err != nil {
		return false, wrapLintEvidenceError(filePath, err)
	}
	return exists, nil
}

// hasEvalCases checks that the eval set of an llm node has at least one case.
func (evidence lintTestEvidence) hasEvalCases(node designmodels.SpecNode) (bool, error) {
	evalPath, err := lintEvalSetPath(node)
	if err != nil {
		return false, err
	}
	cases, err := evidence.evalRepository.FindEvalCases(evalPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, wrapLintEvidenceError(evalPath, err)
	}
	return len(cases) > 0, nil
}

// hasAgentTrajectory checks for one trajectory of an agent node that was recorded without an infra failure.
func (evidence lintTestEvidence) hasAgentTrajectory(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (bool, error) {
	trajectories, err := evidence.trajectorySource.CollectTrajectories(context.Background(), spec, node)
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
func (evidence lintTestEvidence) hasEdgeTests(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (bool, error) {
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
	var exitCoder sharederrors.ExitCoder
	if errors.As(err, &exitCoder) {
		return err
	}
	return designerrors.NewErrLoadingLintInput(artifact, err)
}
