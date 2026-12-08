# S52 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.2 | `ModelChange`, `ConnectorChange`, `ValueChange` and `ChangedNode` gave JSON names only in comments ("json snake_case"). S56 saves `SpecDiff` as `versions/<v>/diff.json` and S63 stores the plan, so the wire names must be exact. | Written out as full structs with explicit `json` tags. |
| F02 | major | §4.1 | S56's `VersionSpecDiffer` was written against an assumed signature (S56 Q01). §4 did not say which form callers must use. | Added a paragraph fixing the exact port form `Diff(oldSpec *models.WorkflowSpec, newSpec *models.WorkflowSpec) models.SpecDiff` (pointers, value result, no error, nil = empty), value arguments for `Impact`/`PlanReverify`, and `NextVersion` as the one bump routine. S56's port already matches. Applied in S56 (Q01 closed, port params `oldSpec`/`newSpec`). |
| F03 | major | cross-spec | S56 §4.4 adds `NextWorkflowVersion` with the same bump rules as S52 `NextVersion` (R17–R18). That gives two ways to do one thing (AGENTS.md §5). | Applied in S56 R03/D21: `NextWorkflowVersion` calls S52's `NextVersion(FormatWorkflowVersion(highest), bump)` and parses the result. The strict format (6-digit parts, no suffix) and `ErrInvalidInput` fields `version`/`bump` are already the same. |
| F04 | minor | R02 | `schemas[*].required` did not say whether nested `properties`/`items` `required` lists are also compared as sets. | R02 now says any `required` list at any depth. |
| F05 | minor | §2 | Field list checked against S05 §4.1 `SpecNode`/`WorkflowSpec`: every field is covered (`verify` as one JSON object). `Edges [][2]string` matches. | none needed |

Checks: 06-contracts §5 row `SpecDiffService` matches. Owns cell (`spec_diff_service`, `impact_analysis`, `reverify_planner`, `models/spec_diff.go`) covers every §5 file (`spec_diff_service_fields.go` and `reverify_planner_rules.go` match the globs). Pure service: no I/O, logging or goroutines. Typed error reuse (`ErrInvalidInput`) follows D16. No CROSS-SPEC.md line targets S52. `check_spec.sh` → ok.

VERDICT: pass
