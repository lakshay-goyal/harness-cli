package build

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/models/sharedmodels"
)

// minimumRedactedSecretLength keeps a one- or two-character value from blanking out every matching letter.
const minimumRedactedSecretLength = 3

// minimumHiddenSecretStartLength is the shortest start of a value (in characters) that is hidden at the end of a cut
// text. Shorter starts are ordinary text: five letters of a key tell nothing and would hide real words.
const minimumHiddenSecretStartLength = 6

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

// RedactSecretStarts hides the start of a value when the text ends in it: a program that cut a text (a failure message
// after 300 characters, a notification after 500) can leave only the first characters of a key. Only a start of at least
// minimumHiddenSecretStartLength characters that is shorter than the value counts, and only at the very end of the text.
func RedactSecretStarts(text string, secretTexts []string) string {
	for _, secretStart := range secretStartsLongestFirst(secretTexts) {
		if strings.HasSuffix(text, secretStart) {
			return strings.TrimSuffix(text, secretStart) + sharedmodels.SecretRedactionMarker
		}
	}
	return text
}

// RedactSecretStartsInJSON does the same in JSON text: a cut string ends at its closing quote, and the values are
// the JSON forms from SecretTextsInJSON.
func RedactSecretStartsInJSON(jsonText string, secretTexts []string) string {
	for _, secretStart := range secretStartsLongestFirst(secretTexts) {
		jsonText = strings.ReplaceAll(jsonText, secretStart+`"`, sharedmodels.SecretRedactionMarker+`"`)
	}
	return jsonText
}

// secretStartsLongestFirst lists every start of every value that may be hidden, longest first. A start that ends in a
// backslash is left out: a cut never lands inside an escape, and hiding it could break the JSON around it.
func secretStartsLongestFirst(secretTexts []string) []string {
	secretStarts := []string{}
	for _, secretText := range secretTexts {
		characterCount := 0
		for byteIndex := range secretText {
			if characterCount >= minimumHiddenSecretStartLength && !strings.HasSuffix(secretText[:byteIndex], `\`) {
				secretStarts = append(secretStarts, secretText[:byteIndex])
			}
			characterCount++
		}
	}
	sort.Slice(secretStarts, func(first int, second int) bool {
		return utf8.RuneCountInString(secretStarts[first]) > utf8.RuneCountInString(secretStarts[second])
	})
	return secretStarts
}
