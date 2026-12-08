# S59 review (fresh-context reviewer, 2026-11-28)

Checked against: S02 §4.5 (`decodeYAMLStrict` in `internal/repositories`), S05 `CheckSpec`, S07 §4.3 (`EventSink.Emit`, `question`/`answer` event types), S19 §4.1/§4.4 (Question fields, `CheckQuestion`, `MatchQuestionOption`, `ResolveAnswerTexts`, `DefaultAnswer`, `MaxAnswerTextBytes`), S44 `ParseLedgerRules`, S38 `ErrVariantFileCorrupt` pattern, the consumers S66 R03, S67 R05/R14/D13/§4 wiring and S72 R10, 05 §8, 08-workflow Owns. CROSS-SPEC.md line 47 (R7) is aimed at S59.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | §4.3, R03–R07, D10 | `repositories.BenchTaskFileError` is a typed error outside `internal/apperrors` (breaks D16). It copied the old S38 `VariantFileError`, which S38 has since moved to `apperrors.ErrVariantFileCorrupt`. (CROSS-SPEC R7) | Replaced it with `apperrors.ErrBenchTaskFileInvalid{Path, Reason, Err}` (exit 2, code `bench_task_file_invalid`, message `<path>: <reason>`, `NewErrBenchTaskFileInvalid(path, reason, cause)`) in S59's own `forgebench_tasks_personas_errors.go` (§4.7). R03–R07, D10, D14, §5 rows 2 and 5, E02 and T05 are updated. The repository builds the error with its constructor. A missing file stays raw `fs.ErrNotExist`. |
| F2 | major (cross-spec) | consumers | S66 R03 and S67 R05/E11/T13 still name `repositories.BenchTaskFileError`. | cross-spec: S66 must map `*apperrors.ErrBenchTaskFileInvalid` (not `repositories.BenchTaskFileError`) to `ErrScorecardTaskInvalid`. cross-spec: S67 must map `*apperrors.ErrBenchTaskFileInvalid` to `ErrInvalidBenchTask` in R05, E11 and T13. |
| F3 | minor | R03 | `ListTaskIDs` fails on any folder that breaks the name pattern, so a user `--tasks` folder holding `.git` or another dot-folder is refused. | Not changed (the behaviour is fail closed). S67 can document "a task folder holds only task folders", or a later change can skip dot-folders. |
| F4 | minor | T08 | The seed test in `repositories_test` imports `services` (S05 `CheckSpec` is a `SpecService` method, plus S44 `ParseLedgerRules`) and `adapters`. An external test package makes this legal, but the test must build a real `SpecService`. | Not changed. The builder builds `SpecService` the way S05's own tests do. |

Known flag: S72 R10 calls `NewBenchTaskRepository(os.DirFS(<folder of the file>), ".").FindPersona(<file name>)`, and S67 wires `NewBenchTaskRepository(os.DirFS(dir), ".")`. Both match §4.3 exactly (`NewBenchTaskRepository(taskFiles fs.FS, rootDirectory string) BenchTaskRepository`, `FindPersona(path string) (*models.Persona, error)`, slash path inside the root, `fs.ValidPath`). S67's child command `forge exec --json --persona <file> --stop-after simulate` passes the persona as an absolute file path. S72 splits it into folder plus base name, which is a valid path. All other dependency names match. The reveal rules are deterministic, hidden texts never appear in answers or events (ids only), and untouched confirms answer `no` (fail closed). There are no hashes in this spec.

## Human decisions applied
| item | section | change |
|---|---|---|
| Q04 / D25 | §2 R09, new R18–R22 | Adds the persona `gates` block. R18: only `sign_intent`, `design_pick` and `accept`; only approve/reject or a pick (a letter or `recommended`); an `_override` key → `ErrPersonaGateOverride` (exit 2). R19: gate questions are answered only from the block; an unlisted confirm gate → `no` (fail closed); an unlisted or unavailable design pick → `ErrPersonaGateUnanswered` (exit 5). R20: an `_override` confirm is always `no`. R21: approvals are recorded. R22: seed gates. R09: gate and override questions skip the keyword match. |
| Q04 / D25 | §3 D14, new D15–D18 | Source cited as `03-answers.json Q04/Q05, decisions D25/D26`. Gate ids and question ids come from S69 §4.5 (`pipeline.sign_intent`), S38 §4.7 (`design.pick_variant`) and S49 §4.4 (`acceptance.decision`). Per-gap questions stay under the hidden-requirement rules, so S72 T26 (job-search must gap rejected → exit 7) still holds. Seeds list no `accept`. Approvals ride on the existing S07 `answer` event (extra fields `gate`, `persona_approved`), so S07 does not change. D14 now names exit 5. |
| Q04 / D25 | §4.1, §4.4, §4.5, §4.6, §4.7 | `Persona.Gates`, the gate constants and `PersonaGateQuestionIDs`; the `gates:` block in the job-search persona example and a note for all 5 seeds; `PersonaExchange.Gate`/`PersonaApproved`, `ApprovedGates()`, `GateForQuestion`, `AnswerGate`, `IsOverrideQuestion`; `CheckPersona` rule 10; worked gate examples; two new errors. |
| Q04 / D25 | §6, §7, §9 | E31–E39. T24–T28 cover R18–R22 and their error paths. T11 now refers to rules 1–9. Q03 now points at D15. |

`check_spec.sh` → ok.

VERDICT: pass
