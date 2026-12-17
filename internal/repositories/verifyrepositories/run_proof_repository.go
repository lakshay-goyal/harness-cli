package verifyrepositories

import (
	"encoding/json"
	"io/fs"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

type runProofRepository struct {
	fileStore types.FileStore
	redactor  types.EventRedactor
}

// NewRunProofRepository saves and loads runs/<run-id>/proof.json. The optional redactor removes secrets before writing.
func NewRunProofRepository(fileStore types.FileStore, redactor ...types.EventRedactor) types.RunProofRepository {
	repository := &runProofRepository{fileStore: fileStore}
	if len(redactor) > 0 {
		repository.redactor = redactor[0]
	}
	return repository
}

// SaveProofSheet writes the S06 proof sheet as two-space-indented JSON with a final newline. Secrets are redacted in
// a copy, so the caller's sheet is not changed.
func (repository *runProofRepository) SaveProofSheet(runID string, sheet *verifymodels.ProofSheet) error {
	if sheet == nil {
		return fs.ErrInvalid
	}
	if !sharedrepositories.IsSafeRunID(runID) {
		return &fs.PathError{Op: "save proof sheet", Path: runID, Err: fs.ErrInvalid}
	}
	redacted := repository.redactedSheet(sheet)
	data, err := json.MarshalIndent(redacted, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(sharedrepositories.RunProofPath(runID), append(data, '\n'))
}

// redactedSheet returns a copy of the proof sheet with its text fields redacted.
func (repository *runProofRepository) redactedSheet(sheet *verifymodels.ProofSheet) *verifymodels.ProofSheet {
	if repository.redactor == nil {
		return sheet
	}
	copied := *sheet
	copied.Product = repository.redactor.RedactText(copied.Product)
	copied.Framework = repository.redactor.RedactText(copied.Framework)
	copied.Rows = append([]verifymodels.ProofRow{}, sheet.Rows...)
	for index := range copied.Rows {
		copied.Rows[index].Label = repository.redactor.RedactText(copied.Rows[index].Label)
		copied.Rows[index].Detail = repository.redactor.RedactText(copied.Rows[index].Detail)
	}
	copied.Notes = append([]string{}, sheet.Notes...)
	for index := range copied.Notes {
		copied.Notes[index] = repository.redactor.RedactText(copied.Notes[index])
	}
	return &copied
}

// FindProofSheet reads runs/<run-id>/proof.json.
func (repository *runProofRepository) FindProofSheet(runID string) (*verifymodels.ProofSheet, error) {
	if !sharedrepositories.IsSafeRunID(runID) {
		return nil, &fs.PathError{Op: "find proof sheet", Path: runID, Err: fs.ErrInvalid}
	}
	data, err := repository.fileStore.ReadFile(sharedrepositories.RunProofPath(runID))
	if err != nil {
		return nil, err
	}
	var sheet verifymodels.ProofSheet
	if err := json.Unmarshal(data, &sheet); err != nil {
		return nil, err
	}
	return &sheet, nil
}
