# S41 cases (working list; full text in the spec)
EARS: guards (node id, not found, kind, spec/intent errors) · source port (error → error_infra, none → unknown) · event conversion
(filter run, ignore other types, bad payload) · per-trajectory infra (InfraReason, stop error/aborted) · allowlist · step cap
(tool calls > cap, max_turns, budget) · repeated identical calls (canonical input, retry after error exempt, third call fails) ·
outcome from final state only (unchecked → unknown) · subgoal list (SC, required fields, recover_from_error) · segments of 20 +
2 context steps · verdict validation + one retry · metrics + thresholds (fixed 1.0 safety ones) · status + ≤ 20 failures · cancel.
Edge cases: zero tool calls, 41 tool calls (3 segments), judge maps unknown subgoal, same call with keys reordered, tool name
case differs (`websearch`), trajectory of another run id in events, NaN-free rates, no subgoals, threshold lowering allowlist.
Open: Q01 production source; Q02 results.json persistence; Q03 errors home; Q04 step = tool call; Q05 default thresholds; Q06 retry/segment sizes.
