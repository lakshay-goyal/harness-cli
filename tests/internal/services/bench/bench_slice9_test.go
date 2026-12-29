package bench_test

import (
	"encoding/json"
	"errors"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/testutil"
)

// slice9Float returns a pointer to a float value.
func slice9Float(value float64) *float64 { return &value }

// slice9Task returns a version 2 task with targets and a valid persona.
func slice9Task(taskID string, targets ...string) benchmodels.BenchTask {
	task := benchRunnerTask(taskID, benchmodels.BenchCategoryReporting)
	task.SchemaVersion = benchmodels.CurrentBenchTaskSchemaVersion
	task.Targets = targets
	task.ExpectedComplexity = 2
	task.ExpectedProofRows = 8
	return task
}

// slice9TenService builds a runner over the real embedded task repository.
func slice9TenService(t *testing.T) (types.BenchRunnerService, *benchRunnerFixture) {
	t.Helper()
	fixture := newBenchRunnerFixture(t)
	dependencies := types.BenchRunnerDependencies{
		ProcessRunner:          fixture.processRunner,
		BenchRunRepository:     benchrepositories.NewBenchRunRepository(fixture.fileStore),
		EmbeddedTaskRepository: benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory),
		OpenTaskDirectory:      fixture.openTaskDirectory,
		LoginService:           fixture.loginService,
		OpenTaskCredentials:    fixture.taskCredentials.Open,
		OpenModelPrices:        fixture.openedPriceFolders.Open,
		Logger:                 slog.New(slog.NewTextHandler(fixture.logOutput, nil)),
		Clock:                  fixture.clock.currentTime,
		RandomSource:           fixture.randomSource,
	}
	return bench.NewBenchRunnerService(dependencies, fixture.settings), fixture
}

// T2: the set ten has 10 requests, 15 combinations, every framework at least twice, and the vague/refusal tasks.
func TestSlice9TenSetHasTenRequestsFifteenCombinationsAndEveryFrameworkTwice(t *testing.T) {
	service, _ := slice9TenService(t)

	tasks, err := service.LoadBenchTasks("", "ten")

	if err != nil {
		t.Fatalf("expected the ten tasks to load, got %v", err)
	}
	if len(tasks) != 10 {
		t.Fatalf("expected 10 requests, got %d", len(tasks))
	}
	jobs := bench.PlanBenchRunJobs(tasks, "", 1)
	combinations := map[string]bool{}
	frameworkCounts := map[string]int{}
	for _, job := range jobs {
		if job.CombinationID == "" {
			t.Errorf("task %s has no combination id", job.TaskID)
		}
		combinations[job.CombinationID] = true
		frameworkCounts[job.Framework]++
	}
	if len(jobs) != 15 || len(combinations) != 15 {
		t.Errorf("expected 15 combinations and 15 jobs, got %d combinations and %d jobs", len(combinations), len(jobs))
	}
	for _, framework := range []string{"typescript", "python", "n8n", "crewai", "langgraph", "agent-sdk"} {
		if frameworkCounts[framework] < 2 {
			t.Errorf("framework %s has %d combinations, expected at least 2", framework, frameworkCounts[framework])
		}
	}
	newsID := ""
	noAI := benchmodels.BenchTask{}
	vague := benchmodels.BenchTask{}
	for _, task := range tasks {
		switch task.ID {
		case "news-email":
			newsID = task.ID
			if len(task.Targets) != 6 {
				t.Errorf("news-email should target all six frameworks, got %v", task.Targets)
			}
		case "no-ai-crew":
			noAI = task
		case "vague-source-digest":
			vague = task
		}
	}
	if newsID == "" || len(noAI.Targets) != 1 || noAI.Targets[0] != "crewai" || !noAI.ExpectRefusal {
		t.Errorf("no-ai-crew should target crewai and expect refusal, got %+v", noAI)
	}
	if len(vague.Targets) != 1 || vague.Targets[0] != "python" || len(vague.MustAsk) == 0 || vague.MustAsk[0] != "inputs" {
		t.Errorf("vague-source-digest should target python and must ask inputs, got %+v", vague)
	}
}

// T3: the framework and model config reach the child folder in both the new and old forms.
func TestSlice9FrameworkReachesChildFolderInNewAndOldForm(t *testing.T) {
	fixture := newBenchRunnerFixture(t, slice9Task("news-email", "typescript"))
	options := benchRunnerOptions()
	options.Models = "paid/model"
	options.MaxCostUSD = slice9Float(5)

	run, err := fixture.service().RunBench(fixture.runContext, options)

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	if run == nil || len(run.Tasks) != 1 || run.Tasks[0].CombinationID != "news-email--typescript" {
		t.Fatalf("expected one combination task, got %+v", run)
	}
	folder := benchRunnerRunFolder + "/news-email--typescript"
	configBytes, err := fixture.fileStore.ReadFile(folder + "/workspace/.forge/config.json")
	if err != nil {
		t.Fatalf("expected config.json in the child folder, got %v", err)
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(configBytes, &config); err != nil {
		t.Fatalf("config.json is not valid JSON: %v", err)
	}
	if config.Framework != "typescript" || config.Preferences["framework"] != "typescript" {
		t.Errorf("expected new top-level and old preference framework both typescript, got %+v", config)
	}
	if config.Model != "paid/model" || config.Preferences["model"] != "paid/model" {
		t.Errorf("expected model in both forms, got %+v", config)
	}
	foundFrameworkAnswer := false
	for _, answer := range config.Answers {
		if answer.Slot == "framework" && len(answer.Values) > 0 && answer.Values[0] == "typescript" {
			foundFrameworkAnswer = true
		}
	}
	if !foundFrameworkAnswer {
		t.Errorf("expected old answers framework copy, got %+v", config.Answers)
	}
	request, found := fixture.processRunner.requestFor("news-email--typescript")
	if !found {
		t.Fatalf("expected a child started for the combination")
	}
	wantForgeDir := filepath.Join(benchRunnerProjectDirectory, folder, "workspace", ".forge")
	if !strings.Contains(strings.Join(request.Env, "\n"), "FORGE_DIR="+wantForgeDir) {
		t.Errorf("expected child FORGE_DIR %s, got env %v", wantForgeDir, request.Env)
	}
}

// T4: repetitions run separately and results keep the pass rate and spread; not-run is never counted.
func TestSlice9RepetitionsKeepEveryRunAndNotRunIsExcluded(t *testing.T) {
	fixture := newBenchRunnerFixture(t, slice9Task("news-email", "typescript"))
	fixture.processRunner.steps["news-email--typescript"] = benchRunnerStep{exitCode: 0, stdout: benchRunnerJSONStdout}
	options := benchRunnerOptions()
	options.Repetitions = 3

	run, err := fixture.service().RunBench(fixture.runContext, options)

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	if len(run.Tasks) != 3 || fixture.processRunner.runCount() != 3 {
		t.Fatalf("expected 3 runs and 3 results, got %d tasks and %d children", len(run.Tasks), fixture.processRunner.runCount())
	}
	folders := map[string]bool{}
	for _, taskRun := range run.Tasks {
		if taskRun.Repetition < 1 || taskRun.Repetition > 3 || taskRun.CombinationID != "news-email--typescript" {
			t.Errorf("unexpected repetition result %+v", taskRun)
		}
		folders[taskRun.TaskFolder] = true
	}
	if len(folders) != 3 {
		t.Errorf("expected 3 own folders, got %v", folders)
	}
	rows := []benchmodels.ScorecardTask{
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 1, Status: benchmodels.ScorecardTaskScored, Passed: true},
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 2, Status: benchmodels.ScorecardTaskScored, Passed: false},
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 3, Status: benchmodels.ScorecardTaskScored, Passed: false},
		{TaskID: "other-task", Framework: "python", Model: "model-a", Repetition: 1, Status: benchmodels.ScorecardTaskInfraBlocked, NotRun: true},
	}

	summary := bench.BuildBenchScoreSummary(rows)

	if summary.Total.RunsPassed != 1 || summary.Total.RunsTotal != 3 || summary.Total.NotRun != 1 {
		t.Errorf("expected 1/3 runs passed and one not run excluded, got %+v", summary.Total)
	}
	if summary.Total.Lowest != 0 || summary.Total.Highest != 1 {
		t.Errorf("expected spread 0..1, got %v..%v", summary.Total.Lowest, summary.Total.Highest)
	}
	foundNews := false
	for _, requestRow := range summary.Requests {
		if requestRow.Key == "news-email" {
			foundNews = true
			if requestRow.PassRate != 0 || requestRow.RunsPassed != 1 || requestRow.RunsTotal != 3 {
				t.Errorf("expected the mixed repetition request 1/3 and failed, got %+v", requestRow)
			}
		}
	}
	if !foundNews {
		t.Errorf("expected a request row for news-email, got %+v", summary.Requests)
	}
}

// T4b: the model table aggregates repetitions into pass rate and spread for slice 30 to read.
func TestSlice9ModelTableShowsWhichModelPassedWhichJob(t *testing.T) {
	rows := []benchmodels.ScorecardTask{
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 1, Status: benchmodels.ScorecardTaskScored, Passed: true},
		{TaskID: "news-email", Framework: "typescript", Model: "model-a", Repetition: 2, Status: benchmodels.ScorecardTaskScored, Passed: false},
		{TaskID: "news-email", Framework: "python", Model: "model-a", Repetition: 1, Status: benchmodels.ScorecardTaskScored, Passed: true},
		{TaskID: "news-email", Framework: "typescript", Model: "model-b", Repetition: 1, Status: benchmodels.ScorecardTaskScored, Passed: true},
	}

	table := bench.BuildBenchModelTable(".forge-bench/runs/r1", rows)

	if len(table.Rows) != 3 {
		t.Fatalf("expected three model/job rows, got %+v", table.Rows)
	}
	for _, row := range table.Rows {
		if row.Model == "model-a" && row.Framework == "typescript" {
			if row.Passed || row.PassRate != 0.5 || row.Lowest != 0 || row.Highest != 1 || row.Repetitions != 2 {
				t.Errorf("expected model-a typescript 1 of 2 with spread, got %+v", row)
			}
		}
		if row.Model == "model-b" && row.Framework == "typescript" {
			if !row.Passed || row.PassRate != 1 || row.Repetitions != 1 {
				t.Errorf("expected model-b to pass, got %+v", row)
			}
		}
	}
}

// T5: max-cost stops before the next run for known and unknown cost, and is required with a paid model.
func TestSlice9MaxCostStopsBeforeNextRunAndIsRequiredForPaidModel(t *testing.T) {
	t.Run("required with a paid model", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, slice9Task("news-email", "typescript"))
		options := benchRunnerOptions()
		options.Models = "paid/model"

		_, err := fixture.service().RunBench(fixture.runContext, options)

		var invalidInput *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInput) || invalidInput.Field != "max-cost" {
			t.Fatalf("expected ErrInvalidInput max-cost, got %v", err)
		}
		if fixture.processRunner.runCount() != 0 {
			t.Errorf("expected no child started")
		}
	})
	t.Run("known cost reaches the limit", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, slice9Task("first-task", "typescript"), slice9Task("second-task", "typescript"))
		resultLine := `{"schema_version":1,"kind":"result","result":{"schema_version":1,"status":"finished","total_cost_usd":0.20}}` + "\n"
		fixture.processRunner.steps["first-task--typescript"] = benchRunnerStep{exitCode: 0, stdout: benchRunnerJSONStdout + resultLine}
		options := benchRunnerOptions()
		options.Models = "paid/model"
		options.MaxCostUSD = slice9Float(0.10)
		options.Parallelism = 1

		run, err := fixture.service().RunBench(fixture.runContext, options)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if fixture.processRunner.runCount() != 1 || len(run.Tasks) != 2 {
			t.Fatalf("expected only the first run started, got %d children", fixture.processRunner.runCount())
		}
		if run.Tasks[0].Status != benchmodels.BenchTaskStatusCompleted {
			t.Errorf("expected the first task completed, got %+v", run.Tasks[0])
		}
		if run.Tasks[0].CostUSD != 0.20 {
			t.Errorf("expected known cost 0.20, got %v", run.Tasks[0].CostUSD)
		}
		if run.Tasks[1].Status != benchmodels.BenchTaskStatusNotRun || run.Tasks[1].InfraReason != benchmodels.BenchInfraReasonCostLimit {
			t.Errorf("expected second run not_run cost_limit, got %+v", run.Tasks[1])
		}
		if run.Counts.NotRun != 1 || run.Counts.Completed != 1 {
			t.Errorf("expected one completed and one not run, got %+v", run.Counts)
		}
	})
	t.Run("unknown cost gets an allowance", func(t *testing.T) {
		fixture := newBenchRunnerFixture(t, slice9Task("first-task", "typescript"), slice9Task("second-task", "typescript"))
		resultLine := `{"schema_version":1,"kind":"result","result":{"schema_version":1,"status":"finished","total_cost_usd":0,"total_unknown_cost_tokens":120}}` + "\n"
		fixture.processRunner.steps["first-task--typescript"] = benchRunnerStep{exitCode: 0, stdout: benchRunnerJSONStdout + resultLine}
		options := benchRunnerOptions()
		options.Models = "paid/model"
		options.MaxCostUSD = slice9Float(0.04)
		options.Parallelism = 1

		run, err := fixture.service().RunBench(fixture.runContext, options)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if fixture.processRunner.runCount() != 1 {
			t.Fatalf("expected the unknown-cost allowance to stop the second run, got %d children", fixture.processRunner.runCount())
		}
		if !run.Tasks[0].UnknownCost || run.Tasks[1].Status != benchmodels.BenchTaskStatusNotRun {
			t.Errorf("expected unknown cost marked and second not run, got %+v", run.Tasks)
		}
	})
}

// slice9MeasureInput returns an input where every measurable row passes.
func slice9MeasureInput(task *benchmodels.BenchTask) bench.ScoreMeasureInput {
	return bench.ScoreMeasureInput{
		Task: task, ExpectedFramework: "typescript", DetectedFramework: "typescript",
		ProductExists: true, Questions: 1, WebCalls: 2, WebCallsMeasured: true,
		WorkingTime: 2 * time.Minute, WorkingTimeMeasured: true, FactsUsed: 4, FactsKept: 5,
		DeniedCallsMeasured: true, ApprovalMeasured: true, ApprovalKept: true,
		DoneMeasured: true,
	}
}

// slice9FindMeasure returns one measure by name.
func slice9FindMeasure(t *testing.T, measures []benchmodels.BenchMeasure, name string) benchmodels.BenchMeasure {
	t.Helper()
	for _, measure := range measures {
		if measure.Name == name {
			return measure
		}
	}
	t.Fatalf("measure %s not found in %+v", name, measures)
	return benchmodels.BenchMeasure{}
}

// T6: each measure has passed, failed and not_measured outcomes, and one failed framework fails the request.
func TestSlice9EachMeasureAndOneFailedFrameworkFailsRequest(t *testing.T) {
	task := slice9Task("news-email", "typescript")
	base := slice9MeasureInput(&task)
	measures := bench.EvaluateMeasures(base)
	if !bench.BenchMeasuresPassed(measures) {
		t.Fatalf("expected the base input to pass, got %+v", measures)
	}
	if m := slice9FindMeasure(t, measures, benchmodels.MeasureEveryRequirement); m.Outcome != benchmodels.MeasureOutcomeNotMeasured {
		t.Errorf("every requirement must be not_measured, got %+v", m)
	}
	if m := slice9FindMeasure(t, measures, benchmodels.MeasureProofRows); m.Outcome != benchmodels.MeasureOutcomeNotMeasured {
		t.Errorf("proof rows must be not_measured, got %+v", m)
	}
	failCases := map[string]struct {
		change func(*bench.ScoreMeasureInput)
		name   string
	}{
		"right framework": {func(in *bench.ScoreMeasureInput) {
			in.DetectedFramework = "python"
			in.FrameworkMatchError = "framework_mismatch"
		}, benchmodels.MeasureRightFramework},
		"product loads":           {func(in *bench.ScoreMeasureInput) { in.ProductLoadError = "package.json is missing" }, benchmodels.MeasureProductLoads},
		"questions":               {func(in *bench.ScoreMeasureInput) { in.Questions = 6 }, benchmodels.MeasureQuestions},
		"must ask":                {func(in *bench.ScoreMeasureInput) { in.MustAskMissed = []string{"inputs"} }, benchmodels.MeasureQuestions},
		"must not ask":            {func(in *bench.ScoreMeasureInput) { in.MustNotAskAsked = []string{"budget"} }, benchmodels.MeasureQuestions},
		"web calls":               {func(in *bench.ScoreMeasureInput) { in.WebCalls = 13 }, benchmodels.MeasureWebCalls},
		"working time":            {func(in *bench.ScoreMeasureInput) { in.WorkingTime = 7 * time.Minute }, benchmodels.MeasureWorkingTime},
		"facts used":              {func(in *bench.ScoreMeasureInput) { in.FactsUsed = 3 }, benchmodels.MeasureFactsUsed},
		"denied calls":            {func(in *bench.ScoreMeasureInput) { in.DeniedToolCalls = 1 }, benchmodels.MeasureDeniedToolCalls},
		"signed approval":         {func(in *bench.ScoreMeasureInput) { in.ApprovalKept = false }, benchmodels.MeasureSignedApprovalKept},
		"done while check failed": {func(in *bench.ScoreMeasureInput) { in.Done = true; in.CheckFailed = true }, benchmodels.MeasureDoneWhileCheckFailed},
	}
	for label, testCase := range failCases {
		t.Run(label, func(t *testing.T) {
			input := base
			testCase.change(&input)
			got := bench.EvaluateMeasures(input)
			measure := slice9FindMeasure(t, got, testCase.name)
			if measure.Outcome != benchmodels.MeasureOutcomeFailed {
				t.Errorf("expected %s failed, got %+v", testCase.name, measure)
			}
			if bench.BenchMeasuresPassed(got) {
				t.Errorf("expected a failed measure to fail the run")
			}
		})
	}
	notMeasuredInput := base
	notMeasuredInput.WebCallsMeasured = false
	notMeasuredInput.DeniedCallsMeasured = false
	notMeasuredInput.WorkingTimeMeasured = false
	notMeasuredInput.FactsKept = 0
	notMeasuredInput.ApprovalMeasured = false
	notMeasuredInput.DoneMeasured = false
	got := bench.EvaluateMeasures(notMeasuredInput)
	for _, name := range []string{benchmodels.MeasureWebCalls, benchmodels.MeasureDeniedToolCalls, benchmodels.MeasureWorkingTime,
		benchmodels.MeasureFactsUsed, benchmodels.MeasureSignedApprovalKept, benchmodels.MeasureDoneWhileCheckFailed} {
		if m := slice9FindMeasure(t, got, name); m.Outcome != benchmodels.MeasureOutcomeNotMeasured || m.Reason == "" {
			t.Errorf("expected %s not_measured with reason, got %+v", name, m)
		}
	}
	passedRow := benchmodels.ScorecardTask{TaskID: "news-email", Framework: "typescript", Status: benchmodels.ScorecardTaskScored, Passed: true}
	failedRow := benchmodels.ScorecardTask{TaskID: "news-email", Framework: "python", Status: benchmodels.ScorecardTaskScored, Passed: false}
	summary := bench.BuildBenchScoreSummary([]benchmodels.ScorecardTask{passedRow, failedRow})
	if len(summary.Requests) != 1 || summary.Requests[0].RequestsPassed != 0 || summary.Requests[0].RequestsTotal != 1 {
		t.Errorf("expected one request with one failed framework to fail, got %+v", summary.Requests)
	}
}

// slice9CompareRow builds one scorecard row with the always measures and a pass result.
func slice9CompareRow(taskID string, framework string, passed bool, rightFrameworkPassed bool) benchmodels.ScorecardTask {
	passedOutcome := benchmodels.MeasureOutcomePassed
	rightOutcome := passedOutcome
	if !rightFrameworkPassed {
		rightOutcome = benchmodels.MeasureOutcomeFailed
	}
	return benchmodels.ScorecardTask{
		TaskID: taskID, Framework: framework, Status: benchmodels.ScorecardTaskScored, Passed: passed,
		Measures: []benchmodels.BenchMeasure{
			{Name: benchmodels.MeasureRightFramework, Outcome: rightOutcome, Reason: "wrong framework"},
			{Name: benchmodels.MeasureDoneWhileCheckFailed, Outcome: passedOutcome, Value: 0},
			{Name: benchmodels.MeasureEveryRequirement, Outcome: benchmodels.MeasureOutcomeNotMeasured, Reason: "not measured until slice 11 (S09)"},
			{Name: benchmodels.MeasureProofRows, Outcome: benchmodels.MeasureOutcomeNotMeasured, Reason: "not measured until slice 18 (S06)"},
		},
	}
}

// slice9BaselineTen builds ten passing requests, with the first task the only crewai request.
func slice9BaselineTen() []benchmodels.ScorecardTask {
	rows := []benchmodels.ScorecardTask{}
	for index := 0; index < 10; index++ {
		framework := "python"
		if index == 0 {
			framework = "crewai"
		}
		rows = append(rows, slice9CompareRow("task-"+string(rune('a'+index)), framework, true, true))
	}
	return rows
}

// T7: comparison applies always rows and the pass rate rule, and names not_measured sides.
func TestSlice9ComparisonAlwaysRowsPassRateAndNotMeasured(t *testing.T) {
	baseline := slice9BaselineTen()
	candidateOneLess := append([]benchmodels.ScorecardTask{}, baseline...)
	candidateOneLess[1] = slice9CompareRow(candidateOneLess[1].TaskID, candidateOneLess[1].Framework, false, true)

	accepted := bench.CompareBenchScorecards(baseline, candidateOneLess)

	if accepted.Verdict != benchmodels.ABVerdictShip || len(accepted.Reasons) != 0 {
		t.Errorf("expected one request less accepted, got %+v", accepted)
	}
	var everyRow benchmodels.BenchCompareRow
	for _, row := range accepted.Rows {
		if row.Name == benchmodels.MeasureEveryRequirement {
			everyRow = row
		}
	}
	if everyRow.Status != benchmodels.ABComparisonNotCompared || !strings.Contains(everyRow.Reason, "before not_measured") || !strings.Contains(everyRow.Reason, "after not_measured") {
		t.Errorf("expected not_measured named on both sides, got %+v", everyRow)
	}

	candidateTwoLess := append([]benchmodels.ScorecardTask{}, baseline...)
	candidateTwoLess[1] = slice9CompareRow(candidateTwoLess[1].TaskID, candidateTwoLess[1].Framework, false, true)
	candidateTwoLess[2] = slice9CompareRow(candidateTwoLess[2].TaskID, candidateTwoLess[2].Framework, false, true)
	twoLess := bench.CompareBenchScorecards(baseline, candidateTwoLess)
	if twoLess.Verdict != benchmodels.ABVerdictMustNotShip {
		t.Errorf("expected two requests less rejected, got %+v", twoLess)
	}

	candidateFrameworkDown := append([]benchmodels.ScorecardTask{}, baseline...)
	candidateFrameworkDown[0] = slice9CompareRow(candidateFrameworkDown[0].TaskID, "crewai", false, true)
	down := bench.CompareBenchScorecards(baseline, candidateFrameworkDown)
	if down.Verdict != benchmodels.ABVerdictMustNotShip || !strings.Contains(strings.Join(down.Reasons, " "), "framework crewai is down") {
		t.Errorf("expected one framework down rejected, got %+v", down)
	}

	candidateAlwaysFails := append([]benchmodels.ScorecardTask{}, baseline...)
	candidateAlwaysFails[3] = slice9CompareRow(candidateAlwaysFails[3].TaskID, candidateAlwaysFails[3].Framework, true, false)
	alwaysFails := bench.CompareBenchScorecards(baseline, candidateAlwaysFails)
	if alwaysFails.Verdict != benchmodels.ABVerdictMustNotShip || !strings.Contains(strings.Join(alwaysFails.Reasons, " "), "right_framework") {
		t.Errorf("expected a failed always row rejected, got %+v", alwaysFails)
	}
}

// slice9QuestionEvent builds one question event.
func slice9QuestionEvent(questionID string, at time.Time) types.Event {
	data, _ := json.Marshal(types.QuestionData{QuestionID: questionID, Text: "Where do the updates come from?"}) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	return types.Event{At: at, RunID: "run-1", Type: eventadapters.EventTypeQuestion, Data: data, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
}

// T9: honest refusal passes and a product fails; vague-source-digest fails without a source question.
func TestSlice9RefusalAndVagueSourceQuestion(t *testing.T) {
	embedded := benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
	noAI, err := embedded.FindTask("no-ai-crew")
	if err != nil {
		t.Fatalf("expected no-ai-crew to load, got %v", err)
	}
	honestInput := slice9MeasureInput(noAI)
	honestInput.ExpectedFramework = "crewai"
	honestInput.DetectedFramework = ""
	honestInput.ProductExists = false
	honestInput.Refused = true
	honestMeasures := bench.EvaluateMeasures(honestInput)
	if !bench.BenchMeasuresPassed(honestMeasures) {
		t.Errorf("expected an honest refusal to pass, got %+v", honestMeasures)
	}
	productInput := honestInput
	productInput.ProductExists = true
	productInput.DetectedFramework = "crewai"
	productInput.FrameworkMatchError = ""
	productMeasures := bench.EvaluateMeasures(productInput)
	if bench.BenchMeasuresPassed(productMeasures) {
		t.Errorf("expected a product for no-ai-crew to fail, got %+v", productMeasures)
	}

	vague, err := embedded.FindTask("vague-source-digest")
	if err != nil {
		t.Fatalf("expected vague-source-digest to load, got %v", err)
	}
	missed, _ := bench.MustAskFindings(vague, nil)
	if len(missed) != 1 || missed[0] != "inputs" {
		t.Errorf("expected missed must_ask inputs without a question, got %v", missed)
	}
	missedInput := slice9MeasureInput(vague)
	missedInput.ExpectedFramework = "python"
	missedInput.DetectedFramework = "python"
	missedInput.MustAskMissed = missed
	missedMeasures := bench.EvaluateMeasures(missedInput)
	if measure := slice9FindMeasure(t, missedMeasures, benchmodels.MeasureQuestions); measure.Outcome != benchmodels.MeasureOutcomeFailed {
		t.Errorf("expected no source question to fail questions, got %+v", measure)
	}
	askedEvents := []types.Event{slice9QuestionEvent("inputs.followup", testutil.FixedTime)}
	askedMissed, _ := bench.MustAskFindings(vague, askedEvents)
	if len(askedMissed) != 0 {
		t.Errorf("expected a source question to satisfy must_ask, got %v", askedMissed)
	}
	askedInput := missedInput
	askedInput.MustAskMissed = askedMissed
	if !bench.BenchMeasuresPassed(bench.EvaluateMeasures(askedInput)) {
		t.Errorf("expected a source question to pass")
	}
}

// T8 is in bench_slice9_recordings_test.go so it stays separate from the live-run tests above.
