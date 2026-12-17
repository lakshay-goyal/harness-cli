package migrations_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"harness_cli/internal/migrations"
	"harness_cli/internal/models/researchmodels"
)

// fixtureBytes reads a migration fixture under tests/fixtures.
func fixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("../../fixtures/" + name)
	if err != nil {
		t.Fatalf("reading fixture %s failed: %v", name, err)
	}
	return data
}

// F06: the version-1 claims fixture upgrades to fact, meaning-compatible v2 lines.
func TestUpgradeClaimsMigratesTheV1Fixture(t *testing.T) {
	upgraded, err := migrations.UpgradeClaims(fixtureBytes(t, "claims_v1.json"))

	if err != nil {
		t.Fatalf("expected the old claims fixture to upgrade, got %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(upgraded)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected one upgraded claim line, got %d", len(lines))
	}
	var claim researchmodels.Claim
	if err := json.Unmarshal([]byte(lines[0]), &claim); err != nil {
		t.Fatalf("upgraded claim is not a claim: %v\n%s", err, lines[0])
	}
	if claim.SchemaVersion != researchmodels.CurrentClaimSchemaVersion || claim.Fact == "" || claim.Meaning != "" {
		t.Errorf("expected version %d, fact from old claim and empty meaning, got %+v", researchmodels.CurrentClaimSchemaVersion, claim)
	}
	if strings.Contains(lines[0], `"claim"`) {
		t.Errorf("expected the old claim field to be gone, got %s", lines[0])
	}
}

// F06/S04-039: the version-1 facet output fixture upgrades to v2 claims.
func TestUpgradeFacetOutputMigratesTheV1Fixture(t *testing.T) {
	upgraded, err := migrations.UpgradeFacetOutput(fixtureBytes(t, "facet_output_v1.json"))

	if err != nil {
		t.Fatalf("expected the old facet output fixture to upgrade, got %v", err)
	}
	var output researchmodels.FacetOutput
	if err := json.Unmarshal(upgraded, &output); err != nil {
		t.Fatalf("upgraded facet output is not JSON: %v\n%s", err, upgraded)
	}
	if output.SchemaVersion != researchmodels.CurrentFacetOutputSchemaVersion {
		t.Errorf("expected facet output version %d, got %d", researchmodels.CurrentFacetOutputSchemaVersion, output.SchemaVersion)
	}
	if len(output.Claims) != 1 || output.Claims[0].Fact == "" || output.Claims[0].Meaning != "" || output.Claims[0].SchemaVersion != researchmodels.CurrentClaimSchemaVersion {
		t.Errorf("expected the staged claim upgraded with its fact, got %+v", output.Claims)
	}
	if strings.Contains(string(upgraded), `"claim"`) {
		t.Errorf("expected the old claim field to be gone, got %s", upgraded)
	}
}
