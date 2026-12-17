package shared

import (
	"encoding/json"
	"strings"
)

// The source kinds a fact in a model answer may name (S09 step 8).
const (
	AnswerSourceRequirement = "requirement"
	AnswerSourceFact        = "fact"
	AnswerSourceBlock       = "block"
)

// SourcedAnswerFact is one fact in an answer with the requirement id, fact id or block name it comes from.
type SourcedAnswerFact struct {
	Field  string `json:"field,omitempty"`
	Value  string `json:"value"`
	Source string `json:"source"`
}

// SourcedAnswer is a model answer: facts each with a source, or an explicit unknown with its reason.
// A model with no legal way out invents something, so "unknown": "reason" is always accepted.
type SourcedAnswer struct {
	Facts   []SourcedAnswerFact `json:"facts"`
	Unknown string              `json:"unknown,omitempty"`
}

// AnswerSourceCatalog are the known sources of a request: requirement ids (R1...), fact ids (C1...) and block names.
type AnswerSourceCatalog struct {
	RequirementIDs map[string]bool
	FactIDs        map[string]bool
	BlockNames     map[string]bool
}

// SourceKindOf says which known source list a value names (requirement id, fact id or block name), or "".
func SourceKindOf(source string, catalog AnswerSourceCatalog) string {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return ""
	}
	if catalog.RequirementIDs[trimmed] {
		return AnswerSourceRequirement
	}
	if catalog.FactIDs[trimmed] {
		return AnswerSourceFact
	}
	if catalog.BlockNames[trimmed] {
		return AnswerSourceBlock
	}
	return ""
}

// requirementIDShape reports whether text looks like a requirement id such as R1.
func requirementIDShape(text string) bool {
	if len(text) < 2 || text[0] != 'R' {
		return false
	}
	for _, character := range text[1:] {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// ValidateSourcedAnswer keeps only facts whose source is a known requirement id, fact id or block name.
// It removes facts with an unknown or missing source and returns the kept facts and failed points.
func ValidateSourcedAnswer(answer SourcedAnswer, catalog AnswerSourceCatalog) ([]SourcedAnswerFact, []string) {
	kept := []SourcedAnswerFact{}
	problems := []string{}
	unknownReason := strings.TrimSpace(answer.Unknown)
	if len(answer.Facts) == 0 && unknownReason == "" {
		return kept, []string{"every fact needs a source (requirement id, fact id or block name), or return unknown with a reason"}
	}
	for _, fact := range answer.Facts {
		source := strings.TrimSpace(fact.Source)
		if strings.TrimSpace(fact.Value) == "" || strings.TrimSpace(fact.Value) == "unknown" {
			if unknownReason == "" {
				problems = append(problems, "unknown fact needs an unknown reason")
			}
			continue
		}
		if !knownAnswerSource(source, catalog) {
			problems = append(problems, "fact "+strings.TrimSpace(fact.Field)+" has no known source: "+source)
			continue
		}
		fact.Source = source
		kept = append(kept, fact)
	}
	return kept, problems
}

// knownAnswerSource reports whether a source is a requirement id, fact id or block name in the catalog.
// Requirement ids are checked against the catalog, never accepted by shape alone.
func knownAnswerSource(source string, catalog AnswerSourceCatalog) bool {
	if catalog.RequirementIDs[source] {
		return true
	}
	if catalog.FactIDs[source] {
		return true
	}
	return catalog.BlockNames[source]
}

// ValidateClosedListName reports whether a name is one of the allowed closed-list values.
func ValidateClosedListName(name string, allowed []string) bool {
	trimmed := strings.TrimSpace(name)
	for _, candidate := range allowed {
		if trimmed == strings.TrimSpace(candidate) {
			return true
		}
	}
	return false
}

// CheckClosedAnswerNames keeps only names from each closed list (blocks, frameworks, models, settings)
// and returns the kept names and one problem per invented name.
func CheckClosedAnswerNames(names map[string]string, lists map[string][]string) (map[string]string, []string) {
	kept := map[string]string{}
	problems := []string{}
	for kind, value := range names {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if !ValidateClosedListName(trimmed, lists[kind]) {
			problems = append(problems, kind+" "+trimmed+" is not one of the listed values")
			continue
		}
		kept[kind] = trimmed
	}
	return kept, problems
}

// AnswerWithinLimit returns the answer with invented facts removed and the failed points of the removal.
func AnswerWithinLimit(answer SourcedAnswer, catalog AnswerSourceCatalog) SourcedAnswer {
	facts, problems := ValidateSourcedAnswer(answer, catalog)
	if len(problems) > 0 {
		answer.Facts = facts
		answer.Unknown = strings.Join(problems, "; ")
		return answer
	}
	answer.Facts = facts
	return answer
}

// DecodeSourcedAnswer reads one sourced answer JSON object, or returns its failed points.
func DecodeSourcedAnswer(raw json.RawMessage, catalog AnswerSourceCatalog) (SourcedAnswer, []string) {
	var answer SourcedAnswer
	if err := json.Unmarshal(raw, &answer); err != nil {
		return SourcedAnswer{}, []string{"the answer is not a sourced answer JSON object"}
	}
	facts, problems := ValidateSourcedAnswer(answer, catalog)
	answer.Facts = facts
	return answer, problems
}

// ClosedValuesPromptLine lists closed values in a prompt and allows the legal unknown escape.
func ClosedValuesPromptLine(kind string, values []string) string {
	return "Use only these " + kind + " names: " + strings.Join(values, ", ") + ". If a value cannot be known, return \"unknown\": \"reason\" instead of inventing one."
}
