# S58 agent-sdk-target: test manifest

Written by feature-tdd. Do not edit by hand; re-run the skill if the spec changes.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestAgentSDKTargetIsNamedAgentSDK | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T02 | R01 | TestNewAgentSDKTargetRejectsATemplateThatDoesNotParse | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T03 | R02 | TestAgentSDKTargetRefusesSpecsThatAreNotOneAgentNode | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T04 | R03 | TestAgentSDKTargetAcceptsOnlyTheTriggerToAgentEdge | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T05 | R04 | TestAgentSDKTargetRefusesFieldsItCannotCompile | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T06 | R05 | TestMapAgentToolsMapsBuiltinAndMCPToolNames | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: mapAgentTools, agentToolSet) |
| T07 | R06 | TestAgentSDKTargetRequiresWriteEffectsForFileChangingTools | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: mapAgentTools) |
| T08 | R07 | TestAgentDefinitionSetsMaxTurnsToStepCapPlusOne | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: buildAgentDefinition) |
| T09 | R08 | TestAgentOutputSchemaIsStrictJSONSchemaOrRefused | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: agentOutputSchema) |
| T10 | R09 | TestMapAgentInputsAcceptsOnlyTriggerBindings | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: mapAgentInputs, agentInputBinding) |
| T11 | R10 | TestAgentTimeoutBecomesMillisecondsOrIsRefused | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: agentTimeoutMilliseconds); also covers 0s, 0, 10 and 500us (E13) |
| T12 | R11 | TestAgentTriggerTakesTheTimeZoneFromSpecOrIntent | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: agentTrigger) |
| T13 | R12, R16, R19 | TestAgentSDKTargetMatchesGoldenJobSearchAgent | internal/services/agent_sdk_target_golden_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build); golden folder not yet generated |
| T14 | R12, R16 | TestAgentSDKTargetMatchesGoldenMinimalAgent | internal/services/agent_sdk_target_golden_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build); golden folder not yet generated |
| T15 | R12 | TestAgentSDKTargetNeverCopiesTestFiles | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T16 | R13 | TestAgentSDKTargetKeepsAnEditedPromptOnRecompile | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T17 | R14 | TestAgentSDKTargetRefusesTwoTemplatesForOnePath | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T18 | R15 | TestAgentSDKTargetReturnsWritingErrorWhenTheThirdWriteFails | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T19 | R16 | TestAgentSDKTargetReturnsTheHashErrorAndWritesNothing | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T20 | R17 | TestAgentSDKTargetIsDeterministic | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T21 | R18 | TestAgentSDKTargetWritesSpecTextOnlyAsJSON | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T22 | R19 | TestAgentSDKProjectUsesOnlyStrippableTypeScript | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T23 | R24 | TestCompiledAgentProjectPassesItsCheckWithRealNode | internal/services/agent_sdk_target_node_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) (skips without node >= 22.18) |
| T24 | R20-R30 | TestAgentSDKHelperTestsPassWithRealNode | internal/services/agent_sdk_target_node_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) (skips without node >= 22.18) |
| T25 | R20 | buildQueryOptions maps the definition to locked-down SDK options; buildQueryOptions leaves out schema, servers and model that the definition does not have | internal/assets/agentsdk/project/src/forge/agent_options.test.ts | red: load (ERR_MODULE_NOT_FOUND ./agent_options.ts) |
| T26 | R21 | the guard denies tools outside the allowlist and caches by tool use id | internal/assets/agentsdk/project/src/forge/tool_guard.test.ts | red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) |
| T27 | R22 | the guard denies the call after the step cap and aborts; runAgentOnce aborts when the third parallel call passes a step cap of two | internal/assets/agentsdk/project/src/forge/tool_guard.test.ts, internal/assets/agentsdk/project/src/forge/run_agent.test.ts | red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) / red: load (ERR_MODULE_NOT_FOUND ./run_agent.ts) |
| T28 | R23 | the guard allows WebFetch only to data_egress hosts; an empty data_egress list allows WebFetch to any host | internal/assets/agentsdk/project/src/forge/tool_guard.test.ts | red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) |
| T29 | R24 | checkAgentDefinition accepts the golden definition; checkAgentDefinition rejects inconsistent definitions | internal/assets/agentsdk/project/src/forge/check_agent.test.ts | red: load (ERR_MODULE_NOT_FOUND ./check_agent.ts) |
| T30 | R25 | connectors load the used servers, and an empty names list reads nothing; connector problems are setup errors with the documented messages; loadAgentSdk turns a missing package into the install hint | internal/assets/agentsdk/project/src/forge/connectors.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connectors.ts) |
| T31 | R25, R26 | runAgentOnce sends the fenced prompt and returns a succeeded summary; buildAgentPrompt fences the inputs...; resolveAgentInputs resolves fired_at... | internal/assets/agentsdk/project/src/forge/run_agent.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_agent.ts) |
| T32 | R27 | toRunSummary maps every result subtype and abort reason; ...fails a success without structured output...; runAgentOnce keeps a result the SDK yielded before it threw | internal/assets/agentsdk/project/src/forge/run_agent.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_agent.ts) |
| T33 | R28 | runAgentOnce writes S07-shaped events and an atomic run record; writeRunSummary and appendEvent throw when the folder cannot be written; writeRunSummary leaves exactly agent_run.json | internal/assets/agentsdk/project/src/forge/agent_records.test.ts | red: load (ERR_MODULE_NOT_FOUND ./agent_records.ts) |
| T34 | R29 | secret values never reach the event log or the run record; capText leaves short text alone and marks cut text; appendEvent writes one redacted, capped line per event | internal/assets/agentsdk/project/src/forge/agent_records.test.ts | red: load (ERR_MODULE_NOT_FOUND ./agent_records.ts) |
| T35 | R30 | runAgentOnce aborts after timeout_ms | internal/assets/agentsdk/project/src/forge/run_agent.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_agent.ts) |
| T36 | R25 | newRunId and runIdPattern follow the contracts run id form | internal/assets/agentsdk/project/src/forge/agent_records.test.ts | red: load (ERR_MODULE_NOT_FOUND ./agent_records.ts) |
| T37 | R01, R16 | (handed to wire-wave-7: tests/e2e/wave_07_e2e_test.go) | - | not written here |
| T38 | R02 | (handed to wire-wave-7: tests/e2e/wave_07_e2e_test.go) | - | not written here |
| T39 | R31 | TestNewAgentSDKEvalRunnerRejectsMissingDependencies | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T40 | R32 | TestRunAgentEvalRejectsBadRequests | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T41 | R33, R34 | TestRunAgentEvalPreparesTheSandbox | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T42 | R35 | TestRunAgentEvalRunsNodeOnceWithTheEvalFlags (also NodeRunner error, last stdout line, noise before summary) | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T43 | R36, R37 | TestRunAgentEvalAppendsEventsInTheProducerContractOrder (also nested workspace dirs count files only) | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T44 | R38 | TestRunAgentEvalNeverReadsJudgeFiles | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T45 | R39 | agentEvalRunIdPattern accepts...; readEvalCaseFile reads inputs...; fixtureMcpServers starts one fixture server...; an eval run gives the SDK the workspace... | internal/assets/agentsdk/project/src/forge/eval_mode.test.ts | red: load (ERR_MODULE_NOT_FOUND ./eval_mode.ts) |
| T46 | R40 | the fixture answerer returns the next unused fixture...; a repeat fixture...; a fixture with an input...; a failure fixture...; the eval guard keeps file tools inside the workspace; a denied sandbox write does not use a step | internal/assets/agentsdk/project/src/forge/fixture_mcp_server.test.ts, internal/assets/agentsdk/project/src/forge/tool_guard.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fixture_mcp_server.ts) / red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) |
| T47 | R05 (E05, E06, E07) | TestMapAgentToolsRefusesBlankPaddedAndLookalikeNames | internal/services/agent_sdk_target_test.go | red: compile (undefined: mapAgentTools) |
| T48 | R05 (E08) | TestAgentSDKTargetCompilesAnAgentWithNoTools | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T49 | R09 (E12) | TestAgentDefinitionInputsAreSortedAndNeverNil | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: buildAgentDefinition) |
| T51 | R11 (E14) | TestAgentTriggerWorksWithoutAnIntent | internal/services/agent_sdk_target_definition_test.go | red: compile (undefined: agentTrigger) |
| T52 | §4.1 (E16) | TestAgentSDKTargetStubLineDependsOnTheMdEnding | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T53 | R17 (E19) | TestAgentSDKTargetRecompileIntoAPopulatedStoreChangesNothing | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |
| T54 | R25 (E29, E38) | TestCompiledAgentProjectRejectsBadArgumentsWithRealNode | internal/services/agent_sdk_target_node_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) (skips without node) |
| T55 | R25 (E28) | TestCompiledAgentProjectRunOnceWithoutTheSDKExitsTwoWithRealNode | internal/services/agent_sdk_target_node_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) (skips without node) |
| T56 | R25 (E28) | connectors.json that is not JSON or has the wrong version is refused | internal/assets/agentsdk/project/src/forge/connectors.test.ts | red: load (ERR_MODULE_NOT_FOUND ./connectors.ts) |
| T57 | R21 (E30) | the guard decides calls that have no tool use id without sharing a cache entry | internal/assets/agentsdk/project/src/forge/tool_guard.test.ts | red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) |
| T58 | R22 (E31) | denied calls do not count towards the step cap | internal/assets/agentsdk/project/src/forge/tool_guard.test.ts | red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) |
| T59 | R23 (E32, E33) | WebFetch egress checks use the real host and leave WebSearch alone | internal/assets/agentsdk/project/src/forge/tool_guard.test.ts | red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) |
| T60 | R27 (E34) | toRunSummary zeroes bad usage, falls back to the init session id and caps thrown messages | internal/assets/agentsdk/project/src/forge/run_agent.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_agent.ts) |
| T61 | R30 (E35) | runAgentOnce cancels its timer after a normal finish and sets none without timeout_ms | internal/assets/agentsdk/project/src/forge/run_agent.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_agent.ts) |
| T62 | R29 (E36, E37) | secretValues keeps values of four characters or more, longest first, and redactText replaces them | internal/assets/agentsdk/project/src/forge/agent_records.test.ts | red: load (ERR_MODULE_NOT_FOUND ./agent_records.ts) |
| T63 | R32 (E41) | TestCheckAgentEvalRequestBoundaries | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: checkAgentEvalRequest) |
| T64 | R31 (E42) | TestNewAgentSDKEvalRunnerRejectsATemplateThatDoesNotParse | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T65 | R34 (E43) | TestRunAgentEvalRecreatesTheSandboxForARunID | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: NewAgentSDKEvalRunner, AgentSDKEvalRunnerDependencies, apperrors.ErrAgentEval*) |
| T68 | R37 (E46) | TestOrderAgentEvalEventsUsesTheLastRunFinished | internal/services/agent_sdk_eval_runner_test.go | red: compile (undefined: orderAgentEvalEvents, agentEvalRunOutput) |
| T69 | R40 (E47) | the eval guard denies absolute paths, symlink escapes and a missing file_path | internal/assets/agentsdk/project/src/forge/tool_guard.test.ts | red: load (ERR_MODULE_NOT_FOUND ./tool_guard.ts) |
| T70 | R40 (E48) | an operation with no fixture is a tool error; malformed fixture files are refused | internal/assets/agentsdk/project/src/forge/fixture_mcp_server.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fixture_mcp_server.ts) |
| T71 | R18 (D19) | TestAgentSDKTargetEscapesTheSpecHashAndVersion | internal/services/agent_sdk_target_test.go | red: compile (undefined: NewAgentSDKTarget, agentToolSet, assets.AgentSDKTemplateFiles … the whole services package fails to build) |

No row is green-before. Go: the services package fails to compile until the production code exists, so every Go row in it is red (compile). TypeScript: `node --test` fails at load with ERR_MODULE_NOT_FOUND for every module. Golden folders under `internal/services/testdata/golden/agentsdk/` are not written in this stage (they need the production target); the golden tests are red until `-update` creates them in feature-execute.

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01-E03 | covered: T03, T04 (spec E01-E05). A missing edge node is covered by T04 (edge to ghost). |
| E04 | covered: T05 (all 7 fields). |
| E05, E06 | new rows T47 (blank, padded, look-alike, upper-case connector, leading underscore, empty connector, missing operation). |
| E07 | new row T47 (duplicate mcp tool). |
| E08 | new row T48. |
| E09 | covered: T07 (all three tools x none/read/blank/write/external_write). |
| E10 | out of scope: step_cap below 1 has no Go rule in section 4.4; S05 lint and `checkAgentDefinition` (T29) own it. |
| E11 | array schema covered by T09; `$ref`/`oneOf` out of scope: `JSONSchemaSubset` has no such fields. |
| E12 | new row T49. |
| E13 | strengthened T11 (0s, 0, 10 refused; 500us rounds up to 1 ms, decision D??). |
| E14 | nil intent: new row T51. Invalid IANA name: out of scope, S05/S34 own time zone validity. |
| E15 | quotes, `<%`, `{{x}}`, `</script>` covered by T21 (the literal `FORGE_INPUT_DATA>>>` is in the golden prompt too). Fence-in-prompt: the prompt is author text, out of scope. |
| E16 | new row T52 (`.MD`, path forms, blank). |
| E17 | out of scope: node ids are validated by S05; `outputPathFor` only replaces the NODE_ID segment. |
| E18 | out of scope: a directory at the prompt path is a store error, same as S34. |
| E19 | new row T53. |
| E20, E21 | covered: T18, T17, T16. |
| E22 | covered: T15 (MapFS and real templates). |
| E23 | out of scope: nil spec/store/templates are programmer errors, as in S34. |
| E24 | strengthened T20 (5 rounds, several inputs and secrets). |
| E25 | out of scope for Go; the relative FORGE_DIR default is exercised by T23/T55 through main.ts. |
| E26 | covered: T13 helper uses `flag.Lookup("update")` and handles nil. |
| E27 | decision: section 4.3 wins, T13 checks 15 templated / 1 LLM. |
| E28 | new rows T56 (TS, invalid JSON and wrong version) and T55 (real node, SDK not installed). |
| E29 | new row T54 (real node: no flag, unknown flag, bad id, missing value, repeated flag). |
| E30 | new row T57 (empty or missing tool use id). |
| E31 | new row T58 (denied calls use no step). |
| E32, E33 | new row T59 (userinfo, non-string url, www, upper-case, WebSearch). Port numbers: not tested, left to the builder. |
| E34 | new row T60. |
| E35 | new row T61 (timer cancelled; late timer no effect). Both abort reasons together: out of scope, first one wins. |
| E36, E37 | new row T62 (short, unset, overlapping secrets; 8192 boundary). Surrogate pairs at the cut: out of scope. |
| E38 | covered: T33 (writeRunSummary/appendEvent throw, no .tmp). The stderr text `could not write run record: ...` lives in main.ts and is not unit-testable without a project; left to feature-execute. |
| E39 | out of scope: run ids are random; a reused `--run-id` appends, as the spec says. |
| E40 | covered: T23, T24 skip without node. |
| E41 | new row T63 (200 and 201 bytes, unicode, empty RawMessage). A bare `agent-eval-` is left open. |
| E42 | new row T64 (template parse failure in the eval constructor). |
| E43 | new row T65 (rerun removes the old sandbox; spaces in the path). |
| E44 | folded into T42 (NodeRunner error, non-summary last line, noise before the summary). |
| E45 | folded into T43 (nested directories and empty folders count files only). Symlinks and hidden files: out of scope. |
| E46 | new row T68. Mismatched run ids in the events file: out of scope. |
| E47 | new row T69. |
| E48 | new row T70. |
| E49 | covered: T44. |

## Decisions recorded (D??)

- D?? S58 T13 count: section 4.3 lists 16 files, 15 templated and 1 LLM; T13's `13/1` in section 7 is a typo. Test uses 15/1.
- D?? A positive timeout below one millisecond (for example 500us) rounds up to 1 ms, so a timeout never becomes `no timeout`.
- D?? Test-visible TypeScript APIs the spec leaves open: `createToolGuard(definition, onDecision, onStepCapReached, workspaceDirectory?)`; `loadAgentSdk(packageName?)`; `RunAgentOptions.workspaceDirectory?` and `RunAgentOptions.evalInputs?`; fixture file name `<fixtures dir>/<connector>.json`; `createFixtureAnswerer(file)` exported by `fixture_mcp_server.ts` with `answer(operation, input) -> {isError, text}` and `operations()`; `fixture_mcp_server.ts` must not load `@modelcontextprotocol/sdk` when imported.
- D?? `toRunSummary` takes the step cap number from `state.allowedCalls`; the timeout text `timed out after <ms> ms` is checked exactly in `runAgentOnce` (T35) and by prefix in `toRunSummary`.
- D?? WebFetch egress compares the URL hostname (no port, no user info) in lower case.
- D?? Go tests reuse S34's test helpers (`typeScriptTargetFixedHash`, `typeScriptTargetExpectUnsupported`, `compileCountingFailingStore`, `typeScriptNodeCommandOrSkip`, ...) and add only `agentSDK*` / `agentEval*` names.
