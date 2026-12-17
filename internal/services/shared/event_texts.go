package shared

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// MaxFullTextBytes is the largest full text Forge saves. It fits in one line of the sidecar protocol even when
// every character is escaped, with room for the rest of the event.
const MaxFullTextBytes = 256 * 1024

// The cut text and its marker, as the sidecars send them.
const (
	eventTextCharacters = 8192
	eventTextCutSuffix  = "…[truncated]"
)

// eventTextHash returns the lowercase SHA-256 hex of a cleaned full text.
func eventTextHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// cutEventText keeps the first 8192 characters and adds the marker, never cutting inside a character.
func cutEventText(text string) string {
	runes := []rune(text)
	if len(runes) <= eventTextCharacters {
		return text
	}
	return string(runes[:eventTextCharacters]) + eventTextCutSuffix
}

// prepareLongTextData handles an assistant_text or tool_result event that carries a full_text. It removes the
// full text from the event, cuts the cleaned text for the event, saves the cleaned full text once, and sets the hash
// Forge computed. A text above MaxFullTextBytes is not saved and is marked text_too_long. It also removes untrusted
// text fields a sidecar must not set. The second result is false when the event has no text field to change.
func (service *eventLogService) prepareLongTextData(event types.Event) (json.RawMessage, bool) {
	if event.Type != eventadapters.EventTypeAssistantText && event.Type != eventadapters.EventTypeToolResult {
		return nil, false
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(event.Data, &fields) != nil {
		return nil, false
	}
	rawFullText, hasFullText := fields["full_text"]
	if !hasFullText {
		if !deleteUntrustedTextKeys(fields) {
			return nil, false
		}
		encodedData, err := json.Marshal(fields)
		if err != nil {
			return nil, false
		}
		return encodedData, true
	}
	delete(fields, "full_text")
	delete(fields, "text_hash")
	normalizeTextTooLong(fields)
	var fullText *string
	if json.Unmarshal(rawFullText, &fullText) != nil || fullText == nil {
		encodedData, err := json.Marshal(fields)
		if err != nil {
			return nil, false
		}
		return encodedData, true
	}

	cleanedFullText := service.redactor.RedactText(*fullText)
	cutText, _ := json.Marshal(cutEventText(cleanedFullText))
	fields["text"] = cutText
	if len(cleanedFullText) > MaxFullTextBytes {
		fields["text_too_long"] = json.RawMessage("true")
	} else if service.eventTextRepository != nil {
		hash := eventTextHash(cleanedFullText)
		if err := service.eventTextRepository.SaveEventText(event.RunID, hash, cleanedFullText); err != nil {
			service.logger.Warn("saving the full text of an event failed", "run_id", event.RunID, "type", event.Type, "error", err)
		} else {
			encodedHash, _ := json.Marshal(hash)
			fields["text_hash"] = encodedHash
		}
	}
	encodedData, err := json.Marshal(fields)
	if err != nil {
		return nil, false
	}
	return encodedData, true
}

// deleteUntrustedTextKeys removes a sidecar-supplied text_hash and malformed full_text fields. The boolean
// text_too_long: true marker is trusted, because a sidecar sends it when a full text was above the limit.
func deleteUntrustedTextKeys(fields map[string]json.RawMessage) bool {
	removed := false
	for _, key := range []string{"text_hash", "full_text"} {
		if _, found := fields[key]; found {
			delete(fields, key)
			removed = true
		}
	}
	if normalizeTextTooLong(fields) {
		removed = true
	}
	return removed
}

// normalizeTextTooLong keeps text_too_long only when it is the boolean true the protocol names.
func normalizeTextTooLong(fields map[string]json.RawMessage) bool {
	rawTooLong, found := fields["text_too_long"]
	if !found {
		return false
	}
	if strings.TrimSpace(string(rawTooLong)) == "true" {
		return false
	}
	delete(fields, "text_too_long")
	return true
}

// eventTextForRedaction returns event data whose sidecar cut text is replaced by the cut of the cleaned full text.
// It changes nothing when the event has no full_text field.
func eventTextForRedaction(redactor types.EventRedactor, event types.Event) []byte {
	if event.Type != eventadapters.EventTypeAssistantText && event.Type != eventadapters.EventTypeToolResult {
		return removeNonSavedText(event.Data)
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(event.Data, &fields) != nil {
		return removeNonSavedText(event.Data)
	}
	rawFullText, hasFullText := fields["full_text"]
	if !hasFullText {
		return removeNonSavedText(event.Data)
	}
	delete(fields, "full_text")
	delete(fields, "text_hash")
	normalizeTextTooLong(fields)
	var fullText *string
	if json.Unmarshal(rawFullText, &fullText) == nil && fullText != nil {
		cutText, _ := json.Marshal(cutEventText(redactor.RedactText(*fullText)))
		fields["text"] = cutText
	}
	encoded, err := json.Marshal(fields)
	if err != nil {
		return removeNonSavedText(event.Data)
	}
	return removeNonSavedText(encoded)
}

// removeNonSavedText drops thinking text and the raw full_text field from event data before it is stored or shown.
// It decodes the JSON first, so an escaped key such as "think\u0069ng" is found, and it returns the original bytes
// when no decoded key matches, so every other event data stays byte for byte.
func removeNonSavedText(data []byte) []byte {
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		return data
	}
	cleaned, changed := removeTextKeys(decoded)
	if !changed {
		return data
	}
	encoded, err := json.Marshal(cleaned)
	if err != nil {
		return data
	}
	return encoded
}

// removeTextKeys removes every thinking text key and the full_text key from a decoded JSON value. The second
// result says whether a key was removed.
func removeTextKeys(value any) (any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		changed := false
		for key, child := range typed {
			if key == "thinking" || key == "thinking_text" || key == "reasoning" || key == "full_text" {
				delete(typed, key)
				changed = true
				continue
			}
			cleaned, childChanged := removeTextKeys(child)
			if childChanged {
				typed[key] = cleaned
				changed = true
			}
		}
		return typed, changed
	case []any:
		changed := false
		for index, child := range typed {
			cleaned, childChanged := removeTextKeys(child)
			if childChanged {
				typed[index] = cleaned
				changed = true
			}
		}
		return typed, changed
	default:
		return value, false
	}
}
