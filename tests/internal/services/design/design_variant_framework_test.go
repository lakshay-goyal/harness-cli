package design_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
)

// A variant that was designed for another framework is refused before it becomes spec.yaml, so nothing is picked.
func TestAVariantForAnotherFrameworkIsNeverPicked(t *testing.T) {
	harness := newDesignTestHarness(t)
	saveIntentForFramework(t, harness, "n8n")
	designSaveThreeVariants(t, harness)
	specPath := "variants/" + designmodels.VariantLetterB + "/spec.yaml"
	repository := designrepositories.NewSpecRepository(harness.memoryStore)
	spec, err := repository.FindSpec(specPath)
	requireNoError(t, err, "loading the variant spec")
	spec.Target = &sharedmodels.ProductTarget{Framework: "python", Hosting: sharedmodels.HostingThisComputer}
	requireNoError(t, repository.SaveSpec(specPath, spec), "saving the variant spec")
	harness.saveVariantFilesForSpec(t, designmodels.VariantLetterB, 0.88, 0)

	err = harness.newService().PickVariant(designmodels.VariantLetterB)

	if err == nil || !strings.Contains(err.Error(), "expected n8n, found python in the picked variant") {
		t.Errorf("err = %v, want the two frameworks and the variant named", err)
	}
	designRequireNothingPicked(t, harness)
}
