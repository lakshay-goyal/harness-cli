# S19 test manifest

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestAnswerRoundTripsThroughJSON | internal/adapters/answer_file_prompter_rules_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T02 | R02 | TestCheckQuestionRejectsEachBrokenRule; TestCheckQuestionAcceptsAValidQuestionOfEachKind | internal/adapters/answer_file_prompter_rules_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T03 | R03 | TestMatchQuestionOptionMatchesValueThenLabelIgnoringCase | internal/adapters/answer_file_prompter_rules_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T04 | R04 | TestResolveAnswerTextsNormalisesEachKind | internal/adapters/answer_file_prompter_rules_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T05 | R05 | TestResolveAnswerTextsRejectsInvalidTextsWithReason | internal/adapters/answer_file_prompter_rules_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T06 | R06 | TestDefaultAnswerResolvesTheDefault | internal/adapters/answer_file_prompter_rules_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T07 | R24 | TestPrompterErrorsReportTheirExitAndErrorCodes | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T08 | R17 | TestNewAnswerFilePrompterRejectsBadFiles; TestNewAnswerFilePrompterRejectsAMissingFile | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T09 | R17 | TestNewAnswerFilePrompterReturnsReadErrorForADirectory | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T10 | R18, R19 | TestAnswerFilePrompterConvertsEachValueType | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T11 | R19 | TestAnswerFilePrompterLooksUpByIDThenSlot | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T12 | R20 | TestAnswerFilePrompterUsesDefaultWhenAnswerIsMissingOrBlank | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T13 | R20 | TestAnswerFilePrompterWithoutAnswerOrDefaultReturnsAnswerMissing | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T14 | R21 | TestAnswerFilePrompterReturnsInvalidAnswerForAWrongValue | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T15 | R02 | TestAnswerFilePrompterRejectsAnInvalidQuestion | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T16 | R22 | TestUnusedAnswerKeysListsKeysNoQuestionUsed | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |
| T17 | R07, R14 | TestTerminalPrompterWritesTheQuestionBlockForEachKind | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T18 | R08 | TestTerminalPrompterEnterTakesTheDefault | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T19 | R09 | TestTerminalPrompterAcceptsNumbersValuesAndLabels | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T20 | R10 | TestTerminalPrompterReasksAfterAnInvalidAnswer; TestTerminalPrompterWritesTheReasonForEachInvalidLine | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T21 | R10 | TestTerminalPrompterStopsAfterThreeReasks | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T22 | R11 | TestTerminalPrompterReturnsInputClosedAtEndOfInput | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T23 | R12 | TestTerminalPrompterReturnsReadErrorWhenInputFails | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T24 | R12 | TestTerminalPrompterRejectsATooLongLine | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T25 | R13 | TestTerminalPrompterReturnsWriteErrorWhenOutputFails | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T26 | R02 | TestTerminalPrompterRejectsAnInvalidQuestionWithoutWriting | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T27 | R14 | TestIsInteractiveInputDetectsCharacterDevices | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T28 | R15 | TestTerminalPrompterCleansControlCharactersFromShownText | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T29 | R16 | TestTerminalPrompterReadsSuccessiveQuestionsFromOneInput | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T30 | R23 | TestBothPromptersSatisfyThePrompterPort | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T31 | R11, R20 | TestIntakeWithAnswerFileRunsWithoutATerminal (handed to wire-wave-4, tests/e2e/wave_04_e2e_test.go) | - | not written here: owned by wire-wave-4 (S36) |
| T32 | R11 | TestIntakeWithClosedStdinExitsCancelledWithHint (handed to wire-wave-4) | - | not written here: owned by wire-wave-4 (S36) |
| T33 | R11, R14 (E30) | TestTerminalPrompterHandlesWindowsLineEndings | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T34 | R14, R15 (E31) | TestTerminalPrompterEchoesTheCleanedLine | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T35 | R15 (E32) | TestTerminalPrompterCleansTheUserTextInTheReasonLine | internal/cli/terminal_prompter_test.go | red: compile (undefined: services.Prompter, TerminalPrompter, models.Question) |
| T36 | R17 (E27) | TestNewAnswerFilePrompterReadsARelativePathWithSpaces | internal/adapters/answer_file_prompter_test.go | red: compile (undefined: models.Question, adapters.AnswerFilePrompter) |

## New rows (not in spec section 7)

| row | edge case | source |
|---|---|---|
| T33 | E30: CRLF line and a lone CR inside a line | spec 4.5, R11 |
| T34 | E31: echo of piped input is the cleaned line | R14, R15 |
| T35 | E32: the user text inside the reason line is cleaned | R15, 4.5 |
| T36 | E27: relative path with spaces | spec section 6 E27 |

## Edge-case decisions (cases not in section 7)

- E14 follow-up call after a too-long line: out of scope. `bufio.Scanner` cannot resume after `ErrTooLong`, so the prompter is unusable afterwards; the error itself is covered by T24.
- E33 Unicode case folding: covered by T03 (`strings.EqualFold` simple folding, case `école` for `École`); exotic folds such as `ß` are out of scope.
- E34 value pass beats another option's label: covered by T03.
- E35 blank label falls back to value, equal labels first match wins: covered by T03.
- E36 default or recommended with empty multi items or only a comma: covered by T02.
- E37 confirm default `Y` stored as `yes`: covered by T06.
- E38 over-long free-text default fails at check time: covered by T02.
- E39 nil options for a choice kind and wrong-case kind: covered by T02.
- E40 numbers keep their JSON text (`2.50`, `1e3`): covered by T10. A duplicate JSON key inside `answers` (last one wins): out of scope, the standard decoder behaviour.

## Status

No row is green-before. Both packages fail to compile (model, port, errors and prompters do not exist yet), so every row is red by compile error.
