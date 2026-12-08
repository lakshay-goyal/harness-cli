# S46 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | block | §2 R07/R18, §6, §7 | S39 writes no test file for `llm`, `agent`, `branch` (S39 R02, D12) and S42 reports a missing test file as `unknown` (S42 R12). R18 ran L1 for every node and R20 stops on `unknown`, so every spec with an llm node (x-posting `draft`) would block at exit 7. | Added `NodeKindHasL1Tests` (§4.3), D14, R07/R08/R18 skip L1 for those kinds, `no L1` in the table, E27, T29; T09 now expects L1 for 5 nodes. |
| F02 | major | §3, §9 | REVIEW FLAG: S39 D08 says its `"inputs": null` fixture stubs stay failing "until S46 (or the user) fills them"; S46 never said who fills them. | Decision D15 + Q10: S46 does not fill them (builder allowlist S08 D05 has no `tests/fixtures/**`; builder grading itself). L1 fails naming the file, exit 6. E28, T30. |
| F03 | major | §4.5 | Known flag: S62 calls S46's unexported `buildNodePrompt`, whose parameter types were never given. | Exported `BuildNodePrompt(NodePromptInput) string` with a typed input struct (`[]models.CheckFailure` for failures, matching S62's `FixEvidenceFor`). cross-spec: S62 must call `BuildNodePrompt(NodePromptInput{…})` instead of `buildNodePrompt(...)`. |
| F04 | major | §2 R08 | Resume rebuilt the node on any non-pass status, so an `error_infra` or `unknown` resume run would spend a builder run on an infra problem. | R08: only `fail` rebuilds; other statuses stop as R20. E29 added to T18. |
| F05 | minor | §2 R16/R17 | S07 R10 returns stop reason `error` together with `ErrCoreUpstream`; order of R16 vs R17 was unstated. | R17 is now checked first (E13 already expects the error unchanged). |
| F06 | minor | header | Depends on omits S04, S05, S21 (earlier waves; used for intent, spec, `CheckFailure`). | Not changed (08-workflow is not mine; no wave risk). |
| F07 | minor | §4.3 | `NodeKindHasL1Tests` repeats S39 R02's kind list (S39 exports none). | Kept with T29 pinning the list; optional cross-spec: S39 may export the list and S46 call it. |
| F08 | info | §2 R06 | Known flag: `GenerateNodeTests(spec *models.WorkflowSpec, out storage.FileStore) ([]string, error)` in S39 §4.1 matches R06's call; S39's constructor is wiring (S53). | Confirmed; no change. |

Checked: S03 StartPhase/BlockPhase/RecordGate/CompletePhase and `build_compiled`; S07 AgentRunRequest fields, stop reasons, `Usage.CostUSD`, `RecordingBuildCostRecorder`; S08 `GetProfile`/`GetSystemPrompt`, builder allowlist; S34 `Compile(ctx, "", "")`, `SpecHash`, error codes; S42 `RunNodeTests` → `LayerResult.Nodes`; ExitCoder exists. §5 files are inside the Owns cell. No CROSS-SPEC.md line aimed at S46.

VERDICT: pass
