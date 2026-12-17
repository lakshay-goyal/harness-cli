package verifyrepositories_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/storage"
)

type proofTestRedactor struct{}

func (proofTestRedactor) RedactText(text string) string {
	return strings.ReplaceAll(text, "sk-ant-secret-value", "[REDACTED]")
}

// m6: runs/<run-id>/proof.json is written with secrets redacted.
func TestProofSheetIsRedactedBeforeWriting(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := verifyrepositories.NewRunProofRepository(store, proofTestRedactor{})
	sheet := &verifymodels.ProofSheet{
		SchemaVersion: 1, Product: "product sk-ant-secret-value", Framework: "typescript", FrameworkSteps: 1,
		Rows:  []verifymodels.ProofRow{{ID: "full_run", Label: "full run", Status: verifymodels.ProofStatusPassed, Detail: "used sk-ant-secret-value"}},
		Notes: []string{"note sk-ant-secret-value"},
	}
	if err := repository.SaveProofSheet("run-proof", sheet); err != nil {
		t.Fatalf("SaveProofSheet: %v", err)
	}
	data, err := store.ReadFile("runs/run-proof/proof.json")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "sk-ant-secret-value") || !strings.Contains(string(data), "[REDACTED]") {
		t.Fatalf("proof.json = %s, want secret redacted", data)
	}
	if sheet.Product != "product sk-ant-secret-value" {
		t.Errorf("caller sheet was changed: %q", sheet.Product)
	}
}
