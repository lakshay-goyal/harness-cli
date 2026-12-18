package benchrepositories

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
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
	benchReasonFieldFormat       = "%s: %s"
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

type benchTaskRepository struct {
	taskFiles     fs.FS
	rootDirectory string
}

// NewBenchTaskRepository reads tasks under rootDirectory of taskFiles (assets.BenchTaskFiles, or os.DirFS(dir) with ".").
// A task file that exists but cannot be used is returned as *apperrors.ErrBenchTaskFileInvalid; a missing file is
// returned raw, so errors.Is(err, fs.ErrNotExist) holds.
func NewBenchTaskRepository(taskFiles fs.FS, rootDirectory string) types.BenchTaskRepository {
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
	if err := repository.readBenchTaskFile(taskPath, task); err != nil {
		return nil, err
	}
	// 3. Check its format version, its v2 shape rules and that its id matches its folder.
	if err := checkBenchTaskSchemaVersion(taskPath, task.SchemaVersion); err != nil {
		return nil, err
	}
	if err := checkBenchTaskShape(taskPath, task); err != nil {
		return nil, err
	}
	if task.ID != taskID {
		return nil, bencherrors.NewErrBenchTaskFileInvalid(taskPath, fmt.Sprintf(benchReasonIDNotFolder, task.ID, taskID), nil)
	}
	// 4. Load the input fixture the task names, if any, so the runner can copy it into the workspace.
	if err := repository.loadTaskInputFixture(taskPath, folderPath, task); err != nil {
		return nil, err
	}
	// 5. Load the persona the task names.
	if err := repository.loadTaskPersona(taskPath, folderPath, task); err != nil {
		return nil, err
	}
	// 6. Load the reference spec the task names.
	if err := repository.loadTaskReferenceSpec(taskPath, folderPath, task); err != nil {
		return nil, err
	}
	return task, nil
}

func (repository *benchTaskRepository) loadTaskInputFixture(taskPath string, folderPath string, task *benchmodels.BenchTask) error {
	if task.InputFixture == "" {
		return nil
	}
	fixtureContent, err := repository.readInputFixture(taskPath, folderPath, task.InputFixture)
	if err != nil {
		return err
	}
	task.InputFixtureContent = fixtureContent
	return nil
}

func (repository *benchTaskRepository) loadTaskPersona(taskPath string, folderPath string, task *benchmodels.BenchTask) error {
	personaFileName, err := chooseBenchFileName(taskPath, benchPersonaFileKey, task.PersonaFile, benchmodels.DefaultPersonaFileName)
	if err != nil {
		return err
	}
	persona, err := repository.readPersonaFile(path.Join(folderPath, personaFileName))
	if err != nil {
		return referencedBenchFileError(taskPath, personaFileName, err)
	}
	task.Persona = persona
	return nil
}

func (repository *benchTaskRepository) loadTaskReferenceSpec(taskPath string, folderPath string, task *benchmodels.BenchTask) error {
	referenceFileName, err := chooseBenchFileName(taskPath, benchReferenceSpecFileKey, task.ReferenceSpecFile, benchmodels.DefaultReferenceSpecFileName)
	if err != nil {
		return err
	}
	referenceSpec := &designmodels.WorkflowSpec{}
	if err := repository.readBenchFile(path.Join(folderPath, referenceFileName), referenceSpec); err != nil {
		return referencedBenchFileError(taskPath, referenceFileName, err)
	}
	task.ReferenceSpec = referenceSpec
	return nil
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

// readBenchTaskFile reads task.yaml and names the task key when a type error points at a line.
func (repository *benchTaskRepository) readBenchTaskFile(taskPath string, target *benchmodels.BenchTask) error {
	fileBytes, err := repository.readLimitedFile(taskPath)
	if err != nil {
		return err
	}
	if len(fileBytes) > maxBenchFileBytes {
		return bencherrors.NewErrBenchTaskFileInvalid(taskPath, benchReasonTooLarge, nil)
	}
	if err := sharedrepositories.DecodeYAMLStrict(fileBytes, target); err != nil {
		reason := err.Error()
		if key := benchTaskKeyForYAMLError(fileBytes, reason); key != "" {
			reason = key + ": " + reason
		}
		return bencherrors.NewErrBenchTaskFileInvalid(taskPath, fmt.Sprintf(benchReasonNotValidYAML, reason), err)
	}
	return nil
}

// benchTaskKeyForYAMLError finds the top-level task.yaml key whose line a decode error names.
func benchTaskKeyForYAMLError(fileBytes []byte, reason string) string {
	lineNumber := benchYAMLFirstErrorLine(reason)
	if lineNumber == 0 {
		return ""
	}
	var document yaml.Node
	if yaml.Unmarshal(fileBytes, &document) != nil || len(document.Content) == 0 {
		return ""
	}
	return benchYAMLMappingKeyAtLine(document.Content[0], lineNumber)
}

// benchYAMLFirstErrorLine reads the first "line N:" in a yaml.v3 error text.
func benchYAMLFirstErrorLine(reason string) int {
	linePattern := regexp.MustCompile(`line ([0-9]+):`)
	match := linePattern.FindStringSubmatch(reason)
	if len(match) != 2 {
		return 0
	}
	lineNumber, err := strconv.Atoi(match[1])
	if err != nil {
		return 0
	}
	return lineNumber
}

// benchYAMLMappingKeyAtLine returns the key of the top-level mapping entry containing the line, or "".
func benchYAMLMappingKeyAtLine(node *yaml.Node, lineNumber int) string {
	if node == nil {
		return ""
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) > 0 {
		return benchYAMLMappingKeyAtLine(node.Content[0], lineNumber)
	}
	if node.Kind != yaml.MappingNode {
		return ""
	}
	for index := 0; index+1 < len(node.Content); index += 2 {
		keyNode := node.Content[index]
		valueNode := node.Content[index+1]
		if keyNode.Line == lineNumber || valueNode.Line == lineNumber || benchYAMLNodeSpansLine(valueNode, lineNumber) {
			return keyNode.Value
		}
	}
	return ""
}

// benchYAMLNodeSpansLine reports whether a node or any child starts or ends at lineNumber.
func benchYAMLNodeSpansLine(node *yaml.Node, lineNumber int) bool {
	if node == nil {
		return false
	}
	if node.Line == lineNumber {
		return true
	}
	for _, child := range node.Content {
		if benchYAMLNodeSpansLine(child, lineNumber) {
			return true
		}
	}
	return false
}

// readInputFixture reads the named input fixture inside the task folder.
func (repository *benchTaskRepository) readInputFixture(taskPath string, folderPath string, fixturePath string) ([]byte, error) {
	fileBytes, err := repository.readLimitedFile(path.Join(folderPath, fixturePath))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, benchTaskFieldError(taskPath, "input_fixture", fmt.Sprintf("references %s, which does not exist", fixturePath))
	}
	if err != nil {
		var fileError *bencherrors.ErrBenchTaskFileInvalid
		if errors.As(err, &fileError) {
			return nil, benchTaskFieldError(taskPath, "input_fixture", fileError.Reason)
		}
		return nil, err
	}
	if len(fileBytes) > maxBenchFileBytes {
		return nil, benchTaskFieldError(taskPath, "input_fixture", benchReasonTooLarge)
	}
	return fileBytes, nil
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

// checkBenchTaskSchemaVersion accepts the current task format and the legacy version 1 format.
func checkBenchTaskSchemaVersion(taskPath string, schemaVersion int) error {
	if schemaVersion == benchmodels.CurrentBenchTaskSchemaVersion || schemaVersion == benchmodels.LegacyBenchTaskSchemaVersion {
		return nil
	}
	return bencherrors.NewErrBenchTaskFileInvalid(taskPath, fmt.Sprintf(benchReasonWrongVersion, schemaVersion, benchmodels.CurrentBenchTaskSchemaVersion), nil)
}

// checkBenchTaskShape checks the input fixture and the shared must-ask lists for every version, and the v2 task fields.
// Each reason names the key.
func checkBenchTaskShape(taskPath string, task *benchmodels.BenchTask) error {
	if err := checkBenchTaskInputFixture(taskPath, task.InputFixture); err != nil {
		return err
	}
	if task.SchemaVersion == benchmodels.CurrentBenchTaskSchemaVersion {
		if err := checkBenchTaskV2Shape(taskPath, task); err != nil {
			return err
		}
	}
	return checkBenchTaskAskLists(taskPath, task.MustAsk, task.MustNotAsk)
}

func checkBenchTaskV2Shape(taskPath string, task *benchmodels.BenchTask) error {
	if err := checkBenchTaskTargets(taskPath, task.Targets); err != nil {
		return err
	}
	if task.ExpectedComplexity < 1 || task.ExpectedComplexity > 5 {
		return benchTaskFieldError(taskPath, "expected_complexity", "must be a number from 1 to 5")
	}
	if err := checkBenchTaskAnswers(taskPath, task.Answers); err != nil {
		return err
	}
	if task.ExpectedProofRows < 1 || task.ExpectedProofRows > 100 {
		return benchTaskFieldError(taskPath, "expected_proof_rows", "must be a number from 1 to 100")
	}
	return nil
}

// checkBenchTaskTargets requires one or more known framework names without duplicates.
func checkBenchTaskTargets(taskPath string, targets []string) error {
	if len(targets) == 0 {
		return benchTaskFieldError(taskPath, "targets", "must name at least one framework")
	}
	seenTargets := map[string]bool{}
	for _, target := range targets {
		if !benchKnownFramework(target) {
			return benchTaskFieldError(taskPath, "targets", fmt.Sprintf("framework %q is not one of %s", target, strings.Join(intakemodels.FrameworkOptions(), ", ")))
		}
		if seenTargets[target] {
			return benchTaskFieldError(taskPath, "targets", fmt.Sprintf("framework %q appears twice", target))
		}
		seenTargets[target] = true
	}
	return nil
}

// benchKnownFramework says whether the name is one of the six frameworks Forge builds.
func benchKnownFramework(framework string) bool {
	for _, known := range intakemodels.FrameworkOptions() {
		if known == framework {
			return true
		}
	}
	return false
}

// checkBenchTaskAnswers requires each answer slot and value to be non-blank text.
func checkBenchTaskAnswers(taskPath string, answers map[string]string) error {
	for slot, answer := range answers {
		if strings.TrimSpace(slot) == "" || strings.TrimSpace(slot) != slot {
			return benchTaskFieldError(taskPath, "answers", "each slot must be a non-blank name without surrounding spaces")
		}
		if strings.TrimSpace(answer) == "" {
			return benchTaskFieldError(taskPath, "answers", fmt.Sprintf("answer for slot %q must not be blank", slot))
		}
	}
	return nil
}

// checkBenchTaskInputFixture allows an empty fixture, else a short plain relative name inside the task folder.
func checkBenchTaskInputFixture(taskPath string, inputFixture string) error {
	if inputFixture == "" {
		return nil
	}
	if strings.TrimSpace(inputFixture) != inputFixture || len(inputFixture) > 256 || strings.ContainsAny(inputFixture, "\x00\r\n") {
		return benchTaskFieldError(taskPath, "input_fixture", "must be a short plain name without control characters")
	}
	if path.IsAbs(inputFixture) || path.Clean(inputFixture) != inputFixture || inputFixture == "." || inputFixture == ".." || strings.HasPrefix(inputFixture, "../") {
		return benchTaskFieldError(taskPath, "input_fixture", "must be a relative path inside the task folder")
	}
	return nil
}

// checkBenchTaskAskLists requires valid slot ids, no duplicates and no slot in both lists.
func checkBenchTaskAskLists(taskPath string, mustAsk []string, mustNotAsk []string) error {
	if err := checkBenchTaskSlotList(taskPath, "must_ask", mustAsk); err != nil {
		return err
	}
	if err := checkBenchTaskSlotList(taskPath, "must_not_ask", mustNotAsk); err != nil {
		return err
	}
	for _, askedSlot := range mustAsk {
		for _, notAskedSlot := range mustNotAsk {
			if askedSlot == notAskedSlot {
				return benchTaskFieldError(taskPath, "must_not_ask", fmt.Sprintf("slot %q is also in must_ask", askedSlot))
			}
		}
	}
	return nil
}

// checkBenchTaskSlotList checks one list of ask slot ids.
func checkBenchTaskSlotList(taskPath string, key string, slots []string) error {
	seenSlots := map[string]bool{}
	for _, slot := range slots {
		if strings.TrimSpace(slot) == "" || strings.TrimSpace(slot) != slot || strings.ContainsAny(slot, " \t\r\n") {
			return benchTaskFieldError(taskPath, key, "each slot must be a non-blank id without spaces")
		}
		if seenSlots[slot] {
			return benchTaskFieldError(taskPath, key, fmt.Sprintf("slot %q appears twice", slot))
		}
		seenSlots[slot] = true
	}
	return nil
}

// benchTaskFieldError builds a task file error that names the task.yaml key.
func benchTaskFieldError(taskPath string, key string, reason string) error {
	return bencherrors.NewErrBenchTaskFileInvalid(taskPath, fmt.Sprintf(benchReasonFieldFormat, key, reason), nil)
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
