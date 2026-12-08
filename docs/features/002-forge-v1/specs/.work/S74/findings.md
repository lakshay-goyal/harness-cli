# S74 findings (code facts, from specs because the code is not built yet)
F01 specs/S21:110 VerifyReport{Verdict,SpecHash,CreatedAt}; :88-92 verdict consts pass|pass_with_warnings|fail|blocked|error; :351 ReportRepository.FindLatestReport.
F02 specs/S51:105-125 Deployment{Status canary|live|undeployed, SpecHash, DeployedAt}; :142 RunIndexEntry; :419-432 DeploymentRepository.FindDeployment (fs.ErrNotExist when missing), RunRepository.ListRunIndexEntries (missing -> empty); R34 corrupt -> ErrDeployFileCorrupt.
F03 specs/S49:126 AcceptanceLabel{SimulationRunID,Session,Accepted}; :173 FindAcceptanceLabels (missing -> empty; *AcceptanceDecodeError); D06 gate may be approved with thumbs-down.
F04 specs/S03:107-114,154,171 GateRecord{Gate,Decision,DecidedBy,DecidedAt}; ProjectState.Gates oldest first.
F05 specs/S55:19-21 R03 last entry per run id, finished = succeeded|failed; R07 success rate last 20 finished runs, <5 unknown, tripped below 0.95; :257 CheckSuccessRate, DefaultMonitorThresholds, MonitorStatus* :73-76.
F06 specs/S56 D22 rollback moves only versions/live.json; S51 D19 production pinned by deployment spec hash. So S74 does not read S56 files.
F07 internal/storage/local_file_store.go:23 NewLocalFileStore(root); internal/testutil/testutil.go FixedTime 2026-11-28 09:00Z, FixedClock(), DiscardLogger(); internal/apperrors/project_errors.go typed error shape; exit_codes.go:7-11.
F08 internal/services/project_service.go:30-48 constructor (repos, logger, currentTime func() time.Time).
