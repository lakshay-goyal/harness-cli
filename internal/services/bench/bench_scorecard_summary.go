package bench

import (
	"sort"

	"harness_cli/internal/models/benchmodels"
)

// BuildBenchScoreSummary builds the pass results per request, framework, model and in total.
func BuildBenchScoreSummary(tasks []benchmodels.ScorecardTask) benchmodels.BenchScoreSummary {
	summary := benchmodels.BenchScoreSummary{
		Total:      buildBenchScoreRow("total", tasks),
		Requests:   buildBenchScoreGroups(tasks, func(task benchmodels.ScorecardTask) string { return task.TaskID }),
		Frameworks: buildBenchScoreGroups(tasks, func(task benchmodels.ScorecardTask) string { return task.Framework }),
		Models:     buildBenchScoreGroups(tasks, func(task benchmodels.ScorecardTask) string { return task.Model }),
	}
	return summary
}

// buildBenchScoreGroups groups rows by a key extractor and returns one row per key in byte order.
func buildBenchScoreGroups(tasks []benchmodels.ScorecardTask, keyOf func(benchmodels.ScorecardTask) string) []benchmodels.BenchScoreRow {
	byKey := map[string][]benchmodels.ScorecardTask{}
	for _, task := range tasks {
		key := keyOf(task)
		if key == "" {
			continue
		}
		byKey[key] = append(byKey[key], task)
	}
	keys := []string{}
	for key := range byKey {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	rows := []benchmodels.BenchScoreRow{}
	for _, key := range keys {
		rows = append(rows, buildBenchScoreRow(key, byKey[key]))
	}
	return rows
}

// buildBenchScoreRow evaluates one group, keeping a request passed only when every combination passed.
func buildBenchScoreRow(key string, tasks []benchmodels.ScorecardTask) benchmodels.BenchScoreRow {
	row := benchmodels.BenchScoreRow{Key: key}
	byRequest, requestOrder := groupScorecardTasksByRequest(tasks)
	repetitionPassed := map[int]int{}
	repetitionTotal := map[int]int{}
	for _, taskID := range requestOrder {
		requestRows := byRequest[taskID]
		addRequestOutcomeToRow(&row, evaluateBenchRequest(requestRows))
		addRepetitionCounts(requestRows, repetitionPassed, repetitionTotal)
	}
	row.PassRate = benchRate(row.RequestsPassed, row.RequestsTotal)
	row.RunsPassRate = benchRate(row.RunsPassed, row.RunsTotal)
	row.Lowest, row.Highest = benchRepetitionSpread(repetitionPassed, repetitionTotal)
	return row
}

func groupScorecardTasksByRequest(tasks []benchmodels.ScorecardTask) (map[string][]benchmodels.ScorecardTask, []string) {
	byRequest := map[string][]benchmodels.ScorecardTask{}
	requestOrder := []string{}
	for _, task := range tasks {
		if _, seen := byRequest[task.TaskID]; !seen {
			requestOrder = append(requestOrder, task.TaskID)
		}
		byRequest[task.TaskID] = append(byRequest[task.TaskID], task)
	}
	return byRequest, requestOrder
}

func addRequestOutcomeToRow(row *benchmodels.BenchScoreRow, outcome benchRequestOutcome) {
	row.NotRun += outcome.notRun
	row.RunsPassed += outcome.runsPassed
	row.RunsTotal += outcome.runsTotal
	if outcome.notRun > 0 {
		row.RequestsNotRun++
		return
	}
	if !outcome.scored {
		return
	}
	row.RequestsTotal++
	if outcome.passed {
		row.RequestsPassed++
	}
}

func addRepetitionCounts(requestRows []benchmodels.ScorecardTask, passed map[int]int, total map[int]int) {
	for _, task := range requestRows {
		if task.Status != benchmodels.ScorecardTaskScored || task.NotRun {
			continue
		}
		repetition := task.Repetition
		if repetition < 1 {
			repetition = 1
		}
		total[repetition]++
		if task.Passed {
			passed[repetition]++
		}
	}
}

// benchRequestOutcome is one request's result over all its combinations.
type benchRequestOutcome struct {
	scored     bool
	passed     bool
	notRun     int
	runsPassed int
	runsTotal  int
}

// evaluateBenchRequest applies "a request passes only when all its combinations pass" and excludes not_run rows.
func evaluateBenchRequest(rows []benchmodels.ScorecardTask) benchRequestOutcome {
	outcome := benchRequestOutcome{}
	failed := false
	hasScored := false
	for _, task := range rows {
		if task.Status != benchmodels.ScorecardTaskScored || task.NotRun {
			outcome.notRun++
			continue
		}
		hasScored = true
		outcome.runsTotal++
		if task.Passed {
			outcome.runsPassed++
		} else {
			failed = true
		}
	}
	outcome.scored = hasScored
	outcome.passed = hasScored && !failed && outcome.notRun == 0
	return outcome
}

// benchRate returns numerator/denominator, or 0 for an empty denominator.
func benchRate(numerator int, denominator int) float64 {
	if denominator == 0 {
		return 0
	}
	return float64(numerator) / float64(denominator)
}

// benchRepetitionSpread returns the lowest and highest pass rate over the repetition buckets.
func benchRepetitionSpread(passed map[int]int, total map[int]int) (float64, float64) {
	if len(total) == 0 {
		return 0, 0
	}
	first := true
	lowest, highest := 0.0, 0.0
	for repetition, repetitionTotal := range total {
		rate := benchRate(passed[repetition], repetitionTotal)
		if first || rate < lowest {
			lowest = rate
		}
		if first || rate > highest {
			highest = rate
		}
		first = false
	}
	return lowest, highest
}

// BuildBenchModelTable builds the saved model table from scored task rows with a model name.
func BuildBenchModelTable(runDirectory string, tasks []benchmodels.ScorecardTask) benchmodels.BenchModelTable {
	table := benchmodels.BenchModelTable{SchemaVersion: 1, RunDirectory: runDirectory, Rows: []benchmodels.BenchModelTableRow{}}
	models := []string{}
	seenModel := map[string]bool{}
	for _, task := range tasks {
		if task.Model == "" || task.Status != benchmodels.ScorecardTaskScored || task.NotRun {
			continue
		}
		if !seenModel[task.Model] {
			seenModel[task.Model] = true
			models = append(models, task.Model)
		}
	}
	sort.Strings(models)
	for _, model := range models {
		table.Rows = append(table.Rows, benchModelTableRowsForModel(model, tasks)...)
	}
	sort.SliceStable(table.Rows, func(first int, second int) bool {
		if table.Rows[first].Model != table.Rows[second].Model {
			return table.Rows[first].Model < table.Rows[second].Model
		}
		if table.Rows[first].TaskID != table.Rows[second].TaskID {
			return table.Rows[first].TaskID < table.Rows[second].TaskID
		}
		return table.Rows[first].Framework < table.Rows[second].Framework
	})
	return table
}

// benchModelTableRowsForModel builds one row per task and framework the model ran.
func benchModelTableRowsForModel(model string, tasks []benchmodels.ScorecardTask) []benchmodels.BenchModelTableRow {
	groups := map[string][]benchmodels.ScorecardTask{}
	order := []string{}
	for _, task := range tasks {
		if task.Model != model {
			continue
		}
		key := task.TaskID + "\x00" + task.Framework
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], task)
	}
	sort.Strings(order)
	rows := []benchmodels.BenchModelTableRow{}
	for _, key := range order {
		row := benchModelTableRowOfGroup(model, groups[key])
		if row.Repetitions == 0 {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

// benchModelTableRowOfGroup aggregates repetitions of one model on one job.
func benchModelTableRowOfGroup(model string, group []benchmodels.ScorecardTask) benchmodels.BenchModelTableRow {
	row := benchmodels.BenchModelTableRow{Model: model}
	if len(group) == 0 {
		return row
	}
	row.TaskID = group[0].TaskID
	row.Framework = group[0].Framework
	scored := 0
	passed := 0
	allPassed := true
	repetitionPassed := map[int]int{}
	repetitionTotal := map[int]int{}
	for _, task := range group {
		if task.Status != benchmodels.ScorecardTaskScored || task.NotRun {
			row.NotRun++
			continue
		}
		scored++
		repetition := task.Repetition
		if repetition < 1 {
			repetition = 1
		}
		repetitionTotal[repetition]++
		if task.Passed {
			passed++
			repetitionPassed[repetition]++
		} else {
			allPassed = false
		}
	}
	row.Passed = scored > 0 && allPassed && passed == scored
	row.PassRate = benchRate(passed, scored)
	row.Lowest, row.Highest = benchRepetitionSpread(repetitionPassed, repetitionTotal)
	row.Repetitions = scored
	return row
}
