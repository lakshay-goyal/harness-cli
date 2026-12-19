package verify_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// lintIndexNode builds one spec node with the given kind, covers and verify block.
func lintIndexNode(nodeID string, kind string, covers []string, nodeVerify designmodels.NodeVerify) designmodels.SpecNode {
	return designmodels.SpecNode{ID: nodeID, Kind: kind, Covers: covers, Verify: nodeVerify}
}

// lintIndexFixtureVerify is a small non-empty verify block.
func lintIndexFixtureVerify() designmodels.NodeVerify {
	return designmodels.NodeVerify{Fixtures: []string{"tests/fixtures/one.json"}}
}

// lintIndexSpec builds a spec from nodes and edges.
func lintIndexSpec(nodes []designmodels.SpecNode, edges [][2]string) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{ID: "lint-index-spec", Nodes: nodes, Edges: edges}
}

// lintIndexPutFile writes one file into a project store or fails the test.
func lintIndexPutFile(t *testing.T, projectStore types.FileStore, filePath string) {
	t.Helper()

	if err := projectStore.WriteFile(filePath, []byte("// generated\n")); err != nil {
		t.Fatalf("could not write %s: %v", filePath, err)
	}
}

// lintIndexPutEvalCases saves count eval cases at filePath through the real eval repository.
func lintIndexPutEvalCases(t *testing.T, projectStore types.FileStore, filePath string, count int) {
	t.Helper()

	cases := []verifymodels.EvalCase{}
	for caseNumber := 0; caseNumber < count; caseNumber++ {
		cases = append(cases, verifymodels.EvalCase{SchemaVersion: 1, ID: "golden-01", NodeID: "draft", Input: []byte(`{}`)})
	}
	repository := verifyrepositories.NewEvalRepository(projectStore, storage.NewMemoryFileStore())
	if err := repository.SaveEvalCases(filePath, cases); err != nil {
		t.Fatalf("could not save eval cases at %s: %v", filePath, err)
	}
}

// lintIndexEvidence builds the evidence readers on a project store and a trajectory source.
func lintIndexEvidence(projectStore types.FileStore, source types.AgentTrajectorySource) verify.LintTestEvidence {
	return verify.LintTestEvidence{
		ProjectFileStore: projectStore,
		EvalRepository:   verifyrepositories.NewEvalRepository(projectStore, storage.NewMemoryFileStore()),
		TrajectorySource: source,
	}
}

// lintIndexGoodTrajectories returns one trajectory that was recorded fine.
func lintIndexGoodTrajectories() []types.AgentTrajectory {
	return []types.AgentTrajectory{{RunID: "run-1", CaseID: "case-1"}}
}

// lintIndexPathFailingStore fails the existence check of one path with ErrDiskFull.
type lintIndexPathFailingStore struct {
	types.FileStore
	failingPath string
}

// FileExists fails for the chosen path only.
func (store lintIndexPathFailingStore) FileExists(relativePath string) (bool, error) {
	if relativePath == store.failingPath {
		return false, testutil.ErrDiskFull
	}
	return store.FileStore.FileExists(relativePath)
}

// lintIndexStateWith builds a state with the given build and verify statuses and gate records.
func lintIndexStateWith(buildStatus sharedmodels.PhaseStatus, verifyStatus sharedmodels.PhaseStatus, gates []sharedmodels.GateRecord) *sharedmodels.ProjectState {
	phases := map[sharedmodels.ProjectPhase]sharedmodels.PhaseRecord{}
	if buildStatus != "" {
		phases[sharedmodels.PhaseBuild] = sharedmodels.PhaseRecord{Status: buildStatus}
	}
	if verifyStatus != "" {
		phases[sharedmodels.PhaseVerify] = sharedmodels.PhaseRecord{Status: verifyStatus}
	}
	return &sharedmodels.ProjectState{Phases: phases, Gates: gates}
}

// lintIndexBuildGate returns one build_compiled gate record with the decision.
func lintIndexBuildGate(decision string) sharedmodels.GateRecord {
	return sharedmodels.GateRecord{Gate: sharedmodels.GateBuildCompiled, Decision: decision, DecidedBy: sharedmodels.GateDeciderVerifier}
}

// lintIndexAssertExitCode checks the error's exit code.
func lintIndexAssertExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	var exitCoder types.ExitCoder
	if !errors.As(err, &exitCoder) || exitCoder.ExitCode() != expectedExitCode {
		t.Errorf("expected an error with exit code %d, got %v", expectedExitCode, err)
	}
}

// T01 (R05, E05): the build is done only for a passed build phase and an approved newest build_compiled gate.
func TestIsBuildDoneNeedsAPassedBuildPhaseAndAnApprovedNewestGate(t *testing.T) {
	approved := lintIndexBuildGate(sharedmodels.GateDecisionApproved)
	rejected := lintIndexBuildGate(sharedmodels.GateDecisionRejected)
	otherGate := sharedmodels.GateRecord{Gate: sharedmodels.GateVariantPicked, Decision: sharedmodels.GateDecisionApproved}
	testCases := []struct {
		name     string
		state    *sharedmodels.ProjectState
		expected bool
	}{
		{name: "passed and approved", state: lintIndexStateWith(sharedmodels.PhaseStatusPassed, "", []sharedmodels.GateRecord{approved}), expected: true},
		{name: "approved after an older rejection", state: lintIndexStateWith(sharedmodels.PhaseStatusPassed, "", []sharedmodels.GateRecord{rejected, approved}), expected: true},
		{name: "pending", state: lintIndexStateWith(sharedmodels.PhaseStatusPending, "", []sharedmodels.GateRecord{approved})},
		{name: "running", state: lintIndexStateWith(sharedmodels.PhaseStatusRunning, "", []sharedmodels.GateRecord{approved})},
		{name: "blocked", state: lintIndexStateWith(sharedmodels.PhaseStatusBlocked, "", []sharedmodels.GateRecord{approved})},
		{name: "stale", state: lintIndexStateWith(sharedmodels.PhaseStatusStale, "", []sharedmodels.GateRecord{approved})},
		{name: "no gate", state: lintIndexStateWith(sharedmodels.PhaseStatusPassed, "", nil)},
		{name: "only gates of other names", state: lintIndexStateWith(sharedmodels.PhaseStatusPassed, "", []sharedmodels.GateRecord{otherGate})},
		{name: "newest gate rejected after an older approval", state: lintIndexStateWith(sharedmodels.PhaseStatusPassed, "", []sharedmodels.GateRecord{approved, rejected})},
		{name: "nil phases", state: &sharedmodels.ProjectState{Gates: []sharedmodels.GateRecord{approved}}},
		{name: "no build entry", state: lintIndexStateWith("", sharedmodels.PhaseStatusPassed, []sharedmodels.GateRecord{approved})},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actual := verify.IsBuildDone(testCase.state); actual != testCase.expected {
				t.Errorf("expected isBuildDone=%v, got %v", testCase.expected, actual)
			}
		})
	}
}

// T20 (R05, E07 of the edge list): an unknown or differently cased decision is never an approval.
func TestIsBuildDoneFailsClosedOnUnknownGateDecisions(t *testing.T) {
	for _, decision := range []string{"Approved", "APPROVED", "ok", ""} {
		t.Run("decision "+decision, func(t *testing.T) {
			state := lintIndexStateWith(sharedmodels.PhaseStatusPassed, "", []sharedmodels.GateRecord{lintIndexBuildGate(decision)})

			if verify.IsBuildDone(state) {
				t.Errorf("expected decision %q not to count as approved", decision)
			}
		})
	}
}

// T20 (R07e): verify counts as passed only with the passed status.
func TestIsVerifyPassedNeedsThePassedStatus(t *testing.T) {
	if !verify.IsVerifyPassed(lintIndexStateWith("", sharedmodels.PhaseStatusPassed, nil)) {
		t.Errorf("expected a passed verify phase to count")
	}
	for _, status := range []sharedmodels.PhaseStatus{sharedmodels.PhaseStatusPending, sharedmodels.PhaseStatusRunning, sharedmodels.PhaseStatusBlocked, sharedmodels.PhaseStatusStale} {
		if verify.IsVerifyPassed(lintIndexStateWith("", status, nil)) {
			t.Errorf("expected verify status %q not to count", status)
		}
	}
	if verify.IsVerifyPassed(&sharedmodels.ProjectState{}) {
		t.Errorf("expected a state without phases not to count")
	}
}

// T02 (R07, R08; E02, E03, E11, E12): the index lists the real test files per criterion, sorted and unique.
func TestBuildLintTestIndexListsRealTestFilesPerCriterion(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	for _, nodeID := range []string{"guard", "alpha", "trig"} {
		lintIndexPutFile(t, projectStore, verify.LintNodeTestFilePath(nodeID))
	}
	spec := lintIndexSpec([]designmodels.SpecNode{
		lintIndexNode("guard", designmodels.NodeKindCheck, []string{"SC1", "SC1"}, lintIndexFixtureVerify()),
		lintIndexNode("publish", designmodels.NodeKindAction, []string{"SC1", "SC3"}, lintIndexFixtureVerify()), // file missing
		lintIndexNode("alpha", designmodels.NodeKindTransform, []string{"SC1"}, lintIndexFixtureVerify()),
		lintIndexNode("alpha", designmodels.NodeKindTransform, []string{"SC1"}, lintIndexFixtureVerify()), // same id twice
		lintIndexNode("trig", designmodels.NodeKindTrigger, []string{"SC2"}, lintIndexFixtureVerify()),
	}, nil)

	index, pendingCount, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(projectStore, verify.NewNoTrajectorySource()), true)

	expected := map[string][]string{"SC1": {"L1:alpha", "L1:guard"}, "SC2": {"L1:trig"}, "SC3": {}}
	if err != nil || pendingCount != 0 || !reflect.DeepEqual(index, expected) {
		t.Errorf("expected %v with 0 pending and no error, got %v, %d, %v", expected, index, pendingCount, err)
	}
	if index["SC3"] == nil {
		t.Errorf("expected SC3 to be an empty non-nil list")
	}
}

// T02 (R08): a criterion without a test id marshals as [] and never as null.
func TestBuildLintTestIndexKeepsAnEmptyListForACriterionWithoutATest(t *testing.T) {
	spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("publish", designmodels.NodeKindAction, []string{"SC1"}, lintIndexFixtureVerify())}, nil)

	index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(storage.NewMemoryFileStore(), verify.NewNoTrajectorySource()), true)

	if err != nil || len(index) != 1 || index["SC1"] == nil || len(index["SC1"]) != 0 {
		t.Errorf("expected one key SC1 with an empty non-nil list, got %#v, %v", index, err)
	}
}

// T03 (R07; E33): nodes without a verify block, and kinds without evidence, give no id but keep the key.
func TestBuildLintTestIndexIgnoresNodesWithoutAVerifyBlockAndUnknownKinds(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	for _, nodeID := range []string{"bare", "odd"} {
		lintIndexPutFile(t, projectStore, verify.LintNodeTestFilePath(nodeID))
	}
	lintIndexPutEvalCases(t, projectStore, "evals/ghost/cases.jsonl", 1)
	spec := lintIndexSpec([]designmodels.SpecNode{
		lintIndexNode("bare", designmodels.NodeKindAction, []string{"SC1"}, designmodels.NodeVerify{}),
		lintIndexNode("odd", "mystery", []string{"SC2"}, lintIndexFixtureVerify()),
		lintIndexNode("ghost", designmodels.NodeKindLLM, []string{"SC3"}, designmodels.NodeVerify{}),
	}, nil)

	index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(projectStore, verify.NewNoTrajectorySource()), true)

	expected := map[string][]string{"SC1": {}, "SC2": {}, "SC3": {}}
	if err != nil || !reflect.DeepEqual(index, expected) {
		t.Errorf("expected %v, got %v, %v", expected, index, err)
	}
}

// T03a (R07b; E22, E23): an llm node counts with at least one eval case, at the default or the chosen path.
func TestBuildLintTestIndexCountsAnLLMNodeWithEvalCases(t *testing.T) {
	testCases := []struct {
		name     string
		verify   designmodels.NodeVerify
		prepare  func(t *testing.T, projectStore types.FileStore)
		expected []string
	}{
		{name: "default path with cases", verify: lintIndexFixtureVerify(), expected: []string{"L1:draft"},
			prepare: func(t *testing.T, projectStore types.FileStore) {
				t.Helper()

				lintIndexPutEvalCases(t, projectStore, "evals/draft/cases.jsonl", 2)
			}},
		{name: "custom path with cases", verify: designmodels.NodeVerify{Evals: "tests/evals/draft.jsonl"}, expected: []string{"L1:draft"},
			prepare: func(t *testing.T, projectStore types.FileStore) {
				t.Helper()

				lintIndexPutEvalCases(t, projectStore, "tests/evals/draft.jsonl", 1)
			}},
		{name: "custom path set but only the default file exists", verify: designmodels.NodeVerify{Evals: "tests/evals/draft.jsonl"}, expected: []string{},
			prepare: func(t *testing.T, projectStore types.FileStore) {
				t.Helper()

				lintIndexPutEvalCases(t, projectStore, "evals/draft/cases.jsonl", 2)
			}},
		{name: "file missing", verify: lintIndexFixtureVerify(), expected: []string{}, prepare: func(t *testing.T, projectStore types.FileStore) {
			t.Helper()
		}},
		{name: "file with zero cases", verify: lintIndexFixtureVerify(), expected: []string{},
			prepare: func(t *testing.T, projectStore types.FileStore) {
				t.Helper()

				lintIndexPutFile(t, projectStore, "evals/draft/cases.jsonl")
				if err := projectStore.WriteFile("evals/draft/cases.jsonl", []byte("\n\n")); err != nil {
					t.Fatalf("could not write the empty eval set: %v", err)
				}
			}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectStore := storage.NewMemoryFileStore()
			testCase.prepare(t, projectStore)
			spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("draft", designmodels.NodeKindLLM, []string{"SC2"}, testCase.verify)}, nil)

			index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(projectStore, verify.NewNoTrajectorySource()), true)

			if err != nil || !reflect.DeepEqual(index, map[string][]string{"SC2": testCase.expected}) {
				t.Errorf("expected SC2 %v, got %v, %v", testCase.expected, index, err)
			}
		})
	}
}

// T03b (R07b, R09; E24, E25): a bad eval set path is exit 2, a corrupt eval set is exit 1 with the path.
func TestBuildLintTestIndexRejectsABadEvalSetPathAndACorruptEvalSet(t *testing.T) {
	for _, badPath := range []string{"../x.jsonl", "/etc/x.jsonl", "evals/draft/cases.json"} {
		t.Run("path "+badPath, func(t *testing.T) {
			spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("draft", designmodels.NodeKindLLM, []string{"SC2"}, designmodels.NodeVerify{Evals: badPath})}, nil)

			index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(storage.NewMemoryFileStore(), verify.NewNoTrajectorySource()), true)

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != "nodes.draft.verify.eval_set" {
				t.Errorf("expected ErrInvalidInput for nodes.draft.verify.eval_set, got %v", err)
			}
			lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInvalidInput)
			if len(index) != 0 {
				t.Errorf("expected no index with an error, got %v", index)
			}
		})
	}

	t.Run("corrupt eval set", func(t *testing.T) {
		projectStore := storage.NewMemoryFileStore()
		lintIndexPutFile(t, projectStore, "evals/draft/cases.jsonl") // "// generated" is not a JSON object
		spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("draft", designmodels.NodeKindLLM, []string{"SC2"}, lintIndexFixtureVerify())}, nil)

		_, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(projectStore, verify.NewNoTrajectorySource()), true)

		var loadingError *designerrors.ErrLoadingLintInput
		var decodeError *verifyrepositories.EvalDecodeError
		if !errors.As(err, &loadingError) || loadingError.Artifact != "evals/draft/cases.jsonl" || !errors.As(err, &decodeError) {
			t.Errorf("expected ErrLoadingLintInput for evals/draft/cases.jsonl with the decode error kept, got %v", err)
		}
		lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
	})
}

// T24 (R07b; E31): lintEvalSetPath keeps the default, and rejects absolute, parent and non-jsonl paths.
func TestLintEvalSetPathUsesTheDefaultAndRejectsBadPaths(t *testing.T) {
	defaultPath, defaultErr := verify.LintEvalSetPath(designmodels.SpecNode{ID: "draft"})
	customPath, customErr := verify.LintEvalSetPath(designmodels.SpecNode{ID: "draft", Verify: designmodels.NodeVerify{Evals: "tests/evals/draft.jsonl"}})

	if defaultErr != nil || defaultPath != "evals/draft/cases.jsonl" || defaultPath != verify.EvalSetPath(designmodels.SpecNode{ID: "draft"}) {
		t.Errorf("expected the S40 default path, got %q, %v", defaultPath, defaultErr)
	}
	if customErr != nil || customPath != "tests/evals/draft.jsonl" {
		t.Errorf("expected the custom path, got %q, %v", customPath, customErr)
	}
	for _, badPath := range []string{"/abs/x.jsonl", "a/../x.jsonl", `..\\x.jsonl`, `\\x.jsonl`, "evals/x.txt", "evals/x"} {
		_, err := verify.LintEvalSetPath(designmodels.SpecNode{ID: "draft", Verify: designmodels.NodeVerify{Evals: badPath}})
		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInput) || invalidInput.Field != "nodes.draft.verify.eval_set" {
			t.Errorf("expected ErrInvalidInput for %q, got %v", badPath, err)
		}
	}
}

// T03c (R07c, R09; E26, E27, E28): an agent node counts with one clean trajectory.
func TestBuildLintTestIndexCountsAnAgentNodeWithATrajectory(t *testing.T) {
	testCases := []struct {
		name         string
		source       types.AgentTrajectorySource
		expected     []string
		expectedFail bool
	}{
		{name: "one good trajectory", source: &trajectoryFakeSource{trajectories: lintIndexGoodTrajectories()}, expected: []string{"L1:triage"}},
		{name: "good one among infra failures", source: &trajectoryFakeSource{trajectories: []types.AgentTrajectory{{InfraReason: "crash"}, {RunID: "ok"}}}, expected: []string{"L1:triage"}},
		{name: "no trajectory source", source: verify.NewNoTrajectorySource(), expected: []string{}},
		{name: "only infra trajectories", source: &trajectoryFakeSource{trajectories: []types.AgentTrajectory{{InfraReason: "crash"}}}, expected: []string{}},
		{name: "source fails", source: &trajectoryFakeSource{err: testutil.ErrDiskFull}, expectedFail: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("triage", designmodels.NodeKindAgent, []string{"SC4"}, lintIndexFixtureVerify())}, nil)

			index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(storage.NewMemoryFileStore(), testCase.source), true)

			if testCase.expectedFail {
				var loadingError *designerrors.ErrLoadingLintInput
				if !errors.As(err, &loadingError) || loadingError.Artifact != "agent trajectories of triage" || !errors.Is(err, testutil.ErrDiskFull) {
					t.Errorf("expected ErrLoadingLintInput for the agent trajectories with the cause kept, got %v", err)
				}
				lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
				return
			}
			if err != nil || !reflect.DeepEqual(index, map[string][]string{"SC4": testCase.expected}) {
				t.Errorf("expected SC4 %v, got %v, %v", testCase.expected, index, err)
			}
		})
	}
}

// T03d (R07d; E29-E32, E36): a branch node counts only when it has an outgoing edge and every edge has its test file.
func TestBuildLintTestIndexCountsABranchNodeOnlyWhenEveryEdgeHasATestFile(t *testing.T) {
	testCases := []struct {
		name     string
		edges    [][2]string
		files    [][2]string
		expected []string
	}{
		{name: "both edge tests exist", edges: [][2]string{{"route", "a"}, {"route", "b"}}, files: [][2]string{{"route", "a"}, {"route", "b"}}, expected: []string{"L1:route"}},
		{name: "one edge test missing", edges: [][2]string{{"route", "a"}, {"route", "b"}}, files: [][2]string{{"route", "a"}}, expected: []string{}},
		{name: "no outgoing edge", edges: [][2]string{{"a", "route"}}, files: [][2]string{{"a", "route"}}, expected: []string{}},
		{name: "stale edge test for a removed edge is ignored", edges: [][2]string{{"route", "a"}}, files: [][2]string{{"route", "a"}, {"route", "gone"}}, expected: []string{"L1:route"}},
		{name: "duplicate edges", edges: [][2]string{{"route", "a"}, {"route", "a"}}, files: [][2]string{{"route", "a"}}, expected: []string{"L1:route"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			projectStore := storage.NewMemoryFileStore()
			for _, edge := range testCase.files {
				lintIndexPutFile(t, projectStore, build.EdgeTestFilePath(edge[0], edge[1]))
			}
			spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("route", designmodels.NodeKindBranch, []string{"SC5"}, lintIndexFixtureVerify())}, testCase.edges)

			index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(projectStore, verify.NewNoTrajectorySource()), true)

			if err != nil || !reflect.DeepEqual(index, map[string][]string{"SC5": testCase.expected}) {
				t.Errorf("expected SC5 %v, got %v, %v", testCase.expected, index, err)
			}
		})
	}
}

// lintIndexCountingEvalRepository counts the eval set reads and then passes them on.
type lintIndexCountingEvalRepository struct {
	types.EvalRepository
	readPaths []string
}

// FindEvalCases records the path and asks the repository inside.
func (repository *lintIndexCountingEvalRepository) FindEvalCases(projectRelativePath string) ([]verifymodels.EvalCase, error) {
	repository.readPaths = append(repository.readPaths, projectRelativePath)
	return repository.EvalRepository.FindEvalCases(projectRelativePath)
}

// T03e (R07e; E34, E35, E36): layer-two artifacts are read only once verify has passed.
func TestBuildLintTestIndexChecksLayerTwoArtifactsOnlyAfterVerifyPassed(t *testing.T) {
	buildSpec := func() *designmodels.WorkflowSpec {
		return lintIndexSpec([]designmodels.SpecNode{
			lintIndexNode("draft", designmodels.NodeKindLLM, []string{"SC2"}, lintIndexFixtureVerify()),
			lintIndexNode("triage", designmodels.NodeKindAgent, []string{"SC4"}, lintIndexFixtureVerify()),
			lintIndexNode("route", designmodels.NodeKindBranch, []string{"SC5"}, lintIndexFixtureVerify()),
			lintIndexNode("guard", designmodels.NodeKindCheck, []string{"SC1"}, lintIndexFixtureVerify()),
		}, [][2]string{{"route", "guard"}})
	}

	for _, verifyStatus := range []sharedmodels.PhaseStatus{sharedmodels.PhaseStatusPending, sharedmodels.PhaseStatusRunning, sharedmodels.PhaseStatusStale, sharedmodels.PhaseStatusBlocked} {
		t.Run("verify "+string(verifyStatus), func(t *testing.T) {
			countingStore := &lintCountingFileStore{FileStore: storage.NewMemoryFileStore()}
			lintIndexPutFile(t, countingStore, verify.LintNodeTestFilePath("guard"))
			evalRepository := &lintIndexCountingEvalRepository{EvalRepository: verifyrepositories.NewEvalRepository(countingStore, storage.NewMemoryFileStore())}
			source := &trajectoryFakeSource{}
			evidence := verify.LintTestEvidence{ProjectFileStore: countingStore, EvalRepository: evalRepository, TrajectorySource: source}
			countingStore.touchedPaths = nil

			index, pendingCount, err := verify.BuildLintTestIndex(buildSpec(), evidence, verify.IsVerifyPassed(lintIndexStateWith(sharedmodels.PhaseStatusPassed, verifyStatus, nil)))

			expected := map[string][]string{"SC1": {"L1:guard"}, "SC2": {"L1:draft"}, "SC4": {"L1:triage"}, "SC5": {"L1:route"}}
			if err != nil || pendingCount != 3 || !reflect.DeepEqual(index, expected) {
				t.Errorf("expected %v with 3 pending, got %v, %d, %v", expected, index, pendingCount, err)
			}
			if len(evalRepository.readPaths) != 0 || source.calls != 0 {
				t.Errorf("expected no eval read and no trajectory call, got %v and %d", evalRepository.readPaths, source.calls)
			}
			for _, touchedPath := range countingStore.touchedPaths {
				if strings.HasPrefix(touchedPath, "evals/") || strings.HasPrefix(touchedPath, "tests/edges/") {
					t.Errorf("expected no read of %s before verify passed", touchedPath)
				}
			}
		})
	}

	t.Run("verify passed", func(t *testing.T) {
		projectStore := storage.NewMemoryFileStore()
		lintIndexPutFile(t, projectStore, verify.LintNodeTestFilePath("guard"))

		index, pendingCount, err := verify.BuildLintTestIndex(buildSpec(), lintIndexEvidence(projectStore, verify.NewNoTrajectorySource()), true)

		expected := map[string][]string{"SC1": {"L1:guard"}, "SC2": {}, "SC4": {}, "SC5": {}}
		if err != nil || pendingCount != 0 || !reflect.DeepEqual(index, expected) {
			t.Errorf("expected %v with 0 pending, got %v, %d, %v", expected, index, pendingCount, err)
		}
	})

	for _, checkLayerTwo := range []bool{false, true} {
		t.Run(fmt.Sprintf("deleted node test file, check layer two %v", checkLayerTwo), func(t *testing.T) {
			index, _, err := verify.BuildLintTestIndex(buildSpec(), lintIndexEvidence(storage.NewMemoryFileStore(), verify.NewNoTrajectorySource()), checkLayerTwo)

			if err != nil || len(index["SC1"]) != 0 || index["SC1"] == nil {
				t.Errorf("expected SC1 to have an empty list, got %v, %v", index, err)
			}
		})
	}
}

// T23 (R07e vs R07b; E32 of the edge list): while verify is not passed, a bad eval_set path is not checked.
func TestBuildLintTestIndexDoesNotCheckTheEvalSetPathBeforeVerifyPassed(t *testing.T) {
	spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("draft", designmodels.NodeKindLLM, []string{"SC2"}, designmodels.NodeVerify{Evals: "../x.jsonl"})}, nil)

	index, pendingCount, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(storage.NewMemoryFileStore(), verify.NewNoTrajectorySource()), false)

	if err != nil || pendingCount != 1 || !reflect.DeepEqual(index, map[string][]string{"SC2": {"L1:draft"}}) {
		t.Errorf("expected the lenient count, got %v, %d, %v", index, pendingCount, err)
	}
}

// T04 (R09; E08): a failing file check is exit 1 with the path and the cause kept, and no index.
func TestBuildLintTestIndexReturnsLoadingErrorWhenAFileCheckFails(t *testing.T) {
	failingStore := lintIndexPathFailingStore{FileStore: storage.NewMemoryFileStore(), failingPath: "tests/nodes/publish.test.ts"}
	spec := lintIndexSpec([]designmodels.SpecNode{lintIndexNode("publish", designmodels.NodeKindAction, []string{"SC1"}, lintIndexFixtureVerify())}, nil)

	index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(failingStore, verify.NewNoTrajectorySource()), true)

	var loadingError *designerrors.ErrLoadingLintInput
	if !errors.As(err, &loadingError) || loadingError.Artifact != "tests/nodes/publish.test.ts" {
		t.Fatalf("expected ErrLoadingLintInput for the test file, got %v", err)
	}
	if !errors.Is(errors.Unwrap(err), testutil.ErrDiskFull) {
		t.Errorf("expected the cause to be kept, got %v", errors.Unwrap(err))
	}
	lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
	if len(index) != 0 {
		t.Errorf("expected no index, got %v", index)
	}
}

// T25 (R09; E37 of the edge list): a failure on the second node returns no partial index.
func TestBuildLintTestIndexReturnsNoPartialIndexWhenALaterNodeFails(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	lintIndexPutFile(t, memoryStore, verify.LintNodeTestFilePath("first"))
	failingStore := lintIndexPathFailingStore{FileStore: memoryStore, failingPath: verify.LintNodeTestFilePath("second")}
	spec := lintIndexSpec([]designmodels.SpecNode{
		lintIndexNode("first", designmodels.NodeKindAction, []string{"SC1"}, lintIndexFixtureVerify()),
		lintIndexNode("second", designmodels.NodeKindAction, []string{"SC2"}, lintIndexFixtureVerify()),
	}, nil)

	index, pendingCount, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(failingStore, verify.NewNoTrajectorySource()), true)

	if err == nil || len(index) != 0 || pendingCount != 0 {
		t.Errorf("expected an error with an empty index and 0 pending, got %v, %d, %v", index, pendingCount, err)
	}
}

// T05 (D05; R07a): the path helper matches the files the S39 generator writes, for every kind with test files.
func TestLintNodeTestFilePathMatchesTheFilesTheTestGeneratorWrites(t *testing.T) {
	spec := testGenerationAllKindsSpec()
	_, outputStore := testGenerationGenerate(t, spec)

	if verify.LintNodeTestFilePath("draft") != "tests/nodes/draft.test.ts" {
		t.Errorf("expected tests/nodes/draft.test.ts, got %s", verify.LintNodeTestFilePath("draft"))
	}
	for _, kind := range build.NodeKindsWithTestFiles() {
		foundKind := false
		for _, node := range spec.Nodes {
			if node.Kind != kind {
				continue
			}
			foundKind = true
			exists, err := outputStore.FileExists(verify.LintNodeTestFilePath(node.ID))
			if err != nil || !exists {
				t.Errorf("expected %s of the %s node %s to exist, got %v, %v", verify.LintNodeTestFilePath(node.ID), kind, node.ID, exists, err)
			}
		}
		if !foundKind {
			t.Errorf("expected the all-kinds spec to hold a %s node", kind)
		}
	}
}

// T05 (R07b; Q05): the verify block check lists the six fields of S84 section 4.
func TestLintNodeHasVerifyBlockSeesEverySupportedField(t *testing.T) {
	blocks := []designmodels.NodeVerify{
		{Fixtures: []string{"a"}}, {Assert: []string{"a"}}, {Evals: "a.jsonl"}, {Rubric: "r.md"}, {ContractTests: []string{"a"}}, {Mutants: []string{"a"}},
	}
	for _, block := range blocks {
		if !verify.LintNodeHasVerifyBlock(block) {
			t.Errorf("expected %+v to count as a verify block", block)
		}
	}
	if verify.LintNodeHasVerifyBlock(designmodels.NodeVerify{}) {
		t.Errorf("expected an empty block not to count")
	}
}

// A directly built Python-family product satisfies L0-07 through the shared case files under its export folder.
func TestBuildLintTestIndexCountsPythonSharedCases(t *testing.T) {
	projectStore := storage.NewMemoryFileStore()
	lintIndexPutFile(t, projectStore, "exports/crewai/tests/fixtures/next_post/cases/calendar.json")
	spec := lintIndexSpec([]designmodels.SpecNode{
		lintIndexNode("next_post", designmodels.NodeKindAction, []string{"SC1"}, designmodels.NodeVerify{Fixtures: []string{"calendar"}}),
		lintIndexNode("publish", designmodels.NodeKindAction, []string{"SC1"}, lintIndexFixtureVerify()),
	}, nil)
	spec.Target = &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkCrewAI}

	index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(projectStore, verify.NewNoTrajectorySource()), true)

	if err != nil || !reflect.DeepEqual(index, map[string][]string{"SC1": {"L1:next_post"}}) {
		t.Fatalf("expected the Python shared case to count next_post, got %v (%v)", index, err)
	}
}

// A missing Python shared case is still a missing test, never a pass.
func TestBuildLintTestIndexRejectsMissingPythonSharedCases(t *testing.T) {
	spec := lintIndexSpec([]designmodels.SpecNode{
		lintIndexNode("next_post", designmodels.NodeKindAction, []string{"SC1"}, designmodels.NodeVerify{Fixtures: []string{"calendar"}}),
	}, nil)
	spec.Target = &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkCrewAI}

	index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(storage.NewMemoryFileStore(), verify.NewNoTrajectorySource()), true)

	if err != nil || index["SC1"] == nil || len(index["SC1"]) != 0 {
		t.Fatalf("expected SC1 with no test id, got %v (%v)", index, err)
	}
}

// A safe recorded fixture path for a Python action node is generated under cases/, and only that generated case
// counts as evidence.
func TestBuildLintTestIndexCountsPythonActionCaseUnderCasesForSafeFixturePath(t *testing.T) {
	spec := lintIndexSpec([]designmodels.SpecNode{
		lintIndexNode("next_post", designmodels.NodeKindAction, []string{"SC1"},
			designmodels.NodeVerify{Fixtures: []string{"tests/fixtures/next_post/recorded/custom.json"}}),
	}, nil)
	spec.Target = &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkCrewAI}
	recordedOnly := storage.NewMemoryFileStore()
	lintIndexPutFile(t, recordedOnly, "exports/crewai/tests/fixtures/next_post/recorded/custom.json")
	index, _, err := verify.BuildLintTestIndex(spec, lintIndexEvidence(recordedOnly, verify.NewNoTrajectorySource()), true)
	if err != nil || len(index["SC1"]) != 0 {
		t.Fatalf("recorded fixture without generated case must not count, got %v (%v)", index, err)
	}
	withCase := storage.NewMemoryFileStore()
	lintIndexPutFile(t, withCase, "exports/crewai/tests/fixtures/next_post/recorded/custom.json")
	lintIndexPutFile(t, withCase, "exports/crewai/tests/fixtures/next_post/cases/custom.json")
	index, _, err = verify.BuildLintTestIndex(spec, lintIndexEvidence(withCase, verify.NewNoTrajectorySource()), true)
	if err != nil || !reflect.DeepEqual(index, map[string][]string{"SC1": {"L1:next_post"}}) {
		t.Fatalf("generated cases path must count, got %v (%v)", index, err)
	}
}
