# Sxx · <title>

- **Feature:** <NNN-slug> · **Tier:** light|standard|deep · **Wave:** n · **Depends on:** Sxx
- **Requirements covered:** R01, R02
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.

## 1. Problem
Two or three sentences: what is missing today and why it matters (cite 06-context.md).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN … THE SYSTEM SHALL … |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | … | 03-answers.json Q02 / decisions.md D05 / path:line |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined.
```go
// new or changed Go interfaces / structs
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/… | new | model | … | internal/models/sharedmodels/project_state.go |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestXxx | tests/internal/…_test.go | … |

## 8. Out of scope
- …

## 9. Open questions
| id | question | safe default used |
|---|---|---|

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./tests/internal/<package>/...
make verify
```
