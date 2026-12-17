package verify_test

import (
	"bytes"
	"errors"
	"log/slog"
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
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// lintIndexStateReader is a state reader that returns a fixed state or error and counts the calls.
type lintIndexStateReader struct {
	state *sharedmodels.ProjectState
	err   error
	calls int
}

// CurrentState counts the call and returns the fixed answer.
func (reader *lintIndexStateReader) CurrentState() (*sharedmodels.ProjectState, error) {
	reader.calls++
	return reader.state, reader.err
}

// lintIndexWriteWatchStore counts every write, append and delete that goes through it.
type lintIndexWriteWatchStore struct {
	types.FileStore
	writeCount int
}

// WriteFile counts the write and passes it on.
func (store *lintIndexWriteWatchStore) WriteFile(relativePath string, data []byte) error {
	store.writeCount++
	return store.FileStore.WriteFile(relativePath, data)
}

// AppendFile counts the append and passes it on.
func (store *lintIndexWriteWatchStore) AppendFile(relativePath string, data []byte) error {
	store.writeCount++
	return store.FileStore.AppendFile(relativePath, data)
}

// DeleteFile counts the delete and passes it on.
func (store *lintIndexWriteWatchStore) DeleteFile(relativePath string) error {
	store.writeCount++
	return store.FileStore.DeleteFile(relativePath)
}

// lintIndexRig holds everything one service test needs: the .forge store, the counted project store and fakes.
type lintIndexRig struct {
	t            *testing.T
	forgeStore   *lintIndexWriteWatchStore
	projectStore *lintCountingFileStore
	projectWrite *lintIndexWriteWatchStore
	stateReader  *lintIndexStateReader
	source       types.AgentTrajectorySource
	logOutput    *bytes.Buffer
	rules        []types.Rule
}

// newLintIndexRig builds a rig whose .forge store holds the x-posting spec and intent, and whose state is
// "build passed and approved, verify passed".
func newLintIndexRig(t *testing.T) *lintIndexRig {
	t.Helper()

	forgeStore := &lintIndexWriteWatchStore{FileStore: newLintSpecStore(t, "x_posting_valid.yaml")}
	if err := intakerepositories.NewIntentRepository(forgeStore).SaveIntent(testutil.NewXPostingIntent()); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	projectWrite := &lintIndexWriteWatchStore{FileStore: storage.NewMemoryFileStore()}
	rig := &lintIndexRig{
		t:            t,
		forgeStore:   forgeStore,
		projectStore: &lintCountingFileStore{FileStore: projectWrite},
		projectWrite: projectWrite,
		stateReader:  &lintIndexStateReader{},
		source:       verify.NewNoTrajectorySource(),
		logOutput:    &bytes.Buffer{},
		rules:        []types.Rule{lintrules.NewTraceabilityRule()},
	}
	rig.setState(sharedmodels.PhaseStatusPassed, sharedmodels.PhaseStatusPassed, []sharedmodels.GateRecord{lintIndexBuildGate(sharedmodels.GateDecisionApproved)})
	return rig
}

// setState chooses the state the fake reader returns.
func (rig *lintIndexRig) setState(buildStatus sharedmodels.PhaseStatus, verifyStatus sharedmodels.PhaseStatus, gates []sharedmodels.GateRecord) {
	rig.stateReader.state = lintIndexStateWith(buildStatus, verifyStatus, gates)
}

// putProjectFile writes a generated file into the project store and forgets the call.
func (rig *lintIndexRig) putProjectFile(filePath string) {
	rig.t.Helper()

	lintIndexPutFile(rig.t, rig.projectWrite, filePath)
	rig.projectWrite.writeCount = 0
}

// putSpec saves another spec as spec.yaml in the .forge store.
func (rig *lintIndexRig) putSpec(spec *designmodels.WorkflowSpec) {
	rig.t.Helper()

	if err := designrepositories.NewSpecRepository(rig.forgeStore).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		rig.t.Fatalf("could not save the spec: %v", err)
	}
	rig.forgeStore.writeCount = 0
}

// service builds the test-indexed lint service over the rig.
func (rig *lintIndexRig) service() types.SpecLintService {
	return rig.serviceWith(designrepositories.NewSpecRepository(rig.forgeStore), rig.stateReader)
}

// serviceWith builds the service with a chosen spec repository and state reader.
func (rig *lintIndexRig) serviceWith(specRepository types.SpecRepository, stateReader types.LintBuildStateReader) types.SpecLintService {
	return verify.NewTestIndexedSpecLintService(
		specRepository,
		intakerepositories.NewIntentRepository(rig.forgeStore),
		researchrepositories.NewResearchRepository(rig.forgeStore),
		rig.rules,
		testutil.FixedClock(),
		slog.New(slog.NewTextHandler(rig.logOutput, nil)),
		stateReader,
		rig.projectStore,
		verifyrepositories.NewEvalRepository(rig.projectStore, rig.forgeStore),
		rig.source,
	)
}

// plainService builds S12's service over the same .forge store and rules.
func (rig *lintIndexRig) plainService() types.SpecLintService {
	return newTestSpecLintService(rig.forgeStore, rig.rules)
}

// lintIndexSameResult checks two lint results are equal: the same report and the same error text.
func lintIndexSameResult(t *testing.T, expectedReport designmodels.LintReport, expectedErr error, actualReport designmodels.LintReport, actualErr error) {
	t.Helper()

	if !reflect.DeepEqual(expectedReport, actualReport) {
		t.Errorf("expected report\n%+v\ngot\n%+v", expectedReport, actualReport)
	}
	if (expectedErr == nil) != (actualErr == nil) || (expectedErr != nil && expectedErr.Error() != actualErr.Error()) {
		t.Errorf("expected error %v, got %v", expectedErr, actualErr)
	}
}

// lintIndexFindingTexts lists the messages of the findings.
func lintIndexFindingTexts(report designmodels.LintReport) []string {
	texts := []string{}
	for _, finding := range report.Findings {
		texts = append(texts, finding.Message)
	}
	return texts
}

// lintIndexHasText says whether any text holds all the parts.
func lintIndexHasText(texts []string, parts ...string) bool {
	for _, text := range texts {
		matches := true
		for _, part := range parts {
			matches = matches && strings.Contains(text, part)
		}
		if matches {
			return true
		}
	}
	return false
}

// T08 (R02; E17-E19): invalid rules, path or spec give S12's own errors, and no state or test file is read.
func TestTestIndexedLintDelegatesInvalidInputToThePlainService(t *testing.T) {
	testCases := []struct {
		name     string
		rules    []types.Rule
		specPath string
	}{
		{name: "no rules", rules: []types.Rule{}, specPath: "spec.yaml"},
		{name: "duplicate rule ids", rules: []types.Rule{lintPassingRule(), lintPassingRule()}, specPath: "spec.yaml"},
		{name: "path outside the project", specPath: "../x.yaml"},
		{name: "spec file missing", specPath: "missing.yaml"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLintIndexRig(t)
			if testCase.rules != nil {
				rig.rules = testCase.rules
			}

			actualReport, actualErr := rig.service().LintSpec(testCase.specPath)

			expectedReport, expectedErr := rig.plainService().LintSpec(testCase.specPath)
			if expectedErr == nil {
				t.Fatalf("expected the plain service to fail for %s", testCase.name)
			}
			lintIndexSameResult(t, expectedReport, expectedErr, actualReport, actualErr)
			if rig.stateReader.calls != 0 || len(rig.projectStore.touchedPaths) != 0 {
				t.Errorf("expected no state read and no project file touched, got %d and %v", rig.stateReader.calls, rig.projectStore.touchedPaths)
			}
		})
	}
}

// T08 (R03; E16): each of the four dependencies nil is ErrLintRulesMisconfigured (exit 1) naming it.
func TestTestIndexedLintWithANilDependencyIsMisconfigured(t *testing.T) {
	testCases := []struct {
		name         string
		expectedWord string
	}{
		{name: "state reader", expectedWord: "state"},
		{name: "project file store", expectedWord: "file store"},
		{name: "eval repository", expectedWord: "eval"},
		{name: "trajectory source", expectedWord: "trajectory"},
	}

	for index, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLintIndexRig(t)
			var stateReader types.LintBuildStateReader = rig.stateReader
			var projectStore types.FileStore = rig.projectStore
			evalRepository := verifyrepositories.NewEvalRepository(rig.projectStore, rig.forgeStore)
			source := rig.source
			switch index {
			case 0:
				stateReader = nil
			case 1:
				projectStore = nil
			case 2:
				evalRepository = nil
			case 3:
				source = nil
			}
			service := verify.NewTestIndexedSpecLintService(designrepositories.NewSpecRepository(rig.forgeStore), intakerepositories.NewIntentRepository(rig.forgeStore),
				researchrepositories.NewResearchRepository(rig.forgeStore), rig.rules, testutil.FixedClock(), testutil.DiscardLogger(),
				stateReader, projectStore, evalRepository, source)

			for _, specPath := range []string{"spec.yaml", "../x.yaml"} {
				report, err := service.LintSpec(specPath)

				var misconfigured *designerrors.ErrLintRulesMisconfigured
				if !errors.As(err, &misconfigured) || !strings.Contains(strings.ToLower(err.Error()), testCase.expectedWord) {
					t.Errorf("expected ErrLintRulesMisconfigured naming %q for %s, got %v", testCase.expectedWord, specPath, err)
				}
				lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
				if report.Passed {
					t.Errorf("expected no pass for %s", specPath)
				}
			}
		})
	}
}

// T09 (R04; E06, E07): an unreadable state is never a pass; a coded error comes back unchanged.
func TestTestIndexedLintFailsClosedWhenTheStateCannotBeRead(t *testing.T) {
	t.Run("plain error", func(t *testing.T) {
		rig := newLintIndexRig(t)
		rig.stateReader.err = testutil.ErrDiskFull

		report, err := rig.service().LintSpec("spec.yaml")

		var loadingError *designerrors.ErrLoadingLintInput
		if !errors.As(err, &loadingError) || loadingError.Artifact != "state.json" || !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected ErrLoadingLintInput for state.json with the cause kept, got %v", err)
		}
		lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
		if report.Passed || report.Findings == nil || len(report.Findings) != 0 || report.SpecPath != "spec.yaml" {
			t.Errorf("expected an empty failed report with non-nil findings, got %+v", report)
		}
		if len(rig.projectStore.touchedPaths) != 0 {
			t.Errorf("expected no project file touched, got %v", rig.projectStore.touchedPaths)
		}
	})

	t.Run("error with its own exit code", func(t *testing.T) {
		rig := newLintIndexRig(t)
		notFound := sharederrors.NewErrProjectNotFound("/somewhere")
		rig.stateReader.err = notFound

		report, err := rig.service().LintSpec("spec.yaml")

		if !errors.Is(err, notFound) {
			t.Errorf("expected the error unchanged, got %v", err)
		}
		if report.Passed || report.Findings == nil || len(report.Findings) != 0 {
			t.Errorf("expected an empty failed report with non-nil findings, got %+v", report)
		}
	})
}

// T19 (R04; E05 of the edge list): a nil state without an error fails closed, like a failed read.
func TestTestIndexedLintFailsClosedWhenTheStateReaderReturnsNothing(t *testing.T) {
	rig := newLintIndexRig(t)
	rig.stateReader.state = nil

	report, err := rig.service().LintSpec("spec.yaml")

	var loadingError *designerrors.ErrLoadingLintInput
	if !errors.As(err, &loadingError) || loadingError.Artifact != "state.json" {
		t.Errorf("expected ErrLoadingLintInput for state.json, got %v", err)
	}
	if report.Passed || report.Findings == nil {
		t.Errorf("expected an empty failed report with non-nil findings, got %+v", report)
	}
}

// T10 (R05; E01, E04, E05): before a build, after a stale build or after a rejected newest gate the result
// equals the plain service's and the project store is never touched.
func TestTestIndexedLintBeforeABuildLintsLikeThePlainService(t *testing.T) {
	approved := lintIndexBuildGate(sharedmodels.GateDecisionApproved)
	rejected := lintIndexBuildGate(sharedmodels.GateDecisionRejected)
	testCases := []struct {
		name  string
		state *sharedmodels.ProjectState
	}{
		{name: "build pending", state: lintIndexStateWith(sharedmodels.PhaseStatusPending, "", nil)},
		{name: "no phases at all", state: &sharedmodels.ProjectState{}},
		{name: "build stale after a spec change", state: lintIndexStateWith(sharedmodels.PhaseStatusStale, sharedmodels.PhaseStatusStale, []sharedmodels.GateRecord{approved})},
		{name: "newest gate rejected", state: lintIndexStateWith(sharedmodels.PhaseStatusPassed, "", []sharedmodels.GateRecord{approved, rejected})},
		{name: "verify passed but build not done", state: lintIndexStateWith(sharedmodels.PhaseStatusPending, sharedmodels.PhaseStatusPassed, nil)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rig := newLintIndexRig(t)
			rig.stateReader.state = testCase.state

			actualReport, actualErr := rig.service().LintSpec("spec.yaml")

			expectedReport, expectedErr := rig.plainService().LintSpec("spec.yaml")
			lintIndexSameResult(t, expectedReport, expectedErr, actualReport, actualErr)
			if len(rig.projectStore.touchedPaths) != 0 {
				t.Errorf("expected the project store to stay untouched, got %v", rig.projectStore.touchedPaths)
			}
		})
	}
}

// T11 (R06; E09, E10): a spec that cannot be loaded after a build is classified like S12 does.
func TestTestIndexedLintClassifiesSpecLoadFailuresAfterABuild(t *testing.T) {
	t.Run("malformed spec", func(t *testing.T) {
		rig := newLintIndexRig(t)
		lintWriteFile(t, rig.forgeStore, "spec.yaml", "id: [unclosed\n")

		report, err := rig.service().LintSpec("spec.yaml")

		lintAssertLoadErrorArtifact(t, err, true, "spec.yaml")
		lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInvalidInput)
		if report.Passed {
			t.Errorf("expected no pass")
		}
	})

	t.Run("unreadable spec", func(t *testing.T) {
		rig := newLintIndexRig(t)
		unreadable := designrepositories.NewSpecRepository(testutil.UnreadableSpecFileStore{FileStore: rig.forgeStore})

		_, err := rig.serviceWith(unreadable, rig.stateReader).LintSpec("spec.yaml")

		lintAssertLoadErrorArtifact(t, err, false, "spec.yaml")
		lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
	})

	t.Run("nil spec without an error", func(t *testing.T) {
		rig := newLintIndexRig(t)

		_, err := rig.serviceWith(lintNilSpecRepository{}, rig.stateReader).LintSpec("spec.yaml")

		lintAssertLoadErrorArtifact(t, err, false, "spec.yaml")
		lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
	})
}

// T12 (R10, R12; E03): after a build and a passed verify, a criterion whose test files are gone gets the
// L0-07 error and ErrLintFailed (exit 6).
func TestTestIndexedLintAfterABuildReportsACriterionWithoutATestFile(t *testing.T) {
	rig := newLintIndexRig(t)
	rig.putProjectFile(verify.LintNodeTestFilePath("next_post"))
	lintIndexPutEvalCases(t, rig.projectWrite, "tests/evals/draft.jsonl", 1)
	// guard and publish have no test file: SC2 is covered only by those two.

	report, err := rig.service().LintSpec("spec.yaml")

	var lintFailed *designerrors.ErrLintFailed
	if !errors.As(err, &lintFailed) || lintFailed.ErrorCount != 1 {
		t.Fatalf("expected ErrLintFailed with 1 error, got %v", err)
	}
	lintIndexAssertExitCode(t, err, sharederrors.ExitCodeCheckFailed)
	if report.Passed || !lintIndexHasText(lintIndexFindingTexts(report), "SC2", "has no test in the test index") {
		t.Errorf("expected the L0-07 error for SC2, got %+v", report.Findings)
	}
	if lintIndexHasText(lintIndexFindingTexts(report), "SC1", "has no test") || lintIndexHasText(lintIndexFindingTexts(report), "SC3", "has no test") {
		t.Errorf("expected SC1 and SC3 to have tests, got %+v", report.Findings)
	}
}

// lintIndexAllKindsSpec is a spec where an action, llm, agent and branch node each cover one criterion.
func lintIndexAllKindsSpec() *designmodels.WorkflowSpec {
	return lintIndexSpec([]designmodels.SpecNode{
		lintIndexNode("fetch", designmodels.NodeKindAction, []string{"SC1"}, lintIndexFixtureVerify()),
		lintIndexNode("draft", designmodels.NodeKindLLM, []string{"SC2"}, lintIndexFixtureVerify()),
		lintIndexNode("triage", designmodels.NodeKindAgent, []string{"SC3"}, lintIndexFixtureVerify()),
		lintIndexNode("route", designmodels.NodeKindBranch, []string{"SC4"}, lintIndexFixtureVerify()),
	}, [][2]string{{"route", "fetch"}})
}

// lintIndexAllKindsIntent is the x-posting intent with four criteria SC1-SC4.
func lintIndexAllKindsIntent() *intakemodels.IntentContract {
	intent := testutil.NewXPostingIntent()
	intent.SuccessCriteria = append(intent.SuccessCriteria,
		intakemodels.SuccessCriterion{ID: "SC4", Text: "the branch takes the right path", Check: intakemodels.CriterionCheckDeterministic})
	return intent
}

// lintIndexPrepareAllKinds saves the four-kind spec and intent and every kind's evidence into the rig.
func lintIndexPrepareAllKinds(t *testing.T, rig *lintIndexRig) {
	t.Helper()

	rig.putSpec(lintIndexAllKindsSpec())
	if err := intakerepositories.NewIntentRepository(rig.forgeStore).SaveIntent(lintIndexAllKindsIntent()); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	rig.putProjectFile(verify.LintNodeTestFilePath("fetch"))
	rig.putProjectFile(build.EdgeTestFilePath("route", "fetch"))
	lintIndexPutEvalCases(t, rig.projectWrite, "evals/draft/cases.jsonl", 3)
	rig.source = &trajectoryFakeSource{trajectories: lintIndexGoodTrajectories()}
}

// T13 (R10; E02, E22, E26, E29): with all evidence present, nothing is reported and every rule ran.
func TestTestIndexedLintAfterABuildWithAllTestFilesPasses(t *testing.T) {
	rig := newLintIndexRig(t)
	lintIndexPrepareAllKinds(t, rig)

	report, err := rig.service().LintSpec("spec.yaml")

	if err != nil || !report.Passed || report.RulesRun != len(rig.rules) {
		t.Errorf("expected a pass with %d rules run, got %+v, %v", len(rig.rules), report, err)
	}
	if lintIndexHasText(lintIndexFindingTexts(report), "has no test in the test index") {
		t.Errorf("expected no test index error, got %+v", report.Findings)
	}
}

// T14 (R11; E13, E14): without covering nodes the plain rules run; a cover of an unknown id is still reported.
func TestTestIndexedLintWithNoCoveringNodesUsesThePlainRules(t *testing.T) {
	t.Run("no node covers anything", func(t *testing.T) {
		rig := newLintIndexRig(t)
		rig.putSpec(lintIndexSpec([]designmodels.SpecNode{lintIndexNode("fetch", designmodels.NodeKindAction, nil, lintIndexFixtureVerify())}, nil))

		actualReport, actualErr := rig.service().LintSpec("spec.yaml")

		expectedReport, expectedErr := rig.plainService().LintSpec("spec.yaml")
		lintIndexSameResult(t, expectedReport, expectedErr, actualReport, actualErr)
		if lintIndexHasText(lintIndexFindingTexts(actualReport), "has no test in the test index") {
			t.Errorf("expected no test index error, got %+v", actualReport.Findings)
		}
	})

	t.Run("a node covers an id that is not in the intent", func(t *testing.T) {
		rig := newLintIndexRig(t)
		rig.putSpec(lintIndexSpec([]designmodels.SpecNode{lintIndexNode("fetch", designmodels.NodeKindAction, []string{"SC99"}, lintIndexFixtureVerify())}, nil))

		report, err := rig.service().LintSpec("spec.yaml")

		if !lintIndexHasText(lintIndexFindingTexts(report), "SC99", "not a success criterion of the intent") {
			t.Errorf("expected the unknown cover to be reported, got %+v, %v", report.Findings, err)
		}
	})
}

// T15 (R13): one info line with the counts, no file contents, and nothing written.
func TestTestIndexedLintLogsTheIndexCountsAndWritesNothing(t *testing.T) {
	rig := newLintIndexRig(t)
	rig.setState(sharedmodels.PhaseStatusPassed, sharedmodels.PhaseStatusPending, []sharedmodels.GateRecord{lintIndexBuildGate(sharedmodels.GateDecisionApproved)})
	for _, nodeID := range []string{"next_post", "guard", "publish"} {
		rig.putProjectFile(verify.LintNodeTestFilePath(nodeID))
	}
	rig.projectWrite.writeCount = 0
	rig.forgeStore.writeCount = 0

	_, err := rig.service().LintSpec("spec.yaml")

	logText := rig.logOutput.String()
	for _, expectedText := range []string{"lint test index loaded", "criteria=3", "tests=5", "l2_pending=1"} {
		if !strings.Contains(logText, expectedText) {
			t.Errorf("expected the log to hold %q, got\n%s", expectedText, logText)
		}
	}
	if strings.Contains(logText, "// generated") {
		t.Errorf("expected no file contents in the log, got\n%s", logText)
	}
	if rig.projectWrite.writeCount != 0 || rig.forgeStore.writeCount != 0 {
		t.Errorf("expected no writes, got %d project and %d forge writes (error %v)", rig.projectWrite.writeCount, rig.forgeStore.writeCount, err)
	}
}

// T16 (R14; E20): the same state, spec and files give identical reports.
func TestTestIndexedLintTwiceGivesIdenticalReports(t *testing.T) {
	rig := newLintIndexRig(t)
	rig.putProjectFile(verify.LintNodeTestFilePath("next_post"))
	service := rig.service()

	firstReport, firstErr := service.LintSpec("spec.yaml")
	secondReport, secondErr := service.LintSpec("spec.yaml")

	lintIndexSameResult(t, firstReport, firstErr, secondReport, secondErr)
	if firstErr == nil {
		t.Errorf("expected the missing test files to fail the lint")
	}
}

// T17 (R01): before a build, the S12 fixture table gives identical reports through both services.
func TestTestIndexedLintOnTheXPostingExamplesKeepsTheM0Results(t *testing.T) {
	fixtureNames := []string{"x_posting_valid.yaml", "lint_l0_01_cycle.yaml", "lint_l0_01_unreachable.yaml",
		"lint_l0_02_binding_not_upstream.yaml", "lint_l0_02_unknown_field.yaml", "broken_bindings.yaml"}

	for _, fixtureName := range fixtureNames {
		t.Run(fixtureName, func(t *testing.T) {
			forgeStore := newLintSpecStore(t, fixtureName)
			rules := lintRealRules()
			indexedService := verify.NewTestIndexedSpecLintService(
				designrepositories.NewSpecRepository(forgeStore), intakerepositories.NewIntentRepository(forgeStore), researchrepositories.NewResearchRepository(forgeStore),
				rules, testutil.FixedClock(), testutil.DiscardLogger(),
				&lintIndexStateReader{state: lintIndexStateWith(sharedmodels.PhaseStatusPending, "", nil)},
				storage.NewMemoryFileStore(), verifyrepositories.NewEvalRepository(storage.NewMemoryFileStore(), forgeStore), verify.NewNoTrajectorySource())

			actualReport, actualErr := indexedService.LintSpec("spec.yaml")

			expectedReport, expectedErr := newTestSpecLintService(forgeStore, lintRealRules()).LintSpec("spec.yaml")
			lintIndexSameResult(t, expectedReport, expectedErr, actualReport, actualErr)
		})
	}
}

// lintIndexFlakySpecRepository fails SpecExists on its first call only.
type lintIndexFlakySpecRepository struct {
	types.SpecRepository
	existsCalls int
}

// SpecExists fails once, then asks the repository inside.
func (repository *lintIndexFlakySpecRepository) SpecExists(path string) (bool, error) {
	repository.existsCalls++
	if repository.existsCalls == 1 {
		return false, testutil.ErrDiskFull
	}
	return repository.SpecRepository.SpecExists(path)
}

// T24 (R02; D04): if S12's checks fail only once, lint does not pass without a test index.
func TestTestIndexedLintFailsClosedWhenThePlainChecksFailOnlyOnce(t *testing.T) {
	rig := newLintIndexRig(t)
	flakyRepository := &lintIndexFlakySpecRepository{SpecRepository: designrepositories.NewSpecRepository(rig.forgeStore)}

	report, err := rig.serviceWith(flakyRepository, rig.stateReader).LintSpec("spec.yaml")

	var loadingError *designerrors.ErrLoadingLintInput
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingLintInput, got %v", err)
	}
	if report.Passed || report.Findings == nil || len(report.Findings) != 0 {
		t.Errorf("expected an empty failed report with non-nil findings, got %+v", report)
	}
}

// T25 (R09): a failing test file check fails lint closed, is logged, and gives an empty report.
func TestTestIndexedLintFailsClosedWhenATestFileCheckFails(t *testing.T) {
	rig := newLintIndexRig(t)
	rig.projectStore = &lintCountingFileStore{FileStore: lintIndexPathFailingStore{FileStore: rig.projectWrite, failingPath: verify.LintNodeTestFilePath("guard")}}

	report, err := rig.service().LintSpec("spec.yaml")

	var loadingError *designerrors.ErrLoadingLintInput
	if !errors.As(err, &loadingError) || loadingError.Artifact != verify.LintNodeTestFilePath("guard") {
		t.Fatalf("expected ErrLoadingLintInput for the guard test file, got %v", err)
	}
	lintIndexAssertExitCode(t, err, sharederrors.ExitCodeInternalError)
	if report.Passed || report.Findings == nil || len(report.Findings) != 0 {
		t.Errorf("expected an empty failed report with non-nil findings, got %+v", report)
	}
	if !strings.Contains(rig.logOutput.String(), "building the lint test index failed") {
		t.Errorf("expected the failure in the log, got %q", rig.logOutput.String())
	}
}

func (reader *lintIndexStateReader) SetDifficulty(sharedmodels.ComplexityScore) error { return nil }
func (reader *lintIndexStateReader) SetThinkingFallback(string, string) error         { return nil }
