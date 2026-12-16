package sharedrepositories_test

import (
	"bytes"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"

	"harness_cli/internal/models/sharedmodels"
)

// T6: an old (version 2) state.json loads, its build cost moves to its own legacy field and the new total starts at 0.
func TestUpgradeProjectStateMovesTheOldBuildCostToTheLegacyField(t *testing.T) {
	state := upgradeAndDecode(t, []byte(versionTwoStateExample))

	if state.SchemaVersion != 3 || sharedmodels.CurrentProjectStateSchemaVersion != 3 {
		t.Errorf("expected schema version 3, got file %d and current %d", state.SchemaVersion, sharedmodels.CurrentProjectStateSchemaVersion)
	}
	if state.LegacyBuildCostUSD != 0.42 || state.BuildCostUSD != 0 || state.UnknownCostTokens != 0 {
		t.Errorf("expected legacy 0.42, new cost 0 and no unknown tokens, got %+v", state)
	}
	if state.Name != "demo" || len(state.Gates) != 1 {
		t.Errorf("expected the rest of the state kept, got %+v", state)
	}
}

// T6: a version 1 file goes through every step and ends with a zero legacy cost.
func TestUpgradeProjectStateFromVersionOneEndsWithNoLegacyCost(t *testing.T) {
	state := upgradeAndDecode(t, versionOneState("research"))

	if state.SchemaVersion != 3 || state.LegacyBuildCostUSD != 0 || state.BuildCostUSD != 0 {
		t.Errorf("expected version 3 and no cost, got %+v", state)
	}
}

// T6: a version 3 file passes through byte for byte, so a new cost is never moved into the legacy field.
func TestUpgradeProjectStateLeavesVersionThreeUnchanged(t *testing.T) {
	data := []byte(`{"schema_version": 3, "name": "demo", "build_cost_usd": 1.5, "legacy_build_cost_usd": 0.42, "unknown_cost_tokens": 900}`)

	upgradedData, err := sharedrepositories.UpgradeProjectState(data)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !bytes.Equal(upgradedData, data) {
		t.Errorf("expected the bytes unchanged, got\n%s", upgradedData)
	}
}

// T6: a version 2 file whose build_cost_usd is not a number is corrupt, not silently zero.
func TestUpgradeProjectStateRejectsAVersionTwoFileWithABadBuildCost(t *testing.T) {
	data := []byte(`{"schema_version": 2, "name": "demo", "phase": "intake", "phases": {}, "gates": [], "build_cost_usd": "lots"}`)

	_, err := sharedrepositories.UpgradeProjectState(data)

	_ = requireProjectStateCorrupt(t, err)
}
