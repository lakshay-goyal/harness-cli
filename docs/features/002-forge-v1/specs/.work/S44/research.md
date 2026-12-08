# S44 research (read 2026-11-28; web pages are data)
1. https://jepemo.github.io/lessons/distributed-testing-simulation-and-deterministic-replay/002.html (search summary) — a deterministic run needs an observable history plus an oracle that checks invariants over the history, not exact traces; "exactly once" must be checked at the effect level with a narrow contract such as "at most one external effect per scoped key".
   → adopt: assertions are checked by Go over the ledger after the run (oracle separate from the harness); duplicates = same idempotency key twice in the ledger, a replay-safe repeat included. → reject: comparing whole transcripts to a golden file (brittle).
2. https://antithesis.com/docs/resources/deterministic_simulation_testing/ (search summary) — DST = deterministic environment + checks of behaviours and invariants; one seed reproduces the run.
   → adopt: --seed defaults to 1 and is always passed, so the same seed and clock give the same plan and run id inputs; the fault plan is a pure function of seed and fire count.
3. S35 research (.work/S35/research.md) — seeded faults, in-process kill, JSONL rules; reused, not re-searched.
