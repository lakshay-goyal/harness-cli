package design

import (
	"context"
	"log/slog"
	"sort"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

type disclosingDesignService struct {
	inner        types.DesignService
	dataHandling types.DataHandlingSummaryService
	logger       *slog.Logger
}

// NewDisclosingDesignService wraps a DesignService so every pick shows, records and guards its data handling.
func NewDisclosingDesignService(dependencies types.DisclosingDesignServiceDependencies) types.DisclosingDesignService {
	return &disclosingDesignService{
		inner:        dependencies.Inner,
		dataHandling: dependencies.DataHandling,
		logger:       dependencies.Logger,
	}
}

// ProposeVariants goes to the inner service unchanged (R16).
func (service *disclosingDesignService) ProposeVariants(ctx context.Context, count int) ([]designmodels.DesignVariant, error) {
	return service.inner.ProposeVariants(ctx, count)
}

// DiffVariants goes to the inner service unchanged (R16).
func (service *disclosingDesignService) DiffVariants(leftLetter string, rightLetter string) (designmodels.VariantDiff, error) {
	return service.inner.DiffVariants(leftLetter, rightLetter)
}

// RunDesign is RunDesignDisclosed without the summaries, so every caller gets the same disclosure (R16).
func (service *disclosingDesignService) RunDesign(ctx context.Context, count int, prompter types.Prompter) (designmodels.DesignOutcome, error) {
	disclosed, err := service.RunDesignDisclosed(ctx, count, prompter)
	return disclosed.DesignOutcome, err
}

// PickVariant is PickVariantDisclosed without the record, so every caller gets the same guard (R16).
func (service *disclosingDesignService) PickVariant(letter string) error {
	_, err := service.PickVariantDisclosed(letter)
	return err
}

// RepairSpec passes the chat repair through to the inner design service.
func (service *disclosingDesignService) RepairSpec(ctx context.Context, request types.SpecRepairRequest, prompter types.Prompter) (designmodels.SpecRepairOutcome, error) {
	return service.inner.RepairSpec(ctx, request, prompter)
}

// ConfirmHandEditedSpec passes the hand-edit check through to the inner design service.
func (service *disclosingDesignService) ConfirmHandEditedSpec(ctx context.Context, prompter types.Prompter) (designmodels.SpecEditOutcome, error) {
	return service.inner.ConfirmHandEditedSpec(ctx, prompter)
}

// FindRecordedDataHandling returns the record of the picked spec (R17).
func (service *disclosingDesignService) FindRecordedDataHandling() (designmodels.DataHandlingRecord, error) {
	return service.dataHandling.FindRecorded()
}

// RunDesignDisclosed is the feature "run the design phase and tell the user where data goes".
func (service *disclosingDesignService) RunDesignDisclosed(ctx context.Context, count int, prompter types.Prompter) (designmodels.DisclosedDesignOutcome, error) {
	// 1. Wrap the prompter, so the pick question shows the data text and the answer is recorded and guarded.
	var promptToUse types.Prompter
	var wrappedPrompter *disclosingPrompter
	if prompter != nil {
		wrappedPrompter = &disclosingPrompter{inner: prompter, service: service}
		promptToUse = wrappedPrompter
	}
	// 2. Run the S38 design phase.
	outcome, innerError := service.inner.RunDesign(ctx, count, promptToUse)
	// 3. If the wrapper saved a record but nothing was picked, put the previous record back.
	if wrappedPrompter != nil && wrappedPrompter.savedRecord && outcome.Picked == "" {
		service.restorePreviousRecord(wrappedPrompter.backup)
	}
	// 4. Summarize every variant of the outcome, even when the inner call failed.
	disclosed := designmodels.DisclosedDesignOutcome{DesignOutcome: outcome, DataHandling: service.summarizeOutcome(outcome)}
	return disclosed, innerError
}

// PickVariantDisclosed is the feature "record the data handling of a variant, then pick it".
func (service *disclosingDesignService) PickVariantDisclosed(letter string) (designmodels.DataHandlingRecord, error) {
	// 1. A letter that is not a, b or c is left to the inner service, which owns that message.
	if !isVariantLetter(letter) {
		return designmodels.DataHandlingRecord{}, service.inner.PickVariant(letter)
	}
	// 2. Describe the variant.
	record, err := service.dataHandling.DescribeVariant(letter)
	if err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	// 3. Refuse a variant with undeclared data egress (fail closed, R14).
	if err := service.guardPickAllowed(letter, record); err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	// 4. Remember the record that exists now, so a failed pick can put it back.
	previous, existed, err := service.dataHandling.FindPreviousRecord()
	if err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	// 5. Save the new record before the pick runs.
	if err := service.saveRecordAndLog(letter, record); err != nil {
		return designmodels.DataHandlingRecord{}, err
	}
	backup := previousRecordBackup{record: previous, existed: existed}
	// 6. Pick the variant. If that fails, the old record goes back and the inner error is returned.
	if err := service.inner.PickVariant(letter); err != nil {
		service.restorePreviousRecord(backup)
		return designmodels.DataHandlingRecord{}, err
	}
	return record, nil
}

// ---------------------------------------------------------------------------
// Plumbing, in the order the features call it.

// previousRecordBackup is the record that existed before a pick (if any), so a failed pick can put it back.
type previousRecordBackup struct {
	record  designmodels.DataHandlingRecord
	existed bool
}

// guardPickAllowed refuses a record with undeclared data egress and logs the refusal (letters, hashes and counts only).
func (service *disclosingDesignService) guardPickAllowed(letter string, record designmodels.DataHandlingRecord) error {
	err := guardDeclared(record)
	if err == nil {
		return nil
	}
	service.logger.Warn("pick refused: undeclared data egress", "letter", letter, "spec_hash", record.SpecHash,
		"undeclared", len(record.Summary.UndeclaredNodeIDs))
	return err
}

// saveRecordAndLog saves the record and logs only letters, hashes and counts.
func (service *disclosingDesignService) saveRecordAndLog(letter string, record designmodels.DataHandlingRecord) error {
	if err := service.dataHandling.SaveRecord(record); err != nil {
		return err
	}
	service.logger.Info("data handling recorded", "letter", letter, "spec_hash", record.SpecHash,
		"flows", len(record.Summary.Flows), "undeclared", len(record.Summary.UndeclaredNodeIDs))
	return nil
}

// restorePreviousRecord puts the old record back. A failed restore is only a warning: FindRecorded rejects a left-over record.
func (service *disclosingDesignService) restorePreviousRecord(backup previousRecordBackup) {
	if err := service.dataHandling.RestorePreviousRecord(backup.record, backup.existed); err != nil {
		service.logger.Warn("could not restore the previous data handling record", "had_previous", backup.existed)
	}
}

// summarizeOutcome builds one summary per variant of the outcome, in letter order. Never nil.
func (service *disclosingDesignService) summarizeOutcome(outcome designmodels.DesignOutcome) []designmodels.VariantDataHandling {
	summaries := []designmodels.VariantDataHandling{}
	for _, variant := range outcome.Variants {
		summaries = append(summaries, designmodels.VariantDataHandling{
			Letter:  variant.Record.Letter,
			Style:   variant.Record.Style,
			Summary: service.dataHandling.SummarizeSpec(variant.Spec),
		})
	}
	sort.SliceStable(summaries, func(left int, right int) bool {
		return summaries[left].Letter < summaries[right].Letter
	})
	return summaries
}

// ---------------------------------------------------------------------------
// The wrapped prompter (R10 to R12).

// disclosingPrompter adds the data text to the pick question and records the answer before the pick runs.
type disclosingPrompter struct {
	inner       types.Prompter
	service     *disclosingDesignService
	savedRecord bool
	backup      previousRecordBackup
}

// AsksPerson says what the inner prompter says.
func (prompter *disclosingPrompter) AsksPerson() bool {
	return prompteradapters.AsksPerson(prompter.inner)
}

// Ask passes every question on; the pick question gets the data text and its answer is recorded.
// Accepting a one-variant design records that variant before the inner pick runs.
func (prompter *disclosingPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	if question.ID != pickQuestionIdentifier && question.ID != singleActionIdentifier {
		return prompter.inner.Ask(question)
	}
	if question.ID == singleActionIdentifier {
		answer, err := prompter.inner.Ask(question)
		if err != nil {
			return answer, err
		}
		if len(answer.Values) > 0 && answer.Values[0] == singleActionAccept {
			return answer, prompter.recordLetter(designmodels.VariantLetterA)
		}
		return answer, nil
	}
	describedQuestion, err := prompter.describeOptions(question)
	if err != nil {
		return sharedmodels.Answer{}, err
	}
	answer, err := prompter.inner.Ask(describedQuestion)
	if err != nil {
		return answer, err
	}
	return answer, prompter.recordAnswer(answer)
}

// describeOptions copies the question and adds " · data: <text>" to every option description.
func (prompter *disclosingPrompter) describeOptions(question sharedmodels.Question) (sharedmodels.Question, error) {
	copiedQuestion := question
	copiedQuestion.Options = make([]sharedmodels.QuestionOption, 0, len(question.Options))
	for _, option := range question.Options {
		record, err := prompter.service.dataHandling.DescribeVariant(option.Value)
		if err != nil {
			return sharedmodels.Question{}, err
		}
		option.Description += dataSeparatorText + shortDataText(record.Summary)
		copiedQuestion.Options = append(copiedQuestion.Options, option)
	}
	return copiedQuestion, nil
}

// recordAnswer records the answered variant before the answer goes back to S38. Other answers are left alone.
func (prompter *disclosingPrompter) recordAnswer(answer sharedmodels.Answer) error {
	if len(answer.Values) == 0 || !isVariantLetter(answer.Values[0]) {
		return nil
	}
	return prompter.recordLetter(answer.Values[0])
}

// recordLetter describes, guards and saves the record of one variant letter.
func (prompter *disclosingPrompter) recordLetter(letter string) error {
	service := prompter.service
	record, err := service.dataHandling.DescribeVariant(letter)
	if err != nil {
		return err
	}
	if err := service.guardPickAllowed(letter, record); err != nil {
		return err
	}
	previous, existed, err := service.dataHandling.FindPreviousRecord()
	if err != nil {
		return err
	}
	if err := service.saveRecordAndLog(letter, record); err != nil {
		return err
	}
	backup := previousRecordBackup{record: previous, existed: existed}
	if !prompter.savedRecord {
		prompter.backup = backup
	}
	prompter.savedRecord = true
	return nil
}
