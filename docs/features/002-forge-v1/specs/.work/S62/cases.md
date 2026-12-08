# S62 cases
Flow: RunVerification → pass: done · blocked(7): return unchanged · infra(9): re-run, no try, ≤ 2 infra re-runs in the whole loop · fail(6): loop.
Loop: pick target (lowest failing layer; L0 = not fixable; L1 first failing node; L2 failure NodeID else edge From; L3 failure NodeID else not
fixable; L4 first failing criterion → first covering body node) → evidence allowlist (≤ 10 failures, assertion ≤ 200, message ≤ 500; L4 uses
intent criterion text, never judge Note) → builder run (Read/Glob/Grep, writer.PathsFor, token budget min(profile, remaining)) → parse →
repeat check (sha256 body+NUL+prompt, starting body included) → write → verify TopLayer=target layer (skip if = top) → full request.
Budget: tries (flag/FORGE_FIX_MAX_TRIES 0..10) and tokens (input+output) — stop before a try when tries spent or remaining < 1000.
Outcomes: still_failing, moved_on, invalid_answer, builder_turn_limit, builder_budget, repeated_fix. Stop reasons: tries_exhausted,
token_budget_exhausted, repeated_fix, not_fixable. Exhaustion: save blocked report (reports/blocked-<ts>.json, suffix -2..-99), BlockPhase(verify)
+ audit on full runs, return ErrFixBudgetExhausted (7) with outcome.
Edges: --fix-budget 0 → plain verify; bad flag/env (2); nil fix service + flag; builder infra (9) after limit; ctx cancel (10); writer not allowed (2);
save blocked fails (1); BlockPhase fails (1); node kind without body → not_fixable; criterion with no covering body node → not_fixable;
same-minute blocked reports; huge failure messages; secrets? (messages come from verify output; capped, not logged).
Open: Q01 warn not fixed; Q02 edge failure without NodeID → From; Q03 tokens = input+output; Q04 last body left in place; Q05 blocked repo outside Owns;
Q06 --json has no fix fields; Q07 infra limit 2.
