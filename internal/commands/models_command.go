package commands

import (
	"sort"
	"strings"

	"harness_cli/internal/requests"
)

// modelsHost is the optional screen capability /models uses. The session screen implements it.
type modelsHost interface {
	ModelJobs() map[string]string
	SetModelJob(job string, model string) error
}

// modelJobNames is the closed list of models block jobs.
var modelJobNames = []string{"default", "design", "build", "review", "stronger"}

// newModelsCommand shows or sets the per-job models block in .forge/config.json (S07 step 6).
func newModelsCommand() Command {
	return Command{
		Name:      "/models",
		HelpLines: []string{"  /models [job] [id]  show or set a job model (default, design, build, review, stronger); a blank id resets to default"},
		Run:       runModelsCommand,
	}
}

func runModelsCommand(host Host, arguments string) Result {
	models, ok := host.(modelsHost)
	if !ok {
		host.PrintError("Models are not available in this session")
		return Result{}
	}
	fields := strings.Fields(arguments)
	if len(fields) == 0 {
		return showModelJobs(host, models)
	}
	if len(fields) > 2 {
		host.PrintError("Use /models [job] [model id]")
		return Result{}
	}
	return setModelJob(host, models, fields)
}

func showModelJobs(host Host, models modelsHost) Result {
	current := models.ModelJobs()
	lines := []string{"Models:"}
	for _, job := range modelJobNames {
		value := strings.TrimSpace(current[job])
		if value == "" {
			value = "(default)"
		}
		lines = append(lines, "  "+job+": "+value)
	}
	host.PrintNotice(strings.Join(lines, "\n"))
	return Result{}
}

func setModelJob(host Host, models modelsHost, fields []string) Result {
	job := strings.ToLower(fields[0])
	if !isModelJob(job) {
		host.PrintError("Model job must be one of: " + strings.Join(modelJobNames, ", "))
		return Result{}
	}
	model := ""
	if len(fields) == 2 {
		model = fields[1]
		if err := (requests.ChangeModelRequest{Model: model}).Validate(); err != nil {
			host.PrintError(err.Error())
			return Result{}
		}
	}
	if err := models.SetModelJob(job, model); err != nil {
		host.PrintError(err.Error())
		return Result{}
	}
	printModelJobChange(host, job, model)
	return Result{}
}

func isModelJob(job string) bool {
	for _, name := range modelJobNames {
		if name == job {
			return true
		}
	}
	return false
}

func printModelJobChange(host Host, job string, model string) {
	if model == "" {
		host.PrintNotice("Model job " + job + " reset to default")
		return
	}
	host.PrintNotice("Model job " + job + " set to " + model)
	printModelNotice(host, model)
}

// SortedModelJobs is a helper for deterministic display in tests and screens.
func SortedModelJobs(values map[string]string) []string {
	keys := []string{}
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
