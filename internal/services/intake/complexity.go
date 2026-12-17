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

// complexityReason is one row of the score's reasons before it gets its JSON tags.
type complexityReason struct {
	fact   string
	value  string
	points int
	quote  string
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

func stepsPoints(text string) (int, string) {
	if strings.Contains(text, "10 or more") || strings.Contains(text, "10+") || strings.Contains(text, "more than 9") {
		return 2, "10 or more"
	}
	if strings.Contains(text, "5 to 9") || strings.Contains(text, "5-9") || strings.Contains(text, "5 and 9") {
		return 1, "5 to 9"
	}
	if strings.Contains(text, "up to 4") || strings.Contains(text, "4 or fewer") || strings.Contains(text, "fewer than 5") {
		return 0, "up to 4"
	}
	if count := parseNonNegativeCount(text); count >= 0 {
		switch {
		case count >= 10:
			return 2, "10 or more"
		case count >= 5:
			return 1, "5 to 9"
		default:
			return 0, "up to 4"
		}
	}
	return directPointText(text)
}

func outsideServicesPoints(text string) (int, string) {
	if strings.Contains(text, "5 or more") || strings.Contains(text, "5+") || strings.Contains(text, "more than 4") {
		return 2, "5 or more"
	}
	if strings.Contains(text, "3 or 4") || strings.Contains(text, "3-4") || strings.Contains(text, "three or four") {
		return 1, "3 or 4"
	}
	if strings.Contains(text, "up to 2") || strings.Contains(text, "2 or fewer") || strings.Contains(text, "fewer than 3") {
		return 0, "up to 2"
	}
	if count := parseNonNegativeCount(text); count >= 0 {
		switch {
		case count >= 5:
			return 2, "5 or more"
		case count >= 3:
			return 1, "3 or 4"
		default:
			return 0, "up to 2"
		}
	}
	return directPointText(text)
}

func decisionsPoints(text string) (int, string) {
	if strings.Contains(text, "none") || strings.Contains(text, "no decision") {
		return 0, "none"
	}
	if strings.Contains(text, "approval") || strings.Contains(text, "retries") || strings.Contains(text, "retry") || strings.Contains(text, "logging") {
		if !strings.ContainsAny(text, "123") && !strings.Contains(text, "few") && !strings.Contains(text, "several") {
			return 0, "none"
		}
	}
	if strings.Contains(text, "3 or more") || strings.Contains(text, "3+") || strings.Contains(text, "several") || strings.Contains(text, "many") {
		return 2, "3 or more"
	}
	if strings.Contains(text, "1 or 2") || strings.Contains(text, "1-2") || strings.Contains(text, "one or two") || strings.Contains(text, "few") {
		return 1, "1 or 2"
	}
	if count := parseNonNegativeCount(text); count >= 0 {
		switch {
		case count >= 3:
			return 2, "3 or more"
		case count >= 1:
			return 1, "1 or 2"
		default:
			return 0, "none"
		}
	}
	return directPointText(text)
}

func aiWorkPoints(text string) (int, string) {
	if strings.Contains(text, "together") || strings.Contains(text, "several agents") || strings.Contains(text, "multi-agent") || strings.Contains(text, "agents") && strings.Contains(text, "work") {
		return 2, "agents that work together"
	}
	if strings.Contains(text, "none") || strings.Contains(text, "no ai") || strings.Contains(text, "one text") || strings.Contains(text, "a single text") || strings.Contains(text, "one answer") {
		return 0, "none or one text"
	}
	if strings.Contains(text, "several") || strings.Contains(text, "agent with tools") || strings.Contains(text, "one agent") || strings.Contains(text, "tools") {
		return 1, "several AI steps or one agent with tools"
	}
	return directPointText(text)
}

func ownLogicPoints(text string) (int, string) {
	if strings.Contains(text, "none") || strings.Contains(text, "no own") {
		return 0, "none"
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
	if strings.Contains(text, "money") || strings.Contains(text, "payment") || strings.Contains(text, "pay") || strings.Contains(text, "delete") || strings.Contains(text, "deleting") || strings.Contains(text, "regulated") || strings.Contains(text, "financial") {
		return 2, "money, deleting or regulated data"
	}
	if strings.Contains(text, "others") || strings.Contains(text, "changes data") || strings.Contains(text, "change data") || strings.Contains(text, "writes") || strings.Contains(text, "sends to") {
		return 1, "sends to others or changes data"
	}
	if strings.Contains(text, "only to the user") || strings.Contains(text, "only me") || strings.Contains(text, "only you") || strings.Contains(text, "none") {
		return 0, "sends only to the user"
	}
	return directPointText(text)
}

func unclearWishesPoints(text string) (int, string) {
	if strings.Contains(text, "none") || text == "0" || strings.Contains(text, "no unclear") {
		return 0, "none"
	}
	if strings.Contains(text, "one") || strings.Contains(text, "more") || text == "1" || text == "2" || strings.Contains(text, "yes") || strings.Contains(text, "conflict") || strings.Contains(text, "unclear") {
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
		return "medium"
	case 4:
		return "hard"
	case 5:
		return "very hard"
	}
	return "medium"
}

// ComplexityThinkingLabel is the plain word for how much thinking a number allows.
func ComplexityThinkingLabel(number int) string {
	switch number {
	case 1:
		return "none"
	case 2:
		return "short"
	case 3:
		return "medium"
	case 4:
		return "long"
	case 5:
		return "longest, but still limited"
	}
	return "medium"
}
