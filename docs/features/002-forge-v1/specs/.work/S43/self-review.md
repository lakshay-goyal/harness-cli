# S43 self-review (spec-reviewer list + 05/06/08)
- Contradictions: none. EdgeTestService.RunEdgeTests signature as 06 §5; file path tests/edges/<from>__<to>.test.ts as 06 §7; EdgeResult from S21 unchanged.
- Verified D02 claim: S12 §4 exports only DisplayName, NewDAGRule, NewBindingsRule, NewSpecLintService, ToLintReportDTO (+ testutil specs) — no resolver.
- Invented decisions → open questions: eval-node exchange (Q01, flagged), simulate guarantee (Q02), control edge status (Q03), samples (Q04), formats (Q05, research-backed).
- Testability: every R in §7; TS rows runnable with node --test (NOT RUN without node). Fixed: T21 timeout made testable via evalNodeWithMain(dir, timeoutMs); R07 message wording.
- Repo rules: no apperrors (none owned; only pass-through errors). Sequential edges (05 §6). Writes via FileStore.WriteFile (atomic). Unexported names prefixed edge/schema to avoid clashes with S42 in package services.
- Parallel safety: depends on S42 only through its own interface; wiring S45 connects. All files inside Owns.
- Risk: S34/S40 may define --eval-node differently → error_infra (fail closed) until aligned.
