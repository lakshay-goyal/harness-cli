package shared

import "strings"

// CurrentHelperModel returns the small model of one helper call. A service asks for it right before each call, so a login
// made during a session counts from the next call on. Without a source it returns "".
func CurrentHelperModel(readHelperModel func() string) string {
	if readHelperModel == nil {
		return ""
	}
	return strings.TrimSpace(readHelperModel())
}
