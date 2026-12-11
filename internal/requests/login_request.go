package requests

import "harness_cli/internal/validators"

// apiKeyField is the field name used in ErrInvalidInput for the key.
const apiKeyField = "api key"

// maxAPIKeyLength is far above OpenRouter's 73 characters, and stops a pasted file from being sent as a key.
const maxAPIKeyLength = 256

// LoginRequest is the input of `forge login`: the user's own OpenRouter API key.
type LoginRequest struct {
	APIKey string
}

// Validate checks the key's shape only. Whether OpenRouter accepts it is checked by the login service.
func (request LoginRequest) Validate() error {
	if err := validators.RequireNotBlank(apiKeyField, request.APIKey); err != nil {
		return err
	}
	if err := validators.RequireNoWhitespace(apiKeyField, request.APIKey); err != nil {
		return err
	}
	if err := validators.RequireMaxLength(apiKeyField, request.APIKey, maxAPIKeyLength); err != nil {
		return err
	}
	return nil
}
