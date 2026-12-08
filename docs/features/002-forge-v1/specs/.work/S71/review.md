# S71 review (fresh context, RW pass)

Checked against owners' §4: S69 `PipelineDependencies` (17 fields), `PipelineSettings`, `NewPipelineService`, `newNewCommand`/`newResumeCommand`/`newResearchCommand`; S70 `BenchABDependencies` (7 fields), `NewBenchABService`, `NewABResultRepository(projectFileStore)`, `newBenchABCommand`; S68 `benchCommand`, `FixLoopService`. Handed rows exist: S69 T24–T26, S70 T31, S30 T25–T26, S31 T34–T35. §5 = Owns + D19.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.1, R03 | `absoluteProjectDirectory(...)` helper is gone (S28 D11); R03 described its error. | Use `application.AbsoluteProjectDirectory`; R03 restated (absolute dir passed; start-up error is S11/S28's); T04 maps R03. |
| F02 | major | T10, R07 | S70 T31 success half runs `forge bench ab`, whose children run `forge exec` (S67 R14); `exec` is registered only by S73, so at this wave the row could not pass. | New D09: success half handed to S73; T10 keeps the broken-candidate half (exit 9, no `ab/`). cross-spec: S73 must add S70 T31's success half (applied in S73 review). |
| F03 | major | §4.1, R02, R04 | Clocks passed as `time.Now`; S68 D04 now makes `App.CurrentTime` the clock of every service (candidate Apps also run this helper). | `application.CurrentTime` for `Clock` and `CurrentTime`. |
| F04 | major | E05 | Said exit 5 after design; S69 T25/E35 says exit 2 `answer_missing`, design `running`. | Fixed. |
| F05 | — | §8 | CROSS-SPEC: S69 emits `phase_changed`. | Checked (S69 R27, D17); §8 note updated; nothing to wire. |
| F06 | minor | Q01 | Python text extractor unwired; S31 T34 NOT RUN. | Left as REVIEW FLAG for the closeout. |

check_spec.sh: ok

VERDICT: pass
