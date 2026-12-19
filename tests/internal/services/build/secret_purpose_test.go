package build_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// T7: each secret gets a purpose in plain words from its connector, and an unknown one names the step that uses it.
func TestSecretPurposesComeFromTheConnectorOrTheStep(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Secrets: []string{"GMAIL_USER", "GOOGLE_SHEETS_TOKEN", "MYSTERY_KEY"},
		Nodes: []designmodels.SpecNode{
			{ID: "send_mail", Kind: designmodels.NodeKindAction, Uses: "mcp:gmail/send_email"},
			{ID: "update_sheet", Kind: designmodels.NodeKindAction, Uses: "mcp:google-sheets/update_row"},
			{ID: "custom_step", Kind: designmodels.NodeKindAction, Uses: "mcp:custom-svc/call", Prompt: "Use MYSTERY_KEY to sign the request."},
		},
	}
	specService := &buildServiceFakeSpecService{callLog: &buildServiceCallLog{}, spec: spec}
	service := build.NewSecretEnvFileService(specService, buildrepositories.NewSecretEnvFileRepository(storage.NewMemoryFileStore()),
		types.SecretEnvFileSettings{}, testutil.DiscardLogger())

	result, err := service.WriteSecretEnvFiles(spec)

	if err != nil {
		t.Fatalf("WriteSecretEnvFiles: %v", err)
	}
	if result.Purpose["GMAIL_USER"] != "sends your email" {
		t.Errorf("GMAIL_USER purpose = %q, want \"sends your email\"", result.Purpose["GMAIL_USER"])
	}
	if !strings.Contains(result.Purpose["GOOGLE_SHEETS_TOKEN"], "Google Sheets") {
		t.Errorf("GOOGLE_SHEETS_TOKEN purpose = %q, want the Google Sheets connector purpose", result.Purpose["GOOGLE_SHEETS_TOKEN"])
	}
	if !strings.Contains(result.Purpose["MYSTERY_KEY"], "custom_step") {
		t.Errorf("MYSTERY_KEY purpose = %q, want the step custom_step", result.Purpose["MYSTERY_KEY"])
	}
	if result.OpenRouterKey != "Your OpenRouter key is already saved" {
		t.Errorf("OpenRouterKey = %q, want the saved-key line", result.OpenRouterKey)
	}
	encoded, err := json.Marshal(result)
	if err != nil || !strings.Contains(string(encoded), `"purpose"`) || !strings.Contains(string(encoded), `"openrouter_key"`) {
		t.Errorf("JSON = %s (%v), want purpose and openrouter_key", encoded, err)
	}
}

// F4: when a secret belongs to an unknown connector, the purpose names the step that uses it, not the connector.
func TestUnknownConnectorSecretPurposeNamesTheStep(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Secrets: []string{"CUSTOM_SVC_TOKEN"},
		Nodes: []designmodels.SpecNode{
			{ID: "call_custom", Kind: designmodels.NodeKindAction, Uses: "mcp:custom-svc/call"},
		},
	}
	specService := &buildServiceFakeSpecService{callLog: &buildServiceCallLog{}, spec: spec}
	service := build.NewSecretEnvFileService(specService, buildrepositories.NewSecretEnvFileRepository(storage.NewMemoryFileStore()),
		types.SecretEnvFileSettings{}, testutil.DiscardLogger())

	result, err := service.WriteSecretEnvFiles(spec)

	if err != nil {
		t.Fatalf("WriteSecretEnvFiles: %v", err)
	}
	if result.Purpose["CUSTOM_SVC_TOKEN"] != "used by step call_custom" {
		t.Errorf("purpose = %q, want the step ID call_custom", result.Purpose["CUSTOM_SVC_TOKEN"])
	}
}
