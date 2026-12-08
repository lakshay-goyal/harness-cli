# S64 self-review
- Header/wave/tier/REQ match 08-workflow.md:89; check_spec ok; check_waves no S64 problem (§5 inside Owns incl. testdata/adopt/**).
- Names checked: S57 N8nWorkflow/N8nNode/N8nConnection/N8nNodeTypeCatalog/assets.N8nNodeTypesJSON/ErrN8nNodeTypesInvalid, uses `mcp:<connector>/<operation>` (S57 R10); S05 SpecTrigger/RetryPolicy/HumanGate/JSONSchemaSubset, rules W05/W07/W16–W19/W27/W29, CheckSpec; S04 Assumption, IntentRepository, CheckIntent; S54 VerifyRequest.TopLayer, RunVerification, VerifyOutcome; S07/S08/S13.
- Safety: unclear effects → external_write (assumed); script + prompts redacted; data block; empty write allowlist; never overwrites; no phase/gate decided for the user.
- Kept as questions: Q01 (ladder above L0 not run by adopt), Q06 (FileStore in service), Q03 (spec.* assumption slots).
