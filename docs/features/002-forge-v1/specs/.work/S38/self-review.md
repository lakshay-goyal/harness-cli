# S38 self-review (spec-reviewer list + 05/06/08)
- Contradictions: DiffVariants returns models.VariantDiff, not SpecDiff, because SpecDiff is S52's file in wave 6 (D07, Q04). Added RunDesign (refinement) and variant.json (Q05). PickVariant keeps the contract signature `error`.
- Sources: every D has a source (PRD lines, research R1/R2, 05-arch §, S0x R-ids). Pick-blocking by review severity → Q01.
- EARS/testable: R01–R26 each in §7; exact texts in §4.5/§4.8/§4.9 so tests can assert them.
- Layers: no requests file (Owns) → guards (D11, S14 precedent); cli imports adapters only for NewAnswerFilePrompter (S29 precedent); yaml only through SpecRepository; JSON in repository; logging only in service (R26).
- Fixed: T07 requirement mapping (R03, R25); removed exit 8 from forge design; replaced template-like `<title>` text.
- Risk: S03 StartPhase on a phase that is already running or blocked (re-running forge design) must be allowed by S03. S03 says a re-run marks later phases stale. If it rejects a running phase, the wiring spec must reconcile this.
- Risk: S17 tool gate uses the profile write allowlist (variants/**), so an agent could still write variant files. D03 hash check catches this at pick time.
- Coordinator note applied: claim-citation line in context prompt (R25, D18, T26).
