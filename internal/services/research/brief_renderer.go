package research

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/models/researchmodels"
)

// RenderGapBrief writes research/brief.md (S37 §4.6). Every text that comes from the intent, the model
// or a claim goes through escapeGapBriefText. The same input always gives the same bytes.
func RenderGapBrief(goal string, reference *researchmodels.ReferenceWorkflow, gaps *researchmodels.GapList, claims []researchmodels.Claim) []byte {
	var brief strings.Builder
	brief.WriteString("# Research brief\n\n")
	brief.WriteString("Goal: " + EscapeGapBriefText(goal) + "\n\n")
	brief.WriteString("## Reference workflow\n\n")
	writeGapBriefSteps(&brief, reference)
	brief.WriteString("\n## Gaps vs your request\n\n")
	writeGapBriefTable(&brief, gaps)
	brief.WriteString("\n## Claims cited\n")
	writeGapBriefClaims(&brief, claims)
	return []byte(brief.String())
}

// writeGapBriefSteps writes one numbered line per reference step, with its claim ids.
func writeGapBriefSteps(brief *strings.Builder, reference *researchmodels.ReferenceWorkflow) {
	if reference == nil {
		return
	}
	for _, step := range reference.Steps {
		fmt.Fprintf(brief, "%d. %s (%s)\n", step.Order, EscapeGapBriefText(step.Text), joinGapBriefClaimIDs(step.ClaimIDs))
	}
}

// writeGapBriefTable writes the severity counts and one table row per gap.
func writeGapBriefTable(brief *strings.Builder, gaps *researchmodels.GapList) {
	gapRows := []researchmodels.Gap{}
	if gaps != nil {
		gapRows = gaps.Gaps
	}
	mustCount, shouldCount, couldCount := countGapSeverities(gapRows)
	fmt.Fprintf(brief, "must %d · should %d · could %d\n\n", mustCount, shouldCount, couldCount)
	brief.WriteString("| id | severity | your request says | practice says | claims | decision |\n")
	brief.WriteString("|---|---|---|---|---|---|\n")
	for _, gap := range gapRows {
		fmt.Fprintf(brief, "| %s | %s | %s | %s | %s | %s |\n",
			EscapeGapBriefText(gap.ID), EscapeGapBriefText(gap.Severity),
			EscapeGapBriefText(gap.RequestSays), EscapeGapBriefText(gap.PracticeSays),
			joinGapBriefClaimIDs(gap.ClaimIDs), describeGapBriefDecision(gap))
	}
}

// writeGapBriefClaims writes a blank line and then one line per cited claim, with its first source ("your own
// answer" for a claim the person gave). With no claim it writes nothing, so the brief still ends with one newline (§4.6).
func writeGapBriefClaims(brief *strings.Builder, claims []researchmodels.Claim) {
	if len(claims) == 0 {
		return
	}
	brief.WriteString("\n")
	for _, claim := range claims {
		line := fmt.Sprintf("- %s (%s, %s): %s", EscapeGapBriefText(claim.ID), EscapeGapBriefText(claim.Facet),
			EscapeGapBriefText(claim.Level), EscapeGapBriefText(claim.Fact))
		if ClaimOrigin(claim) == personClaimSource {
			line += " Source: your own answer"
		} else if len(claim.Sources) > 0 {
			line += " Source: " + EscapeGapBriefText(claim.Sources[0].URL)
		}
		brief.WriteString(line + "\n")
	}
}

// describeGapBriefDecision is the text of a gap's decision cell.
func describeGapBriefDecision(gap researchmodels.Gap) string {
	if gap.Decision != researchmodels.GapDecisionRejected {
		return EscapeGapBriefText(gap.Decision)
	}
	if gap.Override {
		return "rejected (override): " + EscapeGapBriefText(gap.Reason)
	}
	return "rejected: " + EscapeGapBriefText(gap.Reason)
}

// joinGapBriefClaimIDs writes claim ids as "C3, C10".
func joinGapBriefClaimIDs(claimIDs []string) string {
	escapedClaimIDs := make([]string, 0, len(claimIDs))
	for _, claimID := range claimIDs {
		escapedClaimIDs = append(escapedClaimIDs, EscapeGapBriefText(claimID))
	}
	return strings.Join(escapedClaimIDs, ", ")
}

// countGapSeverities counts the must, should and could gaps of a list.
func countGapSeverities(gaps []researchmodels.Gap) (int, int, int) {
	mustCount, shouldCount, couldCount := 0, 0, 0
	for _, gap := range gaps {
		switch gap.Severity {
		case researchmodels.GapSeverityMust:
			mustCount++
		case researchmodels.GapSeverityShould:
			shouldCount++
		case researchmodels.GapSeverityCould:
			couldCount++
		}
	}
	return mustCount, shouldCount, couldCount
}

// EscapeGapBriefText makes one untrusted text safe for a Markdown line or table cell (R26):
// newlines and tabs become one space, other control characters are removed, the text is cut to
// 500 characters, and then &, <, > become entities and | becomes \|.
func EscapeGapBriefText(text string) string {
	var cleaned strings.Builder
	keptCharacters := 0
	for _, character := range text {
		if keptCharacters == maxGapTextLength {
			break
		}
		if character == '\n' || character == '\t' {
			cleaned.WriteRune(' ')
			keptCharacters++
			continue
		}
		if unicode.IsControl(character) {
			continue
		}
		cleaned.WriteRune(character)
		keptCharacters++
	}
	// Turn the characters Markdown or HTML would read as markup into plain text.
	entityReplacer := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "|", `\|`)
	return entityReplacer.Replace(cleaned.String())
}
