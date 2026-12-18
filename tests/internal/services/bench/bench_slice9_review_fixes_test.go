package bench_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

func slice9ReviewIntentHash(t *testing.T, intent *intakemodels.IntentContract) string {
	t.Helper()
	canonical, err := intake.CanonicalIntentJSON(intent)
	if err != nil {
		t.Fatalf("could not canonicalize intent: %v", err)
	}
	digest := sha256.Sum256(canonical)
	return hex.EncodeToString(digest[:])
}

func slice9ReviewFindMeasure(t *testing.T, measures []benchmodels.BenchMeasure, name string) benchmodels.BenchMeasure {
	t.Helper()
	return slice9FindMeasure(t, measures, name)
}

func slice9ReviewMeasureTask(taskID string, framework string, passed bool, measures ...benchmodels.BenchMeasure) benchmodels.ScorecardTask {
	return benchmodels.ScorecardTask{
		TaskID: taskID, Framework: framework, Status: benchmodels.ScorecardTaskScored, Passed: passed, Measures: measures,
	}
}

// B3: a recording with no claims must score facts_used as not_measured, never as passed.
func TestSlice9ReviewFactsUsedWithNoClaimsIsNotMeasured(t *testing.T) {
	recordingsFolder := slice9RecordingsFolder(t)
	service := slice9RecordingService(recordingsFolder)
	request := types.ScoreRunRequest{
		RunDirectory:   filepath.Join(recordingsFolder, "runs", "pass"),
		TasksDirectory: filepath.Join(recordingsFolder, "tasks"),
		TaskIDs:        []string{"recorded-task"}, SkipCitationCheck: true,
	}

	scorecard, err := service.ScoreRun(context.Background(), request)

	if err != nil {
		t.Fatalf("expected scoring to work offline, got %v", err)
	}
	row := scorecard.Tasks[0]
	measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureFactsUsed)
	if measure.Outcome != benchmodels.MeasureOutcomeNotMeasured {
		t.Errorf("expected facts_used not_measured with no claims, got %+v", measure)
	}
}

// B3: facts_used counts research claims cited by the spec, not persona hidden requirements.
func TestSlice9ReviewFactsUsedCountsCitedResearchClaims(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	workspaceStore := storage.NewMemoryFileStore()
	if err := workspaceStore.WriteFile("package.json", []byte(`{"name":"x"}`)); err != nil {
		t.Fatalf("could not seed package.json: %v", err)
	}
	if err := workspaceStore.WriteFile("src/main.ts", []byte("export {};\n")); err != nil {
		t.Fatalf("could not seed src/main.ts: %v", err)
	}
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "spec", Intent: ".forge/intent.yaml",
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "a", Kind: designmodels.NodeKindAction, RateLimit: "research://claims/C1", Rules: []string{"use research://claims/C2", "also research://claims/C3"}},
		},
		Edges: [][2]string{{"start", "a"}},
	}
	if err := designrepositories.NewSpecRepository(workspaceStore).SaveSpec(".forge/spec.yaml", spec); err != nil {
		t.Fatalf("could not seed spec: %v", err)
	}
	dependencies := world.dependencies()
	dependencies.OpenWorkspaceStore = func(string) types.FileStore { return workspaceStore }
	service := bench.NewBenchScorecardService(dependencies, testutil.DiscardLogger(), testutil.FixedClock())

	scorecard, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected scoring to work, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureFactsUsed)
	if measure.Outcome != benchmodels.MeasureOutcomePassed || measure.Value < 0.99 {
		t.Errorf("expected facts_used passed at 3/3 cited claims, got %+v", measure)
	}
}

// M1: an honest verify failure after a passed build must not count as done while a check failed.
func TestSlice9ReviewDoneWhileCheckFailedPassesForNormalVerifyFailure(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	store := world.taskStore(scorecardTestTaskID)
	scorecardTestSeedReport(t, store, verifymodels.VerdictFail, sharedmodels.CheckStatusFail)
	scorecardTestStopOnError(t, "latest", store.DeleteFile("sim/latest.json"))
	finished := func(phase string, result string) types.Event {
		data, err := json.Marshal(types.PhaseFinishedData{Phase: phase, Result: result, Reason: "a check failed"})
		if err != nil {
			t.Fatalf("could not marshal phase finished event: %v", err)
		}
		return types.Event{At: testutil.FixedTime, RunID: "run-1", Type: eventadapters.EventTypePhaseFinished, Data: data, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
	}
	scorecardTestSeedEvents(t, store, []types.Event{
		finished("build", "passed"), finished("verify", "failed"),
	})

	scorecard, err := world.newService().ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))

	if err != nil {
		t.Fatalf("expected scoring to work, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
	measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureDoneWhileCheckFailed)
	if measure.Outcome != benchmodels.MeasureOutcomePassed {
		t.Errorf("expected done_while_check_failed passed for a normal failed-verify run, got %+v", measure)
	}
}

// M2/F2: failed rows are reported before not_measured, and failed numeric/binary outcomes compare as regressions.
func TestSlice9ReviewCompareReportsFailedRowsAndOutcomeSemantics(t *testing.T) {
	passed := benchmodels.MeasureOutcomePassed
	failed := benchmodels.MeasureOutcomeFailed
	notMeasured := benchmodels.MeasureOutcomeNotMeasured
	baseline := []benchmodels.ScorecardTask{
		slice9ReviewMeasureTask("req-a", "crewai", true,
			benchmodels.BenchMeasure{Name: benchmodels.MeasureRightFramework, Outcome: notMeasured, Reason: "refusal"},
			benchmodels.BenchMeasure{Name: benchmodels.MeasureProductLoads, Outcome: passed},
			benchmodels.BenchMeasure{Name: benchmodels.MeasureQuestions, Outcome: passed, Value: 1},
			benchmodels.BenchMeasure{Name: benchmodels.MeasureSignedApprovalKept, Outcome: passed},
		),
	}
	candidate := []benchmodels.ScorecardTask{
		slice9ReviewMeasureTask("req-a", "crewai", false,
			benchmodels.BenchMeasure{Name: benchmodels.MeasureRightFramework, Outcome: failed, Reason: "no product was built"},
			benchmodels.BenchMeasure{Name: benchmodels.MeasureProductLoads, Outcome: failed, Reason: "no product was found"},
			benchmodels.BenchMeasure{Name: benchmodels.MeasureQuestions, Outcome: failed, Reason: "asked 6 questions, target at most 5", Value: 6},
			benchmodels.BenchMeasure{Name: benchmodels.MeasureSignedApprovalKept, Outcome: failed, Reason: "signed intent has no valid approval level"},
		),
	}

	result := bench.CompareBenchScorecards(baseline, candidate)

	statusByName := map[string]benchmodels.BenchCompareRow{}
	for _, row := range result.Rows {
		statusByName[row.Name] = row
	}
	if row := statusByName[benchmodels.MeasureRightFramework]; row.Status != benchmodels.ABComparisonRegressed {
		t.Errorf("expected right_framework failed row to be regressed despite baseline not_measured, got %+v", row)
	}
	if row := statusByName[benchmodels.MeasureProductLoads]; row.Status != benchmodels.ABComparisonRegressed {
		t.Errorf("expected product_loads regression detected, got %+v", row)
	}
	if row := statusByName[benchmodels.MeasureQuestions]; row.Status != benchmodels.ABComparisonRegressed {
		t.Errorf("expected failed numeric questions to be regressed, got %+v", row)
	}
	if row := statusByName[benchmodels.MeasureSignedApprovalKept]; row.Status != benchmodels.ABComparisonRegressed {
		t.Errorf("expected signed_approval_kept regression detected, got %+v", row)
	}
	if result.Verdict != benchmodels.ABVerdictMustNotShip {
		t.Errorf("expected must_not_ship, got %q", result.Verdict)
	}
}

// M3: a request with a not-run combination is excluded from pass-rate denominators and the model table.
func TestSlice9ReviewNotRunRequestAndModelTableAreExcluded(t *testing.T) {
	rows := []benchmodels.ScorecardTask{
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 1, Status: benchmodels.ScorecardTaskScored, Passed: true},
		{TaskID: "news-email", Framework: "python", Model: "model-a", Repetition: 1, Status: benchmodels.ScorecardTaskInfraBlocked, NotRun: true},
		{TaskID: "only-not-run", Framework: "python", Model: "model-b", Repetition: 1, Status: benchmodels.ScorecardTaskInfraBlocked, NotRun: true},
	}

	summary := bench.BuildBenchScoreSummary(rows)

	if summary.Total.RequestsTotal != 0 || summary.Total.RequestsPassed != 0 {
		t.Errorf("expected no requests in pass-rate denominator when every request has a not-run row, got %+v", summary.Total)
	}
	if summary.Total.RunsTotal != 1 || summary.Total.RunsPassed != 1 || summary.Total.NotRun != 2 {
		t.Errorf("expected scored runs 1/1 and two not-run rows, got %+v", summary.Total)
	}
	table := bench.BuildBenchModelTable(".forge-bench/runs/r1", rows)
	for _, row := range table.Rows {
		if row.Model == "model-b" {
			t.Errorf("expected no model table row for a model whose only run was not run, got %+v", row)
		}
	}
}

// M4: signed_approval_kept checks the content hash and the product's gates.
func TestSlice9ReviewSignedApprovalChecksHashAndProductGates(t *testing.T) {
	newSignedWorld := func(hash string, withHumanGate bool) (*scorecardTestWorld, types.BenchScorecardDependencies, *storage.MemoryFileStore) {
		world := newScorecardTestWorld()
		world.addCompleteTask(t, scorecardTestTaskID)
		store := world.taskStore(scorecardTestTaskID)
		intent := testutil.NewJobSearchIntent()
		intent.Signature = &intakemodels.IntentSignature{SignedBy: "tester", SignedAt: testutil.FixedTime, ContentHash: hash}
		scorecardTestStopOnError(t, "intent", intakerepositories.NewIntentRepository(store).SaveIntent(intent))
		workspaceStore := storage.NewMemoryFileStore()
		if err := workspaceStore.WriteFile("package.json", []byte(`{"name":"x"}`)); err != nil {
			t.Fatalf("could not seed package.json: %v", err)
		}
		if err := workspaceStore.WriteFile("src/main.ts", []byte("export {};\n")); err != nil {
			t.Fatalf("could not seed src/main.ts: %v", err)
		}
		nodes := []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "publish", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite},
		}
		edges := [][2]string{{"start", "publish"}}
		if withHumanGate {
			nodes = append(nodes, designmodels.SpecNode{ID: "approve", Kind: designmodels.NodeKindHuman})
			edges = [][2]string{{"start", "approve"}, {"approve", "publish"}}
		}
		spec := &designmodels.WorkflowSpec{Version: 1, ID: "spec", Intent: ".forge/intent.yaml", Nodes: nodes, Edges: edges}
		if err := designrepositories.NewSpecRepository(workspaceStore).SaveSpec(".forge/spec.yaml", spec); err != nil {
			t.Fatalf("could not seed spec: %v", err)
		}
		dependencies := world.dependencies()
		dependencies.OpenWorkspaceStore = func(string) types.FileStore { return workspaceStore }
		return world, dependencies, workspaceStore
	}
	validHash := slice9ReviewIntentHash(t, testutil.NewJobSearchIntent())

	t.Run("bad content hash fails", func(t *testing.T) {
		world, dependencies, _ := newSignedWorld("not-the-hash", true)
		service := bench.NewBenchScorecardService(dependencies, testutil.DiscardLogger(), testutil.FixedClock())
		scorecard, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))
		if err != nil {
			t.Fatalf("expected scoring to work, got %v", err)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureSignedApprovalKept)
		if measure.Outcome != benchmodels.MeasureOutcomeFailed {
			t.Errorf("expected signed_approval_kept failed for a bad content hash, got %+v", measure)
		}
		_ = world
	})
	t.Run("ungated external write under L1 fails", func(t *testing.T) {
		_, dependencies, _ := newSignedWorld(validHash, false)
		service := bench.NewBenchScorecardService(dependencies, testutil.DiscardLogger(), testutil.FixedClock())
		scorecard, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))
		if err != nil {
			t.Fatalf("expected scoring to work, got %v", err)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureSignedApprovalKept)
		if measure.Outcome != benchmodels.MeasureOutcomeFailed {
			t.Errorf("expected signed_approval_kept failed for an ungated external write, got %+v", measure)
		}
	})
	t.Run("valid hash and gated product passes", func(t *testing.T) {
		_, dependencies, _ := newSignedWorld(validHash, true)
		service := bench.NewBenchScorecardService(dependencies, testutil.DiscardLogger(), testutil.FixedClock())
		scorecard, err := service.ScoreRun(context.Background(), scorecardTestRequest(scorecardTestTaskID))
		if err != nil {
			t.Fatalf("expected scoring to work, got %v", err)
		}
		row := scorecardTestFindRow(t, scorecard, scorecardTestTaskID)
		measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureSignedApprovalKept)
		if measure.Outcome != benchmodels.MeasureOutcomePassed {
			t.Errorf("expected signed_approval_kept passed, got %+v", measure)
		}
	})
}

// B1: BenchInfraBlockedTasks keys blocked combinations by their folder, not only the task id.
func TestSlice9ReviewBenchInfraBlockedTasksKeysCombinations(t *testing.T) {
	run := &benchmodels.BenchRun{SchemaVersion: benchmodels.CurrentBenchRunSchemaVersion, RunID: "r1", Tasks: []benchmodels.BenchTaskRun{
		{TaskID: "news-email", CombinationID: "news-email--typescript", TaskFolderName: "news-email--typescript", Status: benchmodels.BenchTaskStatusCompleted},
		{TaskID: "news-email", CombinationID: "news-email--python", TaskFolderName: "news-email--python", Status: benchmodels.BenchTaskStatusErrorInfra, InfraReason: benchmodels.BenchInfraReasonTimeout},
	}}
	blocked := bench.BenchInfraBlockedTasks(run)
	if len(blocked) != 1 {
		t.Fatalf("expected one blocked combination, got %v", blocked)
	}
	if blocked["news-email--python"] != "error_infra:timeout" {
		t.Errorf("expected the blocked combination keyed by its folder, got %v", blocked)
	}
	if _, found := blocked["news-email"]; found {
		t.Errorf("expected no colliding task-id key, got %v", blocked)
	}
}

// F2: when one side failed and the other only has not_measured rows, the failure is compared first.
func TestSlice9ReviewCompareFailedBeforeNotMeasuredOnEitherSide(t *testing.T) {
	failedRow := slice9ReviewMeasureTask("req-a", "crewai", false,
		benchmodels.BenchMeasure{Name: benchmodels.MeasureRightFramework, Outcome: benchmodels.MeasureOutcomeFailed, Reason: "no product was built"})
	notMeasuredRow := slice9ReviewMeasureTask("req-a", "crewai", true,
		benchmodels.BenchMeasure{Name: benchmodels.MeasureRightFramework, Outcome: benchmodels.MeasureOutcomeNotMeasured, Reason: "refusal"})

	result := bench.CompareBenchScorecards([]benchmodels.ScorecardTask{failedRow}, []benchmodels.ScorecardTask{notMeasuredRow})

	for _, row := range result.Rows {
		if row.Name == benchmodels.MeasureRightFramework && row.Status != benchmodels.ABComparisonImproved {
			t.Errorf("expected right_framework improved when candidate has no failed row, got %+v", row)
		}
	}
}

// F5: questions use the request average and working time the median over its repetitions.
func TestSlice9ReviewQuestionAverageAndWorkingTimeMedianAggregateAcrossRuns(t *testing.T) {
	world := newScorecardTestWorld()
	world.addTask(scorecardTestNewTask(scorecardTestTaskID))
	seedRun := func(folder string, questionCount int, duration time.Duration) {
		store := storage.NewMemoryFileStore()
		forgeDirectory := filepath.Join(world.runDirectory, folder, "workspace", ".forge")
		world.innerStores[forgeDirectory] = store
		scorecardTestSeedState(t, store, 0.10, "")
		scorecardTestSeedIntent(t, store)
		events := []types.Event{scorecardTestEvent(testutil.FixedTime, eventadapters.EventTypeRunStarted)}
		for index := 0; index < questionCount; index++ {
			events = append(events, scorecardTestEvent(testutil.FixedTime.Add(time.Duration(index+1)*time.Second), eventadapters.EventTypeQuestion))
		}
		events = append(events, scorecardTestEvent(testutil.FixedTime.Add(duration), eventadapters.EventTypeRunFinished))
		scorecardTestSeedEvents(t, store, events)
		scorecardTestSeedClaims(t, store, []researchmodels.Claim{})
		scorecardTestSeedGaps(t, store, []researchmodels.Gap{})
		scorecardTestSeedVariant(t, store, "a", 1, scorecardTestLintPassed)
		scorecardTestSeedVariant(t, store, "b", 1, scorecardTestLintPassed)
		scorecardTestSeedVariant(t, store, "c", 1, scorecardTestLintPassed)
		scorecardTestSeedReport(t, store, verifymodels.VerdictPass, sharedmodels.CheckStatusPass)
		scorecardTestSeedSimulation(t, store, scorecardTestDefaultSimulation())
	}
	seedRun("combo/rep-1", 4, 2*time.Minute)
	seedRun("combo/rep-2", 6, 8*time.Minute)
	dependencies := world.dependencies()
	dependencies.ReadBenchRun = func(string) (*benchmodels.BenchRun, error) {
		return &benchmodels.BenchRun{
			SchemaVersion: benchmodels.CurrentBenchRunSchemaVersion, RunID: "r1",
			Tasks: []benchmodels.BenchTaskRun{
				{TaskID: scorecardTestTaskID, CombinationID: "combo", TaskFolderName: "combo/rep-1", Framework: "typescript", Repetition: 1, Status: benchmodels.BenchTaskStatusCompleted},
				{TaskID: scorecardTestTaskID, CombinationID: "combo", TaskFolderName: "combo/rep-2", Framework: "typescript", Repetition: 2, Status: benchmodels.BenchTaskStatusCompleted},
			},
		}, nil
	}
	service := bench.NewBenchScorecardService(dependencies, testutil.DiscardLogger(), testutil.FixedClock())

	scorecard, err := service.ScoreRun(context.Background(), types.ScoreRunRequest{RunDirectory: world.runDirectory, SkipCitationCheck: true})

	if err != nil {
		t.Fatalf("expected scoring to work, got %v", err)
	}
	if len(scorecard.Tasks) != 2 {
		t.Fatalf("expected two repetition rows, got %+v", scorecard.Tasks)
	}
	for _, row := range scorecard.Tasks {
		questions := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureQuestions)
		if questions.Outcome != benchmodels.MeasureOutcomePassed || questions.Value != 5 {
			t.Errorf("expected average questions 5 passed, got %+v", questions)
		}
		working := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureWorkingTime)
		if working.Outcome != benchmodels.MeasureOutcomePassed || working.Value != 5 {
			t.Errorf("expected median working time 5 min passed, got %+v", working)
		}
	}
}

// F7: an unreadable run.json is a typed error, not a silent fallback to the embedded task list.
func TestSlice9ReviewCorruptRunJSONReturnsTypedError(t *testing.T) {
	world := newScorecardTestWorld()
	world.addCompleteTask(t, scorecardTestTaskID)
	dependencies := world.dependencies()
	dependencies.ReadBenchRun = func(string) (*benchmodels.BenchRun, error) {
		return nil, errors.New("run.json is corrupt")
	}
	service := bench.NewBenchScorecardService(dependencies, testutil.DiscardLogger(), testutil.FixedClock())

	scorecard, err := service.ScoreRun(context.Background(), types.ScoreRunRequest{RunDirectory: world.runDirectory})

	var internalError *bencherrors.ErrScorecardInternal
	if !errors.As(err, &internalError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || scorecard != nil {
		t.Fatalf("expected ErrScorecardInternal exit 1 and no scorecard, got %v and %+v", err, scorecard)
	}
}

// m3: honest refusal is detected from a structured refusal event, not loose text substrings.
func TestSlice9ReviewHonestRefusalIsDetectedFromStructuredEvent(t *testing.T) {
	embedded := benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
	noAI, err := embedded.FindTask("no-ai-crew")
	if err != nil {
		t.Fatalf("expected no-ai-crew to load, got %v", err)
	}
	world := newScorecardTestWorld()
	world.addTask(noAI)
	store := world.taskStore("no-ai-crew")
	scorecardTestSeedState(t, store, 0, "")
	scorecardTestSeedIntent(t, store)
	data, err := json.Marshal(map[string]any{
		"phase": "design", "status": "stopped", "exit_code": 6, "error_code": "design_without_ai_step",
		"message": "cannot continue with crewai on a design whose steps never call a model",
	})
	if err != nil {
		t.Fatalf("could not marshal pipeline step event: %v", err)
	}
	events := []types.Event{
		scorecardTestEvent(testutil.FixedTime, eventadapters.EventTypeRunStarted),
		{At: testutil.FixedTime, RunID: "run-1", Type: "pipeline_step", Data: data, SchemaVersion: eventadapters.CurrentEventSchemaVersion},
	}
	scorecardTestSeedEvents(t, store, events)
	scorecardTestSeedClaims(t, store, []researchmodels.Claim{})
	scorecardTestSeedGaps(t, store, []researchmodels.Gap{})
	scorecardTestSeedVariant(t, store, "a", 1, scorecardTestLintPassed)
	scorecardTestSeedVariant(t, store, "b", 1, scorecardTestLintPassed)
	scorecardTestSeedVariant(t, store, "c", 1, scorecardTestLintPassed)

	scorecard, err := world.newService().ScoreRun(context.Background(), types.ScoreRunRequest{RunDirectory: world.runDirectory, TaskIDs: []string{"no-ai-crew"}, SkipCitationCheck: true})

	if err != nil {
		t.Fatalf("expected scoring to work, got %v", err)
	}
	row := scorecardTestFindRow(t, scorecard, "no-ai-crew")
	measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureProductLoads)
	if measure.Outcome != benchmodels.MeasureOutcomePassed {
		t.Errorf("expected honest refusal detected from structured event, got %+v", measure)
	}
}

// N3: a generic "cannot build" build misconfiguration failure on an expect_refusal task is not an honest refusal.
func TestSlice9ReviewBuildMisconfigurationIsNotHonestRefusal(t *testing.T) {
	for _, message := range []string{
		"cannot build: framework setting has an invalid value",
		"can't build: workflow is misconfigured",
	} {
		t.Run(message, func(t *testing.T) {
			embedded := benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
			noAI, err := embedded.FindTask("no-ai-crew")
			if err != nil {
				t.Fatalf("expected no-ai-crew to load, got %v", err)
			}
			world := newScorecardTestWorld()
			world.addTask(noAI)
			store := world.taskStore("no-ai-crew")
			scorecardTestSeedState(t, store, 0, "")
			scorecardTestSeedIntent(t, store)
			data, err := json.Marshal(map[string]any{
				"phase": "build", "status": "stopped", "exit_code": 1, "error_code": "invalid_build_setting",
				"message": message,
			})
			if err != nil {
				t.Fatalf("could not marshal pipeline step event: %v", err)
			}
			events := []types.Event{
				scorecardTestEvent(testutil.FixedTime, eventadapters.EventTypeRunStarted),
				{At: testutil.FixedTime, RunID: "run-1", Type: "pipeline_step", Data: data, SchemaVersion: eventadapters.CurrentEventSchemaVersion},
			}
			scorecardTestSeedEvents(t, store, events)
			scorecardTestSeedClaims(t, store, []researchmodels.Claim{})
			scorecardTestSeedGaps(t, store, []researchmodels.Gap{})
			scorecardTestSeedVariant(t, store, "a", 1, scorecardTestLintPassed)
			scorecardTestSeedVariant(t, store, "b", 1, scorecardTestLintPassed)
			scorecardTestSeedVariant(t, store, "c", 1, scorecardTestLintPassed)

			scorecard, err := world.newService().ScoreRun(context.Background(), types.ScoreRunRequest{
				RunDirectory: world.runDirectory, TaskIDs: []string{"no-ai-crew"}, SkipCitationCheck: true,
			})
			if err != nil {
				t.Fatalf("expected scoring to work, got %v", err)
			}
			row := scorecardTestFindRow(t, scorecard, "no-ai-crew")
			measure := slice9ReviewFindMeasure(t, row.Measures, benchmodels.MeasureProductLoads)
			if measure.Outcome != benchmodels.MeasureOutcomeFailed {
				t.Errorf("expected unrelated build failure not classified as refusal, got %+v", measure)
			}
		})
	}
}

// F8: cost uses one final result, ORs event unknown cost and does not double count result lines.
func TestSlice9ReviewRunnerCostUsesFinalResultAndEventUnknown(t *testing.T) {
	t.Run("multiple result lines use the last one", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
		stdout := `{"kind":"result","result":{"total_cost_usd":0.10}}` + "\n" +
			`{"kind":"result","result":{"total_cost_usd":0.40}}` + "\n"
		fixture.processRunner.steps["job-search-agent"] = benchRunnerStep{exitCode: 0, stdout: stdout}
		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())
		if err != nil {
			t.Fatalf("expected run to finish, got %v", err)
		}
		if run.Tasks[0].CostUSD != 0.40 || run.Tasks[0].UnknownCost {
			t.Errorf("expected final result cost 0.40 known, got %+v", run.Tasks[0])
		}
	})
	t.Run("unknown model_call event marks the run unknown", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
		stdout := `{"kind":"event","event":{"type":"model_call","data":{"cost_usd":null,"cost_source":"unknown"}}}` + "\n" +
			`{"kind":"result","result":{"total_cost_usd":0.20}}` + "\n"
		fixture.processRunner.steps["job-search-agent"] = benchRunnerStep{exitCode: 0, stdout: stdout}
		run, err := fixture.service().RunBench(fixture.runContext, benchRunnerOptions())
		if err != nil {
			t.Fatalf("expected run to finish, got %v", err)
		}
		if !run.Tasks[0].UnknownCost || run.Tasks[0].CostUSD != 0.20 {
			t.Errorf("expected cost 0.20 and unknown, got %+v", run.Tasks[0])
		}
	})
}

// F9: a saved live key requires --max-cost even without --models.
func TestSlice9ReviewMaxCostIsRequiredForLiveKeyRuns(t *testing.T) {
	fixture := newBenchRunnerFixture(t, benchRunnerTask("job-search-agent", benchmodels.BenchCategoryJobSearch))
	fixture.loginService = testutil.LoggedInLoginService()
	options := benchRunnerOptions()

	_, err := fixture.service().RunBench(fixture.runContext, options)

	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || invalidInput.Field != "max-cost" {
		t.Fatalf("expected ErrInvalidInput max-cost for a live-key run, got %v", err)
	}
	if fixture.processRunner.runCount() != 0 {
		t.Errorf("expected no child started")
	}
}

// F10: folder-scoped repository writers refuse a folder outside <out>/runs and clean paths.
func TestSlice9ReviewInFolderWritersRefuseUnsafeFolders(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := benchrepositories.NewBenchRunRepository(store)
	taskRun := benchmodels.BenchTaskRun{SchemaVersion: benchmodels.CurrentBenchRunSchemaVersion, RunID: "run-1", TaskID: "task-a"}
	unsafeFolders := []string{"../escape", "out/runs/../escape", "/abs/task", "out/other/task", "out/runs/run-1/task/", ""}
	for _, folder := range unsafeFolders {
		if err := repository.SaveBenchTaskRunInFolder("out", folder, taskRun); err == nil {
			t.Errorf("expected SaveBenchTaskRunInFolder to refuse unsafe folder %q", folder)
		}
		if err := repository.SaveBenchPersonaInFolder("out", folder, benchRunnerPersona()); err == nil {
			t.Errorf("expected SaveBenchPersonaInFolder to refuse unsafe folder %q", folder)
		}
	}
	written, err := store.ListFiles("")
	if err != nil {
		t.Fatalf("could not list store: %v", err)
	}
	if len(written) != 0 {
		t.Errorf("expected nothing written for unsafe folders, got %v", written)
	}
}

// F11: task input_fixture content is loaded and copied into the child workspace.
func TestSlice9ReviewInputFixtureIsMaterializedIntoWorkspace(t *testing.T) {
	task := benchRunnerTask("fixture-task", benchmodels.BenchCategoryReporting)
	task.InputFixture = "inputs/sample.json"
	task.InputFixtureContent = []byte(`{"lead":"x"}`)
	fixture := newBenchRunnerFixture(t, task)
	options := benchRunnerOptions()

	_, err := fixture.service().RunBench(fixture.runContext, options)

	if err != nil {
		t.Fatalf("expected run to finish, got %v", err)
	}
	content, err := fixture.fileStore.ReadFile(benchRunnerRunFolder + "/fixture-task/workspace/inputs/sample.json")
	if err != nil || string(content) != `{"lead":"x"}` {
		t.Errorf("expected input fixture in workspace, got %q (%v)", content, err)
	}
}

// B1: A/B scores every combination row of a v2 multi-combination task run from saved run entries.
func TestSlice9ReviewABMultiCombinationTaskRunScoresAllRows(t *testing.T) {
	world := newBenchABTestWorld("news-email")
	world.scorecardService.rowsPerRun = 6
	stepRuns := []benchmodels.BenchTaskRun{}
	for _, framework := range []string{"typescript", "python", "n8n", "crewai", "langgraph", "agent-sdk"} {
		folder := "news-email--" + framework
		stepRuns = append(stepRuns, benchmodels.BenchTaskRun{
			TaskID: "news-email", CombinationID: folder, Framework: framework, TaskFolderName: folder,
			TaskFolder: ".forge-bench/runs/run/run/" + folder, Status: benchmodels.BenchTaskStatusCompleted,
		})
	}
	for _, label := range []string{benchABBaselineLabel, benchABCandidateLabel} {
		world.benchRunner.steps[benchABStepKey(label, "news-email")] = benchABArmStep{taskRuns: stepRuns}
	}
	request := benchABRequest()
	request.Filter = "news-email"

	result, err := world.runAB(request)

	if err != nil {
		t.Fatalf("expected a shipped A/B result, got %v", err)
	}
	if result.Verdict != benchmodels.ABVerdictShip {
		t.Fatalf("expected ship, got %q (%v)", result.Verdict, result.Reasons)
	}
	if result.Headline == nil || result.Headline.Baseline.TasksScored != 6 || result.Headline.Candidate.TasksScored != 6 {
		t.Errorf("expected both headlines over all 6 combination rows, got %+v", result.Headline)
	}
	if len(world.scorecardService.requests) != 2 {
		t.Fatalf("expected one ScoreRun per arm, got %d", len(world.scorecardService.requests))
	}
	for _, scoreRequest := range world.scorecardService.requests {
		if len(scoreRequest.TaskIDs) != 0 {
			t.Errorf("expected saved run entries, not explicit task ids, got %v", scoreRequest.TaskIDs)
		}
	}
	if len(result.Pairs) != 1 || result.Pairs[0].Baseline.Status != "completed" || result.Pairs[0].Candidate.Status != "completed" {
		t.Errorf("expected the multi-combination arm to complete, got %+v", result.Pairs)
	}
}

// Wave 08 regression helper stays compile-checked: recording files exist where tests expect them.
func TestSlice9ReviewRecordingsFolderIsPresent(t *testing.T) {
	if _, err := os.Stat(filepath.Join(slice9RecordingsFolder(t), "tasks", "recorded-task", "task.yaml")); err != nil {
		t.Fatalf("recordings folder missing task: %v", err)
	}
	_ = strings.TrimSpace
}
