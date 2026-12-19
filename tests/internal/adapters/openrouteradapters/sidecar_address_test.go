package openrouteradapters_test

import (
	"os"
	"strings"
	"testing"

	"harness_cli/internal/adapters/openrouteradapters"
)

// The sidecar hosts compare the address of the SDK's child process with Forge's own one (012 D100). A different text in
// a host would silently turn real helper costs into estimates.
func TestSidecarHostsKnowTheAddressForgeGivesThem(t *testing.T) {
	addressLines := map[string]string{
		"../../../../sidecars/typescript/src/telemetry_settings.ts":       `const forgeAddress = "` + openrouteradapters.APIBaseURL + `";`,
		"../../../../sidecars/python/forge_sidecar/telemetry_settings.py": `FORGE_ADDRESS = "` + openrouteradapters.APIBaseURL + `"`,
	}
	for path, addressLine := range addressLines {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if !strings.Contains(string(content), addressLine) {
			t.Errorf("%s does not contain %s", path, addressLine)
		}
	}
}
