package build

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"

	"harness_cli/internal/models/sharedmodels"
)

// minimumRedactedSecretLength keeps a one- or two-character value from blanking out every matching letter.
const minimumRedactedSecretLength = 3

// RedactSecretValues replaces every given secret value (the filled .env values a run received, feature 006) with the
// redaction marker, so a program that echoes a credential never puts it in a saved file or the terminal. Longer
// values go first, so a value that contains another is hidden whole. Simulate and deploy both use it.
func RedactSecretValues(text string, secretValues []string) string {
	sortedValues := append([]string{}, secretValues...)
	sort.Slice(sortedValues, func(first int, second int) bool { return len(sortedValues[first]) > len(sortedValues[second]) })
	for _, value := range sortedValues {
		if len(value) < minimumRedactedSecretLength {
			continue
		}
		text = strings.ReplaceAll(text, value, sharedmodels.SecretRedactionMarker)
	}
	return text
}

// SecretTextsInJSON returns the .env values plus the form each one has inside a JSON string (a quote is written as \"),
// for hiding them in text that is JSON.
func SecretTextsInJSON(secretValues []string) []string {
	secretTexts := append([]string{}, secretValues...)
	for _, secretValue := range secretValues {
		var encodedValue bytes.Buffer
		encoder := json.NewEncoder(&encodedValue)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(secretValue); err != nil {
			continue // a string always encodes; the plain value is in the list already
		}
		quotedValue := strings.TrimSuffix(encodedValue.String(), "\n")
		secretTexts = append(secretTexts, quotedValue[1:len(quotedValue)-1])
	}
	return secretTexts
}
