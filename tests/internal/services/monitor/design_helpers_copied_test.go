package monitor_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Test helpers copied from the design package tests, because a test can only use helpers of its own package.

// specDiagramFakeSpecService is a real SpecService whose SpecHash can be made to fail.
type specDiagramFakeSpecService struct {
	types.SpecService
	hashError error
}

// SpecHash returns the canned error, or the real hash when there is none.
func (service *specDiagramFakeSpecService) SpecHash(spec *designmodels.WorkflowSpec) (string, error) {
	if service.hashError != nil {
		return "", service.hashError
	}
	return service.SpecService.SpecHash(spec)
}

// testSpecPath is where the spec service tests keep the spec inside the store.
const testSpecPath = "spec.yaml"

// newTestSpecService builds a real spec service on top of any FileStore.
func newTestSpecService(fileStore types.FileStore) types.SpecService {
	specRepository := designrepositories.NewSpecRepository(fileStore)
	return design.NewSpecService(specRepository, testutil.DiscardLogger())
}

// loadTestdataSpec loads one test-data file through the real repository.
func loadTestdataSpec(t *testing.T, fileName string) *designmodels.WorkflowSpec {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, fileName, testSpecPath))
	spec, err := specRepository.FindSpec(testSpecPath)
	if err != nil {
		t.Fatalf("could not load %s: %v", fileName, err)
	}
	return spec
}

// loadSpecFromYAML loads a spec written as YAML text through the real repository.
func loadSpecFromYAML(t *testing.T, yamlText string) *designmodels.WorkflowSpec {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(newMemoryStoreWithText(t, testSpecPath, yamlText))
	spec, err := specRepository.FindSpec(testSpecPath)
	if err != nil {
		t.Fatalf("could not load the YAML text: %v", err)
	}
	return spec
}

// newMemoryStoreWithText returns a memory store holding the text at path.
func newMemoryStoreWithText(t *testing.T, path string, text string) *storage.MemoryFileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(path, []byte(text)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
	return fileStore
}
