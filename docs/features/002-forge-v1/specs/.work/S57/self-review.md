# S57 self-review (spec-reviewer list + 05/06/08)

- Contracts: implements S34 CompileTarget unchanged; adds models.CompileTargetN8n in its own model file (S34's compile.go not owned). No rename of 06-contracts names.
- Ownership: n8n_target*, n8n_node_mapping* (incl. _layout, _samples), models/n8n_workflow.go, assets/n8n/**, assets/n8n_assets.go, testdata/golden/n8n/**, apperrors/n8n_errors.go (implicit D16), built doc. Wiring → S61 (§8).
- Sources: format facts cited to n8n docs + interfaces.ts (research items 1–3). Node type ids/versions/parameter shapes NOT verified (budget) → isolated in one asset + Q01/Q02, stated honestly in research.md.
- Difference from S34 noted: S34 reports one unsupported node via ErrCompileSpecUnsupported; S57 lists all with its own ErrN8nConstructsUnsupported (SPEC-NOTES "unsupported constructs reported"). Reviewer may want alignment.
- Safety: no live writes, credentials by name only, untrusted text via encoding/json, Code stubs throw (fail closed), idempotency gap reported per node.
- -update flag reused from S34 (no second declaration) — D16.
- Fixed: T15 wording.
check_spec re-run: ok
