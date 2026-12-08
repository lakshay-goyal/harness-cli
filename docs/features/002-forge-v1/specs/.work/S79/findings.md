# S79 findings (facts as path:line; the repo is a skeleton, so most facts are earlier specs' §4)

## Reference code (exists today)
- internal/repositories/project_repository.go:18-65 — interface, unexported struct, `New…` constructor, save/find/exists on FileStore.
- internal/services/project_service.go:24-69 — interface + unexported impl + constructor with logger and clock; guards in project_service_guards.go:6-19.
- internal/cli/init_command.go:16 — command constructor shape; internal/apperrors/project_errors.go — typed error shape.
- internal/apperrors/exit_codes.go:6-12 — 0..4 today; 06-contracts.md:94-111 adds 5..10 (10 = cancelled).
- internal/testutil/testutil.go:17 FixedClock, :22 DiscardLogger, :34-43 FailingFileStore.

## The gap
- specs/S49-acceptance-sample.md:63 D11 — labels not turned into S40 cases: an EvalCase needs the node's input, which neither
  the ledger (payload only) nor the trace (`inputs_hash` only) records. :355-359 §8 proposed mapping; :369 Q01.
- specs/S27-ts-runtime-effects.md:221-257 §4.4 — `Span` has `inputs_hash`, not inputs; `OpenSpan` keeps no inputs;
  `startSpan(details{run_id,node_id,version,inputs}, now)` receives the inputs (:253); `finishSpan` (:254); `appendSpan(path, span)` (:255);
  `RunRecord.mode "live"|"simulate"` (:237-246); `readRunRecord`, `runTracePath` = `<state>/runs/<runId>/trace.jsonl`,
  `runRecordPath` = `<state>/runs/<runId>/run.json` (:256-258). R20 (:41) span build, R21 (:42) hashInputs canonical sha256,
  R22 (:43) truncation marker for outputs > 65536 bytes, R23 (:44) append. :517 Go's S13 redactor runs when Forge reads traces.
- specs/S34-ts-compiler-scaffold.md:366-367 — runWorkflowOnce writes RunRecord `running` first, then per node
  `startSpan → run → finishSpan → appendSpan(runTracePath(state, runId))`; skipped nodes get a `skipped` span.
  :80 D20 — in simulation `stateDirectory` is the S35 run directory, so spans and run.json land in
  `.forge/sim/<run-id>/runs/<fire-run-id>/`. :292 `resolveInputs` → `Record<string, unknown>` (the node's inputs). :259 NodeKind.
- specs/S35-ts-simulation-harness.md:64 D09 run dir `.forge/sim/<run-id>/`; :65 D10 fire run id in §8 format;
  :126-134 `SimulationRuntime.traceFile`; :160 RuntimePaths; D16 (:70) TS tests use node:test only.

## Readers I extend (Owns)
- specs/S44-l3-simulation-service.md:85-110 simulation.go constants; :138-147 `LedgerEntry{RunID (fire run id), NodeID, Payload}`;
  :376-388 `SimulationOutputReader` (FindOutputs/FindRun/FindLatestRun), `SimulationRepository` embeds it;
  :389 `NewSimulationRepository(forge, project)`, :391 `NewSimulationOutputReader(forge)`;
  :395-396 JSONL rule (split on \n, trailing empty piece ignored, blank/invalid/version≠1 → `*apperrors.ErrSimulationOutputUnreadable{File, Line}`);
  :416 `requests.ValidateSimulationRunID` (`^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$`); :476 error row (exit 1).
- specs/S40-llm-node-evals.md:111-123 `EvalCase` (id, node_id, category, source, input object, expectation, held_out);
  :93-98 sources (`user_example` = a row in the visible file); :82-90 categories incl. golden, boundary;
  :181-201 `EvalRepository` (FindEvalCases fs.ErrNotExist when missing, *EvalDecodeError; SaveEvalCases atomic WriteFile;
  EvalCasesExist; FindHeldOutCases missing → empty; SaveHeldOutCases); :210 held-out file `judge/<id>/held_out.jsonl`.
  R03 (:20) only `llm` nodes are evaluated; R05 (:23) eval_set path rule; R06 (:24) existing visible set used as is;
  R07 (:25) strict line checks (unknown field/source/category, duplicate id, node_id ≠ node, input not object);
  R08 (:26) missing visible set → S40 generates; R12 (:30) every 4th golden held out; D01 (:54); D02 (:55) held-out in .forge/judge.
  :284 `HeldOutEveryNth = 4`; :386 `ErrEvalSetCorrupt` exit 2; ErrLoadingEvalInputs/ErrSavingEvalResults exit 1.

## Other inputs
- specs/S49-acceptance-sample.md:126-148 `AcceptanceLabel` (simulation_run_id, session, sample_id, output_id ledger:<n>|failure:<id>,
  kind representative|edge, fire_run_id, node_id, output, verdict pass|fail, accepted, reason (redacted), labeled_at);
  :197-202 `AcceptanceRepository.FindAcceptanceLabels()` (missing → empty; *AcceptanceDecodeError); R09 :28 `ErrAcceptanceLabelsCorrupt` exit 1.
  D08 :60 highest session per run wins.
- specs/S53-wire-wave-6.md:232-243 label source: newest session per run, file order; :71 `NewAcceptanceRepository(forgeFileStore)`.
- specs/S05-workflow-spec.md:107-128 `SpecNode{ID, Kind, In map[string]string, Verify NodeVerify}`; :114 binding
  `node.out[.field]`; :142-145 `NodeVerify.Evals` yaml `eval_set`; :183 `publish.in: {text: draft.out.text}`; :245 W21 binding regex; :263 GetSpec.
- specs/S13-secrets-redaction.md:124-131 `SecretScanner`, `NewSecretScanner`, `RedactText(text, scanner)`.
- specs/S08-agent-profiles-tool-gate.md:222-226, :248 builder denies `.forge/judge/**`, `.forge/acceptance/**`, `evals/**` (not `.forge/sim/**`).
- 05-architecture.md:110-119 §7 JSONL appended, other writes atomic, schema_version everywhere; :121-128 §8 safety; :94-101 §5 held-out in .forge/judge.
- 06-contracts.md:73-77 files table (judge/, sim/, acceptance/labels.jsonl read by S40, S48); :92 evals/ in project root; §1 has no `forge eval`.
