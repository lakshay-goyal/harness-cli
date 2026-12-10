# S80 built: Data handling disclosure

Tells the user, at the design gate, which nodes send data off the machine and to which hosts. The summary is
shown inside the pick question, recorded in `.forge/data_handling.json` before the pick, and a pick with
undeclared egress is refused (exit 6). Wiring is left to wire-wave-12 (S85).

## Commands (constructors only, not registered)
- `newDisclosedDesignCommand(DisclosingDesignService)`: `forge design` (S38 text, then a `data handling` block; `--json` adds `data_handling`), with sub-commands:
  - `pick <letter>`: S38 pick line, `data handling recorded → .forge/data_handling.json`, the variant section.
  - `data-handling [--json]`: the recorded section (variant, 12-hex spec hash, record time).
- S38 constructors are unchanged; `design_command.go` only gained `addDesignFlags`.

## Files by layer
- model: `internal/models/data_handling.go`
- errors: `internal/apperrors/data_handling_disclosure_errors.go` (undeclared 6, not recorded 3, stale 4, corrupt 2, load 1, save 1)
- repository: `internal/repositories/data_handling_repository.go`
- services (merged per D39): `data_handling_summary_service.go` (summary builder, `DescribeVariant`, `SaveRecord`, `FindRecorded`), `data_handling_summary_service_guards.go`, `data_handling_summary_text.go`, `data_handling_summary_design_service.go` (decorator plus wrapped prompter)
- dto / mapper: `internal/dtos/design_dto.go` (new types), `internal/mappers/design_mapper_data_handling.go`
- command: `internal/cli/design_command_data_handling.go`

## Rules
- A node sends data when it is llm, agent, an external write, or has a non-blank `uses` (reasons and order of L0-09); a node with only `data_egress` is shown as `declared`.
- Flows with no host are undeclared and block the pick (fail closed). Prompt and rules text are never read. Control characters are shown as `?`.
- Pick order: describe, guard, load previous record, save new record, inner pick; a failed inner pick restores the previous record or deletes the new one.
- Logs hold only letters, hashes and counts.

## Data on disk
`.forge/data_handling.json`, schema_version 1, two-space JSON, one atomic write. `FindRecordedDataHandling` accepts it only when its `spec_hash` equals the hash of `spec.yaml`.

## How to try it
`go test ./internal/models/... ./internal/apperrors/... ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/...`. The real-binary rows T37 to T39 run in wire-wave-12.

## Notes
- `DataHandlingSummaryService` has two extra methods beyond spec §4.4 (`FindPreviousRecord`, `RestorePreviousRecord`) because the decorator has no repository of its own.
- `make test-race` fails on `TestRedactTextHandlesLargeTexts` (a timing limit under the race detector, in untouched secret-scanner code); every other check passes. `make lint` is NOT RUN.
