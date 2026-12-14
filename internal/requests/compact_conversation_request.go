package requests

import "harness_cli/internal/validators"

// MaxCompactionFocusLength bounds the focus text of /compact, so it stays a short instruction.
const MaxCompactionFocusLength = 500

// CompactConversationRequest is the input of /compact: compact the conversation now. LosslessOnly runs only the
// steps that lose nothing (no model call); Focus tells the summary what to keep in most detail.
type CompactConversationRequest struct {
	LosslessOnly bool
	Focus        string
}

// Validate checks that the focus is one short line.
func (request CompactConversationRequest) Validate() error {
	if err := validators.RequireMaxLength("focus", request.Focus, MaxCompactionFocusLength); err != nil {
		return err
	}
	return validators.RequireSingleLine("focus", request.Focus)
}
