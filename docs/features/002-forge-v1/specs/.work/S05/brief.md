# S05 brief · workflow-spec

## Task row (08-workflow.md)
| S05 | workflow-spec | REQ-F04 | depends on S02 | wave 1 | tier deep |
Owns: `int/models/{workflow_spec,spec_validation_problem}.go`, `int/repositories/spec_repository*`,
`int/services/spec_service*`, `int/apperrors/spec_errors.go`, `int/assets/schemas/workflow-spec.schema.json`,
`int/assets/workflow_spec_schema_assets.go`, `int/dtos/spec_dto.go`, `int/mappers/spec_mapper*`,
`int/cli/spec_command*`, `int/testutil/spec_fakes.go`, `int/testutil/testdata/specs/*`,
plus `docs/features/002-forge-v1/built/S05-workflow-spec.md`.

Same wave (cannot rely on): S03, S04, S06, S07, S08, S09, S10. Earlier wave: S01, S02.

## Requirement card
REQ-F04 · PRD §7.2 · Workflow Spec schema: node contracts, effects, reliability policy, verify blocks; JSON Schema published.
Build: spec model + YAML repo + structural validation + `workflow-spec.schema.json` + spec hash.
Keep working: round-trip and schema tests; hash stability test.

## Orchestrator's assignment (extra scope)
- all PRD §7.2 fields and node kinds; unique node ids, known kinds/effects, edges reference existing nodes, required fields per kind
- published JSON Schema (`forge spec schema`); canonical spec hash (sha256 over canonical JSON, stable across key order and formatting)
- `forge spec show|validate`
- ship the PRD x-posting example (§7.2 + §8.2 node list) as test data under `internal/testutil/testdata/specs/` in a valid form, plus broken variants later lint specs can reuse
- define own `models.SpecValidationProblem` (S04 is in the same wave)

## Answers and decisions that apply
- 03-answers Q01 / D01: YAML via gopkg.in/yaml.v3, imported only in internal/repositories (ADR 0003, S01).
- D04: never edit app.go / root_command.go / cli_test.go / e2e files; wire-wave-1 (S11) registers.
- D05: command constructors take service interfaces.
- D11: research recorded in research.md; adopted items become decisions sourced to the URL.

## Contracts I own or depend on (06-contracts.md)
- §1: `forge spec show [--json]` · `forge spec validate [--file]` · `forge spec schema` (S05).
- §2: `spec.yaml` YAML `WorkflowSpec`, S05 owns the repo; S38 writes variants `variants/<x>/spec.yaml`.
- §3: exit codes 0–10 exist after S02.
- §5 S05: WorkflowSpec, SpecNode, NodeVerify, SpecRepository, SpecService, `assets.WorkflowSpecSchemaJSON`;
  own `models.SpecValidationProblem{Path, Message}`; default path `spec.yaml`.
- §5 S02: FileStore gains AppendFile/ListFiles/DeleteFile; `runCommandForTest(t, command, stdin, args...) commandTestResult{Stdout, Stderr, ExitCode}`.
- §5 S12: `LintInput{Spec *models.WorkflowSpec …}`; rule ids L0-01…L0-09 (consumers of my testdata).
- §5 S21: `VerifyReport.SpecHash`; §5 S34: `CompileResult.SpecHash` (consumers of SpecHash).
- §8: node ids `[a-z][a-z0-9_]*`; SC ids `SC1…`; claim ids `C1…`.
- 05-architecture §7: models carry yaml and json tags; every stored format has a version.
