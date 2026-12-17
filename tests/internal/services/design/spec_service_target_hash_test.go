package design_test

import (
	"testing"

	"harness_cli/internal/models/sharedmodels"
)

// pinnedSpecHashWithoutTarget is the hash x_posting_valid.yaml had before spec.target existed (slice 4, T1).
const pinnedSpecHashWithoutTarget = "4e29c763f64654078613dbed33c85f1b1cddb789acf7cffedf65dbd6f2576e54"

// T1 (S01-003): a spec without target keeps its old hash; a spec with a target hashes differently, and a change
// of the target changes the hash.
func TestSpecHashKeepsOldHashWithoutTargetAndChangesWithIt(t *testing.T) {
	oldSpec := loadTestdataSpec(t, "x_posting_valid.yaml")
	crewSpec := loadTestdataSpec(t, "x_posting_valid.yaml")
	crewSpec.Target = &sharedmodels.ProductTarget{Framework: "crewai"}
	n8nSpec := loadTestdataSpec(t, "x_posting_valid.yaml")
	n8nSpec.Target = &sharedmodels.ProductTarget{Framework: "n8n"}

	oldHash := hashSpecForTest(t, oldSpec)
	crewHash := hashSpecForTest(t, crewSpec)
	n8nHash := hashSpecForTest(t, n8nSpec)

	if oldHash != pinnedSpecHashWithoutTarget {
		t.Errorf("old spec hash = %s, want the unchanged %s", oldHash, pinnedSpecHashWithoutTarget)
	}
	if crewHash == oldHash || crewHash == n8nHash {
		t.Errorf("target did not change the hash: old %s crewai %s n8n %s", oldHash, crewHash, n8nHash)
	}
}
