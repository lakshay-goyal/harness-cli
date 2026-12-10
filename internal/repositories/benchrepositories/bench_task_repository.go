package benchrepositories

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
)

// maxBenchFileBytes is the largest task, persona or reference spec file the repository reads (1 MiB).
const maxBenchFileBytes = 1 << 20

// The reasons of a task file that exists but cannot be used (S59 §4.3). Placeholders are filled with fmt.Sprintf.
const (
	benchReasonTooLarge          = "is larger than 1048576 bytes"
	benchReasonNotValidYAML      = "is not valid YAML: %s"
	benchReasonWrongVersion      = "schema_version is %d, expected %d"
	benchReasonIDNotFolder       = "id %q does not match its folder %q"
	benchReasonBadTaskID         = "task id %q must match [a-z0-9][a-z0-9-]*"
	benchReasonBadFolderName     = "folder name %q must match [a-z0-9][a-z0-9-]*"
	benchReasonFolderWithoutTask = "is a task folder without task.yaml"
	benchReasonBadFileName       = "%s must be a .yaml file name in the task folder"
	benchReasonMissingReference  = "references %s, which does not exist"
	benchReasonInvalidPath       = "is not a valid path inside the task root"
	benchReasonIsAFolder         = "is a folder, not a file"
)

// The task.yaml keys that name another file of the task folder, used in the file name reason.
const (
	benchPersonaFileKey       = "persona_file"
	benchReferenceSpecFileKey = "reference_spec_file"
)

// benchTaskIDPattern is the shape of a task id and of a task folder name.
var benchTaskIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// benchTaskFileNamePattern is the shape of a persona_file or reference_spec_file: a plain .yaml name.
var benchTaskFileNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*\.yaml$`)

// BenchTaskRepository loads ForgeBench tasks and personas from a folder tree.
type BenchTaskRepository interface {
	// ListTaskIDs returns the task folder names directly under the root, in byte order.
	ListTaskIDs() ([]string, error)
	// FindTask reads <root>/<taskID>/task.yaml with its persona and reference spec.
	FindTask(taskID string) (*benchmodels.BenchTask, error)
	// FindPersona reads one persona file at a slash path inside the root (forge exec --persona, S72).
	FindPersona(path string) (*sharedmodels.Persona, error)
}

type benchTaskRepository struct {
	taskFiles     fs.FS
	rootDirectory string
}

// NewBenchTaskRepository reads tasks under rootDirectory of taskFiles (assets.BenchTaskFiles, or os.DirFS(dir) with ".").
// A task file that exists but cannot be used is returned as *apperrors.ErrBenchTaskFileInvalid; a missing file is
// returned raw, so errors.Is(err, fs.ErrNotExist) holds.
func NewBenchTaskRepository(taskFiles fs.FS, rootDirectory string) BenchTaskRepository {
	return &benchTaskRepository{taskFiles: taskFiles, rootDirectory: rootDirectory}
}

// ListTaskIDs returns the names of the folders directly under the root in byte order, ignoring plain files.
func (repository *benchTaskRepository) ListTaskIDs() ([]string, error) {
	// 1. Read the root folder.
	entries, err := fs.ReadDir(repository.taskFiles, repository.rootDirectory)
	if err != nil {
		return nil, err
	}
	// 2. Keep every folder, and refuse one with a bad name or without task.yaml.
	taskIDs := []string{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if err := repository.checkTaskFolder(entry.Name()); err != nil {
			return nil, err
		}
		taskIDs = append(taskIDs, entry.Name())
	}
	// 3. Return them in byte order.
	sort.Strings(taskIDs)
	return taskIDs, nil
}

// FindTask reads <root>/<taskID>/task.yaml strictly, then the persona file and the reference spec file it names.
func (repository *benchTaskRepository) FindTask(taskID string) (*benchmodels.BenchTask, error) {
	// 1. Refuse an unsafe id before any file is opened.
	if !benchTaskIDPattern.MatchString(taskID) {
		return nil, bencherrors.NewErrBenchTaskFileInvalid(repository.rootDirectory, fmt.Sprintf(benchReasonBadTaskID, taskID), nil)
	}
	folderPath := path.Join(repository.rootDirectory, taskID)
	taskPath := path.Join(folderPath, benchmodels.BenchTaskFileName)
	// 2. Read task.yaml; a missing one comes back raw.
	task := &benchmodels.BenchTask{}
	if err := repository.readBenchFile(taskPath, task); err != nil {
		return nil, err
	}
	// 3. Check its format version and that its id matches its folder.
	if err := checkBenchSchemaVersion(taskPath, task.SchemaVersion, benchmodels.CurrentBenchTaskSchemaVersion); err != nil {
		return nil, err
	}
	if task.ID != taskID {
		return nil, bencherrors.NewErrBenchTaskFileInvalid(taskPath, fmt.Sprintf(benchReasonIDNotFolder, task.ID, taskID), nil)
	}
	// 4. Load the persona the task names.
	personaFileName, err := chooseBenchFileName(taskPath, benchPersonaFileKey, task.PersonaFile, benchmodels.DefaultPersonaFileName)
	if err != nil {
		return nil, err
	}
	persona, err := repository.readPersonaFile(path.Join(folderPath, personaFileName))
	if err != nil {
		return nil, referencedBenchFileError(taskPath, personaFileName, err)
	}
	task.Persona = persona
	// 5. Load the reference spec the task names.
	referenceFileName, err := chooseBenchFileName(taskPath, benchReferenceSpecFileKey, task.ReferenceSpecFile, benchmodels.DefaultReferenceSpecFileName)
	if err != nil {
		return nil, err
	}
	referenceSpec := &designmodels.WorkflowSpec{}
	if err := repository.readBenchFile(path.Join(folderPath, referenceFileName), referenceSpec); err != nil {
		return nil, referencedBenchFileError(taskPath, referenceFileName, err)
	}
	task.ReferenceSpec = referenceSpec
	return task, nil
}

// FindPersona reads one persona file at a slash path inside the root, with the same rules as FindTask.
func (repository *benchTaskRepository) FindPersona(personaPath string) (*sharedmodels.Persona, error) {
	// 1. Refuse a path that could leave the root ("/abs", "a/../b", "", a trailing slash).
	if !fs.ValidPath(personaPath) {
		return nil, bencherrors.NewErrBenchTaskFileInvalid(personaPath, benchReasonInvalidPath, nil)
	}
	// 2. Read and check the persona; a missing file comes back raw.
	return repository.readPersonaFile(path.Join(repository.rootDirectory, personaPath))
}

// checkTaskFolder refuses a folder whose name breaks the id pattern or that has no task.yaml.
func (repository *benchTaskRepository) checkTaskFolder(folderName string) error {
	folderPath := path.Join(repository.rootDirectory, folderName)
	if !benchTaskIDPattern.MatchString(folderName) {
		return bencherrors.NewErrBenchTaskFileInvalid(folderPath, fmt.Sprintf(benchReasonBadFolderName, folderName), nil)
	}
	_, err := fs.Stat(repository.taskFiles, path.Join(folderPath, benchmodels.BenchTaskFileName))
	if errors.Is(err, fs.ErrNotExist) {
		return bencherrors.NewErrBenchTaskFileInvalid(folderPath, benchReasonFolderWithoutTask, nil)
	}
	return err
}

// readPersonaFile reads one persona file strictly and checks its format version.
func (repository *benchTaskRepository) readPersonaFile(personaPath string) (*sharedmodels.Persona, error) {
	persona := &sharedmodels.Persona{}
	if err := repository.readBenchFile(personaPath, persona); err != nil {
		return nil, err
	}
	if err := checkBenchSchemaVersion(personaPath, persona.SchemaVersion, sharedmodels.CurrentPersonaSchemaVersion); err != nil {
		return nil, err
	}
	return persona, nil
}

// readBenchFile reads one file of at most 1 MiB and decodes it strictly into target.
// A missing file comes back raw; a folder, a too-large file or bad YAML is an ErrBenchTaskFileInvalid.
func (repository *benchTaskRepository) readBenchFile(filePath string, target any) error {
	fileBytes, err := repository.readLimitedFile(filePath)
	if err != nil {
		return err
	}
	if len(fileBytes) > maxBenchFileBytes {
		return bencherrors.NewErrBenchTaskFileInvalid(filePath, benchReasonTooLarge, nil)
	}
	if err := sharedrepositories.DecodeYAMLStrict(fileBytes, target); err != nil {
		return bencherrors.NewErrBenchTaskFileInvalid(filePath, fmt.Sprintf(benchReasonNotValidYAML, err.Error()), err)
	}
	return nil
}

// readLimitedFile opens a file and reads at most one byte more than the limit, so a huge file is never read whole.
func (repository *benchTaskRepository) readLimitedFile(filePath string) ([]byte, error) {
	file, err := repository.taskFiles.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	fileInfo, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if fileInfo.IsDir() {
		return nil, bencherrors.NewErrBenchTaskFileInvalid(filePath, benchReasonIsAFolder, nil)
	}
	return io.ReadAll(io.LimitReader(file, maxBenchFileBytes+1))
}

// checkBenchSchemaVersion refuses a task or persona whose schema_version is not the version its format expects.
func checkBenchSchemaVersion(filePath string, schemaVersion int, expectedVersion int) error {
	if schemaVersion == expectedVersion {
		return nil
	}
	return bencherrors.NewErrBenchTaskFileInvalid(filePath, fmt.Sprintf(benchReasonWrongVersion, schemaVersion, expectedVersion), nil)
}

// chooseBenchFileName returns the named file, or the default when the name is blank, and refuses a name
// that is not a plain .yaml file name in the task folder.
func chooseBenchFileName(taskPath string, fieldName string, fileName string, defaultFileName string) (string, error) {
	if fileName == "" {
		return defaultFileName, nil
	}
	if !benchTaskFileNamePattern.MatchString(fileName) || strings.Contains(fileName, "..") {
		return "", bencherrors.NewErrBenchTaskFileInvalid(taskPath, fmt.Sprintf(benchReasonBadFileName, fieldName), nil)
	}
	return fileName, nil
}

// referencedBenchFileError turns a missing persona or reference spec into an error on the task.yaml that names it.
// The cause is left out on purpose: only a missing task itself may match fs.ErrNotExist (D10).
// Any other error is returned unchanged.
func referencedBenchFileError(taskPath string, fileName string, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return bencherrors.NewErrBenchTaskFileInvalid(taskPath, fmt.Sprintf(benchReasonMissingReference, fileName), nil)
	}
	return err
}
