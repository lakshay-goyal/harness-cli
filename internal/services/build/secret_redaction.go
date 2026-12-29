package build

import (
	"bytes"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"unicode"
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
//
// Use this for COMPLETE texts that nobody cut: names (step, connector, operation), error codes, keys, run ids, and JSON
// that is parsed afterwards. It hides only whole values, so a name that looks like the start of a value (the connector
// "github" next to the value "github_pat_…") stays as it is. For text that may have been cut, use HideSecrets.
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

// SecretTextsInJSON returns the .env values plus the forms each one has inside a JSON string, for hiding them in text that
// is JSON. A quote is written as \", and json.Marshal also writes &, < and > as escapes such as \u0026.
func SecretTextsInJSON(secretValues []string) []string {
	secretTexts := append([]string{}, secretValues...)
	for _, secretValue := range secretValues {
		for _, escapeHTML := range []bool{false, true} {
			jsonForm := textInsideJSONString(secretValue, escapeHTML)
			if !slices.Contains(secretTexts, jsonForm) {
				secretTexts = append(secretTexts, jsonForm)
			}
		}
	}
	return secretTexts
}

// textInsideJSONString returns the text as it is written between the quotes of a JSON string.
func textInsideJSONString(text string, escapeHTML bool) string {
	var encodedText bytes.Buffer
	encoder := json.NewEncoder(&encodedText)
	encoder.SetEscapeHTML(escapeHTML)
	if err := encoder.Encode(text); err != nil {
		return text // cannot happen: a string always encodes
	}
	quotedText := strings.TrimSuffix(encodedText.String(), "\n")
	return quotedText[1 : len(quotedText)-1]
}

// HideSecrets is the way to hide .env values in text that Forge or a program may have CUT: messages, errors, payloads,
// records, stderr. For a complete text (names, codes, keys, JSON to parse) use RedactSecretValues, which never touches
// a name that only looks like the start of a value. First the
// start of a value that a cut left at the end of the text, then every whole value. Starts go first, so a short value
// inside a long one cannot leave the rest of the long one visible. Known gaps (very rare): a text cut right after a
// backslash, inside an emoji, or written in another Unicode form (for example "a" and a combining mark for "ä").
func HideSecrets(text string, secretTexts []string) string {
	return RedactSecretValues(RedactSecretStarts(text, secretTexts), secretTexts)
}

// RedactSecretStarts hides the start of a value when a text, a line or a JSON string ends in it: a program that cut a
// text (a failure message after 300 characters, a notification after 500) can leave only the first characters of a
// key. Only a start of at least minimumHiddenSecretStartLength characters that is shorter than the value counts.
func RedactSecretStarts(text string, secretTexts []string) string {
	text = RedactSecretStartsInJSON(text, secretTexts)
	for _, secretStart := range secretStartsLongestFirst(text, secretTexts) {
		text = strings.ReplaceAll(text, secretStart+"\n", sharedmodels.SecretRedactionMarker+"\n")
		if strings.HasSuffix(text, secretStart) {
			return strings.TrimSuffix(text, secretStart) + sharedmodels.SecretRedactionMarker
		}
	}
	return text
}

// RedactSecretStartsInJSON does the same in JSON text: a cut string ends at its closing quote, and the values are
// the JSON forms from SecretTextsInJSON.
func RedactSecretStartsInJSON(jsonText string, secretTexts []string) string {
	for _, secretStart := range secretStartsLongestFirst(jsonText, secretTexts) {
		jsonText = strings.ReplaceAll(jsonText, secretStart+`"`, sharedmodels.SecretRedactionMarker+`"`)
	}
	return jsonText
}

// secretStartsLongestFirst lists every start of every value that is in the text and may be hidden, longest first. A start of
// lower-case letters only is an ordinary word and stays (D72). A start that ends in a backslash is left out: a cut never
// lands inside an escape, and hiding it could break the JSON around it.
func secretStartsLongestFirst(text string, secretTexts []string) []string {
	secretStarts := []string{}
	for _, secretText := range secretTexts {
		characterCount := 0
		for byteIndex := range secretText {
			characterCount++
			if characterCount <= minimumHiddenSecretStartLength {
				continue
			}
			secretStart := secretText[:byteIndex]
			if !strings.Contains(text, secretStart) {
				break // no longer start can be in the text either, so a private key of 2,000 characters costs one search
			}
			if !strings.HasSuffix(secretStart, `\`) && !isOrdinaryWord(secretStart) {
				secretStarts = append(secretStarts, secretStart)
			}
		}
	}
	sort.Slice(secretStarts, func(first int, second int) bool {
		return utf8.RuneCountInString(secretStarts[first]) > utf8.RuneCountInString(secretStarts[second])
	})
	return secretStarts
}

// maxOrdinaryWordLength is the longest start of lower-case letters that counts as an ordinary word (D79). A longer one
// is hidden, because 13 letters in a row are far more likely a part of a password than a word.
const maxOrdinaryWordLength = 12

// isOrdinaryWord reports whether the text is nothing but lower-case letters and at most maxOrdinaryWordLength long, like
// "github" (D72, D79): such a start is a word, while a capital, a digit, a sign or a long run makes it look like a key.
func isOrdinaryWord(text string) bool {
	if utf8.RuneCountInString(text) > maxOrdinaryWordLength {
		return false
	}
	for _, character := range text {
		if !unicode.IsLower(character) {
			return false
		}
	}
	return true
}
