package sidecar_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/types"
)

// T4: the Go client reads the optional unavailable code, and an older helper without the field stays usable.
func TestHelloDecodesOptionalUnavailableCode(t *testing.T) {
	testCases := []struct {
		name      string
		helloJSON string
		wantCode  string
	}{
		{name: "sdk not installed", helloJSON: `{"protocol_version":1,"language":"typescript","sdk_version":"","capabilities":[],"unavailable":{"code":"sdk_not_installed"}}`, wantCode: "sdk_not_installed"},
		{name: "sdk incomplete", helloJSON: `{"protocol_version":1,"language":"typescript","sdk_version":"","capabilities":[],"unavailable":{"code":"sdk_incomplete"}}`, wantCode: "sdk_incomplete"},
		{name: "missing field", helloJSON: `{"protocol_version":1,"language":"typescript","sdk_version":"","capabilities":[]}`, wantCode: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newFakeProcessSpec(t, fakeHelloResultEnvName+"="+testCase.helloJSON)

			client := startFakeSidecar(t, spec, types.Handlers{})
			hello := client.Hello()

			gotCode := ""
			if hello.Unavailable != nil {
				gotCode = hello.Unavailable.Code
			}
			if gotCode != testCase.wantCode {
				t.Errorf("unavailable code = %q, want %q", gotCode, testCase.wantCode)
			}
		})
	}
}

// T4: the hello result schema allows the optional unavailable object with only the two codes.
func TestHelloResultSchemaHasOptionalUnavailableCodes(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "sidecars", "protocol", "schemas", "sidecar.hello.result.schema.json"))
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal(content, &schema); err != nil {
		t.Fatalf("schema is not JSON: %v", err)
	}
	required, _ := schema["required"].([]any)
	for _, field := range required {
		if field == "unavailable" {
			t.Error("unavailable must be optional, not required")
		}
	}
	properties, _ := schema["properties"].(map[string]any)
	unavailable, found := properties["unavailable"].(map[string]any)
	if !found {
		t.Fatal("schema has no unavailable property")
	}
	codeProperty, _ := unavailable["properties"].(map[string]any)["code"].(map[string]any)
	encoded, err := json.Marshal(codeProperty["enum"])
	if err != nil {
		t.Fatalf("marshal unavailable code enum: %v", err)
	}
	if !strings.Contains(string(encoded), "sdk_not_installed") || !strings.Contains(string(encoded), "sdk_incomplete") {
		t.Errorf("unavailable code enum = %s, want both codes", encoded)
	}
	if strings.Contains(string(content), "does not support agent.run") {
		t.Error("schema text still speaks of does not support")
	}
}
