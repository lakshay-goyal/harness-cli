package intake

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"harness_cli/internal/models/sharedmodels"
)

// The fact names of the S09 step 3 form.
const (
	ComplexityFactSteps           = "steps"
	ComplexityFactOutsideServices = "outside_services"
	ComplexityFactDecisions       = "decisions"
	ComplexityFactAIWork          = "ai_work"
	ComplexityFactOwnLogic        = "own_logic"
	ComplexityFactRisk            = "risk"
	ComplexityFactUnclearWishes   = "unclear_wishes"
)

const (
	complexityValueNone   = "none"
	complexityValueMedium = "medium"
)

// ComplexityFactUnknown is the value of a fact whose quote was missing or not found in the request or an answer.
const ComplexityFactUnknown = "unknown"

// ComplexityFact is one fact of the form: the value the model read and the exact quote it came from.
type ComplexityFact struct {
	Value string `json:"value"`
	Quote string `json:"quote,omitempty"`
}

// ComplexityFacts are the seven facts the number is calculated from. Unknown counts 1 point.
type ComplexityFacts struct {
	Steps           ComplexityFact
	OutsideServices ComplexityFact
	Decisions       ComplexityFact
	AIWork          ComplexityFact
	OwnLogic        ComplexityFact
	Risk            ComplexityFact
	UnclearWishes   ComplexityFact
}

// UnknownComplexityFacts returns the form where every fact is unknown. A failed helper call uses this.
func UnknownComplexityFacts() ComplexityFacts {
	unknown := ComplexityFact{Value: ComplexityFactUnknown}
	return ComplexityFacts{
		Steps: unknown, OutsideServices: unknown, Decisions: unknown,
		AIWork: unknown, OwnLogic: unknown, Risk: unknown, UnclearWishes: unknown,
	}
}

// CalculateComplexity turns the facts into the request's difficulty number from 1 to 5. It is pure: no model and
// no file access. Unknown counts 1 point, and a risk of 2 points gives at least number 3.
func CalculateComplexity(facts ComplexityFacts) sharedmodels.ComplexityScore {
	rows := []struct {
		fact  string
		text  string
		quote string
	}{
		{ComplexityFactSteps, facts.Steps.Value, facts.Steps.Quote},
		{ComplexityFactOutsideServices, facts.OutsideServices.Value, facts.OutsideServices.Quote},
		{ComplexityFactDecisions, facts.Decisions.Value, facts.Decisions.Quote},
		{ComplexityFactAIWork, facts.AIWork.Value, facts.AIWork.Quote},
		{ComplexityFactOwnLogic, facts.OwnLogic.Value, facts.OwnLogic.Quote},
		{ComplexityFactRisk, facts.Risk.Value, facts.Risk.Quote},
		{ComplexityFactUnclearWishes, facts.UnclearWishes.Value, facts.UnclearWishes.Quote},
	}
	points := 0
	riskPoints := 0
	reasons := []sharedmodels.ComplexityReason{}
	for _, row := range rows {
		factPoints, canonical := complexityPoints(row.fact, row.text)
		if factPoints < 0 {
			factPoints = 1
			canonical = ComplexityFactUnknown
		}
		points += factPoints
		if row.fact == ComplexityFactRisk {
			riskPoints = factPoints
		}
		reasons = append(reasons, sharedmodels.ComplexityReason{
			Fact: row.fact, Value: canonical, Points: factPoints, Quote: row.quote,
		})
	}
	number := complexityNumberForPoints(points)
	if riskPoints >= 2 && number < 3 {
		number = 3
	}
	return sharedmodels.ComplexityScore{
		Number: number, Points: points, Reasons: reasons, SetBy: sharedmodels.ComplexitySetByForge,
	}
}

// complexityNumberForPoints maps points to the spec's number ranges: 0-1→1, 2-3→2, 4-6→3, 7-9→4, 10-13→5.
func complexityNumberForPoints(points int) int {
	switch {
	case points <= 1:
		return 1
	case points <= 3:
		return 2
	case points <= 6:
		return 3
	case points <= 9:
		return 4
	default:
		return 5
	}
}

// complexityPoints returns the point value of one fact and its canonical text, or -1 when the value is unknown.
func complexityPoints(fact string, value string) (int, string) {
	text := strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(value)), " "))
	if text == "" || text == ComplexityFactUnknown {
		return -1, ComplexityFactUnknown
	}
	switch fact {
	case ComplexityFactSteps:
		return stepsPoints(text)
	case ComplexityFactOutsideServices:
		return outsideServicesPoints(text)
	case ComplexityFactDecisions:
		return decisionsPoints(text)
	case ComplexityFactAIWork:
		return aiWorkPoints(text)
	case ComplexityFactOwnLogic:
		return ownLogicPoints(text)
	case ComplexityFactRisk:
		return riskPoints(text)
	case ComplexityFactUnclearWishes:
		return unclearWishesPoints(text)
	}
	return -1, ComplexityFactUnknown
}

// parseNonNegativeCount reads a bare number from a fact value, or -1 when it is not one.
func parseNonNegativeCount(text string) int {
	matched := bareCountPattern.FindString(text)
	if matched == "" {
		return -1
	}
	number, err := strconv.Atoi(matched)
	if err != nil || number < 0 {
		return -1
	}
	return number
}

var bareCountPattern = regexp.MustCompile(`^\d+$`)

// pointRule is one ordered phrase rule of a complexity fact.
type pointRule struct {
	phrases []string
	points  int
	label   string
}

// firstPhrasePoints returns the first rule with a phrase found in text.
func firstPhrasePoints(text string, rules []pointRule) (int, string, bool) {
	for _, rule := range rules {
		for _, phrase := range rule.phrases {
			if strings.Contains(text, phrase) {
				return rule.points, rule.label, true
			}
		}
	}
	return 0, "", false
}

// hasAnyPhrase reports whether text contains any of the phrases.
func hasAnyPhrase(text string, phrases ...string) bool {
	for _, phrase := range phrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}

func stepsPoints(text string) (int, string) {
	if points, label, matched := firstPhrasePoints(text, []pointRule{
		{phrases: []string{"10 or more", "10+", "more than 9"}, points: 2, label: "10 or more"},
		{phrases: []string{"5 to 9", "5-9", "5 and 9"}, points: 1, label: "5 to 9"},
		{phrases: []string{"up to 4", "4 or fewer", "fewer than 5"}, points: 0, label: "up to 4"},
	}); matched {
		return points, label
	}
	if count := parseNonNegativeCount(text); count >= 0 {
		if count >= 10 {
			return 2, "10 or more"
		}
		if count >= 5 {
			return 1, "5 to 9"
		}
		return 0, "up to 4"
	}
	return directPointText(text)
}

func outsideServicesPoints(text string) (int, string) {
	if points, label, matched := firstPhrasePoints(text, []pointRule{
		{phrases: []string{"5 or more", "5+", "more than 4"}, points: 2, label: "5 or more"},
		{phrases: []string{"3 or 4", "3-4", "three or four"}, points: 1, label: "3 or 4"},
		{phrases: []string{"up to 2", "2 or fewer", "fewer than 3"}, points: 0, label: "up to 2"},
	}); matched {
		return points, label
	}
	if count := parseNonNegativeCount(text); count >= 0 {
		if count >= 5 {
			return 2, "5 or more"
		}
		if count >= 3 {
			return 1, "3 or 4"
		}
		return 0, "up to 2"
	}
	return directPointText(text)
}

func decisionsPoints(text string) (int, string) {
	if hasAnyPhrase(text, complexityValueNone, "no decision") {
		return 0, complexityValueNone
	}
	if hasAnyPhrase(text, "approval", "retries", "retry", "logging") && !mentionsDecisionCount(text) {
		return 0, complexityValueNone
	}
	if points, label, matched := firstPhrasePoints(text, []pointRule{
		{phrases: []string{"3 or more", "3+", "several", "many"}, points: 2, label: "3 or more"},
		{phrases: []string{"1 or 2", "1-2", "one or two", "few"}, points: 1, label: "1 or 2"},
	}); matched {
		return points, label
	}
	if count := parseNonNegativeCount(text); count >= 0 {
		if count >= 3 {
			return 2, "3 or more"
		}
		if count >= 1 {
			return 1, "1 or 2"
		}
		return 0, complexityValueNone
	}
	return directPointText(text)
}

// mentionsDecisionCount reports whether text names how many decisions there are.
func mentionsDecisionCount(text string) bool {
	return strings.ContainsAny(text, "123") || strings.Contains(text, "few") || strings.Contains(text, "several")
}

func aiWorkPoints(text string) (int, string) {
	if hasAnyPhrase(text, "together", "several agents", "multi-agent") || (strings.Contains(text, "agents") && strings.Contains(text, "work")) {
		return 2, "agents that work together"
	}
	if points, label, matched := firstPhrasePoints(text, []pointRule{
		{phrases: []string{complexityValueNone, "no ai", "one text", "a single text", "one answer"}, points: 0, label: "none or one text"},
		{phrases: []string{"several", "agent with tools", "one agent", "tools"}, points: 1, label: "several AI steps or one agent with tools"},
	}); matched {
		return points, label
	}
	return directPointText(text)
}

func ownLogicPoints(text string) (int, string) {
	if strings.Contains(text, complexityValueNone) || strings.Contains(text, "no own") {
		return 0, complexityValueNone
	}
	if strings.Contains(text, "several") || strings.Contains(text, "multiple") || strings.Contains(text, "many") {
		return 2, "several parts"
	}
	if strings.Contains(text, "one") || strings.Contains(text, "a part") || strings.Contains(text, "single") {
		return 1, "one part"
	}
	return directPointText(text)
}

func riskPoints(text string) (int, string) {
	if points, label, matched := firstPhrasePoints(text, []pointRule{
		{phrases: []string{"money", "payment", "pay", "delete", "deleting", "regulated", "financial"}, points: 2, label: "money, deleting or regulated data"},
		{phrases: []string{"others", "changes data", "change data", "writes", "sends to"}, points: 1, label: "sends to others or changes data"},
		{phrases: []string{"only to the user", "only me", "only you", complexityValueNone}, points: 0, label: "sends only to the user"},
	}); matched {
		return points, label
	}
	return directPointText(text)
}

func unclearWishesPoints(text string) (int, string) {
	if text == "0" || hasAnyPhrase(text, complexityValueNone, "no unclear") {
		return 0, complexityValueNone
	}
	if text == "1" || text == "2" || hasAnyPhrase(text, "one", "more", "yes", "conflict", "unclear") {
		return 1, "one or more"
	}
	return directPointText(text)
}

// directPointText accepts the form's point values "0", "1" and "2" as written in the fact table.
func directPointText(text string) (int, string) {
	switch text {
	case "0":
		return 0, "0"
	case "1":
		return 1, "1"
	case "2":
		return 2, "2"
	}
	return -1, ComplexityFactUnknown
}

// complexityFactForm is one value and quote a model returns for one fact.
type complexityFactForm struct {
	Value string `json:"value"`
	Quote string `json:"quote"`
}

// complexityFormJSON is the form a model returns. A number in the answer is ignored on purpose.
type complexityFormJSON struct {
	Steps           complexityFactForm `json:"steps"`
	OutsideServices complexityFactForm `json:"outside_services"`
	Decisions       complexityFactForm `json:"decisions"`
	AIWork          complexityFactForm `json:"ai_work"`
	OwnLogic        complexityFactForm `json:"own_logic"`
	Risk            complexityFactForm `json:"risk"`
	UnclearWishes   complexityFactForm `json:"unclear_wishes"`
}

// ParseComplexityForm reads a model's facts form and keeps a value only when its quote appears word for word in
// the request or one of the answers. Every other value is unknown. A number in the form changes nothing.
func ParseComplexityForm(raw []byte, request string, answers []string) ComplexityFacts {
	facts := UnknownComplexityFacts()
	var form complexityFormJSON
	if err := json.Unmarshal(raw, &form); err != nil {
		return facts
	}
	var nested struct {
		Facts complexityFormJSON `json:"facts"`
	}
	if json.Unmarshal(raw, &nested) == nil && nested.Facts != (complexityFormJSON{}) {
		form = nested.Facts
	}
	sources := append([]string{request}, answers...)
	facts.Steps = acceptedComplexityFact(form.Steps, sources)
	facts.OutsideServices = acceptedComplexityFact(form.OutsideServices, sources)
	facts.Decisions = acceptedComplexityFact(form.Decisions, sources)
	facts.AIWork = acceptedComplexityFact(form.AIWork, sources)
	facts.OwnLogic = acceptedComplexityFact(form.OwnLogic, sources)
	facts.Risk = acceptedComplexityFact(form.Risk, sources)
	facts.UnclearWishes = acceptedComplexityFact(form.UnclearWishes, sources)
	return facts
}

// acceptedComplexityFact keeps a fact value only with a non-blank quote found word for word in a source.
func acceptedComplexityFact(form complexityFactForm, sources []string) ComplexityFact {
	value := strings.TrimSpace(form.Value)
	if value == "" || strings.EqualFold(value, ComplexityFactUnknown) {
		return ComplexityFact{Value: ComplexityFactUnknown}
	}
	quote := strings.TrimSpace(form.Quote)
	if quote == "" {
		return ComplexityFact{Value: ComplexityFactUnknown}
	}
	for _, source := range sources {
		if strings.Contains(source, quote) {
			return ComplexityFact{Value: value, Quote: quote}
		}
	}
	return ComplexityFact{Value: ComplexityFactUnknown}
}

// ComplexityFormSchemaJSON is the output schema of the one short facts-form call.
const ComplexityFormSchemaJSON = `{"type":"object","additionalProperties":false,"required":["steps","outside_services","decisions","ai_work","own_logic","risk"],"properties":{"steps":{"$ref":"#/$defs/fact"},"outside_services":{"$ref":"#/$defs/fact"},"decisions":{"$ref":"#/$defs/fact"},"ai_work":{"$ref":"#/$defs/fact"},"own_logic":{"$ref":"#/$defs/fact"},"risk":{"$ref":"#/$defs/fact"}},"$defs":{"fact":{"type":"object","additionalProperties":false,"required":["value","quote"],"properties":{"value":{"type":"string"},"quote":{"type":"string"}}}}}`

// ComplexityFactLabels lists each fact's value choices for the form prompt.
func ComplexityFactLabels() map[string]string {
	return map[string]string{
		ComplexityFactSteps:           "up to 4 | 5 to 9 | 10 or more",
		ComplexityFactOutsideServices: "up to 2 | 3 or 4 | 5 or more",
		ComplexityFactDecisions:       "none | 1 or 2 | 3 or more (approval, retries and logging are not decisions)",
		ComplexityFactAIWork:          "none or one text | several AI steps or one agent with tools | agents that work together",
		ComplexityFactOwnLogic:        "none | one part | several parts",
		ComplexityFactRisk:            "sends only to the user | sends to others or changes data | money, deleting or regulated data",
	}
}

// ComplexityLabel is the plain word for a difficulty number from 1 to 5.
func ComplexityLabel(number int) string {
	switch number {
	case 1:
		return "very easy"
	case 2:
		return "easy"
	case 3:
		return complexityValueMedium
	case 4:
		return "hard"
	case 5:
		return "very hard"
	}
	return complexityValueMedium
}

// ComplexityThinkingLabel is the plain word for how much thinking a number allows.
func ComplexityThinkingLabel(number int) string {
	switch number {
	case 1:
		return complexityValueNone
	case 2:
		return "short"
	case 3:
		return complexityValueMedium
	case 4:
		return "long"
	case 5:
		return "longest, but still limited"
	}
	return complexityValueMedium
}
