package bench

import (
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// BenchUnknownCostAllowanceUSD is reserved per run whose real cost was unknown, so max-cost never treats it as free.
const BenchUnknownCostAllowanceUSD = 0.05

// BenchRunJob is one child run of a bench job: one task, framework, model and repetition.
type BenchRunJob struct {
	TaskIndex     int // index into the task list
	TaskID        string
	Framework     string
	Model         string
	Repetition    int    // 1-based; 0 for a legacy single job
	FolderName    string // slash path under the run folder
	CombinationID string // <task>--<framework> for a version 2 task; "" for a legacy job
}

// PlanBenchRunJobs expands tasks into one job per target framework, model and repetition, in task order.
func PlanBenchRunJobs(tasks []benchmodels.BenchTask, modelsText string, repetitions int) []BenchRunJob {
	normalizedModels := benchModelList(modelsText)
	if len(normalizedModels) == 0 {
		normalizedModels = []string{""}
	}
	normalizedRepetitions := repetitions
	if normalizedRepetitions < 1 {
		normalizedRepetitions = 1
	}
	jobs := []BenchRunJob{}
	for taskIndex := range tasks {
		task := tasks[taskIndex]
		frameworks := task.Targets
		if len(frameworks) == 0 {
			frameworks = []string{""}
		}
		for _, framework := range frameworks {
			for modelIndex, model := range normalizedModels {
				for repetition := 1; repetition <= normalizedRepetitions; repetition++ {
					jobs = append(jobs, planOneBenchRunJob(task, taskIndex, framework, model, modelIndex, len(normalizedModels), repetition, normalizedRepetitions))
				}
			}
		}
	}
	return jobs
}

// benchModelList splits a comma list of model ids into trimmed non-blank entries.
func benchModelList(modelsText string) []string {
	models := []string{}
	for _, term := range strings.Split(modelsText, ",") {
		trimmed := strings.TrimSpace(term)
		if trimmed != "" {
			models = append(models, trimmed)
		}
	}
	return models
}

// planOneBenchRunJob builds one job and its folder under the run folder.
func planOneBenchRunJob(task benchmodels.BenchTask, taskIndex int, framework string, model string, modelIndex int, modelCount int, repetition int, repetitionCount int) BenchRunJob {
	combinationID := ""
	if len(task.Targets) > 0 {
		combinationID = task.ID + "--" + framework
	}
	baseFolder := task.ID
	if combinationID != "" {
		baseFolder = combinationID
	}
	job := BenchRunJob{TaskIndex: taskIndex, TaskID: task.ID, Framework: framework, Model: model,
		Repetition: repetition, CombinationID: combinationID}
	if len(task.Targets) == 0 && modelCount == 1 && repetitionCount == 1 {
		job.Repetition = 0
		job.FolderName = task.ID
		return job
	}
	folderParts := []string{baseFolder}
	if modelCount > 1 {
		folderParts = append(folderParts, fmt.Sprintf("model-%d", modelIndex+1))
	}
	if repetitionCount > 1 {
		folderParts = append(folderParts, fmt.Sprintf("rep-%d", repetition))
	}
	job.FolderName = path.Join(folderParts...)
	return job
}

// BuildBenchTaskConfig builds the task's .forge/config.json: the new top-level framework and model plus the
// old preferences and answers copies that older Forge binaries read.
func BuildBenchTaskConfig(task benchmodels.BenchTask, job BenchRunJob) sharedmodels.ProjectConfig {
	config := sharedmodels.ProjectConfig{
		SchemaVersion: sharedmodels.CurrentProjectConfigSchemaVersion,
		Framework:     job.Framework,
		Model:         job.Model,
		Preferences:   map[string]string{},
		Answers:       []sharedmodels.ConfigAnswer{},
		Decisions:     []sharedmodels.ConfigDecision{},
	}
	if job.Framework != "" {
		config.Preferences["framework"] = job.Framework
		config.Answers = append(config.Answers, sharedmodels.ConfigAnswer{Slot: "framework", Values: []string{job.Framework}})
	}
	if job.Model != "" {
		config.Preferences["model"] = job.Model
	}
	answerSlots := make([]string, 0, len(task.Answers))
	for slot := range task.Answers {
		answerSlots = append(answerSlots, slot)
	}
	sort.Strings(answerSlots)
	for _, slot := range answerSlots {
		if slot == "framework" {
			continue
		}
		config.Answers = append(config.Answers, sharedmodels.ConfigAnswer{Slot: slot, Values: []string{task.Answers[slot]}})
	}
	return config
}

// benchCostFromStdout reads the cost of one child run from its final result line, or from model_call events.
// A run has one final result; earlier result lines and event costs are not added to it. Any model_call with
// unknown cost keeps the whole run marked unknown, even when the final result line names a cost.
func benchCostFromStdout(stdout []byte) (knownUSD float64, unknown bool) {
	resultFound := false
	resultUnknown := false
	eventKnown := 0.0
	eventUnknown := false
	for _, line := range splitBenchLines(stdout) {
		decoded, ok := decodeBenchStdoutLine(line)
		if !ok {
			continue
		}
		if decoded.Result != nil {
			resultFound = true
			knownUSD = decoded.Result.TotalCostUSD
			resultUnknown = decoded.Result.TotalUnknownCostTokens > 0 || decoded.Result.HasUnknownCost
			continue
		}
		if callCost, callUnknown, isModelCall := benchModelCallCost(decoded.Event); isModelCall {
			if callUnknown {
				eventUnknown = true
				continue
			}
			eventKnown += callCost
		}
	}
	if resultFound {
		return knownUSD, resultUnknown || eventUnknown
	}
	return eventKnown, eventUnknown
}

type benchStdoutLine struct {
	Kind   string            `json:"kind"`
	Result *types.ExecResult `json:"result"`
	Event  *types.Event      `json:"event"`
}

func decodeBenchStdoutLine(line []byte) (benchStdoutLine, bool) {
	var decoded benchStdoutLine
	if json.Unmarshal(line, &decoded) != nil {
		return benchStdoutLine{}, false
	}
	return decoded, true
}

func benchModelCallCost(event *types.Event) (float64, bool, bool) {
	if event == nil || event.Type != "model_call" {
		return 0, false, false
	}
	var call struct {
		CostUSD    *float64 `json:"cost_usd"`
		CostSource string   `json:"cost_source"`
	}
	if json.Unmarshal(event.Data, &call) != nil {
		return 0, false, false
	}
	if call.CostUSD == nil || call.CostSource == "unknown" {
		return 0, true, true
	}
	return *call.CostUSD, false, true
}

// splitBenchLines trims blank stdout lines so json.Unmarshal sees one object per line.
func splitBenchLines(stdout []byte) [][]byte {
	lines := [][]byte{}
	for _, rawLine := range strings.Split(string(stdout), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed != "" {
			lines = append(lines, []byte(trimmed))
		}
	}
	return lines
}
