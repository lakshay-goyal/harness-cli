package monitor_test

// Test helpers copied from the shared package tests, because a test can only use helpers of its own package.

// isJSONFalse reports whether a decoded JSON value is the boolean false.
func isJSONFalse(value any) bool {
	flag, isBool := value.(bool)
	return isBool && !flag
}
