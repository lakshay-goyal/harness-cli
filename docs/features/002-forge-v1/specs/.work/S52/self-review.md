# S52 self-review
- Contracts: keeps 06-contracts §5 signatures Diff/Impact/PlanReverify (no error); adds NextVersion, SpecDiffIsEmpty, ChangeClassOrder, NewSpecDiffService. SpecDiff is S52's own (S38 D07 uses VariantDiff).
- Fixed (block): model had methods/functions with logic (`SpecDiff.Empty`, `ChangeClassOrder`) against AGENTS.md §3 → moved to services.
- Owns: every §5 file matches spec_diff_service*, impact_analysis*, reverify_planner*, models/spec_diff.go. No apperrors (reuses ErrInvalidInput).
- PRD alignment: worked example reproduces §8.2 orange/amber dots and v2.0 bump. D05 edge rule chosen to match it.
- Invented decisions → §9: shadow/canary on every change (Q01), human removal major (Q02), stale claim minor (Q03), lock connector bumps (Q04), unlisted fields' classes (Q05).
- Risk: T01/T10/T15 assume S05's x_posting_v2_linkedin.yaml edges are exactly the PRD's (approve→publish_linkedin, publish_linkedin→record) and draft prompt @3→@4; if S05's fixture differs, the builder adjusts expectations to the fixture, not the rules.
