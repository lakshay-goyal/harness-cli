package openrouteradapters

import "strings"

// Pieces of model ids.
const (
	anthropicModelPrefix   = "claude-"
	openRouterAnthropicOrg = "anthropic/"
	providerSeparator      = "/"
	modelIDPartSeparator   = "-"
	dateSuffixLength       = 8 // a snapshot date such as 20250929
)

// ToOpenRouterModel turns a Forge model id into the id OpenRouter expects.
//
//	claude-opus-5-5            → anthropic/claude-opus-5.5
//	claude-sonnet-4-5-20250929 → anthropic/claude-sonnet-4.5   (the snapshot date is dropped)
//	anthropic/claude-opus-5.5  → anthropic/claude-opus-5.5     (already an OpenRouter id)
//	openai/gpt-5               → openai/gpt-5
//
// A blank id stays blank, so the sidecar still reports a missing model.
func ToOpenRouterModel(model string) string {
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel == "" || strings.Contains(trimmedModel, providerSeparator) {
		return trimmedModel
	}
	if !strings.HasPrefix(trimmedModel, anthropicModelPrefix) {
		return trimmedModel
	}
	return openRouterAnthropicOrg + dottedVersion(trimmedModel)
}

// dottedVersion drops a snapshot date and joins a two-number version with a dot: claude-opus-5-5 → claude-opus-5.5.
func dottedVersion(model string) string {
	parts := strings.Split(model, modelIDPartSeparator)
	lastPart := parts[len(parts)-1]
	if len(lastPart) == dateSuffixLength && isAllDigits(lastPart) {
		parts = parts[:len(parts)-1]
	}
	if len(parts) < 3 {
		return strings.Join(parts, modelIDPartSeparator)
	}
	majorVersion := parts[len(parts)-2]
	minorVersion := parts[len(parts)-1]
	if !isAllDigits(majorVersion) || !isAllDigits(minorVersion) {
		return strings.Join(parts, modelIDPartSeparator)
	}
	name := strings.Join(parts[:len(parts)-2], modelIDPartSeparator)
	return name + modelIDPartSeparator + majorVersion + "." + minorVersion
}

// isAllDigits reports whether text is one or more characters 0 to 9.
func isAllDigits(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}
