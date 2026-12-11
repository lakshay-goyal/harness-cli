# S05 findings (codebase-explorer, spot-checked by the spec writer)

## Decorator template
- `internal/services/deploy/versioned_deploy_service.go:15-20` log message constants in one const block; :25-30 struct {inner, deps, logger}; :34-37 constructor returns &struct; :40-53 decorated method: inner, return on error, extra step, log `service.logger.Error(const, "error", err)` and return the inner result; :66-68 pass-through `return service.inner.X(...)`.
- Test template `versioned_deploy_service_test.go:17-45` (inner fake counts calls, fixed results), :55 `testutil.DiscardLogger()`, :121-131 log buffer + `strings.Contains(buffer, const)`.

## PhaseService
- `internal/services/shared/phase_service.go:19-36` 8 methods: CurrentState, StartPhase, RecordGate, CompletePhase, BlockPhase, AddBuildCost, AppendAudit, ListAudit. :17-18 one goroutine at a time, no lock in the file.
- `CompletePhase` :135-160: unknown phase (:137), load error (:140), `ErrPhaseNotRunning` (`phase_service_guards.go:61-66`; an already-passed phase is not running), `ErrGateNotApproved` (`phase_service_guards.go:72-83`), save error (:159). Monitor has no gate.
- No fake PhaseService in package `shared` tests; real one: `newTestPhaseService(fileStore, clock)` `phase_service_test.go:32-35`.
- `logger.Warn` used in package: `phase_service.go:95`, `tool_gate_service.go:164`.

## ProfileService
- Interface `profile_service.go:20-35`: GetProfile(name), ListProfiles(), GetSystemPrompt(profile AgentProfile) (string, error), GetToolCatalog().
- `GetSystemPrompt` :115-132: unsafe file name / read error / blank prompt → ("", ErrLoadingSystemPrompt); otherwise the prompt untrimmed. Does not use profile.Name.
- Embedded prompts end with one "\n" (`assets/profiles/builder.md`, `interviewer.md`).
- Existing fake `fakeProfileService` `tool_gate_service_test.go:21-56` (GetSystemPrompt returns "", nil) — name taken in package shared.
- Real one: `newTestProfileService(store)` `profile_service_test.go:72-75`; log capture `newBufferLoggerForTest()` (text handler, debug) `profile_service_test.go:77-82`.

## Profiles and callers
- `sharedmodels/agent_profile.go:8-14` ProfileInterviewer "interviewer", ProfileResearcher "researcher", ProfileArchitect "architect", ProfileBuilder "builder", ProfileVerifier "verifier", ProfileJudge "judge", ProfileSpecReviewer "spec_reviewer". AgentProfile :38-51 (Name, SystemPromptFile, Source …).
- 9 GetSystemPrompt callers and profiles: research/gap_service.go:438 researcher; research/research_facet_service_guards.go:118 researcher; monitor/update_service.go:819 architect; design/design_service.go:420 architect; monitor/claim_recheck_service.go:253 researcher; verify/fix_loop_service.go:293 builder; adopt/script_inference.go:111 architect; intake/intake_service.go:662 interviewer; build/build_service.go:192 builder. None passes judge, verifier or spec_reviewer. So D22's four names cover every D08 agent (fix loop = builder, update and adopt = architect).
- Phases: `project_state.go:10` `type ProjectPhase string`; :14-21 PhaseIntake … PhaseMonitor.

## Tag neutralising
- `use_policy_service.go:31-33` userGoalOpenTag, userGoalCloseTag, `removedTagText = "[tag removed]"`.
- `neutraliseGoalTags` :460-482: `strings.ToValidUTF8(text, U+FFFD)`, `lowerCaseASCII`, one left-to-right pass with `strings.HasPrefix(lower[position:], tag)`, a match writes `[tag removed]` and skips len(tag), else copies one byte. Matches full tags `<user_goal>` / `</user_goal>`.
- `lowerCaseASCII` :485-492 lowers A-Z only, byte positions kept. Same package → callable.
- `buildClassifierPrompt` :454-456 wraps as question + "\n" + open + "\n" + neutralised + "\n" + close.
- Test `TestClassifyRequestNeutralisesDelimiterTagsInsideTheGoal` `use_policy_classifier_test.go:97-104`.

## Lint (.golangci.yml)
- funlen 60 lines / 40 statements; gocyclo 10; gocognit 15; nestif 4; sloglint kv-only, snake_case keys; forbidigo bans panic, fmt.Errorf; depguard: services/shared imports no later phase. Excluded for _test.go: funlen, gocyclo, gocognit, nestif, goconst.

## Concurrency
- ADR 0005: no goroutines/sync in production outside its table; a _test.go may run one race check. The research facet loads its prompt once in `loadResearcherProfile` (`research_facet_service_guards.go:113-121`).
