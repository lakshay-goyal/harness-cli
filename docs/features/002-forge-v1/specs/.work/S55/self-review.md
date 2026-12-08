# S55 self-review
- Owns: all files inside the S55 cell + D16 (monitor_errors.go, monitor_assets.go); EXTENSION needed: internal/dtos/monitor_dto.go,
  internal/mappers/monitor_mapper.go (D11/Q04) — no other spec owns them.
- Contracts: CheckMonitors(ctx) (models.MonitorReport, error) kept; alerts.jsonl Alert defined; new file regressions/<run-id>.json (refines §2).
- Fixed in review: removed a package-level slice (global state) → IsAuthFailureErrorCode switch.
- Fail closed: low volume → unknown; judge error → unknown, never ok; fixtures before alerts; nothing written on input errors.
- Safety: outputs redacted, judge sees only criteria + outputs (no sessions), samples labelled as data in rubric.
- Risk: auth check depends on the runtime emitting an auth error code (Q01); drift judge cost each call (Q06).
- check_spec: ok.
