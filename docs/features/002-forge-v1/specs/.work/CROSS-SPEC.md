# Cross-spec fixes collected from reviewers (for the final fixer pass; one owner per line)
## from R1 (S01–S05)
- S07: use S02 env readers (readChoiceEnvOrDefault for FORGE_CORE); close Q08 citing S03 spec-local D23 (PhaseService single-goroutine; fan-out buffers events).
- S09: timeout-env error wording same as S02 readers.
- S14: decode with S02 decodeYAMLStrict / write with encodeYAML (2-space); hashes bare hex (ContentHash, forge.lock).
- S18: use S02 env readers.
- S21: example spec_hash bare hex.
- S54: obey S03 D23 if evals fan out (buffer events per worker).
- S60: BaseHash bare hex.
- S69 (or phase commands): own emitting `phase_changed` event — no spec emits it.
- 06-contracts: S05 ValidateSpec row says reuse S04 problem type; S05 keeps own SpecValidationProblem (closeout/RFC fix).
## from wiring writer (S11/S20/S28)
- S12: spec.yaml path is under FORGE_DIR (06-contracts §2), not relative to project folder (F-S12-1).
- S13: offer an EventRedactor-compatible method or document that app.go bridges it (F-S13-2) — minor.
- S18: bad FORGE_JUDGE fails only judging commands (stand-in adapter errors on first use), not "any command exits 2" (F-S18-1, per S07 Q03).
- all later wiring specs (S36 S45 S53 S61 S68 S71 S73): NewApp/NewAppWithDependencies return (*App, error); extend repositorySet + addXxx helpers; close via runAndClose.
## from R2 (S06–S10)
- S17: update Q08/D09 — S09 now exposes ErrorData() (Data json.RawMessage) on the four remote errors; never in Error() text or logs.
- S22: replace *cron.ScheduleError / *cron.ZoneError with *apperrors.ErrInvalidSchedule / *apperrors.ErrInvalidTimeZone (S10 moved them to internal/apperrors/cron_errors.go; exit and error codes unchanged).
- S26 (minor): name exact cron_cases.json keys in R16 (S10 §4 lists them).
- S08 note (minor, feature-wide): ProfileDecodeError in repositories (like S04) vs S06 in apperrors — two patterns; closeout to pick one.
## from R4 (S17–S22)
- S25 (minor): multi-choice option texts must not contain `,` (S19 rejects comma values).
- S54 (minor): S21 same-minute report save can race between two processes — note or avoid.
- closeout 06-contracts: S19 answer-file row (JSON with schema_version, not "YAML/JSON map"); S21 added fields + FindReport.
## from R3 (S12–S16)
- S20 (minor): T31 redaction e2e needs a command that really logs the value (S12 doesn't log not-found path) or rely on execute.go Error-line redaction.
- S09 (docs, minor): agent.fork may list optional working_directory; max_turns/token_budget/working_directory optional on the wire (S15/S16 fixed to match).
- S01 (optional): ADR 0005 note that sidecar hosts' own Node/asyncio concurrency is outside Go scope.
- 06-contracts closeout: S13 handler param is logger.LiteralSecretFinder (not services.SecretScanner); marker const moved to models.
## from wiring writer (S36/S45/S53)
- S53: bad FORGE_DEPLOYER must give a stand-in deployer that errors on first use (S20 pattern; forge version keeps working), not start-up exit 1 (its Q02).
- S29: pass the prompter's closed-input error through unchanged so stderr names `--answers <file>` (S36 Q03).
- S39: fixture stubs use `"inputs": null` — check intended vs [] / {}.
- S44/S48/S49: one exported reader of S35 output files (owner S44) — S48/S49 reuse it.
## from R5 (S23–S27)
- S28: set UsePolicySettings.WorkingDirectory to the absolute project directory when building UsePolicyService (S24 block fix depends on it).
- S25 (closeout, minor): intent_slots.yaml read with encoding/json in services (no repository owned) — duplicate keys accepted; S02 decoder unexported.
## from R6 (S29–S33)
- S09 (major, reviewer done → final fixer): transcript 06_capability_not_supported.json uses `text.extract` → -32001, but S31 makes the Python host announce text.extract, so S16 T24 replay fails. Switch to a method no host announces (e.g. `test.not_a_capability`).
- S69: add S31 T34/T35 (quote verification with and without Python) to its research e2e.
- S45: add S32 T12 (TestDesignReviewsEachVariantWithTheScriptedJudge); pass S33 scoring service to S38 DesignService.
- closeout: exit-code table row for ErrSpecReviewVerdictInvalid (9).
## from R7 (S34 S35 S37 S38 S39)
- S36: drop stale §8 line saying make test-runtime is extended to project tests in S45 (S28 D07 did it; S34 project tests are *.test.ts.tmpl run via S34 T42).
- S69: E17 ("RunDesign nil error, no pick") is defensive only — with a prompter every no-pick is an error (6/10/2/pick). Skip the research/decide step when research already passed (DecideGaps → ErrGapsAlreadyDecided, exit 4).
- S59: BenchTaskFileError must live in internal/apperrors (D16), like S38's ErrVariantFileCorrupt.
- note for S40/S42–S44: S34 CheckVersion now returns apperrors.ErrNodeVersionUnreadable (signature unchanged); S34 runWorkflowOnce has simulate-only rethrowRuntimeErrors; simulation state folder = S35 run directory.
## from R8 (S40–S44)
- S44 exports (§4.5): repositories.SimulationOutputReader{FindOutputs(runID) (*models.SimulationOutputs, error); FindRun(runID) (*models.SimulationRun, error); FindLatestRun() (*models.SimulationRun, error)}, NewSimulationOutputReader(forgeFileStore storage.FileStore); SimulationRepository embeds it; Ledger[i] = ledger line i+1; requests.ValidateSimulationRunID(runID string) error.
- S48: read simulation files only via SimulationOutputReader + S44 models; drop own decoders; ledger:<i+1>; validate user run ids with requests.ValidateSimulationRunID.
- S49: same; AcceptanceLedgerEntry/AcceptanceTranscriptEvent → models.LedgerEntry/models.TranscriptEvent.
- S54: state what an agent-eval producer writes (run id AgentEvalRunID(...); per run in order tool_call, tool_result, assistant_text events, one run_finished with stop_reason, error event only on infra, then one outcome_check per final-state check); say no spec writes agent-eval-* runs yet (name a producer S58/S35 or open question; agent nodes stay unknown meanwhile); reconcile outcome_check with S07's closed event list; map Simulate precondition errors (5, 9) to L3 error_infra via errors.As.
- S39: skip verify.assert entries starting `ledger:` (R7 already applied).
- closeout 06-contracts §2: drop S41 as writer of evals/<node-id>/results.json; later: give --eval-node S27 fixture connectors (S43 Q06).
## from R9 (S46–S50)
- S53: NewHolisticJudgeService and NewAcceptanceService gain a third arg simulationOutputReader (pass S45's simulation repository or repositories.NewSimulationOutputReader(forgeFileStore)).
- S54: don't send llm/agent/branch nodes to RunNodeTests (S46 NodeKindHasL1Tests → no L1 test file); take their L1 from S40/S41 evals, or S43 edges for branch — else R11 merge makes them unknown forever.
- S62: call exported BuildNodePrompt(NodePromptInput{…}) (S46), not buildNodePrompt.
- S39 (optional): export node kinds that get test files so S46 stops duplicating.
- S49 note: its error renamed ErrAcceptanceRunIncomplete (S48 keeps ErrSimulationNotCompleted).
- open (closeout/RFC): label→eval-case mapping ("extends the eval set") has no owner (S49 Q01, S40 out of scope).
## from R11 (S57 S58 S59 S60 S62)
- S64: reverse of S57 mapping row 6 reads `text` when promptType=define; any imported parameter string starting `=` is an untrusted n8n expression — never copy as-is into spec model/cron.
- S66: R03 maps *apperrors.ErrBenchTaskFileInvalid (not repositories.BenchTaskFileError) to ErrScorecardTaskInvalid.
- S67: R05, E11, T13 map *apperrors.ErrBenchTaskFileInvalid to ErrInvalidBenchTask.
- closeout 06-contracts §2: add runs/<run-id>/agent_run.json and agent_events.jsonl (S58).
- note: S62 no longer calls BlockPhase (S54 already blocked verify); only appends fix_loop_blocked audit.
## from R10 (S51 S52 S54 S55 S56)
- S53: call NewCrontabDeployer(..., filepath.Join(forgeDirectory, "deploy", "crontab.backup")); list ErrRunSecretMissing (exit 9).
- S26 (reviewed → final fixer): ConnectorError code `unauthorized` for HTTP 401/403.
- S34 (reviewed → final fixer): carry that code into span error_code and RunSummary.error_code; TS test for a 401.
- S07 (reviewed → final fixer): add EventTypeOutcomeCheck = "outcome_check" (12th type), payload OutcomeCheckPayload{Assertion, Passed, Message}; not on scripted-core allowed list.
- S41 (reviewed → final fixer): correct D01 and §8 (S35/S44 do not supply agent runs).
- S63: own re-installing a rolled-back version after a rollback that follows a promotion (restore stored files, rebuild, undeploy, deploy).
- S21 (optional): save reports with exclusive create (two-process race).
- closeout/RFC: pick a producer of agent-eval-* runs (S44 follow-up or S58); until then agent nodes stay unknown and verify blocks (7).
## from R13 (S69 S70 S72)
- S59/S67 (PRODUCT DECISION for the human): how a persona bench run approves sign-intent and acceptance gates (e.g. explicit gate block in persona file). Today persona answers sign = no → every ForgeBench task stops at intake (exit 5, counted completed) → S66 never sees a spec. S72 Q07 default: approve nothing (fail closed).
- S67 (minor): state whether BenchRunnerService.RunTasks is safe for concurrent calls (S70 --workers > 1).
## from wiring reviewer (S11 S20 S28 S36 S45)
- S53, S61, S68, S71: S36's `absoluteProjectDirectory(appConfig)` helper is gone; use `application.AbsoluteProjectDirectory` (S28 D11, set in S28's `addUsePolicyService`; no error to handle). S28's `addIntakeServices` is now `addSlotEngine` + `addUsePolicyService`. `absoluteForgeDirectory` (S45) is unchanged.
- S53 (minor): S45 §8 now names `builtRepositories.simulationRepository` (embeds S44 SimulationOutputReader) for S48/S49's third argument.
## from R12 (S63–S67)
- S68: addUpdateService builds repositories.NewUpdateWorkspaceRepository(...) into field WorkspaceRepository; candidateServicesFactory.OpenWorkspace(workspace, currentTime func() time.Time) passes the clock into the candidate App; drop ReportRepository from ClaimRecheckDependencies; workspace FORGE_DIR = updates/current/<name>/project/.forge; new `forge update --reinstall` and `--claims` flags.
- S56 (reviewed → final fixer): §8 still says S51 runner reads versions/live.json → point to S51 D19 / S56 D22.
- note: bench child FORGE_DIR is now <run-dir>/<task-id>/workspace/.forge (S66 + S67 agree); S70 should be re-checked if it names the old forge/ path.
## from late fixer (done)
- applied: S07 outcome_check, S09 test.not_a_capability + optional fields, S26 unauthorized, S34 error_code flow, S41 producer = S58 via AgentEvalRunner (verify name once S54 fixer done), S01 ADR scope note, S39 NodeKindsWithTestFiles(); S56 already ok.
- open (minor): S46 may reuse S39 NodeKindsWithTestFiles (build-time cleanup); S21 exclusive create needs new S02 FileStore method — left as documented same-minute race.
## from D25/D26 fixer and final checks (done)
- applied: S54 AgentEvalRunner port (plain params RunAgentEval(ctx, spec, node, runID, caseID, caseInput)); S58 NewAgentSDKEvalRunner; S59 Persona.Gates {sign_intent, design_pick, accept}; S72 persona_approved_gates; S61 wires runner (checked); S41 names it (checked); S73 gate ids fixed to S59's; S51 exports DeployerCrontab/Launchd/Fake; S66 T21 layout.
- OPEN (build-time / follow-up, all minor, fail-closed today):
  - S40: authored final-state checks in eval cases (until then an agent node with write effects and no output schema stays unknown — S58 Q08).
  - S69/S38/S49: record persona-approved gates in state.json (events + S72 result line already mark them).
  - S58 Q09: confirm SDKModulesDirectory = <sidecar home>/typescript/node_modules holds the D12 pins.
  - S46: reuse S39 NodeKindsWithTestFiles().
  - S56/S63/S69: nobody records the first version after a deploy (S61 Q02).
  - S71: no spec wires the Python text extractor (S31 T34 NOT RUN).
  - S21: same-minute two-process report race (needs a new S02 FileStore exclusive-create).
  - S57: n8n type ids / typeVersions / parameter names UNVERIFIED — check against a current n8n before goldens are accepted.
  - S49: label → eval-case mapping ("extends the eval set") has no owner.
## from wave 12 writers (2026-12-09)
- S79 Q07 (safety, for review + RFC): S79 makes simulate mode record raw node inputs in `.forge/sim/<run>/runs/<fire>/inputs.jsonl`; some become held-out eval cases. The builder profile (S08) can read `.forge/sim/**`, so held-out case inputs are visible to the builder (PRD §10.5). Needs a decision: deny `.forge/sim/**/inputs.jsonl` to the builder (S08 profile change, owner: a wave-12 spec or S85) or accept with a reason.
- S79: if S27 tests compare whole OpenSpan/Span objects, their expected values gain the `inputs` key (D28 allows).
- closeout 06-contracts (wave 12): §1 `forge eval labels` (S79), `forge bench contribute <run-id> --consent --category --difficulty [--feasibility] [--redact]` (S76); §2 `.forge/sim/<run>/runs/<fire>/inputs.jsonl` (S79), `contributions/bench/<task-id>/` (S76).
- S76 risk (RFC): person names in free text can pass the rule-based anonymizer; mitigated by required human review (`review_required: true`).
- S77 → S85: DeployService decorator chain S51 → S65 claim check → S81 monitors → S77 probe (outermost, so the deploy command sees DeployWithProbe); register newDeployCommandWithProbe and `forge probe`; e2e T32–T35. S63 UpdateDependencies gains OPTIONAL LiveProbeService (S77 R31 after review; nil + probe needed → exit 9 ErrLiveProbeUnavailable).
- closeout 06-contracts (wave 12): §1 `forge probe [--node] [--json]`, `forge deploy --probe` (S77); §2 `.forge/probes/<run-id>.json` (S77); TS EffectMode adds "probe".
- S77 risk (RFC): probe trusts `effects: read`; a mislabelled write gets one live call (guards: read-operation allowlist + effect gate probe mode).
- closeout 06-contracts (wave 12): §1 `forge metrics north-star [<project-dir>…] [--json]` (S74, exit 0/1/2/3).
- S74 Q01/Q03 (RFC open questions): "still running" rule and "outputs accepted" evidence are defaults, not PRD-sourced.
- S74: depends on S55 CheckSuccessRate/DefaultMonitorThresholds/MonitorStatusTripped and S51 RunIndexEntry names.
- S78 → S85: replace S53's NewReportRenderService(...) call (S53:127) with NewReportRenderServiceWithDiagram(..., specService, specDiagramService); register newDiagramCommand; e2e T36–T38. closeout 06-contracts §1 `forge diagram [--variant a|b|c] [--out file.mmd]`.
- S78 (minor): Mermaid golden is hand-written; builder must confirm against the real renderer.
- S80 → S85: build DataHandlingRepository + DataHandlingSummaryService + NewDisclosingDesignService; register newDisclosedDesignCommand INSTEAD of newDesignCommand; pass the decorator to newDiffCommand and the S69 pipeline; e2e T37–T39. closeout 06-contracts §1 `forge design data-handling`, §2 `.forge/data_handling.json`, exit 6 ErrDataHandlingUndeclared.
- S80 (review): record written before the inner pick stays if the pick fails (reader treats it as stale) — reviewer to confirm acceptable.
- S81 → S85: chain S51 → S65 → S81 → S77 (outermost); give the decorated chain to newRunsCommandWithNotifications, newApproveCommand, newRejectCommand; build NotificationRepository, FailureNotificationService, FailureNotificationQueryService; register the WithNotifications runs/monitor constructors INSTEAD of S53's newRunsCommand and S61's newMonitorCommand; e2e T31–T35. closeout 06-contracts §2 `notifications.jsonl`, `notifications_seen.json`.
- S82 → S85: e2e T15 TestUserCanListAndShowTheTenRecipes only; no wiring.
- S84 → S85: use NewTestIndexedSpecLintService(…, phaseService, App.ProjectFileStore) wherever NewSpecLintService is used today; e2e T18. (Q01 revision in progress: index llm evals / agent trajectories / branch edges.)
- S83 → S85: e2e T14–T15 only; no wiring. S83 Q07: two tasks have no 'by HH:MM' oracle check (S44 approval timing undefined).
- S84 → S85 (updated): NewTestIndexedSpecLintService(specRepository, intentRepository, researchRepository, lintRules, clock, logger, phaseService, projectFileStore, evalRepository, trajectorySource) wherever NewSpecLintService is used (lint command, S54 ladder); trajectorySource = the one S41 already gets (use S54 NewEventLogTrajectorySource if S61 wired it, else NewNoTrajectorySource — then agent-only criteria fail L0-07 after build).
- S84 Q05 (minor): S40 should export its eval-set path function; S84 duplicates the rule, pinned by a test.
- S75 → S85: the eight wiring steps in S75 §8 (no-research lint with L0-06 swapped; traceability, verify, fix-loop, design on it; ablated gap service; NewAblatedPipelineServices; ablated bench runner; ExecDependencies.ProjectDirectory); e2e T40–T42. closeout 06-contracts §1 `--ablation` on `forge exec` and `forge bench ab`; event type 13 `ablation_applied`; ab_result.json `ablation` field.
- S75 open (RFC): Q02 scorecard fields not printed by `forge bench score`; Q03 L2–L4 not listed as skipped in the verify report (only in gate note + audit); Q13 `--ablation` refused outside a bench workspace.
## from wave 12 reviewers (2026-12-09)
- R-W12b (S76 S77 S81): pass ×3. S85 must still pass LiveProbeService into UpdateDependencies AND add a wiring test that it is set (a missing wire is no longer caught at start-up).
- RFC notes: S81 runs S55 CheckMonitors (a judge model call) after every finished production run → token cost per run; S76 names/handles in free text left to mandatory human review.
- R-W12a (S75 S79 S84): pass ×3. S85 must: (1) deploy chain becomes S51 → S75 NewAblationGuardedDeployService → S65 → S81 → S77 (outermost); (2) noResearchLint = S84 NewTestIndexedSpecLintService with swapped L0-06; noResearchDesign wrapped by S80 NewDisclosingDesignService (S75 §8 now says so).
- S79 Q07 RESOLVED inside S79: inputs go to `.forge/judge/sim-inputs/<sim-run>/<fire>/inputs.jsonl` (judge-only per S08); closeout 06-contracts §2 must use this path, not `.forge/sim/...`.
- New exit: S75 ErrAblatedGateNotDeployable (5). RFC notes: S40 should export one eval-set path function (S79 + S84 copy it); S84 Q08 agent-only criteria need a trajectory source (S61 wires NewEventLogTrajectorySource).
- R-W12c (S85): pass. Minor stale wording (owners S77, S80, S81): their §8 chain text omits the S75 guard and passes `time.Now`; S85 §8 and S75 §8 step 9 are authoritative (application.CurrentTime, chain S51 → S75 → S65 → S81 → S77).
