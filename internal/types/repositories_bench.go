package types

import (
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// ProjectEvidenceRepository reads what another Forge project knows: its claims and its forge.lock.
type ProjectEvidenceRepository interface {
	// FindProjectEvidence reads <forgeDirectory>/state.json (existence only), research/claims.jsonl
	// and <projectDirectory>/forge.lock. It returns (nil, nil) when state.json does not exist.
	FindProjectEvidence(projectDirectory string, forgeDirectory string) (*benchmodels.ProjectEvidence, error)
}

// ABResultRepository saves A/B results beside S67's bench runs. Raw errors only.
type ABResultRepository interface {
	// SaveABResult writes <outputDirectory>/ab/<run-id>/ab_result.json as indented JSON ending in a newline, atomically.
	SaveABResult(outputDirectory string, result *benchmodels.ABResult) error
}

// ProposalRepository saves and loads recipe proposals and approved recipe files.
type ProposalRepository interface {
	// ListRecipeProposals returns the files directly in proposals/recipes/<recipe id>/, by target version.
	ListRecipeProposals(recipeID string) ([]benchmodels.RecipeProposal, error)
	// SaveRecipeProposal writes one proposal file atomically: front matter plus a rendered body.
	SaveRecipeProposal(proposal *benchmodels.RecipeProposal) error
	// SaveApprovedRecipe writes proposals/recipes/<proposal id>/RECIPE.md atomically.
	SaveApprovedRecipe(proposalID string, recipe *intakemodels.Recipe) error
	// ProposalLocation is the absolute path of the proposal .md file.
	ProposalLocation(proposalID string) string
	// ApprovedRecipeLocation is the absolute path of the approved RECIPE.md file.
	ApprovedRecipeLocation(proposalID string) string
}

// BenchContributionRepository writes the draft files of one contribution. Load and save only, no logging.
type BenchContributionRepository interface {
	// ContributionRecordExists reports whether contribution.json of the draft is on disk.
	ContributionRecordExists(taskID string) (bool, error)
	// SaveTaskFile writes task.yaml (yaml.v3, indent 2) with one atomic write.
	SaveTaskFile(task *benchmodels.BenchTask) error
	// SavePersonaFile writes persona.yaml with one atomic write.
	SavePersonaFile(taskID string, persona *sharedmodels.Persona) error
	// SaveContributionRecord writes contribution.json as indented JSON with a trailing newline.
	SaveContributionRecord(record *benchmodels.BenchContribution) error
	// DeleteDraftFiles removes the three YAML files and the record; it tries all and returns the first error.
	DeleteDraftFiles(taskID string) error
	// ContributionFolder is the store root joined with the draft folder, for messages.
	ContributionFolder(taskID string) string
}

// BenchRunRepository loads and saves bench run files. Raw errors only.
type BenchRunRepository interface {
	// BenchRunExists reports whether run.json of the run is saved.
	BenchRunExists(outputDirectory string, runID string) (bool, error)
	// SaveBenchRun writes run.json as indented JSON (atomic).
	SaveBenchRun(outputDirectory string, run benchmodels.BenchRun) error
	// FindBenchRun reads run.json; fs.ErrNotExist when missing, *apperrors.ErrUnsupportedBenchRunVersion for an unknown version.
	FindBenchRun(outputDirectory string, runID string) (*benchmodels.BenchRun, error)
	// FindBenchRunInDirectory reads <runDirectory>/run.json with the same validation as FindBenchRun.
	FindBenchRunInDirectory(runDirectory string) (*benchmodels.BenchRun, error)
	// SaveBenchTaskRun writes task.json in the task folder.
	SaveBenchTaskRun(outputDirectory string, taskRun benchmodels.BenchTaskRun) error
	// SaveBenchPersona writes persona.yaml beside the task's workspace.
	SaveBenchPersona(outputDirectory string, runID string, taskID string, persona *sharedmodels.Persona) error
	// SaveBenchTaskOutput writes stdout.jsonl and stderr.log beside the task's workspace.
	SaveBenchTaskOutput(outputDirectory string, runID string, taskID string, stdout []byte, stderr []byte) error
	// SaveBenchTaskMarkers writes workspace/.forge-bench-workspace (task id + "\n") and tmp/.keep.
	SaveBenchTaskMarkers(outputDirectory string, runID string, taskID string) error
	// SaveBenchTaskRunInFolder writes task.json in the given task folder (a slash path relative to the project folder).
	SaveBenchTaskRunInFolder(outputDirectory string, taskFolder string, taskRun benchmodels.BenchTaskRun) error
	// SaveBenchPersonaInFolder writes persona.yaml in the given task folder.
	SaveBenchPersonaInFolder(outputDirectory string, taskFolder string, persona *sharedmodels.Persona) error
	// SaveBenchTaskOutputInFolder writes stdout.jsonl and stderr.log in the given task folder.
	SaveBenchTaskOutputInFolder(outputDirectory string, taskFolder string, stdout []byte, stderr []byte) error
	// SaveBenchTaskMarkersInFolder writes the workspace marker and tmp/.keep in the given task folder.
	SaveBenchTaskMarkersInFolder(outputDirectory string, taskFolder string, taskID string) error
	// SaveBenchTaskConfigInFolder writes workspace/.forge/config.json in the given task folder.
	SaveBenchTaskConfigInFolder(outputDirectory string, taskFolder string, config sharedmodels.ProjectConfig) error
	// SaveBenchInputFixtureInFolder writes an input fixture inside workspace/ in the given task folder.
	SaveBenchInputFixtureInFolder(outputDirectory string, taskFolder string, fixturePath string, content []byte) error
	// SaveModelTable writes <runDirectory>/model_table.json.
	SaveModelTable(runDirectory string, table benchmodels.BenchModelTable) error
}

// BenchTaskRepository loads ForgeBench tasks and personas from a folder tree.
type BenchTaskRepository interface {
	// ListTaskIDs returns the task folder names directly under the root, in byte order.
	ListTaskIDs() ([]string, error)
	// FindTask reads <root>/<taskID>/task.yaml with its persona and reference spec.
	FindTask(taskID string) (*benchmodels.BenchTask, error)
	// FindPersona reads one persona file at a slash path inside the root (forge exec --persona, S72).
	FindPersona(path string) (*sharedmodels.Persona, error)
}
