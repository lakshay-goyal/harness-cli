package design

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/models/designmodels"
)

// Fixed texts of the short data phrase shown in the pick question (R10).
const (
	dataSeparatorText           = " · data: "
	controlCharacterReplacement = "?"
	maximumHostsInShortText     = 3
	dataStaysLocalText          = "stays local"
	dataUndeclaredPrefix        = "UNDECLARED: "
)

// shortDataText is the short phrase after " · data: " in a pick option: stays local, undeclared ids or the hosts.
func shortDataText(summary designmodels.DataHandlingSummary) string {
	if len(summary.Flows) == 0 {
		return dataStaysLocalText
	}
	if len(summary.UndeclaredNodeIDs) > 0 {
		shownIDs := []string{}
		for _, nodeID := range summary.UndeclaredNodeIDs {
			shownIDs = append(shownIDs, ReplaceControlCharacters(nodeID))
		}
		return dataUndeclaredPrefix + strings.Join(shownIDs, ", ")
	}
	nodeText := fmt.Sprintf("%d nodes send", len(summary.Flows))
	if len(summary.Flows) == 1 {
		nodeText = "1 node sends"
	}
	return fmt.Sprintf("%s data out (%s)", nodeText, shortHostList(summary.Hosts))
}

// shortHostList shows at most maximumHostsInShortText hosts, then ", +k more".
func shortHostList(hosts []string) string {
	shownHosts := []string{}
	for index, host := range hosts {
		if index == maximumHostsInShortText {
			break
		}
		shownHosts = append(shownHosts, ReplaceControlCharacters(host))
	}
	text := strings.Join(shownHosts, ", ")
	if len(hosts) > maximumHostsInShortText {
		text += fmt.Sprintf(", +%d more", len(hosts)-maximumHostsInShortText)
	}
	return text
}

// ReplaceControlCharacters turns every control character into "?", so spec text cannot rewrite the terminal (R20).
func ReplaceControlCharacters(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(controlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
