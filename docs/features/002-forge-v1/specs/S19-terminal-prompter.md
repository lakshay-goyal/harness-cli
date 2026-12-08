# S19 · Terminal prompter and answer-file prompter

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 2 · **Depends on:** S02
- **Requirements covered:** REQ-C14, REQ-F01
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge has no way to ask the user a question. The only model today is `ProjectState`
(`internal/models/project_state.go:27`), and commands only print (`internal/cli/init_command.go:24-41`).
The PRD's intake asks **typed** questions whose answers fill exactly one slot each (PRD §8 phase 0,
§5.2 "ask-user-tool"), states defaults explicitly and records them as assumed (PRD §8 phase 0), and shows
them in the terminal as `? Which account tier? [free · basic · pro · not sure] basic` (PRD §13). The same
questions must also be answerable without a person (`--answers file` on `forge intake`, `gaps decide`,
`accept`, `recipes promote`, `exec`: 06-contracts.md §1). Five later services take a `Prompter`
(06-contracts.md §5 "Later services": S29, S37, S49, S63, S69) and S25 already builds `models.Question`
values for it (S25 §4.6). This spec adds the question and answer models, the `services.Prompter` port, a
terminal prompter, and an answer-file prompter.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL define `models.Question`, `models.QuestionOption` and `models.Answer` with the fields, kind constants and json/yaml tags of §4.1, and a `models.Answer` SHALL round-trip through `encoding/json` unchanged. |
| R02 | WHEN either prompter's `Ask` is called THE SYSTEM SHALL first check the question with `adapters.CheckQuestion` (§4.4) and, IF a rule fails, THEN SHALL return `ErrInvalidQuestion` (exit 1) naming the question id and the broken rule, without reading input or writing output. |
| R03 | WHEN a typed text is matched to an option THE SYSTEM SHALL trim it and compare it, ignoring letter case, first with every option `Value` and then with every option `Label`, and SHALL return the matching option's `Value`. |
| R04 | WHEN `adapters.ResolveAnswerTexts` is given texts for a question THE SYSTEM SHALL return the normalised values of §4.4: one option value for `single_choice`; one or more option values, without repeats, in option order, for `multi_choice`; `yes` or `no` for `confirm` (from `y`, `yes`, `n`, `no`, any letter case); the trimmed text for `free_text`. |
| R05 | IF a text is blank, is longer than 65536 bytes, matches no option, is not a yes/no word for `confirm`, or more than one text is given for a single-value kind, THEN `ResolveAnswerTexts` SHALL return `ErrInvalidAnswer` (exit 2) with the exact reason text of §4.4. |
| R06 | WHEN a question has a non-blank `Default` THE SYSTEM SHALL build its default answer as `Answer{QuestionID: <id>, Values: <resolved default values>, UsedDefault: true}`; for `multi_choice` the default is split on `,`. |
| R07 | WHEN the terminal prompter asks a question THE SYSTEM SHALL write the question block in the exact format of §4.5: `? <text>`, the `Why` line, one numbered line per option with label, description and `(recommended)` marks, a `Recommended:` line for `free_text`/`confirm`, and the answer line with `(Enter = <default>)` only when a default exists. |
| R08 | WHEN the user enters an empty or blank line and the question has a default THE SYSTEM SHALL return the default answer of R06. |
| R09 | WHEN the user enters an option number (`single_choice`) or comma-separated option numbers (`multi_choice`) THE SYSTEM SHALL use the option values at those 1-based positions; a token that equals an option value or label SHALL be matched as that option before it is read as a number. |
| R10 | IF the entered line is not a valid answer THEN THE SYSTEM SHALL write `  <reason>. Try again.` and the answer line again, at most 3 times; IF the fourth answer is still not valid THEN THE SYSTEM SHALL return `ErrTooManyInvalidAnswers` (exit 2). |
| R11 | IF the input ends before a valid answer is read THEN THE SYSTEM SHALL return `ErrPromptInputClosed` (exit 10) whose message names the question and tells the user to pass an answer file with `--answers <file>`; a last line without a newline SHALL still count as an answer. |
| R12 | IF reading the input fails THEN THE SYSTEM SHALL return `ErrReadingPromptInput` (exit 1) keeping the cause; IF one input line is longer than 65536 bytes THEN THE SYSTEM SHALL return `ErrInvalidAnswer` (exit 2) with reason `is longer than 65536 bytes`. |
| R13 | IF writing to the output fails THEN THE SYSTEM SHALL return `ErrWritingPrompt` (exit 1) keeping the cause and SHALL not read input for that attempt. |
| R14 | WHEN the input is not an interactive terminal (not an `*os.File` with the character-device mode) THE SYSTEM SHALL read answers the same way and SHALL write each line it read, followed by a newline, right after the answer line. |
| R15 | WHEN the terminal prompter writes question text, why, labels, descriptions, recommended, default or echoed text THE SYSTEM SHALL replace every control character and every bidirectional control character (U+202A–U+202E, U+2066–U+2069) with one space; the returned answer values SHALL keep the user's text as typed (trimmed). |
| R16 | WHEN one terminal prompter is asked several questions THE SYSTEM SHALL read them from one buffered reader, so each question consumes exactly the lines it needs and the next question reads the next line. |
| R17 | WHEN `adapters.NewAnswerFilePrompter(path)` is called THE SYSTEM SHALL read and check the whole file once (§4.6); IF the file does not exist THEN it SHALL return `ErrAnswerFileNotFound` (exit 3); IF it cannot be read THEN `ErrReadingAnswerFile` (exit 1) keeping the cause; IF it is larger than 1 MiB, is not one JSON object, has data after the object, has an unknown top-level key (keys inside `answers` are free, Q04), has `schema_version` other than 1, has no `answers` object, has a blank answer key, or has a value that is not a string, number, `true`/`false` or non-empty list of strings THEN `ErrAnswerFileInvalid` (exit 2) with the reason of §4.6. |
| R18 | WHEN an answer-file value is read THE SYSTEM SHALL turn a string into one text, a number into its JSON text (`3`, `2.5`), `true` into `yes`, `false` into `no`, and a list of strings into one text per item. |
| R19 | WHEN the answer-file prompter is asked a question THE SYSTEM SHALL look up the answer by the question `ID`, and when there is none, by the question `Slot`, and SHALL return `Answer{QuestionID: <id>, Values: <ResolveAnswerTexts result>, UsedDefault: false}`. |
| R20 | IF the answer file has no entry for the question, or its entry is one blank string, THEN THE SYSTEM SHALL return the default answer of R06, and IF the question has no default THEN SHALL return `ErrAnswerMissing` (exit 2) naming the question id, the slot and the file. |
| R21 | IF the answer-file entry is not a valid answer THEN THE SYSTEM SHALL return `ErrInvalidAnswer` (exit 2) at once, without asking again. |
| R22 | WHEN `UnusedAnswerKeys` is called THE SYSTEM SHALL return, sorted A→Z, the answer keys no `Ask` call has used so far. |
| R23 | THE SYSTEM SHALL let both `*cli.TerminalPrompter` and `*adapters.AnswerFilePrompter` be used as `services.Prompter`, and every answer either returns SHALL have `QuestionID` equal to the question's `ID`. |
| R24 | THE SYSTEM SHALL give every prompter error the exit code and error code of §4.3, and every error that keeps a cause SHALL return it from `Unwrap()`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The port `Prompter` lives in `internal/services`; the terminal prompter lives in `internal/cli` and the answer-file prompter in `internal/adapters`. | 06-contracts.md §5 S19; 05-architecture.md §1 ("Prompter(answer file)" in adapters) |
| D02 | `internal/adapters` never imports `internal/services`, because services import adapters (CoreAdapter and friends). So `NewAnswerFilePrompter` returns `*adapters.AnswerFilePrompter`, which satisfies `services.Prompter` by its method set; a compile-time assertion in a cli test proves it. | 05-architecture.md §2 ("services depend on adapter interfaces given through constructors"); 06-contracts.md §5 S07 |
| D03 | The answer rules (check a question, match an option, resolve texts, build the default answer) are written once, in `internal/adapters/answer_file_prompter_rules.go`, and the terminal prompter calls them. There is no second copy in `cli`. | AGENTS.md §5 ("There is no second way to do something"); 08-workflow.md S19 Owns |
| D04 | Options are shown numbered from 1, multi-choice takes comma-separated numbers, and answers always hold option **values**, never numbers or labels. `QuestionOption{Value, Label, Description}` maps one to one onto the Agent SDK `AskUserQuestion` option `{label, description}` so a sidecar can bridge it later. | research.md #2 (https://code.claude.com/docs/en/agent-sdk/user-input); S25 §9 Q03 |
| D05 | Enter on a question with a default returns the default with `UsedDefault: true`, and `Values` holds the resolved default values (S25 ignores `Values` when `UsedDefault` is set, so both readings agree). | PRD §8 phase 0 ("Defaults are stated explicitly and recorded as assumed: true"); S25 R10 |
| D06 | An invalid terminal answer is asked again at most 3 times (4 attempts in all); then the prompter fails with `ErrTooManyInvalidAnswers`. | specs/.work/SPEC-NOTES.md S19 ("re-ask ≤ 3"); §9 Q05 |
| D07 | Input that ends (EOF) fails at once with a message that names `--answers <file>`. Forge never waits or guesses. | research.md #1 (https://clig.dev/ "fail and tell the user which flag to pass"); 06-contracts.md §1 (`--answers file` flags) |
| D08 | Piped (non-terminal) input is read like typed input, and the line read is echoed so the output reads like a transcript. Forge does not refuse piped input, because command tests feed stdin as a string and scripts may pipe answers. | research.md #1 (partly rejected, with reason); 06-contracts.md §5 S02 (`runCommandForTest(t, command, standardInput, …)`) |
| D09 | Text shown in the terminal is cleaned of control and bidirectional control characters, because question text may come from a model or a fetched page. Answer values are data and are returned as typed. | 05-architecture.md §8 rule 2 ("Fetched or model-produced text is data") |
| D10 | The answer file is JSON syntax (valid YAML 1.2), decoded with `encoding/json` with unknown keys rejected. `.json`, `.yaml` and `.yml` names are all accepted. No yaml.v3 import outside repositories. | decisions.md D01; S25 D02 (same approach for `intent_slots.yaml`); §9 Q02 |
| D11 | The answer file has `schema_version: 1` and an `answers` object, so the format can change later with a migration. | `internal/models/project_state.go:10` (`CurrentProjectStateSchemaVersion`) |
| D12 | A question the answer file does not answer takes its default; without a default it is an error. The answer-file prompter never falls back to the terminal. | specs/.work/SPEC-NOTES.md S19 ("missing → default else typed error"); research.md #1 |
| D13 | Prompters return typed errors from `internal/apperrors/prompter_errors.go` and never log; the calling service logs. | 05-architecture.md §2 (adapters never log); `.claude/rules/errors-and-validation.md`; S07 R05 (adapter constructors return typed errors) |
| D14 | Exit codes: bad question 1 (a caller bug), invalid or missing answer 2, answer file missing 3, input closed 10 (the user or the input ended the run), I/O failures 1. | 06-contracts.md §3; §9 Q01 |
| D15 | The answer file is read and checked once, in the constructor, so a broken file fails before the first question. | S07 R04 (scripted adapters read their file once) |
| D16 | The terminal prompter keeps one `bufio.Scanner` made in its constructor; a new reader per question would swallow buffered lines. | `bufio` docs: a Scanner buffers ahead of the current token (stdlib) |

## 4. Contracts

### 4.1 Models (`internal/models/question.go`)
```go
package models

// Question kinds. Each kind decides how an answer is typed and checked.
const (
	QuestionKindSingleChoice = "single_choice"
	QuestionKindMultiChoice  = "multi_choice"
	QuestionKindFreeText     = "free_text"
	QuestionKindConfirm      = "confirm"
)

// Answers a confirm question can have.
const (
	ConfirmAnswerYes = "yes"
	ConfirmAnswerNo  = "no"
)

// MultiChoiceSeparator splits a multi_choice default or typed answer into items.
const MultiChoiceSeparator = ","

// QuestionOption is one choice of a single_choice or multi_choice question.
// Label is what the user sees (Value when blank); Value is what the answer holds.
type QuestionOption struct {
	Value       string `json:"value" yaml:"value"`
	Label       string `json:"label,omitempty" yaml:"label,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// Question is one typed question that fills one slot (PRD §8 phase 0).
type Question struct {
	ID          string           `json:"id" yaml:"id"`
	Slot        string           `json:"slot,omitempty" yaml:"slot,omitempty"`
	Text        string           `json:"text" yaml:"text"`
	Kind        string           `json:"kind" yaml:"kind"`
	Options     []QuestionOption `json:"options,omitempty" yaml:"options,omitempty"`
	Default     string           `json:"default,omitempty" yaml:"default,omitempty"`
	Recommended string           `json:"recommended,omitempty" yaml:"recommended,omitempty"`
	Why         string           `json:"why,omitempty" yaml:"why,omitempty"`
}

// Answer is the checked answer to one question. UsedDefault means the user took the default.
type Answer struct {
	QuestionID  string   `json:"question_id" yaml:"question_id"`
	Values      []string `json:"values" yaml:"values"`
	UsedDefault bool     `json:"used_default" yaml:"used_default"`
}
```

### 4.2 Port (`internal/services/prompter.go`)
```go
package services

// Prompter asks the user one typed question and returns a checked answer.
// Implementations: cli.TerminalPrompter (a person) and adapters.AnswerFilePrompter (headless).
// A Prompter is used by one goroutine at a time.
type Prompter interface {
	Ask(question models.Question) (models.Answer, error)
}
```

### 4.3 Errors (`internal/apperrors/prompter_errors.go`)
Shape copies `internal/apperrors/project_errors.go`. Messages are exact (`%q` = Go quoted string).

| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrInvalidQuestion` | `QuestionID, Reason string` | 1 | `invalid_question` | `question %q is not valid: %s` |
| `ErrInvalidAnswer` | `QuestionID, Value, Reason string` | 2 | `invalid_answer` | `answer %q to question %q is not valid: %s` |
| `ErrTooManyInvalidAnswers` | `QuestionID string; Attempts int` | 2 | `too_many_invalid_answers` | `question %q got %d invalid answers; stopping` |
| `ErrPromptInputClosed` | `QuestionID string` | 10 | `prompt_input_closed` | `input ended before question %q was answered; answer it in a terminal or pass an answer file with --answers <file>` |
| `ErrReadingPromptInput` | `Err error` (Unwrap) | 1 | `prompt_input_read_failed` | `could not read the answer: %v` |
| `ErrWritingPrompt` | `Err error` (Unwrap) | 1 | `prompt_output_write_failed` | `could not write the question: %v` |
| `ErrAnswerFileNotFound` | `Path string` | 3 | `answer_file_not_found` | `answer file %q does not exist` |
| `ErrReadingAnswerFile` | `Path string; Err error` (Unwrap) | 1 | `answer_file_read_failed` | `could not read answer file %q: %v` |
| `ErrAnswerFileInvalid` | `Path, Reason string; Err error` (Unwrap, may be nil) | 2 | `answer_file_invalid` | `answer file %q is not valid: %s` |
| `ErrAnswerMissing` | `QuestionID, Slot, Path string` | 2 | `answer_missing` | `answer file %q has no answer for question %q (slot %q) and the question has no default` |

Each has a `NewErrXxx(…) error` constructor with the fields in table order. Exit code 10 is
`ExitCodeCancelled`, added by S02 (06-contracts.md §3).

### 4.4 Answer rules (`internal/adapters/answer_file_prompter_rules.go`)
```go
package adapters

// MaxAnswerTextBytes is the longest single answer text (and terminal line) Forge accepts.
const MaxAnswerTextBytes = 65536

// CheckQuestion returns ErrInvalidQuestion when the question breaks a rule below.
func CheckQuestion(question models.Question) error
// MatchQuestionOption returns the Value of the option whose value, then label, equals text (trimmed, any case).
func MatchQuestionOption(question models.Question, text string) (string, bool)
// ResolveAnswerTexts turns typed texts into normalised answer values, or returns ErrInvalidAnswer.
func ResolveAnswerTexts(question models.Question, texts []string) ([]string, error)
// DefaultAnswer returns the default answer and true, or false when the question has no default.
func DefaultAnswer(question models.Question) (models.Answer, bool)
```

`CheckQuestion` rules, in this order (the first broken rule is the `Reason`):

| # | rule | reason text |
|---|---|---|
| 1 | `ID` not blank | `id is blank` |
| 2 | `Text` not blank | `text is blank` |
| 3 | `Kind` is one of the four kinds | `kind "<kind>" is not single_choice, multi_choice, free_text or confirm` |
| 4 | choice kinds have at least one option | `a choice question needs at least one option` |
| 5 | every option `Value` is not blank | `option <n> has a blank value` |
| 6 | option values are unique, ignoring letter case | `option value "<value>" appears twice` |
| 7 | no `multi_choice` option value contains `,` | `option value "<value>" contains a comma` |
| 8 | `free_text` and `confirm` have no options | `a <kind> question cannot have options` |
| 9 | a non-blank `Default` resolves with `ResolveAnswerTexts` | `default "<default>" is not a valid answer: <reason>` |
| 10 | a non-blank `Recommended` resolves the same way (split on `,` for `multi_choice`; `free_text` accepts any text); options whose value is in the resolved list get the `(recommended)` mark | `recommended "<recommended>" is not a valid answer: <reason>` |

`ResolveAnswerTexts` by kind (a text is trimmed before every check):

| kind | accepts | result | reason texts on failure |
|---|---|---|---|
| `single_choice` | exactly one text that matches an option | `[<option value>]` | `this question needs an answer` (blank) · `"<text>" is not one of the options` · `pick one option only` (2+ texts) |
| `multi_choice` | one or more texts, each matching an option | option values without repeats, in option order | `this question needs an answer` (no texts, or all blank) · `leave no empty item between commas` (one blank among others) · `"<text>" is not one of the options` |
| `confirm` | exactly one of `y`, `yes`, `n`, `no` (any case) | `["yes"]` or `["no"]` | `this question needs an answer` · `answer yes or no` · `give one answer only` |
| `free_text` | exactly one non-blank text | `[<trimmed text>]` | `this question needs an answer` · `give one answer only` |
| all | every text ≤ `MaxAnswerTextBytes` bytes | — | `is longer than 65536 bytes` |

`DefaultAnswer`: blank `Default` → `(Answer{}, false)`. Otherwise the default is split on
`MultiChoiceSeparator` for `multi_choice` (one text for the other kinds), resolved with `ResolveAnswerTexts`,
and returned as `Answer{QuestionID: ID, Values: values, UsedDefault: true}`. `CheckQuestion` has already
proved the default resolves.

### 4.5 Terminal prompter (`internal/cli/terminal_prompter.go`, `terminal_prompter_render.go`)
```go
package cli

// TerminalPrompter asks typed questions on a terminal or on piped input. Not safe for concurrent use.
type TerminalPrompter struct {
	lineScanner *bufio.Scanner // made once; buffer max = adapters.MaxAnswerTextBytes
	output      io.Writer
	echoAnswers bool           // true when the input is not an interactive terminal
}

// NewTerminalPrompter makes a prompter that reads lines from input and writes questions to output.
// Commands pass command.InOrStdin() and command.OutOrStdout().
func NewTerminalPrompter(input io.Reader, output io.Writer) *TerminalPrompter
// Ask writes the question, reads answers until one is valid, and returns it.
func (prompter *TerminalPrompter) Ask(question models.Question) (models.Answer, error)

const maxTerminalReasks = 3
func isInteractiveInput(input io.Reader) bool        // *os.File whose Stat().Mode() has os.ModeCharDevice
func sanitizeTerminalText(text string) string         // R15
```

Question block (written once per `Ask`). `<label>` is the option label, or its value when the label is blank.
Lines in `[ ]` appear only when their field is not blank.

```
? <text>
[  <why>]
  <n>. <label>[ — <description>][ (recommended)]          one line per option (choice kinds)
[  Recommended: <recommended>]                              free_text and confirm only
<answer line>
```

Answer lines (`<default>` shows option labels joined by `, ` for choice kinds):

| kind | answer line |
|---|---|
| `single_choice` | `Choose 1-<count>[ (Enter = <default>)]: ` |
| `multi_choice` | `Choose one or more of 1-<count>, separated by commas[ (Enter = <default>)]: ` |
| `confirm` | `Answer yes or no[ (Enter = <default>)]: ` |
| `free_text` | `Answer[ (Enter = <default>)]: ` |

Reading one line: a blank line uses the default (R08), or is resolved (and fails with
`this question needs an answer`). Otherwise `single_choice` and `confirm`/`free_text` pass the whole trimmed
line as one text; `multi_choice` splits it on `,`. For choice kinds each token that matches an option
(`MatchQuestionOption`) is kept; a token of only digits `1`…`<count>` becomes that option's value; a digits-only
token out of range fails with `pick a number from 1 to <count>`. Then `ResolveAnswerTexts` decides.
An invalid line writes `  <Reason with a capital first letter>. Try again.` and the answer line again.

Example (piped input `7\n2\n`, so lines are echoed):
```
? Which account tier?
  Forge needs this before it can design the workflow.
  1. free
  2. basic — 3,000 posts a month (recommended)
  3. pro
  4. not sure
Choose 1-4 (Enter = basic): 7
  Pick a number from 1 to 4. Try again.
Choose 1-4 (Enter = basic): 2
```
returns `Answer{QuestionID: "account_tier", Values: ["basic"], UsedDefault: false}`.

### 4.6 Answer-file prompter (`internal/adapters/answer_file_prompter.go`)
```go
package adapters

// CurrentAnswerFileSchemaVersion is the only answer-file format version Forge reads.
const CurrentAnswerFileSchemaVersion = 1
// MaxAnswerFileBytes is the largest answer file Forge reads (1 MiB).
const MaxAnswerFileBytes = 1 << 20

// AnswerFilePrompter answers typed questions from an answer file, for headless runs.
type AnswerFilePrompter struct {
	path     string
	answers  map[string][]string // answer key → texts
	usedKeys map[string]bool
}

// NewAnswerFilePrompter reads and checks the answer file at path (relative to the working directory).
func NewAnswerFilePrompter(path string) (*AnswerFilePrompter, error)
// Ask answers the question from the file, by question id first and slot second.
func (prompter *AnswerFilePrompter) Ask(question models.Question) (models.Answer, error)
// UnusedAnswerKeys lists, sorted, the answer keys no question has used yet (callers may warn about typos).
func (prompter *AnswerFilePrompter) UnusedAnswerKeys() []string

type answerFileDocument struct { // decoded with DisallowUnknownFields
	SchemaVersion int                        `json:"schema_version"`
	Answers       map[string]json.RawMessage `json:"answers"`
}
```

Answer file (`answers.json`, `answers.yaml` or `answers.yml`, always JSON syntax):
```json
{
  "schema_version": 1,
  "answers": {
    "autonomy": "L1",
    "account_tier": "basic",
    "channels": ["x", "email"],
    "approve_first_posts": true,
    "canary_runs": 3,
    "goal": "Post my content calendar to X three times a day",
    "owner_timezone": ""
  }
}
```
Here `owner_timezone` is blank, so that question takes its default (R20).

`ErrAnswerFileInvalid` reasons (exact): `is larger than 1048576 bytes` · `is not a JSON object (write it in JSON syntax, which is also valid YAML): <decode error>` ·
`has data after the JSON object` · `has an unknown key: <decode error>` · `schema_version is <n>, expected 1` ·
`has no "answers" object` · `has a blank answer key` ·
`answers.<key> must be a string, a number, true/false or a non-empty list of strings`.

### 4.7 Commands
None. Commands that ask (S29, S37, S49, S60, S63, S69, S72) choose the prompter: `adapters.NewAnswerFilePrompter(path)`
when `--answers` is given, else `cli.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout())`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/question.go | new | model | §4.1 kinds, confirm answers, separator, structs | internal/models/project_state.go |
| 2 | internal/apperrors/prompter_errors.go | new | errors | the ten errors of §4.3 | internal/apperrors/project_errors.go |
| 3 | internal/services/prompter.go | new | service (port) | `Prompter` interface, §4.2 | internal/services/project_service.go:24 (interface part) |
| 4 | internal/adapters/answer_file_prompter_rules.go | new | adapter | `CheckQuestion`, `MatchQuestionOption`, `ResolveAnswerTexts`, `DefaultAnswer`, reason consts | internal/requests/init_project_request.go (named limits, early returns) |
| 5 | internal/adapters/answer_file_prompter.go | new | adapter | load (open, `io.LimitReader(MaxAnswerFileBytes+1)`, strict decode, value conversion), `Ask`, `UnusedAnswerKeys` | internal/repositories/project_repository.go:46 (read + decode) |
| 6 | internal/cli/terminal_prompter.go | new | cli (adapter) | constructor, `Ask` attempt loop, line reading, number/token parsing, `isInteractiveInput` | internal/cli/init_command.go (writes to the given writer) |
| 7 | internal/cli/terminal_prompter_render.go | new | cli (adapter) | question block, answer line, reason line, `sanitizeTerminalText` | internal/cli/status_command.go:26-29 (fixed print lines) |
| 8 | internal/adapters/answer_file_prompter_rules_test.go, internal/adapters/answer_file_prompter_test.go, internal/cli/terminal_prompter_test.go | new | tests | §7 | internal/services/project_service_test.go |
| 9 | docs/features/002-forge-v1/built/S19-terminal-prompter.md | new | docs | what was built, tests, checks run | docs/features/001-project-init/ |

Every function stays ≤ 40 lines and ≤ 2 nesting levels; the `Ask` loop calls `askOnce` (write answer line,
read line, parse) so the loop body is one call and one `if`.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | Enter on a question with no default | `  This question needs an answer. Try again.`, re-ask |
| E02 | Line `   ` (spaces) | same as Enter (E01 or default) |
| E03 | `single_choice` line `0`, `5` (4 options), `-1` | `0`/`5`: `  Pick a number from 1 to 4. Try again.`; `-1`: `  "-1" is not one of the options. Try again.` |
| E04 | `single_choice` line `02` | digits-only, value 2 → option 2 |
| E05 | Options `["5", "1"]`, line `1` | value match wins → `["1"]` (the second option), §9 Q06 |
| E06 | `multi_choice` line `3, 1, 3` | `["<opt1>", "<opt3>"]`, option order, no repeat |
| E07 | `multi_choice` line `1,,2` | `  Leave no empty item between commas. Try again.` |
| E08 | Line `BASIC` for option value `basic` | matches, returns `basic` |
| E09 | Unicode label `日本語` typed exactly | matches; label printed unchanged |
| E10 | Question text with `\x1b[2J` or U+202E | printed with each such rune replaced by a space |
| E11 | Fourth invalid line | `ErrTooManyInvalidAnswers{Attempts: 4}`, exit 2 |
| E12 | EOF before any line | `ErrPromptInputClosed`, exit 10; nothing else read |
| E13 | Last line `2` with no newline, then EOF | answer `2` is accepted |
| E14 | Line of 70 000 bytes | `ErrInvalidAnswer` reason `is longer than 65536 bytes`, exit 2 |
| E15 | Output writer fails on first write | `ErrWritingPrompt`, exit 1, no input read |
| E16 | Two `Ask` calls on input `1\n2\n` | first gets option 1, second gets option 2 (one scanner) |
| E17 | `CheckQuestion` fails | `ErrInvalidQuestion`, exit 1, nothing written, nothing read |
| E18 | Answer file path missing | `ErrAnswerFileNotFound`, exit 3 |
| E19 | Answer file path is a directory or unreadable | `ErrReadingAnswerFile`, exit 1, cause kept |
| E20 | Empty answer file | `ErrAnswerFileInvalid` `is not a JSON object …` |
| E21 | Block-style YAML (`answers:\n  autonomy: L1`) | `ErrAnswerFileInvalid` with the JSON-syntax hint (§9 Q02) |
| E22 | File starts with a UTF-8 BOM | rejected as not a JSON object (no special case) |
| E23 | `{"schema_version": 2, …}` / no `schema_version` | `schema_version is 2, expected 1` / `schema_version is 0, expected 1` |
| E24 | `"answers": {"x": null}` / `{"x": {}}` / `{"x": []}` / `{"x": [1]}` | `answers.x must be a string, …` |
| E25 | Both `ID` and `Slot` keys present with different values | the `ID` entry is used; the `Slot` key stays unused |
| E26 | File value `"maybe"` for a confirm question | `ErrInvalidAnswer` reason `answer yes or no`, exit 2 |
| E27 | Path with spaces, relative path | read relative to the working directory, as given |
| E28 | 1 MiB + 1 byte file | `is larger than 1048576 bytes` |
| E29 | Data after the object (`{…}{…}`) | `has data after the JSON object` |

## 7. Test plan (TDD order)
All tests are table-driven where three or more cases share a shape. Answer files are written into `t.TempDir()`.
Failing readers and writers are tiny fakes in the test file (`failingReader`, `failingWriter`).

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestAnswerRoundTripsThroughJSON | internal/adapters/answer_file_prompter_rules_test.go | json tags and fields of §4.1 |
| T02 | R02 | unit | TestCheckQuestionRejectsEachBrokenRule | internal/adapters/answer_file_prompter_rules_test.go | each §4.4 rule 1–10 gives `ErrInvalidQuestion` with its reason; a valid question of each kind passes |
| T03 | R03 | unit | TestMatchQuestionOptionMatchesValueThenLabelIgnoringCase | internal/adapters/answer_file_prompter_rules_test.go | trim, case, value before label, no match → false |
| T04 | R04 | unit | TestResolveAnswerTextsNormalisesEachKind | internal/adapters/answer_file_prompter_rules_test.go | single, multi (order, no repeats), confirm words, free text trim |
| T05 | R05 | unit | TestResolveAnswerTextsRejectsInvalidTextsWithReason | internal/adapters/answer_file_prompter_rules_test.go | every reason text of §4.4, exit 2 |
| T06 | R06 | unit | TestDefaultAnswerResolvesTheDefault | internal/adapters/answer_file_prompter_rules_test.go | blank → false; multi default split; `UsedDefault` true |
| T07 | R24 | unit | TestPrompterErrorsReportTheirExitAndErrorCodes | internal/adapters/answer_file_prompter_test.go | table over the ten errors: `apperrors.ExitCodeFor`, `ErrorCode()`, messages, `errors.Unwrap` for wrapping ones |
| T08 | R17 | unit | TestNewAnswerFilePrompterRejectsBadFiles | internal/adapters/answer_file_prompter_test.go | E18–E24, E28, E29: right error type and reason |
| T09 | R17 | unit | TestNewAnswerFilePrompterReturnsReadErrorForADirectory | internal/adapters/answer_file_prompter_test.go | E19, `ErrReadingAnswerFile` keeps cause |
| T10 | R18, R19 | unit | TestAnswerFilePrompterConvertsEachValueType | internal/adapters/answer_file_prompter_test.go | string, number, true/false, list → right values |
| T11 | R19 | unit | TestAnswerFilePrompterLooksUpByIDThenSlot | internal/adapters/answer_file_prompter_test.go | slot fallback; E25 id wins |
| T12 | R20 | unit | TestAnswerFilePrompterUsesDefaultWhenAnswerIsMissingOrBlank | internal/adapters/answer_file_prompter_test.go | missing and `""` → default, `UsedDefault` true |
| T13 | R20 | unit | TestAnswerFilePrompterWithoutAnswerOrDefaultReturnsAnswerMissing | internal/adapters/answer_file_prompter_test.go | exit 2; message names id, slot, file |
| T14 | R21 | unit | TestAnswerFilePrompterReturnsInvalidAnswerForAWrongValue | internal/adapters/answer_file_prompter_test.go | E26; not an option → exit 2 |
| T15 | R02 | unit | TestAnswerFilePrompterRejectsAnInvalidQuestion | internal/adapters/answer_file_prompter_test.go | `ErrInvalidQuestion` before lookup |
| T16 | R22 | unit | TestUnusedAnswerKeysListsKeysNoQuestionUsed | internal/adapters/answer_file_prompter_test.go | sorted, shrinks as questions are asked |
| T17 | R07, R14 | unit | TestTerminalPrompterWritesTheQuestionBlockForEachKind | internal/cli/terminal_prompter_test.go | exact output of §4.5 per kind, with and without default/why/description/recommended |
| T18 | R08 | unit | TestTerminalPrompterEnterTakesTheDefault | internal/cli/terminal_prompter_test.go | `UsedDefault` true, values = default |
| T19 | R09 | unit | TestTerminalPrompterAcceptsNumbersValuesAndLabels | internal/cli/terminal_prompter_test.go | E04, E05, E06, E08, E09 |
| T20 | R10 | unit | TestTerminalPrompterReasksAfterAnInvalidAnswer | internal/cli/terminal_prompter_test.go | the §4.5 example output exactly; E01, E03, E07 |
| T21 | R10 | unit | TestTerminalPrompterStopsAfterThreeReasks | internal/cli/terminal_prompter_test.go | E11, exit 2, three reason lines |
| T22 | R11 | unit | TestTerminalPrompterReturnsInputClosedAtEndOfInput | internal/cli/terminal_prompter_test.go | E12 exit 10 + message; E13 accepted |
| T23 | R12 | unit | TestTerminalPrompterReturnsReadErrorWhenInputFails | internal/cli/terminal_prompter_test.go | `failingReader` → `ErrReadingPromptInput`, cause unwrapped |
| T24 | R12 | unit | TestTerminalPrompterRejectsATooLongLine | internal/cli/terminal_prompter_test.go | E14 |
| T25 | R13 | unit | TestTerminalPrompterReturnsWriteErrorWhenOutputFails | internal/cli/terminal_prompter_test.go | E15; input reader never called |
| T26 | R02 | unit | TestTerminalPrompterRejectsAnInvalidQuestionWithoutWriting | internal/cli/terminal_prompter_test.go | E17; output empty |
| T27 | R14 | unit | TestIsInteractiveInputDetectsCharacterDevices | internal/cli/terminal_prompter_test.go | `/dev/null` → true, temp regular file → false, `strings.Reader` → false (skips on Windows) |
| T28 | R15 | unit | TestTerminalPrompterCleansControlCharactersFromShownText | internal/cli/terminal_prompter_test.go | E10; returned free-text value unchanged |
| T29 | R16 | unit | TestTerminalPrompterReadsSuccessiveQuestionsFromOneInput | internal/cli/terminal_prompter_test.go | E16 |
| T30 | R23 | unit | TestBothPromptersSatisfyThePrompterPort | internal/cli/terminal_prompter_test.go | `var _ services.Prompter = (*TerminalPrompter)(nil)` and `(*adapters.AnswerFilePrompter)(nil)`; `QuestionID` set by both |
| T31 | R11, R20 | e2e (handed to wire-wave-4) | TestIntakeWithAnswerFileRunsWithoutATerminal | tests/e2e/wave_04_e2e_test.go | real binary: `forge intake "<goal>" --answers answers.json` with stdin closed answers every question from the file and defaults; a question with no answer and no default exits 2 with `answer_missing` text |
| T32 | R11 | e2e (handed to wire-wave-4) | TestIntakeWithClosedStdinExitsCancelledWithHint | tests/e2e/wave_04_e2e_test.go | real binary, no `--answers`, empty stdin → exit 10, stderr names `--answers <file>` |

## 8. Out of scope
- Any command, flag or wiring. S19 adds no command and nothing to `app.go`. The first command that asks is
  `forge intake` (S29, wave 4), so T31–T32 go to wire-wave-4 (S36); wire-wave-2 (S20) registers nothing for S19.
- Choosing between the prompters (`--answers` vs terminal) and `--use-defaults`: each asking command (S29 …).
- Logging and warning about `UnusedAnswerKeys`: the calling service (S29 should warn once).
- Arrow-key menus, raw terminal mode, colours, password input: stdlib only (ADR 0002), no new dependency.
- Context cancellation inside `Ask` (the contract has no `ctx`); Ctrl-C ends the process as Go does by default.
- A shared fake prompter for later tests: each later spec writes its own small fake or uses an answer file.
- Persona prompters for ForgeBench (S59 `int/adapters/persona_prompter*`).
- Bridging the Agent SDK `AskUserQuestion` tool to the prompter (sidecar specs S15/S16/S17).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should EOF on stdin exit 10 (cancelled) or 2 (missing input)? | 10 `ExitCodeCancelled`: the input, or the user with Ctrl-D, ended the run; the message names `--answers` (D14). |
| Q02 | Should block-style YAML answer files be accepted? | No. JSON syntax only (valid YAML 1.2), decoded with `encoding/json` (D10). A later repository using yaml.v3 can accept block YAML without changing existing files. |
| Q03 | What size limits apply? | Answer file ≤ 1 MiB; one answer text or terminal line ≤ 65536 bytes (the `bufio.Scanner` default token size). |
| Q04 | Should unknown answer-file keys be an error? | No. They are listed by `UnusedAnswerKeys` and the caller warns; a file may be shared across commands. |
| Q05 | Does "re-ask ≤ 3" mean 3 attempts or 3 re-asks? | 3 re-asks after the first ask: 4 attempts, then `ErrTooManyInvalidAnswers` (D06). |
| Q06 | When an option value is digits, does a typed number mean the position or the value? | The value wins when it matches; otherwise the number is a position (E05). |
| Q07 | Should the answer-file prompter echo the questions and answers to stdout? | No. It has no output; the calling command prints its own summary. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/adapters/... ./internal/cli/... ./internal/models/...
go test -run 'Prompter|Answer|Question|Interactive' ./internal/adapters/... ./internal/cli/...
make verify
```
No TypeScript or Python work, so `make test-sidecars` / `make test-runtime` are not needed for this spec.

## 11. Research notes
- Numbered options, comma-separated numbers for multi-choice, answers as values, option `{label, description}` shape: `.work/S19/research.md` #2.
- Fail at once on missing non-interactive input and name the flag; read piped input instead of refusing it: `.work/S19/research.md` #1.
