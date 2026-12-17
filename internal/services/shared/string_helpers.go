package shared

import "strings"

// ContainsUpdateText reports whether a list holds a value.
func ContainsUpdateText(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// IsOneOf reports whether value is in the list of known values.
func IsOneOf(value string, knownValues []string) bool {
	for _, knownValue := range knownValues {
		if value == knownValue {
			return true
		}
	}
	return false
}

// HasAnyText reports whether text contains one of the phrases.
func HasAnyText(text string, phrases []string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}
