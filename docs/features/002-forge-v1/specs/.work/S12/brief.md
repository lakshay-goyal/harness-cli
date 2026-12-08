# S12 brief · lint-engine-graph-rules

## Task row (08-workflow.md)
| id | slug | requirements | depends on | wave | tier | Owns |
|---|---|---|---|---|---|---|
| S12 | lint-engine-graph-rules | REQ-F05 | S04, S05, S06 | 2 | deep | `int/models/lint.go`, `int/services/lintrules/{rule,dag_rule,bindings_rule}*`, `int/services/spec_lint_service*`, `int/apperrors/lint_errors.go`, `int/dtos/lint_dto.go`, `int/mappers/lint_mapper*`, `int/cli/lint_command*`, `int/testutil/lint_fakes.go` |

Plus `docs/features/002-forge-v1/built/S12-lint-engine-graph-rules.md`.

## Requirement card
REQ-F05 · PRD §10.1 · "L0 lint implements every rule of §10.1" · Lint engine + rules L0-01…L0-09 ·
"One test per rule (passing and failing spec); x-posting example passes and fails correctly (M0 exit)" · Specs S12, S22, S23.
S12 builds the engine and L0-01, L0-02. S22 adds L0-08; S23 adds L0-03..07, L0-09.

## PRD §10.1 rows S12 implements
- "The DAG is acyclic except for declared map and loop nodes; every node is reachable from the trigger" — No dead nodes and no infinite loops
- "Every node input is bound; types match the producer's output schema across each edge" — Catches wiring errors before any code exists
PRD §17 M0 exit: "The hand-written x-posting spec passes and fails lint correctly".
PRD §8 phase 2: L0 lint runs on every variant before the user sees it (S38 calls the service).

## Contracts S12 owns (06-contracts.md §5 S12)
```go
type LintFinding struct { RuleID string /*L0-01…*/; Severity string /*error|warning*/; NodeID, Message string }
type LintInput struct { Spec *models.WorkflowSpec; Intent *models.IntentContract; Claims []models.Claim; Now time.Time
    ProjectedMonthlyCostUSD float64; CostKnown bool; TestIndex map[string][]string }
type Rule interface { ID() string; Title() string; Check(input LintInput) []models.LintFinding } // package lintrules
type SpecLintService interface { LintSpec(specPath string) (models.LintReport, error) } // LintReport{ Findings; RulesRun int; Passed bool }
```
Rule ids: L0-01 dag-acyclic-and-reachable (S12) · L0-02 inputs-bound-and-types-match (S12) · L0-03..L0-09 (S22, S23).
Command (06-contracts §1): `forge lint [--file] [--json]` · exit 6 on any error-severity finding.
Exit codes (§3): 6 `ExitCodeCheckFailed` example `ErrLintFailed`; 3 not found; 2 invalid input; 1 internal.

## Contracts S12 depends on
- S05: `WorkflowSpec{Version, ID, Intent, Trigger, Nodes []SpecNode, Edges [][2]string, Schemas map[string]JSONSchemaSubset, Secrets}`;
  `SpecNode{ID, Kind, Uses, Effects, In map[string]string /*input → "node.out.field"*/, Out NodeOutput, …}`;
  `SpecRepository{SaveSpec(path, spec), FindSpec(path), SpecExists(path)}`; default path `spec.yaml`, variants `variants/<x>/spec.yaml`.
  Node kinds: trigger|action|llm|agent|transform|check|branch|map|wait|human|store. Node ids `[a-z][a-z0-9_]*` (§8).
  S05 owns `int/testutil/testdata/specs/*` (x-posting test data).
- S04: `IntentContract`, `IntentRepository{SaveIntent, FindIntent, IntentExists}`.
- S06: `Claim`, `ResearchRepository.FindClaims()`.
- S02: `runCommandForTest(t, command, stdin, args...) commandTestResult{Stdout, Stderr, ExitCode}`; exit code constants 5–10.

## Architecture rules that bind S12 (05-architecture.md)
- §2: `internal/services/lintrules/` = one L0 rule per file, each implementing `lintrules.Rule`; no I/O, no logging.
- §3.7: lint rules are registered by wiring; S12 owns the rule interface; `app.go` passes the full `[]lintrules.Rule`.
- §3.4: command constructor takes the service interface; own test file via `runCommandForTest`.
- §8.1: fail closed (unknown ≠ pass).

## Related decisions
- D04 parallel safety; D05 command constructors take service interfaces; D11 research; D01 yaml only in repositories.
