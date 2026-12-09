# S19 built: terminal prompter and answer-file prompter

## What was built
A way for Forge to ask typed questions. No command and no wiring yet: the first command that asks is
`forge intake` (S29). Two prompters share the `services.Prompter` port, so a service does not know
whether a person or an answer file answers.

## Files by layer
- models: `internal/models/question.go` (Question, QuestionOption, Answer, kind constants)
- errors: `internal/apperrors/prompter_errors.go` (ten typed errors, exit codes 1, 2, 3, 10)
- port: `internal/services/prompter.go` (`Prompter`)
- adapters: `internal/adapters/answer_file_prompter_rules.go` (CheckQuestion, MatchQuestionOption,
  ResolveAnswerTexts, DefaultAnswer, plus SplitQuestionText and RecommendedValues), 
  `internal/adapters/answer_file_prompter.go` (NewAnswerFilePrompter, Ask, UnusedAnswerKeys)
- cli: `internal/cli/terminal_prompter.go` (Ask loop, line reading, number parsing),
  `internal/cli/terminal_prompter_render.go` (question block, answer line, reason line, sanitizing)

## Rules
- The answer rules live once in `adapters`; the terminal prompter calls them.
- Invalid terminal answers are asked again 3 times, then `ErrTooManyInvalidAnswers` (exit 2).
- End of input is `ErrPromptInputClosed` (exit 10) and names `--answers <file>`.
- Text shown on screen has control and bidi characters replaced by a space; returned values keep the typed text.
- The answer file is JSON syntax, at most 1 MiB, `schema_version` 1, an `answers` object.

## Data on disk
Only the answer file the user writes (read once, never written).

## How to try it
`go test ./internal/adapters ./internal/cli`. Commands arrive with S29 and later.
