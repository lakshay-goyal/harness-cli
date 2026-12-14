package design_test

import (
	"testing"

	"harness_cli/internal/testutil"
)

// specTestdataFileNames are the 25 files of S05 §4.6.
var specTestdataFileNames = []string{
	"x_posting_valid.yaml",
	"x_posting_valid_reordered.yaml",
	"x_posting_v2_linkedin.yaml",
	"broken_empty.yaml",
	"broken_not_yaml.yaml",
	"broken_two_documents.yaml",
	"broken_unknown_field.yaml",
	"broken_version.yaml",
	"broken_duplicate_node_id.yaml",
	"broken_unknown_kind.yaml",
	"broken_unknown_effect.yaml",
	"broken_missing_kind_fields.yaml",
	"broken_bindings.yaml",
	"broken_edge_unknown_node.yaml",
	"broken_field_values.yaml",
	"lint_l0_01_cycle.yaml",
	"lint_l0_01_unreachable.yaml",
	"lint_l0_02_binding_not_upstream.yaml",
	"lint_l0_02_unknown_field.yaml",
	"lint_l0_03_external_write_unprotected.yaml",
	"lint_l0_04_missing_human_gate.yaml",
	"lint_l0_05_literal_secret.yaml",
	"lint_l0_06_rate_limit_unknown_claim.yaml",
	"lint_l0_07_criterion_uncovered.yaml",
	"lint_l0_09_egress_undeclared.yaml",
}

// T01 (R25): every file of the §4.6 table loads through testutil.SpecTestdata.
func TestSpecTestdataHasEveryFileOfTheTable(t *testing.T) {
	expectedFileCount := 25

	loadedCount := 0
	for _, fileName := range specTestdataFileNames {
		if len(testutil.SpecTestdata(t, fileName)) > 0 {
			loadedCount++
		}
	}

	if len(specTestdataFileNames) != expectedFileCount {
		t.Fatalf("expected %d names in the table, got %d", expectedFileCount, len(specTestdataFileNames))
	}
	if loadedCount != expectedFileCount {
		t.Errorf("expected %d non-empty files, got %d", expectedFileCount, loadedCount)
	}
}
