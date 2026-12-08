# S74 brief
Row: S74 north-star-metric · REQ-C15 · deps S21,S49,S51,S55,S56 · wave 12 · standard.
Owns: int/services/north_star_service*, int/models/north_star.go, int/requests/north_star_request*, int/dtos/north_star_dto.go, int/mappers/north_star_mapper*, int/cli/metrics_command*; implicit apperrors/north_star_errors.go.
Card REQ-C15: PRD §1, §16, §17 M4 exit (00-prd.md:51,840,857). Gap brief S74 section (read-only, fail closed, each condition own reason).
Contracts used: S21 VerifyReport/ReportRepository.FindLatestReport; S51 Deployment, RunIndexEntry, DeploymentRepository.FindDeployment, RunRepository.ListRunIndexEntries; S49 AcceptanceRepository.FindAcceptanceLabels; S03 ProjectState.Gates; S55 CheckSuccessRate, DefaultMonitorThresholds; S56 D22 (rollback does not change production).
