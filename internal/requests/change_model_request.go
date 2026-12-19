package requests

import "harness_cli/internal/validators"

// ChangeModelRequest is the input of the /model slash command: the OpenRouter model the session switches to.
type ChangeModelRequest struct {
	Model string
}

// Validate checks the model id's shape and that OpenRouter serves its variant for chat. Whether the model exists
// is OpenRouter's answer, given on the next model call.
func (request ChangeModelRequest) Validate() error {
	if err := validators.RequireNotBlank(modelField, request.Model); err != nil {
		return err
	}
	return validateModelIdentifier(request.Model)
}
