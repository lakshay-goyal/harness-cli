# S41 research (read 2026-11-28)
R1 https://deepeval.com/docs/metrics-agent-loop-detection — deterministic loop detection: hash tool name + sorted arguments,
flag repeats past a threshold (default 3); different arguments are not penalised. ADOPT: identical = same tool + canonical input
JSON; the third identical call fails `repeated_call`.
R2 https://arxiv.org/pdf/2605.20251 (ProcCtrlBench) — separates duplicate steps from intended reruns (validation reruns exempt);
length alone is not a violation. ADOPT: a call that repeats one whose result was an error is a retry and is not counted.
REJECT oscillation (A→B→A→B) detection for v1 (simple-code; the judge's waste score covers it).
R3 https://arxiv.org/pdf/2605.14865 — single-verdict judges over long traces show lost-in-the-middle bias; judge spans/segments.
ADOPT: segments of 20 tool calls, each judged alone with a fixed subgoal list and 2 steps of read-only context before it.
