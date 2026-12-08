# S19 self-review (spec-reviewer list + 05/06/08), 2026-11-28
| id | severity | section | finding | action |
|---|---|---|---|---|
| F01 | minor | §6 E05 | pointed at Q07 for number/value precedence; it is Q06 | fixed |
| F02 | minor | §4.4 rule 10 | how Recommended is split for multi_choice and where the mark goes was implicit | fixed |
| F03 | ok | §4 | 06-contracts names kept: Question fields, Answer fields, Prompter in services, cli.NewTerminalPrompter, adapters.NewAnswerFilePrompter(path). Refinements: constructor returns (*AnswerFilePrompter, error); QuestionOption{Value, Label, Description}; kind/confirm consts | report to orchestrator |
| F04 | ok | layers | adapters do not import services (cycle); cli imports adapters rules (D03); no logging in prompters; typed errors only | — |
| F05 | ok | Owns | every file in §5 matches 08-workflow S19 Owns globs (tests: answer_file_prompter_*_test.go, terminal_prompter_test.go) + built/ note | — |
| F06 | ok | decisions | every D has a source; numbers without a source (size caps, EOF code, re-ask meaning, precedence) are in §9 | — |
| F07 | ok | tests | every R01–R24 in §7; every error path has a row; e2e handed to wire-wave-4 (first prompting command is S29) | — |
VERDICT: pass
