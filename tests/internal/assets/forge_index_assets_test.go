package assets_test

import (
	"strings"
	"testing"

	"harness_cli/internal/assets"
)

// T03 (R06.1, S05 one instruction): the header has 11 lines, ends in a blank line, holds each live token once,
// no other "{{" and no marker. Slice 26 replaced the old forge-folder hand-edit warning with the one instruction
// that always names `.forge/config.json`, so `{{forge_folder}}` is no longer a header token.
func TestForgeIndexHeaderTemplateHasElevenLinesAndEachTokenOnce(t *testing.T) {
	headerText := assets.ForgeIndexHeaderTemplate

	if lineBreakCount := strings.Count(headerText, "\n"); lineBreakCount != 11 {
		t.Errorf("expected 11 line breaks, got %d", lineBreakCount)
	}
	if !strings.HasSuffix(headerText, "\n\n") {
		t.Error("expected the header to end in a blank line")
	}
	for _, token := range []string{"{{project_name}}", "{{goal}}"} {
		if tokenCount := strings.Count(headerText, token); tokenCount != 1 {
			t.Errorf("expected %s exactly once, got %d", token, tokenCount)
		}
	}
	if openingCount := strings.Count(headerText, "{{"); openingCount != 2 {
		t.Errorf("expected exactly two \"{{\" (one per token), got %d", openingCount)
	}
	if strings.Contains(headerText, "forge:index") {
		t.Error("expected no Forge block marker in the header")
	}
}
