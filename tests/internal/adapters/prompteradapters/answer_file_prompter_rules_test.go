package prompteradapters_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// prompterRulesChoiceQuestion is a valid single_choice question the tests change one field of.
func prompterRulesChoiceQuestion() sharedmodels.Question {
	return sharedmodels.Question{
		ID:   "account_tier",
		Slot: "tier",
		Text: "Which account tier?",
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: "free"},
			{Value: "basic", Label: "Basic plan"},
			{Value: "pro"},
		},
	}
}

// prompterRulesQuestionOfKind returns a valid question of the given kind.
func prompterRulesQuestionOfKind(kind string) sharedmodels.Question {
	question := prompterRulesChoiceQuestion()
	question.Kind = kind
	if kind == sharedmodels.QuestionKindFreeText || kind == sharedmodels.QuestionKindConfirm {
		question.Options = nil
	}
	return question
}

// T01 (R01): a models.Answer round-trips through JSON unchanged and uses the tags of the spec.
func TestAnswerRoundTripsThroughJSON(t *testing.T) {
	original := sharedmodels.Answer{QuestionID: "q1", Values: []string{"a", "b"}, UsedDefault: true}

	encoded, err := json.Marshal(original)
	if err != nil {
		t.Fatalf("expected the answer to encode, got %v", err)
	}
	if !strings.Contains(string(encoded), `"question_id":"q1"`) || !strings.Contains(string(encoded), `"used_default":true`) {
		t.Fatalf("expected the json tags question_id and used_default, got %s", encoded)
	}
	var decoded sharedmodels.Answer
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("expected the answer to decode, got %v", err)
	}
	if !reflect.DeepEqual(original, decoded) {
		t.Fatalf("expected %v after the round trip, got %v", original, decoded)
	}
}

// T02 (R02, E36, E38, E39): each broken rule of CheckQuestion gives ErrInvalidQuestion with its reason.
func TestCheckQuestionRejectsEachBrokenRule(t *testing.T) {
	testCases := []struct {
		name           string
		change         func(question *sharedmodels.Question)
		expectedReason string
	}{
		{"rule 1 blank id", func(question *sharedmodels.Question) { question.ID = "  " }, "id is blank"},
		{"rule 2 blank text", func(question *sharedmodels.Question) { question.Text = "" }, "text is blank"},
		{"rule 3 unknown kind", func(question *sharedmodels.Question) { question.Kind = "ranking" }, `kind "ranking" is not single_choice, multi_choice, free_text or confirm`},
		{"rule 3 kind is case sensitive (E39)", func(question *sharedmodels.Question) { question.Kind = "Single_Choice" }, `kind "Single_Choice" is not single_choice, multi_choice, free_text or confirm`},
		{"rule 4 no options", func(question *sharedmodels.Question) { question.Options = []sharedmodels.QuestionOption{} }, "a choice question needs at least one option"},
		{"rule 4 nil options (E39)", func(question *sharedmodels.Question) { question.Options = nil }, "a choice question needs at least one option"},
		{"rule 5 blank option value", func(question *sharedmodels.Question) { question.Options[1].Value = " " }, "option 2 has a blank value"},
		{"rule 6 duplicate value ignoring case", func(question *sharedmodels.Question) { question.Options[2].Value = "FREE" }, `option value "FREE" appears twice`},
		{"rule 7 comma in multi choice value", func(question *sharedmodels.Question) {
			question.Kind = sharedmodels.QuestionKindMultiChoice
			question.Options[0].Value = "a,b"
		}, `option value "a,b" contains a comma`},
		{"rule 8 free text with options", func(question *sharedmodels.Question) { question.Kind = sharedmodels.QuestionKindFreeText }, "a free_text question cannot have options"},
		{"rule 8 confirm with options", func(question *sharedmodels.Question) { question.Kind = sharedmodels.QuestionKindConfirm }, "a confirm question cannot have options"},
		{"rule 9 default is not an option", func(question *sharedmodels.Question) { question.Default = "gold" }, `default "gold" is not a valid answer: "gold" is not one of the options`},
		{"rule 9 multi default with an empty item (E36)", func(question *sharedmodels.Question) {
			question.Kind = sharedmodels.QuestionKindMultiChoice
			question.Default = "free, ,pro"
		}, `default "free, ,pro" is not a valid answer: leave no empty item between commas`},
		{"rule 9 multi default of only a comma (E36)", func(question *sharedmodels.Question) {
			question.Kind = sharedmodels.QuestionKindMultiChoice
			question.Default = ","
		}, `default "," is not a valid answer: this question needs an answer`},
		{"rule 9 free text default too long (E38)", func(question *sharedmodels.Question) {
			question.Kind = sharedmodels.QuestionKindFreeText
			question.Options = nil
			question.Default = strings.Repeat("a", prompteradapters.MaxAnswerTextBytes+1)
		}, `default "` + strings.Repeat("a", prompteradapters.MaxAnswerTextBytes+1) + `" is not a valid answer: is longer than 65536 bytes`},
		{"rule 10 recommended is not an option", func(question *sharedmodels.Question) { question.Recommended = "gold" }, `recommended "gold" is not a valid answer: "gold" is not one of the options`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			question := prompterRulesChoiceQuestion()
			testCase.change(&question)

			err := prompteradapters.CheckQuestion(question)

			var invalidQuestion *sharederrors.ErrInvalidQuestion
			if !errors.As(err, &invalidQuestion) {
				t.Fatalf("expected ErrInvalidQuestion, got %v", err)
			}
			if invalidQuestion.Reason != testCase.expectedReason {
				t.Fatalf("expected reason %q, got %q", testCase.expectedReason, invalidQuestion.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Fatalf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T02 (R02): a valid question of each kind passes, with and without default and recommended.
func TestCheckQuestionAcceptsAValidQuestionOfEachKind(t *testing.T) {
	singleChoice := prompterRulesQuestionOfKind(sharedmodels.QuestionKindSingleChoice)
	singleChoice.Default = "basic"
	singleChoice.Recommended = "pro"
	multiChoice := prompterRulesQuestionOfKind(sharedmodels.QuestionKindMultiChoice)
	multiChoice.Default = "free, pro"
	freeText := prompterRulesQuestionOfKind(sharedmodels.QuestionKindFreeText)
	freeText.Default = "anything"
	freeText.Recommended = "something else"
	confirm := prompterRulesQuestionOfKind(sharedmodels.QuestionKindConfirm)
	confirm.Default = "Y"

	for _, question := range []sharedmodels.Question{singleChoice, multiChoice, freeText, confirm} {
		if err := prompteradapters.CheckQuestion(question); err != nil {
			t.Fatalf("expected a %s question to pass, got %v", question.Kind, err)
		}
	}
}

// T03 (R03, E05, E08, E09, E33, E34, E35): trim, ignore case, value before label.
func TestMatchQuestionOptionMatchesValueThenLabelIgnoringCase(t *testing.T) {
	question := sharedmodels.Question{
		ID: "q", Text: "Pick", Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: "5"},
			{Value: "1", Label: "b"},
			{Value: "b", Label: "Second"},
			{Value: "jp", Label: "日本語"},
			{Value: "school", Label: "École"},
			{Value: "dup1", Label: "Same"},
			{Value: "dup2", Label: "same"},
		},
	}
	testCases := []struct {
		name          string
		text          string
		expectedValue string
		expectedFound bool
	}{
		{"value with spaces around", "  5 ", "5", true},
		{"value ignoring case", "B", "b", true},
		{"value pass wins over another option's label (E34)", "b", "b", true},
		{"label ignoring case", "second", "b", true},
		{"unicode label typed exactly (E09)", "日本語", "jp", true},
		{"unicode case folding (E33)", "école", "school", true},
		{"two equal labels give the first (E35)", "SAME", "dup1", true},
		{"blank label falls back to the value (E35)", "5", "5", true},
		{"no match", "gold", "", false},
		{"blank text", "   ", "", false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actualValue, found := prompteradapters.MatchQuestionOption(question, testCase.text)

			if found != testCase.expectedFound || actualValue != testCase.expectedValue {
				t.Fatalf("expected (%q, %v), got (%q, %v)", testCase.expectedValue, testCase.expectedFound, actualValue, found)
			}
		})
	}
}

// T04 (R04): every kind gives its normalised values.
func TestResolveAnswerTextsNormalisesEachKind(t *testing.T) {
	testCases := []struct {
		name           string
		kind           string
		texts          []string
		expectedValues []string
	}{
		{"single by value", sharedmodels.QuestionKindSingleChoice, []string{" PRO "}, []string{"pro"}},
		{"single by label", sharedmodels.QuestionKindSingleChoice, []string{"basic plan"}, []string{"basic"}},
		{"multi in option order without repeats", sharedmodels.QuestionKindMultiChoice, []string{"pro", "free", "PRO"}, []string{"free", "pro"}},
		{"confirm y", sharedmodels.QuestionKindConfirm, []string{"y"}, []string{"yes"}},
		{"confirm YES", sharedmodels.QuestionKindConfirm, []string{" YES "}, []string{"yes"}},
		{"confirm n", sharedmodels.QuestionKindConfirm, []string{"N"}, []string{"no"}},
		{"confirm no", sharedmodels.QuestionKindConfirm, []string{"No"}, []string{"no"}},
		{"free text trimmed", sharedmodels.QuestionKindFreeText, []string{"  post daily  "}, []string{"post daily"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			question := prompterRulesQuestionOfKind(testCase.kind)

			actualValues, err := prompteradapters.ResolveAnswerTexts(question, testCase.texts)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if !reflect.DeepEqual(actualValues, testCase.expectedValues) {
				t.Fatalf("expected %v, got %v", testCase.expectedValues, actualValues)
			}
		})
	}
}

// T05 (R05): every reason text of the spec, always exit 2.
func TestResolveAnswerTextsRejectsInvalidTextsWithReason(t *testing.T) {
	testCases := []struct {
		name           string
		kind           string
		texts          []string
		expectedReason string
	}{
		{"single blank", sharedmodels.QuestionKindSingleChoice, []string{"  "}, "this question needs an answer"},
		{"single no match", sharedmodels.QuestionKindSingleChoice, []string{"gold"}, `"gold" is not one of the options`},
		{"single two texts", sharedmodels.QuestionKindSingleChoice, []string{"free", "pro"}, "pick one option only"},
		{"multi no texts", sharedmodels.QuestionKindMultiChoice, nil, "this question needs an answer"},
		{"multi all blank", sharedmodels.QuestionKindMultiChoice, []string{" ", ""}, "this question needs an answer"},
		{"multi blank among others", sharedmodels.QuestionKindMultiChoice, []string{"free", "", "pro"}, "leave no empty item between commas"},
		{"multi no match", sharedmodels.QuestionKindMultiChoice, []string{"free", "gold"}, `"gold" is not one of the options`},
		{"confirm blank", sharedmodels.QuestionKindConfirm, []string{""}, "this question needs an answer"},
		{"confirm maybe", sharedmodels.QuestionKindConfirm, []string{"maybe"}, "answer yes or no"},
		{"confirm two texts", sharedmodels.QuestionKindConfirm, []string{"yes", "no"}, "give one answer only"},
		{"free text blank", sharedmodels.QuestionKindFreeText, []string{" "}, "this question needs an answer"},
		{"free text two texts", sharedmodels.QuestionKindFreeText, []string{"a", "b"}, "give one answer only"},
		{"too long", sharedmodels.QuestionKindFreeText, []string{strings.Repeat("a", prompteradapters.MaxAnswerTextBytes+1)}, "is longer than 65536 bytes"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			question := prompterRulesQuestionOfKind(testCase.kind)

			_, err := prompteradapters.ResolveAnswerTexts(question, testCase.texts)

			var invalidAnswer *sharederrors.ErrInvalidAnswer
			if !errors.As(err, &invalidAnswer) {
				t.Fatalf("expected ErrInvalidAnswer, got %v", err)
			}
			if invalidAnswer.Reason != testCase.expectedReason {
				t.Fatalf("expected reason %q, got %q", testCase.expectedReason, invalidAnswer.Reason)
			}
			if invalidAnswer.QuestionID != question.ID {
				t.Fatalf("expected question id %q, got %q", question.ID, invalidAnswer.QuestionID)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Fatalf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T06 (R06, E37): DefaultAnswer is false without a default, and otherwise resolved with UsedDefault true.
func TestDefaultAnswerResolvesTheDefault(t *testing.T) {
	withoutDefault := prompterRulesChoiceQuestion()
	if _, hasDefault := prompteradapters.DefaultAnswer(withoutDefault); hasDefault {
		t.Fatal("expected no default answer for a blank default")
	}
	blankDefault := prompterRulesChoiceQuestion()
	blankDefault.Default = "   "
	if _, hasDefault := prompteradapters.DefaultAnswer(blankDefault); hasDefault {
		t.Fatal("expected no default answer for a blank-only default")
	}

	single := prompterRulesChoiceQuestion()
	single.Default = "BASIC"
	multi := prompterRulesQuestionOfKind(sharedmodels.QuestionKindMultiChoice)
	multi.Default = "pro, free"
	confirm := prompterRulesQuestionOfKind(sharedmodels.QuestionKindConfirm)
	confirm.Default = "Y"
	freeText := prompterRulesQuestionOfKind(sharedmodels.QuestionKindFreeText)
	freeText.Default = "a, b"

	testCases := []struct {
		name           string
		question       sharedmodels.Question
		expectedValues []string
	}{
		{"single", single, []string{"basic"}},
		{"multi is split on commas", multi, []string{"free", "pro"}},
		{"confirm is normalised to yes (E37)", confirm, []string{"yes"}},
		{"free text is not split", freeText, []string{"a, b"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			answer, hasDefault := prompteradapters.DefaultAnswer(testCase.question)

			if !hasDefault {
				t.Fatal("expected a default answer")
			}
			expected := sharedmodels.Answer{QuestionID: testCase.question.ID, Values: testCase.expectedValues, UsedDefault: true}
			if !reflect.DeepEqual(answer, expected) {
				t.Fatalf("expected %v, got %v", expected, answer)
			}
		})
	}
}

// F4: a non-person answer path refuses "use N" on a confirm question; only yes/no is allowed there.
func TestResolveAnswerTextsConfirmRejectsUseNumber(t *testing.T) {
	confirm := prompterRulesQuestionOfKind(sharedmodels.QuestionKindConfirm)
	if _, err := prompteradapters.ResolveAnswerTexts(confirm, []string{"Use 4"}); err == nil {
		t.Fatalf("expected use 4 to be refused in a non-person answer path")
	}
	if _, err := prompteradapters.ResolveAnswerTexts(confirm, []string{"use 9"}); err == nil {
		t.Errorf("expected use 9 to be refused")
	}
}

// F4: a person confirm answer accepts "use N" through the separate person resolver.
func TestResolvePersonAnswerTextsConfirmAcceptsUseNumber(t *testing.T) {
	confirm := prompterRulesQuestionOfKind(sharedmodels.QuestionKindConfirm)
	values, err := prompteradapters.ResolvePersonAnswerTexts(confirm, []string{"Use 4"})
	if err != nil || len(values) != 1 || values[0] != "use 4" {
		t.Fatalf("expected use 4, got %v %v", values, err)
	}
	if _, err := prompteradapters.ResolvePersonAnswerTexts(confirm, []string{"use 9"}); err == nil {
		t.Errorf("expected use 9 to be refused")
	}
}

// prompterRulesTypedOtherQuestion is the tier question that also takes a typed answer that is not an option.
func prompterRulesTypedOtherQuestion() sharedmodels.Question {
	question := prompterRulesChoiceQuestion()
	question.AllowOther = true
	return question
}

func TestResolveSingleChoiceWithTypedOtherStillMatchesOptionsByValueAndLabel(t *testing.T) {
	question := prompterRulesTypedOtherQuestion()
	paddedLabel := " Basic plan " // a label typed with spaces around it still matches
	for text, expectedValue := range map[string]string{"PRO": "pro", paddedLabel: "basic", "basic": "basic"} {
		values, err := prompteradapters.ResolveAnswerTexts(question, []string{text})
		if err != nil || !reflect.DeepEqual(values, []string{expectedValue}) {
			t.Fatalf("text %q: expected [%s], got %v (%v)", text, expectedValue, values, err)
		}
	}
}

func TestResolveSingleChoiceWithTypedOtherAcceptsTheTrimmedTypedText(t *testing.T) {
	values, err := prompteradapters.ResolveAnswerTexts(prompterRulesTypedOtherQuestion(), []string{"  enterprise plan  "})

	if err != nil || !reflect.DeepEqual(values, []string{"enterprise plan"}) {
		t.Fatalf("expected the trimmed typed text as the value, got %v (%v)", values, err)
	}
}

func TestResolveSingleChoiceWithoutTypedOtherRefusesATextThatIsNoOption(t *testing.T) {
	_, err := prompteradapters.ResolveAnswerTexts(prompterRulesChoiceQuestion(), []string{"enterprise plan"})

	var invalidAnswer *sharederrors.ErrInvalidAnswer
	if !errors.As(err, &invalidAnswer) || !strings.Contains(invalidAnswer.Reason, "is not one of the options") {
		t.Fatalf("expected ErrInvalidAnswer naming the options, got %v", err)
	}
}

func TestResolveSingleChoiceWithTypedOtherRefusesABlankText(t *testing.T) {
	_, err := prompteradapters.ResolveAnswerTexts(prompterRulesTypedOtherQuestion(), []string{"   "})

	var invalidAnswer *sharederrors.ErrInvalidAnswer
	if !errors.As(err, &invalidAnswer) || invalidAnswer.Reason != "this question needs an answer" {
		t.Fatalf("expected ErrInvalidAnswer asking for an answer, got %v", err)
	}
}

func TestCheckQuestionAcceptsATypedOtherDefaultAndRecommendation(t *testing.T) {
	question := prompterRulesTypedOtherQuestion()
	question.Default = "enterprise plan"
	question.Recommended = "team plan"

	if err := prompteradapters.CheckQuestion(question); err != nil {
		t.Fatalf("expected the question to be valid, got %v", err)
	}
	defaultAnswer, hasDefault := prompteradapters.DefaultAnswer(question)
	if !hasDefault || !reflect.DeepEqual(defaultAnswer.Values, []string{"enterprise plan"}) || !defaultAnswer.UsedDefault {
		t.Fatalf("expected the typed default as the default answer, got %+v (%v)", defaultAnswer, hasDefault)
	}
	if recommended := prompteradapters.RecommendedValues(question); !reflect.DeepEqual(recommended, []string{"team plan"}) {
		t.Fatalf("expected the typed recommendation, got %v", recommended)
	}
}

func TestCheckQuestionStillRefusesANonOptionDefaultWithoutTypedOther(t *testing.T) {
	question := prompterRulesChoiceQuestion()
	question.Default = "enterprise plan"

	var invalidQuestion *sharederrors.ErrInvalidQuestion
	if err := prompteradapters.CheckQuestion(question); !errors.As(err, &invalidQuestion) {
		t.Fatalf("expected ErrInvalidQuestion, got %v", err)
	}
}

func TestCheckQuestionRefusesTypedOtherOnAQuestionThatIsNotSingleChoice(t *testing.T) {
	for _, kind := range []string{sharedmodels.QuestionKindFreeText, sharedmodels.QuestionKindMultiChoice, sharedmodels.QuestionKindConfirm} {
		question := prompterRulesQuestionOfKind(kind)
		question.AllowOther = true

		err := prompteradapters.CheckQuestion(question)

		var invalidQuestion *sharederrors.ErrInvalidQuestion
		if !errors.As(err, &invalidQuestion) || !strings.Contains(err.Error(), "allow_other is only for a single_choice question") {
			t.Fatalf("kind %s: expected ErrInvalidQuestion about allow_other, got %v", kind, err)
		}
	}
}

func TestQuestionAllowOtherRoundTripsThroughJSONAndIsLeftOutWhenFalse(t *testing.T) {
	encoded, err := json.Marshal(prompterRulesTypedOtherQuestion())
	if err != nil || !strings.Contains(string(encoded), `"allow_other":true`) {
		t.Fatalf("expected allow_other in the JSON, got %s (%v)", encoded, err)
	}
	plain, err := json.Marshal(prompterRulesChoiceQuestion())
	if err != nil || strings.Contains(string(plain), "allow_other") {
		t.Fatalf("expected no allow_other when false, got %s (%v)", plain, err)
	}
}
