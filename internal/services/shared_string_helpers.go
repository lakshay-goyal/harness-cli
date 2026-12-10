package services

// containsUpdateText reports whether a list holds a value.
func containsUpdateText(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// isOneOf reports whether value is in the list of known values.
func isOneOf(value string, knownValues []string) bool {
	for _, knownValue := range knownValues {
		if value == knownValue {
			return true
		}
	}
	return false
}
