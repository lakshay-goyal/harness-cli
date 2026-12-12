package sharedmappers

import (
	"harness_cli/internal/dtos/shareddtos"
	"harness_cli/internal/models/sharedmodels"
)

// How a key is shown: its start (the "sk-or-v1-" prefix of an OpenRouter key) and its last characters.
const (
	loginProviderName       = "OpenRouter"
	maskedKeyShownPrefix    = 9
	maskedKeyShownSuffix    = 4
	maskedKeyHiddenMarker   = "…"
	shortKeyMask            = "…"
	minimumMaskableKeyRunes = maskedKeyShownPrefix + maskedKeyShownSuffix + 8
)

// ToLoginDTO turns saved credentials into what `forge login` prints.
func ToLoginDTO(credentials sharedmodels.Credentials) shareddtos.LoginDTO {
	return shareddtos.LoginDTO{
		Provider:  loginProviderName,
		MaskedKey: maskAPIKey(credentials.OpenRouterAPIKey),
		Model:     credentials.Model,
		Framework: credentials.Framework,
	}
}

// maskAPIKey shows the start and end of a long key, so the user can tell which key it is, and hides the rest.
// A short key is hidden whole: showing 13 of its characters would give most of it away.
func maskAPIKey(apiKey string) string {
	keyRunes := []rune(apiKey)
	if len(keyRunes) < minimumMaskableKeyRunes {
		return shortKeyMask
	}
	return string(keyRunes[:maskedKeyShownPrefix]) + maskedKeyHiddenMarker + string(keyRunes[len(keyRunes)-maskedKeyShownSuffix:])
}
