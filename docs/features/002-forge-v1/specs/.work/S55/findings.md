# S55 findings
- Code facts reused from .work/S54/findings.md: apperrors shape internal/apperrors/project_errors.go:5-20; ExitCodeFor internal/apperrors/exit_codes.go:16;
  service shape internal/services/project_service.go:39,:52,:60; mapper internal/mappers/project_mapper.go:31; command internal/cli/init_command.go:16,:23,:40;
  error printing internal/cli/execute.go:48; testutil FixedClock internal/testutil/testutil.go:17, FailingFileStore :34-43.
- Repository shape to copy: internal/repositories/project_repository.go (load/save only).
- storage.FileStore AppendFile/ListFiles added by S02 (REFINEMENTS S02, S06 note); MemoryFileStore cleans paths.
- S51 §4.5 RunRepository / DeploymentRepository (written spec, wave 6) — names in brief.md.
- S21 §4.4 ReportRepository.FindLatestReport → ErrReportNotFound(3) when none.
- S07 §4.2 JudgeAdapter (adapters package). S18: codex judge cost 0, FellBack when codex missing.
- S13 RedactText(text, scanner) in services; SecretScanner interface.
- S04 IntentRepository.FindIntent; IntentContract.Budget.LLMUSDPerMonth (> 0 required), SuccessCriteria (ids SC1…, Text).
