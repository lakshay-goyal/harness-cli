package shared

import (
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/validators"
)

// punctuationAroundAName is what can stand around a name in a sentence, such as "SLACK_BOT_TOKEN." or "`SLACK_BOT_TOKEN`".
const punctuationAroundAName = ".:!?()[]{}<>`*"

// marksAfterAName is what can close a name before the ":" or "=" of its own value, as in "`SLACK_BOT_TOKEN`: xoxb-…".
const marksAfterAName = ")]}>`*"

// credentialRequestWords are the words that make a question a request for a secret. Forge never asks for one: the
// build lists the credentials in .env and the user fills them in (feature 006).
var credentialRequestWords = []string{
	"password", "passcode", "api key", "api-key", "apikey", "access key", "secret", "token", "credential",
	"private key", "client id", "client secret", "login details", "sign-in details",
}

// AsksForCredential reports whether the text mentions a credential, ignoring case.
func AsksForCredential(text string) bool {
	lowerText := strings.ToLower(text)
	for _, word := range credentialRequestWords {
		if strings.Contains(lowerText, word) {
			return true
		}
	}
	return false
}

// HoldsKeyValue reports whether a text a person typed holds a key of a known shape, such as "xoxb-…", or "password: …".
// It is the one rule for a message in the chat, an answer of the interview and an answer Forge saves.
//
// "password: SMTP_PASSWORD" names the variable that holds the password, so such a "name: value" is not a key. The value
// of that variable can still follow it. The scanner's rule for random-looking text is left out on purpose, because it
// also hits harmless ids, such as the one in a link to a Google sheet.
func HoldsKeyValue(text string) bool {
	for _, rule := range newSecretPatternRules() {
		if rule.ruleID == sharedmodels.SecretRuleCredentialAssignment {
			if holdsAssignedKey(rule, text) {
				return true
			}
			continue
		}
		if len(findPatternMatches(rule, text)) > 0 {
			return true
		}
	}
	return false
}

// holdsAssignedKey reports whether any "name: value" of the text has a value that is not a variable name. After a
// variable name it looks again from that name on, so "token: SLACK_BOT_TOKEN = xoxb-…" is found. The text gets shorter
// every time, so the loop ends.
func holdsAssignedKey(rule secretPatternRule, text string) bool {
	for {
		matches := findPatternMatches(rule, text)
		if len(matches) == 0 {
			return false
		}
		value := text[matches[0].Start:matches[0].End]
		name := strings.Trim(value, punctuationAroundAName)
		if !looksLikeVariableName(name) {
			return true
		}
		_, textAfterName, _ := strings.Cut(text[matches[0].Start:], name)
		text = name + strings.TrimLeft(textAfterName, marksAfterAName)
	}
}

// looksLikeVariableName reports whether a name is written like an environment variable: capital letters with an
// underscore, such as SMTP_PASSWORD.
func looksLikeVariableName(name string) bool {
	isUpperCase := name == strings.ToUpper(name)
	return isUpperCase && strings.Contains(name, "_") && validators.IsEnvironmentName(name)
}

// HoldsCredential reports whether a question and its answer must never be written to disk: the question asks for a
// credential, or the question or an answer holds a key.
func HoldsCredential(questionText string, answers []string) bool {
	if AsksForCredential(questionText) || HoldsKeyValue(questionText) {
		return true
	}
	for _, answer := range answers {
		if HoldsKeyValue(answer) {
			return true
		}
	}
	return false
}
