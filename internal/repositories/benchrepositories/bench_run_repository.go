package benchrepositories

import (
	"encoding/json"
	"path"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// The fixed folder and file names of a bench run (spec S67 §4.2). The repository writes only these names.
const (
	BenchRunsFolderName          = "runs"
	BenchRunFileName             = "run.json"
	BenchTaskRunFileName         = "task.json"
	BenchPersonaFileName         = "persona.yaml"
	BenchStdoutFileName          = "stdout.jsonl"
	BenchForgeFolderName         = ".forge" // inside workspace/
	BenchStderrFileName          = "stderr.log"
	BenchWorkspaceFolderName     = "workspace"
	BenchTemporaryFolderName     = "tmp"
	BenchWorkspaceMarkerFileName = ".forge-bench-workspace"
	BenchTemporaryKeepFileName   = ".keep"
)

// BenchRunFolder returns "<out>/runs/<run-id>" as a slash path.
func BenchRunFolder(outputDirectory string, runID string) string {
	return path.Join(outputDirectory, BenchRunsFolderName, runID)
}

// BenchTaskFolder returns "<out>/runs/<run-id>/<task-id>" as a slash path.
func BenchTaskFolder(outputDirectory string, runID string, taskID string) string {
	return path.Join(BenchRunFolder(outputDirectory, runID), taskID)
}

type benchRunRepository struct {
	projectFileStore types.FileStore
}

// NewBenchRunRepository stores bench runs in projectFileStore (root = FORGE_PROJECT_DIR).
func NewBenchRunRepository(projectFileStore types.FileStore) types.BenchRunRepository {
	return &benchRunRepository{projectFileStore: projectFileStore}
}

// BenchRunExists reports whether run.json of the run is saved.
func (repository *benchRunRepository) BenchRunExists(outputDirectory string, runID string) (bool, error) {
	return repository.projectFileStore.FileExists(benchRunFilePath(outputDirectory, runID))
}

// SaveBenchRun writes run.json as indented JSON.
func (repository *benchRunRepository) SaveBenchRun(outputDirectory string, run benchmodels.BenchRun) error {
	data, err := sharedrepositories.EncodePrettyJSON(run)
	if err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(benchRunFilePath(outputDirectory, run.RunID), data)
}

// FindBenchRun reads run.json and refuses a schema version this binary does not know.
func (repository *benchRunRepository) FindBenchRun(outputDirectory string, runID string) (*benchmodels.BenchRun, error) {
	runFilePath := benchRunFilePath(outputDirectory, runID)
	data, err := repository.projectFileStore.ReadFile(runFilePath)
	if err != nil {
		return nil, err
	}
	var run benchmodels.BenchRun
	if err := json.Unmarshal(data, &run); err != nil {
		return nil, err
	}
	if run.SchemaVersion != benchmodels.CurrentBenchRunSchemaVersion {
		return nil, bencherrors.NewErrUnsupportedBenchRunVersion(runFilePath, run.SchemaVersion, benchmodels.CurrentBenchRunSchemaVersion)
	}
	return &run, nil
}

// SaveBenchTaskRun writes task.json in the task folder.
func (repository *benchRunRepository) SaveBenchTaskRun(outputDirectory string, taskRun benchmodels.BenchTaskRun) error {
	taskFolder := BenchTaskFolder(outputDirectory, taskRun.RunID, taskRun.TaskID)
	return repository.SaveBenchTaskRunInFolder(outputDirectory, taskFolder, taskRun)
}

// SaveBenchTaskRunInFolder writes task.json in the given task folder.
func (repository *benchRunRepository) SaveBenchTaskRunInFolder(outputDirectory string, taskFolder string, taskRun benchmodels.BenchTaskRun) error {
	data, err := sharedrepositories.EncodePrettyJSON(taskRun)
	if err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchTaskRunFileName), data)
}

// SaveBenchPersona writes the persona as YAML beside the task's workspace.
func (repository *benchRunRepository) SaveBenchPersona(outputDirectory string, runID string, taskID string, persona *sharedmodels.Persona) error {
	taskFolder := BenchTaskFolder(outputDirectory, runID, taskID)
	return repository.SaveBenchPersonaInFolder(outputDirectory, taskFolder, persona)
}

// SaveBenchPersonaInFolder writes persona.yaml in the given task folder.
func (repository *benchRunRepository) SaveBenchPersonaInFolder(outputDirectory string, taskFolder string, persona *sharedmodels.Persona) error {
	data, err := sharedrepositories.EncodeYAML(persona)
	if err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchPersonaFileName), data)
}

// SaveBenchTaskOutput writes the child's stdout and stderr beside the task's workspace.
func (repository *benchRunRepository) SaveBenchTaskOutput(outputDirectory string, runID string, taskID string, stdout []byte, stderr []byte) error {
	taskFolder := BenchTaskFolder(outputDirectory, runID, taskID)
	return repository.SaveBenchTaskOutputInFolder(outputDirectory, taskFolder, stdout, stderr)
}

// SaveBenchTaskOutputInFolder writes stdout.jsonl and stderr.log in the given task folder.
func (repository *benchRunRepository) SaveBenchTaskOutputInFolder(outputDirectory string, taskFolder string, stdout []byte, stderr []byte) error {
	if err := repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchStdoutFileName), stdout); err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchStderrFileName), stderr)
}

// SaveBenchTaskMarkers writes the workspace marker and tmp/.keep, so both folders exist before the child starts.
func (repository *benchRunRepository) SaveBenchTaskMarkers(outputDirectory string, runID string, taskID string) error {
	taskFolder := BenchTaskFolder(outputDirectory, runID, taskID)
	return repository.SaveBenchTaskMarkersInFolder(outputDirectory, taskFolder, taskID)
}

// SaveBenchTaskMarkersInFolder writes the workspace marker and tmp/.keep in the given task folder.
func (repository *benchRunRepository) SaveBenchTaskMarkersInFolder(outputDirectory string, taskFolder string, taskID string) error {
	markerPath := path.Join(taskFolder, BenchWorkspaceFolderName, BenchWorkspaceMarkerFileName)
	if err := repository.projectFileStore.WriteFile(markerPath, []byte(taskID+"\n")); err != nil {
		return err
	}
	keepPath := path.Join(taskFolder, BenchTemporaryFolderName, BenchTemporaryKeepFileName)
	return repository.projectFileStore.WriteFile(keepPath, []byte{})
}

// SaveModelTable writes model_table.json under the run directory.
func (repository *benchRunRepository) SaveModelTable(runDirectory string, table benchmodels.BenchModelTable) error {
	data, err := sharedrepositories.EncodePrettyJSON(table)
	if err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(path.Join(runDirectory, benchmodels.BenchModelTableFileName), data)
}

// SaveBenchTaskConfigInFolder writes workspace/.forge/config.json in the given task folder.
func (repository *benchRunRepository) SaveBenchTaskConfigInFolder(outputDirectory string, taskFolder string, config sharedmodels.ProjectConfig) error {
	data, err := sharedrepositories.EncodePrettyJSON(config)
	if err != nil {
		return err
	}
	configPath := path.Join(taskFolder, BenchWorkspaceFolderName, BenchForgeFolderName, sharedrepositories.ConfigFileName)
	return repository.projectFileStore.WriteFile(configPath, data)
}

// benchRunFilePath returns "<out>/runs/<run-id>/run.json".
func benchRunFilePath(outputDirectory string, runID string) string {
	return path.Join(BenchRunFolder(outputDirectory, runID), BenchRunFileName)
}
