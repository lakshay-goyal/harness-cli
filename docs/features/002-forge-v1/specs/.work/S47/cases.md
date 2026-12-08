# S47 cases
EARS requirements: see spec §2 R01-R20 (written from this list).
- build: intent criteria order; covers node/test(L1)/test(L3 for deterministic + simulated-clock)/judge(holistic) ; all unknown at build time; save.
- score: statuses from evidence (nil layer / missing node / skipped -> unknown); criterion = AggregateCriterionStatus, then unknown if no L1 test cover.
- gap re-check: adopted gap -> nodes citing its claims in rate_limit/rules; none -> fail; none with verify -> fail; else combine L1 statuses; pending -> unknown; rejected/deferred ignored; gaps.json missing -> warn note.
- orphan cover SC9 -> warn note.
- layer status = combine(criteria, gaps, notes); zero criteria -> unknown.
- errors: intent/spec errors pass through; gaps corrupt/version pass through; raw -> ErrLoadingResearch; save fail -> ErrSavingTraceability; ctx cancelled -> ctx.Err(), nothing saved.
- repository: round trip, nil -> ErrInvalidInput, missing -> fs.ErrNotExist, corrupt -> ErrTraceabilityFileCorrupt, version>1 -> ErrUnsupportedTraceabilityVersion, write failure raw, old file kept.
Edge checklist: empty criteria; unicode criterion text kept byte-exact; claim id prefix C1 vs C12; same node covering SC twice; criterion covered by two nodes; node listed in L1 twice (first wins); judge criterion missing; judge note copied; idempotent re-run (same bytes); failing store halfway (file unchanged); no time use.
Open questions: Q01 Owns extension for apperrors; Q02 missing gaps.json -> warn; Q03 gap->node link via claim citations; Q04 L2 edges not counted; Q05 every criterion gets a judge cover.
Tests: T01-T19 in spec §7.
