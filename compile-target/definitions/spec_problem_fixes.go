package definitions

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/designmodels"
)

// specProblemFix is the fix text of one spec rule whose message only says what is wrong.
type specProblemFix struct {
	messagePart string // text that only this rule's message holds
	fix         string
}

// specProblemFixes holds one entry per rule message without a fix. A message that is not here, such as
// "kind must be one of …", already says what to write.
var specProblemFixes = []specProblemFix{
	{messagePart: "unsupported spec version", fix: fmt.Sprintf("write version: %d", designmodels.CurrentWorkflowSpecVersion)},
	{messagePart: "takes no cron or every", fix: "remove cron and every"},
	{messagePart: "is not in properties", fix: "add it to properties or remove it from required"},
	{messagePart: "items is only for arrays", fix: "remove items or set type to array"},
	{messagePart: "secret name is empty", fix: "write the name or remove it"},
	{messagePart: "is used twice", fix: "give every node its own id"},
	{messagePart: "binding names unknown node", fix: "bind a node of this design"},
	{messagePart: "is not defined in schemas", fix: "add it to schemas or name one that is there"},
	{messagePart: "retry max cannot be negative", fix: "use 0 to 10"},
	{messagePart: "retry event is empty", fix: "use 429, 5xx, timeout or 500-599, or remove it"},
	{messagePart: "on_fail routes to unknown node", fix: "route to a node of this design or use stop"},
	{messagePart: "step_cap cannot be negative", fix: "use 0 or more"},
	{messagePart: "verify.k cannot be negative", fix: "use 0 or more"},
	{messagePart: "entry is empty", fix: "write a text or remove it"},
	{messagePart: "edge names unknown node", fix: "name a node of this design or remove the edge"},
}

// WithFixTexts returns a copy of the spec problems in which every message also says how to fix the problem.
func WithFixTexts(problems []designmodels.SpecValidationProblem) []designmodels.SpecValidationProblem {
	problemsWithFixes := []designmodels.SpecValidationProblem{}
	for _, problem := range problems {
		if fix := fixTextFor(problem.Message); fix != "" {
			problem.Message += "; " + fix
		}
		problemsWithFixes = append(problemsWithFixes, problem)
	}
	return problemsWithFixes
}

// fixTextFor returns the fix of a rule message, or "" when the message already holds it.
func fixTextFor(message string) string {
	for _, knownFix := range specProblemFixes {
		if strings.Contains(message, knownFix.messagePart) {
			return knownFix.fix
		}
	}
	return ""
}
