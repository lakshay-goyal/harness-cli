package requests

import (
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/validators"
)

// apiKeyField is the field name used in ErrInvalidInput for the key.
const apiKeyField = "api key"

// maxAPIKeyLength is far above OpenRouter's 73 characters, and stops a pasted file from being sent as a key.
const maxAPIKeyLength = 256

// modelField is the field name used in ErrInvalidInput for the model.
const modelField = "model"

// maxModelLength is far above OpenRouter's longest model id ("deepseek/deepseek-v4.1-flash" is 28).
const maxModelLength = 120

// modelVariantSeparator starts a model id's variant suffix, as in "deepseek/deepseek-r1:free".
const modelVariantSeparator = ":"

// nonChatModelVariants are the variant suffixes OpenRouter refuses on its chat endpoint (HTTP 404 "cannot be used
// with the chat/completions endpoint"). Chat variants such as ":free", ":nitro", ":floor", ":online", ":thinking",
// ":extended" and ":exacto" are fine.
var nonChatModelVariants = []string{"batch"}

// nonChatModelVariantReason is why a model id with a non-chat variant is refused.
const nonChatModelVariantReason = "OpenRouter does not serve this variant for chat"

// frameworkField is the field name used in ErrInvalidInput for the framework.
const frameworkField = "framework"

// LoginRequest is the input of `forge login`: the user's own OpenRouter API key and, optionally, the OpenRouter
// model the forge agent uses (blank means sharedmodels.DefaultAgentModel) and the framework Forge builds
// workflows with (blank means typescript). Only the first login of a project uses the framework.
type LoginRequest struct {
	APIKey    string
	Model     string
	Framework string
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
	if err := validateLoginModel(request.Model); err != nil {
		return err
	}
	if request.Framework == "" {
		return nil
	}
	return validators.RequireOneOf(frameworkField, request.Framework, intakemodels.FrameworkOptions())
}

// validateLoginModel checks the model's shape; a blank model means the default and is fine.
func validateLoginModel(model string) error {
	if model == "" {
		return nil
	}
	return validateModelIdentifier(model)
}

// validateModelIdentifier checks a model id: not too long, only model-id characters, and a variant OpenRouter
// serves for chat. `forge login`, the login box and /model all use it.
func validateModelIdentifier(model string) error {
	if err := validators.RequireMaxLength(modelField, model, maxModelLength); err != nil {
		return err
	}
	if err := validators.RequireModelIdentifier(modelField, model); err != nil {
		return err
	}
	return validators.RequireNoRefusedSuffix(modelField, model, modelVariantSeparator, nonChatModelVariants, nonChatModelVariantReason)
}
