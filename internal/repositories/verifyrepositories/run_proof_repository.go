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
}

// NewRunProofRepository saves and loads runs/<run-id>/proof.json.
func NewRunProofRepository(fileStore types.FileStore) types.RunProofRepository {
	return &runProofRepository{fileStore: fileStore}
}

// SaveProofSheet writes the S06 proof sheet as two-space-indented JSON with a final newline.
func (repository *runProofRepository) SaveProofSheet(runID string, sheet *verifymodels.ProofSheet) error {
	if sheet == nil {
		return fs.ErrInvalid
	}
	if !sharedrepositories.IsSafeRunID(runID) {
		return &fs.PathError{Op: "save proof sheet", Path: runID, Err: fs.ErrInvalid}
	}
	data, err := json.MarshalIndent(sheet, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(sharedrepositories.RunProofPath(runID), append(data, '\n'))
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
