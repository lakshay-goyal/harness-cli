# S85 self-review
- Every constructor in section 4 was grepped in the owning spec section 4 (see findings.md); signatures match, including S84's ten arguments and S81's (DeployService, error) return.
- Every R has a T row; every handed e2e row (28) is T15-T42; T43 help; T44 docs.
- Fixed: E02 pointed at T08 (now T07); T14 rewritten to a real unit test (Q07 flags the app test file Owns gap).
- Mismatches recorded in section 9: Q01 (S75 stale NewSpecLintService / S73 PipelineDependencies), Q04 (time.Now vs CurrentTime), Q05 (config.ProjectDirectory), Q06, Q02 safety.
