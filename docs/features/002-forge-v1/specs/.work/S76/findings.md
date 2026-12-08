# S76 findings (every fact path:line; specs are the contracts of earlier waves)

## Current code (reference domain)
- F01 internal/storage/file_store.go:15-21 — FileStore has ReadFile, WriteFile, FileExists, RootDirectory; a missing file matches fs.ErrNotExist (:13-14).
- F02 S02 adds AppendFile, ListFiles, DeleteFile (06-contracts.md:140-142; specs/S02-foundation-code-seams.md:27 R06 "missing file → nil", :104-105).
- F03 internal/apperrors/project_errors.go:5-20 — error shape: struct + NewErrX + Error() + ExitCode() + ErrorCode().
- F04 internal/apperrors/error_interfaces.go:10-16 — ExitCoder / ErrorCoder interfaces; cli prints once (internal/cli/execute.go:41-48).
- F05 internal/services/project_service.go:24-49 — interface + unexported struct + New… with logger and clock; guards in project_service_guards.go:6-16 (log then typed error).
- F06 internal/cli/init_command.go:16-46 — request → Validate → service → mapper → print to command.OutOrStdout().
- F07 internal/requests/init_project_request.go:17-38 — Validate uses validators.RequireNotBlank/RequireMaxLength.
- F08 internal/testutil/testutil.go:14-43 — FixedTime 2026-11-28T09:00:00Z, FixedClock, DiscardLogger, ErrDiskFull, FailingFileStore.
- F09 `grep -rni contribut internal` → nothing; no contribution code exists.

## Earlier-wave contracts this spec uses
- F10 S51 RunRepository.ListRunIndexEntries (file order; missing → empty) specs/S51-deploy-local-cron.md:427-435; RunIndexEntry :142-155; RunStatusFailed "failed" :133.
- F11 S55 "last entry of each run id (file order)" rule specs/S55-monitors-regressions.md:21 (R03).
- F12 S55 RegressionFixtureRepository.FindRegressionFixture → fs.ErrNotExist | ErrRegressionFixtureCorrupt (exit 1) specs/S55-monitors-regressions.md:195-200, :310; RegressionFixture fields :105-117 (run_id, spec_hash, failed_node, error_code, reason, spans); texts already redacted by S13 (:24 R05).
- F13 S55 TruncateUTF8(text, maxBytes) specs/S55-monitors-regressions.md:269.
- F14 S13 SecretScanner / NewSecretScanner / RedactText, marker "[REDACTED]" specs/S13-secrets-redaction.md:124-131; rules 1–13 incl. url_credentials and credential_assignment.
- F15 S04 IntentRepository.FindIntent → fs.ErrNotExist | *IntentDecodeError specs/S04-intent-contract.md:222; NamedSource{Name, Value, Settings} :127-131; Assumption{Slot, Value, Assumed} ; Signature.SignedBy; testutil.NewJobSearchIntent :369.
- F16 S05 SpecService.GetSpec / CheckSpec / SpecHash specs/S05-workflow-spec.md:261-270; SpecRepository.SaveSpec(path, spec) atomic YAML :19 R02, :198; WorkflowSpec fields :88-130; JSONSchemaSubset :153-163; NodeVerify :142-151.
- F17 S59 BenchTask / Persona models and enums specs/S59-forgebench-tasks-personas.md:69-160; repository FindTask over fs.FS :177-183; reasons :185-192; CheckPersona :305 and rules table; seed gates D17 :64; R16 seed checks :37.
- F18 S67 R08 task guard: request not blank, enums, CheckPersona specs/S67-bench-runner.md:26; OpenTaskDirectory func(dir) BenchTaskRepository :362.
- F19 S68 wiring helper openBenchTaskRepository(dir) = NewBenchTaskRepository(os.DirFS(dir), ".") specs/S68-wire-wave-8.md:202-207; bench parent command variable `benchCommand` :54 (D10).
- F20 S44 ParseLedgerRules(text) ([]LedgerRule, bool) specs/S44-l3-simulation-service.md:355; grammar §4.3 :316-332; ledger sources D07 :71 (simulated-clock criteria, constraints, `ledger:` verify entries, R22-R24 :46-48); default window 7d :58.
- F21 S25 slot `constraints` with intent_field constraints specs/S25-intake-slot-engine.md:174.
- F22 S02 runCommandForTest specs/S02-foundation-code-seams.md:40, :208-209.
- F23 06-contracts.md §3 exit codes 0–10 (no new code allowed, 05-architecture.md §3.2 item 9).
