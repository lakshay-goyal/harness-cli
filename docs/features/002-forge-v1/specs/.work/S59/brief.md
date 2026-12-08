# S59 brief · forgebench-tasks-personas
Task row (08-workflow.md:84): S59 | REQ-F13 | depends S04, S05, S07, S19 | wave 7 | deep |
Owns: int/models/{bench_task,persona}.go, int/assets/bench/**, int/assets/bench_assets.go,
int/repositories/bench_task_repository*, int/adapters/persona_prompter*. Implicit (D16): int/apperrors/forgebench_tasks_personas_errors.go.
Later consumers: S66 scorecard (hidden-req recall, question efficiency, gap recall), S67 runner (`--persona`, --tasks dir,
own bench_errors.go), S70 A/B, S72 `forge exec --persona file`.
SPEC-NOTES: task format (§11.1: request, category, difficulty, hidden requirements, hidden reference spec, must-catch gaps,
state oracle), persona format, 5 embedded seed tasks (email outreach, social posting, job search incl. infeasible
ToS-scraping, invoicing, reporting); PersonaPrompter (services.Prompter) revealing a hidden requirement only when the
question touches it (deterministic where possible); repository.
REQ-F13 (02-requirements.md:27): §11 ForgeBench with personas + A/B; task + persona format; scorecard; runner.
PRD §11.1 (00-prd.md:668-672), §11.2 metrics (673-683), §12 examples (713-760), job search ToS (744-747), line 723 email guards.
Contracts: 06-contracts §1 `forge bench run`, `forge exec --persona file`; S19 §4 Question/Answer/Prompter, CheckQuestion,
MatchQuestionOption, ResolveAnswerTexts, DefaultAnswer; S07 EventSink, Event, QuestionData/AnswerData, EventTypeQuestion/Answer;
S05 WorkflowSpec + x_posting_valid.yaml; S04 IntentContract json names; S02 decodeYAMLStrict; S44 ParseLedgerRules grammar (wave 5).
