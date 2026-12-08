# S19 brief · terminal-prompter
Row (08-workflow.md:42): S19 | terminal-prompter | REQ-C14, REQ-F01 | depends S02 | wave 2 | standard |
Owns: int/models/question.go, int/services/prompter.go, int/cli/terminal_prompter*, int/adapters/answer_file_prompter*, int/apperrors/prompter_errors.go
REQ-C14 (02-requirements.md:70): §13 prompts — typed questions in the terminal (and from answer files when headless). Prompter port + terminal + answer-file impls.
REQ-F01 (02-requirements.md:15): §7.1, §8 phase 0 — interactive intake -> signed intent; S19 supplies the typed-question channel.
SPEC-NOTES: Question/Answer, services.Prompter port, terminal prompter (numbered options, Enter = default, re-ask <= 3, EOF -> typed error, non-TTY), answer-file prompter (YAML/JSON by question id or slot; missing -> default else typed error).
06-contracts §5 S19 (:298-304): Question{ID, Slot, Text, Kind single_choice|multi_choice|free_text|confirm; Options []QuestionOption; Default; Recommended; Why}; Answer{QuestionID; Values []string; UsedDefault bool}; Prompter{Ask(models.Question) (models.Answer, error)} in services; cli.NewTerminalPrompter(in io.Reader, out io.Writer); adapters.NewAnswerFilePrompter(path).
Users of the port: S25 (NextQuestions builds Question: ID=Slot=slot id, Kind single_choice/free_text, Default, Recommended; ApplyAnswer reads UsedDefault/Values), S29 intake --answers/--use-defaults, S37 gaps decide, S49 accept, S60, S63, S69, S72 exec --answers (06-contracts §1 :23-43).
06-contracts §3 exit codes 0–10 (S02). D01 yaml.v3 only in repositories; S25 D02 precedent: JSON-syntax YAML decoded with encoding/json.
05-architecture §1 :15 adapters hold Prompter(answer file); §2 adapters return raw/classification errors and never log. Cycle: services imports adapters, so adapters must not import services.
PRD §8 phase 0 (00-prd.md:276-279): typed questions fill one slot; "use defaults"; defaults recorded as assumed. PRD §5.2 ask-user-tool (:110). PRD §13 CLI experience (:759-763): `? Which account tier? [free · basic · pro · not sure] basic`.
