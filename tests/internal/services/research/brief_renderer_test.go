package research_test

import (
	"bytes"
	"strings"
	"testing"

	research "harness_cli/internal/services/research"

	"harness_cli/internal/models/researchmodels"
)

// gapBriefTestGoal is the goal of the spec's brief example (S37 §4.6).
const gapBriefTestGoal = "Send my weekly newsletter to the subscriber list"

// gapBriefTestExpected is the S37 §4.6 brief.md example, byte for byte.
const gapBriefTestExpected = `# Research brief

Goal: Send my weekly newsletter to the subscriber list

## Reference workflow

1. Load subscribers who have not unsubscribed. (C14)
2. Add a one-click unsubscribe header to every message. (C14, C15)

## Gaps vs your request

must 1 · should 1 · could 0

| id | severity | your request says | practice says | claims | decision |
|---|---|---|---|---|---|
| G1 | must | send to everyone at once | bulk senders must offer one-click unsubscribe | C14 | rejected (override): internal list only |
| G2 | should | post at fixed times | vary posting minutes | C3, C10 | pending |

## Claims cited

- C14 (platform, must): Bulk senders to Gmail must support one-click unsubscribe. Source: https://example.com/sender-guidelines?lang=en&amp;section=unsubscribe
`

// gapBriefTestReference is the reference workflow of the §4.6 example.
func gapBriefTestReference() *researchmodels.ReferenceWorkflow {
	return &researchmodels.ReferenceWorkflow{
		SchemaVersion: researchmodels.CurrentReferenceWorkflowSchemaVersion,
		Steps: []researchmodels.ReferenceStep{
			{Order: 1, Text: "Load subscribers who have not unsubscribed.", ClaimIDs: []string{"C14"}},
			{Order: 2, Text: "Add a one-click unsubscribe header to every message.", ClaimIDs: []string{"C14", "C15"}},
		},
	}
}

// gapBriefTestGaps is the gap list of the §4.6 example.
func gapBriefTestGaps() *researchmodels.GapList {
	return &researchmodels.GapList{
		SchemaVersion: researchmodels.CurrentGapListSchemaVersion,
		Gaps: []researchmodels.Gap{
			{ID: "G1", Severity: researchmodels.GapSeverityMust, RequestSays: "send to everyone at once",
				PracticeSays: "bulk senders must offer one-click unsubscribe", ClaimIDs: []string{"C14"},
				Decision: researchmodels.GapDecisionRejected, Reason: "internal list only", Override: true},
			{ID: "G2", Severity: researchmodels.GapSeverityShould, RequestSays: "post at fixed times",
				PracticeSays: "vary posting minutes", ClaimIDs: []string{"C3", "C10"},
				Decision: researchmodels.GapDecisionPending},
		},
	}
}

// gapBriefTestClaims is the one claim the §4.6 example lists; the text carries its own full stop.
func gapBriefTestClaims() []researchmodels.Claim {
	return []researchmodels.Claim{{
		ID:     "C14",
		Facet:  researchmodels.ClaimFacetPlatform,
		Fact:   "Bulk senders to Gmail must support one-click unsubscribe.",
		Level:  researchmodels.ClaimLevelMust,
		Status: researchmodels.ClaimStatusVerified,
		Sources: []researchmodels.ClaimSource{{
			URL:       "https://example.com/sender-guidelines?lang=en&section=unsubscribe",
			Quote:     "Bulk senders must support one-click unsubscribe",
			Retrieved: "2026-11-27",
		}},
		AppliesTo: []string{"draft", "send"},
	}}
}

// T02 (S37 R26, §4.6): the brief matches the documented layout byte for byte, and the same input gives the same bytes.
func TestRenderGapBriefMatchesTheDocumentedLayout(t *testing.T) {
	firstBrief := research.RenderGapBrief(gapBriefTestGoal, gapBriefTestReference(), gapBriefTestGaps(), gapBriefTestClaims())
	secondBrief := research.RenderGapBrief(gapBriefTestGoal, gapBriefTestReference(), gapBriefTestGaps(), gapBriefTestClaims())

	if string(firstBrief) != gapBriefTestExpected {
		t.Errorf("unexpected brief:\n%s\nwant:\n%s", firstBrief, gapBriefTestExpected)
	}
	if !bytes.Equal(firstBrief, secondBrief) {
		t.Errorf("expected the same bytes for the same input, got\n%s\nand\n%s", firstBrief, secondBrief)
	}
	if !strings.HasSuffix(string(firstBrief), "\n") || strings.HasSuffix(string(firstBrief), "\n\n") {
		t.Errorf("expected the brief to end with exactly one newline")
	}
}

// T02 (S37 §4.6): every decision cell has its documented text.
func TestRenderGapBriefWritesEveryDecisionCell(t *testing.T) {
	gapList := &researchmodels.GapList{SchemaVersion: researchmodels.CurrentGapListSchemaVersion, Gaps: []researchmodels.Gap{
		{ID: "G1", Severity: researchmodels.GapSeverityMust, RequestSays: "r1", PracticeSays: "p1", ClaimIDs: []string{"C1"}, Decision: researchmodels.GapDecisionAdopted},
		{ID: "G2", Severity: researchmodels.GapSeverityShould, RequestSays: "r2", PracticeSays: "p2", ClaimIDs: []string{"C1"}, Decision: researchmodels.GapDecisionDeferred},
		{ID: "G3", Severity: researchmodels.GapSeverityShould, RequestSays: "r3", PracticeSays: "p3", ClaimIDs: []string{"C1"}, Decision: researchmodels.GapDecisionRejected, Reason: "too slow"},
		{ID: "G4", Severity: researchmodels.GapSeverityCould, RequestSays: "r4", PracticeSays: "p4", ClaimIDs: []string{"C1"}, Decision: researchmodels.GapDecisionPending},
	}}

	brief := string(research.RenderGapBrief(gapBriefTestGoal, gapBriefTestReference(), gapList, gapBriefTestClaims()))

	expectedRows := []string{
		"| G1 | must | r1 | p1 | C1 | adopted |\n",
		"| G2 | should | r2 | p2 | C1 | deferred |\n",
		"| G3 | should | r3 | p3 | C1 | rejected: too slow |\n",
		"| G4 | could | r4 | p4 | C1 | pending |\n",
		"must 1 · should 2 · could 1\n",
	}
	for _, expectedRow := range expectedRows {
		if !strings.Contains(brief, expectedRow) {
			t.Errorf("expected the brief to contain %q, got\n%s", expectedRow, brief)
		}
	}
}

// T03 (S37 R26, E26, E23): untrusted text is escaped (&, <, >, |), newlines and tabs become one space,
// control characters are removed, and long text is cut to 500 characters (runes).
func TestRenderGapBriefEscapesUntrustedText(t *testing.T) {
	longText := strings.Repeat("é", 600)
	gapList := &researchmodels.GapList{SchemaVersion: researchmodels.CurrentGapListSchemaVersion, Gaps: []researchmodels.Gap{
		{ID: "G1", Severity: researchmodels.GapSeverityMust, RequestSays: "a|b\nc<script>\x1b[31m",
			PracticeSays: "x & y\tz", ClaimIDs: []string{"C14"},
			Decision: researchmodels.GapDecisionRejected, Reason: "internal|list\nonly", Override: true},
		{ID: "G2", Severity: researchmodels.GapSeverityCould, RequestSays: longText, PracticeSays: "short",
			ClaimIDs: []string{"C14"}, Decision: researchmodels.GapDecisionPending},
	}}

	brief := string(research.RenderGapBrief("goal\nwith <b>", gapBriefTestReference(), gapList, gapBriefTestClaims()))

	expectedPieces := []string{
		"Goal: goal with &lt;b&gt;\n",
		`| G1 | must | a\|b c&lt;script&gt;[31m | x &amp; y z | C14 | rejected (override): internal\|list only |`,
		"| G2 | could | " + strings.Repeat("é", 500) + " | short |",
	}
	for _, expectedPiece := range expectedPieces {
		if !strings.Contains(brief, expectedPiece) {
			t.Errorf("expected the brief to contain %q, got\n%s", expectedPiece, brief)
		}
	}
	if strings.Contains(brief, "\x1b") || strings.Contains(brief, "<script>") || strings.Contains(brief, "\t") {
		t.Errorf("expected no ESC, raw <script> or tab in the brief, got %q", brief)
	}
	if strings.Contains(brief, strings.Repeat("é", 501)) {
		t.Errorf("expected the 600-character text cut to 500 characters")
	}
}

// T03 (S37 R26): escapeGapBriefText is the one place that cleans a text.
func TestEscapeGapBriefTextCleansOneText(t *testing.T) {
	testCases := []struct {
		name     string
		text     string
		expected string
	}{
		{name: "entities", text: "a & b < c > d", expected: "a &amp; b &lt; c &gt; d"},
		{name: "pipe", text: "a|b", expected: `a\|b`},
		{name: "newline and tab", text: "a\nb\tc", expected: "a b c"},
		{name: "control characters removed", text: "a\x1b[31mb\x07c", expected: "a[31mbc"},
		{name: "exactly 500 characters kept", text: strings.Repeat("ü", 500), expected: strings.Repeat("ü", 500)},
		{name: "501 characters cut", text: strings.Repeat("ü", 501), expected: strings.Repeat("ü", 500)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actual := research.EscapeGapBriefText(testCase.text)

			if actual != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, actual)
			}
		})
	}
}

// T03b (S37 §4.6): with no cited claim the brief still ends with exactly one newline, after the heading.
func TestRenderGapBriefWithNoClaimsEndsWithOneNewline(t *testing.T) {
	brief := research.RenderGapBrief("Send my weekly newsletter", gapBriefTestReference(), gapBriefTestGaps(), []researchmodels.Claim{})

	if !strings.HasSuffix(string(brief), "\n## Claims cited\n") {
		t.Errorf("expected the brief to end with the claims heading and one newline, got %q", brief)
	}
}
