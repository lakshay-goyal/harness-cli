# S19 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | minor | R17 vs Q04 | R17 said "has an unknown key" is invalid while Q04 says unknown answer keys are allowed; only top-level keys are meant (DisallowUnknownFields on `answerFileDocument`). | R17 now says "unknown top-level key (keys inside `answers` are free, Q04)". |
| F02 | minor | §4.6, D10/D11 | 06-contracts.md §5 S19 says the answer file is a "YAML/JSON map questionID\|slot → value"; S19 refines it to JSON syntax with a `schema_version` + `answers` wrapper. Decided and sourced (D10, D11, Q02), not a contradiction of a human answer. | Left; closeout should update the 06-contracts row to the S19 shape. |
| F03 | minor | §4.4 rule 7 | `multi_choice` option values with a comma make the question invalid (exit 1). S25 builds options from `intent_slots.yaml` texts (value = label = text). | Left in S19; note for S25: its multi-choice option texts must not contain `,` (else `ErrInvalidQuestion`). |
| F04 | minor | §4.6 | The answer-file prompter reads the user's file with `os` directly, not through `storage.FileStore`. Same as the S07 scripted adapters (adapters own external input), and the path is outside `.forge/`. | Left. |
| C01 | check | §4.1–§4.2 | Models and port match 06-contracts.md §5 S19 (`Question`, `Answer`, `Prompter.Ask`), and S25 uses `models.QuestionOption` with S19's field names (S25 Q03). | OK. |
| C02 | check | §4.3, D16 | Ten typed errors in `internal/apperrors/prompter_errors.go` (Owns); exit codes 1/2/3/10 exist in 06-contracts.md §3. | OK. |
| C03 | check | §5 | Files only in the Owns cell (`models/question.go`, `services/prompter.go`, `cli/terminal_prompter*`, `adapters/answer_file_prompter*`, `apperrors/prompter_errors.go`). Depends only on S02 (wave 0/1). `adapters` does not import `services` (D02). | OK. |
| C04 | check | safety | Shown text is cleaned of control and bidi characters (R15); answers stay data; no logging in adapters; EOF fails closed with exit 10 and names `--answers`. | OK. |

VERDICT: pass
