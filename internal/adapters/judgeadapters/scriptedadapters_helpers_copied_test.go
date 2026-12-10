package judgeadapters_test

// Test helpers copied from the scriptedadapters tests, because a test can only use helpers of its own package.

import (
	"bytes"
	"encoding/json"
	"testing"
)

// compactJSON removes the spaces from raw JSON so two encodings can be compared.
func compactJSON(t *testing.T, rawJSON []byte) string {
	t.Helper()
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, rawJSON); err != nil {
		t.Fatalf("could not compact %s: %v", rawJSON, err)
	}
	return compacted.String()
}
