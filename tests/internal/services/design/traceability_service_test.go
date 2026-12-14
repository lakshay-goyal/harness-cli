package design_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	design "harness_cli/internal/services/design"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// traceabilitySavedLogMessage is the info line R21 asks for after every successful save.
const traceabilitySavedLogMessage = "traceability matrix saved"

// newTraceabilityTestIntent returns SC1 (deterministic), SC2 (judge) and SC3 (simulated-clock), the §4.2 criteria.
func newTraceabilityTestIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "post one drafted update to X every weekday",
		OwnerTimezone: "Europe/London",
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "weekday 09:00"},
		Autonomy:      intakemodels.AutonomyApproveEach,
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "no post is published twice", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC2", Text: "drafts keep a professional tone", Check: intakemodels.CriterionCheckJudge, Rubric: "rubric/tone.md"},
			{ID: "SC3", Text: "posts go out by 09:05 local time", Check: intakemodels.CriterionCheckSimulatedClock},
		},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: 5},
		FailurePolicy: intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error"}},
	}
}

// newTraceabilityTestSpec returns fetch (no covers), draft (covers SC2, rubric), publish (covers SC1, contract tests,
// rate_limit research://claims/C7) and notify (covers SC1, empty verify).
func newTraceabilityTestSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: designmodels.CurrentWorkflowSpecVersion,
		ID:      "x-posting",
		Intent:  "intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 9 * * 1-5", Timezone: "Europe/London"},
		Nodes: []designmodels.SpecNode{
			{ID: "fetch", Kind: designmodels.NodeKindTransform, Verify: designmodels.NodeVerify{Fixtures: []string{"fixtures/fetch.json"}}},
			{ID: "draft", Kind: designmodels.NodeKindLLM, Covers: []string{"SC2"}, Verify: designmodels.NodeVerify{Rubric: "rubric/tone.md"}},
			{
				ID: "publish", Kind: designmodels.NodeKindAction, Covers: []string{"SC1"},
				RateLimit: "research://claims/C7",
				Verify:    designmodels.NodeVerify{ContractTests: []string{"contracts/x_posts_create.json"}},
			},
			{ID: "notify", Kind: designmodels.NodeKindAction, Covers: []string{"SC1"}},
		},
		Edges: [][2]string{{"fetch", "draft"}, {"draft", "publish"}, {"publish", "notify"}},
	}
}

// newTraceabilityTestService builds the real S04, S05, S06 and S47 repositories and services on one store.
func newTraceabilityTestService(t *testing.T, fileStore storage.FileStore) design.TraceabilityService {
	t.Helper()

	return newTraceabilityTestServiceWithLogger(fileStore, testutil.DiscardLogger())
}

// newTraceabilityTestServiceWithLogger is newTraceabilityTestService with a logger the test can read.
func newTraceabilityTestServiceWithLogger(fileStore storage.FileStore, logger *slog.Logger) design.TraceabilityService {
	intentService := intake.NewIntentService(intakerepositories.NewIntentRepository(fileStore), testutil.DiscardLogger())
	specService := design.NewSpecService(designrepositories.NewSpecRepository(fileStore), testutil.DiscardLogger())
	return design.NewTraceabilityService(
		intentService,
		specService,
		researchrepositories.NewResearchRepository(fileStore),
		designrepositories.NewTraceabilityRepository(fileStore),
		logger,
	)
}

// newTraceabilityTestLogger returns a JSON logger that writes into the returned buffer.
func newTraceabilityTestLogger() (*slog.Logger, *bytes.Buffer) {
	logOutput := &bytes.Buffer{}
	return slog.New(slog.NewJSONHandler(logOutput, &slog.HandlerOptions{Level: slog.LevelDebug})), logOutput
}

// traceabilitySaveInputs saves the intent and the spec where the services read them.
func traceabilitySaveInputs(t *testing.T, fileStore storage.FileStore, intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec) {
	t.Helper()

	if intent != nil {
		if err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(intent); err != nil {
			t.Fatalf("could not save the intent: %v", err)
		}
	}
	if spec != nil {
		if err := designrepositories.NewSpecRepository(fileStore).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
			t.Fatalf("could not save the spec: %v", err)
		}
	}
}

// traceabilitySaveGaps saves research/gaps.json with the given gaps.
func traceabilitySaveGaps(t *testing.T, fileStore storage.FileStore, gaps []researchmodels.Gap) {
	t.Helper()

	if err := researchrepositories.NewResearchRepository(fileStore).SaveGaps(testutil.NewTestGapList(gaps)); err != nil {
		t.Fatalf("could not save the gaps: %v", err)
	}
}

// traceabilityPassingEvidence returns L1 pass for every fixture node, L3 pass and a judge pass for SC1–SC3.
func traceabilityPassingEvidence() design.TraceabilityEvidence {
	return design.TraceabilityEvidence{
		NodeTests: &verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Nodes: []verifymodels.NodeResult{
				{ID: "fetch", Kind: designmodels.NodeKindTransform, Status: sharedmodels.CheckStatusPass},
				{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass},
				{ID: "publish", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusPass},
				{ID: "notify", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusPass},
			},
		},
		Simulation: &verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass},
		Judge: &verifymodels.LayerResult{
			Status: sharedmodels.CheckStatusPass,
			Criteria: []verifymodels.CriterionResult{
				{ID: "SC1", Status: sharedmodels.CheckStatusPass},
				{ID: "SC2", Status: sharedmodels.CheckStatusPass},
				{ID: "SC3", Status: sharedmodels.CheckStatusPass},
			},
		},
	}
}

// traceabilitySetNodeTestStatus changes the L1 status of one node in the evidence.
func traceabilitySetNodeTestStatus(evidence *design.TraceabilityEvidence, nodeID string, status sharedmodels.CheckStatus) {
	for index := range evidence.NodeTests.Nodes {
		if evidence.NodeTests.Nodes[index].ID == nodeID {
			evidence.NodeTests.Nodes[index].Status = status
		}
	}
}

// traceabilitySetJudgeVerdict changes the judge's status and note for one criterion.
func traceabilitySetJudgeVerdict(evidence *design.TraceabilityEvidence, criterionID string, status sharedmodels.CheckStatus, note string) {
	for index := range evidence.Judge.Criteria {
		if evidence.Judge.Criteria[index].ID == criterionID {
			evidence.Judge.Criteria[index].Status = status
			evidence.Judge.Criteria[index].Note = note
		}
	}
}

// traceabilityFindCriterion returns the traced criterion with the id, or fails the test.
func traceabilityFindCriterion(t *testing.T, matrix *designmodels.TraceabilityMatrix, criterionID string) designmodels.TracedCriterion {
	t.Helper()

	if matrix == nil {
		t.Fatalf("expected a matrix, got nil")
	}
	for _, criterion := range matrix.Criteria {
		if criterion.ID == criterionID {
			return criterion
		}
	}
	t.Fatalf("expected criterion %s in the matrix, got %+v", criterionID, matrix.Criteria)
	return designmodels.TracedCriterion{}
}

// traceabilityFindCover returns the cover with the id on one criterion, or fails the test.
func traceabilityFindCover(t *testing.T, matrix *designmodels.TraceabilityMatrix, criterionID string, coverID string) designmodels.CoverRef {
	t.Helper()

	criterion := traceabilityFindCriterion(t, matrix, criterionID)
	for _, cover := range criterion.Covers {
		if cover.ID == coverID {
			return cover
		}
	}
	t.Fatalf("expected cover %s on %s, got %+v", coverID, criterionID, criterion.Covers)
	return designmodels.CoverRef{}
}

// traceabilityHasCover reports whether a criterion has a cover with the id.
func traceabilityHasCover(criterion designmodels.TracedCriterion, coverID string) bool {
	for _, cover := range criterion.Covers {
		if cover.ID == coverID {
			return true
		}
	}
	return false
}

// traceabilityFindResult returns the layer's CriterionResult with the id, or fails the test.
func traceabilityFindResult(t *testing.T, layer verifymodels.LayerResult, criterionID string) verifymodels.CriterionResult {
	t.Helper()

	for _, result := range layer.Criteria {
		if result.ID == criterionID {
			return result
		}
	}
	t.Fatalf("expected criterion result %s, got %+v", criterionID, layer.Criteria)
	return verifymodels.CriterionResult{}
}

// traceabilityCriterionIDs lists the ids of the layer's criterion results in order.
func traceabilityCriterionIDs(layer verifymodels.LayerResult) []string {
	identifiers := []string{}
	for _, result := range layer.Criteria {
		identifiers = append(identifiers, result.ID)
	}
	return identifiers
}

// traceabilityLogRecords parses the JSON log lines written by newTraceabilityTestLogger.
func traceabilityLogRecords(t *testing.T, logOutput *bytes.Buffer) []map[string]any {
	t.Helper()

	records := []map[string]any{}
	for _, line := range strings.Split(strings.TrimSpace(logOutput.String()), "\n") {
		if line == "" {
			continue
		}
		record := map[string]any{}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("could not parse log line %q: %v", line, err)
		}
		records = append(records, record)
	}
	return records
}

// traceabilityRecordsWithMessage returns the log records whose msg is the given text.
func traceabilityRecordsWithMessage(records []map[string]any, message string) []map[string]any {
	matching := []map[string]any{}
	for _, record := range records {
		if record["msg"] == message {
			matching = append(matching, record)
		}
	}
	return matching
}

// traceabilityCountingFileStore is a memory store that counts every read, existence check and write.
type traceabilityCountingFileStore struct {
	*storage.MemoryFileStore
	reads  int
	checks int
	writes int
}

// ReadFile counts the read and reads from memory.
func (store *traceabilityCountingFileStore) ReadFile(relativePath string) ([]byte, error) {
	store.reads++
	return store.MemoryFileStore.ReadFile(relativePath)
}

// FileExists counts the check and asks the memory store.
func (store *traceabilityCountingFileStore) FileExists(relativePath string) (bool, error) {
	store.checks++
	return store.MemoryFileStore.FileExists(relativePath)
}

// WriteFile counts the write and writes to memory.
func (store *traceabilityCountingFileStore) WriteFile(relativePath string, data []byte) error {
	store.writes++
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// traceabilityWriteFailingFileStore reads from a memory store, but every WriteFile fails with testutil.ErrDiskFull.
type traceabilityWriteFailingFileStore struct {
	*storage.MemoryFileStore
}

// WriteFile always fails, so the previous file stays as it was.
func (traceabilityWriteFailingFileStore) WriteFile(string, []byte) error {
	return testutil.ErrDiskFull
}

// T05 (R01, R02, R03, R21, E04): at build time every criterion maps to its nodes, node tests, simulation and judge in
// §4.2 order, every test and judge cover is unknown, the saved file equals the returned matrix, and one info line is logged.
func TestBuildMatrixMapsEveryCriterionToItsNodesTestsAndJudgeAsUnknown(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	spec := newTraceabilityTestSpec()
	spec.Nodes[2].Covers = []string{"SC1", "SC1"}
	traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), spec)
	logger, logOutput := newTraceabilityTestLogger()
	service := newTraceabilityTestServiceWithLogger(fileStore, logger)

	matrix, err := service.BuildMatrix(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if design.NodeTestCoverPrefix != "L1:" || design.SimulationCoverID != "L3:simulation" || design.HolisticJudgeCoverID != "L4:holistic_judge" {
		t.Errorf("unexpected cover ids %q %q %q", design.NodeTestCoverPrefix, design.SimulationCoverID, design.HolisticJudgeCoverID)
	}
	expectedMatrix := &designmodels.TraceabilityMatrix{
		SchemaVersion: 1,
		Criteria: []designmodels.TracedCriterion{
			{
				ID: "SC1", Text: "no post is published twice", Status: sharedmodels.CheckStatusUnknown,
				Covers: []designmodels.CoverRef{
					{Kind: designmodels.CoverKindNode, ID: "publish", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindNode, ID: "notify", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindTest, ID: "L1:publish", Status: sharedmodels.CheckStatusUnknown},
					{Kind: designmodels.CoverKindTest, ID: "L3:simulation", Status: sharedmodels.CheckStatusUnknown},
					{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusUnknown},
				},
			},
			{
				ID: "SC2", Text: "drafts keep a professional tone", Status: sharedmodels.CheckStatusUnknown,
				Covers: []designmodels.CoverRef{
					{Kind: designmodels.CoverKindNode, ID: "draft", Status: sharedmodels.CheckStatusPass},
					{Kind: designmodels.CoverKindTest, ID: "L1:draft", Status: sharedmodels.CheckStatusUnknown},
					{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusUnknown},
				},
			},
			{
				ID: "SC3", Text: "posts go out by 09:05 local time", Status: sharedmodels.CheckStatusUnknown,
				Covers: []designmodels.CoverRef{
					{Kind: designmodels.CoverKindTest, ID: "L3:simulation", Status: sharedmodels.CheckStatusUnknown},
					{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusUnknown},
				},
			},
		},
	}
	if !reflect.DeepEqual(matrix, expectedMatrix) {
		t.Errorf("expected the §4.2 build-time matrix\n%+v\ngot\n%+v", expectedMatrix, matrix)
	}
	savedMatrix, err := designrepositories.NewTraceabilityRepository(fileStore).FindMatrix()
	if err != nil || !reflect.DeepEqual(savedMatrix, expectedMatrix) {
		t.Errorf("expected the saved file to equal the returned matrix, got %+v (%v)", savedMatrix, err)
	}
	savedRecords := traceabilityRecordsWithMessage(traceabilityLogRecords(t, logOutput), traceabilitySavedLogMessage)
	if len(savedRecords) != 1 {
		t.Fatalf("expected one %q line, got %d", traceabilitySavedLogMessage, len(savedRecords))
	}
	if savedRecords[0]["level"] != "INFO" || savedRecords[0]["criteria"] != float64(3) {
		t.Errorf("expected an info line with criteria 3, got %+v", savedRecords[0])
	}
	if _, found := savedRecords[0]["status"]; !found {
		t.Errorf("expected a status attribute, got %+v", savedRecords[0])
	}
	if _, found := savedRecords[0]["gap_checks"]; !found {
		t.Errorf("expected a gap_checks attribute, got %+v", savedRecords[0])
	}
}

// T06 (R04, R06): with passing node tests, simulation and judge, SC1 and SC2 pass; the layer criteria follow intent order.
func TestScoreMatrixPassesACriterionOnlyWithPassingTestAndJudgeEvidence(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), newTraceabilityTestSpec())
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
	service := newTraceabilityTestService(t, fileStore)

	outcome, err := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if identifiers := traceabilityCriterionIDs(outcome.Layer); !reflect.DeepEqual(identifiers, []string{"SC1", "SC2", "SC3"}) {
		t.Errorf("expected criteria in intent order, got %v", identifiers)
	}
	for _, criterionID := range []string{"SC1", "SC2"} {
		result := traceabilityFindResult(t, outcome.Layer, criterionID)
		if result.Status != sharedmodels.CheckStatusPass || result.Note != "" {
			t.Errorf("expected %s pass with no note, got %+v", criterionID, result)
		}
		if traced := traceabilityFindCriterion(t, outcome.Matrix, criterionID); traced.Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected the matrix to hold %s as pass, got %q", criterionID, traced.Status)
		}
	}
	for _, coverID := range []string{"publish", "notify", "L1:publish", "L3:simulation", "L4:holistic_judge"} {
		if cover := traceabilityFindCover(t, outcome.Matrix, "SC1", coverID); cover.Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected SC1 cover %s pass, got %q", coverID, cover.Status)
		}
	}
	if outcome.Layer.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected the layer unknown because SC3 has no node, got %q", outcome.Layer.Status)
	}
	if len(outcome.Layer.Notes) != 0 || len(outcome.GapChecks) != 0 {
		t.Errorf("expected no notes and no gap checks, got %v and %+v", outcome.Layer.Notes, outcome.GapChecks)
	}
}

// traceabilityExpectation is one cover and criterion result a scoring test expects.
type traceabilityExpectation struct {
	criterionID     string
	coverID         string
	coverStatus     sharedmodels.CheckStatus
	criterionStatus sharedmodels.CheckStatus
	note            string
}

// traceabilityCheckExpectations scores the fixture with the changed evidence and spec and checks every expectation.
func traceabilityCheckExpectations(t *testing.T, outcome design.TraceabilityOutcome, expectations []traceabilityExpectation) {
	t.Helper()

	for _, expectation := range expectations {
		if expectation.coverID != "" {
			cover := traceabilityFindCover(t, outcome.Matrix, expectation.criterionID, expectation.coverID)
			if cover.Status != expectation.coverStatus {
				t.Errorf("expected %s cover %s %q, got %q", expectation.criterionID, expectation.coverID, expectation.coverStatus, cover.Status)
			}
		}
		result := traceabilityFindResult(t, outcome.Layer, expectation.criterionID)
		if result.Status != expectation.criterionStatus || result.Note != expectation.note {
			t.Errorf("expected %s %q with note %q, got %q with note %q",
				expectation.criterionID, expectation.criterionStatus, expectation.note, result.Status, result.Note)
		}
	}
}

// traceabilityScoreWith saves the fixture inputs (with an empty gap list), applies the changes and scores the matrix.
func traceabilityScoreWith(t *testing.T, changeSpec func(spec *designmodels.WorkflowSpec), changeEvidence func(evidence *design.TraceabilityEvidence)) design.TraceabilityOutcome {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	spec := newTraceabilityTestSpec()
	if changeSpec != nil {
		changeSpec(spec)
	}
	traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), spec)
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
	evidence := traceabilityPassingEvidence()
	if changeEvidence != nil {
		changeEvidence(&evidence)
	}
	service := newTraceabilityTestService(t, fileStore)

	outcome, err := service.ScoreMatrix(context.Background(), evidence)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return outcome
}

// T07 (R05, E06–E10, E14, E16, E18): missing, skipped, duplicated or unrecognised evidence is unknown, never a pass.
func TestScoreMatrixTreatsMissingOrSkippedEvidenceAsUnknown(t *testing.T) {
	testCases := []struct {
		name           string
		changeEvidence func(evidence *design.TraceabilityEvidence)
		expectations   []traceabilityExpectation
	}{
		{
			name:           "E06 no node tests at all",
			changeEvidence: func(evidence *design.TraceabilityEvidence) { evidence.NodeTests = nil },
			expectations: []traceabilityExpectation{
				{"SC1", "L1:publish", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L1:publish"},
				{"SC2", "L1:draft", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L1:draft"},
			},
		},
		{
			name: "E07 node test skipped",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusSkipped)
			},
			expectations: []traceabilityExpectation{
				{"SC1", "L1:publish", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L1:publish"},
			},
		},
		{
			name: "E08 node listed twice, first entry wins",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusFail)
				evidence.NodeTests.Nodes = append(evidence.NodeTests.Nodes, verifymodels.NodeResult{ID: "publish", Status: sharedmodels.CheckStatusPass})
			},
			expectations: []traceabilityExpectation{
				{"SC1", "L1:publish", sharedmodels.CheckStatusFail, sharedmodels.CheckStatusFail, "L1:publish failed"},
			},
		},
		{
			name: "E09 unrecognised status text",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatus("great"))
			},
			expectations: []traceabilityExpectation{
				{"SC1", "L1:publish", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L1:publish"},
			},
		},
		{
			name: "E10 judge has no entry for SC2",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				evidence.Judge.Criteria = []verifymodels.CriterionResult{{ID: "SC1", Status: sharedmodels.CheckStatusPass}, {ID: "SC3", Status: sharedmodels.CheckStatusPass}}
			},
			expectations: []traceabilityExpectation{
				{"SC2", "L4:holistic_judge", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L4:holistic_judge"},
				{"SC1", "L4:holistic_judge", sharedmodels.CheckStatusPass, sharedmodels.CheckStatusPass, ""},
			},
		},
		{
			name: "judge verdict skipped",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetJudgeVerdict(evidence, "SC1", sharedmodels.CheckStatusSkipped, "")
			},
			expectations: []traceabilityExpectation{
				{"SC1", "L4:holistic_judge", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L4:holistic_judge"},
			},
		},
		{
			name:           "E16 no judge at all",
			changeEvidence: func(evidence *design.TraceabilityEvidence) { evidence.Judge = nil },
			expectations: []traceabilityExpectation{
				{"SC1", "L4:holistic_judge", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L4:holistic_judge"},
				{"SC2", "L4:holistic_judge", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L4:holistic_judge"},
			},
		},
		{
			name:           "E14 no simulation at all",
			changeEvidence: func(evidence *design.TraceabilityEvidence) { evidence.Simulation = nil },
			expectations: []traceabilityExpectation{
				{"SC1", "L3:simulation", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L3:simulation"},
				{"SC3", "L3:simulation", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no node covers SC3"},
			},
		},
		{
			name: "E14 simulation skipped",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				evidence.Simulation = &verifymodels.LayerResult{Status: sharedmodels.CheckStatusSkipped}
			},
			expectations: []traceabilityExpectation{
				{"SC1", "L3:simulation", sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusUnknown, "no evidence from L3:simulation"},
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcome := traceabilityScoreWith(t, nil, testCase.changeEvidence)

			traceabilityCheckExpectations(t, outcome, testCase.expectations)
			if outcome.Layer.Status == sharedmodels.CheckStatusPass {
				t.Errorf("expected the layer never to pass with missing evidence, got pass")
			}
		})
	}
}

// T08 (R06, R07, E02, E03): a criterion with no node, or with a node but no node test, is unknown even when
// every other piece of evidence passes.
func TestScoreMatrixNeverPassesACriterionWithoutANodeTest(t *testing.T) {
	t.Run("E02 no node covers the criterion", func(t *testing.T) {
		outcome := traceabilityScoreWith(t, nil, nil)

		criterion := traceabilityFindCriterion(t, outcome.Matrix, "SC3")
		expectedCovers := []designmodels.CoverRef{
			{Kind: designmodels.CoverKindTest, ID: "L3:simulation", Status: sharedmodels.CheckStatusPass},
			{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusPass},
		}
		if !reflect.DeepEqual(criterion.Covers, expectedCovers) || criterion.Status != sharedmodels.CheckStatusUnknown {
			t.Errorf("expected SC3 unknown with simulation and judge covers only, got %+v", criterion)
		}
		traceabilityCheckExpectations(t, outcome, []traceabilityExpectation{
			{criterionID: "SC3", criterionStatus: sharedmodels.CheckStatusUnknown, note: "no node covers SC3"},
		})
	})

	t.Run("E03 only a node with an empty verify block covers the criterion", func(t *testing.T) {
		outcome := traceabilityScoreWith(t, func(spec *designmodels.WorkflowSpec) { spec.Nodes[2].Covers = nil }, nil)

		criterion := traceabilityFindCriterion(t, outcome.Matrix, "SC1")
		expectedCovers := []designmodels.CoverRef{
			{Kind: designmodels.CoverKindNode, ID: "notify", Status: sharedmodels.CheckStatusPass},
			{Kind: designmodels.CoverKindTest, ID: "L3:simulation", Status: sharedmodels.CheckStatusPass},
			{Kind: designmodels.CoverKindJudge, ID: "L4:holistic_judge", Status: sharedmodels.CheckStatusPass},
		}
		if !reflect.DeepEqual(criterion.Covers, expectedCovers) || criterion.Status != sharedmodels.CheckStatusUnknown {
			t.Errorf("expected SC1 unknown with no L1 cover, got %+v", criterion)
		}
		traceabilityCheckExpectations(t, outcome, []traceabilityExpectation{
			{criterionID: "SC1", criterionStatus: sharedmodels.CheckStatusUnknown, note: "no node test covers SC1"},
		})
	})
}

// T09 (R07, §4.4 rules 1–7, E11, E12, E20, E21, E30): every non-passing criterion gets exactly one note, chosen by
// the first matching rule; a passing criterion gets none.
func TestScoreMatrixChoosesOneNotePerCriterion(t *testing.T) {
	judgeNoteWithUnicodeAndNewline := "2/12 drafts use “slang” —\n  see draft 4 "
	testCases := []struct {
		name           string
		changeSpec     func(spec *designmodels.WorkflowSpec)
		changeEvidence func(evidence *design.TraceabilityEvidence)
		expectation    traceabilityExpectation
	}{
		{
			name: "rule 1 judge note beats a failing node test",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusFail)
				traceabilitySetJudgeVerdict(evidence, "SC1", sharedmodels.CheckStatusFail, "a post went out twice on Tuesday")
			},
			expectation: traceabilityExpectation{criterionID: "SC1", criterionStatus: sharedmodels.CheckStatusFail, note: "a post went out twice on Tuesday"},
		},
		{
			name: "rule 1 judge note beats no node (E20)",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetJudgeVerdict(evidence, "SC3", sharedmodels.CheckStatusFail, "Monday's post was late")
			},
			expectation: traceabilityExpectation{criterionID: "SC3", criterionStatus: sharedmodels.CheckStatusFail, note: "Monday's post was late"},
		},
		{
			name: "rule 1 judge warn note copied exactly (E11)",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetJudgeVerdict(evidence, "SC2", sharedmodels.CheckStatusWarn, judgeNoteWithUnicodeAndNewline)
			},
			expectation: traceabilityExpectation{criterionID: "SC2", criterionStatus: sharedmodels.CheckStatusWarn, note: judgeNoteWithUnicodeAndNewline},
		},
		{
			name: "judge pass with a note gives no note (E12 of the edge list)",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetJudgeVerdict(evidence, "SC2", sharedmodels.CheckStatusPass, "tone looks fine")
			},
			expectation: traceabilityExpectation{criterionID: "SC2", criterionStatus: sharedmodels.CheckStatusPass, note: ""},
		},
		{
			name: "judge fail without a note falls through to rule 4",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetJudgeVerdict(evidence, "SC2", sharedmodels.CheckStatusFail, "")
			},
			expectation: traceabilityExpectation{criterionID: "SC2", criterionStatus: sharedmodels.CheckStatusFail, note: "L4:holistic_judge failed"},
		},
		{
			name:        "rule 2 no node covers the criterion",
			expectation: traceabilityExpectation{criterionID: "SC3", criterionStatus: sharedmodels.CheckStatusUnknown, note: "no node covers SC3"},
		},
		{
			name:        "rule 3 no node test covers the criterion",
			changeSpec:  func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].Verify = designmodels.NodeVerify{} },
			expectation: traceabilityExpectation{criterionID: "SC2", criterionStatus: sharedmodels.CheckStatusUnknown, note: "no node test covers SC2"},
		},
		{
			name: "rule 4 first failing cover",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusFail)
			},
			expectation: traceabilityExpectation{criterionID: "SC1", criterionStatus: sharedmodels.CheckStatusFail, note: "L1:publish failed"},
		},
		{
			name: "rule 4 beats an earlier unknown cover",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusUnknown)
				evidence.Simulation = &verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail}
			},
			expectation: traceabilityExpectation{criterionID: "SC1", criterionStatus: sharedmodels.CheckStatusFail, note: "L3:simulation failed"},
		},
		{
			name: "rule 4 simulation passes but a child failed (E30)",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				evidence.Simulation = &verifymodels.LayerResult{
					Status: sharedmodels.CheckStatusPass,
					Nodes:  []verifymodels.NodeResult{{ID: "publish", Status: sharedmodels.CheckStatusFail}},
				}
			},
			expectation: traceabilityExpectation{
				criterionID: "SC1", coverID: "L3:simulation", coverStatus: sharedmodels.CheckStatusFail,
				criterionStatus: sharedmodels.CheckStatusFail, note: "L3:simulation failed",
			},
		},
		{
			name: "rule 5 node test could not run",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusErrorInfra)
			},
			expectation: traceabilityExpectation{criterionID: "SC1", criterionStatus: sharedmodels.CheckStatusErrorInfra, note: "L1:publish could not run"},
		},
		{
			name: "rule 6 first cover without evidence",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusUnknown)
			},
			expectation: traceabilityExpectation{criterionID: "SC1", criterionStatus: sharedmodels.CheckStatusUnknown, note: "no evidence from L1:publish"},
		},
		{
			name: "rule 7 first warning cover in cover order (E21)",
			changeEvidence: func(evidence *design.TraceabilityEvidence) {
				traceabilitySetNodeTestStatus(evidence, "publish", sharedmodels.CheckStatusWarn)
				evidence.Simulation = &verifymodels.LayerResult{Status: sharedmodels.CheckStatusWarn}
			},
			expectation: traceabilityExpectation{criterionID: "SC1", criterionStatus: sharedmodels.CheckStatusWarn, note: "L1:publish passed with warnings"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outcome := traceabilityScoreWith(t, testCase.changeSpec, testCase.changeEvidence)

			traceabilityCheckExpectations(t, outcome, []traceabilityExpectation{testCase.expectation})
		})
	}
}

// traceabilityTwoCriteriaIntent returns the fixture intent without SC3, so every criterion can pass.
func traceabilityTwoCriteriaIntent() *intakemodels.IntentContract {
	intent := newTraceabilityTestIntent()
	intent.SuccessCriteria = intent.SuccessCriteria[:2]
	return intent
}

// T10 (R13, E05): a node covering an id the intent does not define gives one warn note per node and id.
func TestScoreMatrixReportsCoversOfUndefinedCriteriaAsWarnings(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	spec := newTraceabilityTestSpec()
	spec.Nodes[2].Covers = []string{"SC1", "SC9", "SC9"}
	spec.Nodes[3].Covers = []string{"SC1", "SC9"}
	traceabilitySaveInputs(t, fileStore, traceabilityTwoCriteriaIntent(), spec)
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
	service := newTraceabilityTestService(t, fileStore)

	outcome, err := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedNotes := []string{
		"node publish covers SC9, which the intent does not define",
		"node notify covers SC9, which the intent does not define",
	}
	if !reflect.DeepEqual(outcome.Layer.Notes, expectedNotes) {
		t.Errorf("expected notes %q, got %q", expectedNotes, outcome.Layer.Notes)
	}
	if outcome.Layer.Status != sharedmodels.CheckStatusWarn {
		t.Errorf("expected the layer warn, got %q", outcome.Layer.Status)
	}
	for _, criterionID := range []string{"SC1", "SC2"} {
		if result := traceabilityFindResult(t, outcome.Layer, criterionID); result.Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected %s pass, got %+v", criterionID, result)
		}
	}
}

// T11 (R14, E01): an intent with no success criteria saves criteria: [] and is unknown, never pass.
func TestScoreMatrixWithoutCriteriaIsUnknownNeverPass(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intent := newTraceabilityTestIntent()
	intent.SuccessCriteria = nil
	spec := newTraceabilityTestSpec()
	for index := range spec.Nodes {
		spec.Nodes[index].Covers = nil
	}
	traceabilitySaveInputs(t, fileStore, intent, spec)
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
	service := newTraceabilityTestService(t, fileStore)

	builtMatrix, buildError := service.BuildMatrix(context.Background())
	builtData, _ := fileStore.ReadFile(designrepositories.TraceabilityFile)
	outcome, scoreError := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())
	scoredData, _ := fileStore.ReadFile(designrepositories.TraceabilityFile)

	if buildError != nil || scoreError != nil {
		t.Fatalf("expected no errors, got build %v and score %v", buildError, scoreError)
	}
	if builtMatrix == nil || len(builtMatrix.Criteria) != 0 {
		t.Errorf("expected an empty built matrix, got %+v", builtMatrix)
	}
	for _, savedData := range [][]byte{builtData, scoredData} {
		if !bytes.Contains(savedData, []byte(`"criteria": []`)) {
			t.Errorf("expected \"criteria\": [] in the saved file, got %s", savedData)
		}
	}
	if outcome.Layer.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected the layer unknown, got %q", outcome.Layer.Status)
	}
	if len(outcome.Layer.Notes) == 0 || outcome.Layer.Notes[0] != "the intent has no success criteria, so nothing can be traced" {
		t.Errorf("expected the no-criteria note first, got %q", outcome.Layer.Notes)
	}
	if len(outcome.Layer.Criteria) != 0 {
		t.Errorf("expected no criterion results, got %+v", outcome.Layer.Criteria)
	}

	// unknown is only the floor: a failing adopted gap still shows, so the layer fails closed.
	t.Run("a failing adopted gap outranks unknown", func(t *testing.T) {
		traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{traceabilityAdoptedGap([]string{})})

		outcome, err := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if outcome.Layer.Status != sharedmodels.CheckStatusFail {
			t.Errorf("expected the layer fail, got %q", outcome.Layer.Status)
		}
		expectedNotes := []string{
			"the intent has no success criteria, so nothing can be traced",
			"adopted gap G1 cites no claim, so no node can be traced to it",
		}
		if strings.Join(outcome.Layer.Notes, "|") != strings.Join(expectedNotes, "|") {
			t.Errorf("expected notes %q, got %q", expectedNotes, outcome.Layer.Notes)
		}
	})
}

// T15 (R15, E22): intent and spec load errors come back unchanged (exit 3) from both methods, and nothing is saved.
func TestBuildAndScoreMatrixReturnIntentAndSpecErrorsUnchanged(t *testing.T) {
	testCases := []struct {
		name     string
		intent   *intakemodels.IntentContract
		spec     *designmodels.WorkflowSpec
		callName string
	}{
		{name: "build without intent", spec: newTraceabilityTestSpec(), callName: "build"},
		{name: "score without intent", spec: newTraceabilityTestSpec(), callName: "score"},
		{name: "build without spec", intent: newTraceabilityTestIntent(), callName: "build"},
		{name: "score without spec", intent: newTraceabilityTestIntent(), callName: "score"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			traceabilitySaveInputs(t, fileStore, testCase.intent, testCase.spec)
			traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
			logger, logOutput := newTraceabilityTestLogger()
			service := newTraceabilityTestServiceWithLogger(fileStore, logger)

			var err error
			if testCase.callName == "build" {
				_, err = service.BuildMatrix(context.Background())
			} else {
				_, err = service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())
			}

			var intentNotFoundError *intakeerrors.ErrIntentNotFound
			var specNotFoundError *designerrors.ErrSpecNotFound
			if testCase.intent == nil && !errors.As(err, &intentNotFoundError) {
				t.Fatalf("expected ErrIntentNotFound, got %v", err)
			}
			if testCase.spec == nil && !errors.As(err, &specNotFoundError) {
				t.Fatalf("expected ErrSpecNotFound, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
				t.Errorf("expected exit code 3, got %d", sharederrors.ExitCodeFor(err))
			}
			if exists, _ := fileStore.FileExists(designrepositories.TraceabilityFile); exists {
				t.Error("expected traceability.json not to be written")
			}
			if saved := traceabilityRecordsWithMessage(traceabilityLogRecords(t, logOutput), traceabilitySavedLogMessage); len(saved) != 0 {
				t.Errorf("expected no %q line on a failed load, got %+v", traceabilitySavedLogMessage, saved)
			}
		})
	}
}

// T16 (R17, E23): a failed save is logged at error level and returned as ErrSavingTraceability (exit 1) that keeps
// the store error; the previous traceability.json stays byte for byte, and no success line is logged.
func TestScoreMatrixReturnsSavingErrorAndKeepsThePreviousFile(t *testing.T) {
	memoryStore := storage.NewMemoryFileStore()
	traceabilitySaveInputs(t, memoryStore, newTraceabilityTestIntent(), newTraceabilityTestSpec())
	traceabilitySaveGaps(t, memoryStore, []researchmodels.Gap{})
	previousData := []byte("{\n  \"schema_version\": 1,\n  \"criteria\": []\n}\n")
	if err := memoryStore.WriteFile(designrepositories.TraceabilityFile, previousData); err != nil {
		t.Fatalf("could not write the previous file: %v", err)
	}
	logger, logOutput := newTraceabilityTestLogger()
	service := newTraceabilityTestServiceWithLogger(traceabilityWriteFailingFileStore{MemoryFileStore: memoryStore}, logger)

	_, scoreError := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())
	_, buildError := service.BuildMatrix(context.Background())

	for _, err := range []error{scoreError, buildError} {
		var savingError *designerrors.ErrSavingTraceability
		if !errors.As(err, &savingError) {
			t.Fatalf("expected ErrSavingTraceability, got %v", err)
		}
		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the store error to be kept, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
		}
	}
	storedData, _ := memoryStore.ReadFile(designrepositories.TraceabilityFile)
	if !bytes.Equal(storedData, previousData) {
		t.Errorf("expected the previous file unchanged, got %s", storedData)
	}
	records := traceabilityLogRecords(t, logOutput)
	errorLines := 0
	for _, record := range records {
		if record["level"] == "ERROR" {
			errorLines++
		}
	}
	if errorLines != 2 {
		t.Errorf("expected one error line per failed save, got %d in %+v", errorLines, records)
	}
	if saved := traceabilityRecordsWithMessage(records, traceabilitySavedLogMessage); len(saved) != 0 {
		t.Errorf("expected no %q line on a failed save, got %+v", traceabilitySavedLogMessage, saved)
	}
}

// T17 (R18, E24): a context that is already done stops both methods before any read or write.
func TestBuildAndScoreMatrixStopWhenTheContextIsDone(t *testing.T) {
	countingStore := &traceabilityCountingFileStore{MemoryFileStore: storage.NewMemoryFileStore()}
	traceabilitySaveInputs(t, countingStore.MemoryFileStore, newTraceabilityTestIntent(), newTraceabilityTestSpec())
	traceabilitySaveGaps(t, countingStore.MemoryFileStore, []researchmodels.Gap{})
	service := newTraceabilityTestService(t, countingStore)
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()

	matrix, buildError := service.BuildMatrix(cancelledContext)
	_, scoreError := service.ScoreMatrix(cancelledContext, traceabilityPassingEvidence())

	if !errors.Is(buildError, context.Canceled) || !errors.Is(scoreError, context.Canceled) {
		t.Fatalf("expected context.Canceled from both, got build %v and score %v", buildError, scoreError)
	}
	if matrix != nil {
		t.Errorf("expected no matrix, got %+v", matrix)
	}
	if countingStore.reads != 0 || countingStore.checks != 0 || countingStore.writes != 0 {
		t.Errorf("expected no store calls, got %d reads, %d checks, %d writes", countingStore.reads, countingStore.checks, countingStore.writes)
	}
}

// T18 (R14, R21, E25): scoring twice with the same inputs saves the same bytes and returns equal outcomes; the saved
// file is the returned matrix; every success logs criteria, status and gap_checks.
func TestScoreMatrixIsRepeatableAndSavesWhatItReturns(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), newTraceabilityTestSpec())
	adoptedGap := testutil.NewTestGap("G1", researchmodels.GapSeverityMust, researchmodels.GapDecisionAdopted)
	adoptedGap.ClaimIDs = []string{"C7"}
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{adoptedGap})
	logger, logOutput := newTraceabilityTestLogger()
	service := newTraceabilityTestServiceWithLogger(fileStore, logger)

	firstOutcome, firstError := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())
	firstData, _ := fileStore.ReadFile(designrepositories.TraceabilityFile)
	secondOutcome, secondError := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())
	secondData, _ := fileStore.ReadFile(designrepositories.TraceabilityFile)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if !bytes.Equal(firstData, secondData) || len(firstData) == 0 {
		t.Errorf("expected byte-identical files, got\n%s\nand\n%s", firstData, secondData)
	}
	if !reflect.DeepEqual(firstOutcome, secondOutcome) {
		t.Errorf("expected equal outcomes, got %+v and %+v", firstOutcome, secondOutcome)
	}
	savedMatrix, err := designrepositories.NewTraceabilityRepository(fileStore).FindMatrix()
	if err != nil || !reflect.DeepEqual(savedMatrix, secondOutcome.Matrix) {
		t.Errorf("expected the saved file to equal outcome.Matrix, got %+v (%v)", savedMatrix, err)
	}
	savedRecords := traceabilityRecordsWithMessage(traceabilityLogRecords(t, logOutput), traceabilitySavedLogMessage)
	if len(savedRecords) != 2 {
		t.Fatalf("expected one %q line per call, got %d", traceabilitySavedLogMessage, len(savedRecords))
	}
	lastRecord := savedRecords[1]
	if lastRecord["level"] != "INFO" || lastRecord["criteria"] != float64(3) ||
		lastRecord["status"] != string(secondOutcome.Layer.Status) || lastRecord["gap_checks"] != float64(1) {
		t.Errorf("expected criteria 3, status %q and gap_checks 1, got %+v", secondOutcome.Layer.Status, lastRecord)
	}
}

// T19 (R01, R04, D10): ScoreMatrix rebuilds covers from the current spec instead of reusing the saved matrix.
func TestScoreMatrixRebuildsCoversFromTheCurrentSpec(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), newTraceabilityTestSpec())
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
	service := newTraceabilityTestService(t, fileStore)
	builtMatrix, err := service.BuildMatrix(context.Background())
	if err != nil {
		t.Fatalf("expected the build to work, got %v", err)
	}
	if !traceabilityHasCover(traceabilityFindCriterion(t, builtMatrix, "SC2"), "draft") {
		t.Fatalf("expected the built matrix to have the draft cover on SC2")
	}
	changedSpec := newTraceabilityTestSpec()
	changedSpec.Nodes[1].Covers = nil
	traceabilitySaveInputs(t, fileStore, nil, changedSpec)

	outcome, err := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	criterion := traceabilityFindCriterion(t, outcome.Matrix, "SC2")
	if traceabilityHasCover(criterion, "draft") || traceabilityHasCover(criterion, "L1:draft") {
		t.Errorf("expected no draft covers after the spec change, got %+v", criterion.Covers)
	}
	traceabilityCheckExpectations(t, outcome, []traceabilityExpectation{
		{criterionID: "SC2", criterionStatus: sharedmodels.CheckStatusUnknown, note: "no node covers SC2"},
	})
}

// T21 (R02, D04, E03 of the edge list): a node test cover is added only when one of the six verify fields
// (fixtures, assert, eval_set, rubric, contract_tests, mutants) is set; thresholds or k alone are not a test.
func TestBuildMatrixAddsANodeTestCoverOnlyForANonEmptyVerifyBlock(t *testing.T) {
	testCases := []struct {
		name            string
		verify          designmodels.NodeVerify
		expectNodeCover bool
	}{
		{name: "fixtures", verify: designmodels.NodeVerify{Fixtures: []string{"fixtures/a.json"}}, expectNodeCover: true},
		{name: "assert", verify: designmodels.NodeVerify{Assert: []string{"out.id != ''"}}, expectNodeCover: true},
		{name: "eval_set", verify: designmodels.NodeVerify{Evals: "evals/check.jsonl"}, expectNodeCover: true},
		{name: "rubric", verify: designmodels.NodeVerify{Rubric: "rubric/tone.md"}, expectNodeCover: true},
		{name: "contract_tests", verify: designmodels.NodeVerify{ContractTests: []string{"contracts/a.json"}}, expectNodeCover: true},
		{name: "mutants", verify: designmodels.NodeVerify{Mutants: []string{"drop-key"}}, expectNodeCover: true},
		{name: "empty", verify: designmodels.NodeVerify{}, expectNodeCover: false},
		{name: "thresholds only", verify: designmodels.NodeVerify{Thresholds: map[string]float64{"accuracy": 0.9}}, expectNodeCover: false},
		{name: "k only", verify: designmodels.NodeVerify{K: 3}, expectNodeCover: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			spec := newTraceabilityTestSpec()
			spec.Nodes[2].Verify = testCase.verify
			traceabilitySaveInputs(t, fileStore, newTraceabilityTestIntent(), spec)
			service := newTraceabilityTestService(t, fileStore)

			matrix, err := service.BuildMatrix(context.Background())

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			criterion := traceabilityFindCriterion(t, matrix, "SC1")
			if traceabilityHasCover(criterion, "L1:publish") != testCase.expectNodeCover {
				t.Errorf("expected L1:publish cover %v, got covers %+v", testCase.expectNodeCover, criterion.Covers)
			}
			if !traceabilityHasCover(criterion, "publish") {
				t.Errorf("expected the publish node cover in every case, got %+v", criterion.Covers)
			}
		})
	}
}

// T22 (R02, E17 of the edge list): the L3:simulation cover is added only for the exact checks deterministic and
// simulated-clock; every criterion gets the judge cover.
func TestBuildMatrixAddsTheSimulationCoverOnlyForDeterministicAndSimulatedClockChecks(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intent := newTraceabilityTestIntent()
	intent.SuccessCriteria = []intakemodels.SuccessCriterion{
		{ID: "SC1", Text: "deterministic", Check: intakemodels.CriterionCheckDeterministic},
		{ID: "SC2", Text: "simulated clock", Check: intakemodels.CriterionCheckSimulatedClock},
		{ID: "SC3", Text: "judge", Check: intakemodels.CriterionCheckJudge, Rubric: "rubric/tone.md"},
		{ID: "SC4", Text: "no check", Check: ""},
		{ID: "SC5", Text: "wrong case", Check: "Deterministic"},
		{ID: "SC6", Text: "underscore", Check: "simulated_clock"},
	}
	spec := newTraceabilityTestSpec()
	for index := range spec.Nodes {
		spec.Nodes[index].Covers = nil
	}
	traceabilitySaveInputs(t, fileStore, intent, spec)
	service := newTraceabilityTestService(t, fileStore)

	matrix, err := service.BuildMatrix(context.Background())

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectSimulationCover := map[string]bool{"SC1": true, "SC2": true, "SC3": false, "SC4": false, "SC5": false, "SC6": false}
	for criterionID, expected := range expectSimulationCover {
		criterion := traceabilityFindCriterion(t, matrix, criterionID)
		if traceabilityHasCover(criterion, "L3:simulation") != expected {
			t.Errorf("%s: expected L3:simulation cover %v, got %+v", criterionID, expected, criterion.Covers)
		}
		if !traceabilityHasCover(criterion, "L4:holistic_judge") {
			t.Errorf("%s: expected the judge cover, got %+v", criterionID, criterion.Covers)
		}
	}
}

// T23 (R01, E22 and E25 of the edge list): duplicate and blank criteria are traced as given, in intent order, without
// a crash; checking the intent is S04's job.
func TestBuildAndScoreMatrixTraceDuplicateAndBlankCriteriaAsGiven(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intent := newTraceabilityTestIntent()
	intent.SuccessCriteria = []intakemodels.SuccessCriterion{
		{ID: "SC1", Text: "first text", Check: intakemodels.CriterionCheckDeterministic},
		{ID: "SC1", Text: "second text", Check: intakemodels.CriterionCheckDeterministic},
		{ID: "", Text: "", Check: intakemodels.CriterionCheckJudge},
	}
	traceabilitySaveInputs(t, fileStore, intent, newTraceabilityTestSpec())
	traceabilitySaveGaps(t, fileStore, []researchmodels.Gap{})
	service := newTraceabilityTestService(t, fileStore)

	matrix, buildError := service.BuildMatrix(context.Background())
	outcome, scoreError := service.ScoreMatrix(context.Background(), traceabilityPassingEvidence())

	if buildError != nil || scoreError != nil {
		t.Fatalf("expected no errors, got build %v and score %v", buildError, scoreError)
	}
	if matrix == nil || len(matrix.Criteria) != 3 {
		t.Fatalf("expected three traced criteria, got %+v", matrix)
	}
	expectedTexts := []string{"first text", "second text", ""}
	for index, criterion := range matrix.Criteria {
		if criterion.Text != expectedTexts[index] {
			t.Errorf("criterion %d: expected text %q, got %q", index, expectedTexts[index], criterion.Text)
		}
	}
	if !traceabilityHasCover(matrix.Criteria[0], "publish") || !traceabilityHasCover(matrix.Criteria[1], "publish") {
		t.Errorf("expected both SC1 entries to carry the publish cover, got %+v", matrix.Criteria[:2])
	}
	if identifiers := traceabilityCriterionIDs(outcome.Layer); !reflect.DeepEqual(identifiers, []string{"SC1", "SC1", ""}) {
		t.Errorf("expected criterion results SC1, SC1 and blank, got %v", identifiers)
	}
	if outcome.Layer.Criteria[2].Status == sharedmodels.CheckStatusPass || outcome.Layer.Status == sharedmodels.CheckStatusPass {
		t.Errorf("expected the uncovered blank criterion and the layer never to pass, got %+v", outcome.Layer)
	}
}

// ablationTraceabilityNote is the L4 note of the no-research ablation (S75 R18).
const ablationTraceabilityNote = "ablated (no-research): adopted gaps were not re-checked against research"

// ablationNewTraceabilityService builds the ablated traceability service on the store, like newTraceabilityTestService.
func ablationNewTraceabilityService(fileStore storage.FileStore, ablation string) design.TraceabilityService {
	intentService := intake.NewIntentService(intakerepositories.NewIntentRepository(fileStore), testutil.DiscardLogger())
	specService := design.NewSpecService(designrepositories.NewSpecRepository(fileStore), testutil.DiscardLogger())
	return design.NewAblatedTraceabilityService(intentService, specService, researchrepositories.NewResearchRepository(fileStore),
		designrepositories.NewTraceabilityRepository(fileStore), testutil.DiscardLogger(), ablation)
}

// T22 (S75 R18, E12; finder E34): under no-research ScoreMatrix adds the ablated note counted as warn, so L4 is at
// best warn even with zero gaps and passing evidence; a blank ablation gives exactly NewTraceabilityService's result.
func TestAblatedTraceabilityAddsTheAblatedNoteAsWarn(t *testing.T) {
	testCases := []struct {
		name string
		gaps []researchmodels.Gap
	}{
		{name: "zero gaps (finder E34)", gaps: []researchmodels.Gap{}},
		{name: "one adopted gap", gaps: []researchmodels.Gap{traceabilityAdoptedGap([]string{"C1"})}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			plainStore := storage.NewMemoryFileStore()
			ablatedStore := storage.NewMemoryFileStore()
			blankStore := storage.NewMemoryFileStore()
			for _, fileStore := range []storage.FileStore{plainStore, ablatedStore, blankStore} {
				traceabilitySaveInputs(t, fileStore, traceabilityTwoCriteriaIntent(), newTraceabilityTestSpec())
				traceabilitySaveGaps(t, fileStore, testCase.gaps)
			}

			plainOutcome, plainError := newTraceabilityTestService(t, plainStore).ScoreMatrix(context.Background(), traceabilityPassingEvidence())
			ablatedOutcome, ablatedError := ablationNewTraceabilityService(ablatedStore, benchmodels.AblationNoResearch).ScoreMatrix(context.Background(), traceabilityPassingEvidence())
			blankOutcome, blankError := ablationNewTraceabilityService(blankStore, "").ScoreMatrix(context.Background(), traceabilityPassingEvidence())

			if plainError != nil || ablatedError != nil || blankError != nil {
				t.Fatalf("expected no errors, got %v %v %v", plainError, ablatedError, blankError)
			}
			noteCount := 0
			for _, note := range ablatedOutcome.Layer.Notes {
				if note == ablationTraceabilityNote {
					noteCount++
				}
			}
			if noteCount != 1 {
				t.Errorf("expected the ablated note once, got notes %q", ablatedOutcome.Layer.Notes)
			}
			if ablatedOutcome.Layer.Status == sharedmodels.CheckStatusPass {
				t.Errorf("expected L4 never pass under no-research, got %q", ablatedOutcome.Layer.Status)
			}
			if plainOutcome.Layer.Status == sharedmodels.CheckStatusPass && ablatedOutcome.Layer.Status != sharedmodels.CheckStatusWarn {
				t.Errorf("expected a passing layer to become warn, got %q", ablatedOutcome.Layer.Status)
			}
			if !reflect.DeepEqual(ablatedOutcome.GapChecks, plainOutcome.GapChecks) {
				t.Errorf("expected the S47 gap checks unchanged, got %+v want %+v", ablatedOutcome.GapChecks, plainOutcome.GapChecks)
			}
			if !reflect.DeepEqual(blankOutcome, plainOutcome) {
				t.Errorf("expected a blank ablation to equal NewTraceabilityService\n%+v\n%+v", blankOutcome, plainOutcome)
			}
		})
	}
}
