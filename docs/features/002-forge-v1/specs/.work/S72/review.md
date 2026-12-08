# S72 review (fresh context, stage 6)

Checked: §1–§9 against S69 §4 (`RunPipeline`, `PipelineRequest`, `PipelineResult`, `PipelinePhases`, R01/R18/R19/R21), S67 child command (REFINEMENTS S67, S67 D08), S59 §4 (`NewBenchTaskRepository(fs, root)`, `FindPersona(path)`, `NewPersonaPrompter(…) (*PersonaPrompter, error)`, `CheckPersona`, `RevealedRequirementIDs`, D10 `*apperrors.ErrBenchTaskFileInvalid`, D13 extra event fields), S19 (`DefaultAnswer`, `UsedDefault`), S07 (`EventRedactor.RedactText`, `NewPassThroughEventRedactor`, `QuestionData`/`AnswerData`), S40 `CheckOutputSchema`, S05 `JSONSchemaSubset`, 08-workflow row S72.
S67's child line `forge exec --json --persona <file> --stop-after simulate -- "<goal>"` is accepted exactly: §4.7 has `--json`, `--persona`, `--stop-after`, one positional goal, `--` allowed (E05, T22). REVIEW FLAG resolved. The persona is loaded as `NewBenchTaskRepository(os.DirFS(dir), ".").FindPersona(name)`, which matches S59 §4. No S59 repository error type is named.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §2 R16, §4.1, §4.3 | Used `models.PipelinePhases()` "from S03". S69 defines `PipelinePhases` as a `var` of six phases. The example result also listed deploy and monitor, which R16 can never produce. | Fixed: R16 and §4.1 now use `models.PipelinePhases` (S69, six phases), and the example drops deploy/monitor. |
| F02 | major | §2 R02, §6, §7 | No requirement or test covered the error path `ErrPreparingExecRun` (run id fails). `ErrReadingExecInput` (exit 1) had no test row. | Fixed: R02 now names both. Added E24. T13 now has an empty-random-source row and T07 a read-failure row. |
| F03 | major | §9 | With `--persona` (every bench task), S59 R11 answers the sign-intent confirm `no` (its default), and R08 would block a default `yes` anyway. Every bench run therefore pauses at intake (exit 5, `completed` per S67 D08), so S66 never sees a spec or verification. No spec decides who approves the pipeline gates in a bench run. | Moved to §9 Q07 with the fail-closed default (S72 approves nothing itself) and E25. Needs a product decision: **cross-spec: S59/S67 must define a bench gate policy** (for example an explicit `gates:` block in the persona). |
| F04 | minor | §2 R10 | Did not say how a missing persona, a bad file, a `CheckPersona` error or a `NewPersonaPrompter` error maps to exit codes. | Fixed: `fs.ErrNotExist` gives 3. The others are wrapped in `ErrExecPersonaInvalid` (2) without naming S59's type. |
| F05 | minor | §2 R12 | The `CheckOutputSchema` call shape (name plus schema map) was not given. | Fixed with the exact S40 call. |
| F06 | minor | §4.5, §5 | `jsonl_event_sink_output_schema.go` (and `jsonl_event_sink_result.go`) fit the Owns glob `int/adapters/jsonl_event_sink*` and the `<domain>_<what>` naming rule. But the file holds a schema-file reader, not part of the sink, so the domain word is misleading. | Left: renaming would need an Owns change. Recorded as minor. |
| F07 | minor | §4.6 | The override `answer` event data (`used_default`, `overridden_rule`, `from`) has no named struct. | Left: S07 lets producers add fields (S59 D13). The builder uses a small local struct in `exec_service_prompter.go`. |
| F08 | minor | cross | S69 R18 and R19 were ambiguous for `--stop-after simulate`, which S67 always passes. | Fixed in S69 R18 (S69 is under the same reviewer): `simulate` = blank, status `finished`. |

Safety: a headless run never approves an override (R07), and a default never approves (R08). Stdout carries only envelope lines, and logs go to stderr. Every line is redacted. Typed errors live only in apperrors. There are no goroutines, and the sink is single-use.

## Human decisions applied
| item | section | change |
|---|---|---|
| Q04 / D25 | §1, §2 R10, new R19–R20 | With `--persona`, S72 approves only the gates the persona's `gates` block lists (S59 R18–R19). R07 (an override is always `no`) and R08 (a default `yes` becomes `no`) stay in front of the persona. Unlisted gates stay fail closed. S59's `ErrPersonaGateUnanswered` (exit 5) is passed through unchanged. The result gets `persona_approved_gates` from `ApprovedGates()`, never nil. |
| Q04 / D25 | §3 D12, §4.1, §4.4 | D12 records the decision, cited as `03-answers.json Q04/Q05, decisions D25/D26`. The names used now include `ApprovedGates` and `ErrPersonaGateUnanswered`. `ExecResult.PersonaApprovedGates` is added, and the R14 minimal result gains `"persona_approved_gates":[]`. |
| Q04 / D25 | §6 E25–E30, §7 T27–T29 | E25 (formerly "fail closed, nothing approved") now shows a seed persona approving sign intent and the design pick, then pausing at acceptance. E26 keeps the fail-closed case for a persona without a block. E27–E30 cover an unlisted design pick, default/explicit answers, an override in the block, and runs without a persona. T27–T29 cover them. T26 (must gap → exit 7) is now reachable, because the persona signs the intent. |
| Q04 / D25 | §9 Q07 | Answered: the persona `gates` block decides. The cross-spec note to S59/S67 is resolved by S59 R18–R22. |

`check_spec.sh` → ok.

VERDICT: pass
