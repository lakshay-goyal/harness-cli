package deploy_test

import (
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// Test helpers copied from the design package tests, because a test can only use helpers of its own package.

// testSpecPath is where the spec service tests keep the spec inside the store.
const testSpecPath = "spec.yaml"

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
