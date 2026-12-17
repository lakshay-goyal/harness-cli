package design_test

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	design "harness_cli/internal/services/design"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// dataHandlingBaseDescription is the S38 option description the wrapper extends.
const dataHandlingBaseDescription = "score 0.88  $2.10/mo  ~15 approvals/wk  lint pass  review pass"

// dataHandlingRecordFile is the file the decorator writes.
const dataHandlingRecordFile = "runs/current/work/data_handling.json"

// dataHandlingFakePrompter answers every question with a scripted answer and remembers the questions.
type dataHandlingFakePrompter struct {
	answer    sharedmodels.Answer
	err       error
	questions []sharedmodels.Question
}

// Ask records the question and returns the script.
func (prompter *dataHandlingFakePrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return prompter.answer, prompter.err
}

// dataHandlingFakeInnerService is the S38 service the decorator wraps. RunDesign asks its question through
// the prompter it gets and then runs PickVariant like S38 does.
type dataHandlingFakeInnerService struct {
	harness             *dataHandlingHarness
	question            *sharedmodels.Question
	outcome             designmodels.DesignOutcome
	runError            error
	pickError           error
	pickedLetters       []string
	textAtPick          []string
	textAfterAnswer     string
	runCalls            int
	receivedNilPrompter bool
	proposeCounts       []int
	proposeResult       []designmodels.DesignVariant
	diffArguments       [][2]string
	diffResult          designmodels.VariantDiff
}

// ProposeVariants records the count and returns the scripted variants.
func (inner *dataHandlingFakeInnerService) ProposeVariants(ctx context.Context, count int) ([]designmodels.DesignVariant, error) {
	inner.proposeCounts = append(inner.proposeCounts, count)
	return inner.proposeResult, inner.runError
}

// RunDesign asks the scripted question and picks the answer, as S38 does.
func (inner *dataHandlingFakeInnerService) RunDesign(ctx context.Context, count int, prompter types.Prompter) (designmodels.DesignOutcome, error) {
	inner.runCalls++
	inner.receivedNilPrompter = prompter == nil
	outcome := inner.outcome
	if prompter == nil || inner.question == nil {
		return outcome, inner.runError
	}
	answer, err := prompter.Ask(*inner.question)
	if err != nil {
		return outcome, err
	}
	inner.textAfterAnswer = inner.harness.fileText(dataHandlingRecordFile)
	if len(answer.Values) == 0 {
		return outcome, inner.runError
	}
	if pickError := inner.PickVariant(answer.Values[0]); pickError != nil {
		return outcome, pickError
	}
	outcome.Picked = answer.Values[0]
	return outcome, inner.runError
}

// PickVariant records the letter and what data_handling.json held at that moment.
func (inner *dataHandlingFakeInnerService) PickVariant(letter string) error {
	inner.pickedLetters = append(inner.pickedLetters, letter)
	inner.textAtPick = append(inner.textAtPick, inner.harness.fileText(dataHandlingRecordFile))
	return inner.pickError
}

// DiffVariants records the letters and returns the scripted diff.
func (inner *dataHandlingFakeInnerService) DiffVariants(leftLetter string, rightLetter string) (designmodels.VariantDiff, error) {
	inner.diffArguments = append(inner.diffArguments, [2]string{leftLetter, rightLetter})
	return inner.diffResult, nil
}

func (inner *dataHandlingFakeInnerService) RepairSpec(context.Context, types.SpecRepairRequest, types.Prompter) (designmodels.SpecRepairOutcome, error) {
	return designmodels.SpecRepairOutcome{}, nil
}

func (inner *dataHandlingFakeInnerService) ConfirmHandEditedSpec(context.Context, types.Prompter) (designmodels.SpecEditOutcome, error) {
	return designmodels.SpecEditOutcome{}, nil
}

// dataHandlingWriteFailsFromStore fails the data_handling.json writes from a given write number on.
type dataHandlingWriteFailsFromStore struct {
	types.FileStore
	failFromWrite int
	writeCount    int
}

// WriteFile counts data_handling.json writes and fails from the chosen one on.
func (store *dataHandlingWriteFailsFromStore) WriteFile(relativePath string, data []byte) error {
	if designNormalizedPath(relativePath) != designNormalizedPath(dataHandlingRecordFile) {
		return store.FileStore.WriteFile(relativePath, data)
	}
	store.writeCount++
	if store.writeCount >= store.failFromWrite {
		return errors.New("disk full")
	}
	return store.FileStore.WriteFile(relativePath, data)
}

// dataHandlingNewDisclosingService builds the decorator over the fake inner service.
func (harness *dataHandlingHarness) newDisclosingService(inner types.DesignService, summaryService types.DataHandlingSummaryService) types.DisclosingDesignService {
	return design.NewDisclosingDesignService(types.DisclosingDesignServiceDependencies{
		Inner:        inner,
		DataHandling: summaryService,
		Logger:       slog.New(slog.NewTextHandler(harness.logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug})),
	})
}

// newInner builds the fake inner service for this harness.
func (harness *dataHandlingHarness) newInner() *dataHandlingFakeInnerService {
	return &dataHandlingFakeInnerService{harness: harness}
}

// dataHandlingPickQuestion builds the S38 pick question for some letters.
func dataHandlingPickQuestion(letters ...string) *sharedmodels.Question {
	options := []sharedmodels.QuestionOption{}
	for _, letter := range letters {
		options = append(options, sharedmodels.QuestionOption{Value: letter, Label: letter + " " + dataHandlingTestStyleOf(letter), Description: dataHandlingBaseDescription})
	}
	return &sharedmodels.Question{
		ID: "design.pick_variant", Slot: "variant", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Pick a design variant",
		Options: options, Recommended: "b", Why: "Highest weighted design score among variants that passed lint.",
	}
}

// dataHandlingOutcomeOf builds an outcome whose variants carry the given specs, in the given order.
func dataHandlingOutcomeOf(letters []string, specs map[string]*designmodels.WorkflowSpec) designmodels.DesignOutcome {
	variants := []designmodels.DesignVariant{}
	for _, letter := range letters {
		variants = append(variants, designmodels.DesignVariant{
			Record: designmodels.VariantRecord{Letter: letter, Style: dataHandlingTestStyleOf(letter)},
			Spec:   specs[letter],
		})
	}
	return designmodels.DesignOutcome{DesignRunID: "run-1", Variants: variants, Recommended: "b"}
}

// dataHandlingSaveABC saves a (local), b (declared) and c (undeclared connector) variants.
func dataHandlingSaveABC(t *testing.T, harness *dataHandlingHarness) {
	t.Helper()

	harness.saveVariant(t, "a", dataHandlingTestLocalSpec())
	harness.saveVariant(t, "b", dataHandlingTestDeclaredSpec())
	harness.saveVariant(t, "c", dataHandlingTestUndeclaredSpec())
}

// dataHandlingOptionDescriptions lists the descriptions of the options of a question by letter.
func dataHandlingOptionDescriptions(question sharedmodels.Question) map[string]string {
	descriptions := map[string]string{}
	for _, option := range question.Options {
		descriptions[option.Value] = option.Description
	}
	return descriptions
}

// T15 (R10, R11, E40): the wrapper adds the data text to every option and leaves the caller's question alone.
func TestRunDesignDisclosedAddsDataTextToPickOptionsWithoutChangingTheCallersQuestion(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	inner := harness.newInner()
	inner.question = dataHandlingPickQuestion("a", "b")
	prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{QuestionID: "design.pick_variant", Values: []string{"a"}}}

	_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 3, prompter)

	requireNoError(t, err, "RunDesignDisclosed")
	if len(prompter.questions) != 1 {
		t.Fatalf("expected one question, got %d", len(prompter.questions))
	}
	descriptions := dataHandlingOptionDescriptions(prompter.questions[0])
	if descriptions["a"] != dataHandlingBaseDescription+" · data: stays local" {
		t.Errorf("unexpected description of a: %q", descriptions["a"])
	}
	if descriptions["b"] != dataHandlingBaseDescription+" · data: 2 nodes send data out (api.anthropic.com, api.x.com)" {
		t.Errorf("unexpected description of b: %q", descriptions["b"])
	}
	if !reflect.DeepEqual(inner.question, dataHandlingPickQuestion("a", "b")) {
		t.Errorf("expected the caller's question to stay unchanged, got %+v", inner.question)
	}
	if prompter.questions[0].ID != "design.pick_variant" || prompter.questions[0].Recommended != "b" || prompter.questions[0].Text != "Pick a design variant" {
		t.Errorf("expected every other question field unchanged, got %+v", prompter.questions[0])
	}
}

// T2 (S05-028): accepting a one-variant design records variant a before the inner service gets the answer.
func TestRunDesignDisclosedRecordsTheOnlyVariantWhenTheUserAccepts(t *testing.T) {
	harness := newDataHandlingHarness(t)
	harness.saveVariant(t, "a", dataHandlingTestLocalSpec())
	inner := harness.newInner()
	inner.question = &sharedmodels.Question{
		ID: "design.single_variant", Kind: sharedmodels.QuestionKindSingleChoice, Text: "What do you want to do with this design?",
		Options: []sharedmodels.QuestionOption{{Value: "accept", Label: "accept"}, {Value: "change", Label: "change something"}, {Value: "alternatives", Label: "show alternatives"}},
	}
	prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{QuestionID: "design.single_variant", Values: []string{"accept"}}}

	_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 1, prompter)

	requireNoError(t, err, "RunDesignDisclosed")
	if !strings.Contains(inner.textAfterAnswer, `"variant": "a"`) {
		t.Errorf("expected the record of a before the accept answer came back, got %q", inner.textAfterAnswer)
	}
}

// T42 (E10): the short text shows one node as "1 node sends" and cuts hosts after three with ", +k more".
func TestRunDesignDisclosedShortTextShowsOneNodeAndMoreThanThreeHosts(t *testing.T) {
	harness := newDataHandlingHarness(t)
	oneNode := dataHandlingTestSpec(designmodels.SpecNode{ID: "post", Kind: designmodels.NodeKindLLM, DataEgress: []string{"api.x.com"}})
	manyNodes := dataHandlingTestSpec(
		designmodels.SpecNode{ID: "n1", Kind: designmodels.NodeKindLLM, DataEgress: []string{"e.example.com"}},
		designmodels.SpecNode{ID: "n2", Kind: designmodels.NodeKindLLM, DataEgress: []string{"b.example.com"}},
		designmodels.SpecNode{ID: "n3", Kind: designmodels.NodeKindLLM, DataEgress: []string{"d.example.com"}},
		designmodels.SpecNode{ID: "n4", Kind: designmodels.NodeKindLLM, DataEgress: []string{"a.example.com"}},
		designmodels.SpecNode{ID: "n5", Kind: designmodels.NodeKindLLM, DataEgress: []string{"c.example.com"}},
	)
	harness.saveVariant(t, "a", oneNode)
	harness.saveVariant(t, "b", manyNodes)
	inner := harness.newInner()
	inner.question = dataHandlingPickQuestion("a", "b")
	prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"a"}}}

	_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 2, prompter)

	requireNoError(t, err, "RunDesignDisclosed")
	descriptions := dataHandlingOptionDescriptions(prompter.questions[0])
	if descriptions["a"] != dataHandlingBaseDescription+" · data: 1 node sends data out (api.x.com)" {
		t.Errorf("unexpected description of a: %q", descriptions["a"])
	}
	if descriptions["b"] != dataHandlingBaseDescription+" · data: 5 nodes send data out (a.example.com, b.example.com, c.example.com, +2 more)" {
		t.Errorf("unexpected description of b: %q", descriptions["b"])
	}
}

// T43 (E11, R10): a variant with undeclared nodes shows only UNDECLARED and the ids, not the hosts.
func TestRunDesignDisclosedShortTextForUndeclaredNodesNamesThemAndHidesHosts(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	inner := harness.newInner()
	inner.question = dataHandlingPickQuestion("a", "c")
	prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"a"}}}

	_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 3, prompter)

	requireNoError(t, err, "RunDesignDisclosed")
	description := dataHandlingOptionDescriptions(prompter.questions[0])["c"]
	if description != dataHandlingBaseDescription+" · data: UNDECLARED: notify" {
		t.Errorf("unexpected description of c: %q", description)
	}
}

// T16 (R11, E16, E17, E21): other questions pass unchanged, a nil prompter stays nil, a prompter error is unchanged.
func TestRunDesignDisclosedPassesOtherQuestionsAndANilPrompterThrough(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	service := func(inner *dataHandlingFakeInnerService) types.DisclosingDesignService {
		return harness.newDisclosingService(inner, harness.summaryService)
	}

	nilInner := harness.newInner()
	nilInner.outcome = dataHandlingOutcomeOf([]string{"a"}, map[string]*designmodels.WorkflowSpec{"a": dataHandlingTestLocalSpec()})
	disclosed, err := service(nilInner).RunDesignDisclosed(context.Background(), 2, nil)
	requireNoError(t, err, "RunDesignDisclosed with a nil prompter")
	if !nilInner.receivedNilPrompter || len(disclosed.DataHandling) != 1 {
		t.Errorf("expected a nil prompter to be passed on and summaries returned, got nil=%v summaries=%d", nilInner.receivedNilPrompter, len(disclosed.DataHandling))
	}

	otherInner := harness.newInner()
	otherQuestion := sharedmodels.Question{ID: "design.other", Kind: sharedmodels.QuestionKindSingleChoice, Text: "Other", Options: []sharedmodels.QuestionOption{{Value: "a", Description: "plain"}}}
	otherInner.question = &otherQuestion
	otherPrompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"a"}}}
	_, otherError := service(otherInner).RunDesignDisclosed(context.Background(), 2, otherPrompter)
	requireNoError(t, otherError, "RunDesignDisclosed with another question")
	if len(otherPrompter.questions) != 1 || !reflect.DeepEqual(otherPrompter.questions[0], otherQuestion) {
		t.Errorf("expected the other question unchanged, got %+v", otherPrompter.questions)
	}

	closedInner := harness.newInner()
	closedInner.question = dataHandlingPickQuestion("a", "b")
	closedError := sharederrors.NewErrPromptInputClosed("design.pick_variant")
	closedInner.outcome = dataHandlingOutcomeOf([]string{"a", "b"}, map[string]*designmodels.WorkflowSpec{"a": dataHandlingTestLocalSpec(), "b": dataHandlingTestDeclaredSpec()})
	closedPrompter := &dataHandlingFakePrompter{err: closedError}
	partial, partialError := service(closedInner).RunDesignDisclosed(context.Background(), 2, closedPrompter)
	if !errors.Is(partialError, closedError) {
		t.Errorf("expected the prompter error unchanged, got %v", partialError)
	}
	requireExitCode(t, partialError, sharederrors.ExitCodeCancelled)
	if len(partial.DataHandling) != 2 || harness.hasFile(t, dataHandlingRecordFile) {
		t.Errorf("expected partial summaries and no record, got %d summaries", len(partial.DataHandling))
	}
}

// T17 (R11): when an option cannot be described the wrapper returns that error and never asks.
func TestRunDesignDisclosedDoesNotAskWhenAnOptionCannotBeDescribed(t *testing.T) {
	harness := newDataHandlingHarness(t)
	harness.saveVariant(t, "a", dataHandlingTestLocalSpec())
	inner := harness.newInner()
	inner.question = dataHandlingPickQuestion("a", "b")
	prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"a"}}}

	_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 2, prompter)

	var notFoundError *designerrors.ErrVariantNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrVariantNotFound, got %v", err)
	}
	if len(prompter.questions) != 0 {
		t.Errorf("expected the prompter not to be asked, got %d questions", len(prompter.questions))
	}
}

// T18 (R12): the record is saved before the answer goes back to the inner service.
func TestRunDesignDisclosedRecordsTheAnsweredVariantBeforeReturningTheAnswer(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	inner := harness.newInner()
	inner.question = dataHandlingPickQuestion("a", "b")
	prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"b"}}}

	_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 2, prompter)

	requireNoError(t, err, "RunDesignDisclosed")
	if !strings.Contains(inner.textAfterAnswer, `"variant": "b"`) || !strings.Contains(inner.textAfterAnswer, `"style": "cheapest"`) {
		t.Errorf("expected the record of b to exist when the answer came back, got %q", inner.textAfterAnswer)
	}
}

// T19 (R12, R14, E18): an answer with undeclared nodes is refused with exit 6 and nothing is written.
func TestRunDesignDisclosedRefusesAnAnswerWithUndeclaredNodes(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	inner := harness.newInner()
	inner.question = dataHandlingPickQuestion("a", "c")
	prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"c"}}}

	_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 3, prompter)

	var undeclaredError *designerrors.ErrDataHandlingUndeclared
	if !errors.As(err, &undeclaredError) {
		t.Fatalf("expected ErrDataHandlingUndeclared, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
	if undeclaredError.Letter != "c" || !reflect.DeepEqual(undeclaredError.NodeIDs, []string{"notify"}) {
		t.Errorf("expected variant c and node notify, got %+v", undeclaredError)
	}
	if harness.hasFile(t, dataHandlingRecordFile) || len(inner.pickedLetters) != 0 {
		t.Errorf("expected no file and no pick")
	}
}

// T59 (E41): an empty, unknown or upper-case answer writes no record and does not panic.
func TestRunDesignDisclosedWritesNoRecordForAnAnswerThatIsNotALetter(t *testing.T) {
	answers := [][]string{{}, {""}, {"z"}, {"B"}}
	for _, values := range answers {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		inner := harness.newInner()
		inner.question = dataHandlingPickQuestion("a", "b")
		prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: values}}

		_, _ = harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 2, prompter)

		if harness.hasFile(t, dataHandlingRecordFile) {
			t.Errorf("answer %q: expected no record", values)
		}
	}
}

// T20 (R13, E08): summaries come in letter order even when the inner call fails, and a failed pick restores the record.
func TestRunDesignDisclosedReturnsSummariesInLetterOrderEvenWhenTheInnerCallFails(t *testing.T) {
	t.Run("inner error keeps partial summaries", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		inner := harness.newInner()
		innerError := errors.New("inner failed")
		inner.runError = innerError
		inner.outcome = dataHandlingOutcomeOf([]string{"c", "a", "b"}, map[string]*designmodels.WorkflowSpec{
			"a": dataHandlingTestLocalSpec(), "b": dataHandlingTestDeclaredSpec(), "c": dataHandlingTestUndeclaredSpec(),
		})

		disclosed, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 3, nil)

		if !errors.Is(err, innerError) {
			t.Errorf("expected the inner error unchanged, got %v", err)
		}
		letters := []string{}
		for _, entry := range disclosed.DataHandling {
			letters = append(letters, entry.Letter)
		}
		if !reflect.DeepEqual(letters, []string{"a", "b", "c"}) {
			t.Fatalf("expected letter order, got %v", letters)
		}
		if !disclosed.DataHandling[0].Summary.StaysLocal || len(disclosed.DataHandling[2].Summary.UndeclaredNodeIDs) != 1 || disclosed.DataHandling[1].Style != "cheapest" {
			t.Errorf("unexpected summaries %+v", disclosed.DataHandling)
		}
		if disclosed.DesignOutcome.DesignRunID != "run-1" {
			t.Errorf("expected the S38 outcome to be carried, got %+v", disclosed.DesignOutcome)
		}
	})
	t.Run("failed pick restores the previous record", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord("previoushash")), "SaveRecord")
		previousText := harness.fileText(dataHandlingRecordFile)
		inner := harness.newInner()
		inner.question = dataHandlingPickQuestion("a", "b")
		inner.pickError = errors.New("gate cannot be recorded")
		prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"a"}}}

		_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 2, prompter)

		if !errors.Is(err, inner.pickError) {
			t.Errorf("expected the inner error unchanged, got %v", err)
		}
		if harness.fileText(dataHandlingRecordFile) != previousText {
			t.Errorf("expected the previous record back byte for byte")
		}
	})
	t.Run("failed pick deletes the new record when there was none", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		inner := harness.newInner()
		inner.question = dataHandlingPickQuestion("a", "b")
		inner.pickError = errors.New("gate cannot be recorded")
		prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"b"}}}

		_, err := harness.newDisclosingService(inner, harness.summaryService).RunDesignDisclosed(context.Background(), 2, prompter)

		if !errors.Is(err, inner.pickError) || harness.hasFile(t, dataHandlingRecordFile) {
			t.Errorf("expected the inner error and no record file, got %v", err)
		}
	})
}

// T21 (R14, R15, E09): a pick with undeclared nodes is refused with exit 6; inner is not called; nothing is written.
func TestPickVariantWithUndeclaredNodesReturnsDataHandlingUndeclaredAndWritesNothing(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	inner := harness.newInner()

	_, err := harness.newDisclosingService(inner, harness.summaryService).PickVariantDisclosed("c")

	var undeclaredError *designerrors.ErrDataHandlingUndeclared
	if !errors.As(err, &undeclaredError) {
		t.Fatalf("expected ErrDataHandlingUndeclared, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
	if len(inner.pickedLetters) != 0 || harness.hasFile(t, dataHandlingRecordFile) {
		t.Errorf("expected no pick and no file")
	}
}

// T22 (R15): the record is written first, then the inner pick runs and sees it.
func TestPickVariantRecordsThenCallsTheInnerPickInThatOrder(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	inner := harness.newInner()

	record, err := harness.newDisclosingService(inner, harness.summaryService).PickVariantDisclosed("b")

	requireNoError(t, err, "PickVariantDisclosed")
	if !reflect.DeepEqual(inner.pickedLetters, []string{"b"}) || len(inner.textAtPick) != 1 || !strings.Contains(inner.textAtPick[0], `"variant": "b"`) {
		t.Errorf("expected the inner pick to see the record of b, got %q", inner.textAtPick)
	}
	if record.Variant != "b" || !record.RecordedAt.Equal(testutil.FixedTime) || len(record.Summary.Flows) != 2 {
		t.Errorf("unexpected returned record %+v", record)
	}
}

// T23 (R15, E08, E23, E24, E27): a failed inner pick restores or deletes the record; load and restore failures.
func TestPickVariantWhenTheInnerPickFailsRestoresThePreviousRecordAndReturnsTheInnerError(t *testing.T) {
	t.Run("previous record is restored byte for byte", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		requireNoError(t, harness.summaryService.SaveRecord(dataHandlingTestRecord("previoushash")), "SaveRecord")
		previousText := harness.fileText(dataHandlingRecordFile)
		inner := harness.newInner()
		inner.pickError = errors.New("phase is not running")

		_, err := harness.newDisclosingService(inner, harness.summaryService).PickVariantDisclosed("b")

		if !errors.Is(err, inner.pickError) || harness.fileText(dataHandlingRecordFile) != previousText {
			t.Errorf("expected the inner error and the previous bytes back, got %v", err)
		}
	})
	t.Run("no previous record means the new one is deleted", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		inner := harness.newInner()
		inner.pickError = errors.New("phase is not running")

		_, err := harness.newDisclosingService(inner, harness.summaryService).PickVariantDisclosed("b")

		if !errors.Is(err, inner.pickError) || harness.hasFile(t, dataHandlingRecordFile) {
			t.Errorf("expected the inner error and no file, got %v", err)
		}
	})
	t.Run("restore failure logs a warning and keeps the inner error", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		oldHash := harness.saveProjectSpec(t, dataHandlingTestLocalSpec())
		previous := dataHandlingTestRecord(oldHash)
		previous.Variant = "a"
		requireNoError(t, harness.summaryService.SaveRecord(previous), "SaveRecord")
		failingStore := &dataHandlingWriteFailsFromStore{FileStore: harness.store, failFromWrite: 2}
		summaryService := harness.newSummaryServiceOn(failingStore)
		inner := harness.newInner()
		inner.pickError = errors.New("phase is not running")

		_, err := harness.newDisclosingService(inner, summaryService).PickVariantDisclosed("b")

		if !errors.Is(err, inner.pickError) {
			t.Errorf("expected the inner error unchanged, got %v", err)
		}
		if !strings.Contains(harness.logBuffer.String(), "level=WARN") {
			t.Errorf("expected a warning in the log, got %q", harness.logBuffer.String())
		}
		_, findError := harness.summaryService.FindRecorded()
		var staleError *designerrors.ErrDataHandlingStale
		if !errors.As(findError, &staleError) {
			t.Errorf("expected the left-over record to be stale, got %v", findError)
		}
	})
	t.Run("previous record cannot be read", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		summaryService := harness.newSummaryServiceOn(dataHandlingPathReadFailingStore{FileStore: harness.store, failingPath: dataHandlingRecordFile})
		inner := harness.newInner()

		_, err := harness.newDisclosingService(inner, summaryService).PickVariantDisclosed("b")

		var loadingError *designerrors.ErrLoadingDataHandling
		if !errors.As(err, &loadingError) {
			t.Fatalf("expected ErrLoadingDataHandling, got %v", err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInternalError)
		if len(inner.pickedLetters) != 0 || harness.hasFile(t, dataHandlingRecordFile) {
			t.Errorf("expected no pick and no file")
		}
	})
}

// T53 (E29): a corrupt previous record counts as no previous record, so a failed pick deletes the file.
func TestPickVariantWithACorruptPreviousRecordDeletesItWhenTheInnerPickFails(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	if err := harness.store.WriteFile(dataHandlingRecordFile, []byte(`{"schema_version": 2}`)); err != nil {
		t.Fatalf("could not write: %v", err)
	}
	inner := harness.newInner()
	inner.pickError = errors.New("phase is not running")

	_, err := harness.newDisclosingService(inner, harness.summaryService).PickVariantDisclosed("b")

	if !errors.Is(err, inner.pickError) || harness.hasFile(t, dataHandlingRecordFile) {
		t.Errorf("expected the inner error and the corrupt file removed, got %v", err)
	}
}

// T54 (E31): picking the same letter twice overwrites with a new time; a failed repeat restores the first record.
func TestPickVariantTwiceOverwritesTheRecordAndAFailedRepeatRestoresTheFirst(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	inner := harness.newInner()
	service := harness.newDisclosingService(inner, harness.summaryService)
	_, err := service.PickVariantDisclosed("b")
	requireNoError(t, err, "first pick")
	firstText := harness.fileText(dataHandlingRecordFile)

	harness.clockTime = testutil.FixedTime.Add(time.Hour)
	_, err = service.PickVariantDisclosed("b")
	requireNoError(t, err, "second pick")
	secondText := harness.fileText(dataHandlingRecordFile)
	if secondText == firstText || !strings.Contains(secondText, "2026-11-28T10:00:00Z") {
		t.Errorf("expected the second record to carry the new time, got %q", secondText)
	}

	harness.clockTime = testutil.FixedTime.Add(2 * time.Hour)
	inner.pickError = errors.New("design is already complete")
	_, err = service.PickVariantDisclosed("b")
	if !errors.Is(err, inner.pickError) || harness.fileText(dataHandlingRecordFile) != secondText {
		t.Errorf("expected the failed repeat to restore the second record, got %v", err)
	}
}

// T24 (R15, E14): a record that cannot be saved gives ErrSavingDataHandling (exit 1) and the inner pick is skipped.
func TestPickVariantWhenTheRecordCannotBeSavedReturnsSavingErrorAndSkipsThePick(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	failingStore := &dataHandlingWriteFailsFromStore{FileStore: harness.store, failFromWrite: 1}
	summaryService := harness.newSummaryServiceOn(failingStore)
	inner := harness.newInner()

	_, err := harness.newDisclosingService(inner, summaryService).PickVariantDisclosed("b")

	var savingError *designerrors.ErrSavingDataHandling
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingDataHandling, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if len(inner.pickedLetters) != 0 {
		t.Errorf("expected the inner pick to be skipped")
	}
}

// T25 (R15, E10, E23): a letter that is not a, b or c goes straight to the inner service; no file is touched.
func TestPickVariantWithABadLetterIsLeftToTheInnerService(t *testing.T) {
	for _, letter := range []string{"z", "A", "", " b", "é"} {
		harness := newDataHandlingHarness(t)
		inner := harness.newInner()
		inner.pickError = sharederrors.NewErrInvalidInput("variant", "must be a, b or c")

		_, err := harness.newDisclosingService(inner, harness.summaryService).PickVariantDisclosed(letter)

		if !errors.Is(err, inner.pickError) {
			t.Errorf("letter %q: expected the inner error unchanged, got %v", letter, err)
		}
		if !reflect.DeepEqual(inner.pickedLetters, []string{letter}) || harness.hasFile(t, dataHandlingRecordFile) {
			t.Errorf("letter %q: expected the inner pick once with that letter and no file", letter)
		}
	}
}

// T26 (R16): ProposeVariants and DiffVariants go to the inner service with the same arguments and results.
func TestDisclosingServiceForwardsProposeAndDiffUnchanged(t *testing.T) {
	harness := newDataHandlingHarness(t)
	inner := harness.newInner()
	inner.proposeResult = []designmodels.DesignVariant{{Record: designmodels.VariantRecord{Letter: "a"}}}
	inner.diffResult = designmodels.VariantDiff{NodesOnlyInLeft: []string{"x"}}
	service := harness.newDisclosingService(inner, harness.summaryService)

	variants, proposeError := service.ProposeVariants(context.Background(), 2)
	diff, diffError := service.DiffVariants("a", "b")

	requireNoError(t, proposeError, "ProposeVariants")
	requireNoError(t, diffError, "DiffVariants")
	if !reflect.DeepEqual(inner.proposeCounts, []int{2}) || !reflect.DeepEqual(variants, inner.proposeResult) {
		t.Errorf("unexpected propose forwarding %v %+v", inner.proposeCounts, variants)
	}
	if !reflect.DeepEqual(inner.diffArguments, [][2]string{{"a", "b"}}) || !reflect.DeepEqual(diff, inner.diffResult) {
		t.Errorf("unexpected diff forwarding %v %+v", inner.diffArguments, diff)
	}
}

// T27 (R19, E27, E46): logs hold only letters, hashes and counts; never ids, hosts or bindings, also on error paths.
func TestDisclosingServiceLogsOnlyLettersHashesAndCounts(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	failingStore := &dataHandlingWriteFailsFromStore{FileStore: harness.store, failFromWrite: 2}
	inner := harness.newInner()
	service := harness.newDisclosingService(inner, harness.newSummaryServiceOn(harness.store))

	_, pickError := service.PickVariantDisclosed("b")
	_, refusedError := service.PickVariantDisclosed("c")
	inner.pickError = errors.New("phase is not running")
	failingService := harness.newDisclosingService(inner, harness.newSummaryServiceOn(failingStore))
	_, failedError := failingService.PickVariantDisclosed("b")
	_, failedAgainError := failingService.PickVariantDisclosed("b")

	requireNoError(t, pickError, "pick")
	if refusedError == nil || failedError == nil || failedAgainError == nil {
		t.Fatalf("expected the refused and failed picks to fail")
	}
	logText := harness.logBuffer.String()
	for _, forbidden := range []string{"draft", "post", "notify", "api.anthropic.com", "api.x.com", "research.out.claims", "draft.out.text", "mailer", "x-api"} {
		if strings.Contains(logText, forbidden) {
			t.Errorf("expected %q not to be logged, log was:\n%s", forbidden, logText)
		}
	}
}

// R16: RunDesign, PickVariant and FindRecordedDataHandling go through the same disclosure and guard as the S80 calls.
func TestDisclosingServiceRoutesRunDesignAndPickVariantThroughTheDisclosure(t *testing.T) {
	t.Run("PickVariant refuses undeclared nodes and skips the inner pick", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		inner := harness.newInner()
		var service types.DesignService = harness.newDisclosingService(inner, harness.summaryService)

		err := service.PickVariant("c")

		var undeclaredError *designerrors.ErrDataHandlingUndeclared
		if !errors.As(err, &undeclaredError) {
			t.Fatalf("expected ErrDataHandlingUndeclared, got %v", err)
		}
		if len(inner.pickedLetters) != 0 || harness.hasFile(t, dataHandlingRecordFile) {
			t.Errorf("expected no inner pick and no record file")
		}
	})
	t.Run("PickVariant writes the record before the inner pick", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		inner := harness.newInner()
		var service types.DesignService = harness.newDisclosingService(inner, harness.summaryService)

		err := service.PickVariant("b")

		requireNoError(t, err, "PickVariant")
		if len(inner.textAtPick) != 1 || !strings.Contains(inner.textAtPick[0], `"variant": "b"`) {
			t.Errorf("expected the record of b on disk at the inner pick, got %q", inner.textAtPick)
		}
	})
	t.Run("RunDesign shows the data text in the option descriptions", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		dataHandlingSaveABC(t, harness)
		inner := harness.newInner()
		inner.question = dataHandlingPickQuestion("a", "b")
		prompter := &dataHandlingFakePrompter{answer: sharedmodels.Answer{Values: []string{"b"}}}
		var service types.DesignService = harness.newDisclosingService(inner, harness.summaryService)

		_, err := service.RunDesign(context.Background(), 2, prompter)

		requireNoError(t, err, "RunDesign")
		if len(prompter.questions) != 1 {
			t.Fatalf("expected one question, got %d", len(prompter.questions))
		}
		for letter, description := range dataHandlingOptionDescriptions(prompter.questions[0]) {
			if !strings.Contains(description, " · data: ") {
				t.Errorf("option %s: expected the data text, got %q", letter, description)
			}
		}
	})
	t.Run("FindRecordedDataHandling returns what FindRecorded returns", func(t *testing.T) {
		harness := newDataHandlingHarness(t)
		harness.saveProjectSpec(t, dataHandlingTestDeclaredSpec())
		service := harness.newDisclosingService(harness.newInner(), harness.summaryService)

		_, wantError := harness.summaryService.FindRecorded()
		_, gotError := service.FindRecordedDataHandling()

		var notRecordedError *designerrors.ErrDataHandlingNotRecorded
		if !errors.As(gotError, &notRecordedError) || gotError.Error() != wantError.Error() {
			t.Errorf("expected %v, got %v", wantError, gotError)
		}
	})
}

// E11/E12: a variant whose spec changed after it was recorded is refused by the pick; nothing is written.
func TestPickVariantWhenTheVariantSpecChangedWritesNothingAndSkipsThePick(t *testing.T) {
	harness := newDataHandlingHarness(t)
	dataHandlingSaveABC(t, harness)
	changed := dataHandlingTestDeclaredSpec()
	changed.Intent = "changed after the hash was recorded"
	requireNoError(t, harness.specRepository.SaveSpec("variants/b/spec.yaml", changed), "SaveSpec")
	inner := harness.newInner()

	_, err := harness.newDisclosingService(inner, harness.summaryService).PickVariantDisclosed("b")

	var changedError *designerrors.ErrVariantChanged
	if !errors.As(err, &changedError) {
		t.Fatalf("expected ErrVariantChanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeConflict)
	if len(inner.pickedLetters) != 0 || harness.hasFile(t, dataHandlingRecordFile) {
		t.Errorf("expected no inner pick and no record file")
	}
}
