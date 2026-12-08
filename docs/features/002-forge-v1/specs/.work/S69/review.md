# S69 review (fresh context, stage 6)

Checked: §1–§9 against S03, S04, S06, S07, S19, S29, S30, S31, S37, S38, S44, S46, S49, S51, S54, S62 §4 (grep), REFINEMENTS S69, 08-workflow row S69, CROSS-SPEC lines 10/41/46, current code (`InitProject`, `InitProjectRequest.Validate`, `ExitCodeFor`).
Signatures confirmed: `RunIntake`, `SignIntent`, `DefaultSignerName` (S29 requests), `GetIntent` (S04), `RunFacets`/`ResetFacets` (S30), `VerifyClaims` (S31), `FindClaims` (S06), `LoadOrAnalyzeGaps`/`DecideGaps` (S37), `RunDesign` (S38), `Build` (S46), `VerifyUntilGreen` (S62; zero `VerifyRequest` is a full L4 run, S54), `SimulatePhase` + `SimulateRequest` + `DefaultSimulationSeed`/`DefaultSimulationWindow` (S44), `CollectAcceptance` (S49 owns accept), `NewLiveRunID` (S51), `NewAnswerFilePrompter`/`NewTerminalPrompter` (S19), `CurrentState`/`StartPhase` (S03), `InitProject(request)` (code, no ctx).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §2, §3, §6, §7 | CROSS-SPEC line 10: no spec emits S07 `phase_changed` (S03 Q04 expects it in events.jsonl). | Added R27 (emit `phase_changed` with `adapters.PhaseChangedData` when a step changes its phase status), D17, E34, T15c, Q09 (phase commands alone emit none); printer ignores it. |
| F02 | major | §7 | CROSS-SPEC line 41: S31 T34/T35 handed to S69's research e2e were missing. | Added T27 (Python extractor; NOT RUN when Python is missing) and T28 (Go extractor), both handed to wire-wave-9 like T24–T26; §8 wiring now says T24–T28. |
| F03 | major | §2 R15, §6 E17, §7 T10/T25 | CROSS-SPEC line 46 / REFINEMENTS REVIEW FLAG: S38 R18–R19 return an error for every no-pick case with a prompter, so E17 can only come from a fake; T25's "answers that do not pick → exit 5" is wrong (S19 R20: no answer + no default → `ErrAnswerMissing`, exit 2). | R15 and E17 marked defensive only; T10 uses a fake design; added E35; T25 now expects exit 2 `answer_missing` with design `running`, then pick + resume → 0. REVIEW FLAG resolved. |
| F04 | major | §2 R10, §6, §7 | CROSS-SPEC line 46: skip the decide step when research already passed (else `ErrGapsAlreadyDecided`, exit 4). | R10 now skips `DecideGaps` when `CurrentState` shows research `passed` (defensive); E33, T15b. |
| F05 | minor | §2 R02 | `InitProject` says the request must already be validated (internal/services/project_service.go:25); R02 did not call `Validate()`. | Fixed: R02 builds the request and calls `Validate()` first. |
| F06 | minor | §2 R12 | `Window: "7d"` literal and unqualified `SimulateRequest` while S44 defines `requests.DefaultSimulationWindow`. | Fixed: `requests.SimulateRequest{Window: requests.DefaultSimulationWindow, …}`. |
| F07 | minor | §7 | S30 T25/T26 were also handed "to S69's research e2e"; S69 does not list them. | Not fixed here: S71 (wire-wave-9) already adds the scripted-core research rows (S71 §1); left as is. |
| F09 | minor | §2 R18 | R18 (`stopped_after`) and R19 (`finished`) both matched `StopAfter: simulate`, which S67 always passes through S72. | Fixed: R18 covers phases before `simulate`; `simulate` = blank → R19. Found while reviewing S72. |
| F08 | minor | §4.2 | `PipelineSignQuestionID` is exported inside an otherwise unexported const block. | Left: tests and S72 may read it; harmless. |

Safety: sign default `no`, no deploy dependency (E31), stored text sanitised (R26), sink failures do not stop a run; sequential use of PhaseService/EventLog only (no goroutines). Layers and Owns: §5 files all inside the S69 Owns cell plus docs.

VERDICT: pass
