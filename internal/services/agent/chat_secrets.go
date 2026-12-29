package agent

import (
	"bytes"
	"encoding/json"
	"errors"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// opaqueReasoningFields hold text that only the provider can read. It looks random, so the scanner would take it for a key.
var opaqueReasoningFields = []string{"data", "signature", "id"}

// errNotOneJSONValue means that a text is not JSON, or more than one JSON value.
var errNotOneJSONValue = errors.New("the text is not one JSON value")

// secretHider hides the secrets of one saved copy of a chat.
type secretHider struct {
	knownSecrets []string // the values of .env and the saved API key, plain and as written inside JSON
	scanner      types.SecretScanner
}

// newSecretHider reads the secrets Forge knows. When they cannot be read, nothing may be saved.
func (service *chatService) newSecretHider() (secretHider, error) {
	knownSecrets := []string{}
	if service.dependencies.SecretEnvFileService != nil {
		secretEnvironment, err := service.dependencies.SecretEnvFileService.SecretEnvironment()
		if err != nil {
			return secretHider{}, err
		}
		knownSecrets = append(knownSecrets, secretEnvironment.SecretValues...)
	}
	if service.dependencies.SavedAPIKey != nil {
		apiKey, err := service.dependencies.SavedAPIKey()
		var notLoggedInError *sharederrors.ErrNotLoggedIn
		if err != nil && !errors.As(err, &notLoggedInError) {
			return secretHider{}, err
		}
		knownSecrets = append(knownSecrets, apiKey)
	}
	return secretHider{knownSecrets: build.SecretTextsInJSON(knownSecrets), scanner: service.dependencies.SecretScanner}, nil
}

// withoutSecrets returns the chat with every secret hidden. The messages are copies, so the running conversation keeps its
// texts.
func (hider secretHider) withoutSecrets(chat agentmodels.Chat) agentmodels.Chat {
	chat.Title = ShortenToOneLine(hider.hide(chat.Title), maxChatTitleLength)
	chat.LastPrompt = ShortenToOneLine(hider.hide(chat.LastPrompt), maxChatTitleLength)
	for messageIndex := range chat.Messages {
		message := &chat.Messages[messageIndex]
		message.Content = hider.hide(message.Content)
		message.ReasoningDetails = hider.reasoningWithoutSecrets(message.ReasoningDetails)
		for callIndex := range message.ToolCalls {
			message.ToolCalls[callIndex].Arguments = hider.hideInArguments(message.ToolCalls[callIndex].Arguments)
		}
	}
	return chat
}

// hide replaces every secret in a text: first the ones Forge knows, then everything that looks like one.
func (hider secretHider) hide(text string) string {
	return shared.RedactText(build.HideSecrets(text, hider.knownSecrets), hider.scanner)
}

// hideInArguments hides the secrets in tool arguments. They must stay valid JSON, so when hiding breaks them, all of them
// are left out.
func (hider secretHider) hideInArguments(arguments string) string {
	plainArguments, err := withPlainEscapes([]byte(arguments))
	if err != nil {
		return emptyToolArguments
	}
	hidden := hider.hide(plainArguments)
	if !json.Valid([]byte(hidden)) {
		return emptyToolArguments
	}
	return hidden
}

// reasoningWithoutSecrets returns the reasoning blocks of an answer, or nothing when one of them holds a secret. A provider
// checks that the blocks of an answer come back complete and unchanged, so a part of them would be refused.
func (hider secretHider) reasoningWithoutSecrets(reasoningDetails json.RawMessage) json.RawMessage {
	if len(reasoningDetails) == 0 {
		return nil
	}
	wholeText, err := withPlainEscapes(reasoningDetails)
	if err != nil || build.HideSecrets(wholeText, hider.knownSecrets) != wholeText {
		return nil
	}
	var blocks []map[string]json.RawMessage
	if err := json.Unmarshal(reasoningDetails, &blocks); err != nil {
		return nil
	}
	for _, block := range blocks {
		for _, opaqueField := range opaqueReasoningFields {
			delete(block, opaqueField)
		}
		readablePart, err := json.Marshal(block)
		if err != nil {
			return nil
		}
		readableText, err := withPlainEscapes(readablePart)
		if err != nil || hider.hide(readableText) != readableText {
			return nil
		}
	}
	return reasoningDetails
}

// withPlainEscapes writes JSON again with as few escapes as possible. A model may write one text in several ways, such as
// "\u0041" for "A", and a secret is found only in the plain one.
func withPlainEscapes(jsonText []byte) (string, error) {
	if !json.Valid(jsonText) {
		return "", errNotOneJSONValue
	}
	decoder := json.NewDecoder(bytes.NewReader(jsonText))
	decoder.UseNumber() // a long number keeps all its digits
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", err
	}
	var plainText bytes.Buffer
	encoder := json.NewEncoder(&plainText)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return "", err
	}
	return string(bytes.TrimSuffix(plainText.Bytes(), []byte("\n"))), nil
}
