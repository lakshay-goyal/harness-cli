package verifyrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/storage"
)

// AcceptanceRepository reads and appends acceptance labels. Nothing else (simulation files are read by
// SimulationOutputReader).
type AcceptanceRepository interface {
	// FindAcceptanceLabels reads every label in file order. A missing file gives an empty list;
	// a bad line gives *AcceptanceDecodeError.
	FindAcceptanceLabels() ([]verifymodels.AcceptanceLabel, error)
	// AppendAcceptanceLabels adds all labels in one AppendFile call. An empty list makes no call.
	AppendAcceptanceLabels(labels []verifymodels.AcceptanceLabel) error
}

// AcceptanceDecodeError marks a file or line that is not valid. Line 0 means the whole file.
type AcceptanceDecodeError struct {
	Path string
	Line int
	Err  error
}

// Error says where and why the labels file is not valid.
func (decodeError *AcceptanceDecodeError) Error() string {
	if decodeError.Line == 0 {
		return fmt.Sprintf("%s: %v", decodeError.Path, decodeError.Err)
	}
	return fmt.Sprintf("%s: line %d: %v", decodeError.Path, decodeError.Line, decodeError.Err)
}

// Unwrap returns the underlying error.
func (decodeError *AcceptanceDecodeError) Unwrap() error { return decodeError.Err }

type acceptanceRepository struct {
	forgeFileStore storage.FileStore
}

// NewAcceptanceRepository creates an AcceptanceRepository on the .forge store.
func NewAcceptanceRepository(forgeFileStore storage.FileStore) AcceptanceRepository {
	return &acceptanceRepository{forgeFileStore: forgeFileStore}
}

// FindAcceptanceLabels reads and strictly decodes every line of the labels file.
func (repository *acceptanceRepository) FindAcceptanceLabels() ([]verifymodels.AcceptanceLabel, error) {
	data, err := repository.forgeFileStore.ReadFile(verifymodels.AcceptanceLabelsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return []verifymodels.AcceptanceLabel{}, nil
	}
	if err != nil {
		return nil, err
	}

	labels := []verifymodels.AcceptanceLabel{}
	lines := bytes.Split(data, []byte("\n"))
	for index, line := range lines {
		isLastPiece := index == len(lines)-1
		if isLastPiece && len(line) == 0 {
			continue // the empty piece after the final newline
		}
		label, err := decodeAcceptanceLabelLine(bytes.TrimSuffix(line, []byte("\r")))
		if err != nil {
			return nil, &AcceptanceDecodeError{Path: verifymodels.AcceptanceLabelsFile, Line: index + 1, Err: err}
		}
		labels = append(labels, label)
	}
	return labels, nil
}

// AppendAcceptanceLabels writes one compact JSON line per label, all in one AppendFile call.
func (repository *acceptanceRepository) AppendAcceptanceLabels(labels []verifymodels.AcceptanceLabel) error {
	if len(labels) == 0 {
		return nil
	}
	var allLines bytes.Buffer
	for _, label := range labels {
		lineBytes, err := json.Marshal(label)
		if err != nil {
			return err
		}
		allLines.Write(lineBytes)
		allLines.WriteByte('\n')
	}
	return repository.forgeFileStore.AppendFile(verifymodels.AcceptanceLabelsFile, allLines.Bytes())
}

// decodeAcceptanceLabelLine decodes one line, refusing unknown fields and other schema versions.
func decodeAcceptanceLabelLine(line []byte) (verifymodels.AcceptanceLabel, error) {
	if strings.TrimSpace(string(line)) == "" {
		return verifymodels.AcceptanceLabel{}, errors.New("blank line")
	}
	decoder := json.NewDecoder(bytes.NewReader(line))
	decoder.DisallowUnknownFields()
	var label verifymodels.AcceptanceLabel
	if err := decoder.Decode(&label); err != nil {
		return verifymodels.AcceptanceLabel{}, err
	}
	if decoder.More() {
		return verifymodels.AcceptanceLabel{}, errors.New("more than one JSON value on the line")
	}
	if label.SchemaVersion != verifymodels.CurrentAcceptanceLabelSchemaVersion {
		return verifymodels.AcceptanceLabel{}, verifyerrors.NewErrAcceptanceLabelVersionUnsupported(label.SchemaVersion)
	}
	return label, nil
}
