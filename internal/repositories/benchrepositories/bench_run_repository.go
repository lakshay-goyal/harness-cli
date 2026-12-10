package benchrepositories

import (
	"encoding/json"
	"path"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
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

// BenchRunRepository loads and saves bench run files. Raw errors only.
type BenchRunRepository interface {
	// BenchRunExists reports whether run.json of the run is saved.
	BenchRunExists(outputDirectory string, runID string) (bool, error)
	// SaveBenchRun writes run.json as indented JSON (atomic).
	SaveBenchRun(outputDirectory string, run benchmodels.BenchRun) error
	// FindBenchRun reads run.json; fs.ErrNotExist when missing, *apperrors.ErrUnsupportedBenchRunVersion for an unknown version.
	FindBenchRun(outputDirectory string, runID string) (*benchmodels.BenchRun, error)
	// SaveBenchTaskRun writes task.json in the task folder.
	SaveBenchTaskRun(outputDirectory string, taskRun benchmodels.BenchTaskRun) error
	// SaveBenchPersona writes persona.yaml beside the task's workspace.
	SaveBenchPersona(outputDirectory string, runID string, taskID string, persona *sharedmodels.Persona) error
	// SaveBenchTaskOutput writes stdout.jsonl and stderr.log beside the task's workspace.
	SaveBenchTaskOutput(outputDirectory string, runID string, taskID string, stdout []byte, stderr []byte) error
	// SaveBenchTaskMarkers writes workspace/.forge-bench-workspace (task id + "\n") and tmp/.keep.
	SaveBenchTaskMarkers(outputDirectory string, runID string, taskID string) error
}

type benchRunRepository struct {
	projectFileStore storage.FileStore
}

// NewBenchRunRepository stores bench runs in projectFileStore (root = FORGE_PROJECT_DIR).
func NewBenchRunRepository(projectFileStore storage.FileStore) BenchRunRepository {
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
	data, err := sharedrepositories.EncodePrettyJSON(taskRun)
	if err != nil {
		return err
	}
	taskFolder := BenchTaskFolder(outputDirectory, taskRun.RunID, taskRun.TaskID)
	return repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchTaskRunFileName), data)
}

// SaveBenchPersona writes the persona as YAML beside the task's workspace.
func (repository *benchRunRepository) SaveBenchPersona(outputDirectory string, runID string, taskID string, persona *sharedmodels.Persona) error {
	data, err := sharedrepositories.EncodeYAML(persona)
	if err != nil {
		return err
	}
	taskFolder := BenchTaskFolder(outputDirectory, runID, taskID)
	return repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchPersonaFileName), data)
}

// SaveBenchTaskOutput writes the child's stdout and stderr beside the task's workspace.
func (repository *benchRunRepository) SaveBenchTaskOutput(outputDirectory string, runID string, taskID string, stdout []byte, stderr []byte) error {
	taskFolder := BenchTaskFolder(outputDirectory, runID, taskID)
	if err := repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchStdoutFileName), stdout); err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(path.Join(taskFolder, BenchStderrFileName), stderr)
}

// SaveBenchTaskMarkers writes the workspace marker and tmp/.keep, so both folders exist before the child starts.
func (repository *benchRunRepository) SaveBenchTaskMarkers(outputDirectory string, runID string, taskID string) error {
	taskFolder := BenchTaskFolder(outputDirectory, runID, taskID)
	markerPath := path.Join(taskFolder, BenchWorkspaceFolderName, BenchWorkspaceMarkerFileName)
	if err := repository.projectFileStore.WriteFile(markerPath, []byte(taskID+"\n")); err != nil {
		return err
	}
	keepPath := path.Join(taskFolder, BenchTemporaryFolderName, BenchTemporaryKeepFileName)
	return repository.projectFileStore.WriteFile(keepPath, []byte{})
}

// benchRunFilePath returns "<out>/runs/<run-id>/run.json".
func benchRunFilePath(outputDirectory string, runID string) string {
	return path.Join(BenchRunFolder(outputDirectory, runID), BenchRunFileName)
}
