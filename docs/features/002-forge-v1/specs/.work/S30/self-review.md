# S30 self-review (spec-reviewer list + 05/06/08)

| check | result |
|---|---|
| contradicts 05/06/answers/decisions | No rename. Refines 06 §5 with `ResetFacets`, deps/settings/constructor; §2 facets.json format defined. No command (S69). |
| invented decisions | Caps (20 claims, 2000 events, 20 min) and exit 7 are §9 defaults; all-or-nothing append and buffered events are sourced (D03, D06). |
| EARS / testable | R01–R22 EARS, each with a T row (check_spec ok). |
| tests prove requirements | T15 rewritten with an exact facet table; concurrency tests run under -race with per-slot fakes. |
| repo rules | Goroutines only via RunBounded; no mutex; method value instead of closures; package var replaced by `ResearchFacetNames()` (no global mutable state); logging only from the calling goroutine. |
| parallel safety | Owns only; all package-level names carry research/facet words (shared services package with S29, S31–S34). |
| safety (05 §8) | Signed + unchanged intent + approved gate required; write tools stripped; allowlist checked; data block; Forge sets status unverified. |
| changes vs cases.md | No AddBuildCost (S07 EventLogService does it); system prompt from S08; see cases.md addendum. |
