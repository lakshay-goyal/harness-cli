package shared

import "strconv"

// DisplayName returns text unchanged when it is non-empty and uses only [A-Za-z0-9_.-], otherwise strconv.Quote(text).
// Every piece of spec text in a message goes through it, so spec text cannot inject terminal control characters.
func DisplayName(text string) string {
	if text == "" {
		return strconv.Quote(text)
	}
	for _, character := range text {
		if !isSimpleNameCharacter(character) {
			return strconv.Quote(text)
		}
	}
	return text
}

// isSimpleNameCharacter reports whether the character is an ASCII letter, a digit, '_', '.' or '-'.
func isSimpleNameCharacter(character rune) bool {
	isLetter := (character >= 'a' && character <= 'z') || (character >= 'A' && character <= 'Z')
	isDigit := character >= '0' && character <= '9'
	return isLetter || isDigit || character == '_' || character == '.' || character == '-'
}
