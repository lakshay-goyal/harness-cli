package build_test

import (
	"encoding/json"
	"testing"
)

// Test helpers copied from the shared package tests, because a test can only use helpers of its own package.

// requireMarshalJSON encodes a test value as JSON and stops the test when that fails.
func requireMarshalJSON(t *testing.T, value any) []byte {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return encoded
}

// isJSONFalse reports whether a decoded JSON value is the boolean false.
func isJSONFalse(value any) bool {
	flag, isBool := value.(bool)
	return isBool && !flag
}
