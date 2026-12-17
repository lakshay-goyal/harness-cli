package definitions

import (
	"regexp"
	"strings"
)

// todoPlaceholderPattern matches a TODO marker as a placeholder, not the word inside real text.
var todoPlaceholderPattern = regexp.MustCompile(`(?i)\btodo\s*:`)

// promptStubPlaceholderPattern matches the unwritten prompt stub made by PromptStubText.
var promptStubPlaceholderPattern = regexp.MustCompile(`^Write the prompt for [^\s]+ here\.$`)

// IsPlaceholderText reports whether text is placeholder text a model left in a setting or product parameter.
// Ordinary prose that mentions a TODO list or a URL containing "todo" is not a placeholder.
func IsPlaceholderText(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	lowered := strings.ToLower(trimmed)
	if lowered == "todo" || lowered == "fixme" || todoPlaceholderPattern.MatchString(trimmed) || promptStubPlaceholderPattern.MatchString(trimmed) {
		return true
	}
	for _, marker := range []string{"placeholder", "changeme", "change_me", "your_", "<your", "replace_me", "fixme", "lorem ipsum"} {
		if strings.Contains(lowered, marker) {
			return true
		}
	}
	for _, marker := range []string{"Use the Forge prompt ", "// Forge: write the ", "Forge: the n8n chain took its prompt from the previous node", "is not implemented in n8n yet"} {
		if strings.Contains(trimmed, marker) {
			return true
		}
	}
	return strings.HasPrefix(trimmed, "...")
}

// IsSecretValue reports whether a value looks like a literal credential, key or token.
func IsSecretValue(text string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(text))
	if trimmed == "" {
		return false
	}
	for _, token := range strings.Fields(trimmed) {
		token = strings.Trim(token, "\"'`()[]{}<>,:;")
		for _, prefix := range []string{"sk-", "sk_", "ghp_", "gho_", "github_pat_", "aiza", "akia", "xoxb-", "xoxp-", "-----begin"} {
			if strings.HasPrefix(token, prefix) {
				return true
			}
		}
	}
	for _, marker := range []string{"api_key=", "apikey=", "password=", "passwd=", "secret=", "token=", "bearer "} {
		if strings.Contains(trimmed, marker) {
			return true
		}
	}
	return false
}
