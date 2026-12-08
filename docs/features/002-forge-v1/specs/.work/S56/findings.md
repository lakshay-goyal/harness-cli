# S56 findings (code and contracts relied on)

## Current code
- internal/storage/file_store.go:15-20 FileStore{ReadFile, WriteFile, FileExists, RootDirectory}; missing file → fs.ErrNotExist (file_store.go:12-13).
- internal/storage/local_file_store.go:39-51 WriteFile writes `<path>.tmp` then os.Rename → atomic whole-file write.
- internal/storage/memory_file_store.go:11,16 MemoryFileStore with mutex; NewMemoryFileStore().
- internal/apperrors/project_errors.go:5-19 error shape: struct + NewErrX + Error() + ExitCode() + ErrorCode(); :47-60 wrapper with Unwrap (ErrSavingProject).
- internal/apperrors/validation_errors.go:6-20 ErrInvalidInput{Field, Reason}, exit 2.
- internal/apperrors/exit_codes.go:7-11 exit code consts; :16 ExitCodeFor asks the error.
- internal/services/project_service.go:23-49 interface + unexported struct + New… constructor with logger and `currentTime func() time.Time`; :52-66 guard → repo → log → typed error.
- internal/services/project_service_guards.go:6-28 guards in a separate file; storage error → logged + ErrLoading…
- internal/repositories/project_repository.go:1-5 repo rules (no logic/logging); :36-43 json.MarshalIndent + WriteFile; :46-57 ReadFile + Unmarshal, fs.ErrNotExist passes through.
- internal/cli/status_command.go:13-33 command shape; prints with fmt.Fprintf(command.OutOrStdout()).
- internal/cli/init_command.go:45 flags via command.Flags().StringVar.
- internal/testutil/testutil.go:14 FixedTime 2026-11-28T09:00:00Z; :17 FixedClock(); :22 DiscardLogger(); :34-43 FailingFileStore (ErrDiskFull).
- .claude/rules/go-layers.md: cli calls one service method; repositories no logic; models no methods with logic.

## Contracts from earlier waves (06-contracts.md and written specs)
- S02 (06-contracts §5 S02; S02 spec R04/R06): FileStore gains AppendFile, ListFiles(dir) (direct files only, sorted, root-relative, missing dir → empty), DeleteFile; App.ProjectFileStore root FORGE_PROJECT_DIR; runCommandForTest(t, command, stdin, args...) → {Stdout, Stderr, ExitCode}.
- S05 spec §4.5 (S05-workflow-spec.md:258-268): SpecService.GetSpec(path) (any FORGE_DIR-relative .yaml path; "" = spec.yaml) errors ErrInvalidInput(file)|ErrSpecNotFound(3)|ErrLoadingSpec(1)|ErrSpecMalformed; SpecHash(spec) 64 lowercase hex (R16); models.DefaultSpecPath = "spec.yaml" (S05:78). R22 path rules: not blank, not absolute, no `..`, ends .yaml/.yml.
- S05 testutil: SpecTestdata(t, name), NewMemoryStoreWithSpec; fixture x_posting_valid.yaml.
- S14 §4 (S14-recipe-library.md:134-142, D12): forge.lock YAML in project root, written through ProjectFileStore; LockRepository{LockExists, FindLock, SaveLock}.
- S21 §4 (S21:106-175, 345-356): VerifyReport{SchemaVersion, Workflow, SpecHash, Verdict, MandatoryLayers, Layers map[string]LayerResult, Cost, CreatedAt, JudgeFellBack}; LayerResult.Nodes []NodeResult{ID, Kind, Status, Metrics map[string]string, Failures}; LayerResult.Criteria []CriterionResult{ID, Status, Note}; Verdict consts VerdictPass, VerdictPassWithWarnings, VerdictFail, VerdictBlocked, VerdictError (S21:88-92); CheckStatusPass (S21:78). ReportRepository{SaveReport, FindLatestReport, FindReport(relativePath)}; NewReportRepository(fileStore); FindReport missing → fs.ErrNotExist (R20).
- S40 §4.3 (S40:216-227): metric names schema_valid, rubric_pass, consistency_k<k>, downstream_fit, held_out_rubric_pass (rates "0.92", "n/a"), plus counts cases/samples/infra_samples/judge_cost_usd/judge_fell_back.
- S41 §4.4 (S41:178-181): allowlist_ok, step_cap_ok, no_repeated_calls, outcome_pass, useful_steps (rates) plus counts.
- S42 (S42:145): metric tests "5/6".
- S52: not written yet. 06-contracts §5: SpecDiffService.Diff(old, new) models.SpecDiff; Impact; PlanReverify. SPEC-NOTES S52: computes semver bump + re-accept flag.
- 06-contracts §2: versions/<semver>/… and versions/live.json (writer S56; readers S51, S63); reports/verify-*.json; forge.lock (root).
- 06-contracts §8: versions are semver vMAJOR.MINOR.PATCH.
- 06-contracts §5 later services: VersionService S56: RecordVersion, History, Rollback, CanPromote(candidate, live).
- 06-contracts §7: prompts/<node-id>.md in the project root (flat folder).
