# S59 findings
- internal/storage/file_store.go:15-21 FileStore; repositories use it — S59 reads an fs.FS instead (embedded or os.DirFS), like S14 (REFINEMENTS S14 "Repo reads embed FS").
- internal/repositories/project_repository.go: repository shape (constructor, interface, unexported impl).
- internal/apperrors/project_errors.go:40-55 error shape.
- internal/testutil/testutil.go:17 FixedClock, :22 DiscardLogger.
- S02 §4 decodeYAMLStrict(data, target) error (S02 spec:153), ErrEmptyYAMLDocument (S02:147) — package repositories.
- S19 §4.1 models.Question{ID, Slot, Text, Kind, Options, Default, Recommended, Why}, Answer{QuestionID, Values, UsedDefault};
  §4.4 adapters.CheckQuestion, MatchQuestionOption, ResolveAnswerTexts, DefaultAnswer; ConfirmAnswerYes/No; §4.2 services.Prompter.
- S07 §4.3 adapters.Event{At, RunID, Type, Data, SchemaVersion}, EventSink.Emit, EventTypeQuestion/EventTypeAnswer, QuestionData, AnswerData ("producers may add fields").
- S05 §4.1 models.WorkflowSpec; .work/S05/appendix/testdata/x_posting_valid.yaml (PRD §7.2 x-posting spec); SpecService.CheckSpec.
- S04 §4.1 IntentContract json names (S04 spec:103-121).
- S44 §4.3 ParseLedgerRules(text) ([]LedgerRule, bool) grammar (S44 spec:316-355), wave 5.
- S08: protected paths include judge/** — hidden task data must stay outside builder reach (S67 isolation).
