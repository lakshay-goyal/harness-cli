# S05 self-review (spec-reviewer list + 05/06/08), 2026-11-28

| id | severity | section | finding | action |
|---|---|---|---|---|
| F01 | minor | §4.1 | Model adds fields beyond 06-contracts §5 S05 (tz, on_error, rules, on_fail, human, verify extras, retry fields, JSONSchemaSubset shape). | Refinement only (D04, sourced to PRD §7.2); no renames. `NodeVerify.Evals` keeps its Go name with YAML key `eval_set`. |
| F02 | minor | §4.5 | Service adds DescribeSpec, CheckSpec, SchemaJSON; repository adds StorageLocation(path). | Reported for S12/S38/S52. |
| F03 | minor | §4.6 | Appendix schema patterns tightened to `SC[1-9][0-9]*` and `C[1-9][0-9]*` (06-contracts §8 ids). | Edited `.work/S05/appendix/workflow-spec.schema.json`; JSON still parses. |
| F04 | ok | §4.6 | Expected results checked by a semantic YAML diff of every appendix file against x_posting_valid.yaml (ruby YAML, scratchpad). Lint fixtures were checked against W rules: all pass structurally. | — |
| F05 | ok | §5 | Every file in the Owns cell; names chosen not to clash with S03/S04 in shared packages (`SpecValidationProblemDTO`, `specPrintableText`, `UnreadableSpecFileStore`, `SpecDecodeError`). | — |
| F06 | ok | §2/§7 | Every R in the test plan; error paths 1/2/3 covered in unit and command rows; e2e handed to S11. | — |
| F07 | minor | §9 Q12 | S12's "reachable from trigger" may expect a trigger node; the PRD example has none. | Open question with default; flagged in report. |
VERDICT: pass (no block or major)
