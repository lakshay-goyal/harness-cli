package verify

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The keys every part of a holistic verdict must have, exactly (spec S48 §4.1, §4.5 rules 1 and 2).
var (
	holisticVerdictTopLevelKeys  = []string{"criteria", "unstated_expectation_risks", "outputs"}
	holisticVerdictCriterionKeys = []string{"id", "verdict", shared.HolisticKeyEvidence, shared.HolisticKeyOutputIDs}
	holisticVerdictRiskKeys      = []string{"risk", shared.HolisticKeyEvidence, shared.HolisticKeyOutputIDs}
	holisticVerdictRatingKeys    = []string{"output_id", "acceptable", shared.HolisticKeyReason}
)

// guardSimulationCanBeJudged allows only a completed simulation whose summary belongs to the requested run (R04).
func guardSimulationCanBeJudged(simulationRunID string, summary verifymodels.SimulationSummary) error {
	if summary.Status != verifymodels.SimulationStatusCompleted {
		return verifyerrors.NewErrSimulationNotCompleted(simulationRunID, summary.Status)
	}
	if summary.RunID != simulationRunID {
		summaryPath := holisticSimulationFilePath(simulationRunID, verifymodels.SimulationSummaryFileName)
		return simulateerrors.NewErrSimulationOutputUnreadable(summaryPath, 0, "run_id is "+summary.RunID)
	}
	return nil
}

// isMissingHolisticJudge reports whether no judge can run at all; trying again would not help (R13).
func isMissingHolisticJudge(err error) bool {
	var unavailableError *verifyerrors.ErrJudgeUnavailable
	var noJudgeError *verifyerrors.ErrNoJudgeAvailable
	return errors.As(err, &unavailableError) || errors.As(err, &noJudgeError)
}

// isHolisticJudgeInfraFailure reports whether a judge error is an infrastructure failure: every exit-9
// judge error, a failure while preparing the judge, and a missing judge (R13, D07).
func isHolisticJudgeInfraFailure(err error) bool {
	var preparingError *verifyerrors.ErrPreparingJudge
	if errors.As(err, &preparingError) {
		return true
	}
	return sharederrors.ExitCodeFor(err) == sharederrors.ExitCodeDependencyUnavailable
}

// holisticVerdictProblem says why a judge answer broke a §4.5 rule. It never leaves the service.
type holisticVerdictProblem struct {
	reason string
}

func (problem *holisticVerdictProblem) Error() string {
	return "the holistic verdict is invalid: " + problem.reason
}

// newHolisticVerdictProblem creates a holisticVerdictProblem with a formatted reason.
func newHolisticVerdictProblem(format string, arguments ...any) error {
	return &holisticVerdictProblem{reason: fmt.Sprintf(format, arguments...)}
}

// ParseHolisticVerdict checks a verdict against §4.5 and returns it with criteria in intent order.
// The first rule that fails gives the reason.
func ParseHolisticVerdict(verdictJSON []byte, criterionIDs []string, outputIDs []string) (types.HolisticVerdict, error) {
	// Rule 1: one JSON object with exactly the three keys.
	topLevelFields, err := decodeHolisticVerdictTopLevel(verdictJSON)
	if err != nil {
		return types.HolisticVerdict{}, err
	}
	// Rule 2: every entry has exactly its keys, with values of the right type and a known verdict.
	verdict, err := decodeHolisticVerdictLists(topLevelFields)
	if err != nil {
		return types.HolisticVerdict{}, err
	}
	// Rule 3: every intent criterion appears exactly once, and no other id.
	if err := checkHolisticCriterionIDs(verdict.Criteria, criterionIDs); err != nil {
		return types.HolisticVerdict{}, err
	}
	// Rule 4: evidence for every verdict that is not pass, and no text over the length limit.
	if err := checkHolisticVerdictTexts(verdict); err != nil {
		return types.HolisticVerdict{}, err
	}
	// Rule 5: every cited or rated output is in the materials, and each output is rated at most once.
	if err := checkHolisticVerdictOutputIDs(verdict, outputIDs); err != nil {
		return types.HolisticVerdict{}, err
	}
	// Rule 6: at most maxVerdictRisks risks, none of them blank.
	if err := checkHolisticVerdictRisks(verdict.Risks); err != nil {
		return types.HolisticVerdict{}, err
	}
	verdict.Criteria = orderHolisticCriteriaLikeIntent(verdict.Criteria, criterionIDs)
	return verdict, nil
}

// decodeHolisticVerdictTopLevel reads exactly one JSON object (trailing whitespace allowed) with the three keys.
func decodeHolisticVerdictTopLevel(verdictJSON []byte) (map[string]json.RawMessage, error) {
	decoder := json.NewDecoder(bytes.NewReader(verdictJSON))
	var firstValue json.RawMessage
	if err := decoder.Decode(&firstValue); err != nil {
		return nil, newHolisticVerdictProblem("the verdict is not JSON: %v", err)
	}
	var extraValue json.RawMessage
	if err := decoder.Decode(&extraValue); err != io.EOF {
		return nil, newHolisticVerdictProblem("the verdict has text after its JSON object")
	}
	return decodeHolisticVerdictObject("the verdict", firstValue, holisticVerdictTopLevelKeys)
}

// decodeHolisticVerdictLists decodes the three lists entry by entry into a HolisticVerdict.
func decodeHolisticVerdictLists(topLevelFields map[string]json.RawMessage) (types.HolisticVerdict, error) {
	verdict := types.HolisticVerdict{Criteria: []types.HolisticCriterionVerdict{}, Risks: []types.UnstatedExpectationRisk{}, Outputs: []types.HolisticOutputRating{}}
	criterionEntries, riskEntries, ratingEntries := []json.RawMessage{}, []json.RawMessage{}, []json.RawMessage{}
	if err := decodeHolisticVerdictValue("criteria", topLevelFields["criteria"], &criterionEntries); err != nil {
		return types.HolisticVerdict{}, err
	}
	if err := decodeHolisticVerdictValue("unstated_expectation_risks", topLevelFields["unstated_expectation_risks"], &riskEntries); err != nil {
		return types.HolisticVerdict{}, err
	}
	if err := decodeHolisticVerdictValue("outputs", topLevelFields["outputs"], &ratingEntries); err != nil {
		return types.HolisticVerdict{}, err
	}
	for index, entry := range criterionEntries {
		criterion, err := decodeHolisticCriterion(index, entry)
		if err != nil {
			return types.HolisticVerdict{}, err
		}
		verdict.Criteria = append(verdict.Criteria, criterion)
	}
	for index, entry := range riskEntries {
		risk, err := decodeHolisticRisk(index, entry)
		if err != nil {
			return types.HolisticVerdict{}, err
		}
		verdict.Risks = append(verdict.Risks, risk)
	}
	for index, entry := range ratingEntries {
		rating, err := decodeHolisticRating(index, entry)
		if err != nil {
			return types.HolisticVerdict{}, err
		}
		verdict.Outputs = append(verdict.Outputs, rating)
	}
	return verdict, nil
}

// holisticVerdictField is one key of a verdict object and where its decoded value goes.
type holisticVerdictField struct {
	key    string
	target any
}

// decodeHolisticCriterion decodes criteria[index] and checks its verdict is pass, warn, fail or unknown.
func decodeHolisticCriterion(index int, entry json.RawMessage) (types.HolisticCriterionVerdict, error) {
	location := fmt.Sprintf("criteria[%d]", index)
	criterion := types.HolisticCriterionVerdict{}
	verdictText := ""
	fields := []holisticVerdictField{
		{key: "id", target: &criterion.ID},
		{key: "verdict", target: &verdictText},
		{key: shared.HolisticKeyEvidence, target: &criterion.Evidence},
		{key: shared.HolisticKeyOutputIDs, target: &criterion.OutputIDs},
	}
	if err := decodeHolisticVerdictFields(location, entry, holisticVerdictCriterionKeys, fields); err != nil {
		return types.HolisticCriterionVerdict{}, err
	}
	status, isKnownVerdict := holisticCheckStatusForVerdict(verdictText)
	if !isKnownVerdict {
		return types.HolisticCriterionVerdict{}, newHolisticVerdictProblem("%s.verdict must be pass, warn, fail or unknown", location)
	}
	criterion.Status = status
	return criterion, nil
}

// decodeHolisticRisk decodes unstated_expectation_risks[index].
func decodeHolisticRisk(index int, entry json.RawMessage) (types.UnstatedExpectationRisk, error) {
	location := fmt.Sprintf("unstated_expectation_risks[%d]", index)
	risk := types.UnstatedExpectationRisk{}
	fields := []holisticVerdictField{
		{key: "risk", target: &risk.Risk},
		{key: shared.HolisticKeyEvidence, target: &risk.Evidence},
		{key: shared.HolisticKeyOutputIDs, target: &risk.OutputIDs},
	}
	if err := decodeHolisticVerdictFields(location, entry, holisticVerdictRiskKeys, fields); err != nil {
		return types.UnstatedExpectationRisk{}, err
	}
	return risk, nil
}

// decodeHolisticRating decodes outputs[index].
func decodeHolisticRating(index int, entry json.RawMessage) (types.HolisticOutputRating, error) {
	location := fmt.Sprintf("outputs[%d]", index)
	rating := types.HolisticOutputRating{}
	fields := []holisticVerdictField{
		{key: "output_id", target: &rating.OutputID},
		{key: "acceptable", target: &rating.Acceptable},
		{key: shared.HolisticKeyReason, target: &rating.Reason},
	}
	if err := decodeHolisticVerdictFields(location, entry, holisticVerdictRatingKeys, fields); err != nil {
		return types.HolisticOutputRating{}, err
	}
	return rating, nil
}

// decodeHolisticVerdictFields checks the object has exactly the keys, then decodes every field into its target.
func decodeHolisticVerdictFields(location string, entry json.RawMessage, keys []string, fields []holisticVerdictField) error {
	objectFields, err := decodeHolisticVerdictObject(location, entry, keys)
	if err != nil {
		return err
	}
	for _, field := range fields {
		if err := decodeHolisticVerdictValue(location+"."+field.key, objectFields[field.key], field.target); err != nil {
			return err
		}
	}
	return nil
}

// decodeHolisticVerdictObject decodes a JSON object and checks it has exactly the given keys.
// An unknown key is reported before a missing one, both in a fixed order.
func decodeHolisticVerdictObject(location string, raw json.RawMessage, keys []string) (map[string]json.RawMessage, error) {
	objectFields := map[string]json.RawMessage{}
	if err := decodeHolisticVerdictValue(location, raw, &objectFields); err != nil {
		return nil, err
	}
	foundKeys := []string{}
	for key := range objectFields {
		foundKeys = append(foundKeys, key)
	}
	sort.Strings(foundKeys)
	for _, key := range foundKeys {
		if !holisticListHas(keys, key) {
			return nil, newHolisticVerdictProblem("%s has unknown key %q", location, key)
		}
	}
	for _, key := range keys {
		if _, found := objectFields[key]; !found {
			return nil, newHolisticVerdictProblem("%s is missing key %q", location, key)
		}
	}
	return objectFields, nil
}

// decodeHolisticVerdictValue decodes one JSON value into target. null is refused, because the schema
// allows no null anywhere and Go would silently turn it into an empty value.
func decodeHolisticVerdictValue(location string, raw json.RawMessage, target any) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return newHolisticVerdictProblem("%s must not be null", location)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return newHolisticVerdictProblem("%s has the wrong type", location)
	}
	return nil
}

// holisticCheckStatusForVerdict maps a verdict word of the schema to its check status.
func holisticCheckStatusForVerdict(verdictText string) (sharedmodels.CheckStatus, bool) {
	switch verdictText {
	case "pass":
		return sharedmodels.CheckStatusPass, true
	case "warn":
		return sharedmodels.CheckStatusWarn, true
	case "fail":
		return sharedmodels.CheckStatusFail, true
	case shared.UnknownValueText:
		return sharedmodels.CheckStatusUnknown, true
	}
	return "", false
}

// checkHolisticCriterionIDs checks every intent criterion appears exactly once and no other id does.
func checkHolisticCriterionIDs(criteria []types.HolisticCriterionVerdict, criterionIDs []string) error {
	seenIDs := map[string]bool{}
	for index, criterion := range criteria {
		if !holisticListHas(criterionIDs, criterion.ID) {
			return newHolisticVerdictProblem("criteria[%d].id %q is not a success criterion", index, criterion.ID)
		}
		if seenIDs[criterion.ID] {
			return newHolisticVerdictProblem("criteria[%d].id %q appears more than once", index, criterion.ID)
		}
		seenIDs[criterion.ID] = true
	}
	for _, criterionID := range criterionIDs {
		if !seenIDs[criterionID] {
			return newHolisticVerdictProblem("criteria is missing %s", criterionID)
		}
	}
	return nil
}

// checkHolisticVerdictTexts checks evidence is given for every verdict that is not pass, and no text is too long.
func checkHolisticVerdictTexts(verdict types.HolisticVerdict) error {
	for index, criterion := range verdict.Criteria {
		location := fmt.Sprintf("criteria[%d].evidence", index)
		if criterion.Status != sharedmodels.CheckStatusPass && strings.TrimSpace(criterion.Evidence) == "" {
			return newHolisticVerdictProblem("%s is required for verdict %s", location, criterion.Status)
		}
		if err := checkHolisticTextLength(location, criterion.Evidence); err != nil {
			return err
		}
	}
	for index, risk := range verdict.Risks {
		if err := checkHolisticTextLength(fmt.Sprintf("unstated_expectation_risks[%d].risk", index), risk.Risk); err != nil {
			return err
		}
		if err := checkHolisticTextLength(fmt.Sprintf("unstated_expectation_risks[%d].evidence", index), risk.Evidence); err != nil {
			return err
		}
	}
	for index, rating := range verdict.Outputs {
		if err := checkHolisticTextLength(fmt.Sprintf("outputs[%d].reason", index), rating.Reason); err != nil {
			return err
		}
	}
	return nil
}

// checkHolisticTextLength refuses a text longer than maxVerdictTextRunes runes.
func checkHolisticTextLength(location string, text string) error {
	if utf8.RuneCountInString(text) > maxVerdictTextRunes {
		return newHolisticVerdictProblem("%s is longer than %d characters", location, maxVerdictTextRunes)
	}
	return nil
}

// checkHolisticVerdictOutputIDs checks every cited and rated output id was in the materials, and no output
// is rated twice.
func checkHolisticVerdictOutputIDs(verdict types.HolisticVerdict, outputIDs []string) error {
	for index, criterion := range verdict.Criteria {
		if err := checkHolisticCitedOutputs(fmt.Sprintf("criteria[%d].output_ids", index), criterion.OutputIDs, outputIDs); err != nil {
			return err
		}
	}
	for index, risk := range verdict.Risks {
		if err := checkHolisticCitedOutputs(fmt.Sprintf("unstated_expectation_risks[%d].output_ids", index), risk.OutputIDs, outputIDs); err != nil {
			return err
		}
	}
	ratedIDs := map[string]bool{}
	for index, rating := range verdict.Outputs {
		if !holisticListHas(outputIDs, rating.OutputID) {
			return newHolisticVerdictProblem("outputs[%d].output_id %q was not in the materials", index, rating.OutputID)
		}
		if ratedIDs[rating.OutputID] {
			return newHolisticVerdictProblem("outputs[%d].output_id %q is rated more than once", index, rating.OutputID)
		}
		ratedIDs[rating.OutputID] = true
	}
	return nil
}

// checkHolisticCitedOutputs checks every cited output id was in the materials.
func checkHolisticCitedOutputs(location string, citedIDs []string, outputIDs []string) error {
	for _, citedID := range citedIDs {
		if !holisticListHas(outputIDs, citedID) {
			return newHolisticVerdictProblem("%s names %q, which was not in the materials", location, citedID)
		}
	}
	return nil
}

// checkHolisticVerdictRisks allows at most maxVerdictRisks risks and refuses a blank one.
func checkHolisticVerdictRisks(risks []types.UnstatedExpectationRisk) error {
	if len(risks) > maxVerdictRisks {
		return newHolisticVerdictProblem("unstated_expectation_risks lists %d risks; at most %d are allowed", len(risks), maxVerdictRisks)
	}
	for index, risk := range risks {
		if strings.TrimSpace(risk.Risk) == "" {
			return newHolisticVerdictProblem("unstated_expectation_risks[%d].risk is required", index)
		}
	}
	return nil
}

// orderHolisticCriteriaLikeIntent returns the criteria in the order of the intent's criterion ids.
// Rule 3 already proved each id appears exactly once.
func orderHolisticCriteriaLikeIntent(criteria []types.HolisticCriterionVerdict, criterionIDs []string) []types.HolisticCriterionVerdict {
	ordered := []types.HolisticCriterionVerdict{}
	for _, criterionID := range criterionIDs {
		for _, criterion := range criteria {
			if criterion.ID == criterionID {
				ordered = append(ordered, criterion)
			}
		}
	}
	return ordered
}

// holisticListHas reports whether the list holds the wanted text.
func holisticListHas(list []string, wanted string) bool {
	for _, text := range list {
		if text == wanted {
			return true
		}
	}
	return false
}
