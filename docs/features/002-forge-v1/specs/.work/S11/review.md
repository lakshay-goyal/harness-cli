# S11 review (fresh context, wiring)

Checked: every constructor in §4.1 against its owner's §4/§8 (S02 NewAppWithDependencies, S03 NewPhaseService/NewAuditRepository,
S04 NewIntentService/NewIntentRepository/newIntentCommand/JobSearchIntentYAML, S05 NewSpecService/NewSpecRepository/newSpecCommand/SpecTestdata,
S07 NewEventLogService (6 args)/NewEventRepository/NewSessionRepository/NewPassThroughEventRedactor/BuildCostRecorder,
S08 NewProfileRepository(forgeFileStore, assets.ProfileFiles)/NewProfileService/NewToolGateService(4 args)/ToolGateSettings/ResolveExistingPath),
config.ProjectDirectoryEnvName (S02 §4) and config.ForgeDirectoryEnvName (config.go:21). All match.
Handed e2e rows exist in their source specs (S02 T39, S03 T47, S04 T29/T30, S05 T28/T29, S07 T33) and need only intent/spec/init/status/version,
which this spec registers. Message texts used by tests match S03 (v99), S04 (V14, `Autonomy: L1`, valid line), S05 (W01, `Nodes:    6`, valid line).
§5 edits only Owns files plus D19 implicit files (execute.go, cli_test.go) and D16 (a) wire_wave_1_errors.go. No CROSS-SPEC line targets S11.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | minor | §7 T12 | E10 runs `spec validate --file broken_version.yaml` but does not say where the test puts the file (S05 resolves `--file` through the spec repository on the `.forge` store). | Left: the builder writes it with `writeForgeFile(t, dir, "broken_version.yaml", testutil.SpecTestdata(t, "broken_version.yaml"))`; obvious from D12/§4.6. |
| F2 | minor | §7 T14 | Doc check has no test name (reviewer grep). | Left: docs are not code; the grep commands are exact and checkable. |
| F3 | minor | §6 E08 | `JobSearchIntentYAML` with L3 may also trigger the S04 D10 "irreversible_actions slot unanswered" line, not only V36. | Left: T10 checks the V14 line is present (contains), so extra lines do not break it. |

VERDICT: pass
