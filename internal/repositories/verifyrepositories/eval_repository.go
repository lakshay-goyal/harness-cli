package verifyrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
)

// Where eval files live in the Forge folder (06-contracts.md §2). Visible eval sets live in the project folder,
// at the path the service chooses; held-out cases and per-case scratch files live under judge/, which builder
// profiles cannot read (S40 D02).
const (
	evalJudgeDirectory       = "judge"
	evalHeldOutFileName      = "held_out.jsonl"
	evalRunDirectoryName     = "run"
	evalCaseFileExtension    = ".json"
	evalResultsDirectory     = "evals"
	evalResultsFileName      = "results.json"
	evalCarriageReturnSuffix = "\r"
)

// EvalRepository loads and saves eval sets, scratch case files and eval results. Nothing else.
type EvalRepository interface {
	// FindEvalCases reads a JSONL eval set in the project folder: fs.ErrNotExist when missing,
	// *EvalDecodeError for the first line that is not an EvalCase object. Blank lines are skipped.
	FindEvalCases(projectRelativePath string) ([]verifymodels.EvalCase, error)
	// SaveEvalCases writes the whole eval set at once, one compact JSON object per line.
	SaveEvalCases(projectRelativePath string, cases []verifymodels.EvalCase) error
	// EvalCasesExist reports whether the eval set file is there.
	EvalCasesExist(projectRelativePath string) (bool, error)
	// FindHeldOutCases reads judge/<id>/held_out.jsonl in the Forge folder; a missing file is an empty list.
	FindHeldOutCases(nodeID string) ([]verifymodels.EvalCase, error)
	// SaveHeldOutCases writes judge/<id>/held_out.jsonl in the Forge folder at once.
	SaveHeldOutCases(nodeID string, cases []verifymodels.EvalCase) error
	// WriteCaseFile writes judge/<id>/run/<case-id>.json ({"node_id","case_id","inputs"}) and returns its path.
	WriteCaseFile(nodeID string, evalCase verifymodels.EvalCase) (forgeRelativePath string, err error)
	// DeleteCaseFile removes a case file; a missing file is not an error.
	DeleteCaseFile(forgeRelativePath string) error
	// FindProjectText reads a text file in the project folder (a rubric); fs.ErrNotExist when missing.
	FindProjectText(projectRelativePath string) ([]byte, error)
	// SaveEvalResults writes evals/<id>/results.json in the Forge folder as indented JSON.
	SaveEvalResults(results *verifymodels.EvalResults) error
	// FindEvalResults reads evals/<id>/results.json; fs.ErrNotExist when missing.
	FindEvalResults(nodeID string) (*verifymodels.EvalResults, error)
}

// EvalDecodeError marks one eval set line that is not a valid EvalCase JSON object (unknown fields rejected).
type EvalDecodeError struct {
	Path string
	Line int
	Err  error
}

// Error names the file and the 1-based line.
func (decodeError *EvalDecodeError) Error() string {
	return fmt.Sprintf("%s line %d: %v", decodeError.Path, decodeError.Line, decodeError.Err)
}

// Unwrap returns the decoder's error.
func (decodeError *EvalDecodeError) Unwrap() error {
	return decodeError.Err
}

// evalCaseFile is the scratch file the generated project's eval runner reads (S40 §4.4).
type evalCaseFile struct {
	NodeID string          `json:"node_id"`
	CaseID string          `json:"case_id"`
	Inputs json.RawMessage `json:"inputs"`
}

type evalRepository struct {
	projectFileStore storage.FileStore
	forgeFileStore   storage.FileStore
}

// NewEvalRepository creates an EvalRepository on the project folder and the Forge folder stores.
func NewEvalRepository(projectFileStore storage.FileStore, forgeFileStore storage.FileStore) EvalRepository {
	return &evalRepository{projectFileStore: projectFileStore, forgeFileStore: forgeFileStore}
}

// EvalHeldOutPath is where the held-out cases of a node live, relative to the Forge folder.
func EvalHeldOutPath(nodeID string) string {
	return path.Join(evalJudgeDirectory, nodeID, evalHeldOutFileName)
}

// FindEvalCases reads and decodes the visible eval set in the project folder.
func (repository *evalRepository) FindEvalCases(projectRelativePath string) ([]verifymodels.EvalCase, error) {
	data, err := repository.projectFileStore.ReadFile(projectRelativePath)
	if err != nil {
		return nil, err
	}
	return decodeEvalCaseLines(projectRelativePath, data)
}

// SaveEvalCases writes the visible eval set in the project folder with one atomic write.
func (repository *evalRepository) SaveEvalCases(projectRelativePath string, cases []verifymodels.EvalCase) error {
	data, err := encodeEvalCaseLines(cases)
	if err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(projectRelativePath, data)
}

// EvalCasesExist reports whether the visible eval set file exists.
func (repository *evalRepository) EvalCasesExist(projectRelativePath string) (bool, error) {
	return repository.projectFileStore.FileExists(projectRelativePath)
}

// FindHeldOutCases reads the held-out cases; a node without a held-out file has none.
func (repository *evalRepository) FindHeldOutCases(nodeID string) ([]verifymodels.EvalCase, error) {
	heldOutPath := EvalHeldOutPath(nodeID)
	data, err := repository.forgeFileStore.ReadFile(heldOutPath)
	if errors.Is(err, fs.ErrNotExist) {
		return []verifymodels.EvalCase{}, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeEvalCaseLines(heldOutPath, data)
}

// SaveHeldOutCases writes the held-out cases with one atomic write.
func (repository *evalRepository) SaveHeldOutCases(nodeID string, cases []verifymodels.EvalCase) error {
	data, err := encodeEvalCaseLines(cases)
	if err != nil {
		return err
	}
	return repository.forgeFileStore.WriteFile(EvalHeldOutPath(nodeID), data)
}

// WriteCaseFile writes the case file the eval runner reads, replacing a stale one.
func (repository *evalRepository) WriteCaseFile(nodeID string, evalCase verifymodels.EvalCase) (string, error) {
	caseFilePath := path.Join(evalJudgeDirectory, nodeID, evalRunDirectoryName, evalCase.ID+evalCaseFileExtension)
	data, err := sharedrepositories.EncodeJSON(evalCaseFile{NodeID: nodeID, CaseID: evalCase.ID, Inputs: evalCase.Input}, "")
	if err != nil {
		return "", err
	}
	if err := repository.forgeFileStore.WriteFile(caseFilePath, data); err != nil {
		return "", err
	}
	return caseFilePath, nil
}

// DeleteCaseFile removes one case file from the Forge folder.
func (repository *evalRepository) DeleteCaseFile(forgeRelativePath string) error {
	return repository.forgeFileStore.DeleteFile(forgeRelativePath)
}

// FindProjectText reads a file of the project folder as it is.
func (repository *evalRepository) FindProjectText(projectRelativePath string) ([]byte, error) {
	return repository.projectFileStore.ReadFile(projectRelativePath)
}

// SaveEvalResults writes results.json with one atomic write.
func (repository *evalRepository) SaveEvalResults(results *verifymodels.EvalResults) error {
	if results == nil {
		return fs.ErrInvalid
	}
	data, err := sharedrepositories.EncodePrettyJSON(results)
	if err != nil {
		return err
	}
	return repository.forgeFileStore.WriteFile(evalResultsPath(results.NodeID), data)
}

// FindEvalResults reads and decodes results.json of one node.
func (repository *evalRepository) FindEvalResults(nodeID string) (*verifymodels.EvalResults, error) {
	data, err := repository.forgeFileStore.ReadFile(evalResultsPath(nodeID))
	if err != nil {
		return nil, err
	}
	var results verifymodels.EvalResults
	if err := json.Unmarshal(data, &results); err != nil {
		return nil, err
	}
	return &results, nil
}

// evalResultsPath is evals/<node-id>/results.json.
func evalResultsPath(nodeID string) string {
	return path.Join(evalResultsDirectory, nodeID, evalResultsFileName)
}

// encodeEvalCaseLines turns cases into compact JSON lines, each ending in a newline, without HTML escaping.
func encodeEvalCaseLines(cases []verifymodels.EvalCase) ([]byte, error) {
	var allLines bytes.Buffer
	for _, evalCase := range cases {
		line, err := sharedrepositories.EncodeJSON(evalCase, "")
		if err != nil {
			return nil, err
		}
		allLines.Write(line)
	}
	return allLines.Bytes(), nil
}

// decodeEvalCaseLines decodes every non-blank line. Line numbers stay physical, so a blank line still counts,
// and CRLF line ends are accepted.
func decodeEvalCaseLines(filePath string, data []byte) ([]verifymodels.EvalCase, error) {
	cases := []verifymodels.EvalCase{}
	lines := strings.Split(string(data), "\n")
	for index, line := range lines {
		line = strings.TrimSuffix(line, evalCarriageReturnSuffix)
		if strings.TrimSpace(line) == "" {
			continue
		}
		evalCase, err := decodeEvalCaseLine(line)
		if err != nil {
			return nil, &EvalDecodeError{Path: filePath, Line: index + 1, Err: err}
		}
		evalCase.Line = index + 1
		cases = append(cases, evalCase)
	}
	return cases, nil
}

// decodeEvalCaseLine decodes one line as exactly one EvalCase object; unknown fields and trailing data are errors.
func decodeEvalCaseLine(line string) (verifymodels.EvalCase, error) {
	decoder := json.NewDecoder(strings.NewReader(line))
	decoder.DisallowUnknownFields()
	var evalCase verifymodels.EvalCase
	if err := decoder.Decode(&evalCase); err != nil {
		return verifymodels.EvalCase{}, err
	}
	var extraValue json.RawMessage
	if err := decoder.Decode(&extraValue); err != io.EOF {
		return verifymodels.EvalCase{}, errEvalLineHasTrailingData
	}
	return evalCase, nil
}

// errEvalLineHasTrailingData says a line holds more than one JSON value.
var errEvalLineHasTrailingData = errors.New("line holds more than one JSON value")
